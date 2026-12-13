package character

import "testing"

func defaultChar() *Character { return New(DefaultConfig(), 0, 0) }

func TestNewIdleFacingRight(t *testing.T) {
	c := defaultChar()
	if c.State() != StateIdle {
		t.Fatalf("new state = %v, want idle", c.State())
	}
	if c.Facing() != 1 {
		t.Fatalf("new facing = %d, want 1", c.Facing())
	}
	if x, y := c.Pos(); x != 0 || y != 0 {
		t.Fatalf("new pos = (%v,%v), want (0,0)", x, y)
	}
}

func TestWalkArrivesAndEmitsArrived(t *testing.T) {
	c := New(Config{WalkSpeed: 100}, 0, 0)
	c.WalkTo(50, 0)
	if c.State() != StateWalk {
		t.Fatalf("state after WalkTo = %v, want walk", c.State())
	}
	var arrived bool
	for i := 0; i < 100 && c.State() == StateWalk; i++ {
		for _, ev := range c.Tick(0.05) {
			if ev.Kind == EvArrived {
				arrived = true
			}
		}
	}
	if !arrived {
		t.Fatalf("never emitted EvArrived")
	}
	if c.State() != StateIdle {
		t.Fatalf("state after arrival = %v, want idle", c.State())
	}
	if x, y := c.Pos(); x != 50 || y != 0 {
		t.Fatalf("pos after arrival = (%v,%v), want (50,0)", x, y)
	}
}

func TestWalkIsAxisLockedHorizontalFirst(t *testing.T) {
	c := New(Config{WalkSpeed: 100}, 0, 0)
	c.WalkTo(50, 50)
	// First few ticks must move only x.
	for i := 0; i < 5; i++ {
		c.Tick(0.05)
		if _, y := c.Pos(); y != 0 {
			t.Fatalf("y moved before x completed: y=%v", y)
		}
	}
}

func TestWalkFacingFollowsDirection(t *testing.T) {
	c := New(Config{WalkSpeed: 100}, 100, 0)
	c.WalkTo(0, 0)
	c.Tick(0.05)
	if c.Facing() != -1 {
		t.Fatalf("walking left facing = %d, want -1", c.Facing())
	}
}

func TestWorkEmitsBeats(t *testing.T) {
	c := New(Config{WorkCycle: 0.5}, 0, 0)
	c.Work()
	if c.State() != StateWork {
		t.Fatalf("state = %v, want work", c.State())
	}
	beats := 0
	for i := 0; i < 30; i++ { // 1.5s at 0.05 -> ~3 beats
		for _, ev := range c.Tick(0.05) {
			if ev.Kind == EvBeat {
				beats++
			}
		}
	}
	if beats < 2 {
		t.Fatalf("work beats = %d, want >= 2", beats)
	}
}

func TestRestReturnsToIdle(t *testing.T) {
	c := defaultChar()
	c.Work()
	c.Rest()
	if c.State() != StateIdle {
		t.Fatalf("state after Rest = %v, want idle", c.State())
	}
}

func TestDoneTimesOutToIdle(t *testing.T) {
	c := New(Config{DoneDur: 0.2}, 0, 0)
	c.Done()
	if c.State() != StateDone {
		t.Fatalf("state = %v, want done", c.State())
	}
	c.Tick(0.1)
	if c.State() != StateDone {
		t.Fatalf("state before timeout = %v, want done", c.State())
	}
	c.Tick(0.2)
	if c.State() != StateIdle {
		t.Fatalf("state after timeout = %v, want idle", c.State())
	}
}

func TestFailAndCancelTimeOutToIdle(t *testing.T) {
	for _, tc := range []struct {
		name string
		fn   func(*Character)
		want State
	}{
		{"error", (*Character).Fail, StateError},
		{"cancel", (*Character).Cancel, StateCancelled},
	} {
		c := New(Config{ErrorDur: 0.2}, 0, 0)
		tc.fn(c)
		if c.State() != tc.want {
			t.Fatalf("%s: state = %v, want %v", tc.name, c.State(), tc.want)
		}
		c.Tick(0.3)
		if c.State() != StateIdle {
			t.Fatalf("%s: state after timeout = %v, want idle", tc.name, c.State())
		}
	}
}

func TestWorkInterruptsWalk(t *testing.T) {
	c := New(Config{WalkSpeed: 10}, 0, 0)
	c.WalkTo(100, 0)
	c.Work()
	if c.State() != StateWork {
		t.Fatalf("state = %v, want work", c.State())
	}
	if x, _ := c.Pos(); x != 100 {
		t.Fatalf("work did not snap walk to target: x=%v", x)
	}
}

func TestSetPosResets(t *testing.T) {
	c := defaultChar()
	c.Work()
	c.SetPos(5, 6)
	if c.State() != StateIdle {
		t.Fatalf("state after SetPos = %v, want idle", c.State())
	}
	if x, y := c.Pos(); x != 5 || y != 6 {
		t.Fatalf("pos after SetPos = (%v,%v), want (5,6)", x, y)
	}
	if c.Facing() != 1 {
		t.Fatalf("facing after SetPos = %d, want 1", c.Facing())
	}
}

func TestSnapshotFramesVary(t *testing.T) {
	c := New(DefaultConfig(), 0, 0)
	// Idle breathing alternates over time.
	c.Tick(0.1)
	f0 := c.Snapshot().Frame
	c.Tick(0.5)
	if c.Snapshot().Frame == f0 && f0 != 0 {
		t.Log("idle frame stable (acceptable), got", f0)
	}
	// Work bob alternates.
	c.Work()
	c.Tick(0.6)
	w0 := c.Snapshot().Frame
	c.Tick(0.6)
	if c.Snapshot().Frame == w0 {
		t.Fatalf("work frame did not alternate, got %d", w0)
	}
}

func TestStateStrings(t *testing.T) {
	cases := map[State]string{
		StateIdle: "idle", StateWalk: "walk", StateWork: "work",
		StateDone: "done", StateError: "error", StateCancelled: "cancelled",
		State(99): "unknown",
	}
	for s, want := range cases {
		if got := s.String(); got != want {
			t.Fatalf("%d.String() = %q, want %q", s, got, want)
		}
	}
}
