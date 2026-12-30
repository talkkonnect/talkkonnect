package talkkonnect

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeInput is a button that reports its changes.
type fakeInput struct {
	level   atomic.Int32
	changed chan struct{}
}

func newFakeInput() (*fakeInput, *tkInputLine) {
	f := &fakeInput{changed: make(chan struct{}, 2)}
	f.level.Store(1)
	line := newInputLine(func() (int, error) { return int(f.level.Load()), nil }, f.changed)
	return f, line
}

func (f *fakeInput) set(level int32) {
	f.level.Store(level)
	select {
	case f.changed <- struct{}{}:
	default:
	}
}

func TestInputReportsPressAndReleaseAtOnce(t *testing.T) {
	f, line := newFakeInput()
	if level, err := line.Next(); level != 1 || err != nil {
		t.Fatalf("at start: %v %v", level, err)
	}
	for _, want := range []int32{0, 1, 0} {
		start := time.Now()
		time.AfterFunc(10*time.Millisecond, func() { f.set(want) })
		level, err := line.Next()
		if level != uint(want) || err != nil {
			t.Fatalf("got %v %v, want %v", level, err, want)
		}
		if took := time.Since(start); took > 100*time.Millisecond {
			t.Errorf("a change to %v took %v", want, took)
		}
	}
}

func TestInputIgnoresAGlitch(t *testing.T) {
	f, line := newFakeInput()
	line.Next()
	f.set(0)
	time.AfterFunc(4*time.Millisecond, func() { f.set(1) })
	for i := 0; i < 2; i++ {
		if level, err := line.Next(); level != 1 || err != nil {
			t.Fatalf("a glitch was taken for a press: %v %v", level, err)
		}
	}
}

func TestInputBounceIsOnePress(t *testing.T) {
	f, line := newFakeInput()
	line.Next()
	go func() { // open for a moment, a few times, before it stays closed
		for _, level := range []int32{0, 1, 0, 1, 0, 1, 0} {
			f.set(level)
			time.Sleep(2 * time.Millisecond)
		}
	}()
	var changes []uint
	last := uint(1)
	for end := time.Now().Add(100 * time.Millisecond); time.Now().Before(end); {
		level, err := line.Next()
		if err != nil {
			t.Fatal(err)
		}
		if level != last {
			changes = append(changes, level)
			last = level
		}
	}
	if len(changes) != 1 || changes[0] != 0 {
		t.Fatalf("the changes were %v, want one press", changes)
	}
}

func TestInputThatNeverRestsKeepsItsLevel(t *testing.T) {
	_, line := newFakeInput()
	reads := 0
	line.value = func() (int, error) { reads++; return reads % 2, nil }
	for i := 0; i < 2; i++ {
		if level, err := line.Next(); level != 1 || err != nil {
			t.Fatalf("got %v %v", level, err)
		}
	}
}

func TestInputNoticesAMissedChange(t *testing.T) {
	f, line := newFakeInput()
	line.Next()
	f.level.Store(0) // without a report
	if level, err := line.Next(); level != 0 || err != nil {
		t.Fatalf("got %v %v", level, err)
	}
}

func TestInputWithoutReportsIsPolled(t *testing.T) {
	var level atomic.Int32
	line := newInputLine(func() (int, error) { return int(level.Load()), nil }, nil)
	start := time.Now()
	if got, err := line.Next(); got != 0 || err != nil {
		t.Fatalf("got %v %v", got, err)
	}
	if took := time.Since(start); took > 140*time.Millisecond {
		t.Errorf("a press took %v", took)
	}
}

func TestInputErrorDoesNotSpin(t *testing.T) {
	line := newInputLine(func() (int, error) { return 0, errors.New("gone") }, make(chan struct{}, 2))
	start := time.Now()
	if _, err := line.Next(); err == nil {
		t.Fatal("no error")
	}
	if time.Since(start) < inputErrorPause {
		t.Error("returned an error without a pause")
	}
	if _, err := (*tkInputLine)(nil).Next(); err == nil {
		t.Error("no error for a line that was not opened")
	}
}

// turn feeds the levels of A and B, such as "11 01 00", and returns the steps.
func turn(r *rotaryDecoder, positions string) string {
	for _, p := range strings.Fields(positions) {
		r.update(int(p[0]-'0'), int(p[1]-'0'))
	}
	var steps []string
	for len(r.steps) > 0 {
		steps = append(steps, <-r.steps)
	}
	return strings.Join(steps, " ")
}

func TestRotaryDecoder(t *testing.T) {
	for _, test := range []struct{ name, positions, want string }{
		{"clockwise", "01 00 10 11", "cw cw"},
		{"counterclockwise", "10 00 01 11", "ccw ccw"},
		{"bounce of A", "01 11 01 11 01 00", "cw"},
		{"bounce of B", "01 00 01 00 01 00", "cw"},
		{"touched but not turned", "01 11 10 11", ""},
		{"there and back", "01 00 01 11", "cw ccw"},
		{"one missed", "01 10 11", "cw cw"},
	} {
		r := &rotaryDecoder{a: 1, b: 1, steps: make(chan string, rotaryWaitingSteps)}
		if got := turn(r, test.positions); got != test.want {
			t.Errorf("%s: got %q, want %q", test.name, got, test.want)
		}
	}
}

func TestRotaryDecoderDoesNotBlock(t *testing.T) {
	r := &rotaryDecoder{a: 1, b: 1, steps: make(chan string, rotaryWaitingSteps)}
	got := turn(r, strings.Repeat("01 00 10 11 ", 20))
	if n := len(strings.Fields(got)); n != rotaryWaitingSteps {
		t.Errorf("%d steps are waiting, want %d", n, rotaryWaitingSteps)
	}
}
