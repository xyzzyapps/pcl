# Software Requirements Specification — PCL (Prompt Command Language)

## 1. Product identity

PCL is an embeddable command language and interactive shell written in Go. It combines:

- Tcl-style **commands, `proc`, and string-centric values**
- A **portable subset of ash/sh** builtins (native in-process; not BusyBox)
- Perl-style quoting (`p`, `q`, `qq`, `qx`, `qw`)
- Uniform Function Call Syntax (UFCS)
- Optional AI prompts and a ReAct agent loop

PCL is **not** POSIX `sh`. Scripts that assume `&&` / `||` command lists, job control, `test`/`[`, or here-documents are out of scope unless listed below.

End-user usage (REPL, prompts, vim): **[README.md](README.md)**. Interactive REPL uses `github.com/chzyer/readline` (Tab completion, history). `p(...)` / `agent` are background jobs with streaming (`jobs` lists them).

---

## 1.1 Building and tests

```
go build -o pcl.exe ./cmd/pcl
go build -o p.exe ./cmd/p
go test -v ./tests/... ./pkg/p/... ./pkg/harness/...
pcl --mock-ai demo.pcl
pcl -c "pwd"
pcl --classic                   # classic readline REPL
pcl                             # lively shell (full-screen) on a terminal
pcl --mock-ai --dump-frames 3   # headless harness frame dump (debug)
p --mock-ai hello
```

PCL flags: `-c` command, `-v` version, `-d` debug, `--mock-ai`, `--config path`, `--tui` (force the lively shell), `--classic` (force the readline REPL), `--dump-frames N` (render N harness frames to stdout and exit).  
Standalone `p` flags: `--no-stream`, `--agent`, `--max-turns`, `--model`, `--system`, `--mock-ai`, `--config path`, `-v`. Streams tokens and tool traces by default (same as REPL `p(...)`). `p` evaluates the same startup file as PCL (`config.pcl`, `~/.pclrc`, or `--config`).

---

## 2. Architecture

Feature code lives in vertical packages (`pkg/builtins/core.go`, `shell.go`, `ai.go`, `ffi.go`, `pkg/interp/ufcs_eval.go`). The **interpreter** (`pkg/interp/interp.go`) is the single command dispatcher:

1. Expand **aliases**
2. Run a **builtin**
3. Run a **proc**
4. Call a **Go FFI** symbol
5. Else run an **external** program via `ProcessService` (`PATH`)

Subsystems do not call each other except through the interpreter and the service locator (`IOService`, `FSService`, `ProcessService`, `AIService`, `ConfigService`).

ReAct agent loop: `pkg/ai/agent.go` (Reason → Act → Observe → Reflect). The **p command** is a separate library (`pkg/p`) with default tools `sh` / `read_file` / `write_file` / `read_skill` and a host-agnostic `Host.Run`. PCL language syntax (`p(...)`, `prompt`, `agent`) is a thin adapter in `pkg/interp/prompt.go`. Other shells use the same library via `cmd/p`.

Interactive front ends: the classic readline REPL (`pkg/repl`) and the
full-screen lively shell (`pkg/harness`, §8.2). The harness spawns one
per-agent interpreter per command via `pkg/harness/session`, so several agents
run at once; each is drawn as a living character beside its own shell buffer.

Execution model: an `Interpreter` is **not** safe for concurrent `Eval` on the
same instance (scope frames, context and stream writer are per-run state).
Background work gets a **job view** (`Interpreter.JobView`): a second
Interpreter that shares the command tables, the scope and the chat history
(all protected by shared locks) but owns its context, stream writer and IO
service. The REPL runs `p(...)`/`agent` jobs on a view (§8.1); the harness
gives each band a fresh interpreter (§8.2). Tool calls inside the ReAct loop
run sequentially, because tool execution touches shared interpreter state.

---

## 3. Native builtins vs external commands

| Native (always available) | Delegated to OS `PATH` |
|---|---|
| Language: `set`, `unset`, `proc`, `return`, `if`, `while`, `for`, `foreach`, `break`, `continue`, `expr`, `source`, `puts`, `gets`, `list`, `lindex`, `llength`, `lappend` | `ls`, `cat`, `grep`, `sed`, `awk`, `head`, `tail`, `wc`, compilers, editors, … |
| Shell: `true`, `false`, `cd`, `pwd`, `echo`, `export`, `env`, `unsetenv`, `exit`, `which`, `clear`/`cls`, `history`, `glob`/`g`, `alias`, `unalias` | Anything not registered as a builtin or FFI name |
| Files: `touch`, `mkdir`, `rmdir`, `rm`, `mv`, `cp`, `ln` | |
| AI: `prompt`/`p`, `agent`, `tool`, `ai_config`, `tools`, `skills`, `mcp` | |
| FFI: `ffi::call`, `ffi::bind`, `ffi::list`, `ffi::load_dll`, `load_go` | |

Windows: prefer native `mv`/`cp`/`ln`/`mkdir`/`rm`; do not assume GNU coreutils.

**OS:** Linux and Windows are first-class. `PATH` lookup uses `exec.LookPath` (Unix executable bit; Windows `PATHEXT`). REPL VT/UTF-8 setup is Windows-only (`pkg/repl/terminal_*.go`). `ffi::load_dll` is Windows-only; other FFI (`load_go`, `math.*`, …) is portable. `cmd.exe` wrapping for `dir`/`cls` is Windows-only. Editor search is `nvim`/`vim`/`vi` on Unix, plus `.exe`/`notepad` on Windows.

Not implemented (and not planned as ash clones): job control (`jobs`, `fg`, `bg`, `&`), `trap`, `test`/`[`, `pushd`/`popd`, `getopts`, `ulimit`, `hash`. File tests use UFCS (`.exists()`, `.is_file()`, …) instead of `test -f`.

---

## 4. Environment variables

### 4.1 OS process environment

| Command | Effect |
|---|---|
| `export NAME=value` | `os.Setenv` **and** PCL scope `$NAME` |
| `export NAME value` | same |
| `export` / `env` | print `os.Environ()` |
| `unsetenv NAME...` | `os.Unsetenv` **and** unset PCL `$NAME` |
| `cd` | updates `PWD` and `OLDPWD` in both OS env and scope |

`$NAME` is **interpreter scope**, not a live `os.Getenv`. Host env is **not** auto-imported. To expose a host var: `export` it from the parent process, `export` it in `config.pcl`, or call FFI `os.Getenv`.

Path expansion (`shell.ExpandPath`) applies `~` and `os.ExpandEnv` (`$VAR` / `${VAR}`) to filesystem paths.

### 4.2 Config files

`config.pcl` (cwd), else `~/.pclrc`, else `--config path`, is a **normal PCL script** evaluated at startup after builtins are registered. `export`, `ai_config`, `ffi::bind`, and `load_go` are all valid there.

`ai_config` writes `ConfigService` keys only (`provider`, `api_key`, `model`, `prompt`, …). It does not set OS env. If `api_key` is `$ENVNAME`, the AI client reads `os.Getenv("ENVNAME")`.

### 4.3 Host variables PCL reads

| Variable | Purpose |
|---|---|
| `PCL_EDITOR` | preferred editor |
| `EDITOR` | fallback editor |
| `PCL_HISTORY` | history file path (default `~/.pcl_history`) |
| `PATH` | external command lookup |
| `OPENCODE_API_KEY` / `OPENAI_API_KEY` | AI client credentials |

---

## 5. Control-flow builtins

- `true` — returns boolean true; `$status` / `$?` = 0.
- `false` — returns boolean false; `$status` / `$?` = 1 (not a runtime error).
- `break` / `continue` — leave or skip the rest of the current `while` / `for` / `foreach` body. Outside a loop: runtime error.
- `if ([true]) ( ... )` works via command substitution; `if (true)` works as an expression token.

---

## 6. File builtins (`mv`, `cp`, `ln`)

- `mv [-f] src... dst` — rename; copy+remove if rename fails (cross-device). `-f` overwrites.
- `cp [-r] [-f] src... dst` — copy files; `-r` copies directories.
- `ln [-s] [-f] target link` — hard link (`os.Link`) or symlink (`-s`). Symlinks may fail on Windows without developer mode.

Multiple sources require `dst` to be a directory.

---

## 7. Grammar (implemented)

```ebnf
Program         ::= Statement* EOF
Statement       ::= Pipeline (";" | NEWLINE)*
Pipeline        ::= Command ( ("|" | "|>") ("$" Identifier)? Command )*
Command         ::= Assignment | SimpleCommand

Assignment      ::= (Identifier | SubscriptTarget) "=" Expression
SubscriptTarget ::= Identifier "[" (String | Integer | Expression) "]"

SimpleCommand   ::= Word+ Redirection*
Redirection     ::= "<" Word | ">" Word | ">>" Word | "2>" Word | "2>>" Word | "2>&1"

Word            ::= QuotedString | SingleQuotedString | CodeBlock | ArrayLiteral
                  | DictLiteral | CommandSubst | VariableRef | PerlQuote
                  | UFCSAccess | PlainWord

CodeBlock       ::= "(" Statement* ")"
ArrayLiteral    ::= "{" Word* "}"
DictLiteral     ::= "{" (Key ":" Value (","?))* "}"
CommandSubst    ::= "[" Statement "]"
VariableRef     ::= "$" Identifier | "${" Identifier "}"

PerlQuote       ::= "p"  Delimiter Text Delimiter ( "with" Options )?
                  | "p!" Delimiter Text Delimiter ( "with" Options )?
                  | "q"  Delimiter Text Delimiter
                  | "qq" Delimiter Text Delimiter
                  | "qx" Delimiter Text Delimiter
                  | "qw" Delimiter Words Delimiter

UFCSAccess      ::= Root ("." MethodCall | "." FieldAccess | "[" Subscript "]")*
Expression      ::= "(" LogicalOrExpr ")"
```

**Not in the grammar:** `&&` / `||` command lists, `&` background, `$(...)`, here-documents, `case`/`esac`. Use `if`/`while` and pipelines instead.

---

## 8. Prompting, tools, and editor (reference)

`p(...)` / `p!(...)` (stream) and `prompt` / `p` commands send a chat completion with registered tools. By default PCL **follows `tool_calls`**: execute, append `role=tool` observations, repeat until the model stops or `max_turns` (default 50). Opt out: `with { agent: false }` or `max_turns: 1`.

Reasoning is taken from API `reasoning_content` and `<think>…</think>` (`$x.reasoning`, `$x.thought`). Flattened tool calls from all turns stay on `$x.tools` / `$x.tools_used()`. Agent steps: `$x.steps`.

Default tools: `sh` (`cmd`), `read_file` (`path`), `write_file` (`path`, `content`), `read_skill` (`name`). User tools: `tool name (params) ( body )` — params are bound when the model calls the tool.

**Skills:** scan `~/.pcl/skills`, `<cwd>/.pcl/skills`, `<cwd>/.grok/skills`, `<cwd>/skills` for `*/SKILL.md`. Catalog (name + description) is appended to the system prompt. Full body is loaded only via `read_skill`. Rescan after `cd`; print gained/dropped names.

**MCP:** stdio only (`github.com/modelcontextprotocol/go-sdk`). `mcp add name -- cmd args…` spawns the server, `tools/list`, registers each tool as `name_toolname`. `mcp list` / `mcp tools` / `mcp remove`. Valid in `config.pcl`. Sessions closed on process exit. Not implemented: HTTP/SSE, OAuth, resources, prompts, sampling.

`$x.files()` scans tool-call paths and markdown fences. `.vim()` / `OpenMultipleInEditor` launches `PCL_EDITOR` or `EDITOR` or `nvim`/`vim` with `-p` for multiple files.

`ai_config` keys: `provider`, `api_base`, `api_key` (literal or `$ENV`), `model`, `temperature`, `system_prompt`, `prompt`, `multiline_prompt`.

FFI (`ffi::bind`, `load_go`) and pre-bound `math.*` / `strings.*` / `regexp.*` / `time.*` / `os.*` / `filepath.*` / `crypto.*` / `json.*` are embedding features, not required for shell use.

---

## 8.1 REPL inline streaming (`pkg/repl/repl.go`, `jobWriter`)

`p(...)` / `agent` jobs stream **inline** instead of into a pinned region:
completed lines are written above the prompt through readline's own stdout
writer (`wrapWriter` erases the prompt, emits, redraws it below), and the
in-flight partial line is rewritten in place (wrapped to the terminal width;
previous partial rows erased with `CSI A` + `CSI 2K` before each redraw).
Wrapping is measured in display cells (`mattn/go-runewidth`): wide runes count
double, combining marks zero, tabs advance to the next 8-column stop, ANSI CSI
sequences are ignored. Each update is batched into a single write to the
prompt writer and in-place redraws are throttled to 50 ms; a `\r` in the
in-flight line restarts it (progress-bar style).

Because there is no reserved screen region, there is no layout contract for
Ctrl+L, `clear`/`cls`, or terminal resizes to break — the terminal's native
scrollback and prompt behavior are untouched. All stream writes are
serialized under `REPL.outMu`. Each job runs on an `Interpreter.JobView`
(§2) with its own context, stream writer and cloned IO service, so the
foreground prompt keeps working while the job runs; the job's chat history is
merged back when it finishes.

Platform bits: `terminal_windows.go` / `terminal_unix.go` provide
`InitTerminal` (UTF-8 + VT mode on Windows), `TermWidth`, `TermHeight`.

Headless verification: `tests/conpty` spawns `pcl.exe` in a fresh console
(`CREATE_NEW_CONSOLE`), attaches with `AttachConsole`, injects keystrokes
with `WriteConsoleInput`, and scrapes the screen buffer
(`ReadConsoleOutputCharacterW`) at 80ms intervals into
`tests/conpty/frames.log`. (True ConPTY pipes do not deliver output inside
the sandbox, hence the attach-and-scrape approach.)

---

## 8.1.1 Pipelines, jobs and shell sessions

**Pipeline execution.** In a multi-command pipeline every stage is evaluated
once. If every stage resolves to an external program, the whole pipeline runs
through real OS pipes (`DefaultProcessService.ExecutePipeline`) so output
streams: all stages start first, each pipe's write end closes when its producer
exits and its read end when its consumer exits, so an early-exiting consumer
(`yes | head -1`) unblocks the producer instead of deadlocking, and the exit
code is the last stage's. If any stage is a builtin, proc, alias or FFI binding,
the stages run in-process in order, piping each stage's captured output into
the next (buffer-backed, so a builtin works in a pipeline on every OS);
`|> $var` taps capture the same buffers.

**Jobs.** The REPL starts `p(...)`/`agent` as background jobs on a job view
(§2): the foreground interpreter is never mutated while a job runs, and the
job's chat history is folded back under the chat lock when it finishes. Jobs
are serialised by the REPL's AI mutex.

**Shell sessions** (`pkg/shell/session.go`, used by the `sh` tool): each
`sh` call captures stdout/stderr with a byte cap (`MaxNotifyBytes`, 1 MiB per
stream, keeping the most recent output), the live writer is serialised across
the two copy goroutines, and finished sessions are removed from the global
store so long-lived processes do not accumulate entries.

---

## 8.2 Lively shell harness (`pkg/harness`)

A full-screen, crush-style terminal shell. The transcript is an ordinary
shell; every agent command (`p(...)`, `p!(...)`, `prompt`, `agent`) spawns a
**band**: a tiny living character beside its own scrollable shell buffer.
Several agent commands run at once, so several characters coexist.

```
┌ pcl ──────────────────────────────────────── 3 agent(s) · 2 running · 12:04 ┐  header
│ ~/src/app                                                                   │
│ pcl> cat go.mod | head -2                                                   │  transcript
│ module pcl                                                                  │  (shell)
├─ ◐ agent 1  p(fix the failing tests)  running  0:42 ───────────────────────┤
│   ▄▄▄▄    ● sh  go test ./...                                               │  band
│  █ ██ █   ⎿ ok pcl/pkg/core                                                 │  (character
│   ████    ⎿ FAIL tests/pipeline_test.go:44                                  │   + buffer)
├─ ✓ agent 2  agent summarize the readme  done  0:07 ────────────────────────┤
│   ▄▄▄▄    The README describes PCL as …                                     │
├─────────────────────────────────────────────────────────────────────────────┤
│ pcl> _                                                                      │  prompt
└─────────────────────────────────────────────────────────────────────────────┘
```

### Packages

| Package | Owns | Depends on |
|---|---|---|
| `assets` | `//go:embed sprites` tree + credits | – |
| `pkg/harness/termdraw` | image -> terminal cells (half-block truecolor, ASCII fallback) | image/color |
| `pkg/harness/art` | sprite library (sheet discovery, frames) + render cache | assets, termdraw |
| `pkg/harness/character` | the living character FSM (Idle/Walk/Work/Done/Error/Cancelled) | – |
| `pkg/harness/panel` | bounded scrollback buffer + scroll viewport | – |
| `pkg/harness/job` | one agent command: goroutine, status, elapsed, panel | panel |
| `pkg/harness/session` | per-agent interpreter + cloned service locator | interp, builtins, services |
| `pkg/harness` | Bubble Tea model: layout, transcript, arena, prompt, keys | all of the above |

Dependency direction never cycles: `job`/`panel`/`character` know nothing about
Bubble Tea; the model consumes their snapshots.

### Rendering: pixels in a terminal

`termdraw.RasterizeCanvas` fits a source image into a `cols x rows` cell box with
the pixel canvas `cols x 2*rows` (aspect-preserving, centred). Shrinking uses an
**area average (box filter)** with premultiplied alpha and an alpha threshold,
so a large sprite reduced to a few cells stays clean instead of aliasing;
growing uses nearest-neighbour so pixel art stays blocky. Each cell packs two
stacked pixels into the lower-half-block glyph `▄` (U+2584): the upper pixel
becomes the cell background, the lower pixel the foreground (truecolor SGR).
`art.Cache` memoises the rendered sprite per (sheet, frame, cols, rows, mode).
`termdraw.DetectMode` picks half-block or a monochrome luminance ramp
(`NO_COLOR`, `COLORTERM`, `TERM`). The character is small by default (~6 cells
wide, `--sprite-cols` / `Options.CharCols`); its row count follows the active
sheet's art aspect. Every agent uses the same sheet (`--sheet`, default
`kenney` — a CC0 8x8 roguelike sprite; see assets/CREDITS.md).

### Character FSM (`pkg/harness/character`)

```
        WalkTo                     Work                Done()
 ┌────┐ ──────► ┌──────┐  arrival  ┌──────┐  job done  ┌──────┐ DoneDur ┌──────┐
 │Idle│         │ Walk │ ────────► │ Work │ ─────────► │ Done │ ──────► │ Idle │
 └────┘ ◄────── └──────┘           └──────┘            └──────┘         └──────┘
   ▲                                job error/cancel: Fail()/Cancel()
   └──────────────── ErrorDur ◄──── ┌───────┐ / ┌───────────┐
                                    │ Error │   │ Cancelled │
                                    └───────┘   └───────────┘
```

`Tick(dt)` returns edge events (`EvArrived`, `EvBeat`); `Snapshot()` yields the
frame the renderer draws (idle breathing, 4-beat walk, 2-beat work bob, win).
Walk movement is axis-locked. A character starts left of its gutter slot
(`x = -24`) and walks in, so a new agent visibly arrives.

### Concurrency: one interpreter per agent

The base interpreter built by `cmd/pcl` owns the shared services, config and AI
tools. `session.Executor` clones the service locator per run: FS/Process/AI/
Config are shared (pointers), but the IO service writes to that run's panel, and
each run gets a **fresh** interpreter, so scope, chat history and stream writer
are private. `builtins.RegisterAIBuiltins` registers the default AI tools only
once (guarded by `GetTool("sh")`), so a second interpreter cannot clobber the
tool context captured by the first. Foreground (non-agent) commands run on the
base interpreter with IO redirected into the transcript, serialised by a mutex.

### Input

| Key | Action |
|---|---|
| type / Enter | edit the prompt; Enter submits (agent -> band, else transcript) |
| Up / Down | history (prompt focus) or scroll the focused band |
| Left / Right / Home / End / Backspace / Delete | prompt editing |
| Tab / Shift+Tab | cycle focus: prompt -> band 0 -> … -> prompt |
| PgUp / PgDn | scroll the focused band, else the transcript |
| `x` (band focused) | cancel the focused agent |
| Esc | return focus to the prompt |
| Ctrl+C | cancel the focused agent, else all |
| Ctrl+L | clear the transcript |
| mouse wheel | scroll the band under the cursor, else the transcript |
| Ctrl+Q | quit |
| `jobs` / `clear` / `compact` / `exit` | list agents / clear transcript / drop finished bands / quit |

Layout: header (1) + shell region (transcript output followed by the prompt line,
rendered top-down so the prompt follows the last output line) + bands. The
prompt line scrolls horizontally so the cursor stays visible on long commands.
Each band is about a quarter of the screen; the character sits in a small left
gutter (~8 cells wide, cursor-like, rows derived from the art aspect) and the
agent's output pane fills the rest. At most 4 bands show and the arena scrolls
to the focused band. With no bands the shell fills the screen.

### Entry

Interactive runs attached to a terminal open the harness by default; `--classic`
forces the readline REPL, `--tui` forces the harness. `-c`, script files and
non-TTY runs are unchanged. `--dump-frames N` renders N harness frames to stdout
(no terminal required) for headless verification.

### Verification

`pkg/harness/...` tests cover: the character FSM, the rasterizer (golden cells +
SGR), the sprite library/cache, the panel scroll/clamp/follow, the job
lifecycle, session isolation, layout geometry, focus cycling, scroll routing,
submit -> spawn, and an end-to-end `Dump` through the mock AI client. Manual:
`pcl --mock-ai` in a terminal, then `p(hello)`, `agent fix the tests`.

---

## 9. Language notes

**Blocks and arithmetic** — `( ... )` for bodies, conditions, and expressions:

```pcl
while ($counter <= 3) ( counter = ($counter + 1) )
if ($a > $b) ( puts "A > B" ) else ( puts "A <= B" )
```

**Arrays / dicts** — `{ apple banana }`, `{ name: "PCL", version: 1 }`.

**Staged pipelines** — `cat access.log |> $raw | grep "500" |> $errors`.

**UFCS files / regex** — `"f".exists()`, `.read()`, `.matches()`, `.replace()`.

**Agent / editor** — `p(...)` runs a tool-call loop by default (native `tool_calls`, execute, observe, repeat). Reasoning comes from `reasoning_content` and `<think>`. Opt out: `with { agent: false }`. `$x.files()`, `$x.vim()` (`nvim -p`).

## License

PolyForm Noncommercial License 1.0.0. Copyright (C) 2026 Xyzzy Apps \<xyzzyapps@gmail.com\>. Commercial use requires a separate license.

---

## 10. Verification

`go test -v ./tests/...` covers UTF-8 values, parser, interpreter (`while`, `break`/`continue`, procs), shell (`export` vs OS env, `true`/`false` `$status`, `mv`/`cp`/`ln`), pipelines (including early-exit deadlock regression and in-process builtin stages), aliases (including chains), glob, history, FFI, agent mocks, subscript assignment, and finished-session cleanup. CI (`.github/workflows/ci.yml`) runs `gofmt`, `go vet` and `go test -race` on Ubuntu and Windows.
