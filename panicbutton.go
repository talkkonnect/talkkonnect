package talkkonnect

import (
	"fmt"
	"log"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/talkkonnect/gumble/gumbleffmpeg"
)

// gpsReadTimeout limits how long an alert waits for a position. A GPS module that never
// pauses its output would otherwise be read forever.
const gpsReadTimeout = 45 * time.Second

var (
	panicRunning    atomic.Bool
	panicBackground sync.WaitGroup // what an alert leaves running, for the tests

	txLocked    atomic.Bool // a panic alert is transmitting, nothing else may end that or cut in
	txLockMu    sync.Mutex
	txLockTimer *time.Timer
)

// cmdPanicSimulation raises the panic alert. What reaches other people soonest goes
// first, and no step may keep the ones after it from running: the GPS and the mail
// server can take a long time or fail, so they are left to the background.
func (b *Talkkonnect) cmdPanicSimulation() {
	log.Println("info: Panic Alert Requested")

	config := Config.Global.Hardware.PanicFunction
	if !config.Enabled {
		log.Println("warn: Panic Function Disabled in Config")
		sshRemoteReplyF("The panic function is disabled in the config.\n")
		return
	}
	if !panicRunning.CompareAndSwap(false, true) {
		log.Println("info: Panic Alert Already in Progress")
		return
	}
	defer panicRunning.Store(false)

	if !IsConnected || b.Client == nil {
		log.Println("alert: Panic Alert Cannot Reach Mumble, Not Connected")
		sshRemoteReplyF("Not connected to Mumble; the panic alert cannot reach the channel.\n")
		if config.PMailEnabled {
			SafeGo(b.sendAlertEmail)
		}
		return
	}

	b.SendMessage(config.Message, config.RecursiveSendMessage)
	if config.SendIdent {
		b.SendMessage(fmt.Sprintf("My Username is %s and Ident is %s", b.Username, b.Ident), config.RecursiveSendMessage)
	}

	if config.SendGpsLocation || config.PMailEnabled {
		// one after the other, both read the same serial port
		panicBackground.Add(1)
		SafeGo(func() {
			defer panicBackground.Done()
			if config.SendGpsLocation && readGPSPosition(gpsReadTimeout) {
				log.Println("info: Sending GPS Info My Message")
				b.SendMessage(fmt.Sprintf("My GPS Coordinates are Latitude %s Longitude %s",
					strconv.FormatFloat(GNSSData.Lattitude, 'f', 6, 64), strconv.FormatFloat(GNSSData.Longitude, 'f', 6, 64)), config.RecursiveSendMessage)
			}
			if config.PMailEnabled {
				b.sendAlertEmail()
			}
		})
	}

	if Config.Global.Hardware.AudioRecordFunction.Enabled {
		log.Println("info: Starting Opus traffic recording for panic event")
		StartOpusTrafficRecording(b)
	}

	if !config.PLowProfile {
		b.BackLightTimer()
		panicBackground.Add(1)
		SafeGo(func() {
			defer panicBackground.Done()
			TTSEvent("panicsimulation")
		})
		if Config.Global.Hardware.TargetBoard == "rpi" {
			if LCDEnabled {
				LcdText = [4]string{"nil", "nil", "nil", "Panic Message Sent!"}
				LcdDisplay(LcdText, LCDRSPin, LCDEPin, LCDD4Pin, LCDD5Pin, LCDD6Pin, LCDD7Pin, LCDInterfaceType, LCDI2CAddress)
			}
			if OLEDEnabled {
				oledDisplay(false, 6, OLEDStartColumn, "Panic Message Sent!")
			}
		}
	}

	if b.Stream != nil {
		b.playPanicAlarm(config.FilenameAndPath, config.Volume)
		if config.TxLockEnabled && config.TxLockTimeOutSecs > 0 {
			b.TxLockTimer()
		}
	}

	if config.PLowProfile {
		log.Println("info: Low Profile is Enabled. Turning Off Lights and Display During Panic Event")
		GPIOOutAll("led/relay", "off")
		if LCDEnabled {
			LcdText = [4]string{"", "", "", ""}
			LcdDisplay(LcdText, LCDRSPin, LCDEPin, LCDD4Pin, LCDD5Pin, LCDD6Pin, LCDD7Pin, LCDInterfaceType, LCDI2CAddress)
		}
		if OLEDEnabled {
			oledDisplay(true, 0, 0, "")
		}
	}
}

// playPanicAlarm sends the alarm sound to the channel in place of anything else that is
// being transmitted.
func (b *Talkkonnect) playPanicAlarm(file string, volume float32) {
	txLockMu.Lock()
	if txLockTimer != nil {
		txLockTimer.Stop() // of an earlier alert, it would end this one too soon
		txLockTimer = nil
	}
	txLocked.Store(true)
	txLockMu.Unlock()
	defer txLocked.Store(false)

	if b.IsTransmitting {
		b.stopTransmitting()
	}
	IsPlayStream, NowStreaming = false, false
	if pstream != nil && pstream.State() == gumbleffmpeg.StatePlaying {
		pstream.Stop()
	}
	if file == "" {
		return
	}

	b.IsTransmitting = true // PTT must not cut in
	GPIOOutPin("transmit", "on")
	b.splayIntoStream(file, volume)
	GPIOOutPin("transmit", "off")
	b.IsTransmitting = false
}

// TxLockTimer opens the microphone to the channel for the configured time. Only the end of
// that time or a lost connection closes it.
func (b *Talkkonnect) TxLockTimer() {
	seconds := Config.Global.Hardware.PanicFunction.TxLockTimeOutSecs
	txLocked.Store(true)
	b.startTransmitting()
	if !b.IsTransmitting {
		txLocked.Store(false)
		return // no microphone, already logged
	}
	log.Println("info: TX Locked for ", seconds, " seconds")

	txLockMu.Lock()
	defer txLockMu.Unlock()
	if txLockTimer != nil {
		txLockTimer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(time.Duration(seconds)*time.Second, func() {
		txLockMu.Lock()
		defer txLockMu.Unlock()
		if txLockTimer != timer {
			return // a newer alert has taken over
		}
		txLockTimer = nil
		if !txLocked.CompareAndSwap(true, false) {
			return // the connection was lost, what is transmitted now is not the alert
		}
		if b.IsTransmitting {
			b.stopTransmitting()
		}
		log.Println("info: TX UnLocked After ", seconds, " seconds")
	})
	txLockTimer = timer
}

// txLockedAgainst reports if a panic alert is transmitting, which a sound played into the
// channel would disturb.
func txLockedAgainst(what string) bool {
	if !txLocked.Load() {
		return false
	}
	log.Printf("warn: Not Playing %v Into the Channel, TX is Locked by the Panic Alert\n", what)
	return true
}

// readGPSPosition tries to get a position into GNSSData and reports if it did.
func readGPSPosition(timeout time.Duration) bool {
	done := make(chan bool, 1)
	SafeGo(func() {
		for i := 0; i < 10; i++ {
			good, err := getGpsPosition(3)
			if err != nil {
				log.Println("error: GPS Function Returned Error Message", err)
				break
			}
			if good {
				done <- true
				return
			}
		}
		done <- false
	})
	select {
	case good := <-done:
		if !good {
			log.Println("warn: Could Not Get a Good GPS Read")
		}
		return good
	case <-time.After(timeout):
		log.Println("warn: Gave Up Waiting for a GPS Position")
		return false
	}
}

// sendAlertEmail sends the configured email. It goes out without a position when there
// is none, an alert must not depend on the GPS.
func (b *Talkkonnect) sendAlertEmail() {
	config := Config.Global.Software.SMTP
	if !config.Enabled {
		log.Println("warn: Sending Email Disabled in Config")
		return
	}
	gpsGood := false
	if config.GpsDateTime || config.GpsLatLong || config.GoogleMapsURL {
		gpsGood = readGPSPosition(gpsReadTimeout)
	}
	if err := sendviagmail(config.Username, config.Password, config.Receiver, config.Subject, b.alertEmailText(gpsGood)); err != nil {
		log.Println("error: Error from Email Module: ", err)
		return
	}
	log.Println("info: Alert Email Sent")
}

func (b *Talkkonnect) alertEmailText(gpsGood bool) string {
	config := Config.Global.Software.SMTP
	text := config.Message + "\n" + fmt.Sprintf("Ident: %s \nMumble Username: %s \n", b.Ident, b.Username)
	if !gpsGood {
		if config.GpsDateTime || config.GpsLatLong || config.GoogleMapsURL {
			text += "GPS position not available\n"
		}
		return text
	}
	latitude := strconv.FormatFloat(GNSSData.Lattitude, 'f', 6, 64)
	longitude := strconv.FormatFloat(GNSSData.Longitude, 'f', 6, 64)
	if config.GpsDateTime {
		text += "Date " + GNSSData.Date + " UTC Time " + GNSSData.Time + "\n"
	}
	if config.GpsLatLong {
		text += "Latitude " + latitude + " Longitude " + longitude + "\n"
	}
	if config.GoogleMapsURL {
		text += "http://www.google.com/maps/place/" + latitude + "," + longitude
	}
	return text
}
