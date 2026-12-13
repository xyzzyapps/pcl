package imgterm

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

func fixture() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 4, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 4; x++ {
			if x == y%4 {
				img.SetRGBA(x, y, color.RGBA{255, 0, 0, 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{0, 0, 0, 0})
			}
		}
	}
	return img
}

func TestDetect(t *testing.T) {
	clear := func() {
		for _, k := range []string{"TERM", "TERM_PROGRAM", "KITTY_WINDOW_ID", "WT_SESSION"} {
			t.Setenv(k, "")
		}
	}
	clear()
	t.Setenv("WT_SESSION", "abc")
	if got := Detect(); got != Sixel {
		t.Fatalf("WT_SESSION -> %v, want sixel", got)
	}
	clear()
	t.Setenv("KITTY_WINDOW_ID", "1")
	if got := Detect(); got != Kitty {
		t.Fatalf("KITTY_WINDOW_ID -> %v, want kitty", got)
	}
	clear()
	t.Setenv("TERM_PROGRAM", "WezTerm")
	if got := Detect(); got != ITerm2 {
		t.Fatalf("WezTerm -> %v, want iterm2", got)
	}
	clear()
	if got := Detect(); got != None {
		t.Fatalf("empty env -> %v, want none", got)
	}
}

func TestEncodeSixel(t *testing.T) {
	s := EncodeSixel(fixture(), color.RGBA{30, 30, 30, 255})
	if !strings.HasPrefix(s, "\x1bPq") {
		t.Fatalf("sixel missing DCS header: %q", s[:min(12, len(s))])
	}
	if !strings.HasSuffix(s, "\x1b\\") {
		t.Fatalf("sixel missing ST terminator")
	}
	if !strings.Contains(s, "#0;2;") {
		t.Fatalf("sixel missing palette definition")
	}
	if !strings.Contains(s, "-") {
		t.Fatalf("sixel missing band separator")
	}
}

func TestEncodeITerm2AndKitty(t *testing.T) {
	it := EncodeITerm2(fixture())
	if !strings.HasPrefix(it, "\x1b]1337;File=inline=1") || !strings.HasSuffix(it, "\x07") {
		t.Fatalf("bad iterm2 sequence: %q", it[:min(40, len(it))])
	}
	ki := EncodeKitty(fixture())
	if !strings.Contains(ki, "\x1b_Ga=T,f=100,m=") || !strings.Contains(ki, "\x1b\\") {
		t.Fatalf("bad kitty sequence: %q", ki[:min(40, len(ki))])
	}
}

func TestEncodeNoneAndNil(t *testing.T) {
	if got := Encode(None, fixture(), color.RGBA{}); got != "" {
		t.Fatalf("None -> %q, want empty", got)
	}
	if got := EncodeSixel(nil, color.RGBA{}); got != "" {
		t.Fatalf("nil image -> %q, want empty", got)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
