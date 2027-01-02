/*
 * talkkonnect headless mumble client/gateway with lcd screen and channel control
 * Copyright (C) 2018-2019, Suvir Kumar <suvir@talkkonnect.com>
 *
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at http://mozilla.org/MPL/2.0/.
 */

package talkkonnect

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

var uiStatusServRunning atomic.Bool

// applyUIStatusConfigDefaults fills uistatus settings after XML load.
// When <uistatus> is absent, mirror the HTTP API enabled flag for backward compatibility.
func applyUIStatusConfigDefaults(config *ConfigStruct, xmlBytes []byte) {
	u := &config.Global.Software.RemoteControl.UIStatus
	if !strings.Contains(string(xmlBytes), "<uistatus") {
		u.Enabled = config.Global.Software.RemoteControl.HTTP.Enabled
	}
	if strings.TrimSpace(u.ListenIP) == "" {
		u.ListenIP = "127.0.0.1"
	}
	if strings.TrimSpace(u.ListenPort) == "" {
		u.ListenPort = config.Global.Software.RemoteControl.HTTP.ListenPort
	}
	if strings.TrimSpace(u.ListenPort) == "" {
		u.ListenPort = "8080"
	}
	if strings.TrimSpace(u.URL) == "" {
		u.URL = "/uistatus"
	} else if !strings.HasPrefix(u.URL, "/") {
		u.URL = "/" + u.URL
	}
}

func uiStatusSettings() (enabled bool, listenIP, listenPort, path string) {
	u := Config().Global.Software.RemoteControl.UIStatus
	return u.Enabled,
		strings.TrimSpace(u.ListenIP),
		strings.TrimSpace(u.ListenPort),
		strings.TrimSpace(u.URL)
}

func uiStatusListenAddr(listenIP, listenPort string) string {
	if listenIP == "" || listenIP == "0.0.0.0" {
		return ":" + listenPort
	}
	return listenIP + ":" + listenPort
}

// UIChannelUser is one user in the current Mumble channel.
type UIChannelUser struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Self   bool   `json:"self"`
	Volume int    `json:"volume"` // how loud they are played, 0-200
}

// UIChannelNode is one row in the server channel tree for framebuffer clients.
type UIChannelNode struct {
	Name       string `json:"name"`
	Depth      int    `json:"depth"`
	UserCount  int    `json:"userCount"`
	Active     bool   `json:"active"`
	Accessible bool   `json:"accessible"`
	Listening  bool   `json:"listening"`  // heard without being in it
	Listenable bool   `json:"listenable"` // the server allows that
	Talking    bool   `json:"talking"`    // somebody in it is heard now
}

// UILastMessage is the most recent Mumble text message for framebuffer clients.
type UILastMessage struct {
	Sender string `json:"sender,omitempty"`
	Text   string `json:"text,omitempty"`
}

var (
	lastUIMessageSender string
	lastUIMessageText   string
)

// RecordUILastMessage stores the latest received Mumble text message for /uistatus.
func RecordUILastMessage(sender, text string) {
	lastUIMessageSender = strings.TrimSpace(sender)
	lastUIMessageText = strings.TrimSpace(text)
}

// ClearUILastMessage removes the stored Mumble text message from /uistatus.
func ClearUILastMessage() {
	lastUIMessageSender = ""
	lastUIMessageText = ""
}

func lastUIMessageSnapshot() UILastMessage {
	return UILastMessage{
		Sender: lastUIMessageSender,
		Text:   lastUIMessageText,
	}
}

// UIVoiceTarget is the whisper / shout voice target talkkonnect last sent to the
// server. ID 0 means no target is set and transmitted audio goes to the joined
// channel the normal way. Kind is "user", "channel" or
// "mixed" for both, and Names lists whoever
// the target points at, so a dashboard can show *who* is being whispered to.
type UIVoiceTarget struct {
	ID    uint32   `json:"id"`
	Kind  string   `json:"kind,omitempty"`
	Names []string `json:"names,omitempty"`
}

var (
	uiVoiceTargetMu sync.Mutex
	uiVoiceTarget   UIVoiceTarget
)

// RecordUIVoiceTarget stores the voice target that was just sent to the server.
// Every input path — HTTP API, GPIO button, USB keyboard — sets its target
// through applyVoiceTarget, so recording it there
// keeps /uistatus authoritative no matter who changed it. An ID of 0 is Mumble's
// "normal talking" target and clears the recorded state.
func RecordUIVoiceTarget(id uint32, kind string, names ...string) {
	uiVoiceTargetMu.Lock()
	defer uiVoiceTargetMu.Unlock()
	if id == 0 {
		uiVoiceTarget = UIVoiceTarget{}
		return
	}
	uiVoiceTarget = UIVoiceTarget{ID: id, Kind: kind, Names: names}
}

// ClearUIVoiceTarget records that no voice target is active, e.g. after a
// disconnect drops the session the server held the targets for.
func ClearUIVoiceTarget() {
	RecordUIVoiceTarget(0, "")
}

// restoreUIVoiceTarget puts a previously taken snapshot back, for callers that
// borrow the voice target for the duration of one action — a multimedia
// announcement shouted at a paging zone, say — and then hand it back.
func restoreUIVoiceTarget(target UIVoiceTarget) {
	uiVoiceTargetMu.Lock()
	defer uiVoiceTargetMu.Unlock()
	uiVoiceTarget = target
}

func uiVoiceTargetSnapshot() UIVoiceTarget {
	uiVoiceTargetMu.Lock()
	defer uiVoiceTargetMu.Unlock()
	out := uiVoiceTarget
	if len(out.Names) > 0 {
		out.Names = append([]string(nil), out.Names...)
	}
	return out
}

// UIStatus is JSON telemetry for external framebuffer / dashboard clients.
type UIStatus struct {
	Connected      bool                `json:"connected"`
	Transmitting   bool                `json:"transmitting"`
	ServerName     string              `json:"serverName"`
	Server         string              `json:"server"`
	Channel        string              `json:"channel"`
	UsersOnline    int                 `json:"usersOnline"`
	ChannelUsers   []UIChannelUser     `json:"channelUsers"`
	ChannelTree    []UIChannelNode     `json:"channelTree"`
	Receiving      bool                `json:"receiving"`
	LastSpeaker    string              `json:"lastSpeaker"`
	LastMessage    UILastMessage       `json:"lastMessage,omitempty"`
	RXVolume       int                 `json:"rxVolume"`
	AudioLevel     int                 `json:"audioLevel"`
	RXAudioLevel   int                 `json:"rxAudioLevel"`
	TXAudioLevel   int                 `json:"txAudioLevel"`
	Muted          bool                `json:"muted"`
	VoiceTarget    UIVoiceTarget       `json:"voiceTarget"`
	Multicast      UIMulticast         `json:"multicast"`
	VOX            bool                `json:"vox"`
	Replay         UIReplay            `json:"replay"`
	InternetRadio  InternetRadioStatus `json:"internetRadio"`
	IPAddress      string              `json:"ipAddress"`
	Bitrate        string              `json:"bitrate"`
	UptimeSec      int64               `json:"uptimeSec"`
	Scanning       bool                `json:"scanning"`
	ScanHold       bool                `json:"scanHold"`
	Activity       string              `json:"activity"`
	MumbleUsername string              `json:"mumbleUsername"`
	RXALC          []RXALCUserStatus   `json:"rxAlc,omitempty"`
	Talkers        []UITalker          `json:"talkers"`
	ListenVolume   int                 `json:"listeningVolume"`
	Version        string              `json:"version"`
}

func primaryLocalIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			ip = ip.To4()
			if ip != nil {
				return ip.String()
			}
		}
	}
	return ""
}

func mumbleUserStatus(name, lastSpeaker string, muted, selfMuted, suppressed bool) string {
	if lastSpeaker != "" && strings.EqualFold(name, lastSpeaker) {
		return "Speaking"
	}
	if muted || selfMuted || suppressed {
		return "Muted"
	}
	return "idle"
}

func (b *Talkkonnect) channelUsersSnapshot(talking map[string]bool) []UIChannelUser {
	if b.currentChannel().channel == nil {
		return nil
	}

	client := b.Client.Load()
	activeSpeaker := ""
	if ReceivingVoice.Load() {
		activeSpeaker = LastSpeaker.Load()
	}
	var out []UIChannelUser
	client.Do(func() {
		selfName := client.Self.Name
		for _, usr := range client.Self.Channel.Users {
			if usr == nil || strings.TrimSpace(usr.Name) == "" {
				continue
			}
			speaker := activeSpeaker
			if talking[usr.Name] { // several can talk at once
				speaker = usr.Name
			}
			out = append(out, UIChannelUser{
				Name:   usr.Name,
				Status: mumbleUserStatus(usr.Name, speaker, usr.Muted, usr.SelfMuted, usr.Suppressed),
				Self:   strings.EqualFold(usr.Name, selfName),
				Volume: userVolume(usr.Name),
			})
		}
	})

	sort.Slice(out, func(i, j int) bool {
		if out[i].Status == "Speaking" && out[j].Status != "Speaking" {
			return true
		}
		if out[j].Status == "Speaking" && out[i].Status != "Speaking" {
			return false
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})

	return out
}

func channelAccessibleForUI(ch *gumble.Channel) bool {
	if ch == nil {
		return false
	}
	if perm := ch.Permission(); perm != nil {
		return perm.Has(gumble.PermissionEnter)
	}
	return true
}

func sortedChannelChildren(ch *gumble.Channel) []*gumble.Channel {
	if ch == nil || len(ch.Children) == 0 {
		return nil
	}
	out := make([]*gumble.Channel, 0, len(ch.Children))
	for _, c := range ch.Children {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Position != out[j].Position {
			return out[i].Position < out[j].Position
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func (b *Talkkonnect) appendChannelTree(client *gumble.Client, out *[]UIChannelNode, ch *gumble.Channel, depth int, activeID uint32, talking map[uint32]bool) {
	if ch == nil {
		return
	}
	*out = append(*out, UIChannelNode{
		Name:       ch.Name,
		Depth:      depth,
		UserCount:  len(ch.Users),
		Active:     ch.ID == activeID,
		Accessible: channelAccessibleForUI(ch),
		Listening:  client.Self.IsListening(ch.ID),
		Listenable: channelListenable(ch),
		Talking:    talking[ch.ID],
	})
	for _, child := range sortedChannelChildren(ch) {
		b.appendChannelTree(client, out, child, depth+1, activeID, talking)
	}
}

func (b *Talkkonnect) channelTreeSnapshot(talking map[uint32]bool) (tree []UIChannelNode) {
	if b == nil || b.Client.Load() == nil || b.Client.Load().Self == nil {
		return nil
	}
	client := b.Client.Load()
	client.Do(func() { tree = b.channelTreeLocked(client, talking) })
	return tree
}

// channelTreeLocked must run inside Client.Do.
func (b *Talkkonnect) channelTreeLocked(client *gumble.Client, talking map[uint32]bool) []UIChannelNode {
	root := client.Channels[0]
	active := client.Self.Channel
	var activeID uint32
	if active != nil {
		activeID = active.ID
	}
	if active != nil && root == nil {
		return []UIChannelNode{{
			Name:       active.Name,
			Depth:      0,
			UserCount:  len(active.Users),
			Active:     true,
			Accessible: channelAccessibleForUI(active),
			Listening:  client.Self.IsListening(active.ID),
			Listenable: channelListenable(active),
			Talking:    talking[active.ID],
		}}
	}
	if root == nil {
		return nil
	}
	var out []UIChannelNode
	b.appendChannelTree(client, &out, root, 0, activeID, talking)
	return out
}

func (b *Talkkonnect) buildUIStatus() UIStatus {
	st := UIStatus{
		Connected:     IsConnected.Load(),
		Transmitting:  b != nil && b.IsTransmitting.Load(),
		ServerName:    strings.TrimSpace(b.Name),
		Server:        b.Address,
		LastSpeaker:   LastSpeaker.Load(),
		LastMessage:   lastUIMessageSnapshot(),
		VoiceTarget:   uiVoiceTargetSnapshot(),
		Multicast:     multicastUISnapshot(),
		VOX:           txAudioConfig().VOX.Enabled,
		Replay:        replayUISnapshot(),
		Receiving:     ReceivingVoice.Load(),
		Scanning:      ScanIsRunning(),
		ScanHold:      ScanIsHolding(),
		InternetRadio: InternetRadioStatusSnapshot(),
		IPAddress:     primaryLocalIPv4(),
		UptimeSec:     int64(time.Since(StartTime).Seconds()),
		Version:       talkkonnectVersion,
	}
	talkers, talkingChannels, talkingUsers := rxTalkersSnapshot()
	st.Talkers, st.ListenVolume = talkers, listeningVolume()
	if Config().Global.Software.Settings.RXALC.Enabled {
		st.RXALC = RXALCStatusSnapshot()
	}

	if vol, err := statusVolume.get(Config().Global.Software.Settings.OutputVolControlDevice); err == nil {
		st.RXVolume = vol
	}

	if b != nil && b.Config != nil && strings.TrimSpace(b.Config.Username) != "" {
		st.MumbleUsername = b.Config.Username
	} else if AccountIndex >= 0 && AccountIndex < len(Username) {
		st.MumbleUsername = strings.TrimSpace(Username[AccountIndex])
	}

	if own := b.currentChannel(); own.channel != nil {
		st.Channel = own.name
		st.ChannelUsers = b.channelUsersSnapshot(talkingUsers)
		st.UsersOnline = len(st.ChannelUsers)
		st.ChannelTree = b.channelTreeSnapshot(talkingChannels)
	}
	if muted, err := statusMuted.get(Config().Global.Software.Settings.OutputDevice); err == nil {
		st.Muted = muted
	}

	st.RXAudioLevel, st.TXAudioLevel = AudioLevelSnapshot()
	switch {
	case st.Transmitting:
		st.AudioLevel = st.TXAudioLevel
	case st.Receiving:
		st.AudioLevel = st.RXAudioLevel
	default:
		st.AudioLevel = 0
	}

	switch {
	case st.Transmitting:
		st.Activity = "tx"
	case ReceivingVoice.Load():
		st.Activity = "rx"
	case st.InternetRadio.Playing:
		st.Activity = "radio"
	case st.Connected:
		st.Activity = "idle"
	default:
		st.Activity = "offline"
	}

	if st.InternetRadio.Playing {
		st.Bitrate = "stream"
	}

	return st
}

func (b *Talkkonnect) httpUIStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "405 method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !remoteControlHTTPClientIPAllowed(r) {
		http.Error(w, "403 forbidden: client address not allowed by remote control network ACL", http.StatusForbidden)
		return
	}

	st := b.buildUIStatus()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(st)
}

// UIStatusURL returns the HTTP URL for framebuffer clients from talkkonnect.xml.
func UIStatusURL() string {
	enabled, listenIP, listenPort, path := uiStatusSettings()
	if !enabled {
		return ""
	}
	return "http://" + listenIP + ":" + listenPort + path
}

// newHTTPServer limits how long a client that stalls can keep a connection.
func newHTTPServer(addr string) *http.Server {
	return &http.Server{
		Addr:              addr,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute,
		WriteTimeout:      5 * time.Minute, // includes running the command, pingservers can take long
		IdleTimeout:       2 * time.Minute,
	}
}

// startRemoteControlHTTP starts the HTTP API and/or UIStatus listeners from talkkonnect.xml.
func (b *Talkkonnect) startRemoteControlHTTP() {
	httpEnabled := Config().Global.Software.RemoteControl.HTTP.Enabled
	uiEnabled, uiIP, uiPort, uiPath := uiStatusSettings()
	httpPort := strings.TrimSpace(Config().Global.Software.RemoteControl.HTTP.ListenPort)
	if httpPort == "" {
		httpPort = "8080"
	}

	if httpEnabled && HTTPServRunning.CompareAndSwap(false, true) {
		SafeGo(func() {
			http.HandleFunc("/", b.httpAPI)
			http.HandleFunc("/config", b.httpConfig)
			http.HandleFunc("/rxalc", b.httpRXALC)
			http.HandleFunc("/rxalc.json", b.httpRXALC)
			if uiEnabled && uiPort == httpPort {
				http.HandleFunc(uiPath, b.httpUIStatus)
			}
			log.Println("info: Starting HTTP API Server on port ", httpPort)
			if err := newHTTPServer(":" + httpPort).ListenAndServe(); err != nil {
				FatalCleanUp("Problem Starting HTTP API Server " + err.Error())
			}
		})
	}

	if uiEnabled && (uiPort != httpPort || !httpEnabled) && uiStatusServRunning.CompareAndSwap(false, true) {
		SafeGo(func() {
			http.HandleFunc(uiPath, b.httpUIStatus)
			addr := uiStatusListenAddr(uiIP, uiPort)
			log.Println("info: Starting UIStatus Server on ", addr, " path ", uiPath)
			if err := newHTTPServer(addr).ListenAndServe(); err != nil {
				FatalCleanUp("Problem Starting UIStatus Server " + err.Error())
			}
		})
	}
}
