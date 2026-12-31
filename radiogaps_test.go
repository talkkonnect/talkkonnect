package talkkonnect

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The toggle used to start another try, so a station that failed could not be switched off.
func TestInternetRadioOffWhileWaitingToRetry(t *testing.T) {
	count := irTestSetup(t, "exit 1")
	internetRadioQuickToggle(nil)
	time.Sleep(300 * time.Millisecond) // the retry comes after a second
	if st := InternetRadioStatusSnapshot(); st.Status != "idle" {
		t.Fatalf("not waiting: %+v", st)
	}
	internetRadioQuickToggle(nil)
	if st := InternetRadioStatusSnapshot(); st.Status != "off" {
		t.Errorf("not off: %+v", st)
	}
	time.Sleep(1200 * time.Millisecond)
	if _, started := count(); started != 1 {
		t.Errorf("players started = %d, want 1", started)
	}
}

func TestInternetRadioPlaysOnlyWithSound(t *testing.T) {
	irTestSetup(t, "echo out_time_us=N/A; echo out_time_us=0\nsleep 0.4\necho out_time_us=100\nread x")
	internetRadioQuickToggle(nil)
	time.Sleep(200 * time.Millisecond)
	if st := InternetRadioStatusSnapshot(); st.Playing || st.Status != "idle" {
		t.Errorf("while connecting: %+v", st)
	}
	if !internetRadioInMicrophone() {
		t.Error("VOX listens although the radio may start any moment")
	}
	time.Sleep(500 * time.Millisecond)
	if st := InternetRadioStatusSnapshot(); !st.Playing || st.Status != "playing" {
		t.Errorf("with sound: %+v", st)
	}
}

func TestInternetRadioProgress(t *testing.T) {
	advanced := 0
	progress := &irProgress{advanced: func() { advanced++ }}
	for _, step := range []struct {
		text string
		want int
	}{
		{"out_time_us=N/A\nout_time=00:00:09\nprogress=continue\n", 0},
		{"out_time_us=5", 0},
		{"00\nout_time_ms=500\n", 1}, // the same, under its old name
		{"out_time_us=500\n", 1},
		{"out_time_ms=900\n", 2},
	} {
		progress.Write([]byte(step.text))
		if advanced != step.want {
			t.Errorf("after %q advanced %d times, want %d", step.text, advanced, step.want)
		}
	}
}

// Whatever the kind of station, silence must end in another try.
func TestInternetRadioWatchdog(t *testing.T) {
	for name, test := range map[string]struct {
		body    string
		started int
	}{
		"never a sound": {"exec sleep 30", 2},
		"stalls":        {"echo out_time_us=100\nexec sleep 30", 2},
		"plays on":      {"i=0\nwhile :; do i=$((i+1)); echo out_time_us=$i; sleep 0.1; done", 1},
	} {
		t.Run(name, func(t *testing.T) {
			first, stall := irFirstSoundTimeout, irStallTimeout
			t.Cleanup(func() { irFirstSoundTimeout, irStallTimeout = first, stall })
			count := irTestSetup(t, test.body)
			irFirstSoundTimeout, irStallTimeout = 400*time.Millisecond, 400*time.Millisecond
			internetRadioQuickToggle(nil)
			time.Sleep(1600 * time.Millisecond) // the retry comes after a second
			if _, started := count(); started != test.started {
				t.Errorf("players started = %d, want %d", started, test.started)
			}
		})
	}
}

func TestInternetRadioAnnouncements(t *testing.T) {
	setup := func(t *testing.T) func() (alive, started int) {
		count := irTestSetup(t, irQuittingPlayer)
		radio := &Config().Global.StreamingRadio
		radio.InterruptionMode, radio.AutoResumeDelay = "pause", 1
		internetRadioQuickToggle(nil)
		time.Sleep(200 * time.Millisecond)
		return count
	}
	t.Run("resumes at once", func(t *testing.T) {
		count := setup(t)
		first := internetRadioAnnouncement()
		if alive, _ := count(); alive != 0 {
			t.Error("the announcement starts before the sound device is free")
		}
		second := internetRadioAnnouncement()
		first()
		first() // counts once
		if ir.ff.playing() {
			t.Error("plays over the second announcement")
		}
		second()
		if !ir.ff.playing() {
			t.Error("does not resume after the last announcement")
		}
	})
	t.Run("waits after a voice", func(t *testing.T) {
		setup(t)
		ended := internetRadioAnnouncement()
		internetRadioNotifyVoiceOrTX()
		ended()
		if ir.ff.playing() {
			t.Error("does not wait for AutoResumeDelay")
		}
		time.Sleep(1200 * time.Millisecond)
		if !ir.ff.playing() {
			t.Error("does not resume")
		}
	})
	t.Run("longer than the delay after a voice", func(t *testing.T) {
		setup(t)
		internetRadioNotifyVoiceOrTX()
		ended := internetRadioAnnouncement()
		time.Sleep(1200 * time.Millisecond)
		if ir.ff.playing() {
			t.Error("plays over the announcement")
		}
		ended()
		if !ir.ff.playing() {
			t.Error("does not resume after the announcement")
		}
	})
	t.Run("switched off and on meanwhile", func(t *testing.T) {
		setup(t)
		ended := internetRadioAnnouncement()
		internetRadioQuickToggle(nil)
		internetRadioQuickToggle(nil)
		if ir.ff.playing() {
			t.Error("plays over the announcement")
		}
		internetRadioQuickToggle(nil)
		ended()
		if ir.ff.playing() {
			t.Error("the end of an announcement switches the radio on")
		}
	})
	t.Run("ducks", func(t *testing.T) {
		setup(t)
		Config().Global.StreamingRadio.InterruptionMode = "duck"
		ended := internetRadioAnnouncement()
		if st := InternetRadioStatusSnapshot(); st.Status != "ducking" {
			t.Errorf("%+v", st)
		}
		ended()
		if ir.ducking || !ir.ff.playing() {
			t.Error("does not get loud again")
		}
	})
}

func TestInternetRadioPausesForMultimedia(t *testing.T) {
	for _, blocking := range []string{"true", "false"} {
		irTestSetup(t, irQuittingPlayer)
		savedMedia, savedPlayer := Config().Global.Multimedia, ffplayPath
		t.Cleanup(func() { Config().Global.Multimedia, ffplayPath = savedMedia, savedPlayer })
		dir := t.TempDir()
		ffplayPath = filepath.Join(dir, "ffplay")
		file := filepath.Join(dir, "a.wav")
		if err := os.WriteFile(ffplayPath, []byte("#!/bin/sh\nsleep 0.6\n"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, nil, 0600); err != nil {
			t.Fatal(err)
		}
		config := &ConfigStruct{}
		if err := xml.Unmarshal([]byte(`<document><global><multimedia><id value="1" enabled="true"><media>
			<source name="a" file="`+file+`" volume="50" loop="1" blocking="`+blocking+`" enabled="true"/></media></id></multimedia></global></document>`), config); err != nil {
			t.Fatal(err)
		}
		if len(config.Global.Multimedia.ID) != 1 || len(config.Global.Multimedia.ID[0].Media.Source) != 1 {
			t.Fatal("test config not read")
		}
		Config().Global.StreamingRadio.InterruptionMode = "pause"
		internetRadioQuickToggle(nil)
		time.Sleep(200 * time.Millisecond)
		go new(Talkkonnect).playMultimediaLocal(config, 0)
		time.Sleep(400 * time.Millisecond)
		if ir.ff.playing() {
			t.Errorf("blocking=%v: the radio plays over the announcement", blocking)
		}
		time.Sleep(700 * time.Millisecond)
		if !ir.ff.playing() {
			t.Errorf("blocking=%v: the radio does not resume", blocking)
		}
	}
}
