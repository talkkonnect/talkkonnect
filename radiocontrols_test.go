package talkkonnect

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// setRadioStations puts name, address pairs into the config, the way a reload does.
func setRadioStations(pairs ...string) {
	stations := &Config().Global.StreamingRadio.Stations.Station
	*stations = nil
	for i := 0; i < len(pairs); i += 2 {
		*stations = append(*stations, struct {
			Name    string `xml:"Name"`
			URL     string `xml:"URL"`
			Volume  int    `xml:"Volume"`
			Backend string `xml:"Backend"`
		}{Name: pairs[i], URL: pairs[i+1], Backend: "http"})
	}
}

func TestInternetRadioRemembersStation(t *testing.T) {
	irTestSetup(t, irQuittingPlayer)
	internetRadioQuickToggle(nil)
	internetRadioNextStation(nil)
	internetRadioQuickToggle(nil)
	if st := InternetRadioStatusSnapshot(); st.Status != "off" || st.StationName != "two" {
		t.Errorf("switched off: %+v", st)
	}
	internetRadioQuickToggle(nil)
	time.Sleep(300 * time.Millisecond)
	if st := InternetRadioStatusSnapshot(); !st.Playing || st.StationName != "two" {
		t.Errorf("switched on again: %+v", st)
	}
}

func TestInternetRadioReload(t *testing.T) {
	for name, test := range map[string]struct {
		stations []string
		volume   int
		station  string
		restarts bool
	}{
		"nothing changed": {[]string{"one", "http://one", "two", "http://two"}, 50, "two", false},
		"reordered":       {[]string{"two", "http://two", "one", "http://one"}, 50, "two", false},
		"renamed":         {[]string{"one", "http://one", "new", "http://two"}, 50, "new", false},
		"new address":     {[]string{"zero", "http://zero", "one", "http://one", "two", "http://new"}, 50, "two", true},
		"removed":         {[]string{"one", "http://one"}, 50, "one", true},
		"master volume":   {[]string{"one", "http://one", "two", "http://two"}, 60, "two", true},
	} {
		t.Run(name, func(t *testing.T) {
			count := irTestSetup(t, irQuittingPlayer)
			internetRadioNextStation(nil)
			internetRadioQuickToggle(nil)
			time.Sleep(100 * time.Millisecond)
			setRadioStations(test.stations...)
			Config().Global.StreamingRadio.MasterVolume = test.volume
			internetRadioConfigureFromXML()
			time.Sleep(400 * time.Millisecond)
			want := 1
			if test.restarts {
				want = 2
			}
			if alive, started := count(); alive != 1 || started != want {
				t.Errorf("players alive=%d started=%d, want 1 and %d", alive, started, want)
			}
			if st := InternetRadioStatusSnapshot(); !st.Playing || st.StationName != test.station {
				t.Errorf("want %q: %+v", test.station, st)
			}
		})
	}
}

func TestInternetRadioReloadLeavesItOffOrPaused(t *testing.T) {
	count := irTestSetup(t, irQuittingPlayer)
	Config().Global.StreamingRadio.InterruptionMode = "pause"
	setRadioStations("one", "http://new")
	internetRadioConfigureFromXML()
	if ir.ff.playing() {
		t.Error("a reload switches the radio on")
	}
	internetRadioQuickToggle(nil)
	time.Sleep(100 * time.Millisecond)
	internetRadioNotifyVoiceOrTX()
	setRadioStations("one", "http://newer")
	internetRadioConfigureFromXML()
	time.Sleep(300 * time.Millisecond)
	if alive, started := count(); alive != 0 || started != 1 {
		t.Errorf("while paused: players alive=%d started=%d, want 0 and 1", alive, started)
	}
}

func TestInternetRadioVolume(t *testing.T) {
	for _, master := range []int{20, 50, 100} {
		irTestSetup(t, irQuittingPlayer)
		Config().Global.StreamingRadio.MasterVolume = master
		ir.gainTrim = 1
		t.Cleanup(func() { ir.gainTrim = 1 })
		if got := InternetRadioStatusSnapshot().Volume; got != master {
			t.Errorf("MasterVolume %d shows as %d", master, got)
		}
		highest := min(200, 4*master)
		for i := 0; InternetRadioStatusSnapshot().Volume < highest; i++ {
			before, gain := InternetRadioStatusSnapshot().Volume, ir.computeGainLocked(false)
			internetRadioVolUp()
			if after := InternetRadioStatusSnapshot().Volume; after <= before || ir.computeGainLocked(false) <= gain || i > 20 {
				t.Fatalf("MasterVolume %d: step from %d to %d changes nothing", master, before, after)
			}
		}
		for i := 0; i < 5; i++ { // at the limit
			internetRadioVolUp()
		}
		internetRadioVolDown()
		if after := InternetRadioStatusSnapshot().Volume; after >= highest {
			t.Errorf("MasterVolume %d: the first step down from the limit does nothing", master)
		}
	}
}

func TestInternetRadioVolumeLimitDoesNotRestart(t *testing.T) {
	count := irTestSetup(t, irQuittingPlayer)
	ir.gainTrim = 4
	t.Cleanup(func() { ir.gainTrim = 1 })
	internetRadioQuickToggle(nil)
	time.Sleep(100 * time.Millisecond)
	internetRadioVolUp()
	time.Sleep(300 * time.Millisecond)
	if _, started := count(); started != 1 {
		t.Errorf("players started = %d, want 1", started)
	}
}

func TestInternetRadioShortName(t *testing.T) {
	for name, want := range map[string]string{
		"WBEZ 91.5":             "WBEZ 91.5",
		"exactly twenty chars":  "exactly twenty chars",
		"one more than twenty.": "one more than twe...",
		"Radio Österreich é":    "Radio Österreich é",
		"สถานีวิทยุ":            "สถานีวิทยุ",
		"สถานีวิทยุกระจายเสียงแห่ง": string([]rune("สถานีวิทยุกระจายเสียงแห่ง")[:17]) + "...",
	} {
		if got := irShortName(name); got != want {
			t.Errorf("%q becomes %q, want %q", name, got, want)
		}
	}
}

// ffmpeg cannot open the playlists that some stations link to.
func TestInternetRadioDefaultStationsAreStreams(t *testing.T) {
	if slices.ContainsFunc(irDefaultStations(), func(st irStation) bool { return len(st.url) < 4 || st.url[len(st.url)-4:] == ".pls" }) {
		t.Error("a built-in station is a playlist")
	}
}

func TestRadioButtonWorksWhileDisconnected(t *testing.T) {
	saved := IsConnected.Load()
	IsConnected.Store(false)
	defer IsConnected.Store(saved)
	input, line := newFakeInput()
	used, pressed := true, make(chan struct{}, 9)
	go radioButtonLoop(&used, line, func() { pressed <- struct{}{} }) // runs until the tests end
	time.Sleep(50 * time.Millisecond)
	if len(pressed) != 0 {
		t.Fatal("pressed at start")
	}
	for i := 0; i < 2; i++ {
		input.set(0)
		time.Sleep(250 * time.Millisecond)
		input.set(1)
		time.Sleep(50 * time.Millisecond)
	}
	if len(pressed) != 2 {
		t.Errorf("pressed %d times, want 2", len(pressed))
	}
}

func TestSetRadioVolumeOverHTTP(t *testing.T) {
	restoreConfig(t)
	useConfig(t, `<document type="talkkonnect/xml"><global><software><remotecontrol><http enabled="true">
		<command action="setradiovolume" funcparamname="value" message="Volume" enabled="true"/></http></remotecontrol></software></global></document>`)
	b := &Talkkonnect{}
	if rec := callHTTPAPI(b, "setradiovolume&volume=60"); rec.Code != 409 || !strings.Contains(rec.Body.String(), "disabled") {
		t.Errorf("without a radio: %d %q", rec.Code, rec.Body)
	}
	irTestSetup(t, irQuittingPlayer)
	ir.gainTrim = 1
	t.Cleanup(func() { ir.gainTrim = 1 })
	if st := InternetRadioStatusSnapshot(); st.VolumeMin != 10 || st.VolumeMax != 200 {
		t.Errorf("range: %+v", st)
	}
	for volume, want := range map[int]int{10: 200, 63: 200, 150: 200, 200: 200, 9: 409, 201: 409} {
		before := InternetRadioStatusSnapshot().Volume
		rec := callHTTPAPI(b, fmt.Sprintf("setradiovolume&volume=%d", volume))
		now := InternetRadioStatusSnapshot().Volume
		if rec.Code != want || (want == 200 && now != volume) || (want != 200 && now != before) {
			t.Errorf("%d: %d %q, now %d", volume, rec.Code, rec.Body, now)
		}
	}
	if rec := callHTTPAPI(b, "setradiovolume"); rec.Code != 400 {
		t.Errorf("without a volume: %d", rec.Code)
	}
}
