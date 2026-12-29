package talkkonnect

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang/protobuf/proto"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumble/MumbleProto"
	"github.com/talkkonnect/gumble/gumbleutil"
)

// The server answers every permission query. OnChannelChange used to send a new
// query for each answer, which flooded the server for as long as it was connected.
func TestPermissionQueriesDoNotLoop(t *testing.T) {
	savedMap, savedRoot := AccessableChannelMap, RootChannel
	t.Cleanup(func() { AccessableChannelMap, RootChannel = savedMap, savedRoot })
	AccessableChannelMap = make(map[int]string)

	var queries atomic.Int64
	var mu sync.Mutex // the event runs on gumble's goroutine, the checks on this one
	config := gumble.NewConfig()
	config.Attach(gumbleutil.Listener{ChannelChange: func(e *gumble.ChannelChangeEvent) {
		mu.Lock()
		defer mu.Unlock()
		(&Talkkonnect{}).OnChannelChange(e)
	}})
	_, conn := dialTestMumble(t, config, func(conn *gumble.Conn, packetType uint16, data []byte) {
		if packetType != 20 { // PermissionQuery
			return
		}
		queries.Add(1)
		var query MumbleProto.PermissionQuery
		if proto.Unmarshal(data, &query) == nil {
			conn.WriteProto(&MumbleProto.PermissionQuery{
				ChannelId: query.ChannelId, Permissions: proto.Uint32(uint32(gumble.PermissionEnter)),
			})
		}
	})

	const settle = 300 * time.Millisecond

	conn.WriteProto(&MumbleProto.ChannelState{ChannelId: proto.Uint32(1), Parent: proto.Uint32(0), Name: proto.String("A")})
	time.Sleep(settle)
	if got := queries.Load(); got != 1 {
		t.Fatalf("queries after one channel change = %v, want 1", got)
	}
	mu.Lock()
	if AccessableChannelMap[1] != "A" {
		t.Errorf("channel A not recorded as accessable: %v", AccessableChannelMap)
	}
	mu.Unlock()

	// An ACL edit: the server flushes all permissions and sends only one of them again.
	conn.WriteProto(&MumbleProto.PermissionQuery{
		ChannelId: proto.Uint32(0), Permissions: proto.Uint32(uint32(gumble.PermissionEnter)), Flush: proto.Bool(true),
	})
	time.Sleep(settle)
	if got := queries.Load(); got != 2 {
		t.Errorf("queries after a permission flush = %v, want 2 (channel A asked for once more)", got)
	}
}
