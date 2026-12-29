package talkkonnect

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func trackingTest(t *testing.T) {
	reset := func() {
		trackingPaused.Store(false)
		select {
		case <-trackingResumed:
		default:
		}
	}
	reset()
	t.Cleanup(reset)
}

func TestTrackingInput(t *testing.T) {
	restoreConfig(t)
	trackingTest(t)
	for i, test := range []struct {
		state            uint
		pushbutton, want bool
	}{
		{1, false, false}, {0, false, true}, {0, false, true}, {1, false, false}, // the switch decides
		{0, true, true}, {1, true, true}, {0, true, false}, {1, true, false}, {0, true, true}, // every press changes over
	} {
		trackingInput(test.state, test.pushbutton)
		if got := !trackingPaused.Load(); got != test.want {
			t.Errorf("step %d: tracking = %v, want %v", i, got, test.want)
		}
	}
}

// Paused, nothing is read. Resumed, a position comes at once and not an interval later.
func TestTrackingPausesAndResumes(t *testing.T) {
	traccarTest(t, "osmand", "127.0.0.1:1")
	trackingTest(t)
	receiver, port := testSerialPort(t)
	Config.Global.Hardware.GPS.Port = port
	sendBursts(t, receiver)
	positions := subscribeGPS()
	run := func(interval time.Duration) (stop func()) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); trackPosition(ctx, interval) }()
		return func() { cancel(); <-done }
	}

	setTracking(false)
	stop := run(50 * time.Millisecond)
	select {
	case <-positions:
		t.Error("read a position while paused")
	case <-time.After(1500 * time.Millisecond):
	}
	stop()

	stop = run(time.Hour)
	defer stop()
	time.Sleep(100 * time.Millisecond)
	setTracking(true)
	select {
	case <-positions:
	case <-time.After(6 * time.Second):
		t.Error("no position after resuming")
	}
}

func TestTrackingButtonWarning(t *testing.T) {
	pin := `<io><pins><pin direction="input" device="toggleswitch" name="tracking" pinno="13" type="gpio" enabled="true"/></pins></io>`
	gps := `<gps enabled="true"><port>/dev/null</port><baud>9600</baud><databits>8</databits><stopbits>1</stopbits></gps>`
	for hardware, want := range map[string]bool{
		pin: true,
		pin + gps + `<traccar enabled="true"><track>true</track></traccar>`:                                          true,
		pin + gps + `<traccar enabled="true"><track>true</track><trackintervalsecs>60</trackintervalsecs></traccar>`: false,
		strings.Replace(pin, `enabled="true"`, `enabled="false"`, 1):                                                 false,
	} {
		restoreConfig(t)
		Config = vtParse(t, `<document><global><hardware targetboard="rpi">`+hardware+`</hardware></global><accounts><account name="a" default="true"/></accounts></document>`)
		if got := strings.Contains(logged(t, func() { CheckConfigSanity(false) }), "The tracking Button Needs"); got != want {
			t.Errorf("warned = %v, want %v for %s", got, want, hardware)
		}
	}
}

func logged(t *testing.T, f func()) string {
	var output bytes.Buffer
	saved := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(saved)
	f()
	return output.String()
}

func TestTokensEnabled(t *testing.T) {
	accountTest(t)
	savedTokens := Tokens
	t.Cleanup(func() { Tokens = savedTokens })
	file := filepath.Join(t.TempDir(), "talkkonnect.xml")
	doc := `<document><accounts>
		<account name="off" default="true"><tokens enabled="false"><token>a</token></tokens></account>
		<account name="on" default="true"><tokens enabled="true"><token>b</token></tokens></account>
		<account name="absent" default="true"><tokens><token>c</token></tokens></account>
	</accounts></document>`
	if err := os.WriteFile(file, []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	if err := readxmlconfig(file, false); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tokens := range Tokens {
		got = append(got, strings.Join(tokens, ","))
	}
	if strings.Join(got, "|") != "|b|c" {
		t.Errorf("tokens = %q", got)
	}
}

func TestPanicTimeoutIsPrinted(t *testing.T) {
	restoreConfig(t)
	Config.Global.Software.PrintVariables.PrintPanic = true
	Config.Global.Hardware.PanicFunction.TxLockTimeOutSecs = 47
	output := logged(t, printxmlconfig)
	if !strings.Contains(output, "Panic TX Lock Timeout Secs      47") {
		t.Error("the timeout is not in the printed config")
	}
}
