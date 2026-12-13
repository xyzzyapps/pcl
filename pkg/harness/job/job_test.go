package job

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

type fakeExec struct {
	run func(ctx context.Context, out io.Writer) error
}

func (f fakeExec) Run(ctx context.Context, _ string, out io.Writer) error { return f.run(ctx, out) }

func TestJobSuccessStreamsIntoPanel(t *testing.T) {
	exec := fakeExec{run: func(_ context.Context, out io.Writer) error {
		fmt.Fprintln(out, "line one")
		fmt.Fprintln(out, "line two")
		return nil
	}}
	j := New(1, "p(summarize the readme)", exec, 0)
	if !strings.Contains(j.Panel.Title(), "summarize the readme") {
		t.Fatalf("panel title = %q", j.Panel.Title())
	}
	j.Start(context.Background())
	<-j.Done()
	if got := j.Status(); got != StatusDone {
		t.Fatalf("status = %v, want done", got)
	}
	if j.Panel.Len() != 2 {
		t.Fatalf("panel lines = %d, want 2", j.Panel.Len())
	}
	if j.Err() != nil {
		t.Fatalf("err = %v, want nil", j.Err())
	}
}

func TestJobFailure(t *testing.T) {
	exec := fakeExec{run: func(_ context.Context, out io.Writer) error {
		return errors.New("boom")
	}}
	j := New(2, "agent do work", exec, 0)
	j.Start(context.Background())
	<-j.Done()
	if got := j.Status(); got != StatusFailed {
		t.Fatalf("status = %v, want failed", got)
	}
	if j.Err() == nil || j.Err().Error() != "boom" {
		t.Fatalf("err = %v, want boom", j.Err())
	}
}

func TestJobCancellation(t *testing.T) {
	started := make(chan struct{})
	exec := fakeExec{run: func(ctx context.Context, _ io.Writer) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}}
	j := New(3, "agent long task", exec, 0)
	j.Start(context.Background())
	<-started
	j.Cancel()
	<-j.Done()
	if got := j.Status(); got != StatusCancelled {
		t.Fatalf("status = %v, want cancelled", got)
	}
}

func TestJobElapsedStopsAtEnd(t *testing.T) {
	release := make(chan struct{})
	exec := fakeExec{run: func(_ context.Context, _ io.Writer) error {
		<-release
		return nil
	}}
	j := New(4, "agent x", exec, 0)
	j.Start(context.Background())
	time.Sleep(5 * time.Millisecond)
	close(release)
	<-j.Done()
	end := j.Ended()
	if end.IsZero() {
		t.Fatalf("Ended is zero after completion")
	}
	a := j.Elapsed(end.Add(time.Hour))
	b := j.Elapsed(end)
	if a != b {
		t.Fatalf("elapsed grew after end: %v vs %v", a, b)
	}
}

func TestPreviewTrimsAndCollapsesWhitespace(t *testing.T) {
	j := New(5, "  p(  hello\n   world  )  ", fakeExec{run: func(context.Context, io.Writer) error { return nil }}, 0)
	if strings.Contains(j.Panel.Title(), "\n") || strings.Contains(j.Panel.Title(), "  ") {
		t.Fatalf("title not collapsed: %q", j.Panel.Title())
	}
	long := strings.Repeat("a", 80)
	j2 := New(6, long, fakeExec{run: func(context.Context, io.Writer) error { return nil }}, 0)
	if len([]rune(j2.Panel.Title())) > 48 {
		t.Fatalf("long title not truncated: %d", len([]rune(j2.Panel.Title())))
	}
}

func TestStatusFinished(t *testing.T) {
	if StatusRunning.Finished() {
		t.Fatalf("running should not be finished")
	}
	for _, s := range []Status{StatusDone, StatusFailed, StatusCancelled} {
		if !s.Finished() {
			t.Fatalf("%v should be finished", s)
		}
	}
}
