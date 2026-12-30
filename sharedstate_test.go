package talkkonnect

import (
	"sync"
	"testing"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

func testUnit(client *gumble.Client, stream *Stream) *Talkkonnect {
	b := &Talkkonnect{}
	b.Client.Store(client)
	b.Stream.Store(stream)
	return b
}

// microphoneOpen reports if audio is sent, which ends on another goroutine.
func (s *Stream) microphoneOpen() bool {
	s.sourceStopMu.Lock()
	defer s.sourceStopMu.Unlock()
	return s.sourceStop != nil
}

// A row that is overwritten by another call before it was drawn used to be lost.
func TestLCDRowsWaitForTheirTurn(t *testing.T) {
	lcdDrawMu.Lock()
	defer lcdDrawMu.Unlock()
	takeLCDRows()
	showLCD("Online/TX", "nil", "nil", "TX at 10:00:00")
	showLCD("nil", "nil", "nil", "Volume 50")
	if got, want := takeLCDRows(), [4]string{"Online/TX", "nil", "nil", "Volume 50"}; got != want {
		t.Errorf("rows = %q, want %q", got, want)
	}
	if got, want := takeLCDRows(), [4]string{"nil", "nil", "nil", "nil"}; got != want {
		t.Errorf("rows are drawn again: %q", got)
	}
}

func TestToggleAtOnce(t *testing.T) {
	IsPlayStream.Store(false)
	var all sync.WaitGroup
	for i := 0; i < 101; i++ {
		all.Add(1)
		go func() { defer all.Done(); toggle(&IsPlayStream) }()
	}
	all.Wait()
	if !IsPlayStream.Swap(false) {
		t.Error("a toggle was lost")
	}
}

// The account in use must not change when the config cannot be written.
func TestHopServerKeepsTheAccountInUse(t *testing.T) {
	savedCount, savedIndex, savedFile := AccountCount, AccountIndex, ConfigXMLFile
	defer func() {
		AccountCount, AccountIndex, ConfigXMLFile = savedCount, savedIndex, savedFile
		serverHops.Store(0)
	}()
	AccountCount, AccountIndex, ConfigXMLFile = 3, 0, "no such file"
	hopServer(-1)
	if AccountIndex != 0 {
		t.Errorf("account index = %d", AccountIndex)
	}
}

// A lost connection closes the microphone while it is being read.
func TestConnectionLostWhileTransmitting(t *testing.T) {
	for _, processed := range []bool{false, true} {
		b := txTest(t)
		Config().Global.Software.Settings.TXAudio.AGC.Enabled = processed
		client := b.Client.Load()
		for i := 0; i < 10; i++ {
			mic := &fakeMic{}
			mic.set(8000)
			s := &Stream{client: client, deviceSource: mic, sourceFrameSize: gumble.AudioDefaultFrameSize}
			s.link = client.Config.AttachAudio(s)
			b.Stream.Store(s)
			b.TransmitStart()
			time.Sleep(25 * time.Millisecond)
			b.Destroy()
			time.Sleep(15 * time.Millisecond)
			s.sourceStopMu.Lock()
			close(s.sourceStop)
			s.sourceStop = nil
			s.sourceStopMu.Unlock()
			s.sourceWG.Wait()
			b.IsTransmitting.Store(false)
		}
	}
}
