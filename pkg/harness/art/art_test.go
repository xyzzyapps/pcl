package art

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
	"testing/fstest"

	"pcl/pkg/harness/termdraw"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 10), uint8(y * 10), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestDefaultLoadsShippedSheets(t *testing.T) {
	lib, err := Default()
	if err != nil {
		t.Fatalf("Default: %v", err)
	}
	names := lib.Names()
	if len(names) < 5 {
		t.Fatalf("sheets = %v, want at least 5", names)
	}
	for _, want := range []string{"cyborg", "demon", "duke", "ghost", "skeleton"} {
		sheet, ok := lib.Sheet(want)
		if !ok {
			t.Fatalf("missing sheet %q", want)
		}
		for _, f := range []Frame{FrameIdle, FrameWalk0, FrameWalk1, FrameWalk2, FrameWalk3, FrameWin} {
			if !sheet.Has(f) {
				t.Fatalf("sheet %q missing frame %s", want, f.Name())
			}
		}
	}
	if sz := lib.Size(); sz.X == 0 || sz.Y == 0 {
		t.Fatalf("art size = %v, want non-zero", sz)
	}
}

func TestAtWrapsRoundRobin(t *testing.T) {
	lib, err := Default()
	if err != nil {
		t.Fatalf("Default: %v", err)
	}
	n := len(lib.Names())
	first, _ := lib.At(0)
	wrapped, _ := lib.At(n)
	back, _ := lib.At(-1)
	if first.Name != wrapped.Name {
		t.Fatalf("At(0)=%s At(%d)=%s, want equal", first.Name, n, wrapped.Name)
	}
	last, _ := lib.At(n - 1)
	if back.Name != last.Name {
		t.Fatalf("At(-1)=%s, want %s", back.Name, last.Name)
	}
}

func TestCacheRendersRequestedSize(t *testing.T) {
	lib, err := Default()
	if err != nil {
		t.Fatalf("Default: %v", err)
	}
	c := NewCache(lib, termdraw.ModeHalfBlock)
	sp := c.Sprite("duke", FrameWalk0, 9, 6)
	if sp.W != 9 || sp.H != 6 || len(sp.Rows) != 6 {
		t.Fatalf("sprite = %dx%d rows=%d, want 9x6/6", sp.W, sp.H, len(sp.Rows))
	}
	// A second request is served from the cache (same slice header).
	if got := c.Sprite("duke", FrameWalk0, 9, 6); len(got.Rows) != 6 {
		t.Fatalf("cached sprite rows = %d", len(got.Rows))
	}
}

func TestFrameFallbackToIdle(t *testing.T) {
	fsys := fstest.MapFS{
		"only/idle.png": &fstest.MapFile{Data: pngBytes(t, 4, 4)},
	}
	lib, err := Load(fsys)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	sheet, ok := lib.Sheet("only")
	if !ok {
		t.Fatalf("sheet missing")
	}
	if sheet.Has(FrameWin) {
		t.Fatalf("sheet should not have win frame")
	}
	if !sheet.Has(FrameIdle) {
		t.Fatalf("sheet should have idle frame")
	}
	c := NewCache(lib, termdraw.ModeHalfBlock)
	sp := c.Sprite("only", FrameWin, 2, 2)
	if len(sp.Rows) != 2 {
		t.Fatalf("fallback sprite rows = %d, want 2", len(sp.Rows))
	}
}

func TestLoadEmptyRootErrors(t *testing.T) {
	if _, err := Load(fstest.MapFS{}); err == nil {
		t.Fatalf("Load(empty) = nil error, want error")
	}
}

func TestUnknownSheetReturnsEmptySprite(t *testing.T) {
	lib, err := Default()
	if err != nil {
		t.Fatalf("Default: %v", err)
	}
	c := NewCache(lib, termdraw.ModeHalfBlock)
	if _, ok := c.lib.Sheet("nope"); ok {
		t.Fatalf("unexpected sheet")
	}
	sp := c.Sprite("nope", FrameIdle, 2, 2)
	if len(sp.Rows) != 0 {
		t.Fatalf("unknown sheet rows = %d, want 0", len(sp.Rows))
	}
}
