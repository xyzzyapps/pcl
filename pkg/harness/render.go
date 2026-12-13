package harness

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"pcl/pkg/harness/art"
	"pcl/pkg/harness/character"
)

// reset is appended after ANSI truncation so a cut style cannot bleed.
const reset = "\x1b[0m"

var (
	styleHeader      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("99"))
	styleBand        = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	styleBandFocused = lipgloss.NewStyle().Foreground(lipgloss.Color("205")).Bold(true)
	stylePrompt      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
	styleCursor      = lipgloss.NewStyle().Reverse(true)
)

// fitLine truncates an ANSI string to w display cells and pads it with spaces.
func fitLine(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "") + reset
	}
	if d := w - ansi.StringWidth(s); d > 0 {
		s += strings.Repeat(" ", d)
	}
	return s
}

// View implements tea.Model.
func (m *Model) View() string {
	l := m.layout()
	if m.quitting {
		return ""
	}
	lines := make([]string, 0, l.height)
	lines = append(lines, m.renderHeader(l))
	lines = append(lines, m.renderShell(l)...)
	for i, r := range l.bands {
		lines = append(lines, m.renderBand(l, r, m.bands[l.bandIndex[i]])...)
	}
	return strings.Join(lines, "\n")
}

func (m *Model) renderHeader(l screenLayout) string {
	s := fmt.Sprintf(" pcl  ·  %d agent(s)  ·  %d running  ·  %s ",
		len(m.bands), m.runningCount(), time.Now().Format("15:04:05"))
	return fitLine(styleHeader.Render(s), l.width)
}

// renderShell draws the transcript top-down, with the prompt as the last line
// of the shell region (so it follows the output instead of being pinned to the
// bottom of the screen). While the user has scrolled up, the prompt is hidden
// until they return to the tail.
func (m *Model) renderShell(l screenLayout) []string {
	h := l.shell.h
	if h <= 0 {
		return nil
	}
	outH := h - 1
	if outH < 0 {
		outH = 0
	}
	view := m.transcript.View()
	out := make([]string, 0, h)
	for i := 0; i < outH && i < len(view); i++ {
		out = append(out, fitLine(view[i], l.width))
	}
	if m.transcript.Following() {
		out = append(out, fitLine(m.cursorLine(l.width), l.width))
	}
	for len(out) < h {
		out = append(out, strings.Repeat(" ", l.width))
	}
	return out
}

func (m *Model) renderBand(l screenLayout, r rect, b *Band) []string {
	h := r.h
	if h <= 0 {
		return nil
	}
	out := make([]string, 0, h)
	out = append(out, m.bandTitle(l, b, r.w))
	contentH := h - 1

	spriteRows := l.spriteRows
	if spriteRows > contentH {
		spriteRows = contentH
	}
	if spriteRows < 1 {
		spriteRows = 1
	}
	spriteCols := l.spriteCols
	sp := m.cach.Sprite(b.Sheet, m.frameFor(b), spriteCols, spriteRows)

	lead := 0
	if x, _ := b.Char.Pos(); x < 0 {
		lead = int(-x / 6)
		if lead > spriteCols {
			lead = spriteCols
		}
	}

	view := b.Job.Panel.View()
	for i := 0; i < contentH; i++ {
		gutter := strings.Repeat(" ", lead)
		if i < len(sp.Rows) {
			gutter += sp.Rows[i]
		}
		gutter = fitLine(gutter, spriteCols)
		if pad := l.gutterW - spriteCols; pad > 0 {
			gutter += strings.Repeat(" ", pad)
		}
		text := strings.Repeat(" ", l.textW)
		if i < len(view) {
			text = fitLine(view[i], l.textW)
		}
		out = append(out, fitLine(gutter+text, r.w))
	}
	return out
}

func (m *Model) bandTitle(l screenLayout, b *Band, w int) string {
	label := fmt.Sprintf(" %s agent %d  %s  %s  %s ",
		m.stateGlyph(b), b.Job.ID, b.Job.Panel.Title(), b.Job.Status().String(),
		elapsedLabel(b.Job.Elapsed(time.Now())))
	if ansi.StringWidth(label) > w {
		label = ansi.Truncate(label, w, "")
	}
	fill := w - ansi.StringWidth(label)
	if fill < 0 {
		fill = 0
	}
	style := styleBand
	if m.bandIndex(b) == m.focus {
		style = styleBandFocused
	}
	return fitLine(style.Render(label+strings.Repeat("─", fill)), w)
}

// stateGlyph is the little status mark in a band title.
func (m *Model) stateGlyph(b *Band) string {
	switch b.Char.State() {
	case character.StateWork:
		frames := []string{"◐", "◓", "◑", "◒"}
		return frames[(m.tickCount/2)%len(frames)]
	case character.StateDone:
		return "✓"
	case character.StateError:
		return "!"
	case character.StateCancelled:
		return "✗"
	case character.StateWalk:
		return "»"
	}
	return "·"
}

// frameFor maps the character's animation state to a sprite frame.
func (m *Model) frameFor(b *Band) art.Frame {
	s := b.Char.Snapshot()
	switch s.State {
	case character.StateWalk:
		return art.Frame(int(art.FrameWalk0) + s.Frame%4)
	case character.StateDone:
		return art.FrameWin
	}
	return art.FrameIdle
}

// cursorLine renders the prompt input with a reverse-video cursor cell,
// showing a horizontal window of the input so the cursor stays visible when
// the command is longer than the screen.
func (m *Model) cursorLine(width int) string {
	const promptText = "pcl> "
	avail := width - len(promptText)
	if avail < 4 {
		avail = 4
	}
	r := m.input
	cur := m.cursor
	if cur < 0 {
		cur = 0
	}
	if cur > len(r) {
		cur = len(r)
	}
	// Slide the window left until the cursor cell fits.
	start := 0
	for start < cur && runewidth.StringWidth(string(r[start:cur])) > avail-1 {
		start++
	}

	var b strings.Builder
	b.WriteString(stylePrompt.Render(promptText))
	b.WriteString(string(r[start:cur]))
	if cur < len(r) {
		b.WriteString(styleCursor.Render(string(r[cur])))
		b.WriteString(string(r[cur+1:]))
	} else {
		b.WriteString(styleCursor.Render(" "))
	}
	return b.String()
}
