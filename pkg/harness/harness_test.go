package harness

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"pcl/pkg/harness/art"
	"pcl/pkg/harness/job"
)

type fakeExec struct {
	run func(ctx context.Context, out io.Writer) error
}

func (f fakeExec) Run(ctx context.Context, _ string, out io.Writer) error { return f.run(ctx, out) }

func instantExec() fakeExec {
	return fakeExec{run: func(_ context.Context, out io.Writer) error {
		_, _ = io.WriteString(out, "did the work\n")
		return nil
	}}
}

func blockingExec() fakeExec {
	return fakeExec{run: func(ctx context.Context, _ io.Writer) error {
		<-ctx.Done()
		return ctx.Err()
	}}
}

func newTestModel(t *testing.T, exec job.Executor) *Model {
	t.Helper()
	lib, err := art.Default()
	if err != nil {
		t.Fatalf("art.Default: %v", err)
	}
	m := newModel(Options{Exec: exec}, lib)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return m
}

func typeString(m *Model, s string) {
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

func pressEnter(m *Model) tea.Cmd {
	return m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})
}

func TestLayoutNoBandsTranscriptFills(t *testing.T) {
	m := newTestModel(t, instantExec())
	l := m.layout()
	if l.shell.h != 29 {
		t.Fatalf("shell height = %d, want 29 (30 - 1 header)", l.shell.h)
	}
	if len(l.bands) != 0 {
		t.Fatalf("bands = %d, want 0", len(l.bands))
	}
}

func TestLayoutWithBandsSumsToScreen(t *testing.T) {
	m := newTestModel(t, instantExec())
	for i := 0; i < 5; i++ {
		m.spawnJob("p(task)")
	}
	l := m.layout()
	if len(l.bands) < 1 {
		t.Fatalf("no visible bands")
	}
	total := headerH + l.shell.h
	for _, r := range l.bands {
		total += r.h
	}
	if total != 30 {
		t.Fatalf("rows sum = %d, want 30", total)
	}
	if l.shell.h < minShell {
		t.Fatalf("shell too small: %d", l.shell.h)
	}
	// With no focus the newest bands are shown (tail window).
	if l.bandIndex[len(l.bandIndex)-1] != 4 {
		t.Fatalf("tail band index = %d, want 4", l.bandIndex[len(l.bandIndex)-1])
	}
}

func TestCharacterIsSmall(t *testing.T) {
	m := newTestModel(t, instantExec())
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 60})
	m.spawnJob("p(a)")
	l := m.layout()
	if l.spriteCols != defaultCharCols {
		t.Fatalf("sprite cols = %d, want %d", l.spriteCols, defaultCharCols)
	}
	if l.spriteRows > defaultCharCols {
		t.Fatalf("sprite rows = %d, want <= %d", l.spriteRows, defaultCharCols)
	}
	if l.spriteRows < 1 || l.spriteCols < 1 {
		t.Fatalf("sprite collapsed: %dx%d", l.spriteCols, l.spriteRows)
	}
}

func TestFocusCyclesThroughBands(t *testing.T) {
	m := newTestModel(t, blockingExec())
	m.spawnJob("p(a)")
	m.spawnJob("p(b)")
	if m.focus != -1 {
		t.Fatalf("initial focus = %d, want -1", m.focus)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != 0 {
		t.Fatalf("focus after Tab = %d, want 0", m.focus)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != 1 {
		t.Fatalf("focus after Tab#2 = %d, want 1", m.focus)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyTab})
	if m.focus != -1 {
		t.Fatalf("focus wrapped = %d, want -1", m.focus)
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.focus != 1 {
		t.Fatalf("shift-tab focus = %d, want 1", m.focus)
	}
}

func TestSubmitAgentSpawnsBand(t *testing.T) {
	m := newTestModel(t, instantExec())
	typeString(m, "p(summarize the readme)")
	pressEnter(m)
	if len(m.bands) != 1 {
		t.Fatalf("bands = %d, want 1", len(m.bands))
	}
	if m.bands[0].Sheet == "" {
		t.Fatalf("band has no sprite sheet")
	}
	if m.bands[0].Char.State() != 0 { // idle at spawn; walk-in starts
		t.Logf("character state after spawn: %v", m.bands[0].Char.State())
	}
	<-m.bands[0].Job.Done()
}

func TestSubmitShellCommandDoesNotSpawnBand(t *testing.T) {
	m := newTestModel(t, instantExec())
	typeString(m, "echo hello")
	pressEnter(m)
	if len(m.bands) != 0 {
		t.Fatalf("bands = %d, want 0 for a shell command", len(m.bands))
	}
}

func TestSubmitQuit(t *testing.T) {
	m := newTestModel(t, instantExec())
	typeString(m, "exit")
	cmd := pressEnter(m)
	if cmd == nil {
		t.Fatalf("exit should return tea.Quit")
	}
	if !m.quitting {
		t.Fatalf("quitting flag not set")
	}
}

func TestScrollRoutesToFocusedBand(t *testing.T) {
	m := newTestModel(t, blockingExec())
	m.spawnJob("p(a)")
	m.spawnJob("p(b)")
	// Fill the first band's panel with output and focus it.
	for i := 0; i < 50; i++ {
		m.bands[0].Job.Panel.AppendLine("line")
	}
	m.focus = 0
	m.applySizes()
	m.handleKey(tea.KeyMsg{Type: tea.KeyUp})
	if m.bands[0].Job.Panel.Following() {
		t.Fatalf("focused band should have scrolled away from the tail")
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyDown})
	if !m.bands[0].Job.Panel.Following() {
		t.Fatalf("focused band should be back at the tail")
	}
}

func TestCancelFocusedBand(t *testing.T) {
	m := newTestModel(t, blockingExec())
	m.spawnJob("p(a)")
	m.focus = 0
	m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	select {
	case <-m.bands[0].Job.Done():
	case <-time.After(2 * time.Second):
		t.Fatalf("cancelling focused band did not stop the job")
	}
}

func TestViewContainsHeaderPromptAndBand(t *testing.T) {
	m := newTestModel(t, instantExec())
	typeString(m, "p(hello world)")
	pressEnter(m)
	<-m.bands[0].Job.Done()
	m.tick(0.1)
	out := m.View()
	if !strings.Contains(out, "pcl") {
		t.Fatalf("view missing header/prompt: %q", firstLines(out, 3))
	}
	if !strings.Contains(out, "agent 1") {
		t.Fatalf("view missing band title")
	}
	if !strings.ContainsRune(out, '\u2584') && !strings.ContainsRune(out, '\u2580') {
		t.Fatalf("view missing a sprite half-block glyph")
	}
	if !strings.Contains(out, "pcl> ") {
		t.Fatalf("view missing prompt")
	}
	// The prompt line must be exactly the last line.
	if lines := strings.Split(out, "\n"); len(lines) != 30 {
		t.Fatalf("view has %d lines, want 30", len(lines))
	}
}

func TestClearResetsTranscript(t *testing.T) {
	m := newTestModel(t, instantExec())
	typeString(m, "clear")
	pressEnter(m)
	if m.transcript.Len() != 0 {
		t.Fatalf("transcript len after clear = %d", m.transcript.Len())
	}
}

func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}
