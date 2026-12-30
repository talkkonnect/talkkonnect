package talkkonnect

import (
	"strings"
	"testing"
	"time"

	"github.com/talkkonnect/go-openal/openal"
	"github.com/talkkonnect/gumble/gumble"
)

// txTest returns a connected unit with a microphone that delivers silence.
func txTest(t *testing.T) *Talkkonnect {
	savedConfig := saveConfig()
	savedConnected := IsConnected.Load()
	savedStream := pstream.Load()
	savedPlay := IsPlayStream.Load()
	reset := func() {
		TXLockOut.Store(false)
		txLocked.Store(false)
		txRefusedLast.Store(0)
	}
	reset()
	t.Cleanup(func() {
		stopTXTimeout()
		txTimeoutEnding.Wait()
		setConfig(savedConfig)
		IsConnected.Store(savedConnected)
		pstream.Store(savedStream)
		IsPlayStream.Store(savedPlay)
		reset()
	})
	setConfig(&ConfigStruct{})
	client, _ := dialTestMumble(t, gumble.NewConfig(), nil)
	IsConnected.Store(true)
	microphone := openal.CaptureOpenDevice("no such device", gumble.AudioSampleRate, openal.FormatMono16, gumble.AudioDefaultFrameSize)
	b := testUnit(client, &Stream{client: client, deviceSource: microphone, sourceFrameSize: gumble.AudioDefaultFrameSize})
	t.Cleanup(func() {
		if b.IsTransmitting.Load() {
			b.stopTransmitting()
		}
	})
	return b
}

// Only the PTT button on a GPIO pin used to honour txlockout.
func TestTxLockoutHoldsForEverySource(t *testing.T) {
	for name, start := range map[string]func(*Talkkonnect){
		"web, mqtt, menu": func(b *Talkkonnect) { b.cmdStartTransmitting() },
		"keyboard":        func(b *Talkkonnect) { b.executeKeyboardRepeatCommand(KBStruct{Command: "pttkey"}) },
		"ptt":             func(b *Talkkonnect) { b.TransmitStart() },
	} {
		for _, test := range []struct{ configured, speaking, want bool }{
			{true, true, false}, {true, false, true}, {false, true, true},
		} {
			b := txTest(t)
			Config().Global.Software.Settings.TXLockOut = test.configured
			TXLockOut.Store(test.speaking)
			start(b)
			if b.IsTransmitting.Load() != test.want {
				t.Errorf("%s, txlockout %v, speaking %v: transmitting = %v", name, test.configured, test.speaking, b.IsTransmitting.Load())
			}
			if b.IsTransmitting.Load() {
				b.TransmitStop(false)
			}
		}
	}
}

func TestTxLockoutAnswersAHeldKeyOnce(t *testing.T) {
	b := txTest(t)
	Config().Global.Software.Settings.TXLockOut = true
	TXLockOut.Store(true)
	output := logged(t, func() {
		for i := 0; i < 50; i++ {
			b.executeKeyboardRepeatCommand(KBStruct{Command: "pttkey"})
		}
	})
	if got := strings.Count(output, "TX Lockout Stopping"); got != 1 {
		t.Errorf("answered %d times", got)
	}
}

func TestPanicTransmitsDespiteTxLockout(t *testing.T) {
	b := txTest(t)
	Config().Global.Software.Settings.TXLockOut = true
	Config().Global.Hardware.PanicFunction.TxLockTimeOutSecs = 60
	TXLockOut.Store(true)
	b.TxLockTimer()
	if !b.IsTransmitting.Load() {
		t.Error("the panic alert was held back")
	}
}

func TestNothingCutsIntoThePanicAlert(t *testing.T) {
	b := txTest(t)
	Config().Global.Hardware.PanicFunction.TxLockTimeOutSecs = 60
	b.TxLockTimer()
	IsPlayStream.Store(false)
	source := b.Stream.Load().sourceStop
	b.cmdStopTransmitting()
	b.cmdPlayback()
	IsPlayStream.Store(true)
	b.playIntoStream("beacon.wav", 50)
	b.playFileIntoMumbleStream("soundfiles/rogerbeeps/Comet.wav", 50)
	if !b.IsTransmitting.Load() || b.Stream.Load().sourceStop != source || source == nil {
		t.Error("the microphone was closed")
	}
	if IsPlayStream.Load() {
		t.Error("left streaming on")
	}
}

// After a lost connection PTT works as usual, and the timer leaves the new transmission alone.
func TestDisconnectEndsThePanicLock(t *testing.T) {
	b := txTest(t)
	Config().Global.Hardware.PanicFunction.TxLockTimeOutSecs = 1
	b.TxLockTimer()
	b.StopSource()
	b.abandonTransmit()
	if txLocked.Load() {
		t.Fatal("still locked")
	}
	b.TransmitStart()
	time.Sleep(1200 * time.Millisecond)
	txLockMu.Lock() // the timer is done
	defer txLockMu.Unlock()
	if !b.IsTransmitting.Load() {
		t.Error("the timer of the alert ended a later transmission")
	}
	b.TransmitStop(false)
	if b.IsTransmitting.Load() {
		t.Error("cannot stop transmitting")
	}
}
