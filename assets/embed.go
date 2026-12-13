// Package assets embeds the shipped character sprite sheets so the harness is
// self-contained (no files need to sit next to the binary at runtime).
//
// Layout: assets/sprites/<sheet>/<frame>.png. See assets/CREDITS.md for the
// CC0 attribution of the shipped sheets.
package assets

import "embed"

// Sprites holds every sprite sheet under assets/sprites. The tree is rooted at
// "sprites", so a sheet folder is "sprites/<name>".
//
//go:embed sprites
var Sprites embed.FS
