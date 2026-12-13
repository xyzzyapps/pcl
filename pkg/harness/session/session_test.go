package session

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"

	"pcl/pkg/ai"
	"pcl/pkg/builtins"
	"pcl/pkg/interp"
	"pcl/pkg/services"
)

func newBase(t *testing.T) *interp.Interpreter {
	t.Helper()
	loc := services.NewServiceLocator()
	loc.SetAI(ai.NewMockAIClient())
	var sink bytes.Buffer
	loc.SetIO(services.NewCustomIOService(nil, &sink, &sink))
	base := interp.NewInterpreter(context.Background(), loc)
	builtins.RegisterAll(base)
	return base
}

func TestRunStreamsToProvidedWriter(t *testing.T) {
	base := newBase(t)
	ex := NewExecutor(base)
	var out bytes.Buffer
	if err := ex.Run(context.Background(), `puts hello-from-agent`, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(out.String(), "hello-from-agent") {
		t.Fatalf("output = %q, want it to mention the prompt", out.String())
	}
}

func TestAgentRunTracesToolsToWriter(t *testing.T) {
	base := newBase(t)
	ex := NewExecutor(base)
	var out bytes.Buffer
	// The mock client picks a tool call when the prompt mentions sh/fix/run.
	if err := ex.Run(context.Background(), `agent fix the failing tests`, &out); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(out.String(), "\u25cf") { // the tool bullet trace
		t.Fatalf("output = %q, want a tool trace", out.String())
	}
}

func TestConcurrentRunsAreIsolated(t *testing.T) {
	base := newBase(t)
	ex := NewExecutor(base)

	var wg sync.WaitGroup
	outs := make([]bytes.Buffer, 4)
	for i := range outs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cmd := "puts agent-number-" + string(rune('A'+i))
			if err := ex.Run(context.Background(), cmd, &outs[i]); err != nil {
				t.Errorf("run %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()

	for i, want := range []string{"A", "B", "C", "D"} {
		if !strings.Contains(outs[i].String(), want) {
			t.Fatalf("run %d output = %q, want %q", i, outs[i].String(), want)
		}
	}
}

func TestInterpreterSharesServicesButNotIO(t *testing.T) {
	base := newBase(t)
	ex := NewExecutor(base)
	var out bytes.Buffer
	in := ex.interpreter(context.Background(), &out)
	if in.Services.AI() != base.Services.AI() {
		t.Fatalf("AI service not shared")
	}
	if in.Services.Config() != base.Services.Config() {
		t.Fatalf("config service not shared")
	}
	if in.Services.FS() != base.Services.FS() {
		t.Fatalf("fs service not shared")
	}
	in.Services.IO().Println("to panel")
	if !strings.Contains(out.String(), "to panel") {
		t.Fatalf("interpreter IO did not write to the provided writer: %q", out.String())
	}
	if base.Services.IO().Stdout() == in.Services.IO().Stdout() {
		t.Fatalf("IO service should not be shared")
	}
}

func TestNilBaseIsSafe(t *testing.T) {
	ex := NewExecutor(nil)
	var out bytes.Buffer
	// A nil base yields a bare interpreter; evaluating a plain command must not
	// panic (missing command is fine).
	_ = ex.Run(context.Background(), "pwd", &out)
}
