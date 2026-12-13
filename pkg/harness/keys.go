package harness

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"pcl/pkg/harness/character"
	"pcl/pkg/harness/job"
	"pcl/pkg/repl"
	"pcl/pkg/services"
)

// handleKey routes a key press.
func (m *Model) handleKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.Type {
	case tea.KeyCtrlC:
		if m.focus >= 0 && m.focus < len(m.bands) {
			m.bands[m.focus].Job.Cancel()
		} else {
			m.cancelAll()
		}
		return nil
	case tea.KeyCtrlQ:
		m.quitting = true
		return tea.Quit
	case tea.KeyCtrlL:
		m.transcript.Reset()
		return nil
	case tea.KeyEsc:
		m.focus = -1
		return nil
	case tea.KeyTab:
		m.cycleFocus(1)
		return nil
	case tea.KeyShiftTab:
		m.cycleFocus(-1)
		return nil
	case tea.KeyEnter:
		return m.submit()
	case tea.KeyBackspace:
		m.backspace()
		return nil
	case tea.KeyDelete:
		m.deleteForward()
		return nil
	case tea.KeyLeft:
		if m.cursor > 0 {
			m.cursor--
		}
		return nil
	case tea.KeyRight:
		if m.cursor < len(m.input) {
			m.cursor++
		}
		return nil
	case tea.KeyHome:
		m.cursor = 0
		return nil
	case tea.KeyEnd:
		m.cursor = len(m.input)
		return nil
	case tea.KeyUp:
		if m.focus >= 0 && m.focus < len(m.bands) {
			m.bands[m.focus].Job.Panel.ScrollUp(1)
		} else {
			m.historyUp()
		}
		return nil
	case tea.KeyDown:
		if m.focus >= 0 && m.focus < len(m.bands) {
			m.bands[m.focus].Job.Panel.ScrollDown(1)
		} else {
			m.historyDown()
		}
		return nil
	case tea.KeyPgUp:
		m.pageUp()
		return nil
	case tea.KeyPgDown:
		m.pageDown()
		return nil
	case tea.KeySpace:
		if m.focus >= 0 {
			m.focus = -1
		}
		m.insert([]rune{' '})
		return nil
	case tea.KeyRunes:
		if m.focus >= 0 && m.focus < len(m.bands) && string(msg.Runes) == "x" {
			m.bands[m.focus].Job.Cancel()
			return nil
		}
		if m.focus >= 0 {
			m.focus = -1
		}
		m.insert(msg.Runes)
		return nil
	}
	return nil
}

// handleMouse routes mouse wheel scrolling to the band under the cursor.
func (m *Model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	if msg.Type != tea.MouseWheelUp && msg.Type != tea.MouseWheelDown {
		return nil
	}
	up := msg.Type == tea.MouseWheelUp
	l := m.layout()
	for i, r := range l.bands {
		if r.contains(msg.X, msg.Y) {
			p := m.bands[l.bandIndex[i]].Job.Panel
			if up {
				p.ScrollUp(3)
			} else {
				p.ScrollDown(3)
			}
			return nil
		}
	}
	if l.shell.contains(msg.X, msg.Y) {
		if up {
			m.transcript.ScrollUp(3)
		} else {
			m.transcript.ScrollDown(3)
		}
	}
	return nil
}

// submit handles the Enter key: echo the command, then either spawn a character
// band, run a meta command, or stream the command into the transcript.
func (m *Model) submit() tea.Cmd {
	cmd := strings.TrimSpace(string(m.input))
	m.setInput("")
	if cmd == "" {
		return nil
	}
	m.history = append(m.history, cmd)
	m.histIdx = len(m.history)
	m.draft = ""
	m.transcript.AppendLine(stylePrompt.Render("pcl> ") + cmd)

	switch cmd {
	case "exit", "quit":
		m.quitting = true
		return tea.Quit
	case "clear":
		m.transcript.Reset()
		return nil
	case "jobs":
		m.listJobs()
		return nil
	case "compact":
		m.compactBands()
		return nil
	}

	if repl.LooksLikeAICommand(cmd) {
		m.spawnJob(cmd)
		return nil
	}
	m.runForeground(cmd)
	return nil
}

// spawnJob creates a character band and starts the job.
func (m *Model) spawnJob(cmd string) {
	m.nextID++
	j := job.New(m.nextID, cmd, m.exec, 0)
	sheet := m.sheet
	if sheet == "" {
		sheet = defaultSheet
	}
	if _, ok := m.lib.Sheet(sheet); !ok {
		if s, ok := m.lib.At(0); ok {
			sheet = s.Name
		}
	}
	c := character.New(character.DefaultConfig(), -24, 0)
	c.WalkTo(0, 0)
	m.bands = append(m.bands, &Band{Job: j, Char: c, Sheet: sheet})
	m.focus = -1
	m.applySizes()
	j.Start(context.Background())
}

// runForeground evaluates a non-agent command on the base interpreter, with its
// output redirected into the transcript. It runs in a goroutine so the UI stays
// responsive; foreground commands are serialised with fgMu.
func (m *Model) runForeground(cmd string) {
	go func() {
		m.fgMu.Lock()
		defer m.fgMu.Unlock()
		base := m.base
		if base == nil || base.Services == nil {
			m.transcript.AppendLine("no interpreter")
			return
		}
		saved := base.Services.IO()
		base.Services.SetIO(services.NewCustomIOService(saved.Stdin(), m.transcript, m.transcript))
		_, err := base.Eval(cmd)
		base.Services.SetIO(saved)
		if err != nil {
			fmt.Fprintf(m.transcript, "Error: %v\n", err)
		}
		m.transcript.Flush()
	}()
}

// listJobs prints the agent list into the transcript.
func (m *Model) listJobs() {
	if len(m.bands) == 0 {
		m.transcript.AppendLine("no agents")
		return
	}
	for _, b := range m.bands {
		m.transcript.AppendLine(fmt.Sprintf("[%d] %-9s %s  %s",
			b.Job.ID, b.Job.Status().String(),
			elapsedLabel(b.Job.Elapsed(time.Now())), b.Job.Panel.Title()))
	}
}

// cycleFocus moves focus between the prompt (-1) and the bands.
func (m *Model) cycleFocus(dir int) {
	n := len(m.bands)
	if n == 0 {
		m.focus = -1
		return
	}
	if dir > 0 {
		m.focus++
		if m.focus >= n {
			m.focus = -1
		}
	} else {
		m.focus--
		if m.focus < -1 {
			m.focus = n - 1
		}
	}
	m.applySizes()
}

func (m *Model) pageUp() {
	if m.focus >= 0 && m.focus < len(m.bands) {
		m.bands[m.focus].Job.Panel.PageUp()
		return
	}
	m.transcript.PageUp()
}

func (m *Model) pageDown() {
	if m.focus >= 0 && m.focus < len(m.bands) {
		m.bands[m.focus].Job.Panel.PageDown()
		return
	}
	m.transcript.PageDown()
}

func (m *Model) insert(rs []rune) {
	if len(rs) == 0 {
		return
	}
	m.transcript.ScrollBottom()
	if m.cursor > len(m.input) {
		m.cursor = len(m.input)
	}
	tail := append([]rune{}, m.input[m.cursor:]...)
	m.input = append(m.input[:m.cursor], rs...)
	m.input = append(m.input, tail...)
	m.cursor += len(rs)
}

func (m *Model) backspace() {
	m.transcript.ScrollBottom()
	if m.cursor <= 0 || m.cursor > len(m.input) {
		return
	}
	m.input = append(m.input[:m.cursor-1], m.input[m.cursor:]...)
	m.cursor--
}

func (m *Model) deleteForward() {
	m.transcript.ScrollBottom()
	if m.cursor < 0 || m.cursor >= len(m.input) {
		return
	}
	m.input = append(m.input[:m.cursor], m.input[m.cursor+1:]...)
}

func (m *Model) setInput(s string) {
	m.transcript.ScrollBottom()
	m.input = []rune(s)
	m.cursor = len(m.input)
}

func (m *Model) historyUp() {
	if len(m.history) == 0 {
		return
	}
	if m.histIdx == len(m.history) {
		m.draft = string(m.input)
	}
	if m.histIdx > 0 {
		m.histIdx--
	}
	m.setInput(m.history[m.histIdx])
}

func (m *Model) historyDown() {
	if len(m.history) == 0 {
		return
	}
	if m.histIdx < len(m.history) {
		m.histIdx++
	}
	if m.histIdx == len(m.history) {
		m.setInput(m.draft)
		return
	}
	m.setInput(m.history[m.histIdx])
}
