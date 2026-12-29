package talkkonnect

import (
	"testing"
	"time"

	"github.com/golang/protobuf/proto"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumble/MumbleProto"
	"github.com/talkkonnect/gumble/gumbleutil"
)

// Reading gumble's maps while the server adds and removes channels and users used to
// end the process with "concurrent map iteration and map write".
func TestReadingMumbleStateWhileItChanges(t *testing.T) {
	savedMap, savedRoot, savedList := AccessableChannelMap, RootChannel, ChannelsList
	savedApp, savedConnected := appTalkkonnect, IsConnected
	t.Cleanup(func() {
		AccessableChannelMap, RootChannel, ChannelsList = savedMap, savedRoot, savedList
		appTalkkonnect, IsConnected = savedApp, savedConnected
	})
	AccessableChannelMap = map[int]string{0: "Root"}

	config := gumble.NewConfig()
	config.Attach(gumbleutil.Listener{ChannelChange: func(e *gumble.ChannelChangeEvent) {
		if !e.Type.Has(gumble.ChannelChangeRemoved) {
			setAccessableChannel(e.Channel.ID, e.Channel.Name)
		} else {
			forgetAccessableChannel(e.Channel.ID)
		}
	}})
	client, conn := dialTestMumble(t, config, nil)
	b := &Talkkonnect{Client: client}
	client.Do(func() { RootChannel = client.Channels[0] })
	appTalkkonnect, IsConnected = b, true

	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for i := uint32(0); ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			id := 1 + i%20
			conn.WriteProto(&MumbleProto.ChannelState{ChannelId: proto.Uint32(id), Parent: proto.Uint32(0), Name: proto.String("c")})
			conn.WriteProto(&MumbleProto.UserState{Session: proto.Uint32(100 + id), Name: proto.String("u"), ChannelId: proto.Uint32(0)})
			if i >= 10 {
				old := 1 + (i-10)%20
				conn.WriteProto(&MumbleProto.UserRemove{Session: proto.Uint32(100 + old)})
				conn.WriteProto(&MumbleProto.ChannelRemove{ChannelId: proto.Uint32(old)})
			}
		}
	}()

	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		b.ListChannels(false)
		b.scanChannelList()
		b.channelUsersSnapshot()
		b.channelTreeSnapshot()
		voiceTargetOnlineUserNames()
		nextAccessableChannel(client, true)
		findMumbleChannel(client, "c")
		findMumbleUser(client, "nobody")
	}
	close(stop)
	<-stopped
}
