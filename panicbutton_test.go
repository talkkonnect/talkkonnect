package talkkonnect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang/protobuf/proto"
	"github.com/talkkonnect/go-openal/openal"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumble/MumbleProto"
)

// The alert must reach the channel whatever else is configured, and whatever the unit is
// doing when the button is pressed.
func TestPanicAlertReachesTheChannel(t *testing.T) {
	bin := t.TempDir()
	// 100 ms of sound
	script := "#!/bin/sh\necho \"$@\" >> " + bin + "/calls\nhead -c 9600 /dev/zero | tr '\\0' '\\100'\n"
	if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	savedConfig := saveConfig()
	savedConnected := IsConnected.Load()
	savedPlay := IsPlayStream.Load()
	savedStream := pstream.Load()
	t.Cleanup(func() {
		setConfig(savedConfig)
		IsConnected.Store(savedConnected)
		IsPlayStream.Store(savedPlay)
		pstream.Store(savedStream)
	})

	for _, test := range []struct {
		name         string
		gps          bool
		transmitting bool
	}{
		{name: "no gps wanted"},
		{name: "gps wanted but not there", gps: true},
		{name: "while transmitting", transmitting: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			os.Remove(filepath.Join(bin, "calls"))
			setConfig(&ConfigStruct{})
			panicConfig := &Config().Global.Hardware.PanicFunction
			panicConfig.Enabled, panicConfig.SendIdent, panicConfig.SendGpsLocation = true, true, test.gps
			panicConfig.Message, panicConfig.FilenameAndPath, panicConfig.Volume = "Need Help!", "alarm.wav", 50

			messages := make(chan string, 10)
			client, _ := dialTestMumble(t, gumble.NewConfig(), func(conn *gumble.Conn, packetType uint16, data []byte) {
				var message MumbleProto.TextMessage
				if packetType == 11 && proto.Unmarshal(data, &message) == nil {
					messages <- message.GetMessage()
				}
			})
			IsConnected.Store(true)
			b := testUnit(client, &Stream{client: client})
			b.Username, b.Ident = "tk", "unit 7"
			b.IsTransmitting.Store(test.transmitting)
			b.cmdPanicSimulation()
			panicBackground.Wait()

			for _, want := range []string{"Need Help!", "My Username is tk and Ident is unit 7"} {
				select {
				case got := <-messages:
					if got != want {
						t.Errorf("message = %q, want %q", got, want)
					}
				case <-time.After(time.Second):
					t.Errorf("message %q was not sent", want)
				}
			}
			calls, _ := os.ReadFile(filepath.Join(bin, "calls"))
			if !strings.Contains(string(calls), "alarm.wav") {
				t.Errorf("the alarm sound was not played, ffmpeg calls = %q", calls)
			}
			if b.IsTransmitting.Load() {
				t.Error("still transmitting after the alarm, PTT would be ignored")
			}
		})
	}
}

// A second alert starts the time over, the timer of the first must not end it.
func TestPanicTxLock(t *testing.T) {
	savedConfig := saveConfig()
	savedConnected := IsConnected.Load()
	savedStream := pstream.Load()
	t.Cleanup(func() {
		setConfig(savedConfig)
		IsConnected.Store(savedConnected)
		pstream.Store(savedStream)
	})
	setConfig(&ConfigStruct{})
	Config().Global.Hardware.PanicFunction.TxLockTimeOutSecs = 1

	client, _ := dialTestMumble(t, gumble.NewConfig(), nil)
	IsConnected.Store(true)
	// a microphone that does not exist: OpenAL ignores the calls and it delivers silence
	microphone := openal.CaptureOpenDevice("no such device", gumble.AudioSampleRate, openal.FormatMono16, gumble.AudioDefaultFrameSize)
	b := testUnit(client, &Stream{client: client, deviceSource: microphone, sourceFrameSize: gumble.AudioDefaultFrameSize})

	transmitting := func() bool {
		txLockMu.Lock()
		defer txLockMu.Unlock()
		return b.IsTransmitting.Load()
	}

	b.TxLockTimer()
	if !transmitting() {
		t.Fatal("not transmitting after the lock was set")
	}
	time.Sleep(600 * time.Millisecond)
	b.TransmitStop(false) // releasing PTT
	if !transmitting() {
		t.Error("releasing PTT ended the lock")
	}
	b.TxLockTimer()
	time.Sleep(600 * time.Millisecond)
	if !transmitting() {
		t.Error("the timer of the first alert ended the second one")
	}
	time.Sleep(700 * time.Millisecond)
	if transmitting() {
		t.Error("still transmitting after the lock timed out")
	}
	b.TransmitStart()
	b.TransmitStop(false)
	if b.IsTransmitting.Load() {
		t.Error("PTT does not stop any more after the lock")
	}
}

// Stopping right after starting used to be able to hang for good.
func TestTransmitStopRightAfterStart(t *testing.T) {
	savedConfig := saveConfig()
	savedConnected := IsConnected.Load()
	savedStream := pstream.Load()
	t.Cleanup(func() {
		setConfig(savedConfig)
		IsConnected.Store(savedConnected)
		pstream.Store(savedStream)
	})
	setConfig(&ConfigStruct{})

	client, _ := dialTestMumble(t, gumble.NewConfig(), nil)
	IsConnected.Store(true)
	microphone := openal.CaptureOpenDevice("no such device", gumble.AudioSampleRate, openal.FormatMono16, gumble.AudioDefaultFrameSize)
	b := testUnit(client, &Stream{client: client, deviceSource: microphone, sourceFrameSize: gumble.AudioDefaultFrameSize})

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			b.TransmitStart()
			b.TransmitStop(false)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("stopping the transmission hangs")
	}
}
