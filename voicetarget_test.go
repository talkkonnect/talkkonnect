package talkkonnect

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/golang/protobuf/proto"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumble/MumbleProto"
)

// Every user and channel of a target used to be sent on its own. The server replaces the
// slot each time, so only the last of them heard anything.
func TestVoiceTargetReachesAllMembers(t *testing.T) {
	savedConfig, savedIndex, savedConnected, savedUI := Config, AccountIndex, IsConnected, uiVoiceTargetSnapshot()
	t.Cleanup(func() {
		Config, AccountIndex, IsConnected = savedConfig, savedIndex, savedConnected
		restoreUIVoiceTarget(savedUI)
	})
	Config = vtParse(t, `<document><accounts>
		<account default="false"><voicetargets><id value="1"><users><user>carol</user></users></id></voicetargets></account>
		<account default="true"><voicetargets>
			<id value="1"><users><user>alice</user><user>offline</user><user>bob</user></users></id>
			<id value="2"><users><user>alice</user></users>
				<channels><channel><name>Lobby</name><recursive>true</recursive><group>ops</group></channel></channels></id>
			<id value="2"><users><user>bob</user></users><channels><channel><name>Root</name></channel></channels></id>
			<id value="3"><users><user>offline</user></users></id>
		</voicetargets></account></accounts></document>`)
	AccountIndex = 0

	targets := make(chan string, 20)
	client, conn := dialTestMumble(t, gumble.NewConfig(), func(conn *gumble.Conn, packetType uint16, data []byte) {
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
	for session, name := range map[uint32]string{11: "alice", 12: "bob", 13: "carol"} {
		conn.WriteProto(&MumbleProto.UserState{Session: proto.Uint32(session), Name: proto.String(name), ChannelId: proto.Uint32(0)})
	}
	for i := 0; i < 200 && (findMumbleUser(client, "alice") == nil || findMumbleUser(client, "bob") == nil || findMumbleUser(client, "carol") == nil); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	IsConnected = true
	b := &Talkkonnect{Client: client}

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
		var sent []string
		for wait := time.After(300 * time.Millisecond); wait != nil; {
			select {
			case target := <-targets:
				sent = append(sent, target)
			case <-wait:
				wait = nil
			}
		}
		if got := strings.Join(sent, " | "); got != test.sent {
			t.Errorf("target %d sent %q, want %q", test.id, got, test.sent)
		}
		var activeID uint32
		if client.VoiceTarget != nil {
			activeID = client.VoiceTarget.ID
		}
		ui := uiVoiceTargetSnapshot()
		if activeID != test.activeID || ui.ID != test.activeID || ui.Kind != test.kind || strings.Join(ui.Names, ",") != test.name {
			t.Errorf("after target %d: transmitting to %d, status %+v, want %d %s %s", test.id, activeID, ui, test.activeID, test.kind, test.name)
		}
	}
}
