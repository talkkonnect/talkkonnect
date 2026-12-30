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
 *
 */

package talkkonnect

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/allan-simon/go-singleinstance"
	hd44780 "github.com/talkkonnect/go-hd44780"
	"github.com/talkkonnect/gosshd"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumbleutil"
	_ "github.com/talkkonnect/gumble/opus"
	"github.com/talkkonnect/volume-go"
)

var (
	isrepeattx atomic.Bool // the repeated transmission is to end
	DaemonMode bool        = false
)

type Talkkonnect struct {
	Config          *gumble.Config
	Client          atomic.Pointer[gumble.Client]
	VoiceTarget     *gumble.VoiceTarget
	Name            string
	Address         string
	Username        string
	Ident           string
	TLSConfig       tls.Config
	ConnectAttempts uint
	Stream          atomic.Pointer[Stream]
	ChannelName     string
	IsTransmitting  atomic.Bool
	GPIOEnabled     bool

	// Hierarchical lifecycle: MasterCtx (daemon) -> ConnCtx (Mumble session) -> per-user stream contexts in StreamTracker.
	MasterCtx    context.Context
	masterCancel context.CancelFunc
	ConnCtx      context.Context
	connCancel   context.CancelFunc
	connMu       sync.Mutex // guards ConnCtx and connCancel
}

// appTalkkonnect is the active Init() instance for shutdown hooks from CleanUp (GPIO, duplicate instance, etc.).
var appTalkkonnect *Talkkonnect

func (b *Talkkonnect) initDaemonLifecycle() {
	b.MasterCtx, b.masterCancel = context.WithCancel(context.Background())
}

func (b *Talkkonnect) shutdownDaemonLifecycle() {
	if b.masterCancel != nil {
		b.masterCancel()
	}
}

func (b *Talkkonnect) startConnectionContext() {
	b.connMu.Lock()
	defer b.connMu.Unlock()
	if b.connCancel != nil {
		b.connCancel()
		b.connCancel = nil
	}
	parent := b.MasterCtx
	if parent == nil {
		parent = context.Background()
	}
	b.ConnCtx, b.connCancel = context.WithCancel(parent)
}

// connectionContext ends with the connection. It is nil without one.
func (b *Talkkonnect) connectionContext() context.Context {
	b.connMu.Lock()
	defer b.connMu.Unlock()
	return b.ConnCtx
}

func (b *Talkkonnect) cancelConnectionContext() {
	b.connMu.Lock()
	defer b.connMu.Unlock()
	if b.connCancel != nil {
		b.connCancel()
		b.connCancel = nil
	}
	b.ConnCtx = nil
}

type ChannelsListStruct struct {
	chanIndex  int
	chanID     int
	chanName   string
	chanParent *gumble.Channel
	chanUsers  gumble.Users
}

func Init(file string, ServerIndex string) int {
	defer func() {
		if r := recover(); r != nil {
			internetRadioShutdownKill()
			atomic.StoreInt32(&shutdownExitCode, 1)
			panic(r)
		}
	}()

	prefixLogRegister()
	prefixLogSetOutput(os.Stdout)

	ConfigXMLFile = file
	err := readxmlconfig(ConfigXMLFile, false)
	if err != nil {
		message := err.Error()
		FatalCleanUp(message)
		return 0
	}

	if Config().Global.Software.Settings.SingleInstance {
		lockFile, err := singleinstance.CreateLockFile("talkkonnect.lock")
		if err != nil {
			log.Println("error: Another Instance of talkkonnect is already running!!, Killing this Instance")
			time.Sleep(5 * time.Second)
			TTSEvent("quittalkkonnect")
			CleanUp(false)
		}
		defer lockFile.Close()
	}

	if Config().Global.Software.Settings.Logging == "screen" {
		prefixLogSetFlags(log.Ldate | log.Ltime)
	}

	if Config().Global.Software.Settings.Logging == "screenwithlineno" || Config().Global.Software.Settings.Logging == "screenandfilewithlineno" {
		prefixLogSetFlags(log.Ldate | log.Ltime | log.Lshortfile)
	}

	ApplyCologMinLevelFromConfig()

	if Config().Global.Software.AutoProvisioning.Enabled {
		log.Println("info: Contacting http Provisioning Server Pls Wait")
		provisioned, err := autoProvision()
		time.Sleep(5 * time.Second)
		if err != nil {
			FatalCleanUp("Error from AutoProvisioning Module " + err.Error())
			return 0
		} else {
			log.Println("info: Loading XML Config")
			if err := readxmlconfig(provisioned, false); err != nil {
				log.Println("error: Cannot Load the Provisioned Config, Keeping the Previous One: ", err)
			} else {
				ConfigXMLFile = provisioned
			}
		}
	}

	AccountIndex = startAccountIndex(ServerIndex)
	isrepeattx.Store(true)

	b := Talkkonnect{
		Config:      gumble.NewConfig(),
		Name:        Name[AccountIndex],
		Address:     Server[AccountIndex],
		Username:    Username[AccountIndex],
		Ident:       Ident[AccountIndex],
		ChannelName: Channel[AccountIndex],
	}
	b.initDaemonLifecycle()
	appTalkkonnect = &b
	b.startSignalShutdownBridge()

	b.setupCologOutputAndStartBottomCLI()

	if Config().Global.Software.RemoteControl.MQTT.Enabled {
		log.Printf("info: Attempting to Contact MQTT Server")
		log.Printf("info: MQTT Broker      : %s\n", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTBroker)
		log.Printf("info: Subscribed topic : %s\n", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTSubTopic)
		go b.mqttsubscribe()
	} else {
		log.Printf("info: MQTT Server Subscription Disabled in Config")
	}

	MACName := ""
	if len(b.Username) == 0 {
		macaddress, err := getMacAddr()
		if err != nil {
			log.Println("error: Could Not Get Network Interface MAC Address")
		} else {
			for _, a := range macaddress {
				tmacname := a
				MACName = strings.Replace(tmacname, ":", "", -1)
			}
		}
		if len(MACName) == 0 {
			buf := make([]byte, 6)
			_, err := rand.Read(buf)
			if err != nil {
				FatalCleanUp("Cannot Generate Random Number Error " + err.Error())
				return 0
			}
			buf[0] |= 2
			b.Config.Username = fmt.Sprintf("talkkonnect-%02x%02x%02x%02x%02x%02x", buf[0], buf[1], buf[2], buf[3], buf[4], buf[5])
		} else {
			b.Config.Username = fmt.Sprintf("talkkonnect-%v", MACName)
		}
	} else {
		b.Config.Username = Username[AccountIndex]
	}

	log.Printf("info: Connecting to Server %v Identified As %v With Username %v\n", b.Address, b.Name, b.Config.Username)
	b.Config.Password = Password[AccountIndex]

	if Insecure[AccountIndex] {
		b.TLSConfig.InsecureSkipVerify = true
	}
	if Certificate[AccountIndex] != "" {
		cert, err := tls.LoadX509KeyPair(Certificate[AccountIndex], Certificate[AccountIndex])
		if err != nil {
			FatalCleanUp("Certificate Error " + err.Error())
			return 0
		}
		b.TLSConfig.Certificates = append(b.TLSConfig.Certificates, cert)
	}

	b.startRemoteControlHTTP()

	b.ClientStart()

	IsConnected.Store(false)

	waitForCleanUp()
	performCleanup(false)
	return int(atomic.LoadInt32(&shutdownExitCode))
}

// startAccountIndex picks the account to connect to, counting only those marked default:
// <nextserverindex> when it is set, otherwise the -serverindex flag.
func startAccountIndex(serverIndexFlag string) int {
	index := Config().Global.Software.Settings.NextServerIndex
	if index <= 0 {
		index, _ = strconv.Atoi(serverIndexFlag)
	}
	if index < 0 || index >= AccountCount {
		log.Printf("warn: There Is No Account With Server Index %v, Using the First One\n", index)
		return 0
	}
	return index
}

// setupCologOutputAndStartBottomCLI opens the log file, wires prefix-level logging (screen+file + optional bottom CLI), and starts the bottom CLI goroutine.
// Called from Init as soon as Talkkonnect exists so the prompt and scroll region are ready before MQTT, HTTP, and ClientStart.
func (b *Talkkonnect) setupCologOutputAndStartBottomCLI() {
	f, err := os.OpenFile(Config().Global.Software.Settings.LogFilenameAndPath, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0666)
	log.Println("info: Trying to Open File ", Config().Global.Software.Settings.LogFilenameAndPath)
	if err != nil {
		FatalCleanUp("Problem Opening talkkonnect.log file " + err.Error())
		return
	}

	logOut := io.Writer(os.Stdout)
	switch Config().Global.Software.Settings.Logging {
	case "screenandfile":
		log.Println("info: Logging is set to: ", Config().Global.Software.Settings.Logging)
		logOut = io.MultiWriter(os.Stdout, f)
		prefixLogSetFlags(log.Ldate | log.Ltime)
	case "screenandfilewithlineno":
		log.Println("info: Logging is set to: ", Config().Global.Software.Settings.Logging)
		logOut = io.MultiWriter(os.Stdout, f)
		prefixLogSetFlags(log.Ldate | log.Ltime | log.Lshortfile)
	}
	if bottomTerminalCLIShouldWrap() {
		logOut = newBottomCLILogWriter(logOut)
		SafeGo(b.runBottomTerminalCLI)
	} else if Config().Global.Software.RemoteSSHConsole.Enabled && DaemonMode {
		// Daemon: stdout is usually not a TTY, so the bottom CLI log wrapper is skipped.
		// Still mirror each log line to embedded SSH sessions (same DECSTBM + prompt as local).
		logOut = newBottomCLISSHMirrorLogWriter(logOut)
	}
	prefixLogSetOutput(logOut)
}

func (b *Talkkonnect) ClientStart() {
	mainLoopRunning.Store(true)

	// Daemon-mode SSH console must listen before Mumble connects; otherwise a down
	// server blocks forever on FatalCleanUp and nothing binds on the remote port.
	if Config().Global.Software.RemoteSSHConsole.Enabled && DaemonMode {
		go b.runRemoteSSHConsoleDaemon()
	}

	if Config().Global.Hardware.TargetBoard == "rpi" {
		if Config().Global.Hardware.GPIOOffset > 0 {
			changeConfig(func(config *ConfigStruct) {
				for item, pins := range config.Global.Hardware.IO.Pins.Pin {
					if pins.Enabled && pins.Type != "mcp23017" { // those are numbered on their own chip
						newPinNo := config.Global.Hardware.GPIOOffset + pins.PinNo
						log.Printf("info: Offsetting GPIO PinNo=%v -> %v Name=%v\n", pins.PinNo, newPinNo, pins.Name)
						config.Global.Hardware.IO.Pins.Pin[item].PinNo = newPinNo
					}
				}
			})
		}
	}

	b.Config.AudioInterval = voiceInterval
	b.Config.AudioMaximumBitrate = voiceBitrate(Config().Global.Software.Settings.VoiceBitrateKbps)
	b.Config.AudioDataBytes = b.Config.AudioMaximumBitrate / 8 / int(time.Second/voiceInterval) // if the server gives no limit
	b.Config.Attach(gumbleutil.AutoBitrate)
	b.Config.Attach(b)

	log.Printf("info: [%d] Default Mumble Accounts Found in XML config\n", AccountCount)

	if Config().Global.Hardware.TargetBoard == "rpi" {
		log.Println("info: Target Board Set as RPI (gpio enabled) ")
		b.initGPIO()
		GPIOOutAll("led/relay", "off")
		// if Config.Global.Hardware.LedStripEnabled {
		// 	MyLedStrip, _ = NewLedStrip()
		// 	log.Printf("info: Led Strip %v %s\n", MyLedStrip.buf, MyLedStrip.display)
		// }
	} else {
		log.Println("debug: Target Board Set as PC (gpio disabled) ")
	}

	if (Config().Global.Hardware.TargetBoard == "rpi" && Config().Global.Hardware.LCD.BacklightTimerEnabled) && (OLEDEnabled || Config().Global.Hardware.LCD.Enabled) {

		log.Println("debug: Backlight Timer Enabled by Config")
		BackLightTime.Reset(time.Duration(Config().Global.Hardware.LCD.BackLightTimeoutSecs) * time.Second)

		go func() {
			for {
				<-BackLightTime.C
				log.Printf("debug: LCD Backlight Ticker Timed Out After %d Seconds", LCDBackLightTimeout)
				LCDIsDark.Store(true)
				if LCDInterfaceType == "parallel" {
					GPIOOutPin("backlight", "off")
				}
				if LCDInterfaceType == "i2c" {
					lcd := hd44780.NewI2C4bit(LCDI2CAddress)
					if err := lcd.Open(); err != nil {
						log.Println("error: Can't open lcd: " + err.Error())
						continue
					}
					lcd.ToggleBacklight()
				}
				if OLEDEnabled && OLEDInterfacetype == "i2c" {
					Oled.DisplayOff()
					LCDIsDark.Store(true)
				}
			}
		}()
	} else {
		log.Println("debug: Backlight Timer Disabled by Config")
	}

	talkkonnectBanner("\x1b[0;44m") // add blue background to banner reference https://www.lihaoyi.com/post/BuildyourownCommandLinewithANSIescapecodes.html#background-colors

	err := volume.Unmute(Config().Global.Software.Settings.OutputDevice)

	if err != nil {
		log.Println("error: Unable to Unmute ", err)
	} else {
		log.Println("debug: Speaker UnMuted Before Connect to Server")
	}

	log.Println("info: Playing startup sound (talkkonnectloaded TTS event; may take a few seconds)")
	//TTSEvent("talkkonnectloaded")

	IsConnected.Store(false)
	IsPlayStream.Store(false)
	NowStreaming.Store(false)
	KillHeartBeat.Store(false)

	parentCtx := b.MasterCtx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	if err := b.connectMumbleWithBackoff(parentCtx); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return
		}
		FatalCleanUp("Exceed Connection Threshold Reached! Giving Up trying to reach " + b.Address + ": " + err.Error())
		return
	}

	if (Config().Global.Hardware.HeartBeat.Enabled) && (Config().Global.Hardware.TargetBoard == "rpi") {
		HeartBeat := time.NewTicker(time.Duration(Config().Global.Hardware.HeartBeat.Periodmsecs) * time.Millisecond)

		go func() {
			for range HeartBeat.C {
				timer1 := time.NewTimer(time.Duration(Config().Global.Hardware.HeartBeat.LEDOnmsecs) * time.Millisecond)
				timer2 := time.NewTimer(time.Duration(Config().Global.Hardware.HeartBeat.LEDOffmsecs) * time.Millisecond)
				<-timer1.C
				if Config().Global.Hardware.HeartBeat.Enabled {
					GPIOOutPin("heartbeat", "on")
				}
				<-timer2.C
				if Config().Global.Hardware.HeartBeat.Enabled {
					GPIOOutPin("heartbeat", "off")
				}
				if KillHeartBeat.Load() {
					HeartBeat.Stop()
				}

			}
		}()
	}

	if Config().Global.Software.Beacon.Enabled {
		b.beaconPlay()
	}

	b.announcementSchedules()

	b.BackLightTimer()

	if LCDEnabled {
		GPIOOutPin("backlight", "on")
		LCDIsDark.Store(false)
	}

	if OLEDEnabled {
		Oled.DisplayOn()
		LCDIsDark.Store(false)
	}

	if Config().Global.Hardware.AudioRecordFunction.Enabled {

		if Config().Global.Hardware.AudioRecordFunction.RecordOnStart {

			if Config().Global.Hardware.AudioRecordFunction.RecordMode == "traffic" {
				log.Println("info: Incoming traffic will be recorded to .mrec files")
				StartOpusTrafficRecording(b)
				if Config().Global.Hardware.TargetBoard == "rpi" {
					if LCDEnabled {
						showLCD("nil", "nil", "nil", "Traffic Recording ->")
					}
					if OLEDEnabled {
						oledDisplay(false, 6, OLEDStartColumn, "Traffic Recording")
					}
				}
			} else if Config().Global.Hardware.AudioRecordFunction.RecordMode != "" {
				log.Printf("warn: audio record mode %q is not supported; only traffic (.mrec) is available\n", Config().Global.Hardware.AudioRecordFunction.RecordMode)
			}

		}
	}

	b.startVOX(b.MasterCtx)
	b.startReplayStore()

	// The multicast tap attaches to b.Config rather than to this session, so it is
	// started once and keeps its socket across reconnects.
	if Config().Global.Software.Multicast.Enabled && !MulticastIsRunning() {
		StartMulticastSender(b)
	}

	if Config().Global.Hardware.USBKeyboard.Enabled && len(Config().Global.Hardware.USBKeyboard.USBKeyboardPaths) > 0 {
		go b.USBKeyboard()
	}

	if Config().Global.Hardware.TTYKeyboard.Enabled {
		go b.TTYKeyboard()
	}

	if Register[AccountIndex] && !b.Client.Load().Self.IsRegistered() {
		b.Client.Load().Self.Register()
		log.Println("alert: Client Is Now Registered")
	} else {
		log.Println("info: Client Is Already Registered")

	}

	go func() {
		var RXLEDStatus bool
		for {
			select {
			case v := <-Talking:
				LastSpeaker.Store(v.WhoTalking)
				if !RXLEDStatus {
					if b.currentChannel().name == v.OnChannel {
						log.Printf("info: Speaking -> %v\n", v.WhoTalking)
					} else {
						log.Printf("info: Listening-> %v \033[31m[%v]\033[0m\n", v.WhoTalking, v.OnChannel)
					}
					RXLEDStatus = true
					ReceivingVoice.Store(true)
					TXLockOut.Store(true)
					GPIOOutPin("voiceactivity", "on")
					//					MyLedStripVoiceActivityLEDOn()
					go rxScreen(v.WhoTalking)
					QuanshengOnMumbleTalking()
				}
				AnalogRelayZonesOnTalking(v)
			case <-TalkedTicker.C:
				if RXLEDStatus {
					RXLEDStatus = false
					ReceivingVoice.Store(false)
					TXLockOut.Store(false)
					GPIOOutPin("voiceactivity", "off")
					//MyLedStripVoiceActivityLEDOff()
					//TalkedTicker.Stop()
					QuanshengOnMumbleSilence()
				}
				AnalogRelayZonesOnSilence()
			}
		}
	}()

	if Config().Global.Hardware.GPS.Enabled {
		if Config().Global.Hardware.GPS.GpsInfoVerbose {
			go consoleScreenLogging(subscribeGPS())
		}

		if Config().Global.Hardware.TargetBoard == "rpi" && Config().Global.Hardware.Traccar.DeviceScreenEnabled && (Config().Global.Hardware.LCD.Enabled || Config().Global.Hardware.OLED.Enabled) {
			go gpsDisplayShow(subscribeGPS())
		}

		startTraccar(b.MasterCtx)
	}

	if Config().Global.Hardware.Radio.Enabled {
		if !(Config().Global.Hardware.Radio.Sa818.Enabled && Config().Global.Hardware.Radio.Sa818.Serial.Enabled) {
			log.Println("error: Radio Module Not Configured Properly")
		} else {
			createEnabledRadioChannels()
			go radioSetChannel(Config().Global.Hardware.Radio.ConnectChannelID)
		}
	}

	if Config().Global.Hardware.Quansheng.Enabled {
		SafeGo(func() { b.QuanshengStart(b.MasterCtx) })
	}

	if Config().Global.Software.Settings.StreamOnStart {
		time.Sleep(Config().Global.Software.Settings.StreamOnStartAfter * time.Second)
		b.cmdPlayback()
	}

	if Config().Global.Software.Settings.TXOnStart {
		time.Sleep(Config().Global.Software.Settings.TXOnStartAfter * time.Second)
		b.cmdStartTransmitting()
	}

	if Config().Global.Hardware.IO.RotaryEncoder.Enabled {
		createEnabledRotaryEncoderFunctions()
		if len(RotaryFunctions) > 0 {
			RotaryFunction.Item = RotaryFunctions[0].Item
			RotaryFunction.Function = RotaryFunctions[0].Function
		} else {
			RotaryFunction.Item = 0
			RotaryFunction.Function = "undefined"
		}
		log.Printf("info: Current Rotary Item %v Function %v\n", RotaryFunction.Item, RotaryFunction.Function)
	}

	b.ListChannels(true)

	markFirstVoiceTargetCurrent()
	b.sevenSegment("mumblechannel", strconv.Itoa(int(b.currentChannel().id)))

	//Channel Listening on Startup
	if Config().Global.Software.Settings.ListenToChannelsOnStart {
		b.listeningToChannels("start")
	}

	AnalogRelayZonesInit()

	if Config().Global.Software.RemoteSSHConsole.Enabled && !DaemonMode {
		go gosshd.SSHDaemon(Config().Global.Software.RemoteSSHConsole.Username, Config().Global.Software.RemoteSSHConsole.Password, Config().Global.Software.RemoteSSHConsole.IDRSAFile, Config().Global.Software.RemoteSSHConsole.Listen)
	}

	// Block until MasterCtx canceled (signal bridge, FatalCleanUp, or reconnect exhaustion).
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-parentCtx.Done(): // MasterCtx is nil once the clean up has started
			log.Println("info: Lifecycle context canceled; exiting ClientStart control loop")
			return
		case <-ticker.C:
			// idle tick — same cadence as the former sleep(1s) control loop
		}
	}
}
