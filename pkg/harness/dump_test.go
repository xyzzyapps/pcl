package harness

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"pcl/pkg/ai"
	"pcl/pkg/builtins"
	"pcl/pkg/interp"
	"pcl/pkg/services"
)

// mockBase builds a base interpreter backed by the offline mock AI client.
func mockBase(t *testing.T) *interp.Interpreter {
	t.Helper()
	loc := services.NewServiceLocator()
	loc.SetAI(ai.NewMockAIClient())
	loc.SetIO(services.NewCustomIOService(nil, io.Discard, io.Discard))
	base := interp.NewInterpreter(context.Background(), loc)
	builtins.RegisterAll(base)
	return base
}

// TestDumpEndToEndWithMockAI exercises the whole path: session executor ->
// per-agent interpreter -> mock ReAct loop -> panel -> rendered frames.
func TestDumpEndToEndWithMockAI(t *testing.T) {
	var buf bytes.Buffer
	err := Dump(Options{
		Base:        mockBase(t),
		DumpCommand: "agent fix the failing tests",
	}, 100, 30, 4, &buf)
	if err != nil {
		t.Fatalf("Dump: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "agent 1") {
		t.Fatalf("dump missing the agent band")
	}
	if !strings.ContainsRune(out, '\u2584') && !strings.ContainsRune(out, '\u2580') {
		t.Fatalf("dump missing sprite glyphs")
	}
	if !strings.Contains(out, "===== frame 4/4 =====") {
		t.Fatalf("dump missing the last frame header")
	}
}

func TestMultipleAgentsCoexist(t *testing.T) {
	m := newTestModel(t, instantExec())
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 60})
	for i := 0; i < 3; i++ {
		m.spawnJob("p(task " + string(rune('A'+i)) + ")")
	}
	if len(m.bands) != 3 {
		t.Fatalf("bands = %d, want 3", len(m.bands))
	}
	for _, b := range m.bands {
		<-b.Job.Done()
	}
	m.tick(0.05)
	out := m.View()
	for _, want := range []string{"agent 1", "agent 2", "agent 3"} {
		if !strings.Contains(out, want) {
			t.Fatalf("view missing %q", want)
		}
	}
}

func TestFinishedJobCelebratesThenRests(t *testing.T) {
	m := newTestModel(t, instantExec())
	m.spawnJob("p(done quickly)")
	b := m.bands[0]
	<-b.Job.Done()
	m.tick(0.02)
	if got := b.Char.State().String(); got != "done" {
		t.Fatalf("character state after finish = %s, want done", got)
	}
	m.tick(2.0) // past DoneDur
	if got := b.Char.State().String(); got != "idle" {
		t.Fatalf("character state after celebration = %s, want idle", got)
	}
}

func TestFocusedBandVisibleInArena(t *testing.T) {
	m := newTestModel(t, blockingExec())
	for i := 0; i < 5; i++ {
		m.spawnJob("p(task)")
	}
	// Focus the oldest band; the arena must scroll to include it.
	m.focus = 0
	l := m.layout()
	found := false
	for _, idx := range l.bandIndex {
		if idx == 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("focused band 0 not visible: %v", l.bandIndex)
	}
	// Release focus; the arena returns to the newest window.
	m.focus = -1
	l = m.layout()
	if l.bandIndex[len(l.bandIndex)-1] != 4 {
		t.Fatalf("tail band = %d, want 4", l.bandIndex[len(l.bandIndex)-1])
	}
}

func TestJobTickAdvancesAnimation(t *testing.T) {
	m := newTestModel(t, blockingExec())
	m.spawnJob("p(animate)")
	// Walk in for a while, then the character should be working.
	for i := 0; i < 20; i++ {
		m.tick(0.05)
	}
	if got := m.bands[0].Char.State().String(); got != "work" {
		t.Fatalf("character state = %s, want work while the job runs", got)
	}
	if m.bands[0].Job.Finished() {
		t.Fatalf("blocking job unexpectedly finished")
	}
	m.bands[0].Job.Cancel()
	<-m.bands[0].Job.Done()
}
