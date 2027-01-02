package talkkonnect

import (
	"strings"
	"testing"
	"time"

	"github.com/golang/protobuf/proto"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumble/MumbleProto"
)

const listenTestDoc = `<document type="talkkonnect/xml"><global><software><remotecontrol><http enabled="true">
<command action="listenchannel" funcparamname="value" message="Listen" enabled="true"/>
<command action="unlistenchannel" funcparamname="value" message="Stop" enabled="true"/>
</http></remotecontrol></software></global></document>`

// listenTest connects to a server that confirms listening and lets us listen to the Lobby
// with the given permissions.
func listenTest(t *testing.T, permission gumble.Permission) *Talkkonnect {
	savedConfig, savedConnected := saveConfig(), IsConnected.Load()
	forget := func() { listenWanted.ids = nil }
	t.Cleanup(func() {
		setConfig(savedConfig)
		IsConnected.Store(savedConnected)
		forget()
	})
	forget()
	useConfig(t, listenTestDoc)
	return listenTestConnection(t, permission)
}

func listenTestConnection(t *testing.T, permission gumble.Permission) *Talkkonnect {
	client, server := dialTestMumble(t, gumble.NewConfig(), func(conn *gumble.Conn, packetType uint16, data []byte) {
		var state MumbleProto.UserState
		if packetType == 9 && proto.Unmarshal(data, &state) == nil {
			conn.WriteProto(&state)
		}
	})
	server.WriteProto(&MumbleProto.PermissionQuery{ChannelId: proto.Uint32(50), Permissions: proto.Uint32(uint32(permission))})
	waitFor(t, "the permission", func() bool { return client.Channels[50].Permission() != nil })
	IsConnected.Store(true)
	return testUnit(client, nil)
}

func lobby(b *Talkkonnect) UIChannelNode {
	for _, node := range b.channelTreeSnapshot(nil) {
		if node.Name == "Lobby" {
			return node
		}
	}
	return UIChannelNode{}
}

func TestListenToOneChannel(t *testing.T) {
	b := listenTest(t, gumble.PermissionEnter|gumble.PermissionListen)
	if node := lobby(b); node.Listening || !node.Listenable {
		t.Errorf("at the start: %+v", node)
	}
	if rec := callHTTPAPI(b, "listenchannel&channel=Lobby"); rec.Code != 200 || !lobby(b).Listening {
		t.Errorf("listen: %d %q %+v", rec.Code, rec.Body, lobby(b))
	}
	if b.currentChannel().name != "Root" {
		t.Error("listening must not change the channel")
	}

	// The next connection to the same server listens again, one to another server does not.
	again := listenTestConnection(t, gumble.PermissionListen)
	again.restoreListening(again.Client.Load())
	waitFor(t, "listening again", func() bool { return lobby(again).Listening })

	if rec := callHTTPAPI(again, "unlistenchannel&channel=Lobby"); rec.Code != 200 || lobby(again).Listening {
		t.Errorf("stop: %d %q %+v", rec.Code, rec.Body, lobby(again))
	}
	if len(listenWanted.ids) != 0 {
		t.Errorf("still wanted: %v", listenWanted.ids)
	}
}

// A server can remember it for a registered user from before a restart.
func TestListeningNobodyAskedForEnds(t *testing.T) {
	b := listenTest(t, gumble.PermissionListen)
	client := b.Client.Load()
	client.Self.AddListeningChannel([]uint32{50})
	waitFor(t, "the server", func() bool { return lobby(b).Listening })
	b.restoreListening(client)
	waitFor(t, "the end of it", func() bool { return !lobby(b).Listening })
}

func TestListeningThatCannotBe(t *testing.T) {
	b := listenTest(t, gumble.PermissionEnter)
	if lobby(b).Listenable {
		t.Error("listenable without the permission")
	}
	for channel, reason := range map[string]string{"Lobby": "does not allow", "Nowhere": "not found", "Root": "Already in"} {
		if rec := callHTTPAPI(b, "listenchannel&channel="+channel); rec.Code != 409 || !strings.Contains(rec.Body.String(), reason) {
			t.Errorf("%s: %d %q, want %q", channel, rec.Code, rec.Body, reason)
		}
	}
	if rec := callHTTPAPI(b, "listenchannel"); rec.Code != 400 {
		t.Errorf("without a channel: %d", rec.Code)
	}
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s", what)
		}
	}
}
