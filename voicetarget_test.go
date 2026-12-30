package talkkonnect

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/golang/protobuf/proto"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumble/MumbleProto"
	"github.com/talkkonnect/gumble/gumbleutil"
)

// Every user and channel of a target used to be sent on its own. The server replaces the
// slot each time, so only the last of them heard anything.
func TestVoiceTargetReachesAllMembers(t *testing.T) {
	savedConfig := saveConfig()
	savedIndex := AccountIndex
	savedConnected := IsConnected.Load()
	savedUI := uiVoiceTargetSnapshot()
	t.Cleanup(func() {
		setConfig(savedConfig)
		AccountIndex = savedIndex
		IsConnected.Store(savedConnected)
		restoreUIVoiceTarget(savedUI)
	})
	useConfig(t, `<document><accounts>
		<account default="false"><voicetargets><id value="1"><users><user>carol</user></users></id></voicetargets></account>
		<account default="true"><voicetargets>
			<id value="1"><users><user>alice</user><user>offline</user><user>bob</user></users></id>
			<id value="2"><users><user>alice</user></users>
				<channels><channel><name>Lobby</name><recursive>true</recursive><group>ops</group></channel></channels></id>
			<id value="2"><users><user>bob</user></users><channels><channel><name>Root</name></channel></channels></id>
			<id value="3"><users><user>offline</user></users></id>
		</voicetargets></account></accounts></document>`)
	AccountIndex = 0

	client, conn, sent := dialVoiceTargetServer(t, gumble.NewConfig())
	for session, name := range map[uint32]string{11: "alice", 12: "bob", 13: "carol"} {
		conn.WriteProto(&MumbleProto.UserState{Session: proto.Uint32(session), Name: proto.String(name), ChannelId: proto.Uint32(0)})
	}
	for i := 0; i < 200 && (findMumbleUser(client, "alice") == nil || findMumbleUser(client, "bob") == nil || findMumbleUser(client, "carol") == nil); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	IsConnected.Store(true)
	b := testUnit(client, nil)

	for _, test := range []struct {
		id         uint32
		sent       string // empty when nothing may be sent
		activeID   uint32
		kind, name string
	}{
		{1, "1: user11 user12", 1, "user", "alice,bob"},
		{2, `2: user11 user12 channel50(true,false,"ops") channel0(false,false,"")`, 2, "mixed", "alice,bob,Lobby,Root"},
		{9, "", 2, "mixed", "alice,bob,Lobby,Root"}, // not configured, nothing changes
		{3, "", 0, "", ""}, // nobody there, back to the channel
	} {
		b.cmdSendVoiceTargets(test.id)
		if got := sent(); got != test.sent {
			t.Errorf("target %d sent %q, want %q", test.id, got, test.sent)
		}
		var activeID uint32
		if client.VoiceTarget.Load() != nil {
			activeID = client.VoiceTarget.Load().ID
		}
		ui := uiVoiceTargetSnapshot()
		if activeID != test.activeID || ui.ID != test.activeID || ui.Kind != test.kind || strings.Join(ui.Names, ",") != test.name {
			t.Errorf("after target %d: transmitting to %d, status %+v, want %d %s %s", test.id, activeID, ui, test.activeID, test.kind, test.name)
		}
	}
}

// dialVoiceTargetServer connects to a server that describes the voice targets it gets.
// The returned func gives those of the last moment.
func dialVoiceTargetServer(t *testing.T, config *gumble.Config) (*gumble.Client, *gumble.Conn, func() string) {
	targets := make(chan string, 20)
	client, conn := dialTestMumble(t, config, func(conn *gumble.Conn, packetType uint16, data []byte) {
		var packet MumbleProto.VoiceTarget
		if packetType != 19 || proto.Unmarshal(data, &packet) != nil {
			return
		}
		out := fmt.Sprintf("%d:", packet.GetId())
		for _, target := range packet.Targets {
			for _, session := range target.Session {
				out += fmt.Sprintf(" user%d", session)
			}
			if target.ChannelId != nil {
				out += fmt.Sprintf(" channel%d(%v,%v,%q)", target.GetChannelId(), target.GetChildren(), target.GetLinks(), target.GetGroup())
			}
		}
		targets <- out
	})
	return client, conn, func() string {
		var out []string
		for wait := time.After(300 * time.Millisecond); ; {
			select {
			case target := <-targets:
				out = append(out, target)
			case <-wait:
				return strings.Join(out, " | ")
			}
		}
	}
}

// Somebody who connects while a target is in use, or connects again, has to be added.
func TestVoiceTargetFollowsUsersAndChannels(t *testing.T) {
	savedConnected := IsConnected.Load()
	savedUI := uiVoiceTargetSnapshot()
	savedMap := AccessableChannelMap
	t.Cleanup(func() {
		IsConnected.Store(savedConnected)
		AccessableChannelMap = savedMap
		restoreUIVoiceTarget(savedUI)
		activeVoiceTarget = voiceTargetRequest{}
	})
	AccessableChannelMap = map[int]string{}
	prevParticipantCount = 1

	b := &Talkkonnect{}
	config := gumble.NewConfig()
	config.Attach(gumbleutil.Listener{
		Connect:       func(e *gumble.ConnectEvent) { b.Client.Store(e.Client) },
		UserChange:    b.OnUserChange,
		ChannelChange: b.OnChannelChange,
	})
	client, conn, sent := dialVoiceTargetServer(t, config)
	IsConnected.Store(true)
	user := func(session uint32, name string) {
		// not in the channel of the client, where each arrival is also announced
		conn.WriteProto(&MumbleProto.UserState{Session: proto.Uint32(session), Name: proto.String(name), ChannelId: proto.Uint32(50)})
	}
	expect := func(what, want, names string) {
		t.Helper()
		if got := sent(); got != want {
			t.Errorf("%s: sent %q, want %q", what, got, want)
		}
		if got := strings.Join(uiVoiceTargetSnapshot().Names, ","); got != names {
			t.Errorf("%s: status names %q, want %q", what, got, names)
		}
	}

	user(11, "alice")
	expect("no target in use", "", "")
	b.applyVoiceTarget(1, []string{"alice", "bob"}, []voiceTargetChannel{{Name: "Root/Lobby/North"}})
	expect("selected", "1: user11", "alice")
	user(12, "bob")
	expect("bob connects", "1: user11 user12", "alice,bob")
	user(13, "carol")
	expect("somebody else connects", "", "alice,bob")
	user(13, "dave")
	expect("somebody is renamed", "1: user11 user12", "alice,bob")
	user(13, "carol")
	expect("and back", "1: user11 user12", "alice,bob")
	conn.WriteProto(&MumbleProto.ChannelState{ChannelId: proto.Uint32(51), Parent: proto.Uint32(50), Name: proto.String("North")})
	expect("the channel is created", `1: user11 user12 channel51(false,false,"")`, "alice,bob,North")
	conn.WriteProto(&MumbleProto.ChannelRemove{ChannelId: proto.Uint32(51)})
	expect("the channel is removed", "1: user11 user12", "alice,bob")

	restore := b.borrowVoiceTarget()
	b.applyVoiceTarget(2, []string{"carol"}, nil)
	expect("announcement", "2: user13", "carol")
	conn.WriteProto(&MumbleProto.UserRemove{Session: proto.Uint32(12)})
	expect("bob leaves during the announcement", "", "carol")
	restore()
	expect("announcement over", "1: user11", "alice")

	conn.WriteProto(&MumbleProto.UserRemove{Session: proto.Uint32(11)})
	expect("everybody left", "1:", "")
	if client.VoiceTarget.Load() == nil || client.VoiceTarget.Load().ID != 1 {
		t.Error("audio meant for a few goes to the channel after they left")
	}
	user(21, "alice")
	expect("alice is back with a new session", "1: user21", "alice")
	b.clearVoiceTarget("cleared")
	expect("cleared", "1:", "")
	user(22, "bob")
	expect("bob connects after clearing", "", "")
	b.applyVoiceTarget(31, []string{"alice"}, nil)
	expect("target 31", "", "")
}

func TestFindVoiceTargetChannel(t *testing.T) {
	client := &gumble.Client{Channels: gumble.Channels{}}
	add := func(id, parent uint32, name string) {
		channel := &gumble.Channel{ID: id, Name: name, Children: gumble.Channels{}}
		client.Channels[id] = channel
		if id != 0 {
			client.Channels[parent].Children[id] = channel
		}
	}
	add(0, 0, "My Server")
	add(1, 0, "Ops")
	add(2, 1, "North")
	add(3, 0, "TX/RX")

	for name, want := range map[string]int{
		"My Server": 0, "Root": 0, "Ops": 1, "Root/Ops": 1, "My Server/Ops/North": 2, "Root/Ops/North": 2,
		"Ops/North": 2, "/Ops/North/": 2, "TX/RX": 3, "North": -1, "Ops/South": -1, "": -1, "/": -1,
	} {
		got := -1
		if channel := findVoiceTargetChannel(client, name); channel != nil {
			got = int(channel.ID)
		}
		if got != want {
			t.Errorf("channel %q = %d, want %d", name, got, want)
		}
	}
}
