package termdraw

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

func newRGBA(w, h int, set func(x, y int) color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, set(x, y))
		}
	}
	return img
}

var (
	red     = color.RGBA{255, 0, 0, 255}
	green   = color.RGBA{0, 255, 0, 255}
	blue    = color.RGBA{0, 0, 255, 255}
	white   = color.RGBA{255, 255, 255, 255}
	black   = color.RGBA{0, 0, 0, 255}
	yellow  = color.RGBA{255, 255, 0, 255}
	magenta = color.RGBA{255, 0, 255, 255}
	cyan    = color.RGBA{0, 255, 255, 255}
)

// fixture returns a 2x4 source whose exact scale-1 mapping into a 2x2 cell box
// is known.
func fixture() *image.RGBA {
	rows := [][]color.RGBA{
		{red, green},
		{blue, white},
		{black, yellow},
		{magenta, cyan},
	}
	return newRGBA(2, 4, func(x, y int) color.RGBA { return rows[y][x] })
}

func TestRasterizeExactHalfBlockMapping(t *testing.T) {
	cells := Rasterize(fixture(), 2, 2)
	if len(cells) != 2 || len(cells[0]) != 2 {
		t.Fatalf("cells shape = %dx%d, want 2x2", len(cells[0]), len(cells))
	}
	checks := []struct {
		cx, cy       int
		up, lo       color.RGBA
		upSet, loSet bool
	}{
		{0, 0, red, blue, true, true},
		{1, 0, green, white, true, true},
		{0, 1, black, magenta, true, true},
		{1, 1, yellow, cyan, true, true},
	}
	for _, c := range checks {
		cell := cells[c.cy][c.cx]
		if cell.Upper != c.up || cell.Lower != c.lo || cell.UpperSet != c.upSet || cell.LowerSet != c.loSet {
			t.Fatalf("cell(%d,%d) = %+v, want upper %v lower %v", c.cx, c.cy, cell, c.up, c.lo)
		}
	}
}

func TestGlyphTransparency(t *testing.T) {
	cases := []struct {
		cell                 Cell
		wantRune             rune
		hasFG, hasBG         bool
		fgIsLower, bgIsUpper bool
	}{
		{Cell{Upper: red, Lower: blue, UpperSet: true, LowerSet: true}, lowerHalf, true, true, true, true},
		{Cell{Upper: red, UpperSet: true}, upperHalf, true, false, false, false},
		{Cell{Lower: blue, LowerSet: true}, lowerHalf, true, false, true, false},
		{Cell{}, ' ', false, false, false, false},
	}
	for i, c := range cases {
		r, fg, bg, hasFG, hasBG := c.cell.Glyph()
		if r != c.wantRune || hasFG != c.hasFG || hasBG != c.hasBG {
			t.Fatalf("case %d: glyph=%q hasFG=%v hasBG=%v", i, r, hasFG, hasBG)
		}
		if c.fgIsLower && fg != c.cell.Lower {
			t.Fatalf("case %d: fg=%v want lower %v", i, fg, c.cell.Lower)
		}
		if c.bgIsUpper && bg != c.cell.Upper {
			t.Fatalf("case %d: bg=%v want upper %v", i, bg, c.cell.Upper)
		}
	}
}

func TestRenderHalfBlockEmitsColorsAndGlyph(t *testing.T) {
	sp := Render(fixture(), 2, 2, ModeHalfBlock)
	if sp.W != 2 || sp.H != 2 || len(sp.Rows) != 2 {
		t.Fatalf("sprite = %dx%d rows=%d, want 2x2/2", sp.W, sp.H, len(sp.Rows))
	}
	row0 := sp.Rows[0]
	if !strings.Contains(row0, "\x1b[38;2;0;0;255m") { // fg = lower = blue
		t.Fatalf("row0 missing lower fg: %q", row0)
	}
	if !strings.Contains(row0, "\x1b[48;2;255;0;0m") { // bg = upper = red
		t.Fatalf("row0 missing upper bg: %q", row0)
	}
	if !strings.ContainsRune(row0, lowerHalf) {
		t.Fatalf("row0 missing lower-half glyph: %q", row0)
	}
	if !strings.HasSuffix(row0, "\x1b[0m") {
		t.Fatalf("row0 missing reset: %q", row0)
	}
}

func TestRenderASCIIRamp(t *testing.T) {
	img := newRGBA(2, 2, func(x, y int) color.RGBA {
		if x == 0 {
			return white
		}
		return black
	})
	sp := Render(img, 2, 2, ModeASCII)
	if len(sp.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(sp.Rows))
	}
	if !strings.HasPrefix(sp.Rows[0], "@") {
		t.Fatalf("white cell = %q, want leading '@'", sp.Rows[0])
	}
	if sp.Rows[0][1] != ' ' {
		t.Fatalf("black cell = %q, want space", sp.Rows[0])
	}
}

func TestRenderGuardsEmpty(t *testing.T) {
	if sp := Render(nil, 3, 3, ModeHalfBlock); len(sp.Rows) != 0 {
		t.Fatalf("nil image produced rows: %v", sp.Rows)
	}
	if sp := Render(fixture(), 0, 0, ModeHalfBlock); len(sp.Rows) != 0 {
		t.Fatalf("zero box produced rows: %v", sp.Rows)
	}
}

func TestRasterizeFitsPreservingAspect(t *testing.T) {
	// A tall image (1x8) into a 4x2 cell box (pixel canvas 4x4) must letterbox
	// horizontally: scale = min(4/1, 4/8) = 0.5 -> newW=1 (rounded from 0.5),
	// newH=4.
	cells := Rasterize(newRGBA(1, 8, func(x, y int) color.RGBA { return white }), 4, 2)
	if len(cells) != 2 || len(cells[0]) != 4 {
		t.Fatalf("shape = %dx%d", len(cells[0]), len(cells))
	}
	set := 0
	for _, row := range cells {
		for _, c := range row {
			if c.UpperSet {
				set++
			}
			if c.LowerSet {
				set++
			}
		}
	}
	if set == 0 {
		t.Fatalf("expected some pixels drawn")
	}
}

func TestDetectMode(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("COLORTERM", "truecolor")
	if got := DetectMode(); got != ModeASCII {
		t.Fatalf("NO_COLOR mode = %v, want ASCII", got)
	}
	t.Setenv("NO_COLOR", "")
	t.Setenv("COLORTERM", "truecolor")
	if got := DetectMode(); got != ModeHalfBlock {
		t.Fatalf("COLORTERM mode = %v, want half-block", got)
	}
}
