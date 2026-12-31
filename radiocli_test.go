package talkkonnect

import (
	"strings"
	"testing"
	"time"
)

func TestMatchStation(t *testing.T) {
	stations := []irStation{{name: "News Radio"}, {name: "Comedy"}, {name: "BBC News"}, {name: "BBC World"}, {name: "BBC"}, {name: "80s Hits"}}
	for wanted, want := range map[string]int{
		"2": 1, "news": 0, "BBC news": 2, "bbc": 4, "world": 3, "COMEDY": 1, "80": 5,
		"0": 5, "7": -1, "bb": -1, "jazz": -1, "": -1,
	} {
		got, err := irMatchStation(stations, wanted)
		if err != nil {
			got = -1
		}
		if got != want {
			t.Errorf("%q: got %d (%v), want %d", wanted, got, err, want)
		}
	}
}

func TestRadioCLI(t *testing.T) {
	count := irTestSetup(t, irQuittingPlayer)
	b := &Talkkonnect{}
	run := func(line, want string) {
		t.Helper()
		var out strings.Builder
		b.bottomCLIHandleRadioLine(&out, line)
		if !strings.Contains(out.String(), want) {
			t.Errorf("%s: %q does not contain %q", line, out.String(), want)
		}
	}
	players := func(wantAlive, wantStarted int) {
		t.Helper()
		time.Sleep(400 * time.Millisecond)
		if alive, started := count(); alive != wantAlive || started != wantStarted {
			t.Errorf("players alive=%d started=%d, want %d and %d", alive, started, wantAlive, wantStarted)
		}
	}
	run("radio", "*  1  one\n   2  two\nRadio: OFF")
	run("radio next", `OFF - station 2/2 "two"`)
	run("radio prev", `OFF - station 1/2 "one"`)
	players(0, 0)
	run("radio 2", `station 2/2 "two"`)
	players(1, 1)
	run("radio two", `PLAYING - station 2/2 "two"`) // it already plays
	run("radio on", "PLAYING")
	players(1, 1)
	run("radio On", "PLAYING")
	run(`radio "ONE"`, `station 1/2 "one"`)
	players(1, 2)
	run("radio jazz", "no station")
	run("radio 3", "no station 3")
	run("radio off", "OFF")
	run("radio off", "OFF")
	players(0, 2)
	run("radio help", "Usage")
	Config().Global.StreamingRadio.Enabled = false
	run("radio 1", "disabled")
}

// A station chosen while somebody speaks plays when they are done.
func TestRadioCLIWhileInterrupted(t *testing.T) {
	count := irTestSetup(t, irQuittingPlayer)
	Config().Global.StreamingRadio.InterruptionMode = "pause"
	internetRadioQuickToggle(nil)
	time.Sleep(200 * time.Millisecond)
	ir.mu.Lock()
	ir.applyInterruptLocked()
	ir.mu.Unlock()
	if err := internetRadioPlayStation(nil, "two"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if alive, _ := count(); alive != 0 {
		t.Error("plays while interrupted")
	}
	if st := InternetRadioStatusSnapshot(); st.Status != "paused" || st.StationName != "two" {
		t.Errorf("%+v", st)
	}
	ir.mu.Lock()
	ir.tryAutoResumeLocked()
	ir.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	if st := InternetRadioStatusSnapshot(); !st.Playing || st.StationName != "two" {
		t.Errorf("after it: %+v", st)
	}
}

// Typed at the console: the command is found, and Tab completes a name with a space.
func TestRadioCLITyped(t *testing.T) {
	irTestSetup(t, irQuittingPlayer)
	useHistory(t)
	ir.mu.Lock()
	ir.stations[1].name = "News Radio"
	ir.mu.Unlock()
	c, out := testConsole("radio ne\tw\t\r")
	line, err := c.readLine("", true)
	if err != nil {
		t.Fatal(err)
	}
	(&Talkkonnect{}).cliRun(c, line)
	if !strings.Contains(out.String(), `station 2/2 "News Radio"`) {
		t.Errorf("typed %q: %s", line, out)
	}
}

func TestRadioCLIVolume(t *testing.T) {
	count := irTestSetup(t, irQuittingPlayer)
	ir.mu.Lock()
	saved := ir.gainTrim
	ir.gainTrim = 1
	ir.mu.Unlock()
	t.Cleanup(func() {
		ir.mu.Lock()
		ir.gainTrim = saved
		ir.mu.Unlock()
	})
	internetRadioQuickToggle(nil)
	time.Sleep(200 * time.Millisecond)
	for _, tc := range []struct {
		line, want string
		volume     int
	}{
		{"radio volume", "Radio volume 50%, it can be 10 to 200.", 50},
		{"radio volume 70", "at volume 70%", 70},
		{"radio vol 70%", "at volume 70%", 70}, // no restart for nothing
		{"radio volume up", "at volume 78%", 78},
		{"radio VOLUME Down", "at volume 70%", 70},
		{"radio volume 200", "at volume 200%", 200},
		{"radio volume 10", "at volume 10%", 10},
		{"radio volume 9", "10 to 200", 10},
		{"radio volume 201", "10 to 200", 10},
		{"radio volume +20", "Unknown volume", 10},
		{"radio volume loud", "Unknown volume", 10},
	} {
		var out strings.Builder
		(&Talkkonnect{}).bottomCLIHandleRadioLine(&out, tc.line)
		if !strings.Contains(out.String(), tc.want) {
			t.Errorf("%s: %q does not contain %q", tc.line, out.String(), tc.want)
		}
		if got := InternetRadioStatusSnapshot().Volume; got != tc.volume {
			t.Errorf("%s: volume %d, want %d", tc.line, got, tc.volume)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if alive, started := count(); alive != 1 || started != 6 {
		t.Errorf("players alive=%d started=%d, want 1 and 6", alive, started)
	}
}

// Every volume in the range can be set exactly, whatever MasterVolume is.
func TestRadioVolumeRange(t *testing.T) {
	irTestSetup(t, irQuittingPlayer)
	ir.mu.Lock()
	saved := ir.gainTrim
	ir.mu.Unlock()
	t.Cleanup(func() {
		ir.mu.Lock()
		ir.gainTrim = saved
		ir.mu.Unlock()
	})
	for master := 1; master <= 100; master++ {
		Config().Global.StreamingRadio.MasterVolume = master
		lowest, highest := irVolumeRange()
		for percent := lowest; percent <= highest; percent++ {
			if err := internetRadioSetVolume(percent); err != nil || InternetRadioStatusSnapshot().Volume != percent {
				t.Fatalf("master %d: set %d, got %d, %v", master, percent, InternetRadioStatusSnapshot().Volume, err)
			}
		}
	}
}
