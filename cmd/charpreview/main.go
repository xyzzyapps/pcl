// Command charpreview is a standalone character-animation gallery for the PCL
// lively shell. It renders several candidate character designs at a range of
// terminal cell sizes, animated, so a human can judge what reads at the small
// sizes the shell uses.
//
// Designs:
//
//	kenney  the CC0 8x8 sprite rendered with half blocks (current approach)
//	duke    the 18x24 shooter sprite rendered with half blocks
//	blocks  a character drawn at the cell grid itself (solid block glyphs)
//	ascii   a monochrome ASCII figure at the cell grid
//
// Usage:
//
//	go run ./cmd/charpreview
//	go run ./cmd/charpreview -designs kenney,blocks -fps 10
//	go run ./cmd/charpreview -sizes 3x2,5x3,8x4
//
// It runs until Ctrl+C.
package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"

	"pcl/pkg/harness/art"
	"pcl/pkg/harness/imgterm"
	"pcl/pkg/harness/termdraw"
)

type cellSize struct{ cols, rows int }

func parseSizes(s string) ([]cellSize, error) {
	var out []cellSize
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		xy := strings.SplitN(part, "x", 2)
		if len(xy) != 2 {
			return nil, fmt.Errorf("bad size %q (want WxH)", part)
		}
		w, err1 := strconv.Atoi(xy[0])
		h, err2 := strconv.Atoi(xy[1])
		if err1 != nil || err2 != nil || w < 1 || h < 1 {
			return nil, fmt.Errorf("bad size %q", part)
		}
		out = append(out, cellSize{w, h})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no sizes")
	}
	return out, nil
}

func main() {
	fps := flag.Int("fps", 8, "animation frames per second")
	designFlag := flag.String("designs", "kenney,blocks,ascii", "comma list of designs")
	sizesFlag := flag.String("sizes", "3x2,4x2,5x3,6x3,8x4", "comma list of WxH cell sizes")
	graphicsFlag := flag.String("graphics", "", "inline-image test: auto|sixel|iterm2|kitty|all")
	zoomFlag := flag.Int("zoom", 10, "pixel zoom for -graphics")
	flag.Parse()

	sizes, err := parseSizes(*sizesFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, "charpreview:", err)
		os.Exit(2)
	}
	designs := splitList(*designFlag)

	lib, err := art.Default()
	if err != nil {
		fmt.Fprintln(os.Stderr, "charpreview: load art:", err)
		os.Exit(1)
	}

	if *graphicsFlag != "" {
		runGraphics(lib, *graphicsFlag, *zoomFlag)
		return
	}

	cache := art.NewCache(lib, termdraw.ModeHalfBlock)

	// Alt screen + hidden cursor; restore on exit or interrupt.
	fmt.Print("\x1b[?1049h\x1b[?25l")
	restore := func() { fmt.Print("\x1b[?25h\x1b[?1049l") }
	defer restore()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		restore()
		os.Exit(0)
	}()

	frame := 0
	ticker := time.NewTicker(time.Second / time.Duration(*fps))
	for range ticker.C {
		frame++
		fmt.Print("\x1b[H\x1b[2J")
		fmt.Print(render(lib, cache, designs, sizes, frame))
	}
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// runGraphics prints the sprite at native pixel size via the requested inline
// image protocol(s), so a human can verify what their terminal supports.
func runGraphics(lib *art.Library, mode string, zoom int) {
	if zoom < 1 {
		zoom = 1
	}
	var protos []imgterm.Protocol
	switch strings.ToLower(mode) {
	case "auto":
		protos = []imgterm.Protocol{imgterm.Detect()}
	case "sixel":
		protos = []imgterm.Protocol{imgterm.Sixel}
	case "iterm2":
		protos = []imgterm.Protocol{imgterm.ITerm2}
	case "kitty":
		protos = []imgterm.Protocol{imgterm.Kitty}
	case "all":
		protos = []imgterm.Protocol{imgterm.Sixel, imgterm.ITerm2, imgterm.Kitty}
	default:
		fmt.Fprintf(os.Stderr, "unknown graphics mode %q\n", mode)
		os.Exit(2)
	}

	matte := color.RGBA{0x1e, 0x1e, 0x1e, 0xff}
	fmt.Printf("detected: %s   (requested: %s)\r\n\r\n", imgterm.Detect(), mode)
	for _, p := range protos {
		if p == imgterm.None {
			fmt.Print("no inline-image protocol detected; use -graphics sixel|iterm2|kitty|all to force\r\n")
			continue
		}
		for _, name := range []string{"kenney", "duke"} {
			sh, ok := lib.Sheet(name)
			if !ok {
				continue
			}
			src := sh.Frame(art.FrameIdle)
			if src == nil {
				continue
			}
			big := zoomRGBA(src, zoom)
			fmt.Printf("--- %s / %s (%dx%d px, zoom %d) ---\r\n", p, name, src.Bounds().Dx(), src.Bounds().Dy(), zoom)
			fmt.Print(imgterm.Encode(p, big, matte))
			fmt.Print("\r\n\r\n")
		}
	}
	fmt.Print("done. If you see images above, that protocol works here.\r\n")
}

// zoomRGBA scales src up by an integer factor with nearest-neighbour.
func zoomRGBA(src *image.RGBA, zoom int) *image.RGBA {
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

// render builds the whole gallery string for one animation frame.
func render(lib *art.Library, cache *art.Cache, designs []string, sizes []cellSize, frame int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CHARACTER PREVIEW   frame %d   (Ctrl+C to quit)\r\n", frame)
	fmt.Fprintf(&b, "designs: %s   sizes: %s\r\n\r\n", strings.Join(designs, ","), sizesLabel(sizes))

	maxRows := 0
	for _, s := range sizes {
		if s.rows > maxRows {
			maxRows = s.rows
		}
	}

	for _, d := range designs {
		// Column headers.
		b.WriteString("  ")
		for _, s := range sizes {
			fmt.Fprintf(&b, "%-*s", s.cols+3, fmt.Sprintf("%dx%d", s.cols, s.rows))
		}
		b.WriteString("\r\n")

		sprites := make([][]string, len(sizes))
		for i, s := range sizes {
			sprites[i] = spriteRows(lib, cache, d, s, frame)
		}
		fmt.Fprintf(&b, "%-10s", d)
		// first line shares the label row; remaining lines indented
		for r := 0; r < maxRows; r++ {
			if r > 0 {
				b.WriteString(strings.Repeat(" ", 10))
			}
			for i, s := range sizes {
				line := ""
				if r < len(sprites[i]) {
					line = sprites[i][r]
				}
				fmt.Fprintf(&b, "%s%s", line, strings.Repeat(" ", pad(s.cols, line)+3))
			}
			b.WriteString("\r\n")
		}
		b.WriteString("\r\n")
	}
	return b.String()
}

func sizesLabel(sizes []cellSize) string {
	parts := make([]string, len(sizes))
	for i, s := range sizes {
		parts[i] = fmt.Sprintf("%dx%d", s.cols, s.rows)
	}
	return strings.Join(parts, ",")
}

// pad returns how many extra spaces are needed to pad an ANSI line to w cells.
func pad(w int, line string) int {
	vis := ansi.StringWidth(line)
	if vis >= w {
		return 0
	}
	return w - vis
}

// spriteRows returns the animation rows for a design at a cell size.
func spriteRows(lib *art.Library, cache *art.Cache, design string, s cellSize, frame int) []string {
	switch design {
	case "kenney":
		return halfBlock(cache, "kenney", s, frame)
	case "duke":
		return halfBlock(cache, "duke", s, frame)
	case "blocks":
		return blocksSprite(s, frame)
	case "ascii":
		return asciiSprite(s, frame)
	default:
		return halfBlock(cache, design, s, frame)
	}
}

// halfBlock renders a sheet with half blocks, cycling idle/walk frames.
func halfBlock(cache *art.Cache, sheet string, s cellSize, frame int) []string {
	frames := []art.Frame{art.FrameIdle, art.FrameWalk1, art.FrameIdle, art.FrameWalk3}
	f := frames[(frame/2)%len(frames)]
	sp := cache.Sprite(sheet, f, s.cols, s.rows)
	if len(sp.Rows) == 0 {
		return []string{strings.Repeat(" ", s.cols)}
	}
	return sp.Rows
}

// blocksSprite draws a character directly on the cell grid with solid block
// glyphs. Every cell is one "block"; the figure bobs down a cell on odd frames.
func blocksSprite(s cellSize, frame int) []string {
	skin := "\x1b[38;2;236;196;150m"
	shirt := "\x1b[38;2;74;176;96m"
	pants := "\x1b[38;2;72;92;184m"
	reset := "\x1b[0m"

	grid := make([][]string, s.rows)
	for i := range grid {
		grid[i] = make([]string, s.cols)
		for j := range grid[i] {
			grid[i][j] = " "
		}
	}
	set := func(x, y int, c string) {
		if x >= 0 && x < s.cols && y >= 0 && y < s.rows {
			grid[y][x] = c + "\u2588" + reset
		}
	}

	bob := frame % 2
	headY := 0
	if s.rows >= 3 {
		headY = bob
	}
	headW := 1
	if s.cols >= 4 {
		headW = 2
	}
	headX := (s.cols - headW) / 2
	for i := 0; i < headW; i++ {
		set(headX+i, headY, skin)
	}

	bodyTop := headY + 1
	bodyBot := s.rows - 1
	if s.rows >= 3 {
		bodyBot = s.rows - 2
	}
	for y := bodyTop; y <= bodyBot; y++ {
		for x := 0; x < s.cols; x++ {
			set(x, y, shirt)
		}
	}

	if s.rows >= 3 {
		legY := s.rows - 1
		set(1, legY, pants)
		set(s.cols-2, legY, pants)
	}

	lines := make([]string, s.rows)
	for y := 0; y < s.rows; y++ {
		lines[y] = strings.Join(grid[y], "")
	}
	return lines
}

// asciiSprite draws a monochrome ASCII figure on the cell grid.
func asciiSprite(s cellSize, frame int) []string {
	grid := make([][]byte, s.rows)
	for i := range grid {
		grid[i] = make([]byte, s.cols)
		for j := range grid[i] {
			grid[i][j] = ' '
		}
	}
	set := func(x, y int, ch byte) {
		if x >= 0 && x < s.cols && y >= 0 && y < s.rows {
			grid[y][x] = ch
		}
	}
	bob := frame % 2
	headY := 0
	if s.rows >= 3 {
		headY = bob
	}
	set(s.cols/2, headY, 'O')
	bodyTop := headY + 1
	bodyBot := s.rows - 1
	if s.rows >= 3 {
		bodyBot = s.rows - 2
	}
	for y := bodyTop; y <= bodyBot; y++ {
		for x := 0; x < s.cols; x++ {
			set(x, y, '#')
		}
	}
	if s.rows >= 3 {
		set(1, s.rows-1, '/')
		set(s.cols-2, s.rows-1, '\\')
	}
	lines := make([]string, s.rows)
	for y := 0; y < s.rows; y++ {
		lines[y] = string(grid[y])
	}
	return lines
}
