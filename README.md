# PCL - Prompt command language

[![Built with Grok](https://img.shields.io/badge/Built_with-Grok-000000?style=flat&logo=xai&logoColor=white)](https://grok.com)

A command shell inspired by tcl that can **run programs**, **edit in Neovim**, and **talk to a model** in the same session.

Type at a prompt. Pipe output. `cd` around. Ask `p(...)` to read files, write files, and run commands until it has an answer — then open whatever it touched in vim.

```
pcl>
```

---

## Start

```powershell
go build -o pcl.exe ./cmd/pcl
go build -o p.exe ./cmd/p
copy config.pcl.example config.pcl
$env:OPENCODE_API_KEY = "your-api-key"
.\pcl.exe              # opens the full-screen lively shell
.\pcl.exe --classic    # classic line REPL instead
```

No key yet? Offline mock:

```powershell
.\pcl.exe --mock-ai
```

Run a script instead of the REPL: `.\pcl.exe demo.pcl`  
One shot: `.\pcl.exe -c "pwd"`

History lives in `~/.pcl_history` (`history`, `history clear`). **Tab** completes commands, files, `$vars`, and `ai_config` keys. After `ls`, `cd`, `cat`, `mv`, and the other file commands, type a **space** then Tab to complete filenames (`ls <Tab>`, `ls README<Tab>`). `ls<Tab>` with no space still completes the command name.  
`p(...)` / `agent` run **in the background** and stream **inline**: completed lines print above the prompt and the in-flight line updates in place, so the terminal's own scrollback and the `pcl>` prompt both keep working — you can keep typing, and Ctrl+L / `clear` / resizing never corrupt anything. Tool use looks like other agents (`● write_file  path`, result underneath). `jobs` lists running jobs. Ctrl+C stops a running prompt.  
Editor: `nvim` if it’s on `PATH`, or set `PCL_EDITOR` / `EDITOR`.

Startup file: `config.pcl` in the current directory, or `~/.pclrc`. The standalone `p` binary uses the same file.

---

## Lively shell (full-screen)

On a terminal, `pcl` opens a full-screen shell where the top is an ordinary
shell and every agent command spawns a **little living character** beside its
own scrollable output window. Run several at once and you get a tiny game
screen of agents working.

```
┌ pcl ──────────────────────────────────────── 3 agent(s) · 2 running · 12:04 ┐
│ pcl> cat go.mod | head -2                                                   │
│ module pcl                                                                  │
├─ ◐ agent 1  p(fix the failing tests)  running  0:42 ───────────────────────┤
│   ▄▄▄▄    ● sh  go test ./...                                               │
│  █ ██ █   ⎿ ok pcl/pkg/core                                                 │
│   ████    ⎿ FAIL tests/pipeline_test.go:44                                  │
├─ ✓ agent 2  agent summarize the readme  done  0:07 ────────────────────────┤
│   ▄▄▄▄    The README describes PCL as …                                     │
├─────────────────────────────────────────────────────────────────────────────┤
│ pcl> _                                                                      │
└─────────────────────────────────────────────────────────────────────────────┘
```

- Type a command and press Enter. `p(...)`, `p!(...)`, `prompt` and `agent`
  spawn a character band; anything else streams into the shell transcript.
- The shell reads top-down: output is appended and the prompt follows the last
  line (it is not pinned to the bottom of the screen).
- Each band shows a small character (about 6 cells wide by default, tunable with
  `--sprite-cols`) beside that agent's streamed tokens and tool traces. The
  default character is Kenney's CC0 8x8 roguelike sprite (`--sheet`); it is
  animated: it walks in, bobs while idle/working and hops when the command
  finishes.
- Keep typing while agents run. Up to four bands show; more scroll the arena.

| Key | Action |
|---|---|
| Tab / Shift+Tab | focus the next / previous agent (and back to the prompt) |
| PgUp / PgDn, Up / Down | scroll the focused agent (or the transcript) |
| `x` | cancel the focused agent |
| Esc | back to the prompt |
| Ctrl+C | cancel the focused agent, else all |
| Ctrl+L | clear the transcript |
| mouse wheel | scroll the pane under the cursor |
| Ctrl+Q | quit |

Meta commands: `jobs` (list agents), `clear`, `compact` (drop finished bands),
`exit`. Characters are data-driven: drop a folder of PNG frames into
`assets/sprites/<name>/` (`idle.png`, `walk0..3.png`, `win.png`; see
[assets/CREDITS.md](assets/CREDITS.md)) and it becomes a selectable character.

Flags: `--classic` (classic readline REPL), `--tui` (force the lively shell),
`--sprite-cols N` (character width in cells, default 6), `--dump-frames N`
(render N frames to stdout, no terminal needed), `--dump-sprite out.png`
(write a PNG preview of the characters). `-c`, script files and non-interactive
runs are unchanged.

---

## The shell

Everyday ash-ish commands work here — and on Windows without GNU tools:

```pcl
cd ~/src/app
pwd
ls
ls -l
ls -a
cat README.md | grep TODO
mkdir -p tmp/out
cp README.md tmp/out/
mv tmp/out/README.md tmp/out/notes.md
touch scratch.txt
rm -i scratch.txt          # asks first; rm -f to skip
```

Pipelines and taps:

```pcl
cat access.log | grep "500" | wc -l
cat access.log |> $all | grep "500" |> $errors
echo $errors
echo $status               # last exit code; also $?
```

Files as objects, not `test -f`:

```pcl
if ("config.pcl".exists()) (
    puts "config.pcl".read()
)
"notes.txt".write("hello\n")
"notes.txt".append("more\n")
```

Aliases, glob, env:

```pcl
alias ll="ls"
glob "*.go"
export EDITOR=nvim
cd -
```

Blocks use `( )`. Lists and dicts use `{ }`.

```pcl
i = 1
while ($i <= 3) (
    echo $i
    i = ($i + 1)
)
files = { main.go server.go }
```

Anything that isn’t a builtin is looked up on `PATH` (`grep`, `git`, `go`, …).

### BusyBox (`sh`)

POSIX `sh` is how the **agent `sh` tool** and the **`sh` command** run scripts (`grep`, `sed`, `test`, pipelines the model writes, and so on).

| OS | What PCL runs |
|---|---|
| Windows | `busybox sh -c "…"` |
| Linux | `sh -c "…"` |

On Windows, put **BusyBox** on `PATH` or in the current directory as `busybox.exe` (or `busybox64.exe`). Without it, `sh` fails with “busybox not found”.

A common Windows build is [BusyBox for Windows](https://frippery.org/busybox/) (or any `busybox.exe` that implements the `sh` applet). Check:

```pcl
which busybox
sh -c "echo ok && uname"
```

Linux needs a normal `/bin/sh` (dash or bash in `sh` mode). You do not need BusyBox there.

PCL builtins (`ls`, `cd`, `rm`, `echo`, …) do **not** go through BusyBox. Only `sh` and the agent’s `sh` tool do.

### `$` vs methods

Bare words are **commands**. `$name` is the **value**. Assignment has no `$`.

```pcl
x = p( summarize this repo )
x              # command named x (usually “not found”)
$x             # the response value
echo $x
puts "got $x"
```

Once you use **`.` or `()`**, it is a method on that variable — **no `$`**:

```pcl
x.vim()
x.files()
x.response
"notes.txt".read()
[glob "*.go"].vim()
```

You still need `$` for:

- the value itself: `$x`, `echo $x`, `echo $status` (also `$?`)
- strings: `"hello $name"`
- expressions: `while ($i <= 3)`, `if ($a > $b)`
- pipeline taps: `|> $errors`
- `export` / env names are not `$`: `export EDITOR=nvim`

---

## Standalone `p` (other shells)

`p` is also a library (`pkg/p`) and its own binary (`cmd/p`). Bash, PowerShell, and anything else on `PATH` can run the same prompt/agent as `p(...)` without starting the PCL REPL.

```powershell
go build -o p.exe ./cmd/p
.\p.exe summarize this repo
.\p.exe "write a commit message for the last diff"
echo "haiku about shells" | .\p.exe --agent=false
.\p.exe --mock-ai hello
```

Tokens and tool traces stream to the terminal as they arrive, same as `p(...)` in the PCL shell. `--no-stream` waits and prints the full reply at the end.

Flags: `--no-stream`, `--agent` (default true), `--max-turns`, `--model`, `--system`, `--mock-ai`, `--config path`, `-v`. Prompt is remaining args, or stdin if none.

`p` loads the same startup file as PCL: `config.pcl` in the current directory, or `~/.pclrc`, or `--config`. `ai_config` (model, api_key, api_base, system_prompt, …), `export`, `mcp add`, and `tool` all apply. `--model` / `--system` override the file.

Embed from Go:

```go
import "pcl/pkg/p"

p.RegisterDefaultTools(aiSvc, p.Env{FS: fs, Skills: skillsReg, Ctx: ctx})
resp, err := p.FromLocator(loc, nil).Run(ctx, p.Options{Prompt: "summarize this repo"})
```

---

## Prompting

`p( your ask )` is the prompt. The model can call tools (`read_file`, `write_file`, `sh`, plus any `tool` you define). PCL runs them and sends the output back until the model is done.

```pcl
x = p( read config.pcl and explain the model setting )
puts x.response
puts x.reasoning
puts x.tools_used()
```

Stream tokens as they arrive:

```pcl
p!( write a commit message for the last diff )
```

Delimiters: `p( ... )`, `p{ ... }`, `p/ ... /`. `$vars` expand inside.

Open the result in the editor:

```pcl
x = p( add a README section on install )
x.vim()
```

Longer jobs:

```pcl
x = p( fix the failing tests ) with { max_turns: 50 }
agent "inspect the repo and run tests"
```

One completion, no tool loop:

```pcl
p( haiku about shells ) with { agent: false }
```

### Skills

A skill is a folder with `SKILL.md` (YAML frontmatter `name` + `description`, then instructions). PCL lists them in the agent system prompt; the model loads the full file with the **`read_skill`** tool.

Looked up on startup and after **`cd`**:

- `~/.pcl/skills/<name>/SKILL.md`
- `./.pcl/skills/`, `./.grok/skills/`, `./skills/` in the directory you are in

Gained or dropped names print (`gained skills: pdf, review`). `skills` lists the catalog.

```pcl
skills
p( fill the W-2 using the pdf skill )
```

### MCP

Stdio MCP servers (official Go SDK). Tools show up next to `sh` / `read_file`, named `server_tool`.

```pcl
mcp add github -- npx -y @modelcontextprotocol/server-github
mcp list
mcp tools
mcp remove github
```

Same `mcp add` line works in `config.pcl`. Child processes inherit `export`ed env (`GITHUB_TOKEN`, …). HTTP/SSE MCP is not implemented.

Define a tool the model can call:

```pcl
tool summarize (path) (
    return [glob $path]
)
x = p( summarize *.go and tell me what the package does )
```

---

## Vim / Neovim

After a prompt, files the model wrote or named are on `x.files()`. `.vim()` opens them in tabs (`nvim -p`).

```pcl
x = p( generate main.go and server.go for a tiny HTTP service )
puts x.files()
x.vim()                  # all generated files, one tab each
x.files().vim()
x.reasoning.vim()        # the thought trace in a buffer
[glob "*.go"].vim()      # any list of paths
```

Same idea without AI: edit what you already have.

```pcl
[glob "pkg/**/*.go"].vim()
```

---

## Config

Copy [config.pcl.example](config.pcl.example) to `config.pcl` (gitignored) or `~/.pclrc`. It is ordinary PCL: `export`, aliases, `ai_config`. Both `pcl` and the standalone `p` binary load this file at startup (`p --config path` to pick another).

PCL speaks **OpenAI Chat Completions**. Same three knobs for every host: `api_base`, `api_key` (`$ENV` is fine), `model`.

**OpenCode**

```pcl
ai_config api_base "https://opencode.ai/zen/go/v1"
ai_config api_key "$OPENCODE_API_KEY"
ai_config model "deepseek-v4-flash"
```

**OpenAI / Codex** (API chat models, not the Codex CLI)

```pcl
ai_config api_base "https://api.openai.com/v1"
ai_config api_key "$OPENAI_API_KEY"
ai_config model "gpt-4.1"
```

**Grok (xAI)**

```pcl
ai_config api_base "https://api.x.ai/v1"
ai_config api_key "$XAI_API_KEY"
ai_config model "grok-4"
```

**OpenRouter** (Claude, Grok, OpenAI, and others behind one key)

```pcl
ai_config api_base "https://openrouter.ai/api/v1"
ai_config api_key "$OPENROUTER_API_KEY"
ai_config model "anthropic/claude-sonnet-4"
```

Native Anthropic Messages is not implemented; Claude goes through OpenRouter (or any other Chat Completions proxy). Uncomment the matching block in `config.pcl.example`.

---

Grammar, builtins vs `PATH`, environment variables, FFI, and internals: **[SPEC.md](SPEC.md)**.

## License

Copyright (C) 2026 Xyzzy Apps \<xyzzyapps@gmail.com\>.

[PolyForm Noncommercial License 1.0.0](LICENSE) — personal, research, education, hobby. Commercial use needs a separate license.
