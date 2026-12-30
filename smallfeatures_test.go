package talkkonnect

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

func restoreConfig(t *testing.T) {
	saved := saveConfig()
	t.Cleanup(func() { setConfig(saved) })
	setConfig(&ConfigStruct{})
}

// Every button and output gpio.go looks for has to get past the config check.
func TestPinNamesInTheCodeAreAccepted(t *testing.T) {
	source, err := os.ReadFile("gpio.go")
	if err != nil {
		t.Fatal(err)
	}
	names := regexp.MustCompile(`io\.Name == "([^"]+)"`).FindAllSubmatch(source, -1)
	if len(names) < 30 {
		t.Fatalf("found only %v names", len(names))
	}
	for _, name := range names {
		if !gpioPinNames[string(name[1])] {
			t.Errorf("a pin named %q is rejected", name[1])
		}
	}
}

func TestInputPinsStayEnabled(t *testing.T) {
	restoreConfig(t)
	doc := `<document><global><hardware targetboard="rpi"><io><pins>
		<pin direction="input" device="pushbutton" name="mqtt0" pinno="5" type="gpio" enabled="true"/>
		<pin direction="input" device="pushbutton" name="internetradiotoggle" pinno="6" type="gpio" enabled="true"/>
		<pin direction="input" device="pushbutton" name="nonsense" pinno="7" type="gpio" enabled="true"/>
	</pins></io></hardware></global><accounts><account name="a" default="true"/></accounts></document>`
	if err := xml.Unmarshal([]byte(doc), Config()); err != nil {
		t.Fatal(err)
	}
	CheckConfigSanity()
	for i, want := range []bool{true, true, false} {
		if pin := Config().Global.Hardware.IO.Pins.Pin[i]; pin.Enabled != want {
			t.Errorf("%v enabled = %v, want %v", pin.Name, pin.Enabled, want)
		}
	}
}

func TestMQTTPublishWithoutMQTT(t *testing.T) {
	saved := MQTTClient.Load()
	defer func() { MQTTClient.Store(saved) }()
	MQTTClient.Store(nil)
	MQTTPublish("on")
}

func TestBacklightTimerNeedsOneDisplay(t *testing.T) {
	for _, test := range []struct{ lcd, oled, want bool }{{true, false, true}, {false, true, true}, {true, true, true}, {false, false, false}} {
		restoreConfig(t)
		if err := xml.Unmarshal([]byte(accountTestDoc), Config()); err != nil {
			t.Fatal(err)
		}
		hardware := &Config().Global.Hardware
		hardware.TargetBoard = "rpi"
		hardware.LCD.Enabled, hardware.LCD.InterfaceType, hardware.LCD.I2CAddress = test.lcd, "i2c", 63
		hardware.OLED.Enabled = test.oled
		hardware.LCD.BacklightTimerEnabled, hardware.LCD.BackLightTimeoutSecs = true, 30
		CheckConfigSanity()
		if got := Config().Global.Hardware.LCD.BacklightTimerEnabled; got != test.want {
			t.Errorf("lcd %v oled %v: timer enabled = %v", test.lcd, test.oled, got)
		}
	}
}

func TestBacklightWithoutTimeout(t *testing.T) {
	saved := LCDBackLightTimeout
	defer func() { LCDBackLightTimeout = saved }()
	LCDBackLightTimeout = 0
	resetBackLightTime()
}

func TestTTSDelay(t *testing.T) {
	for _, test := range []struct {
		value   time.Duration
		enabled bool
		want    time.Duration
	}{{2, true, 2 * time.Second}, {2, false, 0}, {0, true, 0}, {60, true, time.Minute}, {500, true, 0}, {-1, true, 0}} {
		if got := ttsDelay(test.value, test.enabled); got != test.want {
			t.Errorf("ttsDelay(%d, %v) = %v, want %v", test.value, test.enabled, got, test.want)
		}
	}
}

func TestDownloadSpeech(t *testing.T) {
	savedURL := ttsURL
	defer func() { ttsURL = savedURL }()
	const mp3 = "\xff\xf3\x44speech"
	requests := 0
	answer := func(w http.ResponseWriter) { w.Write([]byte(mp3)) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Query().Get("q") != "a & b" || r.URL.Query().Get("tl") != "en" {
			t.Errorf("asked for %v", r.URL)
		}
		answer(w)
	}))
	defer server.Close()
	ttsURL = server.URL
	file := filepath.Join(t.TempDir(), "speech.mp3")

	good := answer
	for name, bad := range map[string]func(http.ResponseWriter){
		"error status": func(w http.ResponseWriter) { w.WriteHeader(429); w.Write([]byte(mp3)) },
		"web page":     func(w http.ResponseWriter) { w.Write([]byte("<html>sorry</html>")) },
		"empty":        func(w http.ResponseWriter) {},
		"cut off":      func(w http.ResponseWriter) { w.Header().Set("Content-Length", "5000"); w.Write([]byte(mp3)) },
	} {
		answer = bad
		if downloadSpeech(file, "a & b", "en") == nil {
			t.Errorf("%v: no error", name)
		}
		if FileExists(file) {
			t.Fatalf("%v: saved", name)
		}
	}

	// What an earlier version saved is replaced, a good file is reused.
	os.WriteFile(file, []byte("<html>sorry</html>"), 0600)
	answer, requests = good, 0
	for i := 0; i < 2; i++ {
		if err := downloadSpeech(file, "a & b", "en"); err != nil {
			t.Fatal(err)
		}
	}
	if saved, _ := os.ReadFile(file); string(saved) != mp3 || requests != 1 {
		t.Errorf("saved %q after %v requests", saved, requests)
	}
}

func TestProvisioningReturnsTheSavedFile(t *testing.T) {
	want := provisioningTest(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(accountTestDoc)) })
	Config().Global.Software.AutoProvisioning.TkID = "device_1"
	if got, err := autoProvision(); err != nil || got != want {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
}

// A name the program never asks for is ignored without a warning, so check the samples here.
func TestSampleConfigsUseNamesTheProgramKnows(t *testing.T) {
	var source strings.Builder
	files, _ := filepath.Glob("*.go")
	for _, file := range files {
		if !strings.HasSuffix(file, "_test.go") {
			content, _ := os.ReadFile(file)
			source.Write(content)
		}
	}
	known := func(name string) bool { return strings.Contains(source.String(), `"`+name+`"`) }

	samples, _ := filepath.Glob("sample-configs/talkkonnect*")
	if len(samples) < 10 {
		t.Fatalf("found only %v samples", len(samples))
	}
	for _, sample := range samples {
		content, err := os.ReadFile(sample)
		if err != nil {
			t.Fatal(err)
		}
		var config ConfigStruct
		if err := xml.Unmarshal(content, &config); err != nil {
			t.Errorf("%v: %v", sample, err)
			continue
		}
		software := config.Global.Software
		for _, sound := range software.TTS.Sound {
			if !known(sound.Action) {
				t.Errorf("%v: unknown <tts> action %q", sample, sound.Action)
			}
		}
		for _, sound := range software.Sounds.Sound {
			if !known(sound.Event) {
				t.Errorf("%v: unknown <sounds> event %q", sample, sound.Event)
			}
		}
		for _, sound := range software.Sounds.Input.Sound {
			// Pins and commands have names like "volup" too, so those must not count.
			if !strings.Contains(source.String(), `playIOMedia("`+sound.Event+`")`) && !strings.Contains(source.String(), `findInputEventSoundFile("`+sound.Event+`")`) {
				t.Errorf("%v: unknown <input> event %q", sample, sound.Event)
			}
		}
		if display := config.Global.Hardware.IO.Max7219; display.Max7219Cascaded == 0 || display.Brightness == 0 {
			t.Errorf("%v: the <max7219> settings are not read", sample)
		}
		for name, delay := range map[string]time.Duration{"predelay": software.TTSMessages.PreDelay.Value, "postdelay": software.TTSMessages.PostDelay.Value} {
			if delay > maxTTSDelaySecs {
				t.Errorf("%v: %v %d is too long", sample, name, delay)
			}
		}
	}
}

// OnTextMessage runs on the goroutine that reads from the server, so it must not wait.
func TestSpokenMessageDoesNotHoldUpTheConnection(t *testing.T) {
	restoreConfig(t)
	savedURL := ttsURL
	defer func() { ttsURL = savedURL }()
	asked := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.URL.Query().Get("q")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	ttsURL = server.URL
	doc := `<document><global><software>
		<tts enabled="true"><sound action="message" enabled="true"/></tts>
		<ttsmessages enabled="true"><localplay>true</localplay><ttslanguage>en</ttslanguage>
			<ttssounddirectory>` + t.TempDir() + `</ttssounddirectory>
			<predelay value="1" enabled="true"/></ttsmessages>
	</software></global></document>`
	if err := xml.Unmarshal([]byte(doc), Config()); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	(&Talkkonnect{}).OnTextMessage(&gumble.TextMessageEvent{TextMessage: gumble.TextMessage{Message: "hello there"}})
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("the message held up the connection for %v", took)
	}
	select {
	case text := <-asked:
		if waited := time.Since(start); text != "hello there" || waited < time.Second {
			t.Errorf("spoke %q after %v", text, waited)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the message was not spoken")
	}
	ttsMessageMu.Lock() // the speaking goroutine is done with Config
	ttsMessageMu.Unlock()
}
