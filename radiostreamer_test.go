package talkkonnect

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

// irTestSetup runs the internet radio against a stand-in ffmpeg script and returns a
// func that counts the players still alive, plus the number started so far.
func irTestSetup(t *testing.T, body string) func() (alive, started int) {
	t.Helper()
	dir := t.TempDir()
	pids := filepath.Join(dir, "pids")
	script := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho $$ >> "+pids+"\n"+body+"\n"), 0755); err != nil {
		t.Fatal(err)
	}

	savedConfig, savedQuit := Config().Global.StreamingRadio, irQuitTimeout
	radio := &Config().Global.StreamingRadio
	radio.Enabled, radio.FFmpegPath, radio.MasterVolume, radio.StreamRetrySecs = true, script, 50, 1
	radio.InterruptionMode, radio.AutoResumeDelay = "duck", 60
	ir.mu.Lock()
	savedStations := ir.stations
	ir.stations = []irStation{{"one", "http://one", 0, "http"}, {"two", "http://two", 0, "http"}}
	ir.currentIdx, ir.intentOn, ir.interrupted, ir.ducking, ir.inhibitRetries = 0, false, false, false, false
	ir.failures, ir.transmitting, ir.announcements, ir.resumeAfter = 0, nil, 0, false
	ir.mu.Unlock()

	t.Cleanup(func() {
		internetRadioShutdownKill()
		time.Sleep(50 * time.Millisecond)
		ir.mu.Lock()
		ir.stations, ir.inhibitRetries, ir.transmitting = savedStations, false, nil
		ir.mu.Unlock()
		Config().Global.StreamingRadio, irQuitTimeout = savedConfig, savedQuit
	})

	return func() (alive, started int) {
		data, _ := os.ReadFile(pids)
		for _, field := range strings.Fields(string(data)) {
			var pid int
			fmt.Sscan(field, &pid)
			started++
			if syscall.Kill(pid, 0) == nil {
				alive++
			}
		}
		return alive, started
	}
}

// like ffmpeg: reports what it has played, and quits shortly after "q" arrives on stdin
const irQuittingPlayer = "echo out_time_us=N/A; echo out_time_us=500000\nread x\nsleep 0.1"

// Replacing the player used to let the old one's exit wipe the state of the new one,
// which then could not be stopped while a retry started another player next to it.
func TestInternetRadioReplacingPlayer(t *testing.T) {
	for name, replace := range map[string]func(){
		"next station": func() { internetRadioNextStation(nil) },
		"prev station": func() { internetRadioPrevStation(nil) },
		"volume up":    internetRadioVolUp,
		"volume down":  internetRadioVolDown,
		"duck":         internetRadioNotifyVoiceOrTX,
	} {
		t.Run(name, func(t *testing.T) {
			count := irTestSetup(t, irQuittingPlayer)
			internetRadioQuickToggle(nil)
			time.Sleep(200 * time.Millisecond)
			replace()
			time.Sleep(1600 * time.Millisecond) // past the 1 s retry
			if alive, started := count(); alive != 1 || started != 2 {
				t.Errorf("players alive=%d started=%d, want 1 and 2", alive, started)
			}
			if !ir.ff.playing() {
				t.Error("the new player is not tracked as playing")
			}
			internetRadioQuickToggle(nil)
			time.Sleep(400 * time.Millisecond)
			if alive, _ := count(); alive != 0 {
				t.Errorf("%d player(s) still running after switching the radio off", alive)
			}
		})
	}
}

// A stream that fails by itself must still be retried.
func TestInternetRadioRetriesAfterFailure(t *testing.T) {
	count := irTestSetup(t, "sleep 0.1\nexit 1")
	internetRadioQuickToggle(nil)
	time.Sleep(1500 * time.Millisecond)
	if _, started := count(); started != 2 {
		t.Errorf("players started = %d, want 2 (one retry)", started)
	}
}

// ffmpeg ignores "q" while it is stuck connecting.
func TestInternetRadioKillsUnresponsivePlayer(t *testing.T) {
	count := irTestSetup(t, "exec sleep 30")
	irQuitTimeout = 200 * time.Millisecond
	internetRadioQuickToggle(nil)
	time.Sleep(200 * time.Millisecond)
	internetRadioQuickToggle(nil)
	time.Sleep(500 * time.Millisecond)
	if alive, _ := count(); alive != 0 {
		t.Errorf("%d unresponsive player(s) still running after switching the radio off", alive)
	}
}

// The radio used to come back AutoResumeDelay after the start of a transmission, into the
// open microphone.
func TestInternetRadioWaitsForEndOfTransmission(t *testing.T) {
	for name, switchedOnFirst := range map[string]bool{"playing before": true, "switched on meanwhile": false} {
		t.Run(name, func(t *testing.T) {
			b := txTest(t)
			irTestSetup(t, irQuittingPlayer)
			radio := &Config().Global.StreamingRadio
			radio.InterruptionMode, radio.AutoResumeDelay = "pause", 1
			if switchedOnFirst {
				internetRadioQuickToggle(nil)
			}
			b.TransmitStart()
			if !b.IsTransmitting.Load() {
				t.Fatal("not transmitting")
			}
			if !switchedOnFirst {
				internetRadioQuickToggle(nil)
			}
			for end := time.Now().Add(2500 * time.Millisecond); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
				if ir.ff.playing() {
					t.Fatal("plays while transmitting")
				}
			}
			b.TransmitStop(false)
			time.Sleep(700 * time.Millisecond)
			if ir.ff.playing() {
				t.Error("does not wait for AutoResumeDelay after the transmission")
			}
			time.Sleep(600 * time.Millisecond)
			if !ir.ff.playing() {
				t.Error("does not resume after the transmission")
			}
		})
	}
}

func TestInternetRadioNetworkTimeout(t *testing.T) {
	for input, want := range map[string]bool{"http://one": true, "HTTPS://one": true, "pipe:0": false, "/music/one.mp3": false, "rtsp://one": false} {
		args := strings.Join(irFFmpegArgs(input, 0.5, "default"), " ")
		if got := strings.Contains(args, "-rw_timeout 15000000 -i "+input); got != want {
			t.Errorf("%v: timeout %v, want %v: %v", input, got, want, args)
		}
	}
}

func TestInternetRadioRetryWait(t *testing.T) {
	for _, test := range []struct {
		first    time.Duration
		failures int
		want     time.Duration
	}{
		{5 * time.Second, 1, 5 * time.Second},
		{5 * time.Second, 2, 10 * time.Second},
		{5 * time.Second, 4, 40 * time.Second},
		{5 * time.Second, 100000, 5 * time.Minute},
		{10 * time.Minute, 3, 10 * time.Minute},
	} {
		if got := irRetryWait(test.first, test.failures); got != test.want {
			t.Errorf("irRetryWait(%v, %v) = %v, want %v", test.first, test.failures, got, test.want)
		}
	}
}

// yt-dlp used to block on the pipe when ffmpeg failed, and the radio seemed to play.
func TestInternetRadioYoutubeRetriesAfterFailure(t *testing.T) {
	count := irTestSetup(t, "sleep 0.1\nexit 1")
	dir := t.TempDir()
	pidFile, ytdlp := filepath.Join(dir, "pid"), filepath.Join(dir, "yt-dlp")
	if err := os.WriteFile(ytdlp, []byte("#!/bin/sh\necho $$ >> "+pidFile+"\nexec cat /dev/zero\n"), 0755); err != nil {
		t.Fatal(err)
	}
	Config().Global.StreamingRadio.YtDlpPath = ytdlp
	ir.stations[0].backend = "youtube"
	internetRadioQuickToggle(nil)
	time.Sleep(1700 * time.Millisecond)
	if _, started := count(); started != 2 {
		t.Errorf("players started = %d, want 2 (one retry)", started)
	}
	pids, _ := os.ReadFile(pidFile)
	if len(strings.Fields(string(pids))) != 2 {
		t.Errorf("yt-dlp started as %q, want 2", pids)
	}
	for _, field := range strings.Fields(string(pids)) {
		var pid int
		fmt.Sscan(field, &pid)
		if syscall.Kill(pid, 0) == nil {
			t.Errorf("yt-dlp %d is still running", pid)
		}
	}
}

// Many sound devices can only be opened once, so players must not overlap.
func TestInternetRadioPlayersDoNotOverlap(t *testing.T) {
	dir := t.TempDir()
	device, busy := filepath.Join(dir, "device"), filepath.Join(dir, "busy")
	count := irTestSetup(t, "mkdir "+device+" || { touch "+busy+"; exit 1; }\nread x\nsleep 0.2\nrmdir "+device)
	internetRadioQuickToggle(nil)
	time.Sleep(200 * time.Millisecond)
	begin := time.Now()
	for i := 0; i < 5; i++ { // those in between never need to start
		internetRadioNextStation(nil)
	}
	if took := time.Since(begin); took > 100*time.Millisecond { // received voice waits for this
		t.Errorf("changing the station held up the caller for %v", took)
	}
	time.Sleep(600 * time.Millisecond)
	if FileExists(busy) {
		t.Error("a player started before the last one had exited")
	}
	if alive, started := count(); alive != 1 || started != 2 {
		t.Errorf("players alive=%d started=%d, want 1 and 2", alive, started)
	}
}

func TestInternetRadioIgnoresIgnoredUsers(t *testing.T) {
	b := txTest(t)
	irTestSetup(t, irQuittingPlayer)
	Config().Global.StreamingRadio.InterruptionMode = "pause"
	Config().Global.Hardware.VoiceActivityTimermsecs = 200
	Config().Global.Software.IgnoreUser.IgnoreUserEnabled = true
	Config().Global.Software.IgnoreUser.IgnoreUserRegex = "^bot"
	internetRadioQuickToggle(nil)

	speak := func(session uint32, name string) {
		packets := make(chan *gumble.AudioPacket)
		b.Stream.Load().OnAudioStream(&gumble.AudioStreamEvent{User: &gumble.User{Name: name, Session: session, Channel: &gumble.Channel{Name: "Lobby"}}, C: packets})
		packets <- &gumble.AudioPacket{AudioBuffer: make(gumble.AudioBuffer, 480)}
		close(packets)
		time.Sleep(200 * time.Millisecond)
	}
	speak(901, "bot1")
	if !ir.ff.playing() {
		t.Error("an ignored user interrupts the radio")
	}
	speak(902, "alice")
	if ir.ff.playing() {
		t.Error("alice does not interrupt the radio")
	}
}
