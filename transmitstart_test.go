package talkkonnect

import (
	"encoding/xml"
	"testing"
	"time"
)

// The stop used to find nothing to stop, and the microphone opened after the beep.
func TestStopDuringStartBeep(t *testing.T) {
	b := txTest(t)
	if err := xml.Unmarshal([]byte(`<sounds><sound event="incommingbeep" file="/nonexistent.wav" volume="50" enabled="true"/></sounds>`), &Config().Global.Software.Sounds); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	go func() {
		defer close(started)
		b.TransmitStart()
	}()
	time.Sleep(100 * time.Millisecond) // the beep starts after 300 ms
	b.TransmitStop(false)
	<-started
	if b.IsTransmitting.Load() || b.Stream.Load().microphoneOpen() {
		t.Errorf("IsTransmitting=%v, microphone open=%v", b.IsTransmitting.Load(), b.Stream.Load().microphoneOpen())
	}
	b.TransmitStart()
	if !b.IsTransmitting.Load() {
		t.Error("cannot transmit again")
	}
}

// gumble reports the connection before the audio devices are open.
func TestTransmitWhileReconnecting(t *testing.T) {
	b := txTest(t)
	stream := b.Stream.Load()
	b.Stream.Store(nil)
	b.TransmitStart()
	if b.IsTransmitting.Load() {
		t.Error("transmitting without a stream")
	}
	b.TransmitStop(false)
	b.splayIntoStream("/nonexistent.wav", 50)
	b.Stream.Store(stream)
	b.TransmitStart()
	if !b.IsTransmitting.Load() {
		t.Error("cannot transmit after the reconnect")
	}
}
