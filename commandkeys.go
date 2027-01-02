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
 * Zoran Dimitrijevic
 *
 * My Blog is at www.talkkonnect.com
 * The source code is hosted at github.com/talkkonnect
 *
 *
 */

package talkkonnect

import (
	"bufio"
	"bytes"
	"fmt"
	"log"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/talkkonnect/volume-go"
)

func (b *Talkkonnect) cmdDisplayMenu() {
	log.Println("debug: Delete Key Pressed Menu and Session Information Requested")

	TTSEvent("displaymenu")
	b.talkkonnectMenu("\x1b[0;44m") // add blue background to banner reference https://www.lihaoyi.com/post/BuildyourownCommandLinewithANSIescapecodes.html#background-colors
	// b.ParticipantLEDUpdate(true)
}

func (b *Talkkonnect) cmdChannelUp() error {
	log.Printf("debug: F1 pressed Channel Up (+) Requested\n")
	return b.ChannelUp()
}

func (b *Talkkonnect) cmdChannelDown() error {
	log.Printf("debug: F2 pressed Channel Down (-) Requested \n")
	return b.ChannelDown()
}

func (b *Talkkonnect) cmdMemoryChannel(slot string) {
	slot = strings.ToLower(strings.TrimSpace(slot))
	if slot == "" {
		log.Println("error: memory channel slot not specified")
		return
	}
	v, found := memoryChannel(slot)
	if !found {
		log.Printf("error: memory channel %q not configured\n", slot)
		return
	}
	b.ChangeChannel(v.ChannelName)
}

func (b *Talkkonnect) cmdMuteUnmute(subCommand string) error {

	log.Printf("debug: F3 pressed %v Speaker Requested \n", subCommand)
	OrigMuted, err := volume.GetMuted(Config().Global.Software.Settings.OutputMuteControlDevice)

	if err != nil {
		log.Println("error: Unable to get current Muted/Unmuted State ", err)
	} else {
		if OrigMuted {
			log.Println("debug: Originally Device is Muted")
		} else {
			log.Println("debug: Originally Device is Unmuted")
		}
	}

	if subCommand == "toggle" {
		if OrigMuted {
			err := mixerUnmute(Config().Global.Software.Settings.OutputMuteControlDevice)
			if err != nil {
				log.Println("error: Unmuting Failed", err)
				return commandFailed("Unable to unmute: %v", err)
			}
			TTSEvent("unmutespeaker")
			log.Println("info: Output Device Unmuted")
			sshRemoteReplyF("Output device unmuted.\n")
			if Config().Global.Hardware.TargetBoard == "rpi" {
				if LCDEnabled {
					showLCD("nil", "nil", "nil", "UnMuted")
				}
				if OLEDEnabled {
					oledDisplay(false, 6, OLEDStartColumn, "Unmuted")
				}
			}
			return nil
		} else {
			TTSEvent("mutespeaker")
			err = mixerMute(Config().Global.Software.Settings.OutputMuteControlDevice)
			if err != nil {
				log.Println("error: Muting Failed", err)
				return commandFailed("Unable to mute: %v", err)
			}
			log.Println("info: Output Device Muted")
			sshRemoteReplyF("Output device muted.\n")
			if Config().Global.Hardware.TargetBoard == "rpi" {
				if LCDEnabled {
					showLCD("nil", "nil", "nil", "Muted")
				}
				if OLEDEnabled {
					oledDisplay(false, 6, OLEDStartColumn, "Muted")
				}
			}
			return nil
		}
	}

	//force mute
	if subCommand == "mute" {
		TTSEvent("mutespeaker")
		err = mixerMute(Config().Global.Software.Settings.OutputMuteControlDevice)
		if err != nil {
			log.Println("error: Muting Failed ", err)
			return commandFailed("Unable to mute: %v", err)
		}
		log.Println("info: Output Device Muted")
		sshRemoteReplyF("Output device muted.\n")
		if Config().Global.Hardware.TargetBoard == "rpi" {
			if LCDEnabled {
				showLCD("nil", "nil", "nil", "Muted")

				if OLEDEnabled {
					oledDisplay(false, 6, OLEDStartColumn, "Muted")
				}
			}
			return nil
		}
	}
	//force unmute
	if subCommand == "unmute" {
		err := mixerUnmute(Config().Global.Software.Settings.OutputMuteControlDevice)
		TTSEvent("unmutespeaker")
		if err != nil {
			log.Println("error: Unmute Failed ", err)
			return commandFailed("Unable to unmute: %v", err)
		}
		log.Println("info: Output Device Unmuted")
		sshRemoteReplyF("Output device unmuted.\n")
		if Config().Global.Hardware.TargetBoard == "rpi" {
			if LCDEnabled {
				showLCD("nil", "nil", "nil", "UnMuted")
			}
			if OLEDEnabled {
				oledDisplay(false, 6, OLEDStartColumn, "Unmuted")
			}
		}
		return nil
	}
	return nil
}
func (b *Talkkonnect) cmdCurrentRXVolume() {
	OrigVolume, err := volume.GetVolume(Config().Global.Software.Settings.OutputVolControlDevice)
	if err != nil {
		log.Printf("error: Unable to get current volume: %+v\n", err)
	}

	log.Printf("debug: F4 pressed Volume Level Requested\n")
	log.Println("info: Volume Level is at", OrigVolume, "%")
	sshRemoteReplyF("RX output volume level: %d%%\n", OrigVolume)

	TTSEvent("currentrxvolumelevel")
	if Config().Global.Hardware.TargetBoard == "rpi" {
		if LCDEnabled {
			showLCD("nil", "nil", "nil", "Volume "+strconv.Itoa(OrigVolume))
		}
		if OLEDEnabled {
			oledDisplay(false, 6, OLEDStartColumn, "Volume "+strconv.Itoa(OrigVolume))
		}
		b.sevenSegment("localvolume", strconv.Itoa(OrigVolume))
	}
}

func (b *Talkkonnect) cmdVolumeRXUp() error {
	log.Printf("debug: F5 pressed Volume UP (+) \n")
	origVolume, err := volume.GetVolume(Config().Global.Software.Settings.OutputVolControlDevice)
	if err != nil {
		log.Printf("warn: unable to get original volume: %+v volume control will not work!\n", err)
		return commandFailed("Unable to read the volume: %v", err)
	}

	if origVolume < 100 {
		err := mixerIncreaseVolume(Config().Global.Hardware.IO.VolumeButtonStep.VolUpStep, Config().Global.Software.Settings.OutputVolControlDevice)
		if err != nil {
			log.Println("warn: F5 Increase Volume Failed! ", err)
			return commandFailed("Unable to change the volume: %v", err)
		}
		origVolume, _ := volume.GetVolume(Config().Global.Software.Settings.OutputVolControlDevice)
		log.Println("info: Volume UP (+) Now At ", origVolume, "%")
		sshRemoteReplyF("Volume UP (+) now at %d%%\n", origVolume)
		if Config().Global.Hardware.TargetBoard == "rpi" {
			if LCDEnabled {
				showLCD("nil", "nil", "nil", "Volume + "+strconv.Itoa(origVolume))
			}
			if OLEDEnabled {
				oledDisplay(false, 6, OLEDStartColumn, "Volume "+strconv.Itoa(origVolume))
			}
			b.sevenSegment("localvolume", strconv.Itoa(origVolume))
		}
	} else {
		log.Println("debug: F5 Increase Volume")
		log.Println("info: Already at Maximum Possible Volume")
		sshRemoteReplyF("Already at maximum volume.\n")
		if Config().Global.Hardware.TargetBoard == "rpi" {
			if LCDEnabled {
				showLCD("nil", "nil", "nil", "Max Vol")
			}
			if OLEDEnabled {
				oledDisplay(false, 6, OLEDStartColumn, "Max Vol")
			}
			b.sevenSegment("localvolume", "100")
		}
	}
	TTSEvent("digitalvolumeup")
	return nil
}

func (b *Talkkonnect) cmdVolumeRXDown() error {
	log.Printf("info: F6 pressed Volume Down (-) \n")
	origVolume, err := volume.GetVolume(Config().Global.Software.Settings.OutputVolControlDevice)
	if err != nil {
		log.Printf("warn: unable to get original volume: %+v volume control will not work!\n", err)
		return commandFailed("Unable to read the volume: %v", err)
	}

	if origVolume > 0 {
		err := mixerIncreaseVolume(Config().Global.Hardware.IO.VolumeButtonStep.VolDownStep, Config().Global.Software.Settings.OutputVolControlDevice)
		if err != nil {
			log.Println("error: F6 Decrease Volume Failed! ", err)
			return commandFailed("Unable to change the volume: %v", err)
		}
		origVolume, _ := volume.GetVolume(Config().Global.Software.Settings.OutputVolControlDevice)
		log.Println("info: Volume Down (-) Now At ", origVolume, "%")
		sshRemoteReplyF("Volume DOWN (-) now at %d%%\n", origVolume)
		if Config().Global.Hardware.TargetBoard == "rpi" {
			if LCDEnabled {
				showLCD("nil", "nil", "nil", "Volume - "+strconv.Itoa(origVolume))
			}
			if OLEDEnabled {
				oledDisplay(false, 6, OLEDStartColumn, "Volume "+strconv.Itoa(origVolume))
			}
			b.sevenSegment("localvolume", strconv.Itoa(origVolume))
		}
	} else {
		log.Println("debug: F6 Increase Volume Already")
		log.Println("info: Already at Minimum Possible Volume")
		sshRemoteReplyF("Already at minimum volume.\n")
		if Config().Global.Hardware.TargetBoard == "rpi" {
			if LCDEnabled {
				showLCD("nil", "nil", "nil", "Min Vol")
			}
			if OLEDEnabled {
				oledDisplay(false, 6, OLEDStartColumn, "Min Vol")
			}
			b.sevenSegment("localvolume", "0")
		}
	}
	TTSEvent("digitalvolumedown")
	return nil
}

func (b *Talkkonnect) cmdCurrentTXVolume() {
	OrigVolume, err := volume.GetVolume(Config().Global.Software.Settings.InputDevice)
	if err != nil {
		log.Printf("error: Unable to get current volume: %+v\n", err)
	}

	log.Printf("debug: TX Mic Volume Level Requested\n")
	log.Println("info: Volume Level is at", OrigVolume, "%")
	sshRemoteReplyF("TX input volume level: %d%%\n", OrigVolume)

	TTSEvent("currenttxvolumelevel")
	if Config().Global.Hardware.TargetBoard == "rpi" {
		if LCDEnabled {
			showLCD("nil", "nil", "nil", "Volume "+strconv.Itoa(OrigVolume))
		}
		if OLEDEnabled {
			oledDisplay(false, 6, OLEDStartColumn, "Volume "+strconv.Itoa(OrigVolume))
		}
		b.sevenSegment("localvolume", strconv.Itoa(OrigVolume))
	}
}

func (b *Talkkonnect) cmdVolumeTXUp() {
	log.Printf("debug: TX Mic Volume UP (+) \n")
	origVolume, err := volume.GetVolume(Config().Global.Software.Settings.InputDevice)
	if err != nil {
		log.Printf("warn: unable to get original volume: %+v volume control will not work!\n", err)
		return
	}

	if origVolume < 100 {
		err := mixerIncreaseVolume(Config().Global.Hardware.IO.VolumeButtonStep.VolUpStep, Config().Global.Software.Settings.InputDevice)
		if err != nil {
			log.Println("warn: TX Mic Increase Volume Failed! ", err)
		}
		origVolume, _ := volume.GetVolume(Config().Global.Software.Settings.InputDevice)
		log.Println("info: Volume UP (+) Now At ", origVolume, "%")
		if Config().Global.Hardware.TargetBoard == "rpi" {
			if LCDEnabled {
				showLCD("nil", "nil", "nil", "Volume + "+strconv.Itoa(origVolume))
			}
			if OLEDEnabled {
				oledDisplay(false, 6, OLEDStartColumn, "Volume "+strconv.Itoa(origVolume))
			}
			b.sevenSegment("localvolume", strconv.Itoa(origVolume))
		}
	} else {
		log.Println("debug: TX Mic Increase Volume")
		log.Println("info: Already at Maximum Possible Volume")
		if Config().Global.Hardware.TargetBoard == "rpi" {
			if LCDEnabled {
				showLCD("nil", "nil", "nil", "Max Vol")
			}
			if OLEDEnabled {
				oledDisplay(false, 6, OLEDStartColumn, "Max Vol")
			}
			b.sevenSegment("localvolume", "100")
		}
	}
	TTSEvent("digitalvolumeup")
}

func (b *Talkkonnect) cmdVolumeTXDown() {
	log.Printf("info: F6 pressed Volume Down (-) \n")
	origVolume, err := volume.GetVolume(Config().Global.Software.Settings.InputDevice)
	if err != nil {
		log.Printf("warn: unable to get original volume: %+v volume control will not work!\n", err)
		return
	}

	if origVolume > 0 {
		err := mixerIncreaseVolume(Config().Global.Hardware.IO.VolumeButtonStep.VolDownStep, Config().Global.Software.Settings.InputDevice)
		if err != nil {
			log.Println("error: TX Mic Decrease Volume Failed! ", err)
		}
		origVolume, _ := volume.GetVolume(Config().Global.Software.Settings.InputDevice)
		log.Println("info: Volume Down (-) Now At ", origVolume, "%")
		if Config().Global.Hardware.TargetBoard == "rpi" {
			if LCDEnabled {
				showLCD("nil", "nil", "nil", "Volume - "+strconv.Itoa(origVolume))
			}
			if OLEDEnabled {
				oledDisplay(false, 6, OLEDStartColumn, "Volume "+strconv.Itoa(origVolume))
			}
			b.sevenSegment("localvolume", strconv.Itoa(origVolume))
		}
	} else {
		log.Println("debug: TX Mic Increase Volume Already")
		log.Println("info: Already at Maximum Possible Volume")
		if Config().Global.Hardware.TargetBoard == "rpi" {
			if LCDEnabled {
				showLCD("nil", "nil", "nil", "Min Vol")
			}
			if OLEDEnabled {
				oledDisplay(false, 6, OLEDStartColumn, "Min Vol")
			}
			b.sevenSegment("localvolume", "0")
		}
	}
	TTSEvent("digitalvolumedown")
}

func (b *Talkkonnect) cmdListServerChannels() {
	log.Printf("debug: F7 pressed Channel List Requested \n")

	TTSEvent("listserverchannels")
	//List Server Channels from ChannelsList[]
	//	b.ParticipantLEDUpdate(true)
}

func (b *Talkkonnect) cmdStartTransmitting() error {
	log.Printf("debug: F8 pressed TX Mode Requested (Start Transmitting) \n")
	log.Println("info: Start Transmitting")
	sshRemoteReplyF("Start transmitting requested.\n")

	if !IsConnected.Load() {
		return commandFailed("Not connected to Mumble; cannot transmit.")
	}

	TTSEvent("starttransmitting")

	if IsPlayStream.Swap(false) {
		NowStreaming.Store(false)

		var eventSound EventSoundStruct = findEventSound("stream")
		if eventSound.Enabled {
			if s, err := strconv.ParseFloat(eventSound.Volume, 32); err == nil {
				b.playIntoStream(eventSound.FileName, float32(s))
			}
		}
	}

	if !b.IsTransmitting.Load() {
		time.Sleep(100 * time.Millisecond)
		b.TransmitStart()
		if !b.IsTransmitting.Load() {
			return commandFailed("Transmitting did not start, see the log for the reason.")
		}
	} else {
		log.Println("error: Already in Transmitting Mode")
		sshRemoteReplyF("Already transmitting.\n")
	}
	return nil
}

func (b *Talkkonnect) cmdStopTransmitting() {
	log.Printf("debug: F9 pressed RX Mode Request (Stop Transmitting) \n")
	log.Println("info: Stop Transmitting")
	sshRemoteReplyF("Stop transmitting requested.\n")

	TTSEvent("stoptransmitting")

	if IsPlayStream.Swap(false) {
		NowStreaming.Store(false)

		var eventSound EventSoundStruct = findEventSound("stream")
		if eventSound.Enabled {
			if s, err := strconv.ParseFloat(eventSound.Volume, 32); err == nil {
				b.playIntoStream(eventSound.FileName, float32(s))
			}
		}
	}

	if b.IsTransmitting.Load() {
		time.Sleep(100 * time.Millisecond)
		b.TransmitStop(true)
	} else {
		log.Println("info: Not Already Transmitting")
	}
}

func (b *Talkkonnect) cmdListOnlineUsers() error {
	log.Printf("debug: F10 pressed Online User(s) in Current Channel Requested \n")
	log.Println("info: F10 Online User(s) in Current Channel")

	TTSEvent("listonlineusers")

	if IsConnected.Load() {
		channel := b.currentChannel()
		log.Printf("info: Channel %#v Has %d Online User(s)", channel.name, channel.users)
		sshRemoteReplyF("Channel %q has %d online user(s)\n", channel.name, channel.users)
	}
	return b.ListUsers()
}

func (b *Talkkonnect) cmdPlayback() error {
	log.Printf("debug: F11 pressed Start/Stop Stream Stream into Current Channel Requested \n")
	log.Println("info: Stream into Current Channel")

	b.BackLightTimer()

	TTSEvent("playstream")

	if txLockedAgainst("the Stream") {
		return commandFailed("Not streaming, a panic alert is transmitting.")
	}

	if b.IsTransmitting.Load() {
		log.Println("alert: talkkonnect was already transmitting will now stop transmitting and start the stream")
		b.TransmitStop(false)
	}

	play := toggle(&IsPlayStream)
	NowStreaming.Store(play)

	if play && Config().Global.Software.Settings.StreamSendMessage {
		b.SendMessage(fmt.Sprintf("%s Streaming", b.Username), false)
	}

	var eventSound EventSoundStruct = findEventSound("stream")
	if eventSound.Enabled {
		if s, err := strconv.ParseFloat(eventSound.Volume, 32); err == nil {
			go b.playIntoStream(eventSound.FileName, float32(s))
		}
	}
	return nil
}

func (b *Talkkonnect) cmdGPSPosition() {
	log.Printf("debug: F12 pressed \n")
	log.Println("info: GPS details requested")

	TTSEvent("requestgpsposition")

	var i int = 0
	var tries int = 10
	for i = 0; i < tries; i++ {
		goodGPSRead, err := getGpsPosition(3)
		if err != nil {
			log.Println("error: GPS Function Returned Error Message", err)

			if Config().Global.Hardware.GPS.Enabled {
				if Config().Global.Hardware.GPS.GpsDiagSounds {
					eventSound := findEventSound("gpsDeviceError")
					if eventSound.Enabled {
						if v, err := strconv.Atoi(eventSound.Volume); err == nil {
							localMediaPlayer(eventSound.FileName, v, eventSound.Blocking, 0, 1)
							log.Printf("debug: Playing a GPS diagnostic sound")
						}
					}
				}
			}

			if Config().Global.Hardware.GPS.Enabled {
				if Config().Global.Hardware.LCD.Enabled && (Config().Global.Hardware.GPS.GpsDisplayShow || Config().Global.Hardware.Traccar.DeviceScreenEnabled) {
					showLCD("nil", "GPS ERR1", "GPS Device Error", "")
				}
				if Config().Global.Hardware.OLED.Enabled {
					oledDisplay(false, 4, OLEDStartColumn, "GPS ERR1 "+time.Now().Format("15:04:05"))
					oledDisplay(false, 5, OLEDStartColumn, "GPS Device Error")
					oledDisplay(false, 6, OLEDStartColumn, "")
					oledDisplay(false, 7, OLEDStartColumn, "")
				}
			}
			break
		}

		if goodGPSRead {
			break
		}
	}

	if i == tries {
		log.Println("warn: Could Not Get a Good GPS Read")

		if Config().Global.Hardware.GPS.Enabled {
			if Config().Global.Hardware.GPS.GpsDiagSounds {
				eventSound := findEventSound("gpsNoGoodRead")
				if eventSound.Enabled {
					if v, err := strconv.Atoi(eventSound.Volume); err == nil {
						localMediaPlayer(eventSound.FileName, v, eventSound.Blocking, 0, 1)
						log.Printf("debug: Playing a GPS diagnostic sound")
					}
				}
			}
		}
		//

		if Config().Global.Hardware.GPS.Enabled {
			if Config().Global.Hardware.LCD.Enabled && (Config().Global.Hardware.GPS.GpsDisplayShow || Config().Global.Hardware.Traccar.DeviceScreenEnabled) {
				showLCD("nil", "GPS ERR2", "No Good GPS Reading", "")
			}
			if Config().Global.Hardware.OLED.Enabled {
				oledDisplay(false, 4, OLEDStartColumn, "GPS ERR2 "+time.Now().Format("15:04:05"))
				oledDisplay(false, 5, OLEDStartColumn, "No Good GPS Reading")
				oledDisplay(false, 6, OLEDStartColumn, "")
				oledDisplay(false, 7, OLEDStartColumn, "")
			}
		}
	}
}

func (b *Talkkonnect) cmdQuitTalkkonnect() {
	log.Printf("debug: Ctrl-C Terminate Program Requested \n")
	duration := time.Since(StartTime)
	log.Printf("info: Talkkonnect Now Running For %v \n", secondsToHuman(int(duration.Seconds())))
	b.sevenSegment("bye", "")
	TTSEvent("quittalkkonnect")
	CleanUp(false)
}

func (b *Talkkonnect) cmdDebugStacktrace() {
	buf := make([]byte, 1<<16)
	stackSize := runtime.Stack(buf, true)
	var debug bytes.Buffer
	debug.WriteString(string(buf[0:stackSize]))
	scanner := bufio.NewScanner(&debug)
	var line int = 1
	log.Println("debug: Pressed Ctrl-D")
	log.Println("info: Stack Dump Requested")
	for scanner.Scan() {
		log.Printf("debug: line: %d %s\n", line, scanner.Text())
		line++
	}
	goStreamStats()
}

func (b *Talkkonnect) cmdSendEmail() {
	log.Printf("debug: Ctrl-E Pressed \n")
	log.Println("info: Send Email Requested")
	TTSEvent("sendemail")
	b.sendAlertEmail()
}

func (b *Talkkonnect) cmdConnPreviousServer() {
	log.Printf("debug: Ctrl-F Pressed \n")
	log.Println("info: Previous Server Requested")

	TTSEvent("previousserver")

	hopServer(-1)
}

func (b *Talkkonnect) cmdClearScreen() {
	reset()
	log.Printf("debug: Ctrl-L Pressed Cleared Screen \n")
	if Config().Global.Hardware.TargetBoard == "rpi" {
		if LCDEnabled {
			redrawLCD()
		}

		if OLEDEnabled {
			Oled.DisplayOn()
			LCDIsDark.Store(false)
			oledDisplay(true, 0, 0, "")
		}
	}
}

func (b *Talkkonnect) cmdRadioChannelMove(command string) {
	log.Printf("debug: Ctrl-M Radio Channel %v\n", command)
	if Config().Global.Hardware.TargetBoard == "rpi" {
		if Config().Global.Hardware.Radio.Enabled {
			if !(Config().Global.Hardware.Radio.Sa818.Enabled && Config().Global.Hardware.Radio.Sa818.Serial.Enabled) {
				log.Println("error: Radio Module Not Configured Properly")
			} else {
				if command == "Up" {
					go radioChannelIncrement("up")
				}
				if command == "Down" {
					go radioChannelIncrement("down")
				}
			}
		}
	}
}

func (b *Talkkonnect) cmdInternetRadioToggle() error {
	internetRadioQuickToggle(b)
	return internetRadioReply("Radio toggle")
}

func (b *Talkkonnect) cmdInternetRadioNext() error {
	internetRadioNextStation(b)
	return internetRadioReply("Radio next")
}

func (b *Talkkonnect) cmdInternetRadioPrev() error {
	internetRadioPrevStation(b)
	return internetRadioReply("Radio previous")
}

func (b *Talkkonnect) cmdInternetRadioVolUp() error {
	internetRadioVolUp()
	return internetRadioReply("Radio volume")
}

func (b *Talkkonnect) cmdInternetRadioVolDown() error {
	internetRadioVolDown()
	return internetRadioReply("Radio volume")
}

// cmdSetRadioVolume sets the volume of the internet radio, which is apart from the speaker
// volume and can amplify. A player that plays starts again, so do not call it for every step
// of a slider that moves.
func (b *Talkkonnect) cmdSetRadioVolume(percent int) error {
	if Config().Global.StreamingRadio.Enabled {
		if err := internetRadioSetVolume(percent); err != nil {
			return commandFailed("Radio volume not changed, %v.", err)
		}
	}
	return internetRadioReply("Radio volume")
}

func (b *Talkkonnect) cmdPingServers() {
	log.Printf("debug: Ctrl-O Pressed \n")
	log.Println("info: Ping Servers")
	TTSEvent("pingservers")
	b.pingServers()
}

var serverHops atomic.Int64 // asked for so far, up minus down

// hopServer restarts talkkonnect with another account. AccountIndex stays as it is: this
// connection is in use until then, and for good when the config cannot be changed.
func hopServer(step int64) {
	if AccountCount < 2 {
		return
	}
	next := (int64(AccountIndex) + serverHops.Add(step)) % int64(AccountCount)
	if next < 0 {
		next += int64(AccountCount)
	}
	modifyXMLTagServerHopping(ConfigXMLFile, int(next))
}

func (b *Talkkonnect) cmdConnNextServer() {
	log.Println("info: Next Server Requested Killing This Session, talkkonnect should be restarted by systemd")

	TTSEvent("nextserver")

	hopServer(1)
}

func (b *Talkkonnect) cmdRepeatTxLoop() {
	log.Printf("debug: Ctrl-R Pressed \n")
	log.Println("info: Repeat TX Test Requested")
	toggle(&isrepeattx)
	go b.repeatTx()
}

func (b *Talkkonnect) cmdScanChannels() error {
	log.Printf("debug: Ctrl-S Pressed \n")
	if ScanIsRunning() {
		log.Println("info: Stop Channel Scanning Requested")
	} else {
		log.Println("info: Start Channel Scanning Requested")
	}

	return b.Scan()
}

// cmdMulticastOn starts RTP multicast output at run time. It also sets the config
// flag so a later config reload does not silently switch it back off.
func (b *Talkkonnect) cmdMulticastOn() error {
	log.Println("info: Start Multicast Requested")

	if MulticastIsRunning() {
		sshRemoteReplyF("Multicast is already running to %s.\n", multicastUISnapshot().Group)
		return nil
	}

	changeConfig(func(config *ConfigStruct) { config.Global.Software.Multicast.Enabled = true })
	multicastConfigureFromXML()
	StartMulticastSender(appTalkkonnect)

	if status := multicastUISnapshot(); status.Running {
		sshRemoteReplyF("Multicast started to %s codec %s.\n", status.Group, status.Codec)
	} else {
		return commandFailed("Multicast could not be started, see the log for the reason.")
	}
	return nil
}

// cmdMulticastOff stops RTP multicast output at run time.
func (b *Talkkonnect) cmdMulticastOff() {
	log.Println("info: Stop Multicast Requested")

	if !MulticastIsRunning() {
		sshRemoteReplyF("Multicast is not running.\n")
		return
	}

	changeConfig(func(config *ConfigStruct) { config.Global.Software.Multicast.Enabled = false })
	StopMulticastSender()
	multicastConfigureFromXML()
	sshRemoteReplyF("Multicast stopped.\n")
}

func (b *Talkkonnect) cmdMulticastToggle() error {
	if MulticastIsRunning() {
		b.cmdMulticastOff()
		return nil
	}
	return b.cmdMulticastOn()
}

func cmdThanks() {
	log.Printf("debug: Ctrl-T Pressed \n")
	log.Println("info: Thanks and Acknowledgements Screen Request ")
	talkkonnectAcknowledgements("\x1b[0;44m") // add blue background to banner reference https://www.lihaoyi.com/post/BuildyourownCommandLinewithANSIescapecodes.html#background-colors
}

func (b *Talkkonnect) cmdShowUptime() {
	log.Printf("debug: Ctrl-U Pressed \n")
	log.Println("info: Talkkonnect Uptime Request ")
	duration := time.Since(StartTime)
	human := secondsToHuman(int(duration.Seconds()))
	log.Printf("info: Talkkonnect Now Running For %v \n", human)
	sshRemoteReplyF("Uptime: %s\n", human)
}

func (b *Talkkonnect) cmdDisplayVersion() {
	log.Printf("debug: Ctrl-V Pressed \n")
	log.Println("info: Talkkonnect Version Request ")
	releasedVersion := checkGitHubVersion()
	if talkkonnectVersion != releasedVersion {
		log.Printf("warn: Ver %v Rel %v (Different Ver %v Available!)\n", talkkonnectVersion, talkkonnectReleased, releasedVersion)
		sshRemoteReplyF("Version %v release %v (update available: %v)\n", talkkonnectVersion, talkkonnectReleased, releasedVersion)
	} else {
		log.Printf("info: Ver %v Rel %v (Latest Release)\n", talkkonnectVersion, talkkonnectReleased)
		sshRemoteReplyF("Version %v release %v (latest)\n", talkkonnectVersion, talkkonnectReleased)
	}
}

func (b *Talkkonnect) cmdDumpXMLConfig() {
	log.Printf("debug: Ctrl-X Pressed \n")
	log.Println("info: Print XML Config " + ConfigXMLFile)
	TTSEvent("printxmlconfig")
	printxmlconfig()
	sshRemoteReplyF("\nDetailed XML listing was written to the talkkonnect log (%s).\n", Config().Global.Software.Settings.LogFilenameAndPath)
}

func (b *Talkkonnect) cmdPlayRepeaterTone() {
	log.Printf("debug: Ctrl-G Pressed \n")
	log.Println("info: Play Repeater Tone on Speaker and Simulate RX Signal")

	if !Config().Global.Software.Sounds.Repeatertone.Enabled {
		log.Println("warn: Repeater Tone Disabled by Config")
		return
	}

	b.BackLightTimer()

	log.Printf("freq=%+v\n", Config().Global.Software.Sounds.Repeatertone.Sound.ToneFrequencyHz)
	b.PlayTone(Config().Global.Software.Sounds.Repeatertone.Sound.ToneFrequencyHz, float32(Config().Global.Software.Sounds.Repeatertone.Sound.ToneDurationSec), Config().Global.Software.Sounds.Repeatertone.Sound.Direction, true)
}

func (b *Talkkonnect) cmdLiveReload() {
	log.Printf("debug: Ctrl-B Pressed \n")
	log.Println("info: XML Config Live Reload")
	err := readxmlconfig(ConfigXMLFile, true)
	if err != nil {
		log.Println("error: Config Not Reloaded, Keeping the Settings in Use: ", err)
		sshRemoteReplyF("Config not reloaded, keeping the settings in use: %v\n", err)
	}
}

func cmdSanityCheck() {
	log.Printf("debug: Ctrl-H Pressed \n")
	log.Println("info: XML Sanity Checker")
	CheckConfigSanity()
}
