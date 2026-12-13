# TODO — PCL Lively Shell (full-screen harness)

A full-screen, crush-style terminal harness for PCL. The top of the screen is an
ordinary **shell** (pcl prompt, pipes, builtins, history). Every `p(...)` /
`agent` / `prompt` command spawns a **living character** — a small animated
sprite with its own scrollable shell buffer beside it. Multiple commands run at
once, so several characters coexist like a tiny game screen.

Concept decisions (locked):
- Full-screen terminal TUI (alternative screen buffer), Bubble Tea + lipgloss.
- Shell-first layout, not a chatbot: the transcript is the shell.
- One band per running agent, ~25% of window height: character in a left
  gutter, that agent's streaming output in a scrollable pane to its right.
  Beyond four agents the arena scrolls/cycles instead of shrinking below ~6 rows.
- Generic "alive" character states: Idle / Walk / Work / Done / Error /
  Cancelled. No weapons, no tool-to-weapon mapping.
- Sprites: the shooter project's CC0 sprite sheets copied into
  `assets/sprites/`, embedded with `go:embed`, rasterised to half-block
  truecolor (U+2584). ASCII fallback when truecolor is unavailable.
- Per-agent `interp.Interpreter` + cloned `services.ServiceLocator` (shared
  FS/Process/AI/Config, private IO) for real parallelism and per-pane capture.
- Interactive TTY run opens the TUI by default; `--classic` restores the old
  readline REPL; `-c`, script files and non-TTY runs are unchanged.

Out of scope: Ebitengine, weapons, LAN/netplay, audio, syntax highlighting.

---

## Phase 0 — Scaffold & decisions
- [x] Recon pcl and ../shooter; prior-art search (pixterm, bubbletea, crush)
- [x] Lock concept decisions with the user
- [x] Add dependencies: bubbletea v1.3.10, lipgloss v1.1.0 (in go.mod)
- [x] Copy CC0 sprite sheets (`duke/cyborg/demon/skeleton/ghost`) into
      `assets/sprites/<name>/{idle,walk0..3,win}.png` + `assets/CREDITS.md`
- [x] `pkg/harness/art`: `//go:embed` sprite registry (sheet discovery, frames,
      unknown-frame fallback)

## Phase 1 — Character state machine (interface + tests first)
- [x] `pkg/harness/character`: `State`, `Snapshot`, `Event`, `EventKind`
      (Idle/Walk/Work/Done/Error/Cancelled; EvArrived/EvBeat)
- [x] `Config` (walk speed, work cadence, done/error durations), constructor
- [x] Commands: `WalkTo`, `Work`, `Rest`, `Done`, `Fail`, `Cancel`, `Face`
- [x] `Tick(dt) []Event` + `Snapshot()` (frame selection per state)
- [x] Tests: transitions, walk arrival + axis-locked movement, work looping,
      done/error timeouts, cancel, snapshot frames

## Phase 2 — Terminal rasterizer (tests first)
- [x] `pkg/harness/termdraw`: PNG -> cells (half-block truecolor, 1 col x 2 px
      vertical), nearest-neighbour fit to a target box, alpha matte
- [x] ASCII fallback renderer (no truecolor / `NO_COLOR`)
- [x] Frame cache (decode once, render per size once)
- [x] Tests: known small RGBA fixtures -> expected cell runes + SGR sequences;
      fit/letterbox maths; fallback path
- [x] `assets` embed package + `pkg/harness/art` library/cache + tests

## Phase 3 — Data model (job, panel, transcript)
- [x] `pkg/harness/panel`: bounded scrollback buffer (lines ring), viewport
      offset, follow-tail, scroll (up/down/page/top/bottom), clamp
- [x] `pkg/harness/job`: `Job` struct (id, command, started, status, cancel,
      panel), `Start` spawning the goroutine, status + elapsed
- [x] `pkg/harness/session`: per-agent interpreter + cloned service locator
      (private IO), reusing `builtins.RegisterAll`
- [x] Enabling change: `builtins.RegisterAIBuiltins` registers default AI tools
      once, so concurrent per-agent interpreters do not clobber tool context
- [x] Tests: panel scroll/clamp/follow; job success/failure/cancel/elapsed;
      session concurrent isolation + shared services/private IO

## Phase 4 — TUI model (Bubble Tea)
- [x] `pkg/harness`: root `Model` (Init/Update/View), layout rectangles
      (header, transcript, arena, prompt), resize handling
- [x] Shell transcript viewport (foreground command output)
- [x] Prompt line: editing (cursor, backspace/delete, home/end), history
      (up/down), submit
- [ ] Tab-complete in the prompt (Tab is used for focus cycling; deferred)
- [x] Arena: render agent bands (character gutter + output pane + title/status),
      focus + cycle, per-pane scroll, cancel focused (`x`/Ctrl+C), arena scroll
      when >3-4 agents visible
- [x] Styles via lipgloss; truecolor/ASCII mode detection
- [x] Commands: `jobs`, `clear`, `compact`, `exit`; Ctrl+Q quits
- [x] Tests: layout geometry at several terminal sizes; focus cycling; pane
      scroll routing; prompt submit -> job spawn; quit; view composition

## Phase 5 — Wiring
- [x] `cmd/pcl`: `--tui` / `--classic` flags; interactive TTY default = TUI;
      classic REPL path untouched
- [x] Non-TTY, `-c`, script mode unchanged
- [x] `--dump-frames N` headless debug flag (render N frames to stdout)

## Phase 6 — Verification
- [ ] Extend `tests/conpty` to capture the alt-screen buffer at checkpoints
      (deferred; superseded by `--dump-frames` for now)
- [x] Mock multi-agent scenario: `--dump-frames` end-to-end + tests spawning
      3+ scripted agents and asserting bands animate/finish
- [x] `gofmt -l`, `go vet ./...`, `go test ./...` green
- [ ] Manual run by the user (interactive TUI)

## Phase 7 — Docs (session end)
- [x] Update `SPEC.md` with the harness architecture + diagrams
- [x] Update `README.md` with the TUI quickstart, keys, layout
- [ ] Final `git commit` when the session is marked done

## Phase 8 — Character design & terminal graphics (iteration)
- [x] `cmd/charpreview`: standalone animated gallery of candidate designs
      (kenney/duke half-block, cell "blocks", "ascii") at 3x2..8x4
- [x] `pkg/harness/imgterm`: sixel / iTerm2 / kitty inline-image encoders +
      environment detection + tests
- [x] `charpreview -graphics auto|sixel|iterm2|kitty|all`: inline-image test
- [x] Switched default sheet to a CC0 8x8 Kenney sprite (native 8x4 cells),
      area-averaged resampling, `--sprite-cols` / `--sheet`
- [ ] Decide the final character design + size with the user
- [ ] (optional) integrate inline graphics (Sixel) into the harness with a
      half-block fallback — pending the user's terminal + approval

## Phase 9 — Audit fixes
- [x] Pipeline deadlock/process leak: wait-group lifecycle, pipe ends closed on
      stage exit, started stages killed if `Start` fails (`pkg/services/process.go`)
- [x] Builtins/procs/aliases run in-process inside multi-command pipelines
      (`Interpreter.EvalPipeline`), portable on every OS
- [x] Windows `cmd.exe /c` wrapping for `dir`, `cls`, `copy`, `del`, `type`
- [x] Tool calls in the ReAct loop run sequentially (shared interpreter state)
- [x] `Interpreter.JobView`: REPL background jobs get their own context, stream
      writer and cloned IO; foreground interpreter is never mutated
- [x] Chat history lock (`WithChat`); locked builtin/proc/alias accessors;
      alias expansion follows chains with a cycle guard
- [x] List subscript assignment (`xs[1] = v`)
- [x] Shell session store: finished sessions dropped, captured output capped
      (`MaxNotifyBytes`), live writer serialized
- [x] AI client reads the injected config service; endpoint resolution
      deduplicated; streamed tool calls keep non-contiguous indexes
- [x] `cmd/pcl` and `cmd/p`: `run() int` so deferred MCP close always runs;
      config load errors reported
- [x] `go mod tidy`; `gofmt` across the tree
- [x] Regression tests: early-exit pipeline, builtin pipeline + tap, alias
      chain, subscript assignment, finished-session cleanup
- [x] CI workflow (`.github/workflows/ci.yml`): gofmt, vet, test -race on
      Ubuntu + Windows
- [x] Docs: sprite width default corrected, demo Go file moved to
      `tests/testdata/`, LICENSE restored

## Phase 10 — Prompt output rendering
- [x] Display-cell width math in `WrapDisplay`/`visibleWidth`: wide runes,
      combining marks, tab stops (go-runewidth)
- [x] Batch each update into one write to readline's stdout writer
- [x] Throttle in-place partial redraws (50 ms) instead of per token
- [x] Handle `\r` in the partial line (progress-style output)
- [x] Emit reasoning SGR only on style transitions; cache terminal detection
- [x] Harness prompt line: horizontal window keeps the cursor visible
- [x] Wrap tests assert every line fits for wide runes, tabs and ANSI spans


