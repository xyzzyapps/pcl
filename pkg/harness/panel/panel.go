// Package panel implements a bounded scrollback buffer with a scrollable
// viewport: the little shell window that sits beside each character.
//
// A panel is a plain data structure (no styling). It accumulates output lines,
// keeps only the most recent Max lines, tracks how far the user has scrolled up
// from the tail, and reports the visible window for a given cell size. It
// implements io.Writer so it can be a command's output sink directly.
package panel

import (
	"strings"
	"sync"
)

// DefaultMax is the default scrollback capacity in lines.
const DefaultMax = 2000

// Panel is a scrollback buffer plus viewport scroll state.
type Panel struct {
	mu       sync.Mutex
	title    string
	max      int
	lines    []string
	trailing string // in-progress line (no newline yet)
	width    int
	height   int
	offset   int // lines scrolled up from the tail; 0 = following the tail
}

// New creates a panel with the given title and scrollback capacity (<=0 uses
// DefaultMax).
func New(title string, max int) *Panel {
	if max <= 0 {
		max = DefaultMax
	}
	return &Panel{title: title, max: max}
}

// Title returns the panel title.
func (p *Panel) Title() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.title
}

// SetTitle replaces the panel title.
func (p *Panel) SetTitle(t string) {
	p.mu.Lock()
	p.title = t
	p.mu.Unlock()
}

// SetSize sets the viewport size in cells.
func (p *Panel) SetSize(w, h int) {
	p.mu.Lock()
	p.width, p.height = w, h
	p.clampLocked()
	p.mu.Unlock()
}

// Width and Height return the viewport size in cells.
func (p *Panel) Width() int  { p.mu.Lock(); defer p.mu.Unlock(); return p.width }
func (p *Panel) Height() int { p.mu.Lock(); defer p.mu.Unlock(); return p.height }

// Write implements io.Writer, splitting input into lines at '\n'. A '\r' is
// trimmed from line ends (CRLF input). Incomplete data stays as the trailing
// line until a newline arrives or Flush is called.
func (p *Panel) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.trailing + string(b)
	p.trailing = ""
	for {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			p.trailing = s
			break
		}
		p.appendLocked(strings.TrimRight(s[:i], "\r"))
		s = s[i+1:]
	}
	return len(b), nil
}

// AppendLine adds one complete line (no newline required).
func (p *Panel) AppendLine(line string) {
	p.mu.Lock()
	p.appendLocked(strings.TrimRight(line, "\r\n"))
	p.mu.Unlock()
}

// Flush commits any trailing partial line as a complete line.
func (p *Panel) Flush() {
	p.mu.Lock()
	if p.trailing != "" {
		p.appendLocked(strings.TrimRight(p.trailing, "\r"))
		p.trailing = ""
	}
	p.mu.Unlock()
}

// Reset clears the buffer and scroll state, keeping the title and capacity.
func (p *Panel) Reset() {
	p.mu.Lock()
	p.lines = nil
	p.trailing = ""
	p.offset = 0
	p.mu.Unlock()
}

func (p *Panel) appendLocked(line string) {
	p.lines = append(p.lines, line)
	if len(p.lines) > p.max {
		drop := len(p.lines) - p.max
		p.lines = append(p.lines[:0], p.lines[drop:]...)
	}
	if p.offset > 0 {
		p.offset++ // keep the viewed content stable as new lines arrive
		p.clampLocked()
	}
}

// Len returns the number of committed lines (excluding the trailing line).
func (p *Panel) Len() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.lines)
}

// Following reports whether the view is pinned to the tail.
func (p *Panel) Following() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.offset == 0
}

// totalLocked counts committed lines plus a non-empty trailing line.
func (p *Panel) totalLocked() int {
	n := len(p.lines)
	if p.trailing != "" {
		n++
	}
	return n
}

// maxOffsetLocked is the largest useful scroll offset for the current size.
func (p *Panel) maxOffsetLocked() int {
	total := p.totalLocked()
	if p.height <= 0 || total <= p.height {
		return 0
	}
	return total - p.height
}

func (p *Panel) clampLocked() {
	if p.offset < 0 {
		p.offset = 0
	}
	if m := p.maxOffsetLocked(); p.offset > m {
		p.offset = m
	}
}

// allLinesLocked returns committed lines plus the trailing line, if any.
func (p *Panel) allLinesLocked() []string {
	if p.trailing == "" {
		return p.lines
	}
	out := make([]string, 0, len(p.lines)+1)
	out = append(out, p.lines...)
	out = append(out, p.trailing)
	return out
}

// View returns the visible lines for the current size, top to bottom.
func (p *Panel) View() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.height <= 0 || p.width <= 0 {
		return nil
	}
	all := p.allLinesLocked()
	end := len(all) - p.offset
	if end < 0 {
		end = 0
	}
	if end > len(all) {
		end = len(all)
	}
	start := end - p.height
	if start < 0 {
		start = 0
	}
	win := make([]string, 0, end-start)
	win = append(win, all[start:end]...)
	return win
}

// ScrollUp moves the view up (toward older lines) by n lines.
func (p *Panel) ScrollUp(n int) {
	p.mu.Lock()
	p.offset += n
	p.clampLocked()
	p.mu.Unlock()
}

// ScrollDown moves the view down (toward newer lines) by n lines.
func (p *Panel) ScrollDown(n int) {
	p.mu.Lock()
	p.offset -= n
	p.clampLocked()
	p.mu.Unlock()
}

// ScrollTop jumps to the oldest line.
func (p *Panel) ScrollTop() {
	p.mu.Lock()
	p.offset = p.maxOffsetLocked()
	p.mu.Unlock()
}

// ScrollBottom jumps to the tail and resumes following.
func (p *Panel) ScrollBottom() {
	p.mu.Lock()
	p.offset = 0
	p.mu.Unlock()
}

// PageUp and PageDown scroll by a viewport height.
func (p *Panel) PageUp()   { p.ScrollUp(max(1, p.Height()-1)) }
func (p *Panel) PageDown() { p.ScrollDown(max(1, p.Height()-1)) }
