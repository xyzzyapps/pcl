// Package art loads the character sprite sheets and caches their rendered
// terminal form.
//
// A sheet is a folder of PNG frames on a fixed art grid (18x24, like the
// source project). Frames are decoded once; the terminal rendering is cached
// per (sheet, frame, cell size, mode) so animation is cheap.
//
// The library is data-driven: any folder of PNGs dropped into the embedded
// tree (or a caller-provided fs.FS) becomes a selectable character.
package art

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/png" // register the PNG decoder
	"io/fs"
	"path"
	"sort"

	"pcl/assets"
	"pcl/pkg/harness/termdraw"
)

// Frame identifies a pose within a sheet.
type Frame int

const (
	// FrameIdle is the standing pose.
	FrameIdle Frame = iota
	// FrameWalk0..FrameWalk3 are the four walk-cycle beats.
	FrameWalk0
	FrameWalk1
	FrameWalk2
	FrameWalk3
	// FrameWin is the celebration pose.
	FrameWin
	// frameCount is the number of known frames.
	frameCount
)

// filenames maps each Frame to its PNG file name (without extension).
var filenames = [frameCount]string{
	FrameIdle:  "idle",
	FrameWalk0: "walk0",
	FrameWalk1: "walk1",
	FrameWalk2: "walk2",
	FrameWalk3: "walk3",
	FrameWin:   "win",
}

// Name returns the frame's file name stem, e.g. "walk0".
func (f Frame) Name() string {
	if f < 0 || int(f) >= len(filenames) {
		return ""
	}
	return filenames[f]
}

// Sheet is one character: a name plus decoded frames.
type Sheet struct {
	Name   string
	frames [frameCount]*image.RGBA
}

// Frame returns the decoded image for a pose, or nil when the sheet lacks it.
func (s *Sheet) Frame(f Frame) *image.RGBA {
	if s == nil || f < 0 || f >= frameCount {
		return nil
	}
	return s.frames[f]
}

// Has reports whether the sheet defines the given frame.
func (s *Sheet) Has(f Frame) bool { return s.Frame(f) != nil }

// Size returns the art grid size of the sheet's frames (its first frame).
func (s *Sheet) Size() image.Point {
	if s == nil {
		return image.Point{}
	}
	for _, img := range s.frames {
		if img != nil {
			return img.Bounds().Size()
		}
	}
	return image.Point{}
}

// Library is the set of loaded sheets plus the art grid size.
type Library struct {
	sheets map[string]*Sheet
	order  []string
	size   image.Point
}

// Names returns the sheet names in stable (alphabetical) order.
func (l *Library) Names() []string {
	if l == nil {
		return nil
	}
	out := make([]string, len(l.order))
	copy(out, l.order)
	return out
}

// Sheet returns the named sheet.
func (l *Library) Sheet(name string) (*Sheet, bool) {
	if l == nil {
		return nil, false
	}
	s, ok := l.sheets[name]
	return s, ok
}

// Size returns the art grid size (width x height in source pixels).
func (l *Library) Size() image.Point {
	if l == nil {
		return image.Point{}
	}
	return l.size
}

// At returns the sheet at index i modulo the number of sheets, so callers can
// assign characters round-robin for variety.
func (l *Library) At(i int) (*Sheet, bool) {
	if l == nil || len(l.order) == 0 {
		return nil, false
	}
	n := len(l.order)
	i = ((i % n) + n) % n
	return l.sheets[l.order[i]], true
}

// Load reads every sheet under the sprites root of fsys. fsys must contain
// directories named after each sheet, each holding "<frame>.png" files. A
// sheet with no recognised frames is skipped. The art grid size is taken from
// the first frame decoded.
func Load(fsys fs.FS) (*Library, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("art: read sprites root: %w", err)
	}
	lib := &Library{sheets: map[string]*Sheet{}}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sheet, err := loadSheet(fsys, e.Name())
		if err != nil {
			return nil, err
		}
		if sheet == nil {
			continue
		}
		lib.sheets[sheet.Name] = sheet
		lib.order = append(lib.order, sheet.Name)
		if lib.size == (image.Point{}) {
			for _, img := range sheet.frames {
				if img != nil {
					lib.size = img.Bounds().Size()
					break
				}
			}
		}
	}
	if len(lib.order) == 0 {
		return nil, fmt.Errorf("art: no sheets found under sprites root")
	}
	sort.Strings(lib.order)
	return lib, nil
}

// Default loads the shipped sheets from the embedded assets tree.
func Default() (*Library, error) {
	sub, err := fs.Sub(assets.Sprites, "sprites")
	if err != nil {
		return nil, fmt.Errorf("art: open embedded sprites: %w", err)
	}
	return Load(sub)
}

func loadSheet(fsys fs.FS, name string) (*Sheet, error) {
	sheet := &Sheet{Name: name}
	found := false
	for f := Frame(0); f < frameCount; f++ {
		file := path.Join(name, f.Name()+".png")
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			if errIsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("art: read %s: %w", file, err)
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("art: decode %s: %w", file, err)
		}
		sheet.frames[f] = toRGBA(img)
		found = true
	}
	if !found {
		return nil, nil
	}
	return sheet, nil
}

func errIsNotExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist)
}

// toRGBA converts any decoded image to *image.RGBA for fast pixel access.
func toRGBA(img image.Image) *image.RGBA {
	if r, ok := img.(*image.RGBA); ok {
		return r
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dst.Set(x, y, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// Cache renders frames to terminal sprites and memoises the result.
type Cache struct {
	lib  *Library
	mode termdraw.Mode
	m    map[renderKey]termdraw.Sprite
}

type renderKey struct {
	sheet string
	frame Frame
	cols  int
	rows  int
}

// NewCache returns a cache for the given library and render mode.
func NewCache(lib *Library, mode termdraw.Mode) *Cache {
	return &Cache{lib: lib, mode: mode, m: map[renderKey]termdraw.Sprite{}}
}

// Sprite renders (and memoises) a frame at the given cell size. A missing
// frame falls back to idle, then to any available frame, then to an empty
// sprite, so callers never need to guard.
func (c *Cache) Sprite(sheetName string, f Frame, cols, rows int) termdraw.Sprite {
	key := renderKey{sheet: sheetName, frame: f, cols: cols, rows: rows}
	if sp, ok := c.m[key]; ok {
		return sp
	}
	img := c.image(sheetName, f)
	sp := termdraw.Render(img, cols, rows, c.mode)
	c.m[key] = sp
	return sp
}

func (c *Cache) image(sheetName string, f Frame) *image.RGBA {
	if c == nil || c.lib == nil {
		return nil
	}
	sheet, ok := c.lib.Sheet(sheetName)
	if !ok {
		return nil
	}
	if img := sheet.Frame(f); img != nil {
		return img
	}
	if img := sheet.Frame(FrameIdle); img != nil {
		return img
	}
	for ff := Frame(0); ff < frameCount; ff++ {
		if img := sheet.Frame(ff); img != nil {
			return img
		}
	}
	return nil
}
