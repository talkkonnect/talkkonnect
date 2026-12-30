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
 * talKKonnectContributor(s):
 *
 * Suvir Kumar <suvir@talkkonnect.com>
 *
 * My Blog is at www.talkkonnect.com
 * The source code is hosted at github.com/talkkonnect
 *
 * MQTT License Details Copyright (c) 2013 IBM Corp.
 *
 * This project is dual licensed under the Eclipse Public License 1.0 and the
 * Eclipse Distribution License 1.0 as described in the epl-v10 and edl-v10 files.
 * The EDL is copied below in order to pass the pkg.go.dev license check (https://pkg.go.dev/license-policy).
 * Eclipse Distribution License - v 1.0
 * Copyright (c) 2007, Eclipse Foundation, Inc. and its licensors.
 * All rights reserved.
 * Redistribution and use in source and binary forms, with or without modification, are permitted provided that the following conditions are met:
 *
 * Redistributions of source code must retain the above copyright notice, this list of conditions and the following disclaimer.
 * Redistributions in binary form must reproduce the above copyright notice, this list of conditions and the following disclaimer in the documentation and/or other materials provided with the distribution.
 * Neither the name of the Eclipse Foundation, Inc. nor the names of its contributors may be used to endorse or promote products derived from this software without specific prior written permission.
 * THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
 * All rights reserved. This program and the accompanying materials are made available under the terms of the Eclipse Public License v1.0
 * which accompanies this distribution, and is available at http://www.eclipse.org/legal/epl-v10.html
 *
 */

package talkkonnect

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	MQTT "github.com/eclipse/paho.mqtt.golang"
)

var MQTTClient atomic.Pointer[MQTT.Client] // nil until there is one

func (b *Talkkonnect) mqttsubscribe() {
	if !Config().Global.Software.RemoteControl.MQTT.Enabled {
		return
	}

	ctx := b.MasterCtx
	if ctx == nil {
		ctx = context.Background()
	}

	log.Printf("info: MQTT Subscription Information")
	log.Printf("info: MQTT Broker      : %s\n", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTBroker)
	log.Printf("debug: MQTT clientid    : %s\n", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTId)
	log.Printf("debug: MQTT user        : %s\n", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTUser)
	log.Printf("debug: MQTT password    : %s\n", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTPassword)
	log.Printf("info: Subscribed topic : %s\n", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTSubTopic)

	tlsConfig := &tls.Config{InsecureSkipVerify: true, ClientAuth: tls.NoClientCert}

	attempts := 1 + len(mumbleMQTTBackoffDelays)
	for i := 0; i < attempts; i++ {
		if i > 0 {
			d := mumbleMQTTBackoffDelays[i-1]
			if err := sleepBackoff(ctx, d); err != nil {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		default:
		}

		connOpts := MQTT.NewClientOptions().
			AddBroker(Config().Global.Software.RemoteControl.MQTT.Settings.MQTTBroker).
			SetClientID(Config().Global.Software.RemoteControl.MQTT.Settings.MQTTId).
			SetCleanSession(true)
		if Config().Global.Software.RemoteControl.MQTT.Settings.MQTTUser != "" {
			connOpts.SetUsername(Config().Global.Software.RemoteControl.MQTT.Settings.MQTTUser)
			if Config().Global.Software.RemoteControl.MQTT.Settings.MQTTPassword != "" {
				connOpts.SetPassword(Config().Global.Software.RemoteControl.MQTT.Settings.MQTTPassword)
			}
		}
		connOpts.SetTLSConfig(tlsConfig)

		connOpts.OnConnect = func(c MQTT.Client) {
			if token := c.Subscribe(Config().Global.Software.RemoteControl.MQTT.Settings.MQTTSubTopic, byte(Config().Global.Software.RemoteControl.MQTT.Settings.MQTTQos), b.onMessageReceived); token.Wait() && token.Error() != nil {
				log.Printf("error: MQTT subscribe token error: %v\n", token.Error())
				return
			}
		}

		client := MQTT.NewClient(connOpts)
		MQTTClient.Store(&client)
		token := client.Connect()
		token.Wait()
		if token.Error() != nil {
			log.Printf("warn: MQTT connect attempt %d/%d failed: %v\n", i+1, attempts, token.Error())
			continue
		}
		log.Printf("info: Connected to     : %s\n", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTBroker)
		return
	}

	log.Println("alert: MQTT broker unreachable after exponential backoff")
	FatalCleanUp("MQTT broker unreachable after exponential backoff")
}

func MQTTPublish(mqttPayload string) {
	client := MQTTClient.Load()
	if client == nil {
		log.Println("error: Cannot Publish to MQTT, It Is Not Enabled or Not Connected Yet")
		return
	}
	token := (*client).Publish(Config().Global.Software.RemoteControl.MQTT.Settings.MQTTPubTopic, Config().Global.Software.RemoteControl.MQTT.Settings.MQTTQos, Config().Global.Software.RemoteControl.MQTT.Settings.MQTTRetained, mqttPayload)
	SafeGo(func() {
		<-token.Done()
		if token.Error() != nil {
			log.Println("error: ", token.Error())
		} else {
			log.Printf("info: Successfully Published MQTT Topic %v Payload %v\n", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTPubTopic, mqttPayload)
		}
	})
}

func (b *Talkkonnect) onMessageReceived(client MQTT.Client, message MQTT.Message) {

	var (
		CommandDefined bool
		PayLoad        string
	)

	funcs := map[string]interface{}{
		"displaymenu":        b.cmdDisplayMenu,
		"channelup":          b.cmdChannelUp,
		"channeldown":        b.cmdChannelDown,
		"muteunmute":         b.cmdMuteUnmute,
		"currentrxvolume":    b.cmdCurrentRXVolume,
		"volumerxup":         b.cmdVolumeRXUp,
		"volumerxdown":       b.cmdVolumeRXDown,
		"currenttxvolume":    b.cmdCurrentTXVolume,
		"volumetxup":         b.cmdVolumeTXUp,
		"volumetxdown":       b.cmdVolumeTXDown,
		"listserverchannels": b.cmdListServerChannels,
		"starttransmitting":  b.cmdStartTransmitting,
		"stoptransmitting":   b.cmdStopTransmitting,
		"listonlineusers":    b.cmdListOnlineUsers,
		"playback":           b.cmdPlayback,
		"gpsposition":        b.cmdGPSPosition,
		"sendemail":          b.cmdSendEmail,
		"previousserver":     b.cmdConnPreviousServer,
		"connnextserver":     b.cmdConnNextServer,
		"clearscreen":        b.cmdClearScreen,
		"pingservers":        b.cmdPingServers,
		"panicsimulation":    b.cmdPanicSimulation,
		"repeattxloop":       b.cmdRepeatTxLoop,
		"scanchannels":       b.cmdScanChannels,
		"thanks":             cmdThanks,
		"showuptime":         b.cmdShowUptime,
		"dumpxmlconfig":      b.cmdDumpXMLConfig,
		"announcement":       b.cmdAnnouncement,
		"voicetargetset":     b.cmdSendVoiceTargets,
		"listeningstart":     b.cmdListeningStart,
		"listeningstop":      b.cmdListeningStop,
		"radiotoggle":        b.cmdInternetRadioToggle,
		"radionext":          b.cmdInternetRadioNext,
		"radioprev":          b.cmdInternetRadioPrev,
		"radiovolup":         b.cmdInternetRadioVolUp,
		"radiovoldown":       b.cmdInternetRadioVolDown,
		"multicaston":        b.cmdMulticastOn,
		"multicastoff":       b.cmdMulticastOff,
		"multicasttoggle":    b.cmdMulticastToggle,
		"voxon":              b.cmdVOXOn,
		"voxoff":             b.cmdVOXOff,
		"voxtoggle":          b.cmdVOXToggle,
		"replaylast":         b.cmdReplayLast,
		"replaymissed":       b.cmdReplayMissed,
		"replaystop":         b.cmdReplayStop,
		"quanshengstatus":    b.cmdQuanshengStatus,
		"quanshengkeys":      b.cmdQuanshengKeys,
		"quanshengptton":     b.cmdQuanshengPTTOn,
		"quanshengpttoff":    b.cmdQuanshengPTTOff,
		"attention":          attention}

	PayLoad = strings.ToLower(string(message.Payload()))
	log.Printf("info: Received MQTT message on topic: %s Payload: %s\n", message.Topic(), PayLoad)

	byteCommand := strings.Split(strings.ToLower(PayLoad), ":")
	stringCommand := strings.Join(byteCommand[:], "")
	Command := strings.Split(stringCommand, " ")

	for _, mqttcommand := range Config().Global.Software.RemoteControl.MQTT.Commands.Command {
		if Command[0] == strings.ToLower(mqttcommand.Action) {
			CommandDefined = true
			break
		}
	}

	if !CommandDefined {
		log.Printf("error: MQTT Command %v Not Defined\n", Command[0])
		return
	}

	for _, mqttcommand := range Config().Global.Software.RemoteControl.MQTT.Commands.Command {
		if strings.Contains(Command[0], mqttcommand.Action) {
			if mqttcommand.Enabled {
				log.Print("alert : mqttcommand ", mqttcommand)
				var Err error
				switch Command[0] {
				case "muteunmute":
					if len(Command) == 2 {
						if Command[1] == "toggle" {
							_, Err = b.Call(funcs, mqttcommand.Action, "toggle")
						}
						if Command[1] == "mute" {
							_, Err = b.Call(funcs, mqttcommand.Action, "mute")
						}
						if Command[1] == "unmute" {
							_, Err = b.Call(funcs, mqttcommand.Action, "unmute")
						}
					} else {
						log.Println("error: Malformed MQTT Command")
					}
				case "attention":
					if len(Command) == 2 {
						if Command[1] == "blink" {
							_, Err = b.Call(funcs, mqttcommand.Action, "blink")
						}
						if Command[1] == "on" {
							_, Err = b.Call(funcs, mqttcommand.Action, "on")
						}
						if Command[1] == "off" {
							_, Err = b.Call(funcs, mqttcommand.Action, "off")
						}
					} else {
						log.Println("error: Malformed MQTT Command")
					}
				case "relay":
					if len(Command) == 3 {
						Err = relay(Command[1], Command[2])
					} else {
						Err = errors.New("want a relay number and on, off or pulse, e.g. relay 1 on")
					}
				case "voicetargetset":
					if len(Command) == 2 {
						id, err := strconv.Atoi(Command[1])
						if err != nil {
							return
						}
						if id >= 0 && id <= int(voiceTargetMaxID) {
							_, Err = b.Call(funcs, mqttcommand.Action, uint32(id))
						} else {
							log.Println("error: Value of Target ID Not In Range (0-30) ", id)
						}
					} else {
						log.Println("error: Malformed MQTT Command")
					}
				case "quanshengkeys":
					if len(Command) >= 2 {
						_, Err = b.Call(funcs, mqttcommand.Action, strings.Join(Command[1:], " "))
					} else {
						log.Println("error: Malformed MQTT Command quanshengkeys requires a key sequence, e.g. quanshengkeys 145500")
					}
				case "announcement":
					if len(Command) == 2 && strings.TrimSpace(Command[1]) != "" {
						_, Err = b.Call(funcs, mqttcommand.Action, strings.TrimSpace(Command[1]))
					} else {
						log.Println("error: Malformed MQTT Command announcement requires profile id, e.g. announcement main_announcement")
					}
				default:
					if len(Command) == 1 {
						_, Err = b.Call(funcs, mqttcommand.Action)
					}
				}

				if Err == nil {
					log.Printf("MQTT Command %v Processed", Command)
				} else {
					log.Printf("error: MQTT Command %v Failed: %v", Command, Err)
				}
			}
		}
	}
}

func attention(command string) {
	switch command {
	case "blink":
		for i := 0; i < Config().Global.Software.RemoteControl.MQTT.Settings.MQTTAttentionBlinkTimes; i++ {
			GPIOOutPin("attention", "on")
			time.Sleep(time.Duration(Config().Global.Software.RemoteControl.MQTT.Settings.MQTTAttentionBlinkmsecs) * time.Millisecond)
			GPIOOutPin("attention", "off")
			time.Sleep(time.Duration(Config().Global.Software.RemoteControl.MQTT.Settings.MQTTAttentionBlinkmsecs) * time.Millisecond)
		}
	case "on":
		GPIOOutPin("attention", "on")
	case "off":
		GPIOOutPin("attention", "off")
	}
}

// relay switches the output pin named relay0, relay1 or relay2.
func relay(number string, command string) error {
	if number != "0" && number != "1" && number != "2" {
		return fmt.Errorf("there is no relay %q, only 0, 1 and 2", number)
	}
	if command != "on" && command != "off" && command != "pulse" {
		return fmt.Errorf("a relay cannot do %q, only on, off and pulse", command)
	}
	if Config().Global.Hardware.TargetBoard != "rpi" {
		return errors.New("relays need targetboard=\"rpi\"")
	}
	name := "relay" + number
	for _, io := range Config().Global.Hardware.IO.Pins.Pin {
		if io.Enabled && io.Direction == "output" && io.Name == name {
			GPIOOutPin(name, command)
			return nil
		}
	}
	return fmt.Errorf("no enabled output pin is named %q", name)
}
