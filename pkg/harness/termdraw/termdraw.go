// Package termdraw converts pixel-art images into terminal cells.
//
// The primary mode renders two vertically stacked source pixels into a single
// cell using the lower-half-block glyph (U+2584): the upper pixel becomes the
// cell background, the lower pixel the foreground. With truecolor SGR this
// reproduces the sprite at roughly square pixel aspect (a terminal cell is
// about twice as tall as it is wide, so a half-block cell is about square).
//
// Downscaling uses an area average (box filter) with premultiplied alpha and an
// alpha threshold, so a large sprite shrunk into a few cells stays clean
// instead of aliasing. Upscaling is nearest-neighbour, so pixel art stays
// blocky and crisp.
//
// A monochrome ASCII fallback is provided for terminals without truecolor.
//
// The package depends only on image/color so it can be unit-tested without a
// terminal.
package termdraw

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"strings"
)

// Mode selects how pixels are turned into cells.
type Mode int

const (
	// ModeHalfBlock renders truecolor half blocks (2 pixels per cell).
	ModeHalfBlock Mode = iota
	// ModeASCII renders a monochrome luminance ramp (1 pixel per cell).
	ModeASCII
)

// Glyphs used by the half-block renderer.
const (
	lowerHalf = '\u2584' // ▄
	upperHalf = '\u2580' // ▀
)

// asciiRamp maps luminance (0..1, dark to bright) to a glyph.
const asciiRamp = " .:-=+*#%@"

// alphaThreshold is the coverage above which a resampled pixel stays opaque.
const alphaThreshold = 0.5

// Cell is one terminal cell holding up to two source pixels.
type Cell struct {
	Upper, Lower       color.RGBA
	UpperSet, LowerSet bool // true when the source pixel is opaque
}

// RasterizeCanvas fits img into a cols x (rows*2) pixel canvas and returns it.
// This is the pixel grid behind Rasterize's cells: the image is scaled
// (area-averaged when shrinking, nearest when growing) preserving aspect ratio
// and centred, so it never distorts.
func RasterizeCanvas(img *image.RGBA, cols, rows int) *image.RGBA {
	if cols <= 0 || rows <= 0 || img == nil {
		return nil
	}
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil
	}
	pxW, pxH := cols, rows*2
	newW, newH := fitSize(srcW, srcH, pxW, pxH)
	small := resample(img, newW, newH)
	canvas := image.NewRGBA(image.Rect(0, 0, pxW, pxH))
	offX := (pxW - newW) / 2
	offY := (pxH - newH) / 2
	for y := 0; y < newH; y++ {
		for x := 0; x < newW; x++ {
			canvas.SetRGBA(offX+x, offY+y, small.RGBAAt(x, y))
		}
	}
	return canvas
}

// Rasterize fits img into a cols x rows cell box and returns the cells. Cells
// are returned row-major, rows[len(cells)].
func Rasterize(img *image.RGBA, cols, rows int) [][]Cell {
	canvas := RasterizeCanvas(img, cols, rows)
	if canvas == nil {
		return nil
	}
	out := make([][]Cell, rows)
	for cy := 0; cy < rows; cy++ {
		row := make([]Cell, cols)
		for cx := 0; cx < cols; cx++ {
			up := canvas.RGBAAt(cx, cy*2)
			lo := canvas.RGBAAt(cx, cy*2+1)
			row[cx] = Cell{
				Upper:    up,
				UpperSet: up.A > 0,
				Lower:    lo,
				LowerSet: lo.A > 0,
			}
		}
		out[cy] = row
	}
	return out
}

// Glyph returns the rune, foreground and background colours for a cell and
// whether the cell draws anything.
func (c Cell) Glyph() (r rune, fg, bg color.RGBA, hasFG, hasBG bool) {
	switch {
	case c.UpperSet && c.LowerSet:
		return lowerHalf, c.Lower, c.Upper, true, true
	case c.UpperSet:
		return upperHalf, c.Upper, color.RGBA{}, true, false
	case c.LowerSet:
		return lowerHalf, c.Lower, color.RGBA{}, true, false
	default:
		return ' ', color.RGBA{}, color.RGBA{}, false, false
	}
}

// Sprite is a pre-rendered block of terminal text ready to be placed on screen.
type Sprite struct {
	Rows []string // one styled string per cell row
	W    int      // width in cells
	H    int      // height in cells
	Mode Mode
}

// Render converts img into a Sprite of the given cell size.
func Render(img *image.RGBA, cols, rows int, mode Mode) Sprite {
	if cols <= 0 || rows <= 0 || img == nil {
		return Sprite{W: cols, H: rows, Mode: mode}
	}
	if mode == ModeASCII {
		return renderASCII(img, cols, rows)
	}
	return renderHalfBlock(img, cols, rows)
}

func renderHalfBlock(img *image.RGBA, cols, rows int) Sprite {
	cells := Rasterize(img, cols, rows)
	if cells == nil {
		return Sprite{W: cols, H: rows, Mode: ModeHalfBlock}
	}
	lines := make([]string, len(cells))
	for y, row := range cells {
		var b strings.Builder
		for _, cell := range row {
			r, fg, bg, hasFG, hasBG := cell.Glyph()
			if !hasFG && !hasBG {
				b.WriteString("\x1b[0m ")
				continue
			}
			if hasFG {
				fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm", fg.R, fg.G, fg.B)
			} else {
				b.WriteString("\x1b[39m")
			}
			if hasBG {
				fmt.Fprintf(&b, "\x1b[48;2;%d;%d;%dm", bg.R, bg.G, bg.B)
			} else {
				b.WriteString("\x1b[49m")
			}
			b.WriteRune(r)
		}
		b.WriteString("\x1b[0m")
		lines[y] = b.String()
	}
	return Sprite{Rows: lines, W: cols, H: rows, Mode: ModeHalfBlock}
}

// renderASCII downsamples img to one luminance glyph per cell.
func renderASCII(img *image.RGBA, cols, rows int) Sprite {
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return Sprite{W: cols, H: rows, Mode: ModeASCII}
	}
	newW, newH := fitSize(srcW, srcH, cols, rows)
	small := resample(img, newW, newH)
	offX := (cols - newW) / 2
	offY := (rows - newH) / 2

	lines := make([]string, rows)
	for cy := 0; cy < rows; cy++ {
		var sb strings.Builder
		for cx := 0; cx < cols; cx++ {
			if cx < offX || cx >= offX+newW || cy < offY || cy >= offY+newH {
				sb.WriteByte(' ')
				continue
			}
			c := small.RGBAAt(cx-offX, cy-offY)
			if c.A == 0 {
				sb.WriteByte(' ')
				continue
			}
			sb.WriteByte(asciiRamp[luminanceIndex(c)])
		}
		lines[cy] = sb.String()
	}
	return Sprite{Rows: lines, W: cols, H: rows, Mode: ModeASCII}
}

// fitSize returns the size that fits (srcW x srcH) into (boxW x boxH) preserving
// aspect ratio, at least 1x1.
func fitSize(srcW, srcH, boxW, boxH int) (int, int) {
	scale := math.Min(float64(boxW)/float64(srcW), float64(boxH)/float64(srcH))
	w := int(float64(srcW)*scale + 0.5)
	h := int(float64(srcH)*scale + 0.5)
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return w, h
}

// resample produces a (dw x dh) image from src. Shrinking area-averages with
// premultiplied alpha and thresholds coverage; growing samples nearest.
func resample(src *image.RGBA, dw, dh int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if dw <= 0 || dh <= 0 || sw <= 0 || sh <= 0 {
		return dst
	}
	growing := dw >= sw && dh >= sh
	for dy := 0; dy < dh; dy++ {
		sy0 := float64(dy) * float64(sh) / float64(dh)
		sy1 := float64(dy+1) * float64(sh) / float64(dh)
		for dx := 0; dx < dw; dx++ {
			sx0 := float64(dx) * float64(sw) / float64(dw)
			sx1 := float64(dx+1) * float64(sw) / float64(dw)
			if growing {
				sx := clampInt(b.Min.X+int((sx0+sx1)/2), b.Min.X, b.Max.X-1)
				sy := clampInt(b.Min.Y+int((sy0+sy1)/2), b.Min.Y, b.Max.Y-1)
				dst.SetRGBA(dx, dy, src.RGBAAt(sx, sy))
				continue
			}
			var sumR, sumG, sumB, sumA, wsum float64
			for sy := int(math.Floor(sy0)); sy < int(math.Ceil(sy1)); sy++ {
				oy := overlap(sy0, sy1, float64(sy))
				if oy <= 0 {
					continue
				}
				for sx := int(math.Floor(sx0)); sx < int(math.Ceil(sx1)); sx++ {
					ox := overlap(sx0, sx1, float64(sx))
					if ox <= 0 {
						continue
					}
					w := ox * oy
					c := src.RGBAAt(clampInt(b.Min.X+sx, b.Min.X, b.Max.X-1), clampInt(b.Min.Y+sy, b.Min.Y, b.Max.Y-1))
					af := float64(c.A) / 255
					sumR += float64(c.R) * af * w
					sumG += float64(c.G) * af * w
					sumB += float64(c.B) * af * w
					sumA += af * w
					wsum += w
				}
			}
			if wsum == 0 || sumA == 0 {
				continue
			}
			if sumA/wsum < alphaThreshold {
				continue
			}
			dst.SetRGBA(dx, dy, color.RGBA{
				R: clampByte(sumR / sumA),
				G: clampByte(sumG / sumA),
				B: clampByte(sumB / sumA),
				A: 255,
			})
		}
	}
	return dst
}

// overlap is the length of the intersection of [a0,a1] with the unit cell [x,x+1].
func overlap(a0, a1, x float64) float64 {
	lo := math.Max(a0, x)
	hi := math.Min(a1, x+1)
	if hi <= lo {
		return 0
	}
	return hi - lo
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func luminanceIndex(c color.RGBA) int {
	l := (0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)) / 255.0
	i := int(l * float64(len(asciiRamp)-1))
	if i < 0 {
		i = 0
	}
	if i >= len(asciiRamp) {
		i = len(asciiRamp) - 1
	}
	return i
}

// DetectMode picks a render mode from the environment. Truecolor is assumed
// when COLORTERM advertises it, or when TERM ends in -truecolor/-direct.
// NO_COLOR forces the ASCII fallback.
func DetectMode() Mode {
	if os.Getenv("NO_COLOR") != "" {
		return ModeASCII
	}
	ct := strings.ToLower(os.Getenv("COLORTERM"))
	if strings.Contains(ct, "truecolor") || strings.Contains(ct, "24bit") {
		return ModeHalfBlock
	}
	term := strings.ToLower(os.Getenv("TERM"))
	if strings.Contains(term, "truecolor") || strings.Contains(term, "direct") {
		return ModeHalfBlock
	}
	if os.Getenv("WT_SESSION") != "" {
		return ModeHalfBlock
	}
	if strings.Contains(os.Getenv("TERM_PROGRAM"), "vscode") {
		return ModeHalfBlock
	}
	return ModeHalfBlock // optimistic default; colours degrade gracefully
}
