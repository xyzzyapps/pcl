// Package session builds a per-agent interpreter so several agent commands can
// run at once without stepping on each other.
//
// The base interpreter (created by cmd/pcl) owns the shared services, the
// loaded config and the AI tools. A session Executor clones the service
// locator for each run: filesystem, process, AI and config are shared, but the
// IO service writes to that run's output (its panel). Each run gets a fresh
// interpreter, so scope, chat history and stream writer are private.
package session

import (
	"context"
	"io"

	"pcl/pkg/builtins"
	"pcl/pkg/interp"
	"pcl/pkg/services"
)

// Executor implements job.Executor on top of a base interpreter.
type Executor struct {
	base *interp.Interpreter
}

// NewExecutor returns an Executor bound to the base interpreter. A nil base
// yields a no-op executor that reports a missing interpreter.
func NewExecutor(base *interp.Interpreter) *Executor {
	return &Executor{base: base}
}

// Run evaluates the command in a fresh interpreter and streams output to out.
func (e *Executor) Run(ctx context.Context, command string, out io.Writer) error {
	in := e.interpreter(ctx, out)
	_, err := in.Eval(command)
	return err
}

// interpreter builds a private interpreter for one agent run.
func (e *Executor) interpreter(ctx context.Context, out io.Writer) *interp.Interpreter {
	base := e.base
	if base == nil {
		return interp.NewInterpreter(ctx, nil)
	}
	baseSvc := base.Services

	loc := services.NewServiceLocator()
	if baseSvc != nil {
		loc.SetFS(baseSvc.FS())
		loc.SetProcess(baseSvc.Process())
		loc.SetAI(baseSvc.AI())
		loc.SetConfig(baseSvc.Config())
		loc.SetIO(services.NewCustomIOService(baseSvc.IO().Stdin(), out, out))
	}

	in := interp.NewInterpreter(ctx, loc)
	builtins.RegisterAll(in)
	in.Skills = base.Skills
	in.StreamWriter = out
	return in
}
