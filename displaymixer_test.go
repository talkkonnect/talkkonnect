package talkkonnect

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStatusAsksTheMixerOnceASecond(t *testing.T) {
	amixer := fakeAmixer(t)
	mixerChanges.Add(1) // forget what other tests asked
	b := &Talkkonnect{}
	calls := func() int { return strings.Count(amixer(), "\n") }

	var dashboards sync.WaitGroup
	for i := 0; i < 10; i++ {
		dashboards.Add(1)
		go func() {
			defer dashboards.Done()
			b.buildUIStatus()
		}()
	}
	dashboards.Wait()
	if n := calls(); n != 2 {
		t.Errorf("10 status requests started %d programs, want 2", n)
	}
	if err := mixerMute("Speaker"); err != nil {
		t.Fatal(err)
	}
	b.buildUIStatus()
	if n := calls(); n != 5 { // the change, volume and mute
		t.Errorf("%d programs after a change, want 5", n)
	}
}

func TestMixerReading(t *testing.T) {
	reads := 0
	var during func()
	m := mixerReading[int]{read: func(device string) (int, error) {
		reads++
		if during != nil {
			during()
		}
		return reads, errors.New(device)
	}}
	expect := func(what, device string, want int) {
		t.Helper()
		if got, err := m.get(device); got != want || err == nil || err.Error() != device {
			t.Errorf("%s: got %v %v, want %v %v", what, got, err, want, device)
		}
	}
	expect("first", "a", 1)
	expect("again, also after an error", "a", 1)
	expect("another device", "b", 2)
	m.at = time.Now().Add(-mixerStatusAge)
	expect("old", "b", 3)
	mixerChanges.Add(1)
	during = func() { mixerChanges.Add(1) }
	expect("changed", "b", 4)
	during = nil
	expect("changed while asking", "b", 5)
	expect("no change since", "b", 5)
}

// fakePanel records what is written to a display.
type fakePanel struct {
	calls []string
	row   int
	fail  error
}

func (p *fakePanel) log(format string, args ...any) {
	p.calls = append(p.calls, fmt.Sprintf(format, args...))
}

func (p *fakePanel) take() string {
	calls := strings.Join(p.calls, ",")
	p.calls = nil
	return calls
}

type fakeOLED struct{ fakePanel }

func (p *fakeOLED) Clear() error                        { p.log("clear"); return p.fail }
func (p *fakeOLED) SetCursor(row int, column int) error { p.row = row; return p.fail }
func (p *fakeOLED) Write(text string) (int, error) {
	p.log("%d:%s", p.row, text)
	return len(text), p.fail
}

func TestOLEDWritesOnlyWhatChanges(t *testing.T) {
	columns, rows := OLEDDisplayColumns, OLEDDisplayRows
	defer func() { OLEDDisplayColumns, OLEDDisplayRows = columns, rows }()
	OLEDDisplayColumns, OLEDDisplayRows = 5, 8

	panel, now := &fakeOLED{}, time.Now()
	var o oledRows
	step := func(what string, clear bool, row int, text, want string) {
		t.Helper()
		o.draw(panel, clear, row, text, now)
		if got := panel.take(); got != want {
			t.Errorf("%s: wrote %q, want %q", what, got, want)
		}
	}
	step("first", false, 1, "abc", "1:abc  ")
	step("same", false, 1, "abc", "")
	step("same but for spaces", false, 1, "abc ", "")
	step("too long", false, 1, "abcdefg", "1:abcde")
	step("another row", false, 2, "abc", "2:abc  ")
	step("clear", true, 0, "", "clear")
	step("empty after clear", false, 1, "", "")
	step("text after clear", false, 2, "abc", "2:abc  ")
	step("clear with text", true, 0, "x", "clear,0:x    ")
	now = now.Add(displayRefreshTime)
	step("same after a while", false, 0, "x", "0:x    ")
	panel.fail = errors.New("i2c")
	step("failing", false, 0, "y", "")
	panel.fail = nil
	step("again after a failure", false, 0, "y", "0:y    ")
	panel = &fakeOLED{}
	step("another display", false, 0, "y", "0:y    ")
}

type fakeLCD struct{ *fakePanel }

func (p fakeLCD) Open() error                { p.log("open"); return p.fail }
func (p fakeLCD) Display(line int, s string) { p.log("%d:%s", line, s) }
func (p fakeLCD) ToggleBacklight()           { p.log("light") }
func (p fakeLCD) Close()                     { p.log("close") }

func TestLCDStaysOpen(t *testing.T) {
	saved := newLCD
	defer func() { newLCD, lcdShown = saved, lcdState{} }()
	log := &fakePanel{}
	newLCD = func(lcdWiring) lcdPanel { return fakeLCD{log} }

	lcdShown = lcdState{}
	none := [4]string{"nil", "nil", "nil", "nil"}
	wiring, now := lcdWiring{interfaceType: "i2c"}, time.Now()
	step := func(what string, rows [4]string, want string) {
		t.Helper()
		lcdShown.draw(wiring, rows, now)
		if got := log.take(); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	step("first", [4]string{"a", "nil", "nil", "b"}, "open,0:a,1:,2:,3:b")
	step("change", [4]string{"nil", "c", "nil", "nil"}, "0:a,1:c,2:,3:b") // the panel skips what is the same
	step("nothing", none, "")
	darkenLCD()
	darkenLCD() // the ticker goes on
	if got := log.take(); got != "light" {
		t.Errorf("darkened with %q", got)
	}
	step("nothing while dark", none, "open,0:a,1:c,2:,3:b")
	now = now.Add(displayRefreshTime)
	step("nothing after a while", none, "")
	step("change after a while", [4]string{"d", "nil", "nil", "nil"}, "open,0:d,1:c,2:,3:b")
	wiring.interfaceType = "parallel"
	step("other wiring", none, "open,0:d,1:c,2:,3:b")
	wiring.d4 = 5
	step("other pins", none, "close,open,0:d,1:c,2:,3:b")
	log.fail = errors.New("i2c")
	wiring.d4 = 6
	step("failing", [4]string{"e", "nil", "nil", "nil"}, "close,open")
	log.fail = nil
	step("after a failure", none, "open,0:e,1:c,2:,3:b")
}
