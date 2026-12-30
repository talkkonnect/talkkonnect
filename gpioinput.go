package talkkonnect

import (
	"errors"
	"log"
	"sync"
	"time"

	"github.com/warthog618/go-gpiocdev"
)

const (
	// An input has to stay the same for inputSettleReads reads, inputSettleStep apart. This
	// keeps the bounce of a contact, and what a long wire picks up, from transmitting.
	inputSettleStep  = 5 * time.Millisecond
	inputSettleReads = 4
	inputSettleLimit = 40 // reads, of an input that does not come to rest

	inputCheckInterval = time.Second           // in case a change was missed
	inputPollInterval  = 40 * time.Millisecond // of a line that does not report changes
	inputErrorPause    = 150 * time.Millisecond

	rotaryPollInterval = 2 * time.Millisecond
	rotaryWaitingSteps = 8 // more are dropped, so that nothing goes on long after the knob stopped
)

// tkInputLine is a push button or switch on a GPIO line, 0 when closed.
type tkInputLine struct {
	value   func() (int, error)
	changed chan struct{} // nil when the line cannot report changes
	last    uint          // what Next returned, it belongs to the goroutine that calls Next
}

func newInputLine(value func() (int, error), changed chan struct{}) *tkInputLine {
	if changed != nil {
		changed <- struct{}{} // the first Next returns the present level
	}
	return &tkInputLine{value: value, changed: changed, last: 1}
}

func (t *tkInputLine) Read() (uint, error) {
	if t == nil || t.value == nil {
		return 0, errors.New("gpio: nil input line")
	}
	v, err := t.value()
	if err != nil {
		return 0, err
	}
	return uint(v), nil
}

// Next waits for the input to change and returns its level. It also returns when nothing has
// changed, after a second at the latest.
func (t *tkInputLine) Next() (uint, error) {
	if t != nil && t.changed != nil {
		select {
		case <-t.changed:
		case <-time.After(inputCheckInterval):
		}
	} else {
		time.Sleep(inputPollInterval)
	}

	level, err := t.Read()
	for reads, same := 1, 1; err == nil && level != t.last && same < inputSettleReads; reads++ {
		if reads > inputSettleLimit {
			return t.last, nil
		}
		time.Sleep(inputSettleStep)
		before := level
		if level, err = t.Read(); level == before {
			same++
		} else {
			same = 1
		}
	}
	if err != nil {
		time.Sleep(inputErrorPause)
		return 0, err
	}
	t.last = level
	return level, nil
}

// requestInputs asks for lines with a pull-up that report their changes to handler. A board
// may be able to do neither: reports tells if it does the latter.
func requestInputs(pins []int, consumer string, handler gpiocdev.EventHandler) (lines *gpiocdev.Lines, reports bool, err error) {
	if gpiMainChip == "" {
		return nil, false, errors.New("no GPIO chip")
	}
	request := func(options ...gpiocdev.LineReqOption) error {
		lines, err = gpiocdev.RequestLines(gpiMainChip, pins, append(options, gpiocdev.AsInput, gpiocdev.WithConsumer(consumer))...)
		return err
	}
	if request(gpiocdev.WithPullUp, gpiocdev.WithBothEdges, gpiocdev.WithEventHandler(handler)) == nil {
		return lines, true, nil
	}
	if request(gpiocdev.WithPullUp) == nil {
		log.Printf("warn: GPIO %s offset %v does not report changes, polling it\n", consumer, pins)
		return lines, false, nil
	}
	noPullUp := err
	if request(gpiocdev.WithBothEdges, gpiocdev.WithEventHandler(handler)) == nil {
		reports = true
	} else if request() != nil {
		return nil, false, err
	}
	log.Printf("warn: GPIO %s offset %v pull-up not applied (%v); continuing without bias\n", consumer, pins, noPullUp)
	return lines, reports, nil
}

func newPullupInput(pin uint, consumer string) *tkInputLine {
	changed := make(chan struct{}, 2)
	lines, reports, err := requestInputs([]int{int(pin)}, consumer, func(gpiocdev.LineEvent) {
		select {
		case changed <- struct{}{}:
		default: // Next has not seen the one before yet, and reads the level after that
		}
	})
	if err != nil {
		log.Printf("error: GPIO %s line offset %d: %v", consumer, pin, err)
		return nil
	}
	value := func() (int, error) {
		levels := []int{0}
		err := lines.Values(levels)
		return levels[0], err
	}
	if !reports {
		changed = nil
	}
	return newInputLine(value, changed)
}

// The functions of the rotary encoder that are enabled, and which of them it has now. The
// knob and its push button use them at the same time.
var (
	rotaryFunctionsMu sync.Mutex
	rotaryFunctions   []string
	rotarySelected    int // index in rotaryFunctions
)

func startRotaryFunctions() {
	rotaryFunctionsMu.Lock()
	rotaryFunctions, rotarySelected = nil, 0
	for _, control := range Config().Global.Hardware.IO.RotaryEncoder.Control {
		if control.Enabled {
			rotaryFunctions = append(rotaryFunctions, control.Function)
		}
	}
	rotaryFunctionsMu.Unlock()
	log.Printf("info: Current Rotary Function %v\n", currentRotaryFunction())
}

// currentRotaryFunction is what turning the knob does, "undefined" when nothing is enabled.
func currentRotaryFunction() string {
	rotaryFunctionsMu.Lock()
	defer rotaryFunctionsMu.Unlock()
	if len(rotaryFunctions) == 0 {
		return "undefined"
	}
	return rotaryFunctions[rotarySelected]
}

// nextRotaryFunction selects the next one and returns it.
func nextRotaryFunction() string {
	rotaryFunctionsMu.Lock()
	if len(rotaryFunctions) > 0 {
		rotarySelected = (rotarySelected + 1) % len(rotaryFunctions)
	}
	rotaryFunctionsMu.Unlock()
	function := currentRotaryFunction()
	log.Printf("info: Current Rotary Function %v\n", function)
	return function
}

// rotaryDecoder turns the levels of the two contacts of a rotary encoder into steps. A step
// is half a cycle of the contacts. Bounce goes back and forth between two neighbouring
// positions and so never adds up to one.
type rotaryDecoder struct {
	mu       sync.Mutex
	a, b     int
	quarters int // since the last step
	last     int // direction, 1 is clockwise
	steps    chan string
}

// position counts clockwise.
func rotaryPosition(a, b int) int {
	if a == b {
		return 2 * (1 - a) // 11 is 0, 00 is 2
	}
	return 1 + 2*a // 01 is 1, 10 is 3
}

// update takes the levels of now. The caller holds mu.
func (r *rotaryDecoder) update(a, b int) {
	moved := (rotaryPosition(a, b) - rotaryPosition(r.a, r.b)) & 3
	r.a, r.b = a, b
	switch moved {
	case 0:
		return
	case 1:
		r.last = 1
		r.quarters++
	case 2: // one was missed, it is most likely still turning the same way
		r.quarters += 2 * r.last
	case 3:
		r.last = -1
		r.quarters--
	}
	var direction string
	switch { // what is left over counts for the next step
	case r.quarters >= 2:
		direction = "cw"
		r.quarters -= 2
	case r.quarters <= -2:
		direction = "ccw"
		r.quarters += 2
	default:
		return
	}
	select {
	case r.steps <- direction:
	default:
	}
}

// watchRotary returns the steps of the rotary encoder on these pins, "cw" or "ccw".
func watchRotary(pinA, pinB uint) (<-chan string, error) {
	r := &rotaryDecoder{steps: make(chan string, rotaryWaitingSteps)}
	r.mu.Lock() // changes wait until the levels at start are known
	defer r.mu.Unlock()

	// Both in one request, which keeps their changes in order.
	lines, reports, err := requestInputs([]int{int(pinA), int(pinB)}, "talkkonnect:rotary", func(event gpiocdev.LineEvent) {
		level := 0
		if event.Type == gpiocdev.LineEventRisingEdge {
			level = 1
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if event.Offset == int(pinA) {
			r.update(level, r.b)
		} else {
			r.update(r.a, level)
		}
	})
	if err != nil {
		return nil, err
	}
	levels := []int{1, 1}
	if err := lines.Values(levels); err != nil {
		return nil, err
	}
	r.a, r.b = levels[0], levels[1]
	if !reports {
		SafeGo(func() {
			for {
				time.Sleep(rotaryPollInterval)
				levels := []int{0, 0}
				if lines.Values(levels) == nil {
					r.mu.Lock()
					r.update(levels[0], levels[1])
					r.mu.Unlock()
				}
			}
		})
	}
	return r.steps, nil
}
