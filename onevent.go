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
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

var prevParticipantCount = 1
var participantsLED bool = false

func (b *Talkkonnect) OnConnect(e *gumble.ConnectEvent) {
	if Config().Global.Hardware.TargetBoard == "rpi" {
		GPIOOutPin("online", "on")
		//MyLedStripOnlineLEDOn()
	}

	requestAllPermissions(e.Client)
	b.Client.Store(e.Client) // before IsConnected, which tells other goroutines they may use it
	IsConnected.Store(true)
	//MyLedStripOnlineLEDOn()
	ConnectAttempts = 1

	//serialize tokens send one by one from slice to server
	if len(Tokens[AccountIndex]) > 0 {
		ATokens := make(gumble.AccessTokens, len(Tokens[AccountIndex]))
		copy(ATokens[:], Tokens[AccountIndex])
		b.Client.Load().Send(ATokens)
	}

	log.Printf("info: Connected to %s Address %s on attempt %d index [%d] ", b.Name, b.Client.Load().Conn.RemoteAddr(), b.ConnectAttempts, AccountIndex)

	logVoiceBitrate(e)

	if e.WelcomeMessage != nil {
		var tmessage string = fmt.Sprintf("%v", esc(*e.WelcomeMessage))
		for _, line := range strings.Split(strings.TrimSpace(tmessage), "\n") {
			log.Println("info: ", strings.TrimSpace(line))
		}
		if welcome := uiMessageText(*e.WelcomeMessage); welcome != "" {
			RecordUILastMessage("", welcome)
		}
	}

	if Config().Global.Hardware.TargetBoard == "rpi" {
		if LCDEnabled {
			showLCD(b.Name, "("+strconv.Itoa(len(b.Client.Load().Self.Channel.Users))+")"+b.Client.Load().Self.Channel.Name, "nil", "nil")
		}
		if OLEDEnabled {
			LCDIsDark.Store(false)
			oledDisplay(true, 0, 0, "")                    // clear the screen
			oledDisplay(false, 0, OLEDStartColumn, b.Name) //b.Address
			oledDisplay(false, 1, OLEDStartColumn, "("+strconv.Itoa(len(b.Client.Load().Self.Channel.Users))+")"+b.Client.Load().Self.Channel.Name)
			oledDisplay(false, 6, OLEDStartColumn, "Please Visit")
			oledDisplay(false, 7, OLEDStartColumn, "www.talkkonnect.com")
		}
	}

	if b.ChannelName != "" {
		b.ChangeChannel(b.ChannelName)
	}
}

func (b *Talkkonnect) OnDisconnect(e *gumble.DisconnectEvent) {
	var reason string

	if Config().Global.Hardware.TargetBoard == "rpi" {
		b.BackLightTimer()
		GPIOOutPin("online", "off")
		GPIOOutAll("led/relay", "off")
	}

	//1 DisconnectError DisconnectType = iota + 1
	if e.Type.Has(1) {
		reason = "[error]"
	}

	//2 DisconnectKicked
	if e.Type.Has(2) {
		reason = "[kicked]"
	}

	//4 DisconnectBanned
	if e.Type.Has(3) {
		reason = "[banned]"
	}

	//8 DisconnectUser
	if e.Type.Has(4) {
		reason = "[user]"
	}

	IsConnected.Store(false)
	// The server holds voice targets per session, so whatever was set is gone.
	ClearUIVoiceTarget()
	//MyLedStripOnlineLEDOff()

	b.cancelConnectionContext()
	b.abandonTransmit()

	// Do not auto-reconnect if kicked or banned — operator intervention required.
	if e.Type.Has(2) || e.Type.Has(3) {
		FatalCleanUp("Connection to Mumble Server " + b.Address + " Lost Reason " + reason)
		return
	}

	log.Printf("warn: Connection to Mumble Server %s lost (%s); scheduling reconnect\n", b.Address, reason)
	b.scheduleMumbleReconnect(reason)
}

var messageSounds struct {
	mu      sync.Mutex
	waiting []func()
	playing bool
}

// afterEarlierMessages runs play when what came before has been heard: the sound of a message
// and then its text, one message after the other. It does not wait, because OnTextMessage runs
// on the goroutine that reads from the server, and nobody would be heard until it returns.
func afterEarlierMessages(play func()) {
	messageSounds.mu.Lock()
	defer messageSounds.mu.Unlock()
	messageSounds.waiting = append(messageSounds.waiting, play)
	if messageSounds.playing {
		return
	}
	messageSounds.playing = true
	SafeGo(playMessageSounds)
}

func playMessageSounds() {
	for {
		messageSounds.mu.Lock()
		if len(messageSounds.waiting) == 0 {
			messageSounds.playing = false
			messageSounds.mu.Unlock()
			return
		}
		play := messageSounds.waiting[0]
		messageSounds.waiting = messageSounds.waiting[1:]
		messageSounds.mu.Unlock()

		done := make(chan struct{})
		SafeGo(func() { // a panic in one must not silence the rest
			defer close(done)
			play()
		})
		<-done
	}
}

func (b *Talkkonnect) OnTextMessage(e *gumble.TextMessageEvent) {
	if Config().Global.Hardware.TargetBoard == "rpi" {
		b.BackLightTimer()
	}

	var eventSound EventSoundStruct = findEventSound("message")
	if eventSound.Enabled {
		if v, err := strconv.Atoi(eventSound.Volume); err == nil {
			play := func() { localMediaPlayer(eventSound.FileName, v, eventSound.Blocking, 0, 1) }
			if eventSound.Blocking {
				afterEarlierMessages(play)
			} else {
				play()
			}
		}
	}

	var tmessage string
	if len(cleanstring(e.Message)) > 105 {
		log.Println("warn: Message Too Long to Be Displayed on Screen")
		tmessage = strings.TrimSpace(cleanstring(e.Message)[:105])
	} else {
		tmessage = strings.TrimSpace(cleanstring(e.Message))
	}

	var sender string
	var uiSender string

	if e.Sender != nil {
		sender = strings.TrimSpace(cleanstring(e.Sender.Name))
		uiSender = uiMessageSender(e.Sender.Name)
		log.Println("info: Sender Name is ", sender)
	}
	RecordUILastMessage(uiSender, uiMessageText(e.Message))

	for _, tts := range Config().Global.Software.TTS.Sound {
		if tts.Action == "message" {
			if tts.Enabled {
				msgText := uiMessageText(e.Message)
				if msgText == "" {
					break
				}
				lang := ttsLanguageForMessage(msgText)
				if Config().Global.Software.TTSMessages.TTSMessageFromTag {
					msgText = fmt.Sprintf("Message from %v %v", sender, msgText)
				}
				afterEarlierMessages(func() {
					b.TTSPlayerMessage(msgText, Config().Global.Software.TTSMessages.LocalPlay, Config().Global.Software.TTSMessages.PlayIntoStream, lang)
				})
			}
		}
	}

	if Config().Global.Hardware.TargetBoard == "rpi" {
		if LCDEnabled {
			showLCD("Msg From "+sender, tmessage, "nil", "nil")
		}
		if OLEDEnabled {
			oledDisplay(false, 2, OLEDStartColumn, "Msg From "+sender)
			if len(tmessage) <= 21 {
				oledDisplay(false, 3, OLEDStartColumn, tmessage)
				oledDisplay(false, 4, OLEDStartColumn, "")
				oledDisplay(false, 5, OLEDStartColumn, "")
				oledDisplay(false, 6, OLEDStartColumn, "")
				oledDisplay(false, 7, OLEDStartColumn, "")
				return
			}
			if len(tmessage) <= 42 {
				oledDisplay(false, 3, OLEDStartColumn, tmessage[0:21])
				oledDisplay(false, 4, OLEDStartColumn, tmessage[21:])
				oledDisplay(false, 5, OLEDStartColumn, "")
				oledDisplay(false, 6, OLEDStartColumn, "")
				oledDisplay(false, 7, OLEDStartColumn, "")
				return
			}
			if len(tmessage) <= 63 {
				oledDisplay(false, 3, OLEDStartColumn, tmessage[0:21])
				oledDisplay(false, 4, OLEDStartColumn, tmessage[21:42])
				oledDisplay(false, 5, OLEDStartColumn, tmessage[42:])
				oledDisplay(false, 6, OLEDStartColumn, "")
				oledDisplay(false, 7, OLEDStartColumn, "")
				return
			}
			if len(tmessage) <= 84 {
				oledDisplay(false, 3, OLEDStartColumn, tmessage[0:21])
				oledDisplay(false, 4, OLEDStartColumn, tmessage[21:42])
				oledDisplay(false, 5, OLEDStartColumn, tmessage[42:63])
				oledDisplay(false, 6, OLEDStartColumn, tmessage[63:])
				oledDisplay(false, 7, OLEDStartColumn, "")
				return
			}
			if len(tmessage) <= 105 {
				oledDisplay(false, 3, OLEDStartColumn, tmessage[0:20])
				oledDisplay(false, 4, OLEDStartColumn, tmessage[21:44])
				oledDisplay(false, 5, OLEDStartColumn, tmessage[42:63])
				oledDisplay(false, 6, OLEDStartColumn, tmessage[63:84])
				oledDisplay(false, 7, OLEDStartColumn, tmessage[84:])
				return
			}
		}
	}

}

func (b *Talkkonnect) OnUserChange(e *gumble.UserChangeEvent) {
	b.BackLightTimer()
	b.voiceTargetUserChanged(e)

	var info string = ""
	var shortInfo string = ""

	// Do not cancel per-user audio goroutines on UserChangeDisconnected. Gumble has closed the
	// user's audio channel by now, which ends them once the last words have been heard.

	//1 UserChangeConnected
	if e.Type.Has(1) {
		info = info + "[connected]"
		shortInfo = "Conn " + time.Now().Format("15:04:05")
	}

	//2 UserChangeDisconnected
	if e.Type.Has(2) {
		info = info + "[disconnected]"
		shortInfo = "Disconn " + time.Now().Format("15:04:05")
	}

	//4 UserChangeKicked
	if e.Type.Has(4) {
		info = info + "[kicked]"
		shortInfo = "Kick " + time.Now().Format("15:04:05")
	}

	//8 UserChangeBanned
	if e.Type.Has(8) {
		info = info + "[banned]"
		shortInfo = "Ban " + time.Now().Format("15:04:05")
	}

	//16 UserChangeRegistered
	if e.Type.Has(16) {
		info = info + "[registered]"
	}

	//32 UserChangeUnregistered
	if e.Type.Has(32) {
		info = info + "[unregistered]"
	}

	//64 UserChangeName
	if e.Type.Has(64) {
		info = info + "[changed name]"
	}

	//128 UserChangeChannel
	if e.Type.Has(128) {
		if OLEDEnabled {
			oledDisplay(false, 1, OLEDStartColumn, "("+strconv.Itoa(len(b.Client.Load().Self.Channel.Users))+")"+b.Client.Load().Self.Channel.Name)
		}
		info = info + "[changed channel]"
		if !e.Type.Has(1) {
			shortInfo = "Chg Chan " + time.Now().Format("15:04:05")
		}
	}

	//256 UserChangeComment
	if e.Type.Has(256) {
		info = info + "[changed comment]"
	}

	//512 UserChangeAudio
	if e.Type.Has(512) {
		info = info + "[changed audio]"
	}

	//1024 UserChangeTexture
	if e.Type.Has(1024) {
		info = info + "[changed texture]"
	}

	//2048 UserChangePrioritySpeaker
	if e.Type.Has(2048) {
		info = info + "[changed priority speaker]"
	}

	//4096 UserChangeRecording
	if e.Type.Has(4096) {
		info = info + "[change recording]"
	}

	//8192 UserChangeStats
	if e.Type.Has(8192) {
		info = info + "[change stats]"
	}

	if e.Type.Has(1) || e.Type.Has(2) || e.Type.Has(128) {
		prevSnap := prevParticipantCount
		currSnap := len(b.Client.Load().Self.Channel.Users)
		if currSnap > 1 && currSnap != prevSnap {
			GPIOOutPin("participants", "on")
			participantsLED = true
			b.BackLightTimer()
		}
		if currSnap == 1 && participantsLED {
			GPIOOutPin("participants", "off")
			participantsLED = false
			b.BackLightTimer()
		}
		if currSnap != prevSnap {
			b.BackLightTimer()
			if Config().Global.Hardware.TargetBoard == "rpi" {
				if LCDEnabled {
					showLCD("Online/RX", "("+strconv.Itoa(currSnap)+")"+b.Client.Load().Self.Channel.Name, "nil", "nil")
				}
				if OLEDEnabled {
					oledDisplay(false, 0, OLEDStartColumn, "Online/RX") //b.Name
					oledDisplay(false, 1, OLEDStartColumn, "("+strconv.Itoa(currSnap)+")"+b.Client.Load().Self.Channel.Name)
					oledDisplay(false, 6, OLEDStartColumn, "Please Visit")
					oledDisplay(false, 7, OLEDStartColumn, "www.talkkonnect.com")
				}
			}

			// gumble runs OnUserChange on the TCP read goroutine; voice may arrive as UDPTunnel
			// on the same loop. Blocking localMediaPlayer / Speak here stops all RX until they return.
			prevParticipantCount = currSnap
			userName := ""
			if e.User != nil {
				userName = cleanstring(e.User.Name)
			}
			hasDisconnect := e.Type.Has(2)
			hasChannel := e.Type.Has(128)
			ttsVol := Config().Global.Software.TTS.Volumelevel
			ttsLang := Config().Global.Software.TTSMessages.TTSLanguage
			go func(name string, hasDisconnect, hasChannel bool, prevCount, currCount int, vol int, lang string) {
				var toSpeakEvent string
				var eventSound EventSoundStruct
				if hasDisconnect {
					eventSound = findEventSound("leftchannel")
					if eventSound.Enabled {
						if v, err := strconv.Atoi(eventSound.Volume); err == nil {
							localMediaPlayer(eventSound.FileName, v, eventSound.Blocking, 0, 1)
						}
					}
					toSpeakEvent = name + " Has Disconnected "
				}
				if hasChannel {
					if currCount < prevCount {
						eventSound = findEventSound("leftchannel")
						if eventSound.Enabled {
							if v, err := strconv.Atoi(eventSound.Volume); err == nil {
								localMediaPlayer(eventSound.FileName, v, eventSound.Blocking, 0, 1)
							}
						}
						toSpeakEvent = name + " Has Left Channel "
					} else {
						eventSound = findEventSound("joinedchannel")
						if eventSound.Enabled {
							if v, err := strconv.Atoi(eventSound.Volume); err == nil {
								localMediaPlayer(eventSound.FileName, v, eventSound.Blocking, 0, 1)
							}
						}
						toSpeakEvent = name + " Has Joined Channel "
					}
				}
				for _, tts := range Config().Global.Software.TTS.Sound {
					if tts.Action == "leftjoinedchannel" {
						if tts.Enabled {
							if v, err := strconv.Atoi(eventSound.Volume); err == nil {
								localMediaPlayer(eventSound.FileName, v, eventSound.Blocking, 0, 1)
							}
						}
					}
					if tts.Action == "participants" {
						if tts.Enabled {
							b.Speak(toSpeakEvent, "local", vol, 0, 1, lang)
						}
					}
				}
			}(userName, hasDisconnect, hasChannel, prevSnap, currSnap, ttsVol, ttsLang)
		}

		if e.User != nil && b.Client.Load().Self.Channel.Name == e.User.Channel.Name {
			b.BackLightTimer()
			if e.User.Name != b.Client.Load().Self.Name {
				log.Printf("info: This Channel %v User %v, type bin=%v, type char info=%v\n", e.User.Channel.Name, e.User.Name, e.Type, info)
				go joinedLeftScreen(e.User.Name, shortInfo)
				return
			}
		}
	}
}

func (b *Talkkonnect) OnPermissionDenied(e *gumble.PermissionDeniedEvent) {

	switch e.Type {
	case gumble.PermissionDeniedPermission:
		log.Printf("warn: Permission Denied For Channel ID %v Channel Name %v\n", e.Channel.ID, e.Channel.Name)
	case gumble.PermissionDeniedSuperUser:
		log.Println("cannot modify SuperUser")
	case gumble.PermissionDeniedInvalidChannelName:
		log.Println("invalid channel name")
	case gumble.PermissionDeniedTextTooLong:
		log.Println("text too long")
	case gumble.PermissionDeniedTemporaryChannel:
		log.Println("temporary channel")
	case gumble.PermissionDeniedMissingCertificate:
		log.Println("missing certificate")
	case gumble.PermissionDeniedInvalidUserName:
		log.Println("invalid user name")
	case gumble.PermissionDeniedChannelFull:
		log.Println("channel full")
	case gumble.PermissionDeniedNestingLimit:
		log.Println("nesting limit")
	case gumble.PermissionDeniedOther:
		log.Println("other")
	}
}

func (b *Talkkonnect) OnChannelChange(e *gumble.ChannelChangeEvent) {
	b.voiceTargetChannelChanged(e)
	// gumble detaches a removed channel from its client before raising this event, so
	// calling RequestPermission or Permission on it would dereference a nil client.
	if e.Type.Has(gumble.ChannelChangeRemoved) {
		forgetAccessableChannel(e.Channel.ID)
		return
	}
	permission := e.Channel.Permission()
	// The server answers every query and gumble reports each answer as a permission
	// change, so querying again on an answer loops forever at network speed. A
	// permission change without a permission means the server flushed them (for example
	// after an ACL edit), and only then is a new query needed.
	if !e.Type.Has(gumble.ChannelChangePermission) || permission == nil {
		e.Channel.RequestPermission()
	}
	if permission != nil {
		if *permission&gumble.PermissionEnter != 0 {
			setAccessableChannel(e.Channel.ID, e.Channel.Name)
		} else {
			forgetAccessableChannel(e.Channel.ID)
		}
	}
}

func (b *Talkkonnect) OnUserList(e *gumble.UserListEvent) {
	log.Println("alert: On User List Event Detected")
}

func (b *Talkkonnect) OnACL(e *gumble.ACLEvent) {
	log.Println("alert: On ACL Event Detected")
}

func (b *Talkkonnect) OnBanList(e *gumble.BanListEvent) {
	log.Println("alert: OnBanList Event Detected")
}

func (b *Talkkonnect) OnContextActionChange(e *gumble.ContextActionChangeEvent) {
	log.Println("alert: OnContextActionChange Event Detected")
}

func (b *Talkkonnect) OnServerConfig(e *gumble.ServerConfigEvent) {
	//placeholder
}
