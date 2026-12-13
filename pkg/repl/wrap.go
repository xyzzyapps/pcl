package repl

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

// tabWidth is the tab stop interval used by terminals.
const tabWidth = 8

// WrapDisplay word-wraps s to width display cells, ignoring ANSI CSI sequences
// so escape codes do not count toward width or split across lines. Width is
// measured in terminal cells: wide runes (CJK, emoji) count double, combining
// marks count zero and tabs advance to the next tab stop.
func WrapDisplay(s string, width int) []string {
	if width < 8 {
		width = 8
	}
	if s == "" {
		return []string{""}
	}
	var lines []string
	for _, para := range strings.Split(s, "\n") {
		lines = append(lines, wrapParagraph(para, width)...)
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

func wrapParagraph(s string, width int) []string {
	if cellWidth(s) <= width {
		return []string{s}
	}
	var lines []string
	var buf []byte
	col := 0
	breakAt := -1 // offset in buf just past the last space

	// cut emits the current buffer as a line (breaking at the last space when
	// possible) and keeps the remainder for the next line.
	cut := func() {
		offset := len(buf)
		if breakAt > 0 {
			offset = breakAt
		}
		lines = append(lines, strings.TrimRightFunc(string(buf[:offset]), unicode.IsSpace))
		rest := buf[offset:]
		for len(rest) > 0 && rest[0] == ' ' {
			rest = rest[1:]
		}
		buf = append([]byte(nil), rest...)
		col = cellWidth(string(buf))
		breakAt = -1
	}

	i := 0
	for i < len(s) {
		if s[i] == '\x1b' {
			j := skipANSI(s, i)
			buf = append(buf, s[i:j]...)
			i = j
			continue
		}
		if s[i] == '\t' {
			tw := tabWidth - col%tabWidth
			if col+tw > width && col > 0 {
				cut()
				continue
			}
			buf = append(buf, '\t')
			col += tw
			i++
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		rw := runewidth.RuneWidth(r)
		if rw < 0 {
			rw = 0 // control characters do not advance the cursor
		}
		if col+rw > width && col > 0 {
			cut()
			continue
		}
		buf = append(buf, s[i:i+sz]...)
		if r == ' ' {
			breakAt = len(buf)
		}
		col += rw
		i += sz
	}
	if len(buf) > 0 {
		lines = append(lines, string(buf))
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

// skipANSI returns the index just past an ANSI escape sequence starting at i.
func skipANSI(s string, i int) int {
	if i >= len(s) || s[i] != '\x1b' {
		return i
	}
	i++
	if i < len(s) && s[i] == '[' {
		i++
		for i < len(s) {
			c := s[i]
			i++
			if c >= '@' && c <= '~' {
				break
			}
		}
	}
	return i
}

// cellWidth returns the display width of s in terminal cells.
func cellWidth(s string) int {
	col := 0
	for i := 0; i < len(s); {
		if s[i] == '\x1b' {
			i = skipANSI(s, i)
			continue
		}
		if s[i] == '\t' {
			col += tabWidth - col%tabWidth
			i++
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		if w := runewidth.RuneWidth(r); w > 0 {
			col += w
		}
		i += sz
	}
	return col
}

func visibleWidth(s string) int { return cellWidth(s) }
