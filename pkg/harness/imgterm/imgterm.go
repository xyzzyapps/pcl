// Package imgterm emits terminal inline-image escape sequences so a sprite can
// be shown at its native pixel size (tiny but crisp) instead of being downscaled
// into a handful of text cells.
//
// Protocols:
//
//	Sixel   DCS sixel (Windows Terminal >= 1.22, WezTerm, mintty, xterm, ...)
//	ITerm2  OSC 1337 inline images (iTerm2, WezTerm)
//	Kitty   APC kitty graphics (kitty, Ghostty, WezTerm, Konsole)
//
// Kitty graphics is NOT supported by Windows Terminal (as of 2026); on native
// Windows the reliable option is Sixel via Windows Terminal. Use Detect to pick
// a protocol from the environment and fall back to text when none is known.
package imgterm

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
)

// Protocol identifies an inline-image transport.
type Protocol int

const (
	// None means no known inline-image support; use text.
	None Protocol = iota
	// Sixel is the DCS sixel protocol.
	Sixel
	// ITerm2 is the OSC 1337 inline-image protocol (iTerm2, WezTerm).
	ITerm2
	// Kitty is the APC kitty graphics protocol.
	Kitty
)

// String implements fmt.Stringer.
func (p Protocol) String() string {
	switch p {
	case Sixel:
		return "sixel"
	case ITerm2:
		return "iterm2"
	case Kitty:
		return "kitty"
	}
	return "none"
}

// Detect guesses the best protocol from the environment. It is deliberately
// conservative: an unknown terminal returns None (text fallback).
func Detect() Protocol {
	term := strings.ToLower(os.Getenv("TERM"))
	program := strings.ToLower(os.Getenv("TERM_PROGRAM"))

	switch {
	case os.Getenv("KITTY_WINDOW_ID") != "" || strings.Contains(term, "kitty"):
		return Kitty
	case strings.Contains(program, "wezterm"):
		return ITerm2 // WezTerm on Windows only implements the iTerm2 protocol
	case strings.Contains(program, "iterm"):
		return ITerm2
	case os.Getenv("WT_SESSION") != "":
		return Sixel // Windows Terminal >= 1.22
	case strings.Contains(term, "sixel"), strings.Contains(term, "mlterm"),
		strings.Contains(term, "foot"), strings.Contains(term, "xterm"):
		return Sixel
	}
	return None
}

// Encode returns the escape sequence that draws img at its native pixel size
// using the given protocol. matte is the colour transparent pixels composite
// over (Sixel has no alpha). Returns "" for None.
func Encode(p Protocol, img *image.RGBA, matte color.RGBA) string {
	switch p {
	case Sixel:
		return EncodeSixel(img, matte)
	case ITerm2:
		return EncodeITerm2(img)
	case Kitty:
		return EncodeKitty(img)
	}
	return ""
}

// EncodeSixel encodes img as a DCS sixel image. Transparent pixels composite
// over matte. The palette is the set of distinct composited colours (up to 256).
func EncodeSixel(img *image.RGBA, matte color.RGBA) string {
	if img == nil {
		return ""
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return ""
	}

	idx := make([]uint16, w*h)
	var pal []color.RGBA
	lookup := map[uint32]int{}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := composite(img.RGBAAt(b.Min.X+x, b.Min.Y+y), matte)
			k := key(c)
			i, ok := lookup[k]
			if !ok {
				if len(pal) >= 256 {
					// Too many colours: snap to the nearest existing one.
					i = nearest(pal, c)
					idx[y*w+x] = uint16(i)
					continue
				}
				i = len(pal)
				lookup[k] = i
				pal = append(pal, c)
			}
			idx[y*w+x] = uint16(i)
		}
	}
	if len(pal) == 0 {
		return ""
	}

	var sb strings.Builder
	sb.WriteString("\x1bPq")
	for i, c := range pal {
		fmt.Fprintf(&sb, "#%d;2;%d;%d;%d", i, int(c.R)*100/255, int(c.G)*100/255, int(c.B)*100/255)
	}
	for band := 0; band*6 < h; band++ {
		y0 := band * 6
		if band > 0 {
			sb.WriteByte('-')
		}
		first := true
		for ci := range pal {
			var run strings.Builder
			any := false
			for x := 0; x < w; x++ {
				v := 0
				for k := 0; k < 6; k++ {
					y := y0 + k
					if y >= h {
						break
					}
					if int(idx[y*w+x]) == ci {
						v |= 1 << k
						any = true
					}
				}
				run.WriteByte(byte(v + 63))
			}
			if !any {
				continue
			}
			if !first {
				sb.WriteByte('$')
			}
			first = false
			fmt.Fprintf(&sb, "#%d", ci)
			sb.WriteString(rle(run.String()))
		}
	}
	sb.WriteString("\x1b\\")
	return sb.String()
}

// rle run-length-encodes a sixel band string (!<count><char> for runs > 3).
func rle(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		j := i + 1
		for j < len(s) && s[j] == s[i] {
			j++
		}
		n := j - i
		if n > 3 {
			fmt.Fprintf(&b, "!%d%c", n, s[i])
		} else {
			for k := 0; k < n; k++ {
				b.WriteByte(s[i])
			}
		}
		i = j
	}
	return b.String()
}

// EncodeITerm2 encodes img as an OSC 1337 inline image.
func EncodeITerm2(img *image.RGBA) string {
	data, ok := encodePNG(img)
	if !ok {
		return ""
	}
	b := img.Bounds()
	enc := base64.StdEncoding.EncodeToString(data)
	return fmt.Sprintf("\x1b]1337;File=inline=1;size=%d;width=%dpx;height=%dpx;preserveAspectRatio=1:%s\x07",
		len(data), b.Dx(), b.Dy(), enc)
}

// EncodeKitty encodes img as an APC kitty graphics image (PNG payload).
func EncodeKitty(img *image.RGBA) string {
	data, ok := encodePNG(img)
	if !ok {
		return ""
	}
	enc := base64.StdEncoding.EncodeToString(data)
	const chunk = 4096
	var sb strings.Builder
	for i := 0; i < len(enc); i += chunk {
		end := i + chunk
		if end > len(enc) {
			end = len(enc)
		}
		m := 1
		if end == len(enc) {
			m = 0
		}
		if i == 0 {
			fmt.Fprintf(&sb, "\x1b_Ga=T,f=100,m=%d;%s\x1b\\", m, enc[i:end])
		} else {
			fmt.Fprintf(&sb, "\x1b_Gm=%d;%s\x1b\\", m, enc[i:end])
		}
	}
	return sb.String()
}

func encodePNG(img *image.RGBA) ([]byte, bool) {
	if img == nil {
		return nil, false
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

func composite(c, matte color.RGBA) color.RGBA {
	if c.A >= 128 {
		return color.RGBA{c.R, c.G, c.B, 255}
	}
	return color.RGBA{matte.R, matte.G, matte.B, 255}
}

func key(c color.RGBA) uint32 {
	return uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
}

func nearest(pal []color.RGBA, c color.RGBA) int {
	best, bestD := 0, 1<<30
	for i, p := range pal {
		dr := int(p.R) - int(c.R)
		dg := int(p.G) - int(c.G)
		db := int(p.B) - int(c.B)
		d := dr*dr + dg*dg + db*db
		if d < bestD {
			bestD, best = d, i
		}
	}
	return best
}
