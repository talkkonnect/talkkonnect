package talkkonnect

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"strings"
	"testing"
)

const relayTestDoc = `<document><accounts><account name="a" default="true"><serverandport>h:1</serverandport></account></accounts><global>
<software><remotecontrol><mqtt enabled="false"><commands><command action="relay" enabled="true"/></commands></mqtt></remotecontrol></software>
<hardware targetboard="rpi"><io><pulse leadingmsecs="1" pulsemsecs="1" trailingmsecs="1"/><pins>
<pin direction="output" device="led/relay" name="relay0" pinno="5" type="gpio" chipid="0" inverted="false" enabled="true"/>
<pin direction="output" device="led/relay" name="relay1" pinno="6" type="gpio" chipid="0" inverted="true" enabled="true"/>
<pin direction="output" device="led/relay" name="relay2" pinno="7" type="mcp23017" chipid="1" inverted="true" enabled="true"/>
</pins></io></hardware></global></document>`

// relayTest records what is written to the pins instead of writing it.
func relayTest(t *testing.T) (written func() string) {
	savedConfig := saveConfig()
	savedChip, savedWrite := gpiMainChip, writeOutput
	startHardwareEventLoop()
	var writes []string
	useConfig(t, relayTestDoc)
	gpiMainChip = "test"
	writeOutput = func(pinType string, chip int, pin uint, inverted, on bool) error {
		writes = append(writes, fmt.Sprintf("%s%d=%v", pinType, pin, on))
		return nil
	}
	written = func() string {
		hwSyncGPIOOutAll("nothing", "off") // waits for what is queued
		got := strings.Join(writes, " ")
		writes = nil
		return got
	}
	t.Cleanup(func() {
		written()
		setConfig(savedConfig)
		gpiMainChip, writeOutput = savedChip, savedWrite
	})
	return written
}

func TestMQTTRelay(t *testing.T) {
	written := relayTest(t)
	CheckConfigSanity() // disabled relay1 and relay2 once

	for payload, want := range map[string]string{
		"relay 0 on":    "gpio5=true",
		"relay 1 on":    "gpio6=true",
		"relay 1 off":   "gpio6=false",
		"RELAY 1 Pulse": "gpio6=false gpio6=true gpio6=false",
		"relay 2 pulse": "mcp230177=false mcp230177=true mcp230177=false",
		"relay 3 on":    "",
		"relay 1 open":  "",
		"relay 1":       "",
	} {
		var logged bytes.Buffer
		log.SetOutput(&logged)
		(&Talkkonnect{}).onMessageReceived(nil, mqttTestMessage{payload})
		log.SetOutput(os.Stderr)
		if got := written(); got != want {
			t.Errorf("%q wrote %q, want %q", payload, got, want)
		}
		if failed := strings.Contains(logged.String(), "Failed"); failed != (want == "") {
			t.Errorf("%q: reported as failed = %v", payload, failed)
		}
	}

	Config().Global.Hardware.IO.Pins.Pin[1].Enabled = false
	if err := relay("1", "on"); err == nil || written() != "" {
		t.Errorf("a disabled pin was switched, error %v", err)
	}
}

// What the pins do is what matters for a door: off has to be the same level whether it
// comes from off, from the end of a pulse or from losing the connection.
func TestOutputsAreSwitchedOffAlike(t *testing.T) {
	written := relayTest(t)
	for _, name := range []string{"relay0", "relay1", "relay2"} {
		GPIOOutPin(name, "off")
	}
	off := written()
	GPIOOutAll("led/relay", "off")
	if got := written(); got != off {
		t.Errorf("all off wrote %q, off wrote %q", got, off)
	}
}

func TestWriteOutputWithoutExpander(t *testing.T) {
	for _, chip := range []int{0, 8, -1} {
		if err := writeOutput("mcp23017", chip, 1, false, true); err == nil {
			t.Errorf("chip %d: no error although it is not set up", chip)
		}
	}
}
