package talkkonnect

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/talkkonnect/go-mcp23017"
)

type fakeExpander struct {
	name  string
	calls *[]string
}

func (f fakeExpander) PinMode(pin uint8, mode mcp23017.PinMode) error {
	*f.calls = append(*f.calls, fmt.Sprintf("%s.%d:%s", f.name, pin, map[bool]string{true: "output", false: "input"}[mode == mcp23017.OUTPUT]))
	return nil
}

func (f fakeExpander) DigitalWrite(pin uint8, level mcp23017.PinLevel) error {
	*f.calls = append(*f.calls, fmt.Sprintf("%s.%d=%v", f.name, pin, bool(level)))
	return nil
}

// expanderTest sets up the config with these chips and pins. Device 3 does not answer.
func expanderTest(t *testing.T, chips, pins string) (calls *[]string) {
	savedConfig := saveConfig()
	savedChips, savedOpen := D, openExpander
	t.Cleanup(func() {
		setConfig(savedConfig)
		D, openExpander = savedChips, savedOpen
	})
	calls = new([]string)
	openExpander = func(bus, device uint8) (expanderChip, error) {
		if device == 3 {
			return nil, errors.New("remote I/O error")
		}
		return fakeExpander{fmt.Sprintf("dev%d", device), calls}, nil
	}
	useConfig(t, `<document><accounts><account name="a" default="true"><serverandport>h:1</serverandport></account></accounts>
		<global><hardware targetboard="rpi"><io><gpioexpander enabled="true">`+chips+`</gpioexpander><pins>`+pins+`</pins></io></hardware></global></document>`)
	CheckConfigSanity()
	setupGPIOExpanders()
	return calls
}

func enabledPins() string {
	var names []string
	for _, pin := range Config().Global.Hardware.IO.Pins.Pin {
		if pin.Enabled {
			names = append(names, pin.Name)
		}
	}
	return strings.Join(names, " ")
}

func TestExpanderSetup(t *testing.T) {
	// chips in any order and with gaps, fewer than 16 pins, and pins that do not have
	// the number of their place in the list
	calls := expanderTest(t, `
		<chip id="5" i2cbus="1" mcp23017device="33" enabled="true"/>
		<chip id="0" i2cbus="1" mcp23017device="0" enabled="true"/>
		<chip id="1" i2cbus="1" mcp23017device="35" enabled="true"/>
		<chip id="2" i2cbus="1" mcp23017device="99" enabled="true"/>
		<chip id="9" i2cbus="1" mcp23017device="34" enabled="true"/>`, `
		<pin direction="output" device="led/relay" name="online" pinno="5" type="gpio" chipid="0" enabled="true"/>
		<pin direction="output" device="led/relay" name="relay0" pinno="0" type="mcp23017" chipid="0" inverted="true" enabled="true"/>
		<pin direction="output" device="led/relay" name="relay1" pinno="15" type="mcp23017" chipid="5" inverted="false" enabled="true"/>
		<pin direction="output" device="led/relay" name="transmit" pinno="4" type="mcp23017" chipid="1" enabled="true"/>
		<pin direction="output" device="led/relay" name="attention" pinno="4" type="mcp23017" chipid="2" enabled="true"/>
		<pin direction="output" device="led/relay" name="voicetarget" pinno="16" type="mcp23017" chipid="0" enabled="true"/>
		<pin direction="input" device="pushbutton" name="txptt" pinno="7" type="mcp23017" chipid="0" enabled="true"/>`)

	// off is HIGH for an inverted output, as with the off command
	want := "dev0.0=true dev0.0:output dev1.15=false dev1.15:output dev0.7:input"
	if got := strings.Join(*calls, " "); got != want {
		t.Errorf("setup did   %s\nwant        %s", got, want)
	}
	if got := enabledPins(); got != "online relay0 relay1 txptt" {
		t.Errorf("enabled pins = %q, want those that work", got)
	}

	*calls = nil
	execGPIOOutPin("relay1", "on")
	if got := strings.Join(*calls, " "); got != "dev1.15=true" {
		t.Errorf("relay1 on did %q", got)
	}
}

func TestExpanderDevice(t *testing.T) {
	for configured, want := range map[uint8]int{0: 0, 7: 7, 32: 0, 39: 7, 8: -1, 31: -1, 40: -1} {
		device, err := expanderDevice(configured)
		if (err != nil) != (want < 0) || err == nil && int(device) != want {
			t.Errorf("mcp23017device %d = %d, %v, want %d", configured, device, err, want)
		}
	}
}
