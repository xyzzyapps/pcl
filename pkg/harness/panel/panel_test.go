package panel

import (
	"strings"
	"testing"
)

func newTestPanel(t *testing.T, w, h int) *Panel {
	t.Helper()
	p := New("test", 10)
	p.SetSize(w, h)
	return p
}

func TestWriteSplitsLinesAndStripsCR(t *testing.T) {
	p := New("t", 0)
	_, _ = p.Write([]byte("one\r\ntwo\nthree"))
	if got := p.Len(); got != 2 {
		t.Fatalf("committed lines = %d, want 2 (three is trailing)", got)
	}
	p.Flush()
	if got := p.Len(); got != 3 {
		t.Fatalf("after flush lines = %d, want 3", got)
	}
	if p.lines[0] != "one" || p.lines[1] != "two" || p.lines[2] != "three" {
		t.Fatalf("lines = %q", p.lines)
	}
}

func TestTrailingVisibleAtTail(t *testing.T) {
	p := New("t", 0)
	p.SetSize(20, 5)
	_, _ = p.Write([]byte("done\npartial"))
	view := p.View()
	if len(view) != 2 || view[1] != "partial" {
		t.Fatalf("view = %q, want [done partial]", view)
	}
	if !p.Following() {
		t.Fatalf("should be following tail")
	}
}

func TestViewWindowAtTail(t *testing.T) {
	p := newTestPanel(t, 20, 3)
	_, _ = p.Write([]byte("l1\nl2\nl3\nl4\nl5\n"))
	view := p.View()
	want := []string{"l3", "l4", "l5"}
	if strings.Join(view, ",") != strings.Join(want, ",") {
		t.Fatalf("view = %q, want %q", view, want)
	}
}

func TestScrollUpClampsAndPages(t *testing.T) {
	p := newTestPanel(t, 20, 3)
	_, _ = p.Write([]byte("l1\nl2\nl3\nl4\nl5\n"))
	p.ScrollUp(1)
	if got := p.View(); strings.Join(got, ",") != "l2,l3,l4" {
		t.Fatalf("after ScrollUp view = %q", got)
	}
	if p.Following() {
		t.Fatalf("should not be following after scroll")
	}
	p.ScrollTop()
	if got := p.View(); strings.Join(got, ",") != "l1,l2,l3" {
		t.Fatalf("after ScrollTop view = %q", got)
	}
	p.ScrollDown(99)
	if got := p.View(); strings.Join(got, ",") != "l3,l4,l5" {
		t.Fatalf("after ScrollDown view = %q", got)
	}
	if !p.Following() {
		t.Fatalf("should be following after scroll to bottom")
	}
	p.PageUp()
	if p.Following() {
		t.Fatalf("PageUp should scroll away from tail")
	}
	p.PageDown()
	if !p.Following() {
		t.Fatalf("PageDown should return to tail")
	}
}

func TestScrollStableWhileNewLinesArrive(t *testing.T) {
	p := newTestPanel(t, 20, 3)
	_, _ = p.Write([]byte("l1\nl2\nl3\nl4\nl5\n"))
	p.ScrollUp(2)
	if got := p.View(); strings.Join(got, ",") != "l1,l2,l3" {
		t.Fatalf("view before = %q", got)
	}
	_, _ = p.Write([]byte("l6\n"))
	// The viewed window must stay on l1..l3 as new lines land below.
	if got := p.View(); strings.Join(got, ",") != "l1,l2,l3" {
		t.Fatalf("view after append = %q, want stable l1,l2,l3", got)
	}
}

func TestCapacityDropsOldest(t *testing.T) {
	p := New("t", 3)
	p.SetSize(20, 10)
	for _, l := range []string{"a", "b", "c", "d", "e"} {
		p.AppendLine(l)
	}
	if p.Len() != 3 {
		t.Fatalf("len = %d, want 3", p.Len())
	}
	view := p.View()
	if strings.Join(view, ",") != "c,d,e" {
		t.Fatalf("view = %q, want c,d,e", view)
	}
}

func TestResetClearsState(t *testing.T) {
	p := newTestPanel(t, 20, 3)
	_, _ = p.Write([]byte("a\nb\nc\nd\n"))
	p.ScrollTop()
	p.Reset()
	if p.Len() != 0 || !p.Following() {
		t.Fatalf("reset left len=%d following=%v", p.Len(), p.Following())
	}
	if got := p.View(); len(got) != 0 {
		t.Fatalf("reset view = %q, want empty", got)
	}
}

func TestViewEmptyWhenNoSize(t *testing.T) {
	p := New("t", 0)
	_, _ = p.Write([]byte("x\n"))
	if got := p.View(); got != nil {
		t.Fatalf("view = %q, want nil for zero size", got)
	}
}

func TestTitle(t *testing.T) {
	p := New("hello", 0)
	if p.Title() != "hello" {
		t.Fatalf("title = %q", p.Title())
	}
	p.SetTitle("bye")
	if p.Title() != "bye" {
		t.Fatalf("title = %q", p.Title())
	}
}
