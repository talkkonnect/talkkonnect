package talkkonnect

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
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
	ir.mu.Unlock()

	t.Cleanup(func() {
		internetRadioShutdownKill()
		time.Sleep(50 * time.Millisecond)
		ir.mu.Lock()
		ir.stations, ir.inhibitRetries = savedStations, false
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

// like ffmpeg: quits shortly after "q" arrives on stdin
const irQuittingPlayer = "read x\nsleep 0.1"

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
