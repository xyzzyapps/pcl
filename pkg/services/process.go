package services

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
)

// RedirectionType specifies redirection mode.
type RedirectionType int

const (
	RedirectNone          RedirectionType = iota
	RedirectInput                         // < file
	RedirectOutput                        // > file
	RedirectAppend                        // >> file
	RedirectError                         // 2> file
	RedirectErrorAppend                   // 2>> file
	RedirectErrorToStdout                 // 2>&1
)

// Redirection defines a single file descriptor redirection.
type Redirection struct {
	Type   RedirectionType
	Target string
}

// CommandSpec defines a single command in a pipeline.
type CommandSpec struct {
	Name         string
	Args         []string
	Redirections []Redirection
	TapBuffer    *bytes.Buffer // In-memory tap destination buffer
}

// ProcessResult captures exit code and captured output.
type ProcessResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

// ProcessService defines process and pipeline execution capabilities.
type ProcessService interface {
	Execute(ctx context.Context, cmdName string, args []string, stdin io.Reader, stdout, stderr io.Writer) (*ProcessResult, error)
	ExecutePipeline(ctx context.Context, commands []CommandSpec, stdin io.Reader, stdout, stderr io.Writer) (*ProcessResult, error)
}

// DefaultProcessService implements process execution on OS.
type DefaultProcessService struct {
	fs FSService
}

func NewDefaultProcessService(fs FSService) *DefaultProcessService {
	if fs == nil {
		fs = NewDefaultFSService()
	}
	return &DefaultProcessService{fs: fs}
}

func (p *DefaultProcessService) Execute(ctx context.Context, cmdName string, args []string, stdin io.Reader, stdout, stderr io.Writer) (*ProcessResult, error) {
	cmd := exec.CommandContext(ctx, cmdName, args...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			return &ProcessResult{ExitCode: 1}, err
		}
	}
	return &ProcessResult{ExitCode: exitCode}, nil
}

// OpenRedirectionTarget opens the file a redirection reads from or writes to.
// Callers own the returned file and must close it. RedirectErrorToStdout has
// no file target and returns an error.
func OpenRedirectionTarget(r Redirection) (*os.File, error) {
	switch r.Type {
	case RedirectInput:
		return os.Open(r.Target)
	case RedirectOutput, RedirectError:
		return os.OpenFile(r.Target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0666)
	case RedirectAppend, RedirectErrorAppend:
		return os.OpenFile(r.Target, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0666)
	}
	return nil, fmt.Errorf("redirection %d has no file target", r.Type)
}

// ExecutePipeline runs the commands connected by OS pipes.
//
// Every stage is started before any is waited on. Each pipe's write end is
// closed when its producer exits and its read end when its consumer exits, so
// a consumer that stops early (yes | head -1) unblocks the producer instead of
// deadlocking, and a consumer sees EOF when the producer finishes. The exit
// code is the last stage's.
func (p *DefaultProcessService) ExecutePipeline(ctx context.Context, commands []CommandSpec, defaultStdin io.Reader, defaultStdout, defaultStderr io.Writer) (*ProcessResult, error) {
	if len(commands) == 0 {
		return &ProcessResult{ExitCode: 0}, nil
	}
	if len(commands) == 1 {
		return p.executeSingle(ctx, commands[0], defaultStdin, defaultStdout, defaultStderr)
	}

	// Resolve every command first so a missing binary fails before anything
	// is started.
	type resolved struct {
		path string
		args []string
	}
	resolvedCmds := make([]resolved, len(commands))
	for i, spec := range commands {
		path, args, err := p.resolveExec(spec.Name, spec.Args)
		if err != nil {
			return &ProcessResult{ExitCode: 127}, fmt.Errorf("command not found: %s", spec.Name)
		}
		resolvedCmds[i] = resolved{path: path, args: args}
	}

	type pipePair struct {
		r *io.PipeReader
		w *io.PipeWriter
	}
	pipes := make([]*pipePair, len(commands)-1) // pipes[i] connects stage i to i+1

	var files []*os.File
	defer func() {
		for _, f := range files {
			_ = f.Close()
		}
	}()

	cmds := make([]*exec.Cmd, len(commands))
	var stdin io.Reader = defaultStdin
	for i, spec := range commands {
		cmd := exec.CommandContext(ctx, resolvedCmds[i].path, resolvedCmds[i].args...)
		cmd.Stdin = stdin
		cmd.Stderr = defaultStderr

		for _, redir := range spec.Redirections {
			if redir.Type == RedirectInput {
				f, err := OpenRedirectionTarget(redir)
				if err != nil {
					return &ProcessResult{ExitCode: 1}, fmt.Errorf("cannot open input file %s: %w", redir.Target, err)
				}
				files = append(files, f)
				cmd.Stdin = f
			}
		}

		if i < len(commands)-1 {
			pr, pw := io.Pipe()
			pipes[i] = &pipePair{r: pr, w: pw}
			if spec.TapBuffer != nil {
				cmd.Stdout = io.MultiWriter(pw, spec.TapBuffer)
			} else {
				cmd.Stdout = pw
			}
			stdin = pr
		} else if spec.TapBuffer != nil {
			cmd.Stdout = io.MultiWriter(defaultStdout, spec.TapBuffer)
		} else {
			cmd.Stdout = defaultStdout
		}

		for _, redir := range spec.Redirections {
			switch redir.Type {
			case RedirectOutput, RedirectAppend, RedirectError, RedirectErrorAppend:
				f, err := OpenRedirectionTarget(redir)
				if err != nil {
					return &ProcessResult{ExitCode: 1}, err
				}
				files = append(files, f)
				if redir.Type == RedirectOutput || redir.Type == RedirectAppend {
					cmd.Stdout = f
				} else {
					cmd.Stderr = f
				}
			case RedirectErrorToStdout:
				cmd.Stderr = cmd.Stdout
			}
		}
		cmds[i] = cmd
	}

	for i, cmd := range cmds {
		if err := cmd.Start(); err != nil {
			// Tear down the stages that did start.
			for j := 0; j < i; j++ {
				_ = cmds[j].Process.Kill()
				_ = cmds[j].Wait()
			}
			for _, pp := range pipes {
				if pp != nil {
					_ = pp.w.Close()
					_ = pp.r.Close()
				}
			}
			return &ProcessResult{ExitCode: 1}, err
		}
	}

	// Wait for each stage, then close both ends of its neighbouring pipes so
	// the producer sees EPIPE when the consumer is gone and the consumer sees
	// EOF when the producer is done.
	var wg sync.WaitGroup
	waitErrs := make([]error, len(cmds))
	for i := range cmds {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			waitErrs[i] = cmds[i].Wait()
			if i < len(pipes) && pipes[i] != nil {
				_ = pipes[i].w.Close()
			}
			if i > 0 && pipes[i-1] != nil {
				_ = pipes[i-1].r.Close()
			}
		}(i)
	}
	wg.Wait()

	lastExit := 0
	if err := waitErrs[len(cmds)-1]; err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			lastExit = exitErr.ExitCode()
		} else {
			lastExit = 1
		}
	}
	return &ProcessResult{ExitCode: lastExit}, nil
}

func (p *DefaultProcessService) executeSingle(ctx context.Context, spec CommandSpec, defaultStdin io.Reader, defaultStdout, defaultStderr io.Writer) (*ProcessResult, error) {
	cmdPath, args, err := p.resolveExec(spec.Name, spec.Args)
	if err != nil {
		return &ProcessResult{ExitCode: 127}, fmt.Errorf("command not found: %s", spec.Name)
	}

	cmd := exec.CommandContext(ctx, cmdPath, args...)
	cmd.Stdin = defaultStdin
	cmd.Stdout = defaultStdout
	cmd.Stderr = defaultStderr

	var filesToClose []*os.File
	defer func() {
		for _, f := range filesToClose {
			f.Close()
		}
	}()

	for _, redir := range spec.Redirections {
		switch redir.Type {
		case RedirectInput, RedirectOutput, RedirectAppend, RedirectError, RedirectErrorAppend:
			f, err := OpenRedirectionTarget(redir)
			if err != nil {
				return &ProcessResult{ExitCode: 1}, err
			}
			filesToClose = append(filesToClose, f)
			switch redir.Type {
			case RedirectInput:
				cmd.Stdin = f
			case RedirectOutput, RedirectAppend:
				cmd.Stdout = f
			default:
				cmd.Stderr = f
			}
		case RedirectErrorToStdout:
			cmd.Stderr = cmd.Stdout
		}
	}

	err = cmd.Run()
	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			return &ProcessResult{ExitCode: 1}, err
		}
	}

	return &ProcessResult{ExitCode: exitCode}, nil
}

func (p *DefaultProcessService) resolveExec(name string, args []string) (string, []string, error) {
	if strings.EqualFold(name, "sh") {
		if runtime.GOOS == "windows" {
			for _, bb := range []string{"busybox", "busybox.exe", "busybox64.exe"} {
				if pth, err := p.fs.LookPath(bb); err == nil {
					return pth, append([]string{"sh"}, args...), nil
				}
			}
			return "", nil, fmt.Errorf("busybox not found on PATH (needed for sh on Windows)")
		}
		pth, err := p.fs.LookPath("sh")
		if err != nil {
			return "", nil, err
		}
		return pth, args, nil
	}
	// Windows cmd.exe builtins (dir, cls, copy, del, type) are not standalone
	// executables; wrap them as `cmd.exe /c <name> <args...>`.
	if runtime.GOOS == "windows" {
		switch strings.ToLower(name) {
		case "dir", "cls", "copy", "del", "type":
			return "cmd.exe", append([]string{"/c", name}, args...), nil
		}
	}
	pth, err := p.fs.LookPath(name)
	return pth, args, err
}
