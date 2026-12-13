// Package harness is the full-screen, crush-style shell for PCL.
//
// The top of the screen is an ordinary shell transcript: you type a command at
// the prompt and its output streams into the transcript. When the command is an
// agent command (p(...), p!(...), prompt, agent), it instead spawns a band: a
// tiny living character beside its own scrollable shell buffer. Several agent
// commands can run at once, so several characters coexist.
//
// The model is a Bubble Tea program: Init/Update/View. A ticker drives the
// character animations and picks up streamed output; the panels themselves are
// safe to write from the job goroutines.
package harness

import (
	"fmt"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"pcl/pkg/harness/art"
	"pcl/pkg/harness/character"
	"pcl/pkg/harness/job"
	"pcl/pkg/harness/panel"
	"pcl/pkg/harness/session"
	"pcl/pkg/harness/termdraw"
	"pcl/pkg/interp"
)

// tickInterval is the animation/redraw cadence.
const tickInterval = 80 * time.Millisecond

// Options configures the harness.
type Options struct {
	// Base is the interpreter built by cmd/pcl (services, config, AI tools).
	Base *interp.Interpreter
	// Version is shown in the header.
	Version string
	// Exec overrides the per-agent executor (tests inject a fake).
	Exec job.Executor
	// DumpCommand is the demo command Dump spawns (default p(hello ...)).
	DumpCommand string
	// CharCols is the character width in terminal cells (0 uses the default 6).
	CharCols int
	// Sheet is the sprite sheet every agent uses (0/"" uses "duke", the shooter
	// character).
	Sheet string
}

// defaultSheet is the character every agent uses: Kenney's CC0 8x8 roguelike
// character (see assets/sprites/kenney).
const defaultSheet = "kenney"

// Band is one agent: its job plus the character that animates it.
type Band struct {
	Job  *job.Job
	Char *character.Character
	// Sheet is the sprite sheet name driving the character.
	Sheet string

	// finishedOnce guards the one-time terminal animation.
	finishedOnce bool
}

// Model is the root Bubble Tea model.
type Model struct {
	base *interp.Interpreter
	exec job.Executor
	lib  *art.Library
	cach *art.Cache
	mode termdraw.Mode

	width, height int
	textW         int
	charCols      int
	sheet         string

	transcript *panel.Panel
	input      []rune
	cursor     int
	history    []string
	histIdx    int
	draft      string

	bands    []*Band
	focus    int // -1 = prompt, otherwise index into bands
	arenaTop int

	nextID    int
	started   time.Time
	lastTick  time.Time
	tickCount int

	program  *tea.Program
	quitting bool

	fgMu sync.Mutex
}

// tickMsg drives animation and redraws.
type tickMsg time.Time

func tickCmd() tea.Cmd {
	return tea.Tick(tickInterval, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Run builds the model and runs the full-screen program until the user quits.
func Run(opts Options) error {
	lib, err := art.Default()
	if err != nil {
		return err
	}
	m := newModel(opts, lib)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	m.program = p
	_, err = p.Run()
	return err
}

func newModel(opts Options, lib *art.Library) *Model {
	mode := termdraw.DetectMode()
	exec := opts.Exec
	if exec == nil {
		exec = session.NewExecutor(opts.Base)
	}
	m := &Model{
		base:       opts.Base,
		exec:       exec,
		lib:        lib,
		cach:       art.NewCache(lib, mode),
		mode:       mode,
		transcript: panel.New("shell", 5000),
		focus:      -1,
		started:    time.Now(),
		lastTick:   time.Now(),
		charCols:   opts.CharCols,
		sheet:      opts.Sheet,
	}
	if m.sheet == "" {
		m.sheet = defaultSheet
	}
	m.transcript.AppendLine("PCL lively shell — type a command. p(...) / agent spawn a character.")
	m.transcript.AppendLine("Tab focuses an agent, PgUp/PgDn scrolls, x cancels it, Ctrl+Q quits.")
	return m
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd { return tickCmd() }

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.applySizes()
		return m, nil
	case tickMsg:
		now := time.Now()
		dt := now.Sub(m.lastTick).Seconds()
		m.lastTick = now
		if dt > 0.25 {
			dt = 0.25
		}
		m.tick(dt)
		return m, tickCmd()
	case tea.KeyMsg:
		return m, m.handleKey(msg)
	case tea.MouseMsg:
		return m, m.handleMouse(msg)
	}
	return m, nil
}

// tick advances character animations and notices finished jobs.
func (m *Model) tick(dt float64) {
	m.tickCount++
	for _, b := range m.bands {
		for _, ev := range b.Char.Tick(dt) {
			if ev.Kind == character.EvArrived && !b.Job.Finished() {
				b.Char.Work()
			}
		}
		if b.Job.Finished() && !b.finishedOnce {
			b.finishedOnce = true
			switch b.Job.Status() {
			case job.StatusDone:
				b.Char.Done()
			case job.StatusFailed:
				b.Char.Fail()
			case job.StatusCancelled:
				b.Char.Cancel()
			}
		}
	}
}

// applySizes recomputes the layout and pushes cell sizes into the panels.
func (m *Model) applySizes() {
	l := m.layout()
	outH := l.shell.h - 1
	if outH < 1 {
		outH = 1
	}
	m.transcript.SetSize(l.width, outH)
	m.textW = l.textW
	for i, r := range l.bands {
		b := m.bands[l.bandIndex[i]]
		contentH := r.h - 1
		if contentH < 1 {
			contentH = 1
		}
		b.Job.Panel.SetSize(l.textW, contentH)
	}
}

// bandIndex returns the index of b in m.bands, or -1.
func (m *Model) bandIndex(b *Band) int {
	for i, x := range m.bands {
		if x == b {
			return i
		}
	}
	return -1
}

// elapsedLabel formats a duration as m:ss.
func elapsedLabel(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Seconds())
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// cancelAll cancels every running job.
func (m *Model) cancelAll() {
	for _, b := range m.bands {
		if !b.Job.Finished() {
			b.Job.Cancel()
		}
	}
}

// closeBand removes a band by index.
func (m *Model) closeBand(i int) {
	if i < 0 || i >= len(m.bands) {
		return
	}
	m.bands = append(m.bands[:i], m.bands[i+1:]...)
	if m.focus >= len(m.bands) {
		m.focus = len(m.bands) - 1
	}
	m.applySizes()
}

// compactBands removes finished bands, keeping at least one if none remain.
func (m *Model) compactBands() {
	kept := m.bands[:0]
	for _, b := range m.bands {
		if b.Job.Finished() {
			continue
		}
		kept = append(kept, b)
	}
	m.bands = kept
	if m.focus >= len(m.bands) {
		m.focus = len(m.bands) - 1
	}
	m.applySizes()
}

// runningCount counts jobs that have not finished.
func (m *Model) runningCount() int {
	n := 0
	for _, b := range m.bands {
		if !b.Job.Finished() {
			n++
		}
	}
	return n
}
