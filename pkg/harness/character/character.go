// Package character implements the tiny living character that represents a
// running agent in the PCL lively shell.
//
// A character is a pure animation state machine. It knows nothing about the
// shell, the agent runtime, or the terminal: it reports discrete edge events
// from Tick and exposes read-only Snapshots for the renderer. Positions are
// pixels in the character's own little world (the renderer maps them onto
// terminal cells).
//
// States:
//
//	Idle      standing, breathing          (the agent is between steps)
//	Walk      walking to a target position
//	Work      busy: the agent command is running
//	Done      celebrating a finished command
//	Error     the command failed (brief slump, then idle)
//	Cancelled the command was cancelled (brief slump, then idle)
package character

// State is a character's animation state.
type State int

const (
	// StateIdle: standing still, breathing.
	StateIdle State = iota
	// StateWalk: moving toward a target position.
	StateWalk
	// StateWork: busy while the agent command runs.
	StateWork
	// StateDone: celebrating a finished command.
	StateDone
	// StateError: the command failed.
	StateError
	// StateCancelled: the command was cancelled by the user.
	StateCancelled
)

// String implements fmt.Stringer for readable logs and tests.
func (s State) String() string {
	switch s {
	case StateIdle:
		return "idle"
	case StateWalk:
		return "walk"
	case StateWork:
		return "work"
	case StateDone:
		return "done"
	case StateError:
		return "error"
	case StateCancelled:
		return "cancelled"
	}
	return "unknown"
}

// EventKind classifies edge events emitted by Tick.
type EventKind int

const (
	// EvArrived: a walk finished; the character is idle at its target.
	EvArrived EventKind = iota
	// EvBeat: a work animation beat elapsed (one "typing" cadence).
	EvBeat
)

// Event is one edge notification from Tick.
type Event struct {
	Kind EventKind
}

// Config holds movement and animation tuning (seconds and pixels).
type Config struct {
	WalkSpeed float64 // pixels per second while walking
	WorkCycle float64 // seconds per work animation beat
	DoneDur   float64 // how long the celebration plays
	ErrorDur  float64 // how long an error/cancel slump plays
}

// DefaultConfig returns the tuned defaults.
func DefaultConfig() Config {
	return Config{
		WalkSpeed: 90,
		WorkCycle: 0.5,
		DoneDur:   1.4,
		ErrorDur:  1.2,
	}
}

// Snapshot is a read-only view of a character for the renderer.
type Snapshot struct {
	X, Y   float64 // top-left in the character's world pixels
	Facing int     // +1 right, -1 left
	State  State
	Frame  int     // frame index within the current state's animation
	T      float64 // seconds spent in the current state
}

// walkFrames is the number of frames in the walk cycle.
const walkFrames = 4

// Character is the animated sprite entity. It is not safe for concurrent use.
type Character struct {
	cfg Config

	x, y   float64 // top-left in world pixels
	facing int

	state State
	t     float64 // seconds in the current state
	phase float64 // walk/work cycle accumulator

	fromX, fromY float64
	toX, toY     float64

	evs []Event // reused buffer returned by Tick
}

// New creates a character at the given world position, facing right.
func New(cfg Config, x, y float64) *Character {
	return &Character{cfg: cfg, x: x, y: y, facing: 1}
}

// Pos returns the top-left corner in world pixels.
func (c *Character) Pos() (float64, float64) { return c.x, c.y }

// SetPos teleports the character and resets it to idle facing right.
func (c *Character) SetPos(x, y float64) {
	c.x, c.y = x, y
	c.facing = 1
	c.state = StateIdle
	c.t = 0
	c.phase = 0
}

// State returns the current animation state.
func (c *Character) State() State { return c.state }

// Facing returns +1 (right) or -1 (left).
func (c *Character) Facing() int { return c.facing }

// Busy reports whether the character is in a transient animation
// (walking, working, celebrating or slumping) rather than idle.
func (c *Character) Busy() bool { return c.state != StateIdle }

// Face turns the character in place toward dir (+1 right, -1 left).
func (c *Character) Face(dir int) {
	if dir < 0 {
		c.facing = -1
	} else {
		c.facing = 1
	}
}

// WalkTo starts a walk toward (x, y). Orientation follows horizontal travel.
func (c *Character) WalkTo(x, y float64) {
	c.fromX, c.fromY = c.x, c.y
	c.toX, c.toY = x, y
	c.state = StateWalk
	c.t = 0
}

// Work puts the character into the busy loop (the agent command is running).
func (c *Character) Work() {
	if c.state == StateWalk {
		// A walk in progress finishes visually; work takes over immediately
		// so the state always reflects the running command.
		c.x, c.y = c.toX, c.toY
	}
	c.state = StateWork
	c.t = 0
	c.phase = 0
}

// Rest returns the character to idle breathing (the agent is between steps).
func (c *Character) Rest() {
	c.state = StateIdle
	c.t = 0
}

// Done plays the celebration pose (the command finished successfully).
func (c *Character) Done() {
	c.state = StateDone
	c.t = 0
}

// Fail plays the error slump (the command returned an error).
func (c *Character) Fail() {
	c.state = StateError
	c.t = 0
}

// Cancel plays the cancelled slump (the user stopped the command).
func (c *Character) Cancel() {
	c.state = StateCancelled
	c.t = 0
}

// Tick advances the state machine by dt seconds and returns edge events.
// The returned slice is only valid until the next call to Tick.
func (c *Character) Tick(dt float64) []Event {
	c.evs = c.evs[:0]
	c.t += dt

	switch c.state {
	case StateWalk:
		c.walk(dt)
	case StateWork:
		prev := c.phase
		c.phase += dt
		cycle := c.cfg.WorkCycle
		if cycle <= 0 {
			cycle = 0.5
		}
		if prev < cycle && c.phase >= cycle {
			c.evs = append(c.evs, Event{Kind: EvBeat})
			c.phase -= cycle
		}
		if c.phase > cycle*2 {
			c.phase -= cycle
		}
	case StateDone:
		if c.t >= c.cfg.DoneDur {
			c.Rest()
		}
	case StateError, StateCancelled:
		if c.t >= c.cfg.ErrorDur {
			c.Rest()
		}
	case StateIdle:
		// breathing only
	}
	return c.evs
}

// walk advances a speed-based walk; arrival emits EvArrived. Movement is
// axis-locked (horizontal first, then vertical) so the character reads as
// moving along a grid rather than drifting diagonally.
func (c *Character) walk(dt float64) {
	dx, dy := c.toX-c.x, c.toY-c.y
	if abs(dx) < 0.5 && abs(dy) < 0.5 {
		c.x, c.y = c.toX, c.toY
		c.state = StateIdle
		c.t = 0
		c.evs = append(c.evs, Event{Kind: EvArrived})
		return
	}
	step := c.cfg.WalkSpeed * dt
	if abs(dx) > 0.5 {
		if dx > 0 {
			c.facing = 1
		} else {
			c.facing = -1
		}
		move := min(step, abs(dx))
		if dx > 0 {
			c.x += move
		} else {
			c.x -= move
		}
		return
	}
	move := min(step, abs(dy))
	if dy > 0 {
		c.y += move
	} else {
		c.y -= move
	}
}

// Snapshot returns the renderer view of the character.
func (c *Character) Snapshot() Snapshot {
	s := Snapshot{X: c.x, Y: c.y, Facing: c.facing, State: c.state, T: c.t}
	switch c.state {
	case StateWalk:
		// Advance a leg frame while walking regardless of the accumulator.
		f := int(c.t*c.cfg.walkFPS()) % walkFrames
		s.Frame = f
	case StateWork:
		s.Frame = int(c.t*2) % 2 // two-beat busy bob
	case StateIdle:
		s.Frame = int(c.t*2) % 2 // slow two-frame breathing
	case StateDone:
		s.Frame = 0
	}
	return s
}

// walkFPS is the walk cycle cadence in frames per second.
func (cfg Config) walkFPS() float64 { return 8 }

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
