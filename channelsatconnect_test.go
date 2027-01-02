package talkkonnect

import (
	"testing"
	"time"

	"github.com/golang/protobuf/proto"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumble/MumbleProto"
	"github.com/talkkonnect/gumble/gumbleutil"
)

// Channels that exist before connecting raise no channel change event, so channel
// up/down and scanning skipped them and /uistatus did not show the channel tree.
func TestChannelsFromBeforeConnecting(t *testing.T) {
	savedMap := AccessableChannelMap
	savedTokens := Tokens
	savedIndex := AccountIndex
	savedConnected := IsConnected.Load()
	t.Cleanup(func() {
		AccessableChannelMap = savedMap
		Tokens = savedTokens
		AccountIndex = savedIndex
		IsConnected.Store(savedConnected)
	})
	AccessableChannelMap = map[int]string{77: "from the previous server"}
	Tokens, AccountIndex = make([]gumble.AccessTokens, 1), 0

	b := &Talkkonnect{}
	config := gumble.NewConfig()
	config.Attach(gumbleutil.Listener{Connect: b.OnConnect, ChannelChange: b.OnChannelChange})
	client, conn := dialTestMumble(t, config, func(conn *gumble.Conn, packetType uint16, data []byte) {
		var query MumbleProto.PermissionQuery
		if packetType == 20 && proto.Unmarshal(data, &query) == nil {
			conn.WriteProto(&MumbleProto.PermissionQuery{
				ChannelId: query.ChannelId, Permissions: proto.Uint32(uint32(gumble.PermissionEnter)),
			})
		}
	})
	waitAccessable := func(want bool) {
		t.Helper()
		for i := 0; i < 200; i++ {
			if _, found := accessableChannel(50); found == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("Lobby accessable = %v, want %v", !want, want)
	}

	waitAccessable(true)
	if _, found := accessableChannel(77); found {
		t.Error("a channel of the previous server is still accessable")
	}
	if channel := nextAccessableChannel(client, true); channel == nil || channel.Name != "Lobby" {
		t.Errorf("channel up from Root goes to %v, want Lobby", channel)
	}
	tree := b.channelTreeSnapshot(nil)
	if len(tree) != 2 || tree[0].Name != "Root" || tree[1].Name != "Lobby" || tree[1].Depth != 1 {
		t.Errorf("channel tree = %+v, want Root with Lobby below it", tree)
	}

	conn.WriteProto(&MumbleProto.PermissionQuery{ChannelId: proto.Uint32(50), Permissions: proto.Uint32(0)})
	waitAccessable(false)
}
