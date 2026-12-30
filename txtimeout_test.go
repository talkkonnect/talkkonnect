package talkkonnect

import (
	"sync"
	"testing"
	"time"
)

func txTimeoutTest(t *testing.T) *Talkkonnect {
	b := txTest(t)
	Config().Global.Software.Settings.TXTimeoutSecs = 1
	pttKeyTimedOut.Store(false)
	t.Cleanup(func() { stopTXTimeout(); pttKeyTimedOut.Store(false) })
	return b
}

const pastTXTimeout = 1300 * time.Millisecond

func TestTXTimeoutEndsAStuckPTT(t *testing.T) {
	b := txTimeoutTest(t)
	b.TransmitStart()
	time.Sleep(600 * time.Millisecond)
	if !b.IsTransmitting.Load() {
		t.Fatal("stopped too early")
	}
	time.Sleep(pastTXTimeout - 600*time.Millisecond)
	if b.IsTransmitting.Load() || b.Stream.Load().microphoneOpen() {
		t.Fatal("still transmitting")
	}
	b.TransmitStop(true) // the button is released
	b.TransmitStart()
	if !b.IsTransmitting.Load() {
		t.Error("cannot transmit again")
	}
}

func TestTXTimeoutHeldKeyHasToBeReleased(t *testing.T) {
	b := txTimeoutTest(t)
	key := KBStruct{Command: "pttkey"}
	stopped := false
	for end := time.Now().Add(1800 * time.Millisecond); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
		b.executeKeyboardRepeatCommand(key)
		if stopped && b.IsTransmitting.Load() {
			t.Fatal("the held key transmits again")
		}
		stopped = !b.IsTransmitting.Load()
	}
	if !stopped {
		t.Fatal("still transmitting")
	}
	b.pttKeyReleased()
	b.executeKeyboardRepeatCommand(key)
	if !b.IsTransmitting.Load() {
		t.Error("the key does not transmit after its release")
	}
	b.pttKeyReleased()
	if b.IsTransmitting.Load() {
		t.Error("the release does not stop transmitting")
	}
}

func TestTXTimeoutCountsEachTransmission(t *testing.T) {
	b := txTimeoutTest(t)
	b.TransmitStart()
	time.Sleep(700 * time.Millisecond)
	b.TransmitStop(false)
	b.TransmitStart()
	time.Sleep(600 * time.Millisecond)
	if !b.IsTransmitting.Load() {
		t.Error("the time of the previous transmission is counted")
	}
}

func TestTXTimeoutOff(t *testing.T) {
	b := txTimeoutTest(t)
	Config().Global.Software.Settings.TXTimeoutSecs = 0
	b.TransmitStart()
	time.Sleep(pastTXTimeout)
	if !b.IsTransmitting.Load() {
		t.Error("stopped without a limit")
	}
}

func TestTXTimeoutLeavesThePanicAlertAlone(t *testing.T) {
	b := txTimeoutTest(t)
	Config().Global.Hardware.PanicFunction.TxLockTimeOutSecs = 60
	b.TransmitStart()
	b.stopTransmitting() // as playPanicAlarm does
	b.TxLockTimer()
	time.Sleep(pastTXTimeout)
	if !b.IsTransmitting.Load() {
		t.Error("ended the panic alert")
	}
}

// The button may be released in the moment of the timeout.
func TestStoppingTwiceAtOnce(t *testing.T) {
	b := txTimeoutTest(t)
	for i := 0; i < 20; i++ {
		b.TransmitStart()
		var both sync.WaitGroup
		for j := 0; j < 2; j++ {
			both.Add(1)
			go func() { defer both.Done(); b.StopSource() }()
		}
		both.Wait()
		b.IsTransmitting.Store(false)
	}
}
