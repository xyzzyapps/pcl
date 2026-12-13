package repl

import (
	"strings"
	"testing"
)

func TestWrapDisplayWordBreak(t *testing.T) {
	lines := WrapDisplay("hello world from pcl", 10)
	if len(lines) < 2 {
		t.Fatalf("expected wrap, got %#v", lines)
	}
	for _, ln := range lines {
		if visibleWidth(ln) > 10 {
			t.Fatalf("line too wide %q (%d)", ln, visibleWidth(ln))
		}
	}
}

func TestWrapDisplayIgnoresANSI(t *testing.T) {
	s := "\033[2;3mhello world\033[0m"
	lines := WrapDisplay(s, 20)
	if len(lines) != 1 {
		t.Fatalf("short ansi string should be one line, got %#v", lines)
	}
}

func TestWrapDisplayLongToken(t *testing.T) {
	s := "abcdefghijklmnopqrstuvwxyz"
	lines := WrapDisplay(s, 10)
	if len(lines) < 2 {
		t.Fatalf("expected hard wrap, got %#v", lines)
	}
	for _, ln := range lines {
		if visibleWidth(ln) > 10 {
			t.Fatalf("hard-wrapped line too wide %q (%d)", ln, visibleWidth(ln))
		}
	}
}

// TestWrapDisplayEveryLineFits checks the cell-width contract: whatever the
// content (wide runes, combining marks, tabs, ANSI spans, emoji), no wrapped
// line exceeds the requested width. The erase bookkeeping in jobWriter relies
// on this being exact.
func TestWrapDisplayEveryLineFits(t *testing.T) {
	const width = 20
	cases := map[string]string{
		"english":    strings.Repeat("the quick brown fox jumps over ", 4),
		"wide cjk":   strings.Repeat("宽字元", 20),
		"tabs":       "col1\tcol2\tcol3\tcol4\tcol5",
		"ansi span":  "\033[2;3m" + strings.Repeat("styled reasoning text ", 6) + "\033[0m",
		"emoji":      strings.Repeat("🙂 ok ", 10),
		"combining":  "e\u0301" + strings.Repeat("e\u0301", 30),
		"mixed":      "a\t宽 \033[1mbold\033[0m 🙂 tail",
		"long token": strings.Repeat("x", 95),
	}
	for name, s := range cases {
		for _, ln := range WrapDisplay(s, width) {
			if got := visibleWidth(ln); got > width {
				t.Fatalf("%s: line %q is %d cells wide (max %d)", name, ln, got, width)
			}
		}
	}
}

func TestVisibleWidth(t *testing.T) {
	cases := []struct {
		s    string
		want int
	}{
		{"abc", 3},
		{"\033[1mabc\033[0m", 3},
		{"宽", 2},
		{"e\u0301", 1},
		{"\tx", 8 + 1},
		{"a\tb", 8 + 1},
	}
	for _, c := range cases {
		if got := visibleWidth(c.s); got != c.want {
			t.Fatalf("visibleWidth(%q) = %d, want %d", c.s, got, c.want)
		}
	}
}

func TestVisiblePartialHandlesCarriageReturn(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"plain", "plain"},
		{"download 10%\rdownload 20%", "download 20%"},
		{"100%\r50%", "50%%"},
	}
	for _, c := range cases {
		if got := visiblePartial(c.in); got != c.want {
			t.Fatalf("visiblePartial(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
