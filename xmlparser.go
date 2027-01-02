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
 * The Initial Developer of the Original Code is Suvir Kumar <suvir@talkkonnect.com>
 *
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
 * xmlparser.go -> talkkonnect functionality to read from XML file and populate global variables
 */

package talkkonnect

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	evdev "github.com/gvalkov/golang-evdev"
	goled "github.com/talkkonnect/go-oled-i2c"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumbleffmpeg"
	"github.com/talkkonnect/sa818"
	"golang.org/x/sys/unix"
)

type ConfigStruct struct {
	XMLName  xml.Name `xml:"document"`
	Accounts struct {
		Account []struct {
			Name             string `xml:"name,attr"`
			Default          bool   `xml:"default,attr"`
			ServerAndPort    string `xml:"serverandport"`
			UserName         string `xml:"username"`
			Password         string `xml:"password"`
			Insecure         bool   `xml:"insecure"`
			Register         bool   `xml:"register"`
			Certificate      string `xml:"certificate"`
			Channel          string `xml:"channel"`
			Ident            string `xml:"ident"`
			Listentochannels struct {
				ChannelNames []string `xml:"channel"`
			} `xml:"listentochannels"`
			Tokens struct {
				Enabled *bool    `xml:"enabled,attr"` // nil, not given, is enabled
				Token   []string `xml:"token"`
			} `xml:"tokens"`
			Voicetargets struct {
				ID []struct {
					Value     uint32 `xml:"value,attr"`
					IsCurrent bool   `xml:"iscurrent"`
					Users     struct {
						User []string `xml:"user"`
					} `xml:"users"`
					Channels struct {
						Channel []struct {
							Name      string `xml:"name"`
							Recursive bool   `xml:"recursive"`
							Links     bool   `xml:"links"`
							Group     string `xml:"group"`
						} `xml:"channel"`
					} `xml:"channels"`
				} `xml:"id"`
			} `xml:"voicetargets"`
		} `xml:"account"`
	} `xml:"accounts"`
	Global struct {
		Software struct {
			Settings struct {
				SingleInstance          bool          `xml:"singleinstance"`
				OutputDevice            string        `xml:"outputdevice"`
				OutputDeviceShort       string        `xml:"outputdeviceshort"`
				OutputVolControlDevice  string        `xml:"outputvolcontroldevice"`
				OutputMuteControlDevice string        `xml:"outputmutecontroldevice"`
				InputDevice             string        `xml:"inputdevice"`
				OpenALInputDevice       string        `xml:"openalinputdevice"`
				OpenALOutputDevice      string        `xml:"openaloutputdevice"`
				LocalPlaybackDevice     string        `xml:"localplaybackdevice"`
				LogFilenameAndPath      string        `xml:"logfilenameandpath"`
				Logging                 string        `xml:"logging"`
				Loglevel                string        `xml:"loglevel"`
				CancellableStream       bool          `xml:"cancellablestream"`
				StreamOnStart           bool          `xml:"streamonstart"`
				StreamOnStartAfter      time.Duration `xml:"streamonstartafter"`
				StreamSendMessage       bool          `xml:"streamsendmessage"`
				TXOnStart               bool          `xml:"txonstart"`
				TXOnStartAfter          time.Duration `xml:"txonstartafter"`
				RepeatTXTimes           int           `xml:"repeattxtimes"`
				RepeatTXDelay           time.Duration `xml:"repeattxdelay"`
				SimplexWithMute         bool          `xml:"simplexwithmute"`
				TxCounter               bool          `xml:"txcounter"`
				NextServerIndex         int           `xml:"nextserverindex"`
				TXLockOut               bool          `xml:"txlockout"`
				TXTimeoutSecs           int           `xml:"txtimeoutsecs"`
				VoiceBitrateKbps        int           `xml:"voicebitratekbps"`
				ListenToChannelsOnStart bool          `xml:"listentochannelsonstart"`
				RXALC                   RXALCConfig   `xml:"rxalc"`
				ListeningVolume         *int          `xml:"listeningvolume"`
				TXAudio                 TXAudioConfig `xml:"txaudio"`
				Replay                  ReplayConfig  `xml:"replay"`
			} `xml:"settings"`
			ChannelScan struct {
				DwellTimeMsecs       int    `xml:"dwelltimemsecs"`
				HangTimeMsecs        int    `xml:"hangtimemsecs"`
				ReturnToStartChannel bool   `xml:"returntostartchannel"`
				SkipChannels         string `xml:"skipchannels"`
			} `xml:"channelscan"`
			RemoteSSHConsole struct {
				Enabled   bool   `xml:"enabled,attr"`
				Username  string `xml:"username"`
				Password  string `xml:"password"`
				IDRSAFile string `xml:"idrsafile"`
				Listen    string `xml:"listen"`
			} `xml:"remotesshconsole"`
			AutoProvisioning struct {
				Enabled      bool   `xml:"enabled,attr"`
				TkID         string `xml:"tkid"`
				URL          string `xml:"url"`
				SaveFilePath string `xml:"savefilepath"`
				SaveFilename string `xml:"savefilename"`
			} `xml:"autoprovisioning"`
			Beacon struct {
				Enabled                bool    `xml:"enabled,attr"`
				BeaconTimerSecs        int     `xml:"beacontimersecs"`
				BeaconFileAndPath      string  `xml:"beaconfileandpath"`
				LocalPlay              bool    `xml:"localplay"`
				LocalVolume            int     `xml:"localvolume"`
				GPIOEnabled            bool    `xml:"gpioenabled"`
				GPIOName               string  `xml:"gpioname"`
				Playintostream         bool    `xml:"playintostream"`
				BeaconVolumeIntoStream float32 `xml:"beaconvolumeintostream"`
			} `xml:"beacon"`
			TTS struct {
				Enabled     bool   `xml:"enabled,attr"`
				Volumelevel int    `xml:"volumelevel"`
				Language    string `xml:"language,attr"`
				Sound       []struct {
					Action   string `xml:"action,attr"`
					File     string `xml:"file,attr"`
					Blocking bool   `xml:"blocking,attr"`
					Enabled  bool   `xml:"enabled,attr"`
				} `xml:"sound"`
			} `xml:"tts"`
			SMTP struct {
				Enabled       bool   `xml:"enabled,attr"`
				Username      string `xml:"username"`
				Password      string `xml:"password"`
				Receiver      string `xml:"receiver"`
				Subject       string `xml:"subject"`
				Message       string `xml:"message"`
				GpsDateTime   bool   `xml:"gpsdatetime"`
				GpsLatLong    bool   `xml:"gpslatlong"`
				GoogleMapsURL bool   `xml:"googlemapsurl"`
			} `xml:"smtp"`
			Sounds struct {
				Sound []struct {
					Event    string `xml:"event,attr"`
					File     string `xml:"file,attr"`
					Volume   string `xml:"volume,attr"`
					Blocking bool   `xml:"blocking,attr"`
					Enabled  bool   `xml:"enabled,attr"`
				} `xml:"sound"`
				Input struct {
					Enabled bool `xml:"enabled,attr"`
					Sound   []struct {
						Event   string `xml:"event,attr"`
						File    string `xml:"file,attr"`
						Enabled bool   `xml:"enabled,attr"`
					} `xml:"sound"`
				} `xml:"input"`
				Repeatertone struct {
					Text    string `xml:",chardata"`
					Enabled bool   `xml:"enabled,attr"`
					Sound   struct {
						Enabled         bool    `xml:"enabled,attr"`
						Event           string  `xml:"event,attr"`
						ToneFrequencyHz int     `xml:"tonefrequencyhz,attr"`
						Volume          float32 `xml:"volume,attr"`
						ToneDurationSec int     `xml:"tonedurationsec,attr"`
						Direction       string  `xml:"direction,attr"`
						Blocking        bool    `xml:"blocking,attr"`
					} `xml:"sound"`
				} `xml:"repeatertone"`
			} `xml:"sounds"`
			RemoteControl struct {
				XMLName xml.Name `xml:"remotecontrol"`
				HTTP    struct {
					Enabled    bool   `xml:"enabled,attr"`
					ListenPort string `xml:"listenport,attr"`
					Command    []struct {
						Action        string `xml:"action,attr"`
						Funcname      string `xml:"funcname,attr"`
						Funcparamname string `xml:"funcparamname,attr"`
						Message       string `xml:"message,attr"`
						Enabled       bool   `xml:"enabled,attr"`
					} `xml:"command"`
				} `xml:"http"`
				ConfigEditor struct {
					Username string `xml:"username"`
					Password string `xml:"password"`
				} `xml:"configeditor"`
				UIStatus struct {
					Enabled    bool   `xml:"enabled,attr"`
					ListenIP   string `xml:"listenip,attr"`
					ListenPort string `xml:"listenport,attr"`
					URL        string `xml:"url,attr"`
				} `xml:"uistatus"`
				NetworkACL struct {
					Enabled bool `xml:"enabled,attr"`
					Network []struct {
						CIDR string `xml:"cidr,attr"`
					} `xml:"network"`
				} `xml:"networkacl"`
				MQTT struct {
					Enabled  bool `xml:"enabled,attr"`
					Settings struct {
						MQTTEnabled             bool   `xml:"enabled,attr"`
						MQTTSubTopic            string `xml:"mqttsubtopic"`
						MQTTPubTopic            string `xml:"mqttpubtopic"`
						MQTTBroker              string `xml:"mqttbroker"`
						MQTTPassword            string `xml:"mqttpassword"`
						MQTTUser                string `xml:"mqttuser"`
						MQTTId                  string `xml:"mqttid"`
						MQTTCleansess           bool   `xml:"cleansess"`
						MQTTQos                 byte   `xml:"qos"`
						MQTTNum                 int    `xml:"num"`
						MQTTPayload             string `xml:"payload"`
						MQTTAction              string `xml:"action"`
						MQTTStore               string `xml:"store"`
						MQTTRetained            bool   `xml:"retained"`
						MQTTAttentionBlinkTimes int    `xml:"attentionblinktimes"`
						MQTTAttentionBlinkmsecs int    `xml:"attentionblinkmsecs"`
						Pubpayload              struct {
							Mqtt []struct {
								Item    string `xml:"item,attr"`
								Payload string `xml:"payload,attr"`
								Enabled bool   `xml:"enabled,attr"`
							} `xml:"mqtt"`
						} `xml:"pubpayload"`
					} `xml:"settings"`
					Commands struct {
						Command []struct {
							Action  string `xml:"action,attr"`
							Message string `xml:"message,attr"`
							Enabled bool   `xml:"enabled,attr"`
						} `xml:"command"`
					} `xml:"commands"`
				} `xml:"mqtt"`
			}
			PrintVariables struct {
				PrintAccount            bool   `xml:"printaccount"`
				PrintSystemSettings     bool   `xml:"printsystemsettings"`
				PrintRemoteSSHConsole   bool   `xml:"printremotesshconsole"`
				PrintProvisioning       bool   `xml:"printprovisioning"`
				PrintBeacon             bool   `xml:"printbeacon"`
				PrintTTS                bool   `xml:"printtts"`
				PrintSMTP               bool   `xml:"printsmtp"`
				PrintSounds             bool   `xml:"printsounds"`
				PrintHTTPAPI            bool   `xml:"printhttpapi"`
				PrintMQTT               bool   `xml:"printmqtt"`
				PrintTTSMessages        bool   `xml:"printttsmessages"`
				PrintIgnoreUser         bool   `xml:"printignoreuser"`
				PrintHardware           bool   `xml:"printhardware"`
				PrintGPIOExpander       bool   `xml:"printgpioexpander"`
				PrintMax7219            bool   `xml:"printmax7219"`
				PrintPins               bool   `xml:"printpins"`
				PrintRotary             bool   `xml:"printrotary"`
				PrintPulse              bool   `xml:"printpulse"`
				PrintVolumeButtonStep   bool   `xml:"printvolumebuttonstep"`
				PrintHeartBeat          bool   `xml:"printheartbeat"`
				PrintComment            bool   `xml:"printcomment"`
				PrintLCD                bool   `xml:"printlcd"`
				PrintOLED               bool   `xml:"printoled"`
				PrintGPS                bool   `xml:"printgps"`
				PrintTraccar            bool   `xml:"printtraccar"`
				PrintPanic              bool   `xml:"printpanic"`
				PrintUSBKeyboard        bool   `xml:"printusbkeyboard"`
				PrintAudioRecord        bool   `xml:"printaudiorecord"`
				PrintKeyboardMap        bool   `xml:"printkeyboardmap"`
				PrintRadioModule        bool   `xml:"printradiomodule"`
				PrintQuansheng          bool   `xml:"printquansheng"`
				PrintMultimedia         bool   `xml:"printmultimedia"`
				Printlistentochannels   string `xml:"printlistentochannels"`
				PrintMemoryChannels     bool   `xml:"printmemorychannels"`
				PrintPresetVoiceTargets bool   `xml:"printpresetvoicetargets"`
				PrintMulticast          bool   `xml:"printmulticast"`
			} `xml:"printvariables"`
			TTSMessages struct {
				Enabled           bool   `xml:"enabled,attr"`
				TTSLanguage       string `xml:"ttslanguage"`
				TTSLanguageThai   string `xml:"ttslanguagethai"`
				TTSMessageFromTag bool   `xml:"ttsmessagefromtag"`
				TTSTone           struct {
					ToneEnabled bool   `xml:"enabled,attr"`
					ToneFile    string `xml:"file,attr"`
					ToneVolume  int    `xml:"volume,attr"`
				} `xml:"ttstone"`
				Blocking              bool    `xml:"localblocking"`
				TTSSoundDirectory     string  `xml:"ttssounddirectory"`
				LocalPlay             bool    `xml:"localplay"`
				PlayIntoStream        bool    `xml:"playintostream"`
				SpeakVolumeIntoStream int     `xml:"speakvolumeintostream"`
				PlayVolumeIntoStream  float32 `xml:"playvolumeintostream"`
				GPIO                  struct {
					Name    string `xml:"name,attr"`
					Enabled bool   `xml:"enabled,attr"`
				} `xml:"gpio"`
				PreDelay struct {
					Value   time.Duration `xml:"value,attr"`
					Enabled bool          `xml:"enabled,attr"`
				} `xml:"predelay"`
				PostDelay struct {
					Value   time.Duration `xml:"value,attr"`
					Enabled bool          `xml:"enabled,attr"`
				} `xml:"postdelay"`
			} `xml:"ttsmessages"`
			IgnoreUser struct {
				IgnoreUserEnabled bool   `xml:"enabled,attr"`
				IgnoreUserRegex   string `xml:"ignoreuserregex"`
			} `xml:"ignoreuser"`
			MemoryChannels struct {
				Enabled bool `xml:"enabled,attr"`
				Channel []struct {
					GPIOName    string `xml:"gpioname,attr"`
					ChannelName string `xml:"channelname,attr"`
					Enabled     bool   `xml:"enabled,attr"`
				} `xml:"channel"`
			} `xml:"memorychannels"`
			PresetVoiceTargets struct {
				Enabled        bool `xml:"enabled,attr"`
				VoiceTargetSet []struct {
					GPIOName string `xml:"gpioname,attr"`
					ID       uint32 `xml:"id,attr"`
					Enabled  bool   `xml:"enabled,attr"`
				} `xml:"voicetargetset"`
			} `xml:"presetvoicetargets"`
			Multicast struct {
				Enabled        bool   `xml:"enabled,attr"`
				Group          string `xml:"group"`
				Port           int    `xml:"port"`
				Codec          string `xml:"codec"`
				TTL            int    `xml:"ttl"`
				Interface      string `xml:"interface"`
				PacketMS       int    `xml:"packetms"`
				L16PayloadType int    `xml:"l16payloadtype"`
				Volume         int    `xml:"volume"`
				AllChannels    bool   `xml:"allchannels"`
				HangoverMS     int    `xml:"hangoverms"`
				Include        struct {
					User []string `xml:"user"`
				} `xml:"include"`
				Exclude struct {
					User []string `xml:"user"`
				} `xml:"exclude"`
			} `xml:"multicast"`
		} `xml:"software"`
		Hardware struct {
			TargetBoard             string        `xml:"targetboard,attr"`
			LedStripEnabled         bool          `xml:"ledstripenabled"`
			GPIOOffset              uint          `xml:"gpiooffset"`
			VoiceActivityTimermsecs time.Duration `xml:"voiceactivitytimermsecs"`
			IO                      struct {
				GPIOExpander struct {
					Enabled bool `xml:"enabled,attr"`
					Chip    []struct {
						ID             int   `xml:"id,attr"`
						I2Cbus         uint8 `xml:"i2cbus,attr"`
						MCP23017Device uint8 `xml:"mcp23017device,attr"`
						Enabled        bool  `xml:"enabled,attr"`
					} `xml:"chip"`
				} `xml:"gpioexpander"`
				Max7219 struct {
					Enabled         bool `xml:"enabled,attr"`
					Max7219Cascaded int  `xml:"max7219cascaded,attr"`
					SPIBus          int  `xml:"spibus,attr"`
					SPIDevice       int  `xml:"spidevice,attr"`
					Brightness      byte `xml:"brightness,attr"`
				} `xml:"max7219"`
				Pins struct {
					Pin []struct {
						Direction string `xml:"direction,attr"`
						Device    string `xml:"device,attr"`
						Name      string `xml:"name,attr"`
						PinNo     uint   `xml:"pinno,attr"`
						Type      string `xml:"type,attr"`
						ID        int    `xml:"chipid,attr"`
						Inverted  bool   `xml:"inverted,attr"`
						Enabled   bool   `xml:"enabled,attr"`
					} `xml:"pin"`
				} `xml:"pins"`
				RotaryEncoder struct {
					Enabled bool `xml:"enabled,attr"`
					Control []struct {
						Function string `xml:"function,attr"`
						Enabled  bool   `xml:"enabled,attr"`
					} `xml:"control"`
				} `xml:"rotaryencoder"`
				Pulse struct {
					Leading  time.Duration `xml:"leadingmsecs,attr"`
					Pulse    time.Duration `xml:"pulsemsecs,attr"`
					Trailing time.Duration `xml:"trailingmsecs,attr"`
				} `xml:"pulse"`
				VolumeButtonStep struct {
					VolUpStep   int `xml:"volupstep"`
					VolDownStep int `xml:"voldownstep"`
				} `xml:"volumebuttonstep"`
			} `xml:"io"`
			HeartBeat struct {
				Enabled     bool   `xml:"enabled,attr"`
				LEDPin      string `xml:"heartbeatledpin"`
				Periodmsecs int    `xml:"periodmsecs"`
				LEDOnmsecs  int    `xml:"ledonmsecs"`
				LEDOffmsecs int    `xml:"ledoffmsecs"`
			} `xml:"heartbeat"`
			Comment struct {
				CommentButtonPin  string `xml:"commentbuttonpin"`
				CommentMessageOff string `xml:"commentmessageoff"`
				CommentMessageOn  string `xml:"commentmessageon"`
			} `xml:"comment"`
			Listening struct {
				Enabled            bool   `xml:"enabled,attr"`
				ListeningButtonPin string `xml:"listeningbuttonpin"`
			} `xml:"listening"`
			LCD struct {
				Enabled               bool   `xml:"enabled,attr"`
				InterfaceType         string `xml:"lcdinterfacetype"`
				I2CAddress            uint8  `xml:"lcdi2caddress"`
				BacklightTimerEnabled bool   `xml:"lcdbacklighttimerenabled"`
				BackLightTimeoutSecs  int    `xml:"lcdbacklighttimeoutsecs"`
				BackLightLEDPin       string `xml:"lcdbacklightpin"`
				RsPin                 int    `xml:"lcdrspin"`
				EPin                  int    `xml:"lcdepin"`
				D4Pin                 int    `xml:"lcdd4pin"`
				D5Pin                 int    `xml:"lcdd5pin"`
				D6Pin                 int    `xml:"lcdd6pin"`
				D7Pin                 int    `xml:"lcdd7pin"`
			} `xml:"lcd"`
			OLED struct {
				Enabled                 bool   `xml:"enabled,attr"`
				InterfaceType           string `xml:"oledinterfacetype"`
				DisplayRows             int    `xml:"oleddisplayrows"`
				DisplayColumns          uint8  `xml:"oleddisplaycolumns"`
				DefaultI2CBus           int    `xml:"oleddefaulti2cbus"`
				DefaultI2CAddress       uint8  `xml:"oleddefaulti2caddress"`
				ScreenWidth             int    `xml:"oledscreenwidth"`
				ScreenHeight            int    `xml:"oledscreenheight"`
				CommandColumnAddressing int    `xml:"oledcommandcolumnaddressing"`
				AddressBasePageStart    int    `xml:"oledaddressbasepagestart"`
				CharLength              int    `xml:"oledcharlength"`
				StartColumn             int    `xml:"oledstartcolumn"`
			} `xml:"oled"`
			GPS struct {
				Enabled             bool   `xml:"enabled,attr"`
				Port                string `xml:"port"`
				Baud                uint   `xml:"baud"`
				TxData              string `xml:"txdata"`
				Even                bool   `xml:"even"`
				Odd                 bool   `xml:"odd"`
				Rs485               bool   `xml:"rs485"`
				Rs485HighDuringSend bool   `xml:"rs485highduringsend"`
				Rs485HighAfterSend  bool   `xml:"rs485highaftersend"`
				StopBits            uint   `xml:"stopbits"`
				DataBits            uint   `xml:"databits"`
				CharTimeOut         uint   `xml:"chartimeout"`
				MinRead             uint   `xml:"minread"`
				Rx                  bool   `xml:"rx"`
				GpsInfoVerbose      bool   `xml:"gpsinfoverbose"`
				GpsDiagSounds       bool   `xml:"gpsdiagsounds"`
				GpsDisplayShow      bool   `xml:"gpsdisplayshow"`
			} `xml:"gps"`
			Traccar struct {
				Enabled             bool   `xml:"enabled,attr"`
				Track               bool   `xml:"track"`
				TrackIntervalSecs   uint   `xml:"trackintervalsecs"`
				ClientId            string `xml:"clientid"`
				DeviceScreenEnabled bool   `xml:"devicescreenenabled"`
				TraccarDiagSounds   bool   `xml:"traccardiagsounds"`
				TraccarDisplayShow  bool   `xml:"traccardispayshow"`
				Protocol            struct {
					Name   string `xml:"name,attr"`
					Osmand struct {
						Port          string `xml:"port,attr"`
						ServerURL     string `xml:"serverurl"`
						ServerURLAttr string `xml:"serverurl,attr"`
					} `xml:"osmand"`
					T55 struct {
						Port         string `xml:"port,attr"`
						ServerIP     string `xml:"serverip"`
						ServerIPAttr string `xml:"serverip,attr"`
					} `xml:"t55"`
					Opengts struct {
						Port          string `xml:"port,attr"`
						ServerURL     string `xml:"serverurl"`
						ServerURLAttr string `xml:"serverurl,attr"`
					} `xml:"opengts"`
				} `xml:"protocol"`
			} `xml:"traccar"`
			PanicFunction struct {
				Enabled              bool    `xml:"enabled,attr"`
				FilenameAndPath      string  `xml:"filenameandpath"`
				Volume               float32 `xml:"volume"`
				Blocking             bool    `xml:"blocking,attr"`
				SendIdent            bool    `xml:"sendident"`
				Message              string  `xml:"panicmessage"`
				PMailEnabled         bool    `xml:"panicemail"`
				RecursiveSendMessage bool    `xml:"recursivesendmessage"`
				SendGpsLocation      bool    `xml:"sendgpslocation"`
				TxLockEnabled        bool    `xml:"txlockenabled"`
				TxLockTimeOutSecs    uint    `xml:"txlocktimeoutsecs"`
				PLowProfile          bool    `xml:"lowprofile"`
			} `xml:"panicfunction"`
			USBKeyboard struct {
				Enabled         bool `xml:"enabled,attr"`
				Grab            bool `xml:"grab,attr"`
				USBKeyboardDevs struct {
					Paths []string `xml:"usbkeyboarddevpath"`
				} `xml:"usbkeyboarddevs"`
				LegacyUSBKeyboardPath string   `xml:"usbkeyboarddevpath"`
				USBKeyboardPaths      []string `xml:"-"`
				NumlockScanID         rune     `xml:"numlockscanid"`
			} `xml:"usbkeyboard"`
			TTYKeyboard struct {
				Enabled              bool `xml:"enabled,attr"`
				TTYKeyboardDevs      struct {
					Paths []string `xml:"ttykeyboarddevpath"`
				} `xml:"ttykeyboarddevs"`
				LegacyTTYKeyboardPath string   `xml:"ttykeyboarddevpath"`
				TTYKeyboardPaths      []string `xml:"-"`
				NumlockScanID         rune     `xml:"numlockscanid"`
			} `xml:"ttykeyboard"`
			AudioRecordFunction struct {
				Enabled            bool   `xml:"enabled,attr"`
				RecordOnStart      bool   `xml:"recordonstart"`
				RecordMode         string `xml:"recordmode"`
				RecordSavePath     string `xml:"recordsavepath"`
				RecordBaseName     string `xml:"recordbasename"`
				MaxFileSize        int64  `xml:"maxfilesize"`
				RecordIndexLog     string `xml:"recordindexlog"`
				ChannelBufferSize  int    `xml:"channelbuffersize"`
				WriteFlushInterval int    `xml:"writeflushinterval"`
				RecordDB           struct {
					Enabled  bool   `xml:"enabled,attr"`
					Host     string `xml:"host"`
					Port     int    `xml:"port"`
					User     string `xml:"user"`
					Password string `xml:"password"`
					Database string `xml:"database"`
				} `xml:"recorddb"`
			} `xml:"audiorecordfunction"`
			Keyboard struct {
				Command []struct {
					Action      string `xml:"action,attr"`
					ParamName   string `xml:"paramname,attr"`
					Paramvalue  string `xml:"paramvalue,attr"`
					Enabled     bool   `xml:"enabled,attr"`
					Usbkeyboard struct {
						Scanid   rune   `xml:"scanid,attr"`
						Keylabel uint32 `xml:"keylabel,attr"`
						Enabled  bool   `xml:"enabled,attr"`
					} `xml:"usbkeyboard"`
					Ttykeyboard struct {
						Scanid   rune   `xml:"scanid,attr"`
						Keylabel uint32 `xml:"keylabel,attr"`
						Enabled  bool   `xml:"enabled,attr"`
					} `xml:"ttykeyboard"`
				} `xml:"command"`
			} `xml:"keyboard"`
			Radio struct {
				XMLName          xml.Name `xml:"radio"`
				Enabled          bool     `xml:"enabled,attr"`
				ConnectChannelID string   `xml:"connectchannelid"`
				Sa818            struct {
					Enabled   bool `xml:"enabled,attr"`
					PDEnabled bool `xml:"enabled"`
					Serial    struct {
						Enabled  bool   `xml:"enabled,attr"`
						Port     string `xml:"port"`
						Baud     uint   `xml:"baud"`
						Stopbits uint   `xml:"stopbits"`
						Databits uint   `xml:"databits"`
					} `xml:"serial"`
					Channels struct {
						Channel []struct {
							ID         string  `xml:"id,attr"`
							Name       string  `xml:"name,attr"`
							Enabled    bool    `xml:"enabled,attr"`
							ItemInList int     `xml:""`
							Bandwidth  int     `xml:"bandwidth"`
							Rxfreq     float32 `xml:"rxfreq"`
							Txfreq     float32 `xml:"txfreq"`
							Squelch    int     `xml:"squelch"`
							Ctcsstone  int     `xml:"ctcsstone"`
							Dcstone    int     `xml:"dcstone"`
							Predeemph  int     `xml:"predeemph"`
							Highpass   int     `xml:"highpass"`
							Lowpass    int     `xml:"lowpass"`
							Volume     int     `xml:"volume"`
							TXPower    string  `xml:"txpower"`
						} `xml:"channel"`
					} `xml:"channels"`
				} `xml:"sa818"`
			}
			Quansheng struct {
				Enabled       bool   `xml:"enabled,attr"`
				URL           string `xml:"url"`
				Token         string `xml:"token"`
				TimeoutMsecs  int    `xml:"timeoutmsecs"`
				StartupKeys   string `xml:"startupkeys"`
				MumbleToRadio struct {
					Enabled        bool `xml:"enabled,attr"`
					PTTTimeoutSecs int  `xml:"ptttimeoutsecs"`
					HangTimeMsecs  int  `xml:"hangtimemsecs"`
					MaxTXSecs      int  `xml:"maxtxsecs"`
				} `xml:"mumbletoradio"`
				RadioToMumble struct {
					Enabled       bool `xml:"enabled,attr"`
					HangTimeMsecs int  `xml:"hangtimemsecs"`
				} `xml:"radiotomumble"`
			} `xml:"quansheng"`
			AnalogRelays struct {
				Enabled bool `xml:"enabled,attr"`
				Zones   struct {
					Zone []struct {
						Enabled       bool   `xml:"enabled,attr"`
						Name          string `xml:"name,attr"`
						ListenChannel string `xml:"listenchannel,attr"`
						Pins          struct {
							Name []string `xml:"name"`
						} `xml:"pins"`
					} `xml:"zone"`
				} `xml:"zones"`
			} `xml:"analogrelays"`
		} `xml:"hardware"`
		Multimedia struct {
			ID []struct {
				Value   string `xml:"value,attr"`
				Enabled bool   `xml:"enabled,attr"`
				Params  struct {
					Announcementtone struct {
						File     string `xml:"file,attr"`
						Volume   int    `xml:"volume,attr"`
						Blocking bool   `xml:"blocking,attr"`
						Enabled  bool   `xml:"enabled,attr"`
					} `xml:"announcementtone"`
					Localplay bool `xml:"localplay"`
					GPIO      struct {
						Name    string `xml:"name,attr"`
						Enabled bool   `xml:"enabled,attr"`
					} `xml:"gpio"`
					Predelay struct {
						Value   time.Duration `xml:"value,attr"`
						Enabled bool          `xml:"enabled,attr"`
					} `xml:"predelay"`
					Postdelay struct {
						Value   time.Duration `xml:"value,attr"`
						Enabled bool          `xml:"enabled,attr"`
					} `xml:"postdelay"`
					Playintostream bool    `xml:"playintostream"`
					Streamvolume   float32 `xml:"streamvolume"`
					// Voicetarget routes an into-stream announcement at a voice
					// target instead of the plain channel. The element text is the
					// on/off flag (<voicetarget>true</voicetarget>) and the optional
					// id attribute names which <voicetargets> slot to shout at; with
					// no id the announcement follows whichever target is already
					// active. Text is kept as a string so the older empty form
					// (<voicetarget/>) still parses.
					Voicetarget struct {
						ID    uint32 `xml:"id,attr"`
						Value string `xml:",chardata"`
					} `xml:"voicetarget"`
					// Multicast also sends the announcement to the RTP multicast
					// group configured under <multicast>, independently of
					// localplay and playintostream: a profile can go to the PA
					// speakers only, into Mumble only, or to both.
					Multicast bool `xml:"multicast"`
				} `xml:"params"`
				Schedule struct {
					IntervalSecs int  `xml:"intervalsecs,attr"`
					Enabled      bool `xml:"enabled,attr"`
				} `xml:"schedule"`
				Media struct {
					Source []struct {
						Name     string  `xml:"name,attr"`
						File     string  `xml:"file,attr"`
						Volume   int     `xml:"volume,attr"`
						Duration float32 `xml:"duration,attr"`
						Offset   float32 `xml:"offset,attr"`
						Loop     int     `xml:"loop,attr"`
						Blocking bool    `xml:"blocking,attr"`
						Enabled  bool    `xml:"enabled,attr"`
					} `xml:"source"`
				} `xml:"media"`
			} `xml:"id"`
		} `xml:"multimedia"`
		StreamingRadio struct {
			Enabled              bool   `xml:"Enabled"`
			AutoResumeDelay      int    `xml:"AutoResumeDelay"`
			InterruptionMode     string `xml:"InterruptionMode"`
			MasterVolume         int    `xml:"MasterVolume"`
			AlsaDevice           string `xml:"AlsaDevice"`
			FFmpegPath           string `xml:"FFmpegPath"`
			YoutubeMusicPlayback bool   `xml:"YoutubeMusicPlayback"`
			YtDlpPath            string `xml:"YtDlpPath"`
			YtDlpFormat          string `xml:"YtDlpFormat"`
			AnnounceStationTTS   bool   `xml:"AnnounceStationTTS"`
			StreamRetrySecs      int    `xml:"StreamRetrySecs"`
			DuckVolumePercent    int    `xml:"DuckVolumePercent"`
			Stations             struct {
				Station []struct {
					Name    string `xml:"Name"`
					URL     string `xml:"URL"`
					Volume  int    `xml:"Volume"`
					Backend string `xml:"Backend"`
				} `xml:"Station"`
			} `xml:"Stations"`
		} `xml:"Radio"`
	} `xml:"global"`
}

type VTStruct struct {
	ID []struct {
		Value     uint32
		IsCurrent bool
		Users     struct {
			User []string
		}
		Channels struct {
			Channel []struct {
				Name      string
				Recursive bool
				Links     bool
				Group     string
			}
		}
	}
}

type MemoryChannelStruct struct {
	Enabled     bool
	ChannelName string
}

type VoiceTargetStruct struct {
	Enabled bool
	ID      uint32
}

type KBStruct struct {
	Enabled    bool
	KeyLabel   uint32
	Command    string
	ParamName  string
	ParamValue string
}

type EventSoundStruct struct {
	Enabled  bool
	FileName string
	Volume   string
	Blocking bool
}

type InputEventSoundFileStruct struct {
	Event   string
	File    string
	Enabled bool
}

type streamTrackerStruct struct {
	UserID      uint32
	UserName    string
	UserSession uint32
	C           <-chan *gumble.AudioPacket
	Cancel      context.CancelFunc
}

type talkingStruct struct {
	IsTalking  bool
	WhoTalking string
	OnChannel  string
}

type mqttPubButtonStruct struct {
	Item    string
	Payload string
	Enabled bool
}

type radioChannelsStruct struct {
	ID         string
	Name       string
	ItemInList int
	Bandwidth  int
	Rxfreq     float32
	Txfreq     float32
	Squelch    int
	Ctcsstone  int
	Dcstone    int
	Predeemph  int
	Highpass   int
	Lowpass    int
	Volume     int
}

// type analogZoneStruct struct {
// 	oneShot     bool
// 	lastChannel string
// }

// Generic Global Config Variables
var ConfigXMLFile string
var radioChannels []radioChannelsStruct

// Generic Global State Variables
var (
	KillHeartBeat           atomic.Bool
	IsPlayStream            atomic.Bool
	IsConnected             atomic.Bool
	Streaming               bool
	HTTPServRunning         atomic.Bool
	NowStreaming            atomic.Bool
	InStreamTalking         bool
	InStreamSource          bool
	LCDIsDark               atomic.Bool
	TXLockOut               atomic.Bool // somebody is speaking
	IsPlaying               bool
)

// Generic Global Counter Variables
var (
	AccountCount    int
	ConnectAttempts int
	AccountIndex    int
	GenericCounter  int
)

// Generic Global Timer Variables
var (
	BackLightTime    = time.NewTicker(5 * time.Second)
	StartTime        = time.Now()
	LastTime         = now.Unix()
	TalkedTicker     = time.NewTicker(time.Millisecond * 200)
	Talking          = make(chan talkingStruct, 256)
	BeaconTime       = time.NewTicker(100 * time.Second)
)

var (
	//	MyLedStrip *LedStrip
	USBKeyMap            = make(map[rune]KBStruct)
	TTYKeyMap            = make(map[rune]KBStruct)
	GPIOMemoryMap        = make(map[string]MemoryChannelStruct)
	GPIOVoiceTargetMap   = make(map[string]VoiceTargetStruct)
	AccessableChannelMap = make(map[int]string)
)

// Mumble Account Settings Global Variables
var (
	Default               []bool
	Name                  []string
	Server                []string
	Username              []string
	Password              []string
	Insecure              []bool
	Register              []bool
	Certificate           []string
	Channel               []string
	Ident                 []string
	Tokens                []gumble.AccessTokens
	VT                    []VTStruct
	ChannelsList          atomic.Pointer[[]ChannelsListStruct] // see ListChannels
	ListenChannelNameList []string
	Accounts              int
)

// HD44780 LCD Screen Settings Golbal Variables
var (
	LCDEnabled               bool
	LCDInterfaceType         string
	LCDI2CAddress            uint8
	LCDBackLightTimerEnabled bool
	LCDBackLightTimeout      time.Duration
	LCDRSPin                 int
	LCDEPin                  int
	LCDD4Pin                 int
	LCDD5Pin                 int
	LCDD6Pin                 int
	LCDD7Pin                 int
)

// OLED Screen Settings Golbal Variables
var (
	OLEDEnabled                 bool
	OLEDInterfacetype           string
	OLEDDefaultI2cAddress       uint8
	OLEDDefaultI2cBus           int
	OLEDScreenWidth             int
	OLEDScreenHeight            int
	OLEDDisplayRows             int
	OLEDDisplayColumns          uint8
	OLEDStartColumn             int
	OLEDCharLength              int
	OLEDCommandColumnAddressing int
	OLEDAddressBasePageStart    int
	Oled                        *goled.Oled
)

// Generic Local Variables
var (
	txcounter      int
	isTx           bool
	pstream        atomic.Pointer[gumbleffmpeg.Stream] // the file last played into the channel
	LastSpeaker    sharedString
	ReceivingVoice atomic.Bool
)

var StreamTracker = map[uint32]streamTrackerStruct{}

// streamTrackerMu guards StreamTracker map access (OnAudioStream registration vs stream goroutine cleanup).
// StreamTracker is keyed by Mumble session ID (unique per connection), not UserID.
var streamTrackerMu sync.Mutex
var DMOSetup sa818.DMOSetupStruct

// gpioPinNames are the names a <pin> can have.
var gpioPinNames = map[string]bool{
	"voiceactivity": true,
	"participants": true,
	"transmit": true,
	"online": true,
	"attention": true,
	"voicetarget": true,
	"heartbeat": true,
	"backlight": true,
	"relay0": true,
	"relay1": true,
	"relay2": true,
	"txptt": true,
	"txtoggle": true,
	"channelup": true,
	"channeldown": true,
	"panic": true,
	"streamtoggle": true,
	"comment": true,
	"rotarya": true,
	"rotaryb": true,
	"rotarybutton": true,
	"volup": true,
	"voldown": true,
	"nextserver": true,
	"memorychannel1": true,
	"memorychannel2": true,
	"memorychannel3": true,
	"memorychannel4": true,
	"repeatertone": true,
	"analogrelay1": true,
	"analogrelay2": true,
	"shutdown": true,
	"presetvoicetarget1": true,
	"presetvoicetarget2": true,
	"presetvoicetarget3": true,
	"presetvoicetarget4": true,
	"presetvoicetarget5": true,
	"listening": true,
	"tracking": true,
	"vox": true,
	"replaylast": true,
	"replaymissed": true,
	"mqtt0": true,
	"mqtt1": true,
	"internetradiotoggle": true,
	"internetradiochannelup": true,
	"internetradiochanneldown": true,
	"internetradiovolup": true,
	"internetradiovoldown": true,
}

// loadConfigMu lets one load or reload finish before the next, with all that follows from it.
var loadConfigMu sync.Mutex

func readxmlconfig(file string, reloadxml bool) error {
	loadConfigMu.Lock()
	defer loadConfigMu.Unlock()

	xmlFile, err := os.Open(file)
	if err != nil {
		return err
	}
	log.Println("info: Successfully Read file " + filepath.Base(file))
	defer xmlFile.Close()

	byteValue, _ := io.ReadAll(xmlFile)

	// Not into the config in use: after autoprovisioning this is the second time, and the
	// accounts and other lists would be added to those of the first file.
	loaded := &ConfigStruct{}
	if err := xml.Unmarshal(byteValue, loaded); err != nil {
		return errors.New(filepath.Base(file) + " " + err.Error())
	}

	exec, err := os.Executable()

	if err != nil {
		exec = "./talkkonnect" //Hardcode our default name
	}

	// Set our default config file path (for autoprovision)
	defaultConfPath, err := filepath.Abs(filepath.Dir(file))
	if err != nil {
		FatalCleanUp("Unable to get path for config file " + err.Error())
	}

	// Set our default logging path
	//This section is pretty unix specific.. sorry if you like windows support.
	defaultLogPath := "/tmp/" + filepath.Base(exec) + ".log" // Safe assumption as it should be writable for everyone
	// First see if we can write in our CWD and use it over /tmp
	cwd, err := os.Getwd()
	if err == nil {
		cwd, err := filepath.Abs(cwd)
		if err == nil {
			if unix.Access(cwd, unix.W_OK) == nil {
				defaultLogPath = cwd + "/" + filepath.Base(exec) + ".log"
			}
		}
	}

	// Next try a file in our config path and favor it over CWD
	if unix.Access(defaultConfPath, unix.W_OK) == nil {
		defaultLogPath = defaultConfPath + "/" + filepath.Base(exec) + ".log"
	}

	// Last, see if the system talkkonnect log exists and is writeable and do that over CWD, HOME and /tmp
	if _, err := os.Stat("/var/log/" + filepath.Base(exec) + ".log"); err == nil {
		f, err := os.OpenFile("/var/log/"+filepath.Base(exec)+".log", os.O_WRONLY, 0664)
		if err == nil {
			defaultLogPath = "/var/log/" + filepath.Base(exec) + ".log"
		}
		f.Close()
	}

	// Whoever reads the config sees all of the old or all of the new one, already checked.
	var fatal string
	previousLoglevel := Config().Global.Software.Settings.Loglevel
	if reloadxml {
		changeConfig(func(config *ConfigStruct) {
			takeReloadableSettings(config, loaded)
			fatal = checkConfig(config)
			setConfigDefaults(config, defaultLogPath)
			applyUIStatusConfigDefaults(config, byteValue)
		})
	} else {
		fatal = checkConfig(loaded)
		setConfigDefaults(loaded, defaultLogPath)
		setHardwareDefaults(loaded)
		applyUIStatusConfigDefaults(loaded, byteValue)
		setConfig(loaded)
	}
	if fatal != "" {
		FatalCleanUp(fatal)
	}
	preloadEventSounds()

	if !reloadxml {
		Name, Server, Username, Password, Certificate, Channel, Ident = nil, nil, nil, nil, nil, nil, nil
		Insecure, Register, Tokens, VT, AccountCount = nil, nil, nil, nil, 0
		for _, account := range Config().Accounts.Account {
			if account.Default {
				Name = append(Name, account.Name)
				Server = append(Server, account.ServerAndPort)
				Username = append(Username, account.UserName)
				Password = append(Password, account.Password)
				Insecure = append(Insecure, account.Insecure)
				Register = append(Register, account.Register)
				Certificate = append(Certificate, account.Certificate)
				Channel = append(Channel, account.Channel)
				Ident = append(Ident, account.Ident)
				if enabled := account.Tokens.Enabled; enabled == nil || *enabled {
					Tokens = append(Tokens, account.Tokens.Token)
				} else {
					Tokens = append(Tokens, nil) // the index is that of the account
				}
				VT = append(VT, VTStruct(account.Voicetargets))
				//ListenChannelNameList = append(ListenChannelNameList, account.Listentochannels.ChannelNames...)
				AccountCount++
			}
		}
		LCDEnabled = Config().Global.Hardware.LCD.Enabled
		LCDInterfaceType = Config().Global.Hardware.LCD.InterfaceType
		LCDI2CAddress = Config().Global.Hardware.LCD.I2CAddress
		LCDBackLightTimerEnabled = Config().Global.Hardware.LCD.Enabled
		LCDBackLightTimeout = time.Duration(Config().Global.Hardware.LCD.BackLightTimeoutSecs)
		LCDRSPin = Config().Global.Hardware.LCD.RsPin
		LCDEPin = Config().Global.Hardware.LCD.EPin
		LCDD4Pin = Config().Global.Hardware.LCD.D4Pin
		LCDD5Pin = Config().Global.Hardware.LCD.D5Pin
		LCDD6Pin = Config().Global.Hardware.LCD.D6Pin
		LCDD7Pin = Config().Global.Hardware.LCD.D7Pin

		OLEDEnabled = Config().Global.Hardware.OLED.Enabled
		OLEDInterfacetype = Config().Global.Hardware.OLED.InterfaceType
		OLEDDisplayRows = Config().Global.Hardware.OLED.DisplayRows
		OLEDDisplayColumns = Config().Global.Hardware.OLED.DisplayColumns
		OLEDDefaultI2cBus = Config().Global.Hardware.OLED.DefaultI2CBus
		OLEDDefaultI2cAddress = Config().Global.Hardware.OLED.DefaultI2CAddress
		OLEDScreenWidth = Config().Global.Hardware.OLED.ScreenWidth
		OLEDScreenHeight = Config().Global.Hardware.OLED.ScreenHeight
		OLEDCommandColumnAddressing = Config().Global.Hardware.OLED.CommandColumnAddressing
		OLEDAddressBasePageStart = Config().Global.Hardware.OLED.AddressBasePageStart
		OLEDCharLength = Config().Global.Hardware.OLED.CharLength
		OLEDStartColumn = Config().Global.Hardware.OLED.StartColumn

		if Config().Global.Hardware.TargetBoard != "rpi" {
			LCDBackLightTimerEnabled = false
		}

		if OLEDEnabled {
			Oled, err = goled.BeginOled(OLEDDefaultI2cAddress, OLEDDefaultI2cBus, OLEDScreenWidth, OLEDScreenHeight, OLEDDisplayRows, OLEDDisplayColumns, OLEDStartColumn, OLEDCharLength, OLEDCommandColumnAddressing, OLEDAddressBasePageStart)
			if err != nil {
				log.Println("error: Cannot Communicate with OLED")
				OLEDEnabled = false
			}
		}
	}
	log.Println("info: Successfully loaded XML configuration file into memory")

	buildKeyMaps()
	buildGPIOMaps()
	internetRadioConfigureFromXML()
	if reloadxml {
		if Config().Global.Software.Settings.Loglevel != previousLoglevel {
			ApplyCologMinLevelFromConfig()
		}
		multicastApplyReload()
	} else {
		multicastConfigureFromXML()
	}
	reloadRemoteControlNetworkACLFromConfig()
	return nil
}

// takeReloadableSettings copies what may change on a live reload of the config. All other
// settings stay as they were until a restart.
func takeReloadableSettings(config, loaded *ConfigStruct) {
	config.Global.Software.Settings.Loglevel = loaded.Global.Software.Settings.Loglevel
	config.Global.Software.Settings.CancellableStream = loaded.Global.Software.Settings.CancellableStream
	config.Global.Software.Settings.StreamSendMessage = loaded.Global.Software.Settings.StreamSendMessage
	config.Global.Software.Settings.RepeatTXTimes = loaded.Global.Software.Settings.RepeatTXTimes
	config.Global.Software.Settings.RepeatTXDelay = loaded.Global.Software.Settings.RepeatTXDelay
	config.Global.Software.Settings.SimplexWithMute = loaded.Global.Software.Settings.SimplexWithMute
	config.Global.Software.Settings.TXTimeoutSecs = loaded.Global.Software.Settings.TXTimeoutSecs
	config.Global.Software.Settings.TXAudio = loaded.Global.Software.Settings.TXAudio
	config.Global.Software.Settings.Replay = loaded.Global.Software.Settings.Replay
	config.Global.Software.ChannelScan = loaded.Global.Software.ChannelScan
	config.Global.Software.Beacon = loaded.Global.Software.Beacon
	config.Global.Software.TTS = loaded.Global.Software.TTS
	config.Global.Software.Sounds = loaded.Global.Software.Sounds
	config.Global.Software.RemoteControl.HTTP.Enabled = loaded.Global.Software.RemoteControl.HTTP.Enabled
	config.Global.Software.RemoteControl.HTTP.Command = loaded.Global.Software.RemoteControl.HTTP.Command
	config.Global.Software.RemoteControl.ConfigEditor = loaded.Global.Software.RemoteControl.ConfigEditor
	config.Global.Software.RemoteControl.UIStatus = loaded.Global.Software.RemoteControl.UIStatus
	config.Global.Software.RemoteControl.NetworkACL = loaded.Global.Software.RemoteControl.NetworkACL
	config.Global.Software.RemoteControl.MQTT.Commands.Command = loaded.Global.Software.RemoteControl.MQTT.Commands.Command
	config.Global.Software.PrintVariables = loaded.Global.Software.PrintVariables
	config.Global.Software.TTSMessages = loaded.Global.Software.TTSMessages
	config.Global.Software.IgnoreUser = loaded.Global.Software.IgnoreUser
	config.Global.Software.Multicast = loaded.Global.Software.Multicast
	config.Global.Hardware.PanicFunction = loaded.Global.Hardware.PanicFunction
	config.Global.Hardware.Keyboard.Command = loaded.Global.Hardware.Keyboard.Command
	config.Global.Multimedia = loaded.Global.Multimedia
	config.Global.StreamingRadio = loaded.Global.StreamingRadio
}

func setConfigDefaults(config *ConfigStruct, defaultLogPath string) {
	if len(config.Global.Software.Settings.OutputDeviceShort) == 0 {
		config.Global.Software.Settings.OutputDeviceShort = config.Global.Software.Settings.OutputDevice
	}

	if len(config.Global.Software.Settings.OutputVolControlDevice) == 0 {
		config.Global.Software.Settings.OutputVolControlDevice = config.Global.Software.Settings.OutputDevice
	}
	if len(config.Global.Software.Settings.OutputMuteControlDevice) == 0 {
		config.Global.Software.Settings.OutputMuteControlDevice = config.Global.Software.Settings.OutputDevice
	}

	if strings.ToLower(config.Global.Software.Settings.Logging) != "screen" && config.Global.Software.Settings.LogFilenameAndPath == "" {
		config.Global.Software.Settings.LogFilenameAndPath = defaultLogPath
	}
}

func setHardwareDefaults(config *ConfigStruct) {
	if config.Global.Hardware.VoiceActivityTimermsecs == 0 {
		config.Global.Hardware.VoiceActivityTimermsecs = 200
	}

	if config.Global.Hardware.IO.VolumeButtonStep.VolUpStep == 0 {
		config.Global.Hardware.IO.VolumeButtonStep.VolUpStep = +1
	}

	if config.Global.Hardware.IO.VolumeButtonStep.VolDownStep == 0 {
		config.Global.Hardware.IO.VolumeButtonStep.VolDownStep = -1
	}
}

// buildGPIOMaps fills GPIOMemoryMap and GPIOVoiceTargetMap from the config.
func buildGPIOMaps() {
	channels, targets := make(map[string]MemoryChannelStruct), make(map[string]VoiceTargetStruct)
	for _, channel := range Config().Global.Software.MemoryChannels.Channel {
		if channel.Enabled {
			log.Printf("debug: Populating %v With Channel %v\n", channel.GPIOName, channel.ChannelName)
			channels[channel.GPIOName] = MemoryChannelStruct{channel.Enabled, channel.ChannelName}
		}
	}
	for _, target := range Config().Global.Software.PresetVoiceTargets.VoiceTargetSet {
		if target.Enabled {
			log.Printf("debug: Populating %v With VoiceTarget ID %v\n", target.GPIOName, target.ID)
			targets[target.GPIOName] = VoiceTargetStruct{target.Enabled, target.ID}
		}
	}
	gpioMapMu.Lock()
	defer gpioMapMu.Unlock()
	GPIOMemoryMap, GPIOVoiceTargetMap = channels, targets
}

// gpioMapMu guards GPIOMemoryMap and GPIOVoiceTargetMap, which a config reload replaces.
var gpioMapMu sync.RWMutex

func memoryChannel(name string) (MemoryChannelStruct, bool) {
	gpioMapMu.RLock()
	defer gpioMapMu.RUnlock()
	channel, found := GPIOMemoryMap[name]
	return channel, found
}

func presetVoiceTarget(name string) (VoiceTargetStruct, bool) {
	gpioMapMu.RLock()
	defer gpioMapMu.RUnlock()
	target, found := GPIOVoiceTargetMap[name]
	return target, found
}

// keyMapMu guards USBKeyMap and TTYKeyMap, which a config reload replaces.
var keyMapMu sync.RWMutex

func usbKey(scanID rune) (KBStruct, bool) {
	keyMapMu.RLock()
	defer keyMapMu.RUnlock()
	key, found := USBKeyMap[scanID]
	return key, found
}

func ttyKey(scanID rune) (KBStruct, bool) {
	keyMapMu.RLock()
	defer keyMapMu.RUnlock()
	key, found := TTYKeyMap[scanID]
	return key, found
}

// buildKeyMaps fills USBKeyMap and TTYKeyMap from the keyboard commands.
func buildKeyMaps() {
	usbKeys, ttyKeys := make(map[rune]KBStruct), make(map[rune]KBStruct)
	for _, command := range Config().Global.Hardware.Keyboard.Command {
		if !command.Enabled {
			continue
		}
		if key := command.Usbkeyboard; key.Enabled {
			usbKeys[key.Scanid] = KBStruct{key.Enabled, key.Keylabel, command.Action, command.ParamName, command.Paramvalue}
		}
		if key := command.Ttykeyboard; key.Enabled {
			ttyKeys[key.Scanid] = KBStruct{key.Enabled, key.Keylabel, command.Action, command.ParamName, command.Paramvalue}
		}
	}
	keyMapMu.Lock()
	defer keyMapMu.Unlock()
	USBKeyMap, TTYKeyMap = usbKeys, ttyKeys
}

func printxmlconfig() {

	if !Config().Global.Software.PrintVariables.PrintAccount {
		log.Println("info: ---------- Account Information -------- SKIPPED ")
	} else {
		log.Println("info: ---------- Account Info ---------- ")
		for index, account := range Config().Accounts.Account {
			if account.Default {
				var AcctIsDefault string = "x"
				if Server[AccountIndex] == account.ServerAndPort && Username[AccountIndex] == account.UserName {
					AcctIsDefault = "✓"
				}
				log.Printf("info: %v Account %v Name %v Enabled %v \n", AcctIsDefault, index, account.Name, account.Default)
				log.Printf("info: %v Server:Port     %v \n", AcctIsDefault, account.ServerAndPort)
				log.Printf("info: %v Username %v Password %v \n", AcctIsDefault, account.UserName, maskPassword(account.Password))
				log.Printf("info: %v Insecure %v Register %v \n", AcctIsDefault, account.Insecure, account.Register)
				log.Printf("info: %v Certificate      %v \n", AcctIsDefault, account.Certificate)
				log.Printf("info: %v Channel          %v \n", AcctIsDefault, account.Channel)
				log.Printf("info: %v Ident            %v \n", AcctIsDefault, account.Ident)
				log.Printf("info: %v ListentoChannels %v \n", AcctIsDefault, account.Listentochannels)
				log.Printf("info: %v Tokens           %v \n", AcctIsDefault, maskPassword(strings.Join(account.Tokens.Token, "")))
				log.Printf("info: %v VoiceTargets     %v \n", AcctIsDefault, account.Voicetargets)
			}
		}
	}

	if !Config().Global.Software.PrintVariables.PrintSystemSettings {
		log.Println("info: -------- System Settings -------- SKIPPED ")
	} else {
		log.Println("info: -------- System Settings -------- ")
		log.Println("info: Single Instance                  ", Config().Global.Software.Settings.SingleInstance)
		log.Println("info: Output Device                    ", Config().Global.Software.Settings.OutputDevice)
		log.Println("info: Output Device(Short)             ", Config().Global.Software.Settings.OutputDeviceShort)
		log.Println("info: Output Vol Control Device        ", Config().Global.Software.Settings.OutputVolControlDevice)
		log.Println("info: Output Mute Control Device       ", Config().Global.Software.Settings.OutputMuteControlDevice)
		log.Println("info: Input Device                     ", Config().Global.Software.Settings.InputDevice)
		log.Println("info: OpenAL Input Device              ", Config().Global.Software.Settings.OpenALInputDevice)
		log.Println("info: OpenAL Output Device             ", Config().Global.Software.Settings.OpenALOutputDevice)
		log.Println("info: Local Playback Device            ", Config().Global.Software.Settings.LocalPlaybackDevice)
		logRXALCConfig()
		logTXAudioConfig()
		logReplayConfig()
		if strings.EqualFold(Config().Global.Software.Settings.Loglevel, "debug") {
			LogOpenALDevices()
		}
		log.Println("info: Log File                         ", Config().Global.Software.Settings.LogFilenameAndPath)
		log.Println("info: Logging                          ", Config().Global.Software.Settings.Logging)
		log.Println("info: Loglevel                         ", Config().Global.Software.Settings.Loglevel)
		log.Println("info: CancellableStream                ", fmt.Sprintf("%t", Config().Global.Software.Settings.CancellableStream))
		log.Println("info: StreamOnStart                    ", fmt.Sprintf("%t", Config().Global.Software.Settings.StreamOnStart))
		log.Println("info: StreamOnStartAfter               ", fmt.Sprintf("%v", Config().Global.Software.Settings.StreamOnStartAfter))
		log.Println("info: TXOnStart                        ", fmt.Sprintf("%t", Config().Global.Software.Settings.TXOnStart))
		log.Println("info: TXOnStartAfter                   ", fmt.Sprintf("%v", Config().Global.Software.Settings.TXOnStartAfter))
		log.Println("info: RepeatTXTimes                    ", fmt.Sprintf("%v", Config().Global.Software.Settings.RepeatTXTimes))
		log.Println("info: RepeatTXDelay                    ", fmt.Sprintf("%v", Config().Global.Software.Settings.RepeatTXDelay))
		log.Println("info: SimplexWithMute                  ", fmt.Sprintf("%t", Config().Global.Software.Settings.SimplexWithMute))
		log.Println("info: TxCounter                        ", fmt.Sprintf("%t", Config().Global.Software.Settings.TxCounter))
		log.Println("info: NextServerIndex                  ", fmt.Sprintf("%v", Config().Global.Software.Settings.NextServerIndex))
		log.Println("info: TXLockOut                        ", fmt.Sprintf("%t", Config().Global.Software.Settings.TXLockOut))
		log.Println("info: TX Timeout Secs (0 is Off)        ", Config().Global.Software.Settings.TXTimeoutSecs)
		log.Println("info: Voice Bitrate kbit/s              ", voiceBitrate(Config().Global.Software.Settings.VoiceBitrateKbps)/1000)
		log.Println("info: ListenToChannelOnStart           ", fmt.Sprintf("%t", Config().Global.Software.Settings.ListenToChannelsOnStart))
		log.Println("info: ChannelScan DwellTime           ", fmt.Sprintf("%v", scanDwellDuration()))
		log.Println("info: ChannelScan HangTime            ", fmt.Sprintf("%v", scanHangDuration()))
		log.Println("info: ChannelScan ReturnToStartChannel", fmt.Sprintf("%t", Config().Global.Software.ChannelScan.ReturnToStartChannel))
		log.Println("info: ChannelScan SkipChannels        ", Config().Global.Software.ChannelScan.SkipChannels)
	}

	if !Config().Global.Software.PrintVariables.PrintRemoteSSHConsole {
		log.Println("info: -------- Remote SSH Console Settings -------- SKIPPED ")
	} else {
		log.Println("info: -------- Remote SSH Console Settings -------- ")
		log.Println("info: Enabled      ", Config().Global.Software.RemoteSSHConsole.Enabled)
		log.Println("info: Username     ", Config().Global.Software.RemoteSSHConsole.Username)
		log.Println("info: Password     ", maskPassword(Config().Global.Software.RemoteSSHConsole.Password))
		log.Println("info: IDRSAFile    ", Config().Global.Software.RemoteSSHConsole.IDRSAFile)
		log.Println("info: Listen       ", Config().Global.Software.RemoteSSHConsole.Listen)
	}

	if !Config().Global.Software.PrintVariables.PrintProvisioning {
		log.Println("info: --------   AutoProvisioning   --------- SKIPPED ")
	} else {
		log.Println("info: --------   AutoProvisioning   --------- ")
		log.Println("info: AutoProvisioning Enabled    " + fmt.Sprintf("%t", Config().Global.Software.AutoProvisioning.Enabled))
		log.Println("info: Talkkonned ID (tkid)        " + Config().Global.Software.AutoProvisioning.TkID)
		log.Println("info: AutoProvisioning Server URL " + hideURLPassword(Config().Global.Software.AutoProvisioning.URL))
		log.Println("info: Config Local Path           " + Config().Global.Software.AutoProvisioning.SaveFilePath)
		log.Println("info: Config Local Filename       " + Config().Global.Software.AutoProvisioning.SaveFilename)
	}

	if !Config().Global.Software.PrintVariables.PrintBeacon {
		log.Println("info: --------   Beacon   --------- SKIPPED ")
	} else {
		log.Println("info: --------  Beacon   --------- ")
		log.Println("info: Beacon Enabled            " + fmt.Sprintf("%t", Config().Global.Software.Beacon.Enabled))
		log.Println("info: Beacon Filename & Path    " + Config().Global.Software.Beacon.BeaconFileAndPath)
		log.Println("info: Beacon Time (Secs)        " + fmt.Sprintf("%v", Config().Global.Software.Beacon.BeaconTimerSecs))
		log.Println("info: Beacon Volume Into Stream " + fmt.Sprintf("%v", Config().Global.Software.Beacon.BeaconVolumeIntoStream))
		log.Println("info: Beacon GPIOName           " + fmt.Sprintf("%v", Config().Global.Software.Beacon.GPIOName))
		log.Println("info: Local Volume              " + fmt.Sprintf("%v", Config().Global.Software.Beacon.LocalPlay))
		log.Println("info: Beacon Play Into Stream   " + fmt.Sprintf("%v", Config().Global.Software.Beacon.Playintostream))
	}

	if !Config().Global.Software.PrintVariables.PrintTTS {
		log.Println("info: --------   TTS  -------- SKIPPED ")
	} else {
		log.Println("info: -------- TTS  -------- ")
		log.Println("info: Enabled      " + fmt.Sprintf("%t", Config().Global.Software.TTS.Enabled))
		log.Println("info: Volume Level ", Config().Global.Software.TTS.Volumelevel)
		log.Println("info: Language     ", Config().Global.Software.TTS.Language)
		for _, tts := range Config().Global.Software.TTS.Sound {
			log.Printf("%+v\n", tts)
		}
	}

	if !Config().Global.Software.PrintVariables.PrintSMTP {
		log.Println("info: --------   Gmail SMTP Settings  -------- SKIPPED ")
	} else {
		log.Println("info: --------  Gmail SMTP Settings  -------- ")
		log.Println("info: Email Enabled   " + fmt.Sprintf("%t", Config().Global.Software.SMTP.Enabled))
		log.Println("info: Username        " + Config().Global.Software.SMTP.Username)
		log.Println("info: Password        " + maskPassword(Config().Global.Software.SMTP.Password))
		log.Println("info: Receiver        " + Config().Global.Software.SMTP.Receiver)
		log.Println("info: Subject         " + Config().Global.Software.SMTP.Subject)
		log.Println("info: Message         " + Config().Global.Software.SMTP.Message)
		log.Println("info: GPS Date/Time   " + fmt.Sprintf("%t", Config().Global.Software.SMTP.GpsDateTime))
		log.Println("info: GPS Lat/Long    " + fmt.Sprintf("%t", Config().Global.Software.SMTP.GpsLatLong))
		log.Println("info: Google Maps URL " + fmt.Sprintf("%t", Config().Global.Software.SMTP.GoogleMapsURL))
	}

	if !Config().Global.Software.PrintVariables.PrintSounds {
		log.Println("info: ------------ Sounds  ------------------ SKIPPED ")

	} else {
		log.Println("info: ------------- Sounds  ------------------ ")
		for _, sounds := range Config().Global.Software.Sounds.Sound {
			log.Printf("info: |Event=%v |File=%v |Volume=%v |Blocking=%v |Enabled=%v\n", sounds.Event, sounds.File, sounds.Volume, sounds.Blocking, sounds.Enabled)
		}
		log.Println("info: Input Enabled         " + fmt.Sprintf("%t", Config().Global.Software.Sounds.Input.Enabled))
		for _, input := range Config().Global.Software.Sounds.Input.Sound {
			log.Printf("info: |Event=%v |File=%v |Enabled=%v\n", input.Event, input.File, input.Enabled)
		}
		log.Println("info: Repeater Tone Enabled      " + fmt.Sprintf("%t", Config().Global.Software.Sounds.Repeatertone.Enabled))
		log.Println("info: Repeater Tone Volume       ", Config().Global.Software.Sounds.Repeatertone.Sound.Volume)
		log.Println("info: Repeater Tone Freq (Hz)    ", Config().Global.Software.Sounds.Repeatertone.Sound.ToneFrequencyHz)
		log.Println("info: Repeater Tone Duration (s) ", Config().Global.Software.Sounds.Repeatertone.Sound.ToneDurationSec)
		log.Println("info: Repeater Tone Direction    ", Config().Global.Software.Sounds.Repeatertone.Sound.Direction)

	}

	if !Config().Global.Software.PrintVariables.PrintHTTPAPI {
		log.Println("info: ------------ HTTP API  ----------------- SKIPPED ")
	} else {
		log.Println("info: ------------ HTTP API  ----------------- ")
		log.Println("info: HTTP API Enabled ", Config().Global.Software.RemoteControl.HTTP.Enabled)
		log.Println("info: HTTP API Listen Port ", Config().Global.Software.RemoteControl.HTTP.ListenPort)
		log.Println("info: Config Editor Password Set ", Config().Global.Software.RemoteControl.ConfigEditor.Password != "")
		log.Println("info: UIStatus Enabled ", Config().Global.Software.RemoteControl.UIStatus.Enabled)
		log.Println("info: UIStatus Listen IP ", Config().Global.Software.RemoteControl.UIStatus.ListenIP)
		log.Println("info: UIStatus Listen Port ", Config().Global.Software.RemoteControl.UIStatus.ListenPort)
		log.Println("info: UIStatus URL Path ", Config().Global.Software.RemoteControl.UIStatus.URL)
		log.Println("info: UIStatus URL ", UIStatusURL())
		log.Println("info: Remote Control Network ACL Enabled ", Config().Global.Software.RemoteControl.NetworkACL.Enabled)
		for _, n := range Config().Global.Software.RemoteControl.NetworkACL.Network {
			if strings.TrimSpace(n.CIDR) != "" {
				log.Println("info: Remote Control Network ACL CIDR ", strings.TrimSpace(n.CIDR))
			}
		}
		for _, command := range Config().Global.Software.RemoteControl.HTTP.Command {
			log.Printf("info: Enabled=%v Action=%v Name=%v Param=%v Message=%v\n", command.Enabled, command.Action, command.Funcname, command.Funcparamname, command.Message)
		}
	}

	if !Config().Global.Software.PrintVariables.PrintMQTT {
		log.Println("info: ------------ MQTT Function ------- SKIPPED ")
	} else {
		log.Println("info: ------------ MQTT Function -------------- ")
		log.Println("info: Enabled             " + fmt.Sprintf("%v", Config().Global.Software.RemoteControl.MQTT.Enabled))
		log.Println("info: Subscibe Topic      " + fmt.Sprintf("%v", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTSubTopic))
		log.Println("info: Publish  Topic      " + fmt.Sprintf("%v", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTPubTopic))
		log.Println("info: Broker              " + hideURLPassword(Config().Global.Software.RemoteControl.MQTT.Settings.MQTTBroker))
		log.Println("info: Password            " + maskPassword(Config().Global.Software.RemoteControl.MQTT.Settings.MQTTPassword))
		log.Println("info: Id                  " + fmt.Sprintf("%v", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTId))
		log.Println("info: Cleansess           " + fmt.Sprintf("%v", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTCleansess))
		log.Println("info: Qos                 " + fmt.Sprintf("%v", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTQos))
		log.Println("info: Num                 " + fmt.Sprintf("%v", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTNum))
		log.Println("info: Payload             " + fmt.Sprintf("%v", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTPayload))
		log.Println("info: Action              " + fmt.Sprintf("%v", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTAction))
		log.Println("info: Store               " + fmt.Sprintf("%v", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTStore))
		log.Println("info: AttentionBlinkTimes " + fmt.Sprintf("%v", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTAttentionBlinkTimes))
		log.Println("info: AttentionBlinkmsecs " + fmt.Sprintf("%v", Config().Global.Software.RemoteControl.MQTT.Settings.MQTTAttentionBlinkmsecs))
		for _, command := range Config().Global.Software.RemoteControl.MQTT.Commands.Command {
			log.Printf("info: Enabled=%v Action=%v Message=%v\n", command.Enabled, command.Action, command.Message)
		}
	}

	if !Config().Global.Software.PrintVariables.PrintTTSMessages {
		log.Println("info: ------------ TTSMessages Function ------- SKIPPED ")
	} else {
		log.Println("info: ------------ TTSMessages Function -------------- ")
		log.Println("info: Enabled                      " + fmt.Sprintf("%v", Config().Global.Software.TTSMessages.Enabled))
		log.Println("info: LocalPlay                    " + fmt.Sprintf("%v", Config().Global.Software.TTSMessages.LocalPlay))
		log.Println("info: Play Into Stream             " + fmt.Sprintf("%v", Config().Global.Software.TTSMessages.PlayIntoStream))
		log.Println("info: TTS Speak Volume Into Stream " + fmt.Sprintf("%v", Config().Global.Software.TTSMessages.SpeakVolumeIntoStream))
		log.Println("info: TTS Play Volume Into Stream  " + fmt.Sprintf("%v", Config().Global.Software.TTSMessages.PlayVolumeIntoStream))
		log.Println("info: TTSLanguage                  " + fmt.Sprintf("%v", Config().Global.Software.TTSMessages.TTSLanguage))
		log.Println("info: TTSLanguageThai              " + fmt.Sprintf("%v", Config().Global.Software.TTSMessages.TTSLanguageThai))
		log.Println("info: TTSSoundDirectory            " + fmt.Sprintf("%v", Config().Global.Software.TTSMessages.TTSSoundDirectory))
		log.Println("info: TTSAnnouncementTone Enabled  " + fmt.Sprintf("%v", Config().Global.Software.TTSMessages.TTSTone.ToneEnabled))
		log.Println("info: TTSAnnouncementTone File     " + fmt.Sprintf("%v", Config().Global.Software.TTSMessages.TTSTone.ToneFile))
		log.Println("info: TTSMessageFromTag            " + fmt.Sprintf("%v", Config().Global.Software.TTSMessages.TTSMessageFromTag))
		log.Println("info: TTSGPIOEnabled               " + fmt.Sprintf("%v", Config().Global.Software.TTSMessages.GPIO.Enabled))
		log.Println("info: TTSGPIOName                  " + fmt.Sprintf("%v", Config().Global.Software.TTSMessages.GPIO.Name))
		log.Println("info: TTSPreDelay                  " + fmt.Sprintf("%v", ttsDelay(Config().Global.Software.TTSMessages.PreDelay.Value, Config().Global.Software.TTSMessages.PreDelay.Enabled)))
		log.Println("info: TTSPostDelay                 " + fmt.Sprintf("%v", ttsDelay(Config().Global.Software.TTSMessages.PostDelay.Value, Config().Global.Software.TTSMessages.PostDelay.Enabled)))
	}

	if !Config().Global.Software.PrintVariables.PrintIgnoreUser {
		log.Println("info: ------------ IgnoreUserRegex Function ------- SKIPPED ")
	} else {
		log.Println("info: ------------ IgnoreUserRegex Function -------------- ")
		log.Println("info: Enabled             " + fmt.Sprintf("%v", Config().Global.Software.IgnoreUser.IgnoreUserEnabled))
		log.Println("info: IgnoreUserRegex     " + fmt.Sprintf("%v", Config().Global.Software.IgnoreUser.IgnoreUserRegex))
	}

	if !Config().Global.Software.PrintVariables.PrintHardware {
		log.Println("info: ------------  Hardware Settings -------------- SKIPPED")
	} else {
		log.Println("info: ------------  Hardware Settings -------------- ")
		log.Println("info: Target Board                 " + fmt.Sprintf("%v", Config().Global.Hardware.TargetBoard))
		log.Println("info: LED Strip Enabled            " + fmt.Sprintf("%v", Config().Global.Hardware.LedStripEnabled))
		log.Println("info: VoiceActivity LED Timer (ms) " + fmt.Sprintf("%v", Config().Global.Hardware.VoiceActivityTimermsecs))
	}

	if !Config().Global.Software.PrintVariables.PrintGPIOExpander {
		log.Println("info: ------------  GPIO Expander -------------- SKIPPED")
	} else {
		log.Println("info: ------------  GPIO Expander -------------- ")
		log.Println("info: GPIO Expander Enabled        " + fmt.Sprintf("%v", Config().Global.Hardware.IO.GPIOExpander.Enabled))
		if Config().Global.Hardware.IO.GPIOExpander.Enabled {
			for _, gpioexpander := range Config().Global.Hardware.IO.GPIOExpander.Chip {
				log.Printf("info: ID=%v I2CBus=%v MCP23017Device=%v Enabled=%v\n", gpioexpander.ID, gpioexpander.I2Cbus, gpioexpander.MCP23017Device, gpioexpander.Enabled)
			}
		}
	}

	if !Config().Global.Software.PrintVariables.PrintMax7219 {
		log.Println("info: ------------  Max7219 -------------- SKIPPPED")
	} else {
		log.Println("info: ------------  Max7219 -------------- ")
		log.Println("info: Enabled    " + fmt.Sprintf("%v", Config().Global.Hardware.IO.Max7219.Enabled))
		log.Println("info: Cascaded   " + fmt.Sprintf("%v", Config().Global.Hardware.IO.Max7219.Max7219Cascaded))
		log.Println("info: SPIBus     " + fmt.Sprintf("%v", Config().Global.Hardware.IO.Max7219.SPIBus))
		log.Println("info: SPIDevice  " + fmt.Sprintf("%v", Config().Global.Hardware.IO.Max7219.SPIDevice))
		log.Println("info: Brightness " + fmt.Sprintf("%v", Config().Global.Hardware.IO.Max7219.Brightness))
	}

	if !Config().Global.Software.PrintVariables.PrintPins {
		log.Println("info: ------------  PINS -------------- SKIPPED")
	} else {
		log.Println("info: ------------  PINS -------------- ")
		for _, pins := range Config().Global.Hardware.IO.Pins.Pin {
			log.Printf("info: Direction=%v Device%v Name=%v PinNo=%v Type=%v ID=%v Inverted=%v Enabled=%v\n", pins.Direction, pins.Device, pins.Name, pins.PinNo, pins.Type, pins.ID, pins.Inverted, pins.Enabled)
		}
	}

	if !Config().Global.Software.PrintVariables.PrintRotary {
		log.Println("info: ------------  PINS -------------- SKIPPED")
	} else {
		log.Println("info: ------------  Rotary -------------- ")
		for _, control := range Config().Global.Hardware.IO.RotaryEncoder.Control {
			log.Printf("info: Enabled=%v Fuction=%v\n", control.Enabled, control.Function)
		}
	}

	if !Config().Global.Software.PrintVariables.PrintPulse {
		log.Println("info: ------------  Pulse -------------- SKIPPED")
	} else {
		log.Println("info: ------------  Pulse -------------- ")
		log.Println("info: Leading  (ms) " + fmt.Sprintf("%v", Config().Global.Hardware.IO.Pulse.Leading))
		log.Println("info: Pulse    (ms) " + fmt.Sprintf("%v", Config().Global.Hardware.IO.Pulse.Pulse))
		log.Println("info: Trailing (ms) " + fmt.Sprintf("%v", Config().Global.Hardware.IO.Pulse.Trailing))
	}

	if !Config().Global.Software.PrintVariables.PrintVolumeButtonStep {
		log.Println("info: ------------  Volume Step -------------- SKIPPED")
	} else {
		log.Println("info: ------------  Volume Step -------------- ")
		log.Println("info: Vol Up   Step " + fmt.Sprintf("%v", Config().Global.Hardware.IO.VolumeButtonStep.VolUpStep))
		log.Println("info: Vol Down Step " + fmt.Sprintf("%v", Config().Global.Hardware.IO.VolumeButtonStep.VolDownStep))
	}

	if !Config().Global.Software.PrintVariables.PrintHeartBeat {
		log.Println("info: ---------- HEARTBEAT -------------------- SKIPPED ")
	} else {
		log.Println("info: ---------- HEARTBEAT -------------------- ")
		log.Println("info: HeartBeat Enabled " + fmt.Sprintf("%v", Config().Global.Hardware.HeartBeat.Enabled))
		log.Println("info: Period  mSecs     " + fmt.Sprintf("%v", Config().Global.Hardware.HeartBeat.Periodmsecs))
		log.Println("info: Led On  mSecs     " + fmt.Sprintf("%v", Config().Global.Hardware.HeartBeat.LEDOnmsecs))
		log.Println("info: Led Off mSecs     " + fmt.Sprintf("%v", Config().Global.Hardware.HeartBeat.LEDOffmsecs))
	}

	if !Config().Global.Software.PrintVariables.PrintComment {
		log.Println("info: ------------ Comment  ------------------- SKIPPED ")
	} else {
		log.Println("info: ------------ Comment  ------------------- ")
		log.Println("info: Comment Button Pin            " + fmt.Sprintf("%v", CommentButtonPin))
		log.Println("info: Comment Message State 1 (off) " + fmt.Sprintf("%v", Config().Global.Hardware.Comment.CommentMessageOff))
		log.Println("info: Comment Message State 2 (on)  " + fmt.Sprintf("%v", Config().Global.Hardware.Comment.CommentMessageOn))
	}

	if !Config().Global.Software.PrintVariables.PrintLCD {
		log.Println("info: ------------ LCD  ----------------------- SKIPPED ")
	} else {
		log.Println("info: ------------ LCD HD44780 ----------------------- ")
		log.Println("info: LCDEnabled               " + fmt.Sprintf("%v", LCDEnabled))
		log.Println("info: LCDInterfaceType         " + fmt.Sprintf("%v", LCDInterfaceType))
		log.Println("info: Lcd I2C Address          " + fmt.Sprintf("%x", LCDI2CAddress))
		log.Println("info: Back Light Timer Enabled " + fmt.Sprintf("%t", LCDBackLightTimerEnabled))
		log.Println("info: Back Light Timer Timeout " + fmt.Sprintf("%v", LCDBackLightTimeout))
		log.Println("info: RS Pin " + fmt.Sprintf("%v", LCDRSPin))
		log.Println("info: E  Pin " + fmt.Sprintf("%v", LCDEPin))
		log.Println("info: D4 Pin " + fmt.Sprintf("%v", LCDD4Pin))
		log.Println("info: D5 Pin " + fmt.Sprintf("%v", LCDD5Pin))
		log.Println("info: D6 Pin " + fmt.Sprintf("%v", LCDD6Pin))
		log.Println("info: D7 Pin " + fmt.Sprintf("%v", LCDD7Pin))
	}

	if !Config().Global.Software.PrintVariables.PrintOLED {
		log.Println("info: ------------ OLED ----------------------- SKIPPED ")
	} else {
		log.Println("info: ------------ OLED ----------------------- ")
		log.Println("info: Enabled                 " + fmt.Sprintf("%v", OLEDEnabled))
		log.Println("info: Interfacetype           " + fmt.Sprintf("%v", OLEDInterfacetype))
		log.Println("info: DisplayRows             " + fmt.Sprintf("%v", OLEDDisplayRows))
		log.Println("info: DisplayColumns          " + fmt.Sprintf("%v", OLEDDisplayColumns))
		log.Println("info: DefaultI2cBus           " + fmt.Sprintf("%v", OLEDDefaultI2cBus))
		log.Println("info: DefaultI2cAddress       " + fmt.Sprintf("%v", OLEDDefaultI2cAddress))
		log.Println("info: ScreenWidth             " + fmt.Sprintf("%v", OLEDScreenWidth))
		log.Println("info: ScreenHeight            " + fmt.Sprintf("%v", OLEDScreenHeight))
		log.Println("info: CommandColumnAddressing " + fmt.Sprintf("%v", OLEDCommandColumnAddressing))
		log.Println("info: AddressBasePageStart    " + fmt.Sprintf("%v", OLEDAddressBasePageStart))
		log.Println("info: CharLength              " + fmt.Sprintf("%v", OLEDCharLength))
		log.Println("info: StartColumn             " + fmt.Sprintf("%v", OLEDStartColumn))
	}

	if !Config().Global.Software.PrintVariables.PrintGPS {
		log.Println("info: ------------ GPS  ------------------------ SKIPPED ")
	} else {
		log.Println("info: ------------ GPS  ------------------------ ")
		log.Println("info: Enabled                " + fmt.Sprintf("%t", Config().Global.Hardware.GPS.Enabled))
		log.Println("info: Port                   ", Config().Global.Hardware.GPS.Port)
		log.Println("info: Baud                   " + fmt.Sprintf("%v", Config().Global.Hardware.GPS.Baud))
		log.Println("info: TxData                 ", Config().Global.Hardware.GPS.TxData)
		log.Println("info: Even                   " + fmt.Sprintf("%v", Config().Global.Hardware.GPS.Even))
		log.Println("info: Odd                    " + fmt.Sprintf("%v", Config().Global.Hardware.GPS.Odd))
		log.Println("info: RS485                  " + fmt.Sprintf("%v", Config().Global.Hardware.GPS.Rs485))
		log.Println("info: RS485 High During Send " + fmt.Sprintf("%v", Config().Global.Hardware.GPS.Rs485HighDuringSend))
		log.Println("info: RS485 High After Send  " + fmt.Sprintf("%v", Config().Global.Hardware.GPS.Rs485HighAfterSend))
		log.Println("info: Stop Bits              " + fmt.Sprintf("%v", Config().Global.Hardware.GPS.StopBits))
		log.Println("info: Data Bits              " + fmt.Sprintf("%v", Config().Global.Hardware.GPS.DataBits))
		log.Println("info: Char Time Out          " + fmt.Sprintf("%v", Config().Global.Hardware.GPS.CharTimeOut))
		log.Println("info: Min Read               " + fmt.Sprintf("%v", Config().Global.Hardware.GPS.MinRead))
		log.Println("info: Rx                     " + fmt.Sprintf("%t", Config().Global.Hardware.GPS.Rx))
	}

	if !Config().Global.Software.PrintVariables.PrintTraccar {
		log.Println("info: ------------ Traccar  ------------------------ SKIPPED")

	} else {
		log.Println("info: ------------ Traccar  ------------------------ ")
		log.Println("info: Enabled               " + fmt.Sprintf("%t", Config().Global.Hardware.Traccar.Enabled))
		log.Println("info: Track                 ", Config().Global.Hardware.Traccar.Track)
		log.Println("info: Track Interval (secs) ", Config().Global.Hardware.Traccar.TrackIntervalSecs)
		log.Println("info: ClientID              ", Config().Global.Hardware.Traccar.ClientId)
		log.Println("info: Device Screen Enabled " + fmt.Sprintf("%t", Config().Global.Hardware.Traccar.DeviceScreenEnabled))
	}

	if !Config().Global.Software.PrintVariables.PrintPanic {
		log.Println("info: ------------ PANIC Function -------------- SKIPPED ")
	} else {
		log.Println("info: ------------ PANIC Function -------------- ")
		log.Println("info: Panic Function Enable          ", fmt.Sprintf("%t", Config().Global.Hardware.PanicFunction.Enabled))
		log.Println("info: Panic Sound Filename and Path  ", Config().Global.Hardware.PanicFunction.FilenameAndPath)
		log.Println("info: Panic Message                  ", Config().Global.Hardware.PanicFunction.Message)
		log.Println("info: Panic Email Send               ", fmt.Sprintf("%t", Config().Global.Hardware.PanicFunction.PMailEnabled))
		log.Println("info: Panic Message Send Recursively ", fmt.Sprintf("%t", Config().Global.Hardware.PanicFunction.RecursiveSendMessage))
		log.Println("info: Panic Volume                   ", fmt.Sprintf("%v", Config().Global.Hardware.PanicFunction.Volume))
		log.Println("info: Panic Send Ident               ", fmt.Sprintf("%t", Config().Global.Hardware.PanicFunction.SendIdent))
		log.Println("info: Panic Send GPS Location        ", fmt.Sprintf("%t", Config().Global.Hardware.PanicFunction.SendGpsLocation))
		log.Println("info: Panic TX Lock Enabled          ", fmt.Sprintf("%t", Config().Global.Hardware.PanicFunction.TxLockEnabled))
		log.Println("info: Panic TX Lock Timeout Secs     ", fmt.Sprintf("%v", Config().Global.Hardware.PanicFunction.TxLockTimeOutSecs))
		log.Println("info: Panic Low Profile Lights Enable", fmt.Sprintf("%v", Config().Global.Hardware.PanicFunction.PLowProfile))
	}

	if !Config().Global.Software.PrintVariables.PrintUSBKeyboard {
		log.Println("info: ------------ USBKeyboard Function ------ SKIPPED ")
	} else {
		log.Println("info: ------------ USBKeyboard Function -------------- ")
		log.Println("info: USBKeyboardEnabled", Config().Global.Hardware.USBKeyboard.Enabled)
		log.Println("info: USBKeyboardPaths", Config().Global.Hardware.USBKeyboard.USBKeyboardPaths)
		log.Println("info: NumLockScanID", Config().Global.Hardware.USBKeyboard.NumlockScanID)
		log.Println("info: USBKeyboardGrab", Config().Global.Hardware.USBKeyboard.Grab)
	}

	if !Config().Global.Software.PrintVariables.PrintAudioRecord {
		log.Println("info: ------------ AUDIO RECORDING Function ------- SKIPPED ")
	} else {
		log.Println("info: ------------ AUDIO RECORDING Function -------------- ")
		log.Println("info: Audio Recording Enabled " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.Enabled))
		log.Println("info: Audio Recording On Start " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.RecordOnStart))
		log.Println("info: Audio Record Mode " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.RecordMode))
		log.Println("info: Audio Recording Save Path " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.RecordSavePath))
		log.Println("info: Audio Recording Base Name " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.RecordBaseName))
		log.Println("info: Audio Recording Max File Size " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.MaxFileSize))
		log.Println("info: Audio Recording Index Log " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.RecordIndexLog))
		log.Println("info: Audio Recording Channel Buffer Size " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.ChannelBufferSize))
		log.Println("info: Audio Recording Write Flush Interval " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.WriteFlushInterval))
		log.Println("info: Audio Recording DB Enabled " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.RecordDB.Enabled))
		log.Println("info: Audio Recording DB Host " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.RecordDB.Host))
		log.Println("info: Audio Recording DB Port " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.RecordDB.Port))
		log.Println("info: Audio Recording DB User " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.RecordDB.User))
		log.Println("info: Audio Recording DB Password " + maskPassword(Config().Global.Hardware.AudioRecordFunction.RecordDB.Password))
		log.Println("info: Audio Recording DB Database " + fmt.Sprintf("%v", Config().Global.Hardware.AudioRecordFunction.RecordDB.Database))
	}

	if !Config().Global.Software.PrintVariables.PrintKeyboardMap {
		log.Println("info: ------------ KeyboardMap Function ------ SKIPPED ")
	} else {
		log.Println("info: ------------ KeyboardMap Function -------------- ")
		counter := 1
		for _, value := range Config().Global.Hardware.Keyboard.Command {
			if value.Enabled {
				log.Printf("info: %v Enabled %v Command %v ParamValue %v\n", counter, value.Enabled, value.Action, value.Paramvalue)
				counter++
			}
			if value.Usbkeyboard.Enabled {
				log.Println("info: USBKeyboard " + fmt.Sprintf("%+v", value.Usbkeyboard))
			}
			if value.Ttykeyboard.Enabled {
				log.Println("info: TTYKeyboard " + fmt.Sprintf("%+v", value.Ttykeyboard))
			}
		}
	}

	if !Config().Global.Software.PrintVariables.PrintRadioModule {
		log.Println("info: ------------ KeyboardMap Function ------ SKIPPED ")
	} else {
		log.Println("info: ------------ RadioModule Function -------------- ")
		log.Println("info: Radio  Enabled     " + fmt.Sprintf("%v", Config().Global.Hardware.Radio.Enabled))
		log.Println("info: SA818  Enabled     " + fmt.Sprintf("%v", Config().Global.Hardware.Radio.Sa818.Enabled))
		log.Println("info: SA818  PD Enabled  " + fmt.Sprintf("%v", Config().Global.Hardware.Radio.Sa818.PDEnabled))
		log.Println("info: Connect Channel ID " + fmt.Sprintf("%v", Config().Global.Hardware.Radio.ConnectChannelID))
		log.Println("info: Serial Enabled  " + fmt.Sprintf("%v", Config().Global.Hardware.Radio.Sa818.Serial.Enabled))
		log.Println("info: Serial Port     " + fmt.Sprintf("%v", Config().Global.Hardware.Radio.Sa818.Serial.Port))
		log.Println("info: Serial Baud     " + fmt.Sprintf("%v", Config().Global.Hardware.Radio.Sa818.Serial.Baud))
		log.Println("info: Serial DataBits " + fmt.Sprintf("%v", Config().Global.Hardware.Radio.Sa818.Serial.Databits))
		log.Println("info: Serial StopBits " + fmt.Sprintf("%v", Config().Global.Hardware.Radio.Sa818.Serial.Stopbits))
		counter := 1
		for _, channel := range Config().Global.Hardware.Radio.Sa818.Channels.Channel {
			if channel.Enabled {
				var ChannelIsCurrent string = "x"
				if channel.ID == Config().Global.Hardware.Radio.ConnectChannelID {
					ChannelIsCurrent = "✓"
				}
				log.Printf("info: %v %v. Bandwidth %v RXFreq %vMhz, TXFreq %vMhz Squelch %v CTSS Tone %v DCS Tone %v Pre/DeEmph %v Highpass %v Lowpass %v Volume %v TXPower %v\n", ChannelIsCurrent, counter, channel.Bandwidth, channel.Rxfreq, channel.Txfreq, channel.Squelch, channel.Ctcsstone, channel.Dcstone, channel.Predeemph, channel.Highpass, channel.Lowpass, channel.Volume, channel.TXPower)
				counter++
			}
		}
		log.Println("info: ------------ Internet Streaming Radio (<Radio>) -------------- ")
		log.Println("info: StreamingRadio Enabled          " + fmt.Sprintf("%v", Config().Global.StreamingRadio.Enabled))
		log.Println("info: StreamingRadio AutoResumeDelay  " + fmt.Sprintf("%v", Config().Global.StreamingRadio.AutoResumeDelay))
		log.Println("info: StreamingRadio InterruptionMode " + fmt.Sprintf("%v", Config().Global.StreamingRadio.InterruptionMode))
		log.Println("info: StreamingRadio MasterVolume     " + fmt.Sprintf("%v", Config().Global.StreamingRadio.MasterVolume))
		log.Println("info: StreamingRadio AlsaDevice       " + fmt.Sprintf("%v", Config().Global.StreamingRadio.AlsaDevice))
		log.Println("info: StreamingRadio FFmpegPath       " + fmt.Sprintf("%v", Config().Global.StreamingRadio.FFmpegPath))
		log.Println("info: StreamingRadio YoutubeMusicPlayback " + fmt.Sprintf("%v", Config().Global.StreamingRadio.YoutubeMusicPlayback))
		log.Println("info: StreamingRadio YtDlpPath         " + fmt.Sprintf("%v", Config().Global.StreamingRadio.YtDlpPath))
		log.Println("info: StreamingRadio YtDlpFormat      " + fmt.Sprintf("%v", Config().Global.StreamingRadio.YtDlpFormat))
		log.Println("info: StreamingRadio AnnounceStationTTS " + fmt.Sprintf("%v", Config().Global.StreamingRadio.AnnounceStationTTS))
		log.Println("info: StreamingRadio StreamRetrySecs  " + fmt.Sprintf("%v", Config().Global.StreamingRadio.StreamRetrySecs))
		log.Println("info: StreamingRadio DuckVolumePercent " + fmt.Sprintf("%v", Config().Global.StreamingRadio.DuckVolumePercent))
		for i, st := range Config().Global.StreamingRadio.Stations.Station {
			log.Printf("info: StreamingRadio Station %v Name %q URL %q Vol %v Backend %q\n", i, st.Name, hideURLPassword(st.URL), st.Volume, st.Backend)
		}
	}

	if !Config().Global.Software.PrintVariables.PrintQuansheng {
		log.Println("info: ------------ Quansheng Radio Function ------ SKIPPED ")
	} else {
		q := Config().Global.Hardware.Quansheng
		log.Println("info: ------------ Quansheng Radio Function (qdock) -------------- ")
		log.Println("info: Quansheng Enabled            " + fmt.Sprintf("%v", q.Enabled))
		log.Println("info: Quansheng qdock URL          " + hideURLPassword(q.URL))
		log.Println("info: Quansheng Token Set          " + fmt.Sprintf("%v", q.Token != ""))
		log.Println("info: Quansheng Timeout msecs      " + fmt.Sprintf("%v", q.TimeoutMsecs))
		log.Println("info: Quansheng Startup Keys       " + fmt.Sprintf("%q", q.StartupKeys))
		log.Println("info: Quansheng Mumble->Radio      " + fmt.Sprintf("%v PTTTimeout %vs HangTime %vms MaxTX %vs", q.MumbleToRadio.Enabled, q.MumbleToRadio.PTTTimeoutSecs, q.MumbleToRadio.HangTimeMsecs, q.MumbleToRadio.MaxTXSecs))
		log.Println("info: Quansheng Radio->Mumble      " + fmt.Sprintf("%v HangTime %vms", q.RadioToMumble.Enabled, q.RadioToMumble.HangTimeMsecs))
	}

	if !Config().Global.Software.PrintVariables.PrintMultimedia {
		log.Println("info: ------------ Multimedia Function ------ SKIPPED ")
	} else {
		log.Println("info: ------------ Multimedia Function -------------- ")
		for _, value := range Config().Global.Multimedia.ID {
			if value.Enabled {
				log.Printf("info: Announcement Tone Enabled %v \n", value.Params.Announcementtone.Enabled)
				log.Printf("info: Announcement Tone File %v \n", value.Params.Announcementtone.File)
				log.Printf("info: GPIO Enabled %v \n", value.Params.GPIO.Enabled)
				log.Printf("info: GPIO Name    %v \n", value.Params.GPIO.Name)
				log.Printf("info: Profile ID           %v \n", value.Value)
				log.Printf("info: Local Play %v \n", value.Params.Localplay)
				log.Printf("info: Play Into Stream %v \n", value.Params.Playintostream)
				log.Printf("info: Stream Volume %v \n", value.Params.Streamvolume)
				log.Printf("info: Pre  Delay  %v \n", value.Params.Predelay)
				log.Printf("info: Post Delay %v \n", value.Params.Postdelay)
				log.Printf("info: Voice Target %v ID %v \n", multimediaVoicetargetEnabled(value.Params.Voicetarget.Value), value.Params.Voicetarget.ID)
				log.Printf("info: Multicast %v \n", value.Params.Multicast)
				log.Printf("info: Schedule Enabled %v IntervalSecs %v \n", value.Schedule.Enabled, value.Schedule.IntervalSecs)
				log.Printf("info: Enabled %v \n", value.Enabled)
				log.Printf("info: Media Souce %+v \n", value.Media.Source)
			}
		}
	}

	if !Config().Global.Software.PrintVariables.PrintMemoryChannels {
		log.Println("info: ------------ Memory Channels -------------- SKIPPED ")
	} else {
		log.Println("info: ------------ Memory Channels -------------- ")
		if Config().Global.Software.MemoryChannels.Enabled {
			for _, value := range Config().Global.Software.MemoryChannels.Channel {
				if value.Enabled {
					log.Printf("info: Memory Channel Enabled %v \n", value.Enabled)
					log.Printf("info: Memory Channel Name    %v \n", value.ChannelName)
					log.Printf("info: GPIO Name    %v \n", value.GPIOName)
				}
			}
		}
	}

	if !Config().Global.Software.PrintVariables.PrintPresetVoiceTargets {
		log.Println("info: ------------ Preset VoiceTargets --------------  SKIPPED ")
	} else {
		log.Println("info: ------------ Preset VoiceTargets -------------- ")
		if Config().Global.Software.PresetVoiceTargets.Enabled {
			for _, value := range Config().Global.Software.PresetVoiceTargets.VoiceTargetSet {
				if value.Enabled {
					log.Printf("info: VoiceTarget Enabled %v \n", value.Enabled)
					log.Printf("info: VoiceTarget ID      %v \n", value.ID)
					log.Printf("info: GPIO Name           %v \n", value.GPIOName)
				}
			}
		}
	}

	if !Config().Global.Software.PrintVariables.PrintMulticast {
		log.Println("info: ------------ Multicast ----------------------  SKIPPED ")
	} else {
		log.Println("info: ------------ Multicast ---------------------- ")
		multicast := Config().Global.Software.Multicast
		log.Printf("info: Multicast Enabled  %v \n", multicast.Enabled)
		if multicast.Enabled {
			log.Printf("info: Group:Port        %v:%v \n", multicast.Group, multicast.Port)
			log.Printf("info: Codec            %v \n", mcNormalizeCodec(multicast.Codec))
			log.Printf("info: TTL              %v \n", multicast.TTL)
			log.Printf("info: Interface        %v \n", multicast.Interface)
			log.Printf("info: Packet msecs     %v \n", multicast.PacketMS)
			log.Printf("info: L16 Payload Type %v \n", multicast.L16PayloadType)
			log.Printf("info: Volume           %v%% \n", multicast.Volume)
			log.Printf("info: All Channels     %v \n", multicast.AllChannels)
			log.Printf("info: Hangover msecs   %v \n", multicast.HangoverMS)
			log.Printf("info: Include Users    %v \n", multicast.Include.User)
			log.Printf("info: Exclude Users    %v \n", multicast.Exclude.User)
		}
	}
}

func modifyXMLTagServerHopping(inputXMLFile string, newserverindex int) {

	if !FileExists(inputXMLFile) {
		log.Println("error: Cannot Server Hop Cannot Find XML Config File at ", inputXMLFile)
		return
	}

	if Config().Global.Software.Settings.NextServerIndex == newserverindex {
		log.Println("error: Server Index is Not Changed")
		return
	}

	PreparedSEDCommand := fmt.Sprintf("s#<nextserverindex>[^<]*</nextserverindex>#<nextserverindex>%d</nextserverindex>#", newserverindex)
	cmd := exec.Command("sed", "-i", PreparedSEDCommand, inputXMLFile)

	err := cmd.Run()
	if err != nil {
		log.Println("error: Failed to Set Next Server XML Tag with Error ", err)
		return
	}

	killSession()
}

func normalizeUSBKeyboardDevicePaths(config *ConfigStruct) {
	hk := &config.Global.Hardware.USBKeyboard
	var paths []string
	for _, p := range hk.USBKeyboardDevs.Paths {
		p = strings.TrimSpace(p)
		if p != "" {
			paths = append(paths, p)
		}
	}
	if p := strings.TrimSpace(hk.LegacyUSBKeyboardPath); p != "" {
		paths = append(paths, p)
	}
	hk.USBKeyboardPaths = paths
}

func normalizeTTYKeyboardDevicePaths(config *ConfigStruct) {
	hk := &config.Global.Hardware.TTYKeyboard
	var paths []string
	for _, p := range hk.TTYKeyboardDevs.Paths {
		p = strings.TrimSpace(p)
		if p != "" {
			paths = append(paths, p)
		}
	}
	if p := strings.TrimSpace(hk.LegacyTTYKeyboardPath); p != "" {
		paths = append(paths, p)
	}
	hk.TTYKeyboardPaths = paths
}

// CheckConfigSanity checks the config in use.
func CheckConfigSanity() {
	var fatal string
	changeConfig(func(config *ConfigStruct) { fatal = checkConfig(config) })
	if fatal != "" {
		FatalCleanUp(fatal)
	}
	preloadEventSounds()
}

// checkConfig disables or repairs what is wrong in a config that is not in use yet. It returns
// why talkkonnect cannot run with it, if so.
func checkConfig(config *ConfigStruct) (fatal string) {

	Warnings := 0
	Alerts := 0

	log.Println("info: Starting XML Configuration Sanity and Logical Checks")
	normalizeUSBKeyboardDevicePaths(config)
	normalizeTTYKeyboardDevicePaths(config)

	Counter := 0
	for _, account := range config.Accounts.Account {
		if account.Default {
			if len(account.Name) == 0 {
				log.Print("warn: Config Error [Section Accounts] Account Name Not Defined for Enabled Account")
			}
			if len(account.ServerAndPort) == 0 {
				log.Print("alert: Config Error [Section Accounts] Account Server And Port Not Defined for Enabled Account")
			}

			if len(account.Certificate) > 0 && !FileExists(account.Certificate) {
				log.Print("warn: Config Error [Section Accounts] Certificate Enabled but Not Found")
			}
			Counter++
		}
	}

	if Counter == 0 {
		log.Print("alert: Config Error [Section Accounts] No Default/Enabled Accounts Found in Config")
		Alerts++
	}

	if index := config.Global.Software.Settings.NextServerIndex; index > 0 && index >= Counter {
		if Counter > 0 {
			log.Print("warn: Config Error [Section Settings] Next Server Index Invalid Defaulting back to 0")
			config.Global.Software.Settings.NextServerIndex = 0
			Warnings++
		} else {
			fatal = "alert: NextServerIndex is Not Correct Check NextServerIndex in Accounts Section of XML config file!, talkkonnect stopping now!"
		}
	}

	if config.Global.Software.AutoProvisioning.Enabled {

		if len(config.Global.Software.AutoProvisioning.TkID) == 0 || len(config.Global.Software.AutoProvisioning.URL) == 0 || len(config.Global.Software.AutoProvisioning.SaveFilePath) == 0 || len(config.Global.Software.AutoProvisioning.SaveFilename) == 0 {
			log.Print("warn: Config Error [Section Autoprovisioning] Some Parameters Not Defined Disabling AutoProvisioning")
			config.Global.Software.AutoProvisioning.Enabled = false
			Warnings++
		}

	}

	if config.Global.Software.ChannelScan.DwellTimeMsecs != 0 && config.Global.Software.ChannelScan.DwellTimeMsecs < scanMinDwellMsecs {
		log.Printf("warn: Config Error [Section ChannelScan] Dwell Time %v msecs Too Short, %v msecs Will Be Used\n", config.Global.Software.ChannelScan.DwellTimeMsecs, scanMinDwellMsecs)
		Warnings++
	}

	if config.Global.Software.ChannelScan.HangTimeMsecs != 0 && config.Global.Software.ChannelScan.HangTimeMsecs < scanMinHangMsecs {
		log.Printf("warn: Config Error [Section ChannelScan] Hang Time %v msecs Too Short, %v msecs Will Be Used\n", config.Global.Software.ChannelScan.HangTimeMsecs, scanMinHangMsecs)
		Warnings++
	}

	if config.Global.Software.Beacon.Enabled {
		if len(config.Global.Software.Beacon.BeaconFileAndPath) == 0 || config.Global.Software.Beacon.BeaconTimerSecs == 0 || (!config.Global.Software.Beacon.LocalPlay && !config.Global.Software.Beacon.Playintostream) {
			log.Print("warn: Config Error [Section Beacon] Some Parameters Not Defined Disabling Beacon")
			config.Global.Software.Beacon.Enabled = false
			Warnings++
		}
	}

	for index, profile := range config.Global.Multimedia.ID {
		if !profile.Enabled {
			continue
		}
		if len(strings.TrimSpace(profile.Value)) == 0 {
			log.Print("warn: Config Error [Section Multimedia] Profile enabled with empty id value")
			config.Global.Multimedia.ID[index].Enabled = false
			Warnings++
			continue
		}
		if !profile.Params.Localplay && !profile.Params.Playintostream && !profile.Params.Multicast {
			log.Printf("warn: Config Error [Section Multimedia] Profile %q has none of localplay, playintostream or multicast", profile.Value)
			config.Global.Multimedia.ID[index].Enabled = false
			Warnings++
			continue
		}
		if profile.Schedule.Enabled && profile.Schedule.IntervalSecs <= 0 {
			log.Printf("warn: Config Error [Section Multimedia] Profile %q schedule enabled with invalid intervalsecs", profile.Value)
			config.Global.Multimedia.ID[index].Schedule.Enabled = false
			Warnings++
		}
		if multimediaVoicetargetEnabled(profile.Params.Voicetarget.Value) && profile.Params.Voicetarget.ID > voiceTargetMaxID {
			log.Printf("warn: Config Error [Section Multimedia] Profile %q voicetarget id %v out of range (1-30), announcement will go to the current channel", profile.Value, profile.Params.Voicetarget.ID)
			config.Global.Multimedia.ID[index].Params.Voicetarget.ID = 0
			Warnings++
		}
		if profile.Params.Announcementtone.Enabled && len(profile.Params.Announcementtone.File) > 0 {
			if !FileExists(profile.Params.Announcementtone.File) && !checkRegex("(http|https|rtsp)", profile.Params.Announcementtone.File) {
				log.Printf("warn: Config Error [Section Multimedia] Profile %q announcement tone file missing: %v", profile.Value, profile.Params.Announcementtone.File)
				config.Global.Multimedia.ID[index].Params.Announcementtone.Enabled = false
				Warnings++
			}
		}
		for sourceIndex, source := range profile.Media.Source {
			if !source.Enabled || len(source.File) == 0 {
				continue
			}
			if !FileExists(source.File) && !checkRegex("(http|https|rtsp)", source.File) {
				log.Printf("warn: Config Error [Section Multimedia] Profile %q source %q file missing: %v", profile.Value, source.Name, source.File)
				config.Global.Multimedia.ID[index].Media.Source[sourceIndex].Enabled = false
				Warnings++
				continue
			}
			if source.Loop > maxMediaSourceLoops {
				log.Printf("warn: Config Error [Section Multimedia] Profile %q source %q loop %v exceeds the maximum of %v, clamping", profile.Value, source.Name, source.Loop, maxMediaSourceLoops)
				config.Global.Multimedia.ID[index].Media.Source[sourceIndex].Loop = maxMediaSourceLoops
				Warnings++
			}
		}
	}

	for index, sounds := range config.Global.Software.Sounds.Sound {
		if sounds.Enabled {
			if len(sounds.File) > 0 {
				if !FileExists(sounds.File) {
					if !checkRegex("(http|rtsp)", sounds.File) {
						log.Printf("warn: Config Error [Section Sounds] Enabled Sound Event %v File/Link Missing in Config\n", sounds.Event)
						config.Global.Software.Sounds.Sound[index].Enabled = false
						Warnings++
					}
				}
			}

			volume, _ := strconv.Atoi(sounds.Volume)
			if volume == 0 {
				log.Printf("warn: Config Error [Section Sounds] Enabled Sound Event %v Volume = 0 in Config\n", sounds.Event)
				config.Global.Software.Sounds.Sound[index].Enabled = false
				Warnings++
			}
		}
	}

	if config.Global.Software.RemoteSSHConsole.Enabled {
		if len(config.Global.Software.RemoteSSHConsole.Username) == 0 || len(config.Global.Software.RemoteSSHConsole.Password) == 0 || len(config.Global.Software.RemoteSSHConsole.IDRSAFile) == 0 || len(config.Global.Software.RemoteSSHConsole.Listen) == 0 {
			log.Print("warn: Config Error [Section RemoteConsole] Some Parameters Not Defined Disabling RemoteSSHConsole")
			config.Global.Software.RemoteSSHConsole.Enabled = false
			Warnings++
		}
	}
	if config.Global.Software.SMTP.Enabled {
		if len(config.Global.Software.SMTP.Username) == 0 || len(config.Global.Software.SMTP.Password) == 0 || len(config.Global.Software.SMTP.Receiver) == 0 {
			log.Print("warn: Config Error [Section SMTP] Some Parameters Not Defined Disabling SMTP")
			config.Global.Software.SMTP.Enabled = false
			Warnings++
		}
	}

	if config.Global.Software.MemoryChannels.Enabled {
		for _, memorychannel := range config.Global.Software.MemoryChannels.Channel {
			if !(memorychannel.GPIOName == "memorychannel1" || memorychannel.GPIOName == "memorychannel2" || memorychannel.GPIOName == "memorychannel3" || memorychannel.GPIOName == "memorychannel4") {
				log.Print("warn: Config Error [Section MEMORYCHANNELS] Some Parameters Not Defined CorrectlyDisabling Memory Channels")
				config.Global.Software.MemoryChannels.Enabled = false
				Warnings++
			}
		}
	}

	if config.Global.Software.PresetVoiceTargets.Enabled {
		for _, voicetarget := range config.Global.Software.PresetVoiceTargets.VoiceTargetSet {
			if !(voicetarget.GPIOName == "presetvoicetarget1" || voicetarget.GPIOName == "presetvoicetarget2" || voicetarget.GPIOName == "presetvoicetarget3" || voicetarget.GPIOName == "presetvoicetarget4" || voicetarget.GPIOName == "presetvoicetarget5") {
				log.Print("warn: Config Error [Section MEMORYCHANNELS] Some Parameters Not Defined CorrectlyDisabling Memory Channels")
				config.Global.Software.PresetVoiceTargets.Enabled = false
				Warnings++
			}
		}
	}

	if config.Global.Software.Multicast.Enabled {
		Warnings += checkMulticastConfigSanity(config)
	}

	// Checked after the section, because the checks above may have just disabled it.
	if !config.Global.Software.Multicast.Enabled {
		for _, profile := range config.Global.Multimedia.ID {
			if profile.Enabled && profile.Params.Multicast {
				log.Printf("warn: Config Error [Section Multimedia] Profile %q asks for multicast but the <multicast> section is not enabled", profile.Value)
				Warnings++
			}
		}
	}

	if config.Global.Hardware.VoiceActivityTimermsecs < 200 {
		log.Print("warn: Config Error [Section Hardware] VoiceActivityTimersecs < 200 setting to 200")
		config.Global.Hardware.VoiceActivityTimermsecs = 200
		Warnings++
	}

	for index, gpio := range config.Global.Hardware.IO.Pins.Pin {
		if gpio.Enabled {
			if !(gpio.Direction == "input" || gpio.Direction == "output") {
				log.Printf("warn: Config Error [Section GPIO] Enabled GPIO Name %v Pin Number %v Direction %v Misconfiguired\n", gpio.Name, gpio.PinNo, gpio.Direction)
				config.Global.Hardware.IO.Pins.Pin[index].Enabled = false
				Warnings++
			}
			if (gpio.Direction == "input") && !(gpio.Device == "pushbutton" || gpio.Device == "toggleswitch" || gpio.Device == "rotaryencoder") {
				log.Printf("warn: Config Error [Section GPIO] Enabled Input GPIO Name %v Pin Number %v Name Mis-Configured\n", gpio.Name, gpio.PinNo)
				config.Global.Hardware.IO.Pins.Pin[index].Enabled = false
				Warnings++
			}
			if (gpio.Direction == "output") && !(gpio.Device == "led/relay" || gpio.Device == "lcd") {
				log.Printf("warn: Config Error [Section GPIO] Enabled Output GPIO Name %v Pin Number %v Name Mis-Configured\n", gpio.Name, gpio.PinNo)
				config.Global.Hardware.IO.Pins.Pin[index].Enabled = false
				Warnings++
			}

			if !gpioPinNames[gpio.Name] {
				log.Printf("warn: Config Error [Section GPIO] Enabled GPIO Name %v Pin Number %v Invalid Name\n", gpio.Name, gpio.PinNo)
				config.Global.Hardware.IO.Pins.Pin[index].Enabled = false
				Warnings++
			}

			onExpander := gpio.Type == "mcp23017"
			if onExpander && gpio.PinNo >= expanderPins || !onExpander && !((gpio.PinNo > 0 && gpio.PinNo < 28) || (gpio.PinNo > 512 && gpio.PinNo < 540)) {
				log.Printf("warn: Config Error [Section GPIO] Enabled GPIO Name %v Pin Number %v Invalid GPIO Number\n", gpio.Name, gpio.PinNo)
				config.Global.Hardware.IO.Pins.Pin[index].Enabled = false
				Warnings++
			}

			if (config.Global.Hardware.OLED.Enabled || config.Global.Hardware.IO.GPIOExpander.Enabled || config.Global.Hardware.LCD.InterfaceType == "i2c") && !onExpander && (gpio.PinNo == 2 || gpio.PinNo == 3) {
				log.Printf("warn: Config Possible Pins Clash with I2C Interface [Section GPIO] Enabled GPIO Name %v Pin Number %v Invalid GPIO Number\n", gpio.Name, gpio.PinNo)
				Warnings++
			}

			if (config.Global.Hardware.LedStripEnabled) && !onExpander && (gpio.PinNo == 7 || gpio.PinNo == 8 || gpio.PinNo == 9 || gpio.PinNo == 10 || gpio.PinNo == 11) {
				log.Printf("warn: Config Possible Pins Clash with SPI Interface [Section GPIO] Enabled GPIO Name %v Pin Number %v Invalid GPIO Number\n", gpio.Name, gpio.PinNo)
				Warnings++
			}

			if onExpander && gpio.Direction == "input" {
				log.Printf("warn: [Section GPIO] Input %v Does Nothing, Buttons on a GPIO Expander Are Not Read\n", gpio.Name)
				Warnings++
			}

			if gpio.ID < 0 || gpio.ID >= len(D) {
				log.Print("warn: Config Error [Section GPIO] Invalid ChipID Address")
				config.Global.Hardware.IO.Pins.Pin[index].Enabled = false
				Warnings++
			}

			if gpio.Name == "heartbeat" {
				if config.Global.Hardware.HeartBeat.Periodmsecs < 100 || config.Global.Hardware.HeartBeat.LEDOnmsecs < 100 || config.Global.Hardware.HeartBeat.LEDOffmsecs < 100 {
					if gpio.PinNo == 0 {
						log.Printf("warn: Config Error [Section GPIO] Name %v Invalid GPIO Pin %v Value\n", gpio.Name, gpio.PinNo)
						config.Global.Hardware.IO.Pins.Pin[index].Enabled = false
						Warnings++
					}
				}
			}

		}
	}

	for name, delay := range map[string]time.Duration{"predelay": config.Global.Software.TTSMessages.PreDelay.Value, "postdelay": config.Global.Software.TTSMessages.PostDelay.Value} {
		if delay < 0 || delay > maxTTSDelaySecs {
			log.Printf("warn: Config Error [Section TTSMessages] Ignoring %v %v, It Is in Seconds and Can Be 0 to %v\n", name, int64(delay), maxTTSDelaySecs)
			Warnings++
		}
	}

	if config.Global.Hardware.LCD.BacklightTimerEnabled && (!config.Global.Hardware.OLED.Enabled && !config.Global.Hardware.LCD.Enabled) {
		log.Println("warn: Disabling Backlight Timer Since Neither LCD or OLED Displays Enabled")
		config.Global.Hardware.LCD.BacklightTimerEnabled = false
		Warnings++
	}

	if config.Global.Hardware.LCD.Enabled {
		if !(config.Global.Hardware.LCD.InterfaceType == "i2c" || config.Global.Hardware.LCD.InterfaceType == "parallel") {
			log.Printf("warn: Config Error [Section LCD] Enabled LCD Interface Type %v Invalid\n", config.Global.Hardware.LCD.InterfaceType)
			config.Global.Hardware.LCD.Enabled = false
			Warnings++
		}

		if config.Global.Hardware.LCD.InterfaceType == "i2c" {
			if config.Global.Hardware.LCD.I2CAddress == 0 {
				log.Printf("warn: Config Error [Section LCD] Enabled LCD Interface %v Invalid\n", config.Global.Hardware.LCD.InterfaceType)
				config.Global.Hardware.LCD.Enabled = false
				Warnings++
			}
		}

		if config.Global.Hardware.LCD.InterfaceType == "parallel" {
			if config.Global.Hardware.LCD.RsPin == 0 {
				log.Printf("warn: Config Error [Section LCD] Enabled LCD Interface %v RsPin %v Invalid\n", config.Global.Hardware.LCD.InterfaceType, config.Global.Hardware.LCD.RsPin)
				config.Global.Hardware.LCD.Enabled = false
				Warnings++
			}
			if config.Global.Hardware.LCD.EPin == 0 {
				log.Printf("warn: Config Error [Section LCD] Enabled LCD Interface %v EPin %v Invalid\n", config.Global.Hardware.LCD.InterfaceType, config.Global.Hardware.LCD.RsPin)
				config.Global.Hardware.LCD.Enabled = false
				Warnings++
			}
			if config.Global.Hardware.LCD.D4Pin == 0 {
				log.Printf("warn: Config Error [Section LCD] Enabled LCD Interface %v D4Pin %v Invalid\n", config.Global.Hardware.LCD.InterfaceType, config.Global.Hardware.LCD.RsPin)
				config.Global.Hardware.LCD.Enabled = false
				Warnings++
			}
			if config.Global.Hardware.LCD.D5Pin == 0 {
				log.Printf("warn: Config Error [Section LCD] Enabled LCD Interface %v D5Pin %v Invalid\n", config.Global.Hardware.LCD.InterfaceType, config.Global.Hardware.LCD.RsPin)
				config.Global.Hardware.LCD.Enabled = false
				Warnings++
			}
			if config.Global.Hardware.LCD.D6Pin == 0 {
				log.Printf("warn: Config Error [Section LCD] Enabled LCD Interface %v D6Pin %v Invalid\n", config.Global.Hardware.LCD.InterfaceType, config.Global.Hardware.LCD.RsPin)
				config.Global.Hardware.LCD.Enabled = false
				Warnings++
			}
			if config.Global.Hardware.LCD.D7Pin == 0 {
				log.Printf("warn: Config Error [Section LCD] Enabled LCD Interface %v D7Pin %v Invalid\n", config.Global.Hardware.LCD.InterfaceType, config.Global.Hardware.LCD.RsPin)
				config.Global.Hardware.LCD.Enabled = false
				Warnings++
			}
		}
	}
	if config.Global.Hardware.LCD.BacklightTimerEnabled {
		if config.Global.Hardware.LCD.BackLightTimeoutSecs <= 0 {
			log.Print("warn: Config Error [Section LCD] Disabling Invalid Backlight Timer")
			config.Global.Hardware.LCD.BacklightTimerEnabled = false
			Warnings++
		}
	}

	if config.Global.Hardware.GPS.Enabled {
		if config.Global.Hardware.GPS.Port == "" {
			log.Print("warn: Config Error [Section GPS] Enabled GPS Without a Port\n")
			config.Global.Hardware.GPS.Enabled = false
			Warnings++
		} else if !FileExists(config.Global.Hardware.GPS.Port) {
			// it may still be starting, or be plugged in later
			log.Printf("warn: [Section GPS] GPS Port %v Is Not There Yet\n", config.Global.Hardware.GPS.Port)
			Warnings++
		}
		if !(config.Global.Hardware.GPS.Baud == 2400 || config.Global.Hardware.GPS.Baud == 4800 || config.Global.Hardware.GPS.Baud == 9600 || config.Global.Hardware.GPS.Baud == 14400 || config.Global.Hardware.GPS.Baud == 19200 || config.Global.Hardware.GPS.Baud == 38400 || config.Global.Hardware.GPS.Baud == 57600 || config.Global.Hardware.GPS.Baud == 115200) {
			log.Printf("warn: Config Error [Section GPS] Enabled GPS Port %v Invalid Baud %v Setting\n", config.Global.Hardware.GPS.Port, config.Global.Hardware.GPS.Baud)
			config.Global.Hardware.GPS.Enabled = false
			Warnings++
		}

		if config.Global.Hardware.GPS.Even && config.Global.Hardware.GPS.Odd {
			log.Printf("warn: Config Error [Section GPS] Enabled GPS Port %v Invalid Parity Both Even & Odd Set\n", config.Global.Hardware.GPS.Port)
			config.Global.Hardware.GPS.Enabled = false
			Warnings++
		}

		if config.Global.Hardware.GPS.StopBits == 0 {
			log.Printf("warn: Config Error [Section GPS] Enabled GPS Port %v Invalid Stop Bits\n", config.Global.Hardware.GPS.Port)
			config.Global.Hardware.GPS.Enabled = false
			Warnings++
		}

		if config.Global.Hardware.GPS.DataBits == 0 {
			log.Printf("warn: Config Error [Section GPS] Enabled GPS Port %v Invalid Data Bits\n", config.Global.Hardware.GPS.Port)
			config.Global.Hardware.GPS.Enabled = false
			Warnings++
		}
	}

	if interval := &config.Global.Hardware.Traccar.TrackIntervalSecs; *interval > 0 && *interval < minTrackInterval {
		log.Printf("warn: Config Error [Section Traccar] trackintervalsecs %v Is Too Short, Using %v\n", *interval, minTrackInterval)
		*interval = minTrackInterval
		Warnings++
	}

	if traccar := config.Global.Hardware.Traccar; !config.Global.Hardware.GPS.Enabled || !traccar.Enabled || !traccar.Track || traccar.TrackIntervalSecs == 0 {
		for _, pin := range config.Global.Hardware.IO.Pins.Pin {
			if pin.Enabled && pin.Name == "tracking" {
				log.Println("warn: Config Error [Section GPIO] The tracking Button Needs GPS, Traccar and track Enabled and trackintervalsecs Set, It Only Plays Its Sounds")
				Warnings++
			}
		}
	}

	if config.Global.Software.RemoteControl.MQTT.Enabled {

		if len(config.Global.Software.RemoteControl.MQTT.Settings.MQTTSubTopic) == 0 {
			log.Println("warn: Config Error [Section MQTT] Enabled MQTT With Empty Sub Topic")
			config.Global.Software.RemoteControl.MQTT.Enabled = false
			Warnings++
		}
		if len(config.Global.Software.RemoteControl.MQTT.Settings.MQTTPubTopic) == 0 {
			log.Println("warn: Config Error [Section MQTT] Enabled MQTT With Empty Pub Topic")
			config.Global.Software.RemoteControl.MQTT.Enabled = false
			Warnings++
		}
		if len(config.Global.Software.RemoteControl.MQTT.Settings.MQTTBroker) == 0 {
			log.Println("warn: Config Error [Section MQTT] Enabled MQTT With Empty Broker")
			config.Global.Software.RemoteControl.MQTT.Enabled = false
			Warnings++
		}
		if len(config.Global.Software.RemoteControl.MQTT.Settings.MQTTPassword) == 0 {
			log.Println("warn: Config Error [Section MQTT] Enabled MQTT With Empty MQTTPassword")
			config.Global.Software.RemoteControl.MQTT.Enabled = false
			Warnings++
		}
		if len(config.Global.Software.RemoteControl.MQTT.Settings.MQTTId) == 0 {
			log.Println("warn: Config Error [Section MQTT] Enabled MQTT With Empty MQTTID")
			config.Global.Software.RemoteControl.MQTT.Enabled = false
			Warnings++
		}

	}

	if config.Global.Hardware.Quansheng.Enabled {
		q := &config.Global.Hardware.Quansheng
		if q.URL == "" {
			q.URL = "http://127.0.0.1:8099"
		}
		if u, err := url.Parse(q.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			log.Printf("warn: Config Error [Section Quansheng] Invalid qdock URL %q, Disabling Quansheng\n", hideURLPassword(q.URL))
			q.Enabled = false
			Warnings++
		}
		if q.TimeoutMsecs <= 0 {
			q.TimeoutMsecs = 3000
		}
		if q.MumbleToRadio.PTTTimeoutSecs < 3 {
			q.MumbleToRadio.PTTTimeoutSecs = 30
		}
		if q.MumbleToRadio.HangTimeMsecs < 0 {
			q.MumbleToRadio.HangTimeMsecs = 0
		}
		if q.MumbleToRadio.MaxTXSecs <= 0 {
			q.MumbleToRadio.MaxTXSecs = 180
		}
		if q.RadioToMumble.HangTimeMsecs < 0 {
			q.RadioToMumble.HangTimeMsecs = 0
		}
	}

	if kbps := config.Global.Software.Settings.VoiceBitrateKbps; kbps != 0 && voiceBitrate(kbps) != kbps*1000 {
		log.Printf("warn: Config Error [Section Settings] voicebitratekbps %v Is Not %v to %v, Using %v\n", kbps, voiceMinimumKbps, voiceMaximumKbps, voiceBitrate(kbps)/1000)
		config.Global.Software.Settings.VoiceBitrateKbps = voiceBitrate(kbps) / 1000
		Warnings++
	}

	if config.Global.Software.IgnoreUser.IgnoreUserEnabled {
		if len(config.Global.Software.IgnoreUser.IgnoreUserRegex) < 4 {
			log.Printf("warn: Config Error [Section ignoreuser]  %v Invalid Regex\n", config.Global.Software.IgnoreUser.IgnoreUserRegex)
			config.Global.Software.IgnoreUser.IgnoreUserEnabled = false
		}
	}

	if config.Global.StreamingRadio.Enabled {
		if strings.TrimSpace(config.Global.StreamingRadio.InterruptionMode) == "" {
			config.Global.StreamingRadio.InterruptionMode = "stop"
		}
		mode := strings.ToLower(strings.TrimSpace(config.Global.StreamingRadio.InterruptionMode))
		if mode != "stop" && mode != "pause" && mode != "duck" {
			log.Printf("warn: Config Error [Section Radio] InterruptionMode %q invalid (use stop, pause, duck); defaulting to stop\n", config.Global.StreamingRadio.InterruptionMode)
			config.Global.StreamingRadio.InterruptionMode = "stop"
			Warnings++
		}
		if config.Global.StreamingRadio.MasterVolume <= 0 || config.Global.StreamingRadio.MasterVolume > 100 {
			if config.Global.StreamingRadio.MasterVolume != 0 {
				log.Printf("warn: Config Error [Section Radio] MasterVolume %v out of range 1-100; defaulting to 50\n", config.Global.StreamingRadio.MasterVolume)
				Warnings++
			}
			config.Global.StreamingRadio.MasterVolume = 50
		}
		if config.Global.StreamingRadio.AutoResumeDelay < 0 {
			config.Global.StreamingRadio.AutoResumeDelay = 15
		}
		if config.Global.StreamingRadio.AutoResumeDelay == 0 {
			config.Global.StreamingRadio.AutoResumeDelay = 15
		}
		if config.Global.StreamingRadio.StreamRetrySecs < 0 {
			config.Global.StreamingRadio.StreamRetrySecs = 5
		}
		if config.Global.StreamingRadio.StreamRetrySecs == 0 {
			config.Global.StreamingRadio.StreamRetrySecs = 5
		}
		if config.Global.StreamingRadio.DuckVolumePercent <= 0 || config.Global.StreamingRadio.DuckVolumePercent > 100 {
			config.Global.StreamingRadio.DuckVolumePercent = 10
		}
		if len(config.Global.StreamingRadio.Stations.Station) == 0 {
			log.Println("warn: Config [Section Radio] Enabled but no stations defined; built-in demo stations will be used until URLs are added")
			Warnings++
		}
		if config.Global.StreamingRadio.YoutubeMusicPlayback {
			yp := strings.TrimSpace(config.Global.StreamingRadio.YtDlpPath)
			if yp == "" {
				yp = "/usr/bin/yt-dlp"
			}
			found := false
			if filepath.IsAbs(yp) || strings.ContainsAny(yp, `/\`) {
				if _, err := os.Stat(yp); err == nil {
					found = true
				}
			} else if _, err := exec.LookPath(yp); err == nil {
				found = true
			}
			if !found {
				log.Printf("warn: YoutubeMusicPlayback enabled but yt-dlp not found (%q); install yt-dlp or set YtDlpPath\n", yp)
				Warnings++
			}
		}
	}

	for index, keyboard := range config.Global.Hardware.Keyboard.Command {
		if keyboard.Enabled {
			if !(keyboard.Action == "channelup" || keyboard.Action == "channeldown" || keyboard.Action == "serverup" || keyboard.Action == "serverdown" || keyboard.Action == "mute" || keyboard.Action == "unmute" || keyboard.Action == "mute-toggle" || keyboard.Action == "stream-toggle" || keyboard.Action == "volumeup" || keyboard.Action == "volumedown" || keyboard.Action == "volumerxup" || keyboard.Action == "volumerxdown" || keyboard.Action == "setcomment" || keyboard.Action == "transmitstart" || keyboard.Action == "transmitstop" || keyboard.Action == "pttkey" || keyboard.Action == "soundinterfacepttkey" || keyboard.Action == "record" || keyboard.Action == "voicetargetset" || keyboard.Action == "volup" || keyboard.Action == "voldown" || keyboard.Action == "mqttpubpayloadset" || keyboard.Action == "changechannel" || keyboard.Action == "memorychannel" || keyboard.Action == "listentochannelon" || keyboard.Action == "listentochanneloff" || keyboard.Action == "gpioinput" || keyboard.Action == "gpiooutput" || keyboard.Action == "volumetxup" || keyboard.Action == "volumetxdown" || keyboard.Action == "radiotoggle" || keyboard.Action == "radionext" || keyboard.Action == "radioprev" || keyboard.Action == "radiovolup" || keyboard.Action == "radiovoldown" || keyboard.Action == "voxon" || keyboard.Action == "voxoff" || keyboard.Action == "voxtoggle" || keyboard.Action == "replaylast" || keyboard.Action == "replaymissed" || keyboard.Action == "replaystop" || keyboard.Action == "currentrxvolume" || keyboard.Action == "currenttxvolume" || keyboard.Action == "repeatertoneplay") {
				log.Printf("warn: Config Error [Section Keyboard] Enabled Keyboard Action %v Invalid\n", keyboard.Action)
				config.Global.Hardware.Keyboard.Command[index].Enabled = false
				Warnings++

			}
			if keyboard.Usbkeyboard.Enabled {
				if keyboard.Usbkeyboard.Scanid <= 0 || keyboard.Usbkeyboard.Scanid > evdev.KEY_MAX {
					log.Printf("warn: Config Error [Section Keyboard] Enabled USBKeyboard ScanID %v Invalid\n", keyboard.Usbkeyboard.Scanid)
					config.Global.Hardware.Keyboard.Command[index].Usbkeyboard.Enabled = false
					Warnings++
				}
			}
			if keyboard.Ttykeyboard.Enabled {
				if keyboard.Ttykeyboard.Scanid <= 0 || keyboard.Ttykeyboard.Scanid > evdev.KEY_MAX {
					log.Printf("warn: Config Error [Section Keyboard] Enabled TTYKeyboard ScanID %v Invalid\n", keyboard.Ttykeyboard.Scanid)
					config.Global.Hardware.Keyboard.Command[index].Ttykeyboard.Enabled = false
					Warnings++
				}
			}
			if keyboard.Action == "memorychannel" {
				slot := strings.ToLower(strings.TrimSpace(keyboard.Paramvalue))
				if !(slot == "memorychannel1" || slot == "memorychannel2" || slot == "memorychannel3" || slot == "memorychannel4") {
					log.Printf("warn: Config Error [Section Keyboard] memorychannel paramvalue %q must be memorychannel1..memorychannel4\n", keyboard.Paramvalue)
					config.Global.Hardware.Keyboard.Command[index].Enabled = false
					Warnings++
				}
			}
		}
	}

	Warnings += warnDuplicateKeys(config)

	if Warnings+Alerts > 0 {
		if Alerts > 0 {
			fatal = "alert: Fatal Errors Found In talkkonnect.xml config file please fix errors, talkkonnect stopping now!"
		}

		if Warnings > 0 {
			log.Println("warn: Non-Critical Errors Found In talkkonnect.xml config file please fix errors or talkkonnect may not behave as expected")
		}
	} else {
		log.Println("info: Finished XML Configuration Sanity and Logical Checks Without Any Alerts/Errors/Warnings")
	}
	return fatal
}

// warnDuplicateKeys reports the keys that have more than one command, and returns how many.
func warnDuplicateKeys(config *ConfigStruct) (duplicates int) {
	usbActions, ttyActions := make(map[rune]string), make(map[rune]string)
	check := func(label string, actions map[rune]string, scanID rune, action string) {
		if previous, found := actions[scanID]; found {
			log.Printf("warn: Config Error [Section Keyboard] %s ScanID %v is Used by %v and %v, Only the Last One Works\n", label, scanID, previous, action)
			duplicates++
		}
		actions[scanID] = action
	}
	for _, command := range config.Global.Hardware.Keyboard.Command {
		if !command.Enabled {
			continue
		}
		if key := command.Usbkeyboard; key.Enabled {
			check("USBKeyboard", usbActions, key.Scanid, command.Action)
		}
		if key := command.Ttykeyboard; key.Enabled {
			check("TTYKeyboard", ttyActions, key.Scanid, command.Action)
		}
	}
	return duplicates
}

// hideURLPassword is for logging an address that may have a user and password in it.
func hideURLPassword(address string) string {
	at := strings.LastIndex(address, "@")
	if at < 0 {
		return address
	}
	start := strings.Index(address, "://")
	if start < 0 {
		return "****" + address[at:]
	}
	return address[:start+3] + "****" + address[at:]
}

// maskPassword only tells if there is a password.
func maskPassword(password string) string {
	if password == "" {
		return ""
	}
	return "****"
}
