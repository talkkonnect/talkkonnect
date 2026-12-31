package talkkonnect

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	evdev "github.com/gvalkov/golang-evdev"
)

const (
	testPTT = iota + 1
	testSoundPTT
	testVolume
	testMute
	testUnmapped
)

type fakeKeyboard struct {
	events chan []evdev.InputEvent // closing it unplugs the keyboard
	closed atomic.Bool
}

func newFakeKeyboard() *fakeKeyboard {
	return &fakeKeyboard{events: make(chan []evdev.InputEvent, 32)}
}

func (k *fakeKeyboard) Read() ([]evdev.InputEvent, error) {
	events, ok := <-k.events
	if !ok {
		return nil, errors.New("no such device")
	}
	return events, nil
}

func (k *fakeKeyboard) Close() error {
	k.closed.Store(true)
	return nil
}

func keyEvent(code uint16, state evdev.KeyEventState) evdev.InputEvent {
	return evdev.InputEvent{Type: evdev.EV_KEY, Code: code, Value: int32(state)}
}

func (k *fakeKeyboard) send(code uint16, state evdev.KeyEventState) {
	k.events <- []evdev.InputEvent{keyEvent(code, state)}
}

func testListener(t *testing.T) *keyboardListener {
	b := txTest(t)
	pttKeyTimedOut.Store(false)
	keys := map[rune]KBStruct{
		testPTT:      {Command: "pttkey"},
		testSoundPTT: {Command: "soundinterfacepttkey"},
		testVolume:   {Command: "volumeup"},
		testMute:     {Command: "mute"},
	}
	l := b.newKeyboardListener("test", "Test Keyboard", func(scanID rune) (KBStruct, bool) {
		key, found := keys[scanID]
		return key, found
	}, 69)
	l.retryInterval = 5 * time.Millisecond
	return l
}

func (l *keyboardListener) press(code uint16, states ...evdev.KeyEventState) {
	for _, state := range states {
		ev := keyEvent(code, state)
		l.handleEvent(&ev)
	}
}

func (l *keyboardListener) queued() (commands []string) {
	for len(l.queue) > 0 {
		command := <-l.queue
		name := command.kb.Command
		if command.repeat {
			name += " repeat"
		}
		commands = append(commands, name)
	}
	return commands
}

// start runs the listener and waits for it to end with the test.
func (l *keyboardListener) start(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.run(ctx); close(done) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the listener does not end")
		}
	})
}

func waitUntil(t *testing.T, what string, condition func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !condition(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timed out waiting: " + what)
		}
	}
}

func TestKeyboardPTTFromPressToRelease(t *testing.T) {
	for name, code := range map[string]uint16{"pttkey": testPTT, "soundinterfacepttkey": testSoundPTT} {
		for _, repeats := range []int{0, 3} {
			l := testListener(t)
			l.press(code, evdev.KeyDown)
			if !l.b.IsTransmitting.Load() {
				t.Fatalf("%s does not transmit when pressed", name)
			}
			for range repeats {
				l.press(code, evdev.KeyHold)
			}
			if !l.b.IsTransmitting.Load() {
				t.Fatalf("%s stops while it is held", name)
			}
			l.press(code, evdev.KeyUp)
			if l.b.IsTransmitting.Load() {
				t.Errorf("%s still transmits after %d repeats and the release", name, repeats)
			}
			if got := l.queued(); got != nil {
				t.Errorf("%s queued %v", name, got)
			}
		}
	}
}

func TestKeyboardOtherKeysWhileHoldingPTT(t *testing.T) {
	l := testListener(t)
	l.press(testSoundPTT, evdev.KeyDown)
	l.press(testMute, evdev.KeyDown, evdev.KeyUp)
	l.press(testUnmapped, evdev.KeyDown, evdev.KeyHold, evdev.KeyUp)
	if !l.b.IsTransmitting.Load() {
		t.Fatal("another key ends the transmission")
	}
	l.press(testSoundPTT, evdev.KeyUp)
	if l.b.IsTransmitting.Load() {
		t.Error("the release of PTT is lost")
	}
	if got := l.queued(); !slices.Equal(got, []string{"mute"}) {
		t.Errorf("commands = %v, want mute", got)
	}
}

func TestKeyboardPTTReleaseAfterReload(t *testing.T) {
	l := testListener(t)
	l.press(testPTT, evdev.KeyDown)
	l.lookup = func(rune) (KBStruct, bool) { return KBStruct{}, false }
	l.press(testPTT, evdev.KeyUp)
	if l.b.IsTransmitting.Load() {
		t.Error("still transmitting, the key was unmapped while it was held")
	}
}

func TestKeyboardLostEventsEndPTT(t *testing.T) {
	l := testListener(t)
	l.press(testPTT, evdev.KeyDown)
	l.handleEvent(&evdev.InputEvent{Type: evdev.EV_SYN, Code: evdevSynDropped})
	if l.b.IsTransmitting.Load() {
		t.Fatal("still transmitting, the release may have been lost")
	}
	l.press(testPTT, evdev.KeyHold)
	if !l.b.IsTransmitting.Load() {
		t.Error("the key is still held and does not transmit")
	}
}

func TestKeyboardRepeats(t *testing.T) {
	l := testListener(t)
	l.press(testVolume, evdev.KeyDown, evdev.KeyHold, evdev.KeyHold, evdev.KeyHold, evdev.KeyUp)
	if got := l.queued(); !slices.Equal(got, []string{"volumeup repeat"}) {
		t.Errorf("commands = %v, want a single repeat waiting", got)
	}
	l.press(testVolume, evdev.KeyDown, evdev.KeyUp)
	l.press(testMute, evdev.KeyDown, evdev.KeyUp)
	if got := l.queued(); !slices.Equal(got, []string{"volumeup", "mute"}) {
		t.Errorf("commands = %v, want them in order", got)
	}
}

func TestKeyboardSlowCommandDoesNotHoldPTT(t *testing.T) {
	l := testListener(t)
	started, finish := make(chan struct{}), make(chan struct{})
	l.execute = func(keyboardCommand) { close(started); <-finish }
	keyboard := newFakeKeyboard()
	l.open = func(string) (keyboardDevice, error) { return keyboard, nil }
	l.start(t)
	t.Cleanup(func() { close(finish); close(keyboard.events) })

	keyboard.send(testPTT, evdev.KeyDown)
	waitUntil(t, "transmitting", l.b.IsTransmitting.Load)
	keyboard.send(testMute, evdev.KeyDown)
	keyboard.send(testMute, evdev.KeyUp)
	<-started
	keyboard.send(testPTT, evdev.KeyUp)
	waitUntil(t, "the release of PTT", func() bool { return !l.b.IsTransmitting.Load() })
}

func TestKeyboardUnpluggedAndBack(t *testing.T) {
	l := testListener(t)
	first, second := newFakeKeyboard(), newFakeKeyboard()
	var tries atomic.Int32
	var plugged atomic.Bool
	l.open = func(string) (keyboardDevice, error) {
		switch try := tries.Add(1); {
		case try == 3: // missing at the start
			return first, nil
		case try > 3 && plugged.Load():
			return second, nil
		}
		return nil, errors.New("no such file")
	}
	l.start(t)
	t.Cleanup(func() { close(second.events) })

	first.send(testSoundPTT, evdev.KeyDown)
	waitUntil(t, "transmitting", l.b.IsTransmitting.Load)
	close(first.events)
	waitUntil(t, "the end of PTT", func() bool { return !l.b.IsTransmitting.Load() })
	waitUntil(t, "the device to be closed", first.closed.Load)

	plugged.Store(true)
	second.send(testSoundPTT, evdev.KeyDown)
	waitUntil(t, "transmitting again", l.b.IsTransmitting.Load)
	second.send(testSoundPTT, evdev.KeyUp)
	waitUntil(t, "the release", func() bool { return !l.b.IsTransmitting.Load() })
}

func TestKeyboardUnpluggedLeavesOtherTransmissions(t *testing.T) {
	l := testListener(t)
	l.b.TransmitStart() // from the web, say
	l.press(testMute, evdev.KeyDown)
	l.releaseAll()
	if !l.b.IsTransmitting.Load() {
		t.Error("unplugging a keyboard ends a transmission it did not start")
	}
}
