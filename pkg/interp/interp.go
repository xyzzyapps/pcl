package interp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"pcl/pkg/core"
	"pcl/pkg/ffi"
	"pcl/pkg/mcpctl"
	"pcl/pkg/parser"
	"pcl/pkg/services"
	"pcl/pkg/skills"
	"strconv"
	"strings"
	"sync"
)

// BuiltinFunc is the signature for built-in PCL commands.
type BuiltinFunc func(in *Interpreter, args []*core.Value) (*core.Value, error)

// Interpreter is the main runtime execution engine.
//
// An Interpreter is not safe for concurrent Eval calls on the same instance:
// scope frames, the context and the stream writer are per-run state. JobView
// derives a second Interpreter that shares the command tables, the scope and
// the chat history (all protected by shared locks) but carries its own
// context, stream writer and IO service, so a background job can run next to
// the foreground shell.
type Interpreter struct {
	mu           *sync.RWMutex
	chatMu       *sync.Mutex
	Ctx          context.Context
	Scope        *Scope
	Services     *services.ServiceLocator
	Builtins     map[string]BuiltinFunc
	Procs        map[string]*ProcDef
	Aliases      map[string]string
	StreamWriter io.Writer
	Skills       *skills.Registry
	MCP          *mcpctl.Manager
	Chat         []*services.AIMessage
}

// NewInterpreter constructs a new Interpreter.
func NewInterpreter(ctx context.Context, loc *services.ServiceLocator) *Interpreter {
	if ctx == nil {
		ctx = context.Background()
	}
	if loc == nil {
		loc = services.GetLocator()
	}

	return &Interpreter{
		mu:       &sync.RWMutex{},
		chatMu:   &sync.Mutex{},
		Ctx:      ctx,
		Scope:    NewScope(nil),
		Services: loc,
		Builtins: make(map[string]BuiltinFunc),
		Procs:    make(map[string]*ProcDef),
		Aliases:  make(map[string]string),
		Skills:   skills.NewRegistry(),
		MCP:      mcpctl.NewManager(),
	}
}

// RegisterBuiltin registers a native command into the interpreter.
func (in *Interpreter) RegisterBuiltin(name string, fn BuiltinFunc) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.Builtins[name] = fn
}

// Builtin returns a registered builtin by name.
func (in *Interpreter) Builtin(name string) BuiltinFunc {
	in.mu.RLock()
	defer in.mu.RUnlock()
	return in.Builtins[name]
}

// RegisterProc registers a user-defined procedure (also exposed as an AI tool).
func (in *Interpreter) RegisterProc(name string, proc *ProcDef) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.Procs[name] = proc
}

// LookupProc returns a registered procedure by name.
func (in *Interpreter) LookupProc(name string) (*ProcDef, bool) {
	in.mu.RLock()
	defer in.mu.RUnlock()
	proc, ok := in.Procs[name]
	return proc, ok
}

// RegisterAlias sets a command alias.
func (in *Interpreter) RegisterAlias(name, command string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.Aliases[name] = command
}

// UnregisterAlias removes a command alias.
func (in *Interpreter) UnregisterAlias(name string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	delete(in.Aliases, name)
}

// SnapshotAliases returns a copy of the current alias table.
func (in *Interpreter) SnapshotAliases() map[string]string {
	in.mu.RLock()
	defer in.mu.RUnlock()
	out := make(map[string]string, len(in.Aliases))
	for k, v := range in.Aliases {
		out[k] = v
	}
	return out
}

// WithChat runs fn while holding the chat lock. The chat history is shared
// between an interpreter and its job views, so every read or write of Chat
// must go through here when more than one goroutine can touch it.
func (in *Interpreter) WithChat(fn func(chat *[]*services.AIMessage) error) error {
	in.chatMu.Lock()
	defer in.chatMu.Unlock()
	return fn(&in.Chat)
}

// JobView derives an Interpreter for one background job: it shares the scope,
// command tables, skills, MCP manager and chat history, but gets its own
// context, stream writer and IO service (writing to sw). The parent
// interpreter is untouched while the job runs.
func (in *Interpreter) JobView(ctx context.Context, sw io.Writer) *Interpreter {
	if ctx == nil {
		ctx = context.Background()
	}
	loc := services.NewServiceLocator()
	if in.Services != nil {
		loc.SetFS(in.Services.FS())
		loc.SetProcess(in.Services.Process())
		loc.SetAI(in.Services.AI())
		loc.SetConfig(in.Services.Config())
		var stdin io.Reader
		if in.Services.IO() != nil {
			stdin = in.Services.IO().Stdin()
		}
		loc.SetIO(services.NewCustomIOService(stdin, sw, sw))
	}
	return &Interpreter{
		mu:           in.mu,
		chatMu:       in.chatMu,
		Ctx:          ctx,
		Scope:        in.Scope,
		Services:     loc,
		Builtins:     in.Builtins,
		Procs:        in.Procs,
		Aliases:      in.Aliases,
		StreamWriter: sw,
		Skills:       in.Skills,
		MCP:          in.MCP,
		Chat:         in.Chat,
	}
}

// EffectiveSystemPrompt is the configured system prompt plus the skill catalog.
func (in *Interpreter) EffectiveSystemPrompt() string {
	base := ""
	if in.Services != nil && in.Services.Config() != nil {
		base = in.Services.Config().Get("system_prompt")
	}
	if in.Skills == nil {
		return base
	}
	return skills.CatalogPrompt(base, in.Skills.List())
}

func (in *Interpreter) CommandNames() []string {
	in.mu.RLock()
	defer in.mu.RUnlock()
	names := make([]string, 0, len(in.Builtins)+len(in.Aliases)+len(in.Procs))
	for n := range in.Builtins {
		names = append(names, n)
	}
	for n := range in.Aliases {
		names = append(names, n)
	}
	for n := range in.Procs {
		names = append(names, n)
	}
	return names
}

// Eval parses and evaluates a PCL script.
func (in *Interpreter) Eval(scriptStr string) (*core.Value, error) {
	script, err := parser.Parse(scriptStr)
	if err != nil {
		return nil, err
	}
	return in.EvalScript(script)
}

// EvalScript executes a parsed ScriptNode.
func (in *Interpreter) EvalScript(script *parser.ScriptNode) (*core.Value, error) {
	if script == nil || len(script.Statements) == 0 {
		return core.NewNull(), nil
	}

	var lastVal *core.Value = core.NewNull()
	for _, stmt := range script.Statements {
		val, err := in.EvalPipeline(stmt)
		if err != nil {
			return nil, err
		}
		lastVal = val
	}
	return lastVal, nil
}

// ExecuteToolCall executes an AI ToolCall against registered procedures, builtins, or FFI bindings.
func (in *Interpreter) ExecuteToolCall(call *core.ToolCall) (*core.Value, error) {
	if call == nil {
		return core.NewNull(), nil
	}

	// 1. If explicit ExecFn is attached
	if call.ExecFn != nil {
		return call.ExecFn(call.Arguments)
	}

	// 2. Check if registered in AI service
	if in.Services != nil && in.Services.AI() != nil {
		if tc, ok := in.Services.AI().GetTool(call.Name); ok && tc.ExecFn != nil {
			return tc.ExecFn(call.Arguments)
		}
	}

	// 2. Convert Arguments map to positional Value list if matching procedure parameters
	args := make([]*core.Value, 0)
	in.mu.RLock()
	proc, ok := in.Procs[call.Name]
	in.mu.RUnlock()

	if ok && proc != nil {
		for _, p := range proc.Params {
			if v, exists := call.Arguments[p]; exists {
				args = append(args, core.FromNative(v))
			} else {
				args = append(args, core.NewNull())
			}
		}
		return in.CallProc(proc, args)
	}

	// 3. Fallback: Dispatch to command / builtin / FFI
	if cmdVal, exists := call.Arguments["cmd"]; exists {
		args = append(args, core.FromNative(cmdVal))
	} else if codeVal, exists := call.Arguments["code"]; exists {
		args = append(args, core.FromNative(codeVal))
	} else {
		for _, v := range call.Arguments {
			args = append(args, core.FromNative(v))
		}
	}
	return in.Dispatch(call.Name, args, nil)
}

// ListTools returns all tools available in the interpreter and AI service.
func (in *Interpreter) ListTools() []*core.ToolCall {
	if in.Services != nil && in.Services.AI() != nil {
		return in.Services.AI().ListTools()
	}
	return nil
}

// EvalPipeline executes a pipeline of commands connected by '|' or staged by '|> $var'.
func (in *Interpreter) EvalPipeline(pipeline *parser.PipelineNode) (*core.Value, error) {
	if pipeline == nil || len(pipeline.Commands) == 0 {
		return core.NewNull(), nil
	}

	// Single command execution
	if len(pipeline.Commands) == 1 {
		res, err := in.EvalCommand(pipeline.Commands[0])
		if err != nil {
			if !core.IsFlow(err) {
				in.Scope.Set("status", core.NewInt(1))
				in.Scope.Set("?", core.NewInt(1))
			}
			return nil, err
		}
		if len(pipeline.TapVars) > 0 && pipeline.TapVars[0] != "" {
			in.Scope.Set(pipeline.TapVars[0], res)
		}
		exit := int64(0)
		if res != nil && res.Type() == core.TypeBool && !res.AsBool() {
			exit = 1
		}
		in.Scope.Set("status", core.NewInt(exit))
		in.Scope.Set("?", core.NewInt(exit))
		return res, nil
	}

	// Multiple commands in pipeline. Evaluate every stage exactly once, then
	// choose an execution model:
	//   - all stages are external commands: hand the whole pipeline to the
	//     process service so output streams through real OS pipes;
	//   - any stage is a builtin/proc/alias/FFI: run the stages in-process so
	//     PCL builtins work inside pipelines on every OS (echo, puts, glob, …).
	type stage struct {
		name string
		args []*core.Value
		cmd  *parser.CommandNode
		tap  string
	}
	stages := make([]stage, 0, len(pipeline.Commands))
	for i, cmd := range pipeline.Commands {
		evaluatedWords, err := in.evaluateCommandWords(cmd)
		if err != nil {
			return nil, err
		}
		if len(evaluatedWords) == 0 {
			continue
		}
		tap := ""
		if i < len(pipeline.TapVars) {
			tap = pipeline.TapVars[i]
		}
		stages = append(stages, stage{
			name: evaluatedWords[0].String(),
			args: evaluatedWords[1:],
			cmd:  cmd,
			tap:  tap,
		})
	}
	if len(stages) == 0 {
		return core.NewNull(), nil
	}

	hasInternal := false
	for _, st := range stages {
		if in.isInternalCommand(st.name) {
			hasInternal = true
			break
		}
	}

	if hasInternal {
		var input io.Reader = in.Services.IO().Stdin()
		var lastVal *core.Value = core.NewNull()
		exitCode := 0
		for i, st := range stages {
			isLast := i == len(stages)-1
			var captured bytes.Buffer
			var stdout io.Writer = &captured
			switch {
			case isLast && st.tap == "":
				stdout = in.Services.IO().Stdout()
			case isLast:
				stdout = io.MultiWriter(in.Services.IO().Stdout(), &captured)
			}

			if in.isInternalCommand(st.name) {
				savedIO := in.Services.IO()
				in.Services.SetIO(services.NewCustomIOService(input, stdout, savedIO.Stderr()))
				val, err := in.Dispatch(st.name, st.args, st.cmd.Redirections)
				in.Services.SetIO(savedIO)
				if err != nil {
					in.setStatus(1)
					return nil, err
				}
				lastVal = val
				exitCode = 0
				if val != nil && val.Type() == core.TypeBool && !val.AsBool() {
					exitCode = 1
				}
			} else {
				strArgs := make([]string, len(st.args))
				for j, a := range st.args {
					strArgs[j] = a.String()
				}
				res, err := in.Services.Process().ExecutePipeline(
					in.Ctx,
					[]services.CommandSpec{{Name: st.name, Args: strArgs, Redirections: st.cmd.Redirections}},
					input,
					stdout,
					in.Services.IO().Stderr(),
				)
				if err != nil {
					in.setStatus(1)
					return nil, err
				}
				if res != nil {
					exitCode = res.ExitCode
				}
			}

			if st.tap != "" {
				in.Scope.Set(st.tap, core.NewString(strings.TrimRight(captured.String(), "\r\n")))
			}
			input = bytes.NewReader(captured.Bytes())
		}
		in.setStatus(exitCode)
		return lastVal, nil
	}

	specs := make([]services.CommandSpec, 0, len(stages))
	for _, st := range stages {
		args := make([]string, len(st.args))
		for j, a := range st.args {
			args[j] = a.String()
		}
		var tapBuf *bytes.Buffer
		if st.tap != "" {
			tapBuf = &bytes.Buffer{}
		}
		specs = append(specs, services.CommandSpec{
			Name:         st.name,
			Args:         args,
			Redirections: st.cmd.Redirections,
			TapBuffer:    tapBuf,
		})
	}

	res, err := in.Services.Process().ExecutePipeline(
		in.Ctx,
		specs,
		in.Services.IO().Stdin(),
		in.Services.IO().Stdout(),
		in.Services.IO().Stderr(),
	)

	exitCode := 0
	if res != nil {
		exitCode = res.ExitCode
	}
	if err != nil {
		exitCode = 1
	}

	in.setStatus(exitCode)

	if err != nil {
		return nil, err
	}

	// Bind captured stage outputs to tap variables
	for i, spec := range specs {
		if spec.TapBuffer != nil && stages[i].tap != "" {
			captured := strings.TrimRight(spec.TapBuffer.String(), "\r\n")
			in.Scope.Set(stages[i].tap, core.NewString(captured))
		}
	}

	return core.NewInt(int64(exitCode)), nil
}

// isInternalCommand reports whether name resolves to an in-process command
// (builtin, proc, alias or FFI binding) rather than an external program.
func (in *Interpreter) isInternalCommand(name string) bool {
	in.mu.RLock()
	_, isBuiltin := in.Builtins[name]
	_, isProc := in.Procs[name]
	_, isAlias := in.Aliases[name]
	in.mu.RUnlock()
	if isBuiltin || isProc || isAlias {
		return true
	}
	_, ok := ffi.GetRegistry().Lookup(name)
	return ok
}

// setStatus records the last exit code in $status and $?.
func (in *Interpreter) setStatus(code int) {
	in.Scope.Set("status", core.NewInt(int64(code)))
	in.Scope.Set("?", core.NewInt(int64(code)))
}

// EvalCommand executes a single command node.
func (in *Interpreter) EvalCommand(cmd *parser.CommandNode) (*core.Value, error) {
	if cmd == nil {
		return core.NewNull(), nil
	}

	// 1. Handle Assignment: x = <expr> or x["key"] = <expr>
	if cmd.IsAssignment {
		var val *core.Value
		var err error
		if cmd.AssignValue != nil && len(cmd.AssignValue.Tokens) == 1 {
			tok := cmd.AssignValue.Tokens[0]
			if tok.Type == parser.TokParen {
				val, err = in.EvalExpr(tok.Value)
			} else {
				val, err = in.EvalWord(tok)
			}
		} else {
			val, err = in.EvalCommand(cmd.AssignValue)
		}
		if err != nil {
			return nil, err
		}

		target := cmd.AssignTarget
		// Check if target is subscript assignment: x["key"] = val or x[0] = val
		if strings.Contains(target, "[") {
			return in.assignSubscript(target, val)
		}

		in.Scope.Set(target, val)
		return val, nil
	}

	// 2. Evaluate words in command
	evaluatedWords, err := in.evaluateCommandWords(cmd)
	if err != nil {
		return nil, err
	}

	if len(evaluatedWords) == 0 {
		return core.NewNull(), nil
	}

	// 3. Check for standalone single-word expression evaluation (e.g. $x.response, p{...}, [cmd])
	if len(evaluatedWords) == 1 && (cmd.Tokens[0].Type == parser.TokPerlPrompt || cmd.Tokens[0].Type == parser.TokVariable || cmd.Tokens[0].Type == parser.TokBracket || parser.IsUFCSOrAccessExpr(cmd.Tokens[0].Value)) {
		return evaluatedWords[0], nil
	}

	cmdName := evaluatedWords[0].String()
	cmdArgs := evaluatedWords[1:]

	// 4. Dispatch Command
	return in.Dispatch(cmdName, cmdArgs, cmd.Redirections)
}

func (in *Interpreter) assignSubscript(target string, val *core.Value) (*core.Value, error) {
	chain, err := parser.ParseAccessChain(target)
	if err != nil {
		return nil, err
	}
	varName := strings.TrimPrefix(chain.Root, "$")
	existing, ok := in.Scope.Get(varName)
	if !ok {
		// Initialize as dict
		existing = core.NewDict(nil)
		in.Scope.Set(varName, existing)
	}

	if existing.Type() == core.TypeDict {
		if len(chain.Ops) > 0 && chain.Ops[0].Type == parser.OpIndex {
			existing.DictVal[chain.Ops[0].Index] = val
			return val, nil
		}
	}

	if existing.Type() == core.TypeList {
		if len(chain.Ops) > 0 && chain.Ops[0].Type == parser.OpIndex {
			idx, convErr := strconv.Atoi(chain.Ops[0].Index)
			if convErr != nil {
				return nil, fmt.Errorf("list index %q is not an integer", chain.Ops[0].Index)
			}
			if idx < 0 || idx >= len(existing.ListVal) {
				return nil, fmt.Errorf("list index %d out of range (len %d)", idx, len(existing.ListVal))
			}
			existing.ListVal[idx] = val
			return val, nil
		}
	}

	return nil, fmt.Errorf("cannot assign subscript on %s", existing.Type())
}

func (in *Interpreter) evaluateCommandWords(cmd *parser.CommandNode) ([]*core.Value, error) {
	words := make([]*core.Value, 0, len(cmd.Tokens))
	for _, tok := range cmd.Tokens {
		var val *core.Value
		var err error
		if tok.Type == parser.TokPerlPrompt && cmd.PromptOpt != "" {
			isStream := strings.HasPrefix(tok.Value, "!")
			promptBody := strings.TrimPrefix(tok.Value, "!")
			expanded, expErr := in.interpolateString(promptBody)
			if expErr != nil {
				return nil, expErr
			}
			val, err = in.RunPrompt(expanded, isStream, cmd.PromptOpt)
		} else {
			val, err = in.EvalWord(tok)
		}
		if err != nil {
			return nil, err
		}
		words = append(words, val)
	}
	return words, nil
}

// Dispatch resolves and executes a command name with arguments.
func (in *Interpreter) Dispatch(name string, args []*core.Value, redirections []services.Redirection) (*core.Value, error) {
	// 0. Expand aliases (repeatedly, guarding against cycles)
	in.mu.RLock()
	seenAlias := map[string]bool{}
	for !seenAlias[name] {
		aliasCmd, hasAlias := in.Aliases[name]
		if !hasAlias {
			break
		}
		seenAlias[name] = true
		parts := strings.Fields(aliasCmd)
		if len(parts) == 0 {
			break
		}
		name = parts[0]
		aliasArgs := make([]*core.Value, 0, len(parts)-1+len(args))
		for _, p := range parts[1:] {
			aliasArgs = append(aliasArgs, core.NewString(p))
		}
		args = append(aliasArgs, args...)
	}
	in.mu.RUnlock()

	in.mu.RLock()
	builtin, isBuiltin := in.Builtins[name]
	proc, isProc := in.Procs[name]
	in.mu.RUnlock()

	if isBuiltin || isProc {
		restore, err := in.applyRedirections(redirections)
		if err != nil {
			return nil, err
		}
		defer restore()
		if isBuiltin {
			return builtin(in, args)
		}
		return in.CallProc(proc, args)
	}

	// 3. Check Go FFI symbol (e.g. math.Sin, strings.ToUpper)
	if ffiFn, ok := ffi.GetRegistry().Lookup(name); ok {
		return ffi.CallGoFunc(ffiFn, args)
	}

	// 4. Fallback: Execute as external binary / shell command
	strArgs := make([]string, len(args))
	for i, a := range args {
		strArgs[i] = a.String()
	}

	specs := []services.CommandSpec{
		{
			Name:         name,
			Args:         strArgs,
			Redirections: redirections,
		},
	}

	res, err := in.Services.Process().ExecutePipeline(
		in.Ctx,
		specs,
		in.Services.IO().Stdin(),
		in.Services.IO().Stdout(),
		in.Services.IO().Stderr(),
	)
	if err != nil {
		return nil, core.NewError(core.ErrCommandNotFound, fmt.Sprintf("command '%s' not found or execution failed: %v", name, err))
	}

	return core.NewInt(int64(res.ExitCode)), nil
}

func (in *Interpreter) applyRedirections(redirs []services.Redirection) (func(), error) {
	noop := func() {}
	if len(redirs) == 0 {
		return noop, nil
	}
	saved := in.Services.IO()
	stdin, stdout, stderr := saved.Stdin(), saved.Stdout(), saved.Stderr()
	var files []*os.File
	restore := func() {
		for _, f := range files {
			_ = f.Close()
		}
		in.Services.SetIO(saved)
	}
	for _, r := range redirs {
		if r.Type == services.RedirectErrorToStdout {
			stderr = stdout
			continue
		}
		f, err := services.OpenRedirectionTarget(r)
		if err != nil {
			restore()
			return noop, err
		}
		files = append(files, f)
		switch r.Type {
		case services.RedirectInput:
			stdin = f
		case services.RedirectOutput, services.RedirectAppend:
			stdout = f
		case services.RedirectError, services.RedirectErrorAppend:
			stderr = f
		}
	}
	in.Services.SetIO(services.NewCustomIOService(stdin, stdout, stderr))
	return restore, nil
}

func (in *Interpreter) CallProc(proc *ProcDef, args []*core.Value) (*core.Value, error) {
	if proc == nil {
		return core.NewNull(), nil
	}

	// Create local frame scope
	localScope := NewScope(in.Scope)
	for i, param := range proc.Params {
		if i < len(args) {
			localScope.Set(param, args[i])
		} else {
			localScope.Set(param, core.NewNull())
		}
	}

	savedScope := in.Scope
	in.Scope = localScope
	defer func() {
		in.Scope = savedScope
	}()

	return in.Eval(proc.Body)
}
