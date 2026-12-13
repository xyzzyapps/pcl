// Package job models one agent command: a prompt that runs in the background,
// streaming its output into a panel and ending in a terminal status.
//
// A Job owns its scrollback Panel and the goroutine that executes the command;
// it knows nothing about the terminal or the character. The harness pairs each
// Job with a character to animate.
package job

import (
	"context"
	"io"
	"strings"
	"sync"
	"time"

	"pcl/pkg/harness/panel"
)

// Executor runs one agent command, streaming all output (tokens, tool traces,
// status) to out. It returns nil on success, an error on failure, and should
// return promptly when ctx is cancelled.
type Executor interface {
	Run(ctx context.Context, command string, out io.Writer) error
}

// Status is a job's lifecycle state.
type Status int

const (
	// StatusRunning: the command is executing.
	StatusRunning Status = iota
	// StatusDone: the command finished without error.
	StatusDone
	// StatusFailed: the command returned an error.
	StatusFailed
	// StatusCancelled: the command was cancelled by the user.
	StatusCancelled
)

// String implements fmt.Stringer for labels and logs.
func (s Status) String() string {
	switch s {
	case StatusRunning:
		return "running"
	case StatusDone:
		return "done"
	case StatusFailed:
		return "failed"
	case StatusCancelled:
		return "cancelled"
	}
	return "unknown"
}

// Finished reports whether the status is terminal.
func (s Status) Finished() bool { return s != StatusRunning }

// Job is one running (or finished) agent command.
type Job struct {
	// ID is the display number assigned by the harness (1-based).
	ID int
	// Command is the PCL script that was submitted.
	Command string
	// Panel is the job's scrollback buffer (its shell window).
	Panel *panel.Panel

	exec Executor

	mu      sync.Mutex
	status  Status
	err     error
	started time.Time
	ended   time.Time
	cancel  context.CancelFunc
	done    chan struct{}
}

// New creates a job for the given command. The panel title defaults to a short
// preview of the command. maxLines bounds the panel scrollback.
func New(id int, command string, exec Executor, maxLines int) *Job {
	return &Job{
		ID:      id,
		Command: command,
		Panel:   panel.New(preview(command), maxLines),
		exec:    exec,
		status:  StatusRunning,
		done:    make(chan struct{}),
	}
}

// Start launches the job's goroutine. It returns immediately. The parent
// context bounds the job in addition to Cancel.
func (j *Job) Start(parent context.Context) {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)

	j.mu.Lock()
	j.cancel = cancel
	j.started = time.Now()
	j.status = StatusRunning
	j.mu.Unlock()

	go func() {
		defer close(j.done)
		defer cancel()
		err := j.exec.Run(ctx, j.Command, j.Panel)
		j.Panel.Flush()

		j.mu.Lock()
		j.ended = time.Now()
		switch {
		case ctx.Err() != nil:
			j.status = StatusCancelled
		case err != nil:
			j.status = StatusFailed
			j.err = err
		default:
			j.status = StatusDone
		}
		j.mu.Unlock()
	}()
}

// Cancel asks the job to stop. It is safe to call after the job finished.
func (j *Job) Cancel() {
	j.mu.Lock()
	cancel := j.cancel
	j.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Done returns a channel closed when the job finishes.
func (j *Job) Done() <-chan struct{} { return j.done }

// Status returns the current status.
func (j *Job) Status() Status {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.status
}

// Err returns the job's error, if it failed.
func (j *Job) Err() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.err
}

// Started returns when the job began.
func (j *Job) Started() time.Time {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.started
}

// Ended returns when the job finished, or the zero time while running.
func (j *Job) Ended() time.Time {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.ended
}

// Finished reports whether the job reached a terminal status.
func (j *Job) Finished() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.status.Finished()
}

// Elapsed returns the run duration as of now (capped at the end time).
func (j *Job) Elapsed(now time.Time) time.Duration {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.started.IsZero() {
		return 0
	}
	end := now
	if !j.ended.IsZero() {
		end = j.ended
	}
	if end.Before(j.started) {
		return 0
	}
	return end.Sub(j.started)
}

// preview shortens a command to a one-line panel title.
func preview(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 48 {
		return s[:47] + "…"
	}
	return s
}
