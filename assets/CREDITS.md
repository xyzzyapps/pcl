# Asset credits

The character sprites under `assets/sprites/` are CC0 (public domain) artwork.
Each folder is one character sheet: `idle.png`, `walk0.png`..`walk3.png`,
`win.png`. To add a character, drop a new folder with the same frame filenames
into `assets/sprites/` and rebuild — the sheet registry discovers it
automatically (see `pkg/harness/art`).

## Shipped sheets

| Sheet | Art | Author | Source | License |
|---|---|---|---|---|
| `kenney/` (default) | 8x8 roguelike character | Kenney | "Micro Roguelike" — https://kenney.nl/assets/micro-roguelike | CC0 1.0 |
| `duke/` | 18x24 soldier | Drakzlin | "Space soldier" — https://opengameart.org/content/space-soldier-resize-64x64 | CC0 |
| `cyborg/` | 18x24 cyborg | Darius Guerrero | "CC0 2D Douche Cyborg" — https://opengameart.org/content/cc0-2d-douche-cyborg-jump-run-shoot-idle | CC0 |
| `demon/` | 18x24 demon | z11z11 | "Demon, walking and fight animation" — https://opengameart.org/content/demon-walking-and-fight-animation | CC0 |
| `skeleton/`, `ghost/` | 18x24 skeleton/ghost | Balmer | "Skeleton and Ghost spritesheets (Ars Notoria)" — https://opengameart.org/content/skeleton-and-ghost-spritesheets-ars-notoria | CC0 |

The `kenney/` sheet is a single 8x8 tile (Kenney's Micro Roguelike
`tile_0007.png`); the walk cycle is a one-pixel vertical bob generated from it.
The full Kenney license text is kept at `assets/sprites/kenney/LICENSE.txt`.

CC0 places the work in the public domain; the attributions above are courtesy
credits.
