package harness

// rect is a cell rectangle on screen (x, y = top-left).
type rect struct {
	x, y, w, h int
}

func (r rect) contains(x, y int) bool {
	return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h
}

// screenLayout is the resolved geometry for one render.
type screenLayout struct {
	width, height int
	header        rect
	shell         rect // transcript output + the prompt line
	bands         []rect
	bandIndex     []int

	bandH      int
	gutterW    int
	textW      int
	spriteCols int
	spriteRows int
}

const (
	headerH = 1
	// gutterPad is the space between the character and its shell buffer.
	gutterPad = 1
	// defaultCharCols is the default character width in terminal cells. The
	// character is small; the row count follows the sheet's art aspect ratio.
	// The default sheet is an 8x8 sprite (native 8x4 cells); 6 cols keeps it
	// small but legible. Override with Options.CharCols / --sprite-cols.
	defaultCharCols = 6
	// minBandH is the smallest band height (title row + content).
	minBandH = 5
	// minShell is the smallest shell region (a few output lines + the prompt).
	minShell = 5
	// maxBands caps how many bands are shown at once; more scroll the arena.
	maxBands = 4
)

// nativeSprite returns the sprite art size in cells at native pixel resolution
// (one source pixel per cell horizontally, two per cell vertically) for the
// active sheet.
func (m *Model) nativeSprite() (cols, rows int) {
	cols, rows = 18, 12
	if m.lib == nil {
		return cols, rows
	}
	name := m.sheet
	if name == "" {
		name = defaultSheet
	}
	if sh, ok := m.lib.Sheet(name); ok {
		if sz := sh.Size(); sz.X > 0 && sz.Y > 0 {
			return sz.X, maxInt(1, sz.Y/2)
		}
	}
	if sz := m.lib.Size(); sz.X > 0 && sz.Y > 0 {
		return sz.X, maxInt(1, sz.Y/2)
	}
	return cols, rows
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// characterSize returns the on-screen sprite size in cells: about m.charCols
// wide with the row count derived from the art aspect ratio, shrunk to fit
// contentH.
func (m *Model) characterSize(contentH int) (cols, rows int) {
	nativeCols, nativeRows := m.nativeSprite()
	cols = m.charCols
	if cols < 1 {
		cols = defaultCharCols
	}
	rows = (cols*nativeRows + nativeCols/2) / nativeCols
	if rows < 1 {
		rows = 1
	}
	if contentH < 1 {
		contentH = 1
	}
	if rows > contentH {
		rows = contentH
		cols = (rows*nativeCols + nativeRows/2) / nativeRows
		if cols < 1 {
			cols = 1
		}
	}
	return cols, rows
}

// layout resolves the screen geometry for the current size, bands and focus.
// The shell sits at the top (transcript then the prompt line, top-down) and the
// agent arena below it.
func (m *Model) layout() screenLayout {
	w := m.width
	if w <= 0 {
		w = 80
	}
	h := m.height
	if h <= 0 {
		h = 24
	}
	avail := h - headerH
	if avail < minShell {
		avail = minShell
	}

	n := len(m.bands)
	l := screenLayout{
		width:  w,
		height: h,
		header: rect{0, 0, w, headerH},
	}
	if n == 0 {
		cols, rows := m.characterSize(1)
		l.spriteCols, l.spriteRows = cols, rows
		l.gutterW = cols + gutterPad
		l.textW = w - l.gutterW
		if l.textW < 1 {
			l.textW = 1
		}
		l.shell = rect{0, headerH, w, avail}
		return l
	}

	// Bands are about a quarter of the screen, but never shorter than the
	// character plus its title, so the sprite is not shrunk.
	nativeCols, nativeRows := m.nativeSprite()
	charW := m.charCols
	if charW < 1 {
		charW = defaultCharCols
	}
	targetRows := (charW*nativeRows + nativeCols/2) / nativeCols

	bandH := h / 4
	if bandH < minBandH {
		bandH = minBandH
	}
	if want := targetRows + 1; want > bandH && want+minShell <= avail {
		bandH = want
	}
	visible := (avail - minShell) / bandH
	if visible < 1 {
		visible = 1
		bandH = avail - minShell
		if bandH < 3 {
			bandH = 3
		}
	}
	if visible > maxBands {
		visible = maxBands
	}
	if visible > n {
		visible = n
	}
	if visible*bandH+minShell > avail {
		bandH = (avail - minShell) / visible
		if bandH < 3 {
			bandH = 3
		}
	}

	contentH := bandH - 1
	if contentH < 1 {
		contentH = 1
	}
	spriteCols, spriteRows := m.characterSize(contentH)
	l.bandH = bandH
	l.spriteCols = spriteCols
	l.spriteRows = spriteRows
	l.gutterW = spriteCols + gutterPad
	l.textW = w - l.gutterW
	if l.textW < 1 {
		l.textW = 1
	}

	top := n - visible
	if top < 0 {
		top = 0
	}
	if m.focus >= 0 {
		if m.focus < top {
			top = m.focus
		}
		if m.focus >= top+visible {
			top = m.focus - visible + 1
		}
		if top < 0 {
			top = 0
		}
	}
	m.arenaTop = top

	shellH := avail - visible*bandH
	if shellH < minShell {
		shellH = minShell
	}
	l.shell = rect{0, headerH, w, shellH}
	y := headerH + shellH
	for i := 0; i < visible; i++ {
		l.bands = append(l.bands, rect{0, y + i*bandH, w, bandH})
		l.bandIndex = append(l.bandIndex, top+i)
	}
	return l
}
