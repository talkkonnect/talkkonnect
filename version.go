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

const (
	talkkonnectVersion  string = "4.24.27"
	talkkonnectReleased string = "02 JAN 2027"
)

/* Release Notes

version 4.24.27
the audio levels of /uistatus are the peak of the last 300 ms and are no longer reset by reading them, so that a screen
and the web monitor can show the level at the same time. Before, both showed too little while transmitting

version 4.24.26
added setuservolume to the http api and the cli, how loud each user is played here, 0 to 200 percent. It is kept by name
in uservolumes.json next to talkkonnect.xml, also after a restart

version 4.24.25
added setradiovolume to the http api, which sets the internet radio volume to a percentage. /uistatus shows the range

version 4.24.24
txlockout holds back transmitting only while somebody speaks in the joined channel, not in one that is listened to

version 4.24.23
added setlisteningvolume to the http api and the cli and <listeningvolume> to the config, channels that are listened to
can be less loud than the joined one
/uistatus shows who is heard, in which channel and how loud, also when <rxalc> is off, and which channels are talking
all who talk at the same time are shown as speaking, before only one

version 4.24.22
added listenchannel and unlistenchannel to the http api and the cli, to hear another channel without joining it.
They need Mumble server 1.4 or newer. /uistatus shows for each channel if it is listened to and if the server allows it
listening to channels, also those of the config, goes on after the connection was lost and came back

version 4.24.21
the http api answers 409 with the reason when a command could not do what was asked, for example when not connected or
when a channel is not found, before it was 200 OK. The cli says that the command failed
joinchannel can join the root channel, by its own name
radiovolup and radiovoldown answer with the volume over the http api

version 4.24.20
added radio volume to the cli, with up, down or a percentage, for the internet radio

version 4.24.19
added the radio command to the cli for the internet radio: radio list, next, prev, on and off, and radio with the number
or a part of the name of a station plays it

version 4.24.18
a usb keyboard that is unplugged or missing at the start works again when it is plugged in, before only after a restart
unplugging a keyboard while its ptt key is held stops transmitting
soundinterfacepttkey stops transmitting on release on keyboards that repeat a held key, it stayed on
pttkey transmits when it is pressed and not after the repeat delay, which cut off the first word, and also on devices
that do not repeat a held key
pressing another key while holding ptt no longer loses the release of ptt, nor does a slow command delay it
keys such as mute also work when they are held a little longer, before nothing happened
a short press of radiovolup and radiovoldown works, before only holding them
added grab="true" to <usbkeyboard>, which keeps the keys from the console and the desktop
keys can have codes up to 767, before 255, and the actions currentrxvolume, currenttxvolume and repeatertoneplay
the config check warns when two commands use the same key

version 4.24.17
thai and other letters can be typed in the cli, before only english ones
the line in the cli can be edited as in a shell, with arrows, home, end and ctrl-a e u k w, and ctrl-r searches older lines
older lines are still there after a restart, in .talkkonnect_history in the home directory, without passwords
tab completes user and channel names, vox and replay, and lists the choices when there are several
added cfg get, cfg diff, cfg list with a text to look for, help for one command, and log pause, only and on, which hold
the log back on the console while reading
the panic simulation (p) and shutting down (...) ask first in the cli, p yes and ... yes do not
joinchannel and setrxvolume work when typed in the cli, their value was lost
the log file no longer contains the control characters that draw the prompt

version 4.24.16
cfg save changes only the values that were changed with cfg set and keeps the comments, the file permissions and a .bak
of the previous file. It used to write the whole config anew, readable for every user of the system, and with it what
the startup checks or commands such as mc on had switched
cfg list no longer shows passwords and tokens
the repeat tx loop test is key k in the cli, q always closed the cli
tab completes cfg set from the start and lists the possible words when there are several
the size of one remote ssh console no longer changes that of another
added -version, and -cpuprofile and -memprofile write complete profiles when talkkonnect ends

version 4.24.15
the internet radio can be switched off while it waits to try a failing station again, the toggle started another try
spoken text and multimedia announcements on the local speaker pause or duck the internet radio, it resumes after them
the internet radio shows as playing when there is sound, and as idle while it is still connecting
a silent station is tried again whatever its kind, before this was only noticed with http and https

version 4.24.14
the internet radio comes back on the station it was switched off at, it went back to the first one
a config reload applies a new address or volume to the playing station, and keeps the station when the list is reordered
the internet radio volume is shown in percent of full volume, mastervolume until it is changed and 200 at most. It
showed 25 for the normal volume. Every step of volume up and down now changes something
the gpio buttons of the internet radio also work while the mumble server is not connected
long station names are shortened by letters, not in the middle of one
npr news replaces wgn in the built-in stations, which no longer had a stream

version 4.24.13
the internet radio no longer comes back during a long transmission, autoresumedelay counts from the end of it
a radio station that sends nothing for 15 seconds is connected again, it stayed silent while the radio seemed to play
the wait before connecting to a failing radio station again doubles each time, up to 5 minutes
youtube playback is tried again when ffmpeg fails, it got stuck
the next radio station starts when the last one has released the sound device, which could be busy
users in ignoreuser no longer interrupt the internet radio

version 4.24.12
a text message is cleared from the lcd and oled when transmitting or receiving starts, the lcd shows the channel again

version 4.24.11
only users who really enter or leave the channel are announced, no longer those of other channels or talkkonnect itself
join and leave sounds play once and one after the other, and several users who come or go together are announced together
the tts sound leftjoinedchannel plays its own file
messages and names keep their spaces, capitals, punctuation and thai letters when spoken and on the screens. The lcd
and oled show ? for letters they do not have, such as thai
long messages no longer lose a character on the oled
the oled is written in the background, it held up the received voice
a permission denied answer that does not name a channel no longer ends talkkonnect
the log shows who kicked or banned a user or talkkonnect, and the reason

version 4.24.10
passwords and mumble access tokens are no longer written to the log, also not those inside the addresses of the mqtt
broker, the provisioning server, radio stations and quansheng. Logs written by older versions still contain them
after a lost connection to the mqtt broker talkkonnect tries again at most 30 seconds apart, it was up to 10 minutes
connecting to a mumble server no longer needs an answer to a udp ping, which a firewall may block
the web server closes the connections of clients that stall
turning the rotary encoder while pressing its button no longer uses the wrong function
the button of the rotary encoder also works when the first function in the config is disabled

version 4.24.09
/uistatus asks the mixer for volume and mute at most once a second for all dashboards together, instead of starting
two programs for each request. What talkkonnect changes itself shows at once
the lcd stays open and only the rows that change are written, it is no longer reset for every update
a parallel lcd no longer uses a little more memory with every update
an i2c lcd that is dark no longer lights up for a moment at every backlight timeout
the oled skips rows that already show the text, and goes dark on units without an lcd that have the lcd type i2c
both displays are still written again after a minute, when there is something to show, to repair a disturbed display

version 4.24.08
push-to-talk and the other gpio buttons react after about 15 ms instead of up to 150 ms, which cut off the first word
the rotary encoder is no longer read every 2 ms all the time, and contact bounce no longer counts as a step
boards that cannot report changes of a gpio pin still work, their buttons are checked every 40 ms

version 4.24.07
talkkonnect no longer ends when the mqtt broker cannot be reached at startup, it runs without it and keeps trying
talkkonnect no longer ends when the mumble server is down for longer than five attempts. It tries again for as long
as it takes, at most 30 seconds apart. Only a login that is refused five times in a row, for example for a wrong
password, still ends it
stopping talkkonnect while the connection is lost is no longer reported as a failure
a blocking "message" sound no longer stops all received audio while it plays
a remote ssh console that does not read its output no longer holds up the log and with it all of talkkonnect
the version check on github gives up after 10 seconds and no longer leaves the file githubversion.txt behind

version 4.24.06
reduced the network traffic while transmitting, from about 418 to 91 kbit/s on a server that allows 558 kbit/s
each voice packet is sent in one write instead of three
voice packets are 20 ms long like those of the Mumble client, not 10 ms, which halves their number
added <voicebitratekbps> (8 to 256, 64 if not given), the most that is used to send voice, sounds and streams.
Before it was all that the server allowed. Raise it if streamed music sounds worse than before, 16 to 24 is
enough for speech on a slow or metered link
fixed a crash when transmitting on a server that allows about 35 kbit/s or less
the bitrate in use is logged when connected, with a warning when the server allows too little for voice

version 4.24.05
fixed the race condition of the live config reload. The settings were overwritten while the rest of talkkonnect
was reading them, now the new ones are checked first and put in use in one step. The same goes for the other
changes while talkkonnect is running: cfg set, vox, multicast, voice targets and gpio pins
two reloads at the same time now wait for each other
fixed a crash when a reload removed the multimedia profile of an announcement that was waiting to be played
fixed the GPIO of the beacon staying on when it was switched off by a reload while the beacon was playing

version 4.24.04
fixed the race conditions on the state that several parts of talkkonnect use at the same time: connected,
transmitting, streaming, receiving, the last speaker, the channel list, the voice target and mqtt
fixed a possible crash when the connection was lost while transmitting
fixed LCD updates that came at the same moment overwriting each other
a GPS position is only used when it has been read completely
several users who start to speak at once can no longer restart a stream they have just cancelled
next and previous server leave the account in use as it is until talkkonnect restarts

version 4.24.03
fixed a memory leak for every user who spoke and then left, which could end in no received audio on a busy server
fixed the same leak after a lost connection and after recording or multicast was switched off
the last words of a user who disconnects are still played
fixed the shutdown button ending talkkonnect without powering off. The disks are now synchronized before the
power goes off, and a failure to power off is logged

version 4.24.02
fixed the unit staying offline until it was restarted when the server closed the connection during login.
Connecting now fails, gives up after 30 seconds without an answer, and is tried again
fixed the microphone staying open when transmitting was stopped while the start beep was still playing
fixed ptt during a reconnect blocking every later transmission, it is now refused until the audio is open
fixed a crash on a malformed voice packet with a negative length
fixed the connection freezing when the server reported a user in a channel that is not known
the connection to the server is now closed as soon as reading from it fails

version 4.24.01
added instant replay (new <replay> section of the XML config). The calls received last are kept in memory,
never on disk, and can be heard again on the speaker: replaylast plays the last call, and the one before it
when asked again while it plays, replaymissed plays the calls that came while the speaker was muted and
replaystop stops. Available over httpapi, mqtt, the keyboard, push buttons on GPIO inputs (replaylast and
replaymissed) and the replay CLI command (replay last|missed|stop|list), and reported in the /uistatus
replay object. A live call or transmitting ends the replay. Off unless enabled.

version 4.23.01
added <txtimeoutsecs>, a time limit for every live transmission, so that a stuck PTT button cannot block
the channel. It covers PTT, keyboard, web, MQTT, VOX, radio and txonstart. A button or key has to be
released before it transmits again. 0 or missing is no limit. Panic alerts keep their own limit.
added the txtimeout event sound
fixed live reload not applying changes to <txaudio>

version 4.22.01
added vox functionality to talkkonnect
added noise suppression and automatic gain for the microphone (new <txaudio> section of the XML config)

changes after version 4.21.01, part of version 4.22.01 and later
(made with Claude AI, see the git log for the details of each one)

Crashes and hangs
fixed crash when a channel is deleted on the server
fixed crash on channel up after a channel was added on the server
fixed crash when users or channels are listed while the server changes them
fixed crash on connect when no voice targets are configured
fixed crash on console commands used while not connected
fixed crash on mqtt commands without a handler (mute-toggle, ttsannouncement) and on "relay 1 on"
fixed crash on publishing to mqtt while mqtt is off
fixed hang when a transmission is stopped right after it started

Channels and accounts
fixed channel up/down being stuck on sub-channels
fixed channel up/down, scanning and /uistatus ignoring the channels from before connecting
fixed flooding the server with permission queries for as long as talkkonnect was connected
fixed listentochannels and the console using the wrong account when a non-default account is listed first
fixed the old server still being used after autoprovisioning
fixed crash on a wrong nextserverindex or -serverindex, the first account is used instead

Voice targets
fixed only the last user or channel of a voice target hearing anything
voice targets now follow users who connect later or again
channels of a voice target can be given by path such as Root/Ops/North
voice target ids are limited to 30, because 31 is the echo test of the server

Transmitting, panic and recording
fixed transmit being stuck on after a disconnect
<txlockout> now works for every source (keyboard, web, mqtt, quansheng), not only the gpio PTT button
a panic alert transmits even when <txlockout> would refuse it
the panic alarm, TX lock, email and recording no longer depend on the GPS position
the TX lock of a panic alert holds until its time is over or the connection is lost
fixed the first press of the TX toggle stopping instead of starting
removed <eavesdrop>, which never did anything (a config that has it still loads)
recording continues in a new file after a write error such as a full disk
only warn about dropped receive audio buffers at 15 or more drops in 5 seconds

GPIO, MQTT, GPS and Traccar
fixed MCP23017 setup: device addresses 32 to 39, chip ids with gaps, fewer than 16 pins
a MCP23017 that does not answer no longer stops the setup of all buttons
fixed the mqtt relay command, and outputs that stayed on when switched off or after a pulse
the listening, tracking, mqtt0, mqtt1 and internetradio button names are accepted in the config
the GPS receiver is tried again when it was missing, and positions are returned with a minimum read size of 1
added <trackintervalsecs> to send the position to Traccar at an interval (off unless set)
the tracking button now pauses and resumes sending the position at that interval
Traccar serverurl and serverip are read as attributes as documented

Configuration
/config now asks for the login set in the new <configeditor> element. Without a password there
the page only answers requests from the device itself
the web editor and autoprovisioning no longer save a config that talkkonnect cannot start with,
and keep the previous file as .bak
fixed key changes having no effect after a config reload, and Ctrl-B ending talkkonnect on a mistake in the file
the enabled attribute of <tokens> is honoured
fixed the backlight timer needing both an LCD and an OLED
<ttsmessages> predelay and postdelay are seconds (0-60) and honour enabled
fixed error pages being saved and played as speech
the second announcement source is disabled in the v4 sample configs

Internet radio and Quansheng
fixed a second internet radio player starting, or one that could not be stopped, after changing station or volume
added Quansheng UV-K5 radio gateway via qdock (new <quansheng> section under <hardware>)

Install, update and build
tk-build-v1.sh stops at the step that fails, checks memory and disk space, and keeps the config and certificates
tkbuild.sh and tkbuild-orangepi-32bit.sh now run tk-build-v1.sh
update-talkkonnect.sh no longer loses the certificate, and puts the previous program back if the new one does not run
tk-post-install.sh writes only the mumble account, no longer every login in the config
added a script to cross compile for the raspberry pi on a debian pc
updated Go to 1.27.5 and the golang.org/x packages for security fixes
fixed go test ./... not running at all

version 4.21.01
added acl on receive for normalizing received audio

version 4.20.01
added support for keyboard control of memory channels

version 4.19.02
fix dying on no capture device

version 4.19.01
added api for multicast toggle from web ui

version 4.18.01
added RTP multicast output (new <multicast> section of the XML config). Audio received from mumble is
re-transmitted to a multicast group as 8 kHz mono G.711/L16 RTP, 20 ms per packet, which is what hardware
IP PA speakers (CyberData, Algo, Barix) and SIP desk phones (Yealink) decode. This is the same wire format
gochimesd sends, so one receiver configuration serves both. Several talkers at once are mixed into a single
RTP stream; nothing is sent while the channel is quiet. Which talkers are carried is set with the
<include>/<exclude> user lists (exclude wins, empty include means everyone) and <allchannels>, which decides
whether audio heard through listentochannels is carried too. A <multimedia> profile with
<multicast>true</multicast> also pages the group. Controlled at run time with the mc CLI command
(mc status|on|off|toggle) and the multicaston / multicastoff / multicasttoggle actions over httpapi and
mqtt, and reported in the /uistatus multicast object.
fixed voicetargetset 0 not clearing the active voice target

version 4.17.01
fixed multimedia announcement playback
added voice target commands to command line

version 4.16.02
fullstack web ui support by by api

version 4.16.01
Added Support for External Web UI

version 4.15.01
Removed redundant recording menus, added scan function and xml configs for scanning channels.

version 4.14.01
Implemented the Scan Channels function (menu key <r>, Ctrl-S, httpapi/mqtt action scanchannels).
talkkonnect now walks the accessable channels, dwells on each one and holds on any channel with
voice traffic until the traffic stops plus a hang time. Tunable with the new <channelscan> section
of the XML config (dwelltimemsecs, hangtimemsecs, returntostartchannel, skipchannels).

version 4.13.01
Added VU Meter in API

version 4.12.02
Fixed the recording programs bugs

version 4.12.01
Added mariadb support for recording meta data for web recording player

Added the date time stamp to each recording entry
version 4.11.02
Added the date time stamp to each recording entry

version 4.11.01
Added the username for the index of each recorded message in the mrec file 

version 4.11.01
Removed autdio recording to audio files instead recording raw opus packets to custom file
for effeciency.

version 4.10.06
Fixed the implementation of media player via mqtt and http for remote annoucements

version 4.10.05
Added Configurability for Output Sound Card and Input Sound Card Configurability in XML
previously talkkonnect could only use Default sound card.

With loglevel=debug, talkkonnect logs available OpenAL devices at startup via LogOpenALDevices().
You should see something like:
info: OpenAL capture devices: [ALSA Default]
info: OpenAL playback devices: [ALSA Default]

version 4.10.04
- No Update

version 4.10.03
Make the uistatus listener configurable for ip/port and enabled/disabled

version 4.10.02
Support colorized channel list to show permissions

version 4.10.01
Support text to speech thai language on receive

version 4.09.01
Support Received Server/User Messages to Framebuffer Screen

version 4.08.01
Updated Opus Codec to Version 1.6 For arm and x86

version 4.07.03
Fixed Rogerbeep dead air between key release and playing beep by using same stream

version 4.07.02
Fixed Bug for USB Remote Keyboard Volumerxup and volumerxdown

version 4.07.01
Added support for multiple USB HID Devices for Remote Control

version 4.06.05
Added server name to the display API

version 4.06.04
Added talkkonnect version to the display API

version 4.06.03
Fixed intermittent garbled roger beep on receive: block re-PTT during roger beep, log RX buffer drops, zero-pad final audio frame at stream end.

version 4.06.02
Fixed Status for Speaking and Muted to for Graphical Screen Status

version 4.06.01
Fixed Bug when user leaves channel all audio is gone on receive (bug was still there hopefully fixed now!)

version 4.05.01
Talkkonnect Supports Graphical UI Display Via API

version 4.04.06
Fixed  so that the ssh terminal also shows colorized logs.

version 4.04.05
Fixed Stream.go for processing rogerbeeps properly. finally they sound good!

version 4.04.04
Fixed Bug when user leaves channel all audio is gone on receive (bug was still there hopefully fixed now!)

version 4.04.03
Fixed Bug when user leaves channel all audio is gone on receive (bug was not fixed in 4.04.02

version 4.04.02
Fixed Bug when user leaves channel all audio is gone on receive

version 4.04.01
Removed Mutex for GPIO implemented a lock free archecture for GPIO using Channels.

version 4.03.01
Modified HTTP API and SSH to have ACL list for added security allowing only certain IP to access HTTP API and SSH remote console
Removed the COLOG external dependency and bought the code into talkkonnect

version 4.02.01
fixed bottom line cli interface behaviour and logging behaviour

version 4.02.00
Improve radio-streamer to play in background when no one is talking support for url and youtubemusic

version 4.01.00
using go tools to prevent memory leaks and gorouting leaks
gracefully handle panics

version 4.00.01
removed termbox go as the tui library
changed the gpio library to use the new gpiocdev library for supporting new raspberr pi os and new raspberry pi models
talkkonnect now supports bottom-terminal interactive CLI
ssh remote control via screen is now supported


version 3.00.01
talkkonnect now supports daemon mode no need to rely on screen anymore
talkkonnect has an online configuration editor available at port 8080/config

version 2.44.01
fixed talkkonnect to be able to join sub channels from xml config
version 2.42.03
released with new talkkonnect-current-sample.xml
fixed httpapi error message as reported by zoran
Version 2.43.02
fixed voice target clear in clientcommands that was mistakenly commented out causing
users not to be able to clear voicetargets once set
Version 2.43.01
added gpio offset setting for new raspberry pi os support
revamped repeater tone functionality

Version 2.42.01
fixed data structure for repeater tone reading values from xml to talkkonnect config structure bug

Version 2.41.01
cleaned the logic for LED of participants

Version 2.40.02
fixed checking of gpio to allow gpio pins 1 & 2 so it can work with mcp23107 expander
bug report by Monorajan


Version 2.40.01
Stop talkkonnect from crashing on unaccessable channels. If the server doesnt send talkkonnect the
channel permissions on connection then the user will not be able to change channels from the channel
he initially connected


Version 2.39.02
Added currenttxvolume query to all modes of communication including ttykeyboard, usbkeyboard, httpapi, mqtt

Version 2.39.01
Mic Volume Remote Control Available via Keyboard, HTTPAPI and MQTT Feature requested by Kekstar
to use it



via keyboard to map volumetxup to key 1 and volumetxdown to key 2 under the <keyboard> section of talkkonnect.xml

       <command action="volumetxup" paramname="" paramvalue="" enabled="true">
          <ttykeyboard scanid="49" keylabel="1" enabled="true"/>
          <usbkeyboard scanid="49" keylabel="1" enabled="true"/>
        </command>
        <command action="volumetxdown" paramname="" paramvalue="" enabled="true">
          <ttykeyboard scanid="50" keylabel="2" enabled="true"/>
          <usbkeyboard scanid="50" keylabel="2" enabled="true"/>
        </command>

control via httpapi <remotecontrol> section for talkkonnect
        <http listenport="8080" enabled="true">
          <command action="displaymenu" funcparamname="" message="Display Menu" enabled="true"/>
          <command action="channelup" funcparamname="" message="Channel Up" enabled="true"/>
          <command action="channeldown" funcparamname="" message="Channel Down" enabled="true"/>
          <command action="mute-toggle" funcparamname="toggle" message="Mute-Toggle" enabled="true"/>
          <command action="mute" funcparamname="mute" message="Mute" enabled="true"/>
          <command action="unmute" funcparamname="unmute" message="Unute" enabled="true"/>
          <command action="currentrxvolume" funcparamname="" message="Current Volume" enabled="true"/>
          <command action="volumerxup" funcparamname="" message="Volume Up" enabled="true"/>
          <command action="volumerxdown" funcparamname="" message="Volume Down" enabled="true"/>
          <command action="currenttxvolume" funcparamname="" message="Current Volume" enabled="true"/>
          <command action="volumetxup" funcparamname="" message="Volume Up" enabled="true"/>
          <command action="volumetxdown" funcparamname="" message="Volume Down" enabled="true"/>
          <command action="listserverchannels" funcparamname="" message="List Channels" enabled="true"/>
          <command action="starttransmitting" funcparamname="" message="Start Transmitting" enabled="true"/>
          <command action="stoptransmitting" funcparamname="" message="Stop Transmitting" enabled="true"/>
          <command action="listonlineusers" funcparamname="" message="List Users" enabled="true"/>
          <command action="playback" funcparamname="" message="Playback" enabled="true"/>
          <command action="gpsposition" funcparamname="" message="GPS Position" enabled="true"/>
          <command action="sendemail" funcparamname="" message="Send Email" enabled="true"/>
          <command action="previousserver" funcparamname="" message="Previous Server" enabled="true"/>
          <command action="connnextserver" funcparamname="" message="Next Server" enabled="true"/>
          <command action="clearscreen" funcparamname="" message="Clear Screen" enabled="true"/>
          <command action="pingservers" funcparamname="" message="Ping Servers" enabled="true"/>
          <command action="panicsimulation" funcparamname="" message="Panic Simulation" enabled="true"/>
          <command action="repeattxloop" funcparamname="" message="Repeat TX Loop" enabled="true"/>
          <command action="scanchannels" funcparamname="" message="Scan Channels" enabled="true"/>
          <command action="thanks" funcparamname="" message="Thanks" enabled="true"/>
          <command action="showuptime" funcparamname="" message="Show UpTime" enabled="true"/>
          <command action="showversion" funcparamname="" message="Show Version" enabled="true"/>
          <command action="dumpxmlconfig" funcparamname="" message="Dump XML Config" enabled="true"/>
          <command action="ttsannouncement" funcparamname="value" message="TTS Announcement" enabled="true"/>
          <command action="voicetargetset" funcparamname="value" message="Set Voice Target" enabled="true"/>
          <command action="listapi" funcparamname="" message="List API" enabled="true"/>
        </http>

then use browser to call for example http://aaa.bbb.ccc.ddd:8080/?command=volumetxup or http://aaa.bbb.ccc.ddd:8080/?command=volumetxdown fir example


control via mqtt by <mqtt> in the command sections add

          <commands>
            <command action="displaymenu" message="Display Menu" enabled="true"/>
            <command action="channelup" message="Channel Up" enabled="true"/>
            <command action="channeldown" message="Channel Down" enabled="true"/>
            <command action="muteunmute" message="Mute-Toggle" enabled="true"/>
            <command action="currentrxvolume" message="Current Volume" enabled="true"/>
            <command action="volumerxup" message="Volume Up" enabled="true"/>
            <command action="volumerxdown" message="Volume Down" enabled="true"/>
            <command action="currenttxvolume" message="Current Volume" enabled="true"/>
            <command action="volumetxup" message="Volume Up" enabled="true"/>
            <command action="volumetxdown" message="Volume Down" enabled="true"/>
            <command action="listserverchannels" message="List Channels" enabled="true"/>
            <command action="starttransmitting" message="Start Transmitting" enabled="true"/>
            <command action="stoptransmitting" message="Stop Transmitting" enabled="true"/>
            <command action="listonlineusers" message="List Users" enabled="true"/>
            <command action="playback" message="Playback" enabled="true"/>
            <command action="gpsposition" message="GPS Position" enabled="true"/>
            <command action="sendemail" message="Send Email" enabled="true"/>
            <command action="previousserver" message="Previous Server" enabled="true"/>
            <command action="connnextserver" message="Next Server" enabled="true"/>
            <command action="clearscreen" message="Clear Screen" enabled="true"/>
            <command action="pingservers" message="Ping Servers" enabled="true"/>
            <command action="panicsimulation" message="Panic Simulation" enabled="true"/>
            <command action="repeattxloop" message="Repeat TX Loop" enabled="true"/>
            <command action="scanchannels" message="Scan Channels" enabled="true"/>
            <command action="thanks" message="Thanks" enabled="true"/>
            <command action="showuptime" message="Show UpTime" enabled="true"/>
            <command action="dumpxmlconfig" message="Dump XML Config" enabled="true"/>
            <command action="ttsannouncement" message="TTS Announcement" enabled="true"/>
            <command action="voicetargetset" message="Set Voice Target" enabled="true"/>
            <command action="attention" message="Attention LED" enabled="true"/>
            <command action="relay" message="RelayControl" enabled="true"/>
          </commands>
*/
