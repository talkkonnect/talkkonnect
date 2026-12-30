package talkkonnect

import (
	"fmt"
	"log"

	"github.com/talkkonnect/go-mcp23017"
)

const expanderPins = 16

// expanderChip is what is used of an mcp23017.Device.
type expanderChip interface {
	PinMode(pin uint8, mode mcp23017.PinMode) error
	DigitalWrite(pin uint8, level mcp23017.PinLevel) error
}

// D holds the expanders by the id of their <chip>, which the chipid of a pin refers to.
var D [8]expanderChip

// openExpander is a variable for the tests.
var openExpander = func(bus, device uint8) (expanderChip, error) {
	chip, err := mcp23017.Open(bus, device)
	if err != nil {
		return nil, err
	}
	return chip, nil
}

// expanderDevice turns mcp23017device, either the I2C address 32 to 39 or the number set
// with the address pins A0 to A2, into that number.
func expanderDevice(configured uint8) (uint8, error) {
	switch {
	case configured <= 7:
		return configured, nil
	case configured >= 0x20 && configured <= 0x27:
		return configured - 0x20, nil
	}
	return 0, fmt.Errorf("mcp23017device %d is not an address from 32 to 39 or a number from 0 to 7", configured)
}

// setupGPIOExpanders opens the enabled chips and sets up the pins on them. A chip that
// does not answer costs only the pins on it.
func setupGPIOExpanders() {
	D = [len(D)]expanderChip{}
	expander := Config().Global.Hardware.IO.GPIOExpander
	if expander.Enabled {
		for _, chip := range expander.Chip {
			if !chip.Enabled {
				continue
			}
			if chip.ID < 0 || chip.ID >= len(D) {
				log.Printf("error: GPIO Expander Chip ID %v Is Not From 0 to %v\n", chip.ID, len(D)-1)
				continue
			}
			if D[chip.ID] != nil {
				log.Printf("error: There Is More Than One GPIO Expander With Chip ID %v, Using the First\n", chip.ID)
				continue
			}
			device, err := expanderDevice(chip.MCP23017Device)
			if err == nil {
				log.Printf("debug: Setting up MCP23017 GPIO Expander %v on I2C Bus %v Device No %v\n", chip.ID, chip.I2Cbus, device)
				D[chip.ID], err = openExpander(chip.I2Cbus, device)
			}
			if err != nil {
				log.Printf("error: Unable To Setup GPIO Expander Chip %v On I2C Bus %v: %v\n", chip.ID, chip.I2Cbus, err)
			}
		}
	}

	for i, pin := range Config().Global.Hardware.IO.Pins.Pin {
		if !pin.Enabled || pin.Type != "mcp23017" {
			continue
		}
		if err := setupExpanderPin(pin.ID, pin.PinNo, pin.Direction == "output", pin.Inverted); err != nil {
			log.Printf("error: Disabling Pin %v at pin %v of GPIO Expander %v: %v\n", pin.Name, pin.PinNo, pin.ID, err)
			changeConfig(func(config *ConfigStruct) { config.Global.Hardware.IO.Pins.Pin[i].Enabled = false })
		}
	}
}

func setupExpanderPin(chip int, pin uint, output, inverted bool) error {
	if chip < 0 || chip >= len(D) || D[chip] == nil {
		return fmt.Errorf("no expander with chip id %d is set up", chip)
	}
	if pin >= expanderPins {
		return fmt.Errorf("an expander has the pins 0 to %d", expanderPins-1)
	}
	if !output {
		return D[chip].PinMode(uint8(pin), mcp23017.INPUT)
	}
	// off first, or a relay could switch on for a moment when the pin becomes an output
	if err := writeOutput("mcp23017", chip, pin, inverted, false); err != nil {
		return err
	}
	return D[chip].PinMode(uint8(pin), mcp23017.OUTPUT)
}
