package repl

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"pcl/pkg/builtins"
	"pcl/pkg/core"
	"pcl/pkg/interp"
	"pcl/pkg/parser"
	"pcl/pkg/services"
	"pcl/pkg/shell"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chzyer/readline"
)

// REPL is the interactive Read-Eval-Print-Loop manager.
type REPL struct {
	in      *interp.Interpreter
	io      services.IOService
	running bool
	rl      *readline.Instance

	jobMu   sync.Mutex
	aiMu    sync.Mutex
	outMu   sync.Mutex
	nextJob int64
	jobs    map[int64]*bgJob
	closed  atomic.Bool

	prompt      string
	multiPrompt string
	continuing  atomic.Bool
}

type bgJob struct {
	id      int64
	cmd     string
	running bool
	cancel  context.CancelFunc
}

// NewREPL creates a ready-to-run REPL instance with all builtins registered.
func NewREPL(in *interp.Interpreter) *REPL {
	if in == nil {
		in = interp.NewInterpreter(nil, nil)
	}

	builtins.RegisterCoreBuiltins(in)
	builtins.RegisterShellBuiltins(in)
	builtins.RegisterAIBuiltins(in)
	builtins.RegisterFFIBuiltins(in)

	r := &REPL{
		in:   in,
		io:   in.Services.IO(),
		jobs: make(map[int64]*bgJob),
	}
	in.RegisterBuiltin("jobs", r.jobsBuiltin)
	return r
}

func (r *REPL) jobsBuiltin(in *interp.Interpreter, args []*core.Value) (*core.Value, error) {
	r.jobMu.Lock()
	defer r.jobMu.Unlock()
	if len(r.jobs) == 0 {
		in.Services.IO().Println("no jobs")
		return core.NewNull(), nil
	}
	ids := make([]int64, 0, len(r.jobs))
	for id := range r.jobs {
		ids = append(ids, id)
	}
	for _, id := range ids {
		j := r.jobs[id]
		st := "done"
		if j.running {
			st = "running"
		}
		in.Services.IO().Printf("[%d] %s  %s\n", j.id, st, j.cmd)
	}
	return core.NewNull(), nil
}

// Run starts the interactive REPL loop.
func (r *REPL) Run() error {
	InitTerminal()

	prompt := r.in.Services.Config().Get("prompt")
	if prompt == "" {
		prompt = "pcl> "
	}
	multiPrompt := r.in.Services.Config().Get("multiline_prompt")
	if multiPrompt == "" {
		multiPrompt = "...> "
	}

	histPath := shell.GetHistory().Path()
	cfg := &readline.Config{
		Prompt:          prompt,
		HistoryFile:     histPath,
		AutoComplete:    &Completer{repl: r},
		InterruptPrompt: "^C",
		EOFPrompt:       "exit",
		UniqueEditLine:  false,
		FuncFilterInputRune: func(rn rune) (rune, bool) {
			if rn == readline.CharInterrupt {
				r.cancelRunningJobs()
				return rn, true
			}
			return rn, true
		},
	}
	rl, err := readline.NewEx(cfg)
	if err != nil {
		return err
	}
	defer func() {
		r.closed.Store(true)
		r.rl = nil
		_ = rl.Close()
	}()
	r.rl = rl

	r.prompt = prompt
	r.multiPrompt = multiPrompt
	r.io.Println("PCL — type a command, Tab to complete, p(...) streams inline while you keep typing")
	r.io.Println("Ctrl+C stops a running prompt  ·  long-running sh jobs keep going in the background")
	r.watchInterrupt()
	r.running = true

	var buffer strings.Builder

	for r.running {
		r.continuing.Store(buffer.Len() > 0)
		if buffer.Len() == 0 {
			rl.SetPrompt(prompt)
		} else {
			rl.SetPrompt(multiPrompt)
		}

		line, err := rl.Readline()
		if err != nil {
			if err == readline.ErrInterrupt {
				r.cancelRunningJobs()
				buffer.Reset()
				continue
			}
			if err == io.EOF {
				break
			}
			return err
		}

		if buffer.Len() > 0 {
			buffer.WriteString("\n")
		}
		buffer.WriteString(line)

		currentInput := buffer.String()
		complete, _ := parser.IsCompleteCommand(currentInput)
		if !complete {
			continue
		}

		cmdStr := strings.TrimSpace(currentInput)
		buffer.Reset()
		if cmdStr == "" {
			continue
		}

		_ = shell.GetHistory().Add(cmdStr)
		_ = rl.SaveHistory(cmdStr)

		if looksLikeAICommand(cmdStr) {
			r.startAIJob(cmdStr)
			continue
		}

		r.evalForeground(cmdStr)
	}

	return nil
}

func (r *REPL) evalForeground(cmdStr string) {
	val, err := r.in.Eval(cmdStr)
	if err != nil {
		r.io.PrintfError("Error: %v\n", err)
		return
	}
	if val != nil && val.Type() != core.TypeNull {
		strRes := val.String()
		if strRes != "" {
			r.io.Println(strRes)
		}
	}
}

func (r *REPL) watchInterrupt() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	go func() {
		for range ch {
			r.cancelRunningJobs()
		}
	}()
}

func (r *REPL) cancelRunningJobs() {
	r.jobMu.Lock()
	defer r.jobMu.Unlock()
	for _, j := range r.jobs {
		if j.running && j.cancel != nil {
			j.cancel()
		}
	}
}

func (r *REPL) startAIJob(cmdStr string) {
	id := atomic.AddInt64(&r.nextJob, 1)
	ctx, cancel := context.WithCancel(context.Background())
	j := &bgJob{id: id, cmd: trimJobPreview(cmdStr), running: true, cancel: cancel}
	r.jobMu.Lock()
	r.jobs[id] = j
	r.jobMu.Unlock()

	sw := &jobWriter{repl: r, id: id}
	sw.startThinking()
	go func() {
		defer cancel()
		r.aiMu.Lock()
		defer r.aiMu.Unlock()
		// The job runs on a view of the interpreter: own context, stream
		// writer and IO, shared scope, command tables and chat lock. The
		// foreground interpreter is never mutated while the job runs.
		jobIn := r.in.JobView(ctx, sw)
		_, err := jobIn.Eval(cmdStr)
		// Fold the job's chat history back into the shared one.
		_ = r.in.WithChat(func(chat *[]*services.AIMessage) error {
			*chat = jobIn.Chat
			return nil
		})

		r.jobMu.Lock()
		j.running = false
		r.jobMu.Unlock()

		if err != nil {
			if ctx.Err() != nil {
				fmt.Fprintf(sw, "stopped (^C)\n")
			} else {
				fmt.Fprintf(sw, "error: %v\n", err)
			}
		}
		sw.Flush()
		r.refreshPrompt()
	}()
}

func (r *REPL) refreshPrompt() {
	if r.closed.Load() {
		return
	}
	r.outMu.Lock()
	defer r.outMu.Unlock()
	if r.rl != nil {
		r.rl.Refresh()
	}
}

// jobWriter streams AI output inline: completed lines print above the prompt
// and the in-flight partial line is rewritten in place. All writes go through
// readline's own stdout writer (its wrapWriter erases the prompt, emits, then
// redraws it), so there is no pinned region and no layout contract that a
// screen reset (Ctrl+L, clear, resize) can break. Each update is batched into
// one write and in-place redraws are throttled, so a fast token stream cannot
// flood the terminal.
type jobWriter struct {
	repl    *REPL
	id      int64
	buf     bytes.Buffer
	partial string
	// nPartialLines is how many screen rows the last partial update drew
	// (after display-width wrapping); they get erased before the next draw.
	nPartialLines int
	stopped       bool
	lastDraw      time.Time
}

// partialRedrawInterval bounds how often the in-flight line is redrawn.
const partialRedrawInterval = 50 * time.Millisecond

func (w *jobWriter) startThinking() {
	w.repl.outMu.Lock()
	defer w.repl.outMu.Unlock()
	w.writeLocked("thinking…\n")
}

func (w *jobWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	w.repl.outMu.Lock()
	defer w.repl.outMu.Unlock()
	_, _ = w.buf.Write(p)
	w.drainLocked(false)
	w.partial = visiblePartial(string(bytes.TrimRight(w.buf.Bytes(), "\r")))
	if !w.stopped && time.Since(w.lastDraw) >= partialRedrawInterval {
		w.redrawPartialLocked()
		w.lastDraw = time.Now()
	}
	return len(p), nil
}

func (w *jobWriter) Flush() {
	w.repl.outMu.Lock()
	defer w.repl.outMu.Unlock()
	w.stopped = true
	w.drainLocked(true)
	var out strings.Builder
	w.erasePartialLocked(&out)
	w.writeLocked(out.String())
	w.partial = ""
}

// drainLocked emits every complete line currently buffered.
func (w *jobWriter) drainLocked(flush bool) {
	var out strings.Builder
	for {
		data := w.buf.Bytes()
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break
		}
		line := string(bytes.TrimRight(data[:i], "\r"))
		w.erasePartialLocked(&out)
		out.WriteString(line)
		out.WriteString("\n")
		w.buf.Next(i + 1)
		w.partial = ""
	}
	if flush && w.buf.Len() > 0 {
		w.erasePartialLocked(&out)
		out.WriteString(strings.TrimRight(w.buf.String(), "\r"))
		out.WriteString("\n")
		w.buf.Reset()
		w.partial = ""
	}
	w.writeLocked(out.String())
}

// redrawPartialLocked replaces the previously drawn partial rows with the
// current partial text, wrapped to the terminal width.
func (w *jobWriter) redrawPartialLocked() {
	var out strings.Builder
	w.erasePartialLocked(&out)
	if w.partial != "" {
		width := TermWidth() - 1
		if width < 20 {
			width = 79
		}
		lines := WrapDisplay(w.partial, width)
		out.WriteString(strings.Join(lines, "\n"))
		out.WriteString("\n")
		w.nPartialLines = len(lines)
	}
	w.writeLocked(out.String())
}

// erasePartialLocked queues the sequences that remove the rows drawn by the
// previous partial update, leaving the cursor at the start of the first one.
func (w *jobWriter) erasePartialLocked(out *strings.Builder) {
	for i := 0; i < w.nPartialLines; i++ {
		out.WriteString("\033[A\r\033[2K")
	}
	w.nPartialLines = 0
}

// writeLocked sends one batch through readline's stdout so the prompt is
// erased and redrawn once per update.
func (w *jobWriter) writeLocked(s string) {
	if s == "" {
		return
	}
	var out io.Writer = os.Stderr
	if w.repl.rl != nil {
		out = w.repl.rl.Stdout()
	}
	fmt.Fprint(out, s)
}

// visiblePartial returns what the terminal shows for an in-flight line:
// text after a '\r' overwrites the start of the line (progress-bar style).
func visiblePartial(raw string) string {
	i := strings.LastIndexByte(raw, '\r')
	if i < 0 {
		return raw
	}
	prefix, suffix := raw[:i], raw[i+1:]
	if len(suffix) >= len(prefix) {
		return suffix
	}
	return suffix + prefix[len(suffix):]
}

// LooksLikeAICommand reports whether a submitted line should run as an AI
// prompt/agent (p(...), p!(...), prompt ..., agent ...), possibly behind an
// assignment or a command substitution. The harness uses it to decide whether
// a command spawns a character band or streams to the shell transcript.
func LooksLikeAICommand(cmd string) bool { return looksLikeAICommand(cmd) }

func looksLikeAICommand(cmd string) bool {
	s := strings.TrimSpace(cmd)
	if i := strings.Index(s, "="); i > 0 {
		left := strings.TrimSpace(s[:i])
		if isIdent(left) {
			s = strings.TrimSpace(s[i+1:])
		}
	}
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "[") {
		end := strings.TrimSpace(s[1:])
		return looksLikeAICommand(end)
	}
	if strings.HasPrefix(s, "prompt ") || strings.HasPrefix(s, "agent ") {
		return true
	}
	if len(s) >= 2 && (s[0] == 'p' || s[0] == 'q') {
		rest := s[1:]
		if strings.HasPrefix(rest, "q") || strings.HasPrefix(rest, "x") || strings.HasPrefix(rest, "w") {
			rest = rest[1:]
		}
		if strings.HasPrefix(rest, "!") {
			rest = rest[1:]
		}
		if rest != "" && strings.ContainsRune("({[/!<", rune(rest[0])) {
			return s[0] == 'p'
		}
	}
	return false
}

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 && !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_') {
			return false
		}
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
			return false
		}
	}
	return true
}

func trimJobPreview(cmd string) string {
	cmd = strings.ReplaceAll(cmd, "\n", " ")
	if len(cmd) > 80 {
		return cmd[:80] + "…"
	}
	return cmd
}
