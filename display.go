/*
 * talkkonnect headless mumble client/gateway with lcd screen and channel control
 * Copyright (C) 2018-2019, Suvir Kumar <suvir@talkkonnect.com>
 *
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at http://mozilla.org/MPL/2.0/.
 *
 * Software distributed under the License is distributed on an "AS IS" basis,
 * WITHOUT WARRANTY OF ANY KIND, either express or implied. See the License
 * for the specific language governing rights and limitations under the
 * License.
 *
 * talkkonnect is the based on talkiepi and barnard by Daniel Chote and Tim Cooper
 *
 * The Initial Developer of the Original Code is
 * Suvir Kumar <suvir@talkkonnect.com>
 * Portions created by the Initial Developer are Copyright (C) Suvir Kumar. All Rights Reserved.
 *
 * Contributor(s):
 *
 * Suvir Kumar <suvir@talkkonnect.com>
 *
 * My Blog is at www.talkkonnect.com
 * The source code is hosted at github.com/talkkonnect
 *
 * oleddisplay.go modified to work with talkkonnect
 */

package talkkonnect

import (
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	hd44780 "github.com/talkkonnect/go-hd44780"
)

// What is to be drawn on the OLED. That takes about 35 ms for a row, too long for the
// goroutine that receives the voice, which calls oledDisplay for many events.
var (
	oledMu      sync.Mutex // guards the three below
	oledClear   bool
	oledWaiting = make(map[int]string)
	oledStarted bool

	oledDrawMu sync.Mutex // one goroutine at a time draws
)

// oledScreen is a variable for the tests.
var oledScreen = func() oledPanel { return Oled }

// drawOLED draws what is waiting and returns when that is done.
func drawOLED() {
	oledDrawMu.Lock()
	defer oledDrawMu.Unlock()
	oledMu.Lock()
	clear, rows := oledClear, oledWaiting
	oledClear, oledWaiting, oledStarted = false, make(map[int]string), false
	oledMu.Unlock()
	if clear {
		oledShown.draw(oledScreen(), true, 0, "", time.Now())
	}
	for _, row := range slices.Sorted(maps.Keys(rows)) {
		oledShown.draw(oledScreen(), false, row, rows[row], time.Now())
	}
}

// oledDisplay changes a row of the OLED in the background. When a row changes again before
// it was drawn, only its last text is.
func oledDisplay(OledClear bool, OledRow int, OledColumn int, OledOriginalText string) {
	if !OLEDEnabled {
		log.Println("error: OLED Function Called in Error!")
		return
	}

	if OLEDInterfacetype != "i2c" {
		log.Println("error: Only i2c OLED Screens Supported Now!")
		return
	}

	OledText := screenText(OledOriginalText)

	if !OledClear && len(OledText) > 0 && LCDIsDark.Load() {
		Oled.DisplayOn()
	}

	if OledClear {
		log.Println("debug: OLED Clearing Screen")
	}
	oledMu.Lock()
	defer oledMu.Unlock()
	if OledClear {
		oledClear = true
		clear(oledWaiting)
	}
	if !OledClear || OledText != "" {
		oledWaiting[OledRow] = OledText
	}
	if !oledStarted {
		oledStarted = true
		go drawOLED()
	}
}

// An unchanged row is not written again within this time. After it, writing the row again
// repairs a display that was disturbed.
const displayRefreshTime = time.Minute

// oledPanel is a goled.Oled.
type oledPanel interface {
	Clear() error
	SetCursor(row int, column int) error
	Write(message string) (int, error)
}

// oledRows knows what the rows of the OLED show, to write only what changes. The I2C bus
// is slow, a row takes over a hundred transfers.
type oledRows struct {
	panel oledPanel
	rows  map[int]oledRow
}

type oledRow struct {
	text    string
	written time.Time
}

var oledShown oledRows // guarded by oledDrawMu

func (o *oledRows) draw(panel oledPanel, clear bool, row int, text string, now time.Time) {
	if o.panel != panel {
		*o = oledRows{panel: panel, rows: make(map[int]oledRow)}
	}
	columns := int(OLEDDisplayColumns)
	blank := strings.Repeat(" ", columns)
	if clear {
		o.rows = make(map[int]oledRow)
		if err := panel.Clear(); err == nil {
			for i := 0; i < OLEDDisplayRows; i++ {
				o.rows[i] = oledRow{blank, now}
			}
		}
		if text == "" {
			return
		}
	}
	text = (text + blank)[:columns]
	if shown, ok := o.rows[row]; ok && shown.text == text && now.Sub(shown.written) < displayRefreshTime {
		return
	}
	delete(o.rows, row)
	if panel.SetCursor(row, OLEDStartColumn) != nil {
		return
	}
	if _, err := panel.Write(text); err == nil {
		o.rows[row] = oledRow{text, now}
	}
}

var (
	lcdMu     sync.Mutex // guards lcdRows
	lcdRows   = [4]string{"nil", "nil", "nil", "nil"}
	lcdDrawMu sync.Mutex // one goroutine at a time draws
)

// showLCD changes the rows of the LCD in the background, "nil" leaves a row as it is. What
// has not been drawn yet is kept until its turn, so that the display ends up with the text
// of the last call for each row.
func showLCD(rows ...string) {
	lcdMu.Lock()
	for i, row := range rows {
		if row != "nil" {
			lcdRows[i] = screenText(row)
		}
	}
	lcdMu.Unlock()
	go func() {
		lcdDrawMu.Lock()
		defer lcdDrawMu.Unlock()
		wiring := lcdWiring{LCDInterfaceType, LCDI2CAddress, LCDRSPin, LCDEPin, LCDD4Pin, LCDD5Pin, LCDD6Pin, LCDD7Pin}
		lcdShown.draw(wiring, takeLCDRows(), time.Now())
	}()
}

// redrawLCD writes all of the LCD again.
func redrawLCD() {
	lcdDrawMu.Lock()
	lcdShown.close()
	lcdDrawMu.Unlock()
	showLCD()
}

// darkenLCD switches off the light of an i2c LCD. What is shown next switches it on again.
func darkenLCD() {
	lcdDrawMu.Lock()
	defer lcdDrawMu.Unlock()
	if lcdShown.panel != nil {
		lcdShown.panel.ToggleBacklight()
		lcdShown.panel = nil // opening it again lights it
	}
}

type lcdWiring struct {
	interfaceType         string
	i2cAddress            byte
	rs, e, d4, d5, d6, d7 int
}

// lcdPanel is a display of the hd44780 package. It writes only the rows that change, for as
// long as it is open. Opening it resets and clears it.
type lcdPanel interface {
	Open() error
	Display(line int, text string)
	ToggleBacklight()
	Close()
}

// newLCD is a variable for the tests.
var newLCD = func(wiring lcdWiring) lcdPanel {
	switch wiring.interfaceType {
	case "parallel":
		lcd := hd44780.NewGPIO4bit()
		lcd.RSPin, lcd.EPin = wiring.rs, wiring.e
		lcd.D4Pin, lcd.D5Pin, lcd.D6Pin, lcd.D7Pin = wiring.d4, wiring.d5, wiring.d6, wiring.d7
		return lcd
	case "i2c":
		return hd44780.NewI2C4bit(wiring.i2cAddress)
	}
	return nil
}

// lcdState is the LCD and what it shows. The panel is nil when it is closed or dark.
type lcdState struct {
	panel  lcdPanel
	wiring lcdWiring
	opened time.Time
	rows   [4]string
}

var lcdShown lcdState // guarded by lcdDrawMu

// draw changes the rows that are not "nil".
func (l *lcdState) draw(wiring lcdWiring, rows [4]string, now time.Time) {
	news := false
	for i, row := range rows {
		if row != "nil" {
			l.rows[i] = row
			news = true
		}
	}
	if l.panel != nil && l.wiring == wiring && !news {
		return
	}
	// Opening it again now and then repairs a display that was disturbed.
	if l.panel == nil || l.wiring != wiring || now.Sub(l.opened) >= displayRefreshTime {
		l.close()
		panel := newLCD(wiring)
		if panel == nil {
			log.Println("alert: Error LCD Interfacing Type Not Defined Correctly in XML Config File!")
			return
		}
		if err := panel.Open(); err != nil {
			log.Println("alert: Can't open lcd: " + err.Error())
			return
		}
		l.panel, l.wiring, l.opened = panel, wiring, now
	}
	for i, row := range l.rows {
		l.panel.Display(i, row)
	}
}

func (l *lcdState) close() {
	// Closing a parallel LCD releases the memory it mapped. An i2c one would close the bus,
	// which is shared and used again.
	if l.panel != nil && l.wiring.interfaceType == "parallel" {
		l.panel.Close()
	}
	l.panel = nil
}

// takeLCDRows returns what is to be drawn, once.
func takeLCDRows() [4]string {
	lcdMu.Lock()
	defer lcdMu.Unlock()
	rows := lcdRows
	lcdRows = [4]string{"nil", "nil", "nil", "nil"}
	return rows
}

func (b *Talkkonnect) sevenSegment(function string, value string) {
	if Config().Global.Hardware.IO.Max7219.Enabled {
		if function == "mumblechannel" {
			prefix := "c"
			if b.findEnabledRotaryEncoderFunction("mumblechannel") {
				Max7219(Config().Global.Hardware.IO.Max7219.Max7219Cascaded, Config().Global.Hardware.IO.Max7219.SPIBus, Config().Global.Hardware.IO.Max7219.SPIDevice, Config().Global.Hardware.IO.Max7219.Brightness, prefix+value)
			}
		}
		if function == "localvolume" {
			prefix := "u"
			if b.findEnabledRotaryEncoderFunction("localvolume") {
				Max7219(Config().Global.Hardware.IO.Max7219.Max7219Cascaded, Config().Global.Hardware.IO.Max7219.SPIBus, Config().Global.Hardware.IO.Max7219.SPIDevice, Config().Global.Hardware.IO.Max7219.Brightness, prefix+value)
			}
		}
		if function == "radiochannel" {
			prefix := "r"
			if b.findEnabledRotaryEncoderFunction("radiochannel") {
				Max7219(Config().Global.Hardware.IO.Max7219.Max7219Cascaded, Config().Global.Hardware.IO.Max7219.SPIBus, Config().Global.Hardware.IO.Max7219.SPIDevice, Config().Global.Hardware.IO.Max7219.Brightness, prefix+value)
			}
		}
		if function == "voicetarget" {
			prefix := "t"
			if b.findEnabledRotaryEncoderFunction("voicetarget") {
				Max7219(Config().Global.Hardware.IO.Max7219.Max7219Cascaded, Config().Global.Hardware.IO.Max7219.SPIBus, Config().Global.Hardware.IO.Max7219.SPIDevice, Config().Global.Hardware.IO.Max7219.Brightness, prefix+value)
			}
		}
		if function == "hello" {
			prefix := "hello"
			Max7219(Config().Global.Hardware.IO.Max7219.Max7219Cascaded, Config().Global.Hardware.IO.Max7219.SPIBus, Config().Global.Hardware.IO.Max7219.SPIDevice, Config().Global.Hardware.IO.Max7219.Brightness, prefix)
		}
		if function == "bye" {
			prefix := "bye"
			Max7219(Config().Global.Hardware.IO.Max7219.Max7219Cascaded, Config().Global.Hardware.IO.Max7219.SPIBus, Config().Global.Hardware.IO.Max7219.SPIDevice, Config().Global.Hardware.IO.Max7219.Brightness, prefix)
		}
	} else {
		log.Println("debug: Max7219 Seven Segment Not Enabled")
	}
}
