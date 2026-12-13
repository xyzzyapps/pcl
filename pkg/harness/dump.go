package harness

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"pcl/pkg/harness/art"
	"pcl/pkg/harness/termdraw"
)

// Dump renders frames of the harness to out without a real terminal, for
// headless verification (the `--dump-frames` flag). It spawns one demo agent
// (Options.DumpCommand) and prints the composed screen every frame.
func Dump(opts Options, width, height, frames int, out io.Writer) error {
	lib, err := art.Default()
	if err != nil {
		return err
	}
	if width <= 0 {
		width = 100
	}
	if height <= 0 {
		height = 30
	}
	m := newModel(opts, lib)
	m.Update(tea.WindowSizeMsg{Width: width, Height: height})

	cmd := opts.DumpCommand
	if cmd == "" {
		cmd = "p(hello from the lively shell)"
	}
	m.spawnJob(cmd)

	for i := 0; i < frames; i++ {
		m.tick(1.0 / 12.0)
		fmt.Fprintf(out, "===== frame %d/%d =====\n%s\n", i+1, frames, m.View())
	}
	return nil
}

// CharacterCells returns the character's on-screen size in cells for the given
// art library and target width (0 uses the default).
func CharacterCells(lib *art.Library, charCols int) (cols, rows int) {
	m := &Model{lib: lib, charCols: charCols}
	return m.characterSize(1 << 20)
}

// DumpSprite writes a PNG preview of every sheet's idle frame at the character's
// on-screen cell size, scaled up by zoom (nearest) so a human can inspect the
// resampling (the `--dump-sprite` flag). A checkerboard shows transparency.
func DumpSprite(path string, charCols, zoom int) error {
	lib, err := art.Default()
	if err != nil {
		return err
	}
	cols, rows := CharacterCells(lib, charCols)
	if zoom < 1 {
		zoom = 8
	}
	cw, ch := cols, rows*2
	gap := 2

	names := lib.Names()
	panels := make([]*image.RGBA, 0, len(names))
	for _, n := range names {
		sheet, ok := lib.Sheet(n)
		if !ok {
			continue
		}
		panels = append(panels, termdraw.RasterizeCanvas(sheet.Frame(art.FrameIdle), cols, rows))
	}
	if len(panels) == 0 {
		return fmt.Errorf("no sheets to dump")
	}

	totalW := len(panels)*cw + (len(panels)-1)*gap
	comp := image.NewRGBA(image.Rect(0, 0, totalW, ch))
	drawChecker(comp, 4)
	for i, p := range panels {
		drawOver(comp, p, i*(cw+gap), 0)
	}

	big := zoomImage(comp, zoom)
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := png.Encode(f, big); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "wrote sprite preview %s (%dx%d cells, %d sheets, zoom %d)\n", path, cols, rows, len(panels), zoom)
	return nil
}

func drawChecker(dst *image.RGBA, cell int) {
	b := dst.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			shade := uint8(60)
			if ((x/cell)+(y/cell))%2 == 0 {
				shade = 90
			}
			dst.SetRGBA(x, y, color.RGBA{shade, shade, shade, 255})
		}
	}
}

// drawOver composites src (premultiplied-opaque) onto dst at (ox, oy).
func drawOver(dst *image.RGBA, src *image.RGBA, ox, oy int) {
	sb := src.Bounds()
	for y := sb.Min.Y; y < sb.Max.Y; y++ {
		for x := sb.Min.X; x < sb.Max.X; x++ {
			c := src.RGBAAt(x, y)
			if c.A == 0 {
				continue
			}
			dst.SetRGBA(ox+x, oy+y, c)
		}
	}
}

// zoomImage scales src up by an integer factor with nearest-neighbour.
func zoomImage(src *image.RGBA, zoom int) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx()*zoom, b.Dy()*zoom))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			c := src.RGBAAt(b.Min.X+x, b.Min.Y+y)
			for dy := 0; dy < zoom; dy++ {
				for dx := 0; dx < zoom; dx++ {
					dst.SetRGBA(x*zoom+dx, y*zoom+dy, c)
				}
			}
		}
	}
	return dst
}
