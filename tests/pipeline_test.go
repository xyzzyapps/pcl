package tests

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"pcl/pkg/builtins"
	"pcl/pkg/interp"
	"pcl/pkg/services"
	"testing"
	"time"
)

// TestMain doubles as a tiny pipeline helper. Tests re-execute this binary
// with a "pcl-pipe-*" trailing argument to get portable producer/consumer
// child processes (no dependency on shell utilities).
func TestMain(m *testing.M) {
	switch mode := pipeHelperMode(); mode {
	case "pcl-pipe-producer":
		runPipeHelper(mode)
		return
	case "pcl-pipe-consumer":
		runPipeHelper(mode)
		return
	}
	os.Exit(m.Run())
}

func pipeHelperMode() string {
	if len(os.Args) == 0 {
		return ""
	}
	switch last := os.Args[len(os.Args)-1]; last {
	case "pcl-pipe-producer", "pcl-pipe-consumer":
		return last
	}
	return ""
}

func runPipeHelper(mode string) {
	switch mode {
	case "pcl-pipe-producer":
		// Write until the consumer goes away and the pipe reports an error.
		for {
			if _, err := fmt.Println("line"); err != nil {
				return
			}
		}
	case "pcl-pipe-consumer":
		br := bufio.NewReader(os.Stdin)
		_, _ = br.ReadString('\n')
	}
}

// TestPipelineDoesNotDeadlockOnEarlyExit is the regression test for
// `yes | head -1`-style pipelines: the consumer exits after one line, and the
// producer must be unblocked instead of hanging forever.
func TestPipelineDoesNotDeadlockOnEarlyExit(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	svc := services.NewDefaultProcessService(nil)

	done := make(chan error, 1)
	go func() {
		_, err := svc.ExecutePipeline(context.Background(),
			[]services.CommandSpec{
				{Name: exe, Args: []string{"-test.run=^$", "pcl-pipe-producer"}},
				{Name: exe, Args: []string{"-test.run=^$", "pcl-pipe-consumer"}},
			},
			nil, io.Discard, io.Discard)
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("pipeline error: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("pipeline deadlocked: producer never unblocked after consumer exited")
	}
}

// TestPipelineRunsBuiltinsInProcess checks that PCL builtins work inside a
// multi-command pipeline instead of being looked up on PATH.
func TestPipelineRunsBuiltinsInProcess(t *testing.T) {
	loc := services.GetLocator()
	in := interp.NewInterpreter(context.Background(), loc)
	builtins.RegisterCoreBuiltins(in)
	builtins.RegisterShellBuiltins(in)

	val, err := in.Eval(`echo hello | gets`)
	if err != nil {
		t.Fatalf("builtin pipeline failed: %v", err)
	}
	if val == nil || val.String() != "hello" {
		t.Fatalf("echo hello | gets = %v, want \"hello\"", val)
	}

	// Tap variables still capture intermediate stage output.
	if _, err := in.Eval(`echo tapped |> $seen | gets`); err != nil {
		t.Fatalf("staged builtin pipeline failed: %v", err)
	}
	got, ok := in.Scope.Get("seen")
	if !ok || got.String() != "tapped" {
		t.Fatalf("tap var = %v, want \"tapped\"", got)
	}
}
