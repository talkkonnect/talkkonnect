package talkkonnect

import (
	"strings"
	"testing"

	"github.com/talkkonnect/gumble/gumble"
)

// A message stays on the screens until somebody transmits or is received.
func TestMessageIsClearedByVoice(t *testing.T) {
	restoreConfig(t)
	Config().Global.Hardware.TargetBoard = "rpi"
	lcd, oled, kind, columns, count, newPanel, screen, dark := LCDEnabled, OLEDEnabled, OLEDInterfacetype, OLEDDisplayColumns, OLEDDisplayRows, newLCD, oledScreen, LCDIsDark.Load()
	defer func() {
		lcdDrawMu.Lock()
		drawOLED()
		LCDEnabled, OLEDEnabled, OLEDInterfacetype, OLEDDisplayColumns, OLEDDisplayRows, newLCD, oledScreen = lcd, oled, kind, columns, count, newPanel, screen
		lcdShown, oledShown = lcdState{}, oledRows{}
		lcdDrawMu.Unlock()
		LCDIsDark.Store(dark)
		messageOnLCD.Store(false)
		takeLCDRows()
	}()
	log := &fakePanel{}
	newLCD = func(lcdWiring) lcdPanel { return fakeLCD{log} }
	LCDEnabled, OLEDEnabled = true, false

	client := &gumble.Client{}
	channel := &gumble.Channel{Name: "Lobby", Users: gumble.Users{}}
	client.Self = &gumble.User{Channel: channel}
	channel.Users[1], channel.Users[2] = client.Self, &gumble.User{Channel: channel}
	b := &Talkkonnect{}
	b.Client.Store(client)

	// what the LCD is going to show: held back while the lock is taken
	lcdDrawMu.Lock()
	message := func() {
		b.OnTextMessage(&gumble.TextMessageEvent{TextMessage: gumble.TextMessage{Sender: &gumble.User{Name: "Ann"}, Message: "Hello there"}})
		if rows := takeLCDRows(); rows != [4]string{"Msg From Ann", "Hello there", "nil", "nil"} {
			t.Errorf("message: %q", rows)
		}
	}
	message()
	b.rxScreen("Bob")
	if rows := takeLCDRows(); rows != [4]string{"Online/RX", "(2)Lobby", "nil", "nil"} {
		t.Errorf("receiving: %q", rows)
	}
	b.rxScreen("Bob")
	if rows := takeLCDRows(); rows != [4]string{"nil", "nil", "nil", "nil"} {
		t.Errorf("receiving again: %q", rows)
	}
	message()
	b.txScreen()
	if rows := takeLCDRows(); rows[0] != "Online/TX" || rows[1] != "(2)Lobby" || !strings.HasPrefix(rows[3], "TX at") {
		t.Errorf("transmitting: %q", rows)
	}
	lcdDrawMu.Unlock()
}
