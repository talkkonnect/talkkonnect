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
	"maps"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumbleffmpeg"
	"github.com/talkkonnect/volume-go"
)

var (
	maxchannelid     uint32
	shutdownExitCode int32 // set to 1 on abnormal termination
	mainLoopRunning  atomic.Bool
	cleanUpRunning   atomic.Bool // CleanUp is going to end the process

	// replaced by the tests
	exitProcess   = os.Exit
	powerOff      = powerOffNow
	powerOffDelay = 5 * time.Second
)

// cleanUpLimit is how long Init leaves it to CleanUp to end the process.
const cleanUpLimit = time.Minute

func powerOffNow() error {
	syscall.Sync() // the kernel does not do this by itself
	return syscall.Reboot(syscall.LINUX_REBOOT_CMD_POWER_OFF)
}

// FatalCleanUp requests shutdown. While the main ClientStart loop is running, this cancels MasterCtx so Init can run performCleanup and return. During early initialization, it performs cleanup and exits the process.
func FatalCleanUp(message string) {
	log.Println("alert: " + message)
	log.Println("alert: Talkkonnect Terminated Abnormally with the Error(s) As Described Above, Ignore any GPIO errors if you are not using Single Board Computer.")
	atomic.StoreInt32(&shutdownExitCode, 1)
	if mainLoopRunning.Load() {
		if appTalkkonnect != nil && appTalkkonnect.masterCancel != nil {
			appTalkkonnect.masterCancel()
		}
		return
	}
	log.Println("info: Fatal error before main loop — exiting process after cleanup")
	time.Sleep(2 * time.Second)
	performCleanup(false)
	os.Exit(int(atomic.LoadInt32(&shutdownExitCode)))
}

// AtExit, when set, runs once before the process ends or is replaced by a restart.
var (
	AtExit     func()
	atExitOnce sync.Once
)

func runAtExit() {
	if AtExit != nil {
		atExitOnce.Do(AtExit)
	}
}

// performCleanup releases hardware and lifecycle without exiting (used when returning from Init after ClientStart).
func performCleanup(withShutdown bool) {
	runAtExit()
	saveUserVolumes()
	internetRadioShutdownKill()
	StopOpusTrafficRecording()
	StopMulticastSender()
	QuanshengShutdown()

	if appTalkkonnect != nil {
		appTalkkonnect.shutdownDaemonLifecycle()
	}

	if Config().Global.Hardware.TargetBoard == "rpi" {
		t := time.Now()
		if LCDEnabled {
			showLCD("talkkonnect stopped", t.Format("02-01-2006 15:04:05"), "Please Visit", "www.talkkonnect.com")
		}
		if OLEDEnabled {
			Oled.DisplayOn()
			LCDIsDark.Store(false)
			oledDisplay(true, 0, OLEDStartColumn, "talkkonnect stopped")
			oledDisplay(false, 1, OLEDStartColumn, t.Format("02-01-2006 15:04:05"))
			oledDisplay(false, 1, OLEDStartColumn, "version "+talkkonnectVersion)
			oledDisplay(false, 3, OLEDStartColumn, "Report Any Bugs To")
			oledDisplay(false, 4, OLEDStartColumn, "https://github.com/")
			oledDisplay(false, 5, OLEDStartColumn, "talkkonnect")
			oledDisplay(false, 7, OLEDStartColumn, "www.talkkonnect.com")
			drawOLED() // before the process ends
		}
		hwSyncGPIOOutAll("led/relay", "off")
	}

	fmt.Println("SIGHUP Termination of Program Requested by User...shutting down talkkonnect")
	bottomCLIDisableLayout()
	if withShutdown {
		time.Sleep(powerOffDelay)
		if err := powerOff(); err != nil {
			log.Println("error: Cannot Power Off: ", err)
		}
	}
}

// CleanUp stops the process immediately after cleanup (menu quit, GPIO shutdown, duplicate instance).
func CleanUp(withShutdown bool) {
	cleanUpRunning.Store(true)
	performCleanup(withShutdown)
	exitProcess(0)
}

// waitForCleanUp blocks while CleanUp runs, which ends the process. Its clean up also ends the
// main loop, and if Init returned then the process would be gone before the power is off.
func waitForCleanUp() {
	if cleanUpRunning.Load() {
		time.Sleep(cleanUpLimit)
	}
}

var txBlockingVoiceLast atomic.Int64 // when <txlockout> last heard a voice, in nanoseconds

// noteTXBlockingVoice is called for each packet of a voice that <txlockout> waits for. One
// from a channel that is only listened to is not: transmitting does not go there.
func noteTXBlockingVoice() {
	txBlockingVoiceLast.Store(time.Now().UnixNano())
}

// txBlockedByVoice reports if somebody is speaking where transmitting would disturb. It has its
// own time, because ReceivingVoice is also set for, and kept by, a channel listened to.
func txBlockedByVoice() bool {
	hold := max(Config().Global.Hardware.VoiceActivityTimermsecs, 200) * time.Millisecond
	return time.Now().UnixNano()-txBlockingVoiceLast.Load() < int64(hold)
}

// TransmitStart opens the microphone to the channel, unless <txlockout> is set and somebody
// else is speaking there.
func (b *Talkkonnect) TransmitStart() {
	if IsConnected.Load() && !b.IsTransmitting.Load() && Config().Global.Software.Settings.TXLockOut && txBlockedByVoice() {
		txRefused()
		return
	}
	b.startTransmitting()
}

var txRefusedLast atomic.Int64 // when, in nanoseconds

// txRefused tells the user that somebody else is speaking. A key that is held down asks many
// times a second and gets one answer.
func txRefused() {
	now := time.Now().UnixNano()
	if now-txRefusedLast.Swap(now) < int64(2*time.Second) {
		return
	}
	log.Println("warn: TX Lockout Stopping Transmission")
	sshRemoteReplyF("Not transmitting, somebody else is speaking (txlockout).\n")
	eventSound := findEventSound("txlockout")
	if !eventSound.Enabled {
		return
	}
	if v, err := strconv.Atoi(eventSound.Volume); err == nil {
		log.Println("debug: Playing txlockout Sound")
		localMediaPlayer(eventSound.FileName, v, eventSound.Blocking, 0, 1)
	}
}

// txMu makes starting and stopping wait for each other. A stop that came while the start beep
// was playing used to find nothing to stop, and the microphone opened after it.
var txMu sync.Mutex

// startTransmitting is TransmitStart for the panic alert, which nothing holds back.
func (b *Talkkonnect) startTransmitting() {
	txMu.Lock()
	defer txMu.Unlock()
	if !(IsConnected.Load()) {
		return
	}
	if b.IsTransmitting.Load() {
		log.Println("debug: Ignoring PTT start while still transmitting or playing roger beep")
		return
	}

	internetRadioTXStarted(&b.IsTransmitting)
	interruptReplay()

	b.BackLightTimer()
	LastSpeaker.Store("")
	ClearUILastMessage()
	if Config().Global.Software.Settings.SimplexWithMute {
		err := mixerMute(Config().Global.Software.Settings.OutputDevice)
		if err != nil {
			log.Println("error: Unable to Mute ", err)
		} else {
			log.Println("info: Speaker Muted ")
		}
	}

	if IsPlayStream.Swap(false) {
		NowStreaming.Store(false)

		for _, sound := range Config().Global.Software.Sounds.Sound {
			if sound.Enabled {
				if sound.Event == "stream" {
					if s, err := strconv.ParseFloat(sound.Volume, 32); err == nil {
						b.playIntoStream(sound.File, float32(s))
					}
				}
			}
		}
	}

	if Config().Global.Hardware.TargetBoard == "rpi" {
		GPIOOutPin("transmit", "on")
		//go MyLedStripTransmitLEDOn()
		go b.txScreen()
	}

	b.IsTransmitting.Store(true)

	if playing := pstream.Load(); playing != nil && playing.State() == gumbleffmpeg.StatePlaying {
		playing.Stop()
	}

	// With no microphone there is nothing to send, so undo the transmit state
	// instead of leaving the unit stuck showing TX.
	if err := b.StartSource(); err != nil {
		log.Println("error: Cannot Start Transmitting ", err)
		b.IsTransmitting.Store(false)
		if Config().Global.Hardware.TargetBoard == "rpi" {
			GPIOOutPin("transmit", "off")
		}
		if Config().Global.Software.Settings.SimplexWithMute {
			if err := mixerUnmute(Config().Global.Software.Settings.OutputDevice); err != nil {
				log.Println("error: Unable to Unmute ", err)
			}
		}
		return
	}
	b.startTXTimeout()
}

// abandonTransmit clears the transmit state when the connection is gone. The audio has
// ended with it, so there is no stream left to stop the way TransmitStop does.
func (b *Talkkonnect) abandonTransmit() {
	stopTXTimeout()
	txLocked.Store(false)
	if !b.IsTransmitting.Load() {
		return
	}
	log.Println("info: Transmission Ended by Disconnect")
	b.IsTransmitting.Store(false)
	internetRadioTXEnded()
	if Config().Global.Hardware.TargetBoard == "rpi" {
		GPIOOutPin("transmit", "off")
	}
	if Config().Global.Software.Settings.SimplexWithMute {
		if err := mixerUnmute(Config().Global.Software.Settings.OutputDevice); err != nil {
			log.Println("error: Unable to Unmute ", err)
		}
	}
}

// TransmitStop ends the transmission, unless a panic alert holds it.
func (b *Talkkonnect) TransmitStop(withBeep bool) {
	if IsConnected.Load() && txLocked.Load() {
		log.Println("info: Still Transmitting, TX is Locked by the Panic Alert")
		sshRemoteReplyF("Still transmitting, locked by the panic alert.\n")
		return
	}
	b.stopTransmitting()
}

func (b *Talkkonnect) stopTransmitting() {
	txMu.Lock()
	defer txMu.Unlock()
	stopTXTimeout()
	if !(IsConnected.Load()) {
		b.abandonTransmit()
		return
	}

	b.BackLightTimer()

	if Config().Global.Hardware.TargetBoard == "rpi" {
		GPIOOutPin("transmit", "off")
		//MyLedStripTransmitLEDOff()
		if LCDEnabled {
			showLCD("Online/RX", "nil", "nil", "nil")
		}
		if OLEDEnabled {
			oledDisplay(false, 0, OLEDStartColumn, "Online/RX") //b.Name
		}
	}

	b.StopSource()
	b.IsTransmitting.Store(false)
	internetRadioTXEnded()

	if Config().Global.Software.Settings.SimplexWithMute {
		err := mixerUnmute(Config().Global.Software.Settings.OutputDevice)
		if err != nil {
			log.Println("error: Unable to Unmute ", err)
		} else {
			log.Println("info: Speaker UnMuted ")
		}
	}
}

func (b *Talkkonnect) ChangeChannel(ChannelName string) {
	if !(IsConnected.Load()) {
		return
	}

	b.ScanStopForChannelChange()

	b.BackLightTimer()
	channelPath := strings.Split(ChannelName, ",")
	channel := findMumbleChannel(b.Client.Load(), channelPath...)
	if channel != nil {

		b.Client.Load().Self.Move(channel)

		if Config().Global.Hardware.TargetBoard == "rpi" {
			if LCDEnabled {
				showLCD("nil", "Joined "+ChannelName, Username[AccountIndex], "nil")
			}
			if OLEDEnabled {
				oledDisplay(false, 0, OLEDStartColumn, "Joined "+ChannelName)
				oledDisplay(false, 1, OLEDStartColumn, Username[AccountIndex])
			}
		}

		log.Println("info: Joined Channel Name: ", channel.Name, " ID ", channel.ID)
	} else {
		log.Println("warn: Unable to Find Channel Name: ", ChannelName)
	}
}

func (b *Talkkonnect) ListUsers() error {
	if !(IsConnected.Load()) {
		return commandFailed("Not connected to Mumble; cannot list online users.")
	}

	var online []gumble.User
	client := b.Client.Load()
	client.Do(func() {
		for _, usr := range client.Users {
			if usr.Channel.ID == client.Self.Channel.ID {
				online = append(online, gumble.User{Name: usr.Name, Comment: usr.Comment})
			}
		}
	})
	for i, usr := range online {
		log.Printf("info: %d. User %#v is online. [%v]\n", i+1, usr.Name, usr.Comment)
		sshRemoteReplyF("%d. User %#v is online. [%v]\n", i+1, usr.Name, usr.Comment)
	}
	if len(online) == 0 {
		sshRemoteReplyF("No other users in the current channel.\n")
	}
	return nil
}

// ListChannels refreshes ChannelsList, in channel ID order.
func (b *Talkkonnect) ListChannels(verbose bool) {

	if !(IsConnected.Load()) {
		return
	}

	var list []ChannelsListStruct
	client := b.Client.Load()
	client.Do(func() {
		for _, ch := range client.Channels {
			list = append(list, ChannelsListStruct{
				chanID:     int(ch.ID),
				chanName:   ch.Name,
				chanParent: ch.Parent,
				chanUsers:  maps.Clone(ch.Users),
			})
		}
	})
	sort.Slice(list, func(i, j int) bool { return list[i].chanID < list[j].chanID })
	for i := range list {
		list[i].chanIndex = i
	}
	ChannelsList.Store(&list)

	if verbose {
		for _, ch := range list {
			log.Println("debug: ", ch)
		}
	}
}

func (b *Talkkonnect) ChannelUp() error {
	return b.channelStep("channelup", true)
}

func (b *Talkkonnect) ChannelDown() error {
	return b.channelStep("channeldown", false)
}

func (b *Talkkonnect) channelStep(action string, up bool) error {
	if !(IsConnected.Load()) {
		return commandFailed("Not connected to Mumble; channel change ignored.")
	}

	b.ScanStopForChannelChange()

	TTSEvent(action)

	channel := nextAccessableChannel(b.Client.Load(), up)
	if channel == nil {
		log.Println("alert: No Other Accessable Channel to Move to")
		return commandFailed("No other accessable channel to move to.")
	}
	log.Printf("info: Moving to Accessable Channel (ID %v Name %v)\n", channel.ID, channel.Name)
	sshRemoteReplyF("Moving to channel ID %v name %v\n", channel.ID, channel.Name)
	b.Client.Load().Self.Move(channel)
	return nil
}

// nextAccessableChannel returns the accessable channel with the next higher (up) or
// next lower ID than the current one, rolling over at the ends, or nil when there is no
// other. It looks at the channels the server has right now, since they come and go.
func nextAccessableChannel(client *gumble.Client, up bool) *gumble.Channel {
	var next, rollover *gumble.Channel
	// before reports whether a comes before b in the direction of travel
	before := func(a, b uint32) bool {
		if up {
			return a < b
		}
		return a > b
	}
	client.Do(func() {
		if client.Self == nil || client.Self.Channel == nil {
			return
		}
		current := client.Self.Channel.ID
		for id, channel := range client.Channels {
			if _, found := accessableChannel(id); !found || id == current {
				continue
			}
			if before(current, id) && (next == nil || before(id, next.ID)) {
				next = channel
			}
			if rollover == nil || before(id, rollover.ID) {
				rollover = channel
			}
		}
	})
	if next == nil {
		return rollover
	}
	return next
}

func (b *Talkkonnect) SendMessage(textmessage string, PRecursive bool) {
	if !(IsConnected.Load()) {
		return
	}
	if channel := b.currentChannel().channel; channel != nil {
		channel.Send(textmessage, PRecursive)
	}
}

func (b *Talkkonnect) AddListeningChannelID(channelid []uint32) {
	if IsConnected.Load() {
		b.rememberListening(channelid, true)
		b.Client.Load().Self.AddListeningChannel(channelid)
	}
}

func (b *Talkkonnect) RemoveListeningChannelID(channelid []uint32) {
	if IsConnected.Load() {
		b.rememberListening(channelid, false)
		b.Client.Load().Self.RemoveListeningChannel(channelid)
	}
}

func (b *Talkkonnect) SetComment(comment string) {
	if IsConnected.Load() {
		b.BackLightTimer()
		b.Client.Load().Self.SetComment(comment)
		t := time.Now()
		if Config().Global.Hardware.TargetBoard == "rpi" {
			if LCDEnabled {
				time.Sleep(500 * time.Millisecond)
				showLCD("nil", "nil", "Status at "+t.Format("15:04:05"), ownComment(b.Client.Load()))
			}
			if OLEDEnabled {
				oledDisplay(false, 1, OLEDStartColumn, "Status at "+t.Format("15:04:05"))
				oledDisplay(false, 4, OLEDStartColumn, ownComment(b.Client.Load()))
			}
		}
	}
}

func (b *Talkkonnect) BackLightTimer() {
	if Config().Global.Hardware.TargetBoard != "rpi" || (!LCDBackLightTimerEnabled && !OLEDEnabled && !LCDEnabled) {
		return
	}

	if LCDEnabled {
		GPIOOutPin("backlight", "on")
	}

	if OLEDEnabled {
		Oled.DisplayOn()
	}

	resetBackLightTime()
}

// resetBackLightTime starts the wait until the display goes dark again. A ticker panics when
// it is reset to zero, which is what a config without a timeout has.
func resetBackLightTime() {
	if LCDBackLightTimeout > 0 {
		BackLightTime.Reset(LCDBackLightTimeout * time.Second)
	}
}

func (b *Talkkonnect) pingServers() {
	currentconn := " Not Connected "
	for i := 0; i < len(Server); i++ {
		resp, err := gumble.Ping(Server[i], time.Second*1, time.Second*5)

		if b.Address == Server[i] {
			currentconn = " ** Connected ** "
		} else {
			currentconn = ""
		}

		log.Println("info: Server # ", i+1, "["+Name[i]+"]"+currentconn)
		sshRemoteReplyF("Server #%d [%s]%s\n", i+1, Name[i], currentconn)

		if err != nil {
			log.Printf("error: Ping Error %q\n", err)
			sshRemoteReplyF("Ping error: %v\n", err)
			continue
		}

		major, minor, patch := resp.Version.SemanticVersion()

		log.Println("info: Server Address:         ", resp.Address)
		log.Println("info: Server Ping:            ", resp.Ping)
		log.Println("info: Server Version:         ", major, ".", minor, ".", patch)
		log.Println("info: Server Users:           ", resp.ConnectedUsers, "/", resp.MaximumUsers)
		log.Println("info: Server Maximum Bitrate: ", resp.MaximumBitrate)
		sshRemoteReplyF("  Address: %v\n", resp.Address)
		sshRemoteReplyF("  Ping:    %v\n", resp.Ping)
		sshRemoteReplyF("  Version: %v.%v.%v\n", major, minor, patch)
		sshRemoteReplyF("  Users:   %v / %v\n", resp.ConnectedUsers, resp.MaximumUsers)
		sshRemoteReplyF("  Max BR:  %v\n", resp.MaximumBitrate)
	}
}

func (b *Talkkonnect) repeatTx() {
	if Config().Global.Software.Settings.RepeatTXTimes == 0 || Config().Global.Software.Settings.RepeatTXDelay == 0 {
		return
	}
	for i := 0; i < Config().Global.Software.Settings.RepeatTXTimes; i++ {
		b.TransmitStart()
		time.Sleep(Config().Global.Software.Settings.RepeatTXDelay * time.Second)
		b.TransmitStop(true)
		time.Sleep(Config().Global.Software.Settings.RepeatTXDelay * time.Second)
		if i > 0 {
			log.Println("info: TX Cycle ", i)
			if isrepeattx.Load() {
				log.Println("info: Repeat Tx Loop Text Forcefully Stopped")
			}
		}

		if isrepeattx.Load() {
			break
		}
	}
}

// remoteAPIWhisperTargetID is the voice target slot ad-hoc whisper requests use.
// Valid Mumble target IDs are 1..30 and talkkonnect.xml normally configures the
// low ones under <voicetargets>, so the top slot is reserved for a whisper aimed
// at a user picked at run time — a dashboard click, say — which carries no
// configured ID of its own and must not overwrite a configured target.
const remoteAPIWhisperTargetID uint32 = 30

// cmdJoinChannel joins a channel by name instead of stepping through the tree
// with channelup / channeldown.
func (b *Talkkonnect) cmdJoinChannel(channelName string) error {
	channelName = strings.TrimSpace(channelName)
	log.Printf("debug: Join Channel %v Requested\n", channelName)

	if !IsConnected.Load() || b.Client.Load() == nil {
		return commandFailed("Not connected to Mumble; cannot join a channel.")
	}
	if channelName == "" {
		return commandFailed("Join channel requires a channel name.")
	}
	// ChangeChannel only logs a warning when the name is unknown, so look it up
	// first to give the caller a real answer.
	if findMumbleChannel(b.Client.Load(), strings.Split(channelName, ",")...) == nil {
		log.Println("warn: Unable to Find Channel Name: ", channelName)
		return commandFailed("Channel %s not found on this server.", channelName)
	}

	b.ChangeChannel(channelName)
	sshRemoteReplyF("Joining channel %s.\n", channelName)
	return nil
}

// cmdWhisperUser points transmitted audio at one online user. Unlike
// voicetargetset, which replays a target configured in talkkonnect.xml, the user
// is named by the caller, so a dashboard can whisper to whoever it likes.
func (b *Talkkonnect) cmdWhisperUser(userName string) error {
	userName = strings.TrimSpace(userName)
	log.Printf("debug: Whisper To User %v Requested\n", userName)

	if !IsConnected.Load() || b.Client.Load() == nil {
		return commandFailed("Not connected to Mumble; cannot set a whisper target.")
	}
	if userName == "" {
		return commandFailed("Whisper requires a user name.")
	}
	if findMumbleUser(b.Client.Load(), userName) == nil {
		return commandFailed("User %s is not online; whisper target unchanged.", userName)
	}

	b.applyVoiceTarget(remoteAPIWhisperTargetID, []string{userName}, nil)
	sshRemoteReplyF("Whispering to %s.\n", userName)
	return nil
}

// cmdWhisperClear drops the whisper target so transmitted audio goes back to the
// joined channel.
func (b *Talkkonnect) cmdWhisperClear() error {
	log.Println("debug: Clear Whisper Target Requested")

	if !IsConnected.Load() || b.Client.Load() == nil {
		return commandFailed("Not connected to Mumble; no whisper target to clear.")
	}

	b.clearVoiceTarget("Whisper Target Cleared, Broadcasting To Channel")
	return nil
}

// cmdSetRXVolume sets the speaker volume to an absolute percentage, which is what
// a dragged slider needs; volumerxup / volumerxdown only step by the configured
// amount. No TTS announcement here on purpose — a drag lands many values in a row
// and every one of them would queue up a spoken message.
func (b *Talkkonnect) cmdSetRXVolume(value int) error {
	log.Printf("debug: Set RX Volume To %v%% Requested\n", value)

	if value < 0 || value > 100 {
		log.Println("error: RX Volume Out Of Range ", value)
		return commandFailed("Volume %d%% is out of range, expected 0 to 100.", value)
	}

	if err := mixerSetVolume(value, Config().Global.Software.Settings.OutputVolControlDevice); err != nil {
		log.Println("error: Set RX Volume Failed! ", err)
		return commandFailed("Unable to set volume: %v", err)
	}

	current, err := volume.GetVolume(Config().Global.Software.Settings.OutputVolControlDevice)
	if err != nil {
		current = value
	}
	log.Println("info: RX Volume Now At ", current, "%")
	sshRemoteReplyF("Volume now at %d%%\n", current)

	if Config().Global.Hardware.TargetBoard == "rpi" {
		if LCDEnabled {
			showLCD("nil", "nil", "nil", "Volume "+strconv.Itoa(current))
		}
		if OLEDEnabled {
			oledDisplay(false, 6, OLEDStartColumn, "Volume "+strconv.Itoa(current))
		}
		b.sevenSegment("localvolume", strconv.Itoa(current))
	}
	return nil
}

func (b *Talkkonnect) listeningToChannels(command string) {
	if !(IsConnected.Load()) {
		return
	}

	ListeningChannelNames := []string{}
	ListeningChannelIDs := []uint32{}

	accountIndex := configAccountIndex()
	if accountIndex < 0 {
		return
	}
	for _, ChannelNames := range Config().Accounts.Account[accountIndex].Listentochannels.ChannelNames {
		channel := findMumbleChannel(b.Client.Load(), ChannelNames)
		if channel == nil {
			log.Printf("warn: Channel %v to Listen to Not Found on This Server\n", ChannelNames)
		} else {
			ListeningChannelNames = append(ListeningChannelNames, channel.Name)
			ListeningChannelIDs = append(ListeningChannelIDs, channel.ID)
		}
	}

	if command == "start" {
		log.Printf("debug: Adding Channels %v With IDs %v For Listening\n", ListeningChannelNames, ListeningChannelIDs)
		b.AddListeningChannelID(ListeningChannelIDs)
		return
	}

	if command == "stop" {
		log.Printf("debug: Removing Channels %v With IDs %v For Listening\n", ListeningChannelNames, ListeningChannelIDs)
		b.RemoveListeningChannelID(ListeningChannelIDs)
	}
}

func (b *Talkkonnect) cmdListeningStart() {
	if !(IsConnected.Load()) {
		return
	}
	b.listeningToChannels("start")
}

func (b *Talkkonnect) cmdListeningStop() {
	if !(IsConnected.Load()) {
		return
	}
	b.listeningToChannels("stop")
}
