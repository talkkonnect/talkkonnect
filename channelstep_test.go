package talkkonnect

import (
	"testing"

	"github.com/talkkonnect/gumble/gumble"
)

func TestNextAccessableChannel(t *testing.T) {
	savedMap := AccessableChannelMap
	savedList := ChannelsList.Load()
	defer func() {
		AccessableChannelMap = savedMap
		ChannelsList.Store(savedList)
	}()

	client := &gumble.Client{Channels: gumble.Channels{}, Self: &gumble.User{}}
	AccessableChannelMap = map[int]string{}
	add := func(id uint32, accessable bool) {
		client.Channels[id] = &gumble.Channel{ID: id}
		if accessable {
			AccessableChannelMap[int(id)] = "x"
		}
	}
	check := func(current uint32, up bool, want int) {
		t.Helper()
		client.Self.Channel = client.Channels[current]
		got := -1
		if channel := nextAccessableChannel(client, up); channel != nil {
			got = int(channel.ID)
		}
		if got != want {
			t.Errorf("from %v up=%v = %v, want %v", current, up, got, want)
		}
	}

	add(0, true)
	check(0, true, -1) // nowhere to go
	check(0, false, -1)

	add(1, true)
	add(4, false)
	add(7, true)
	check(0, true, 1)
	check(1, true, 7) // skips the channel we may not enter
	check(4, true, 7) // moved there by an admin
	check(7, true, 0) // rolls over
	check(7, false, 1)
	check(1, false, 0)
	check(0, false, 7)

	// Going up to a channel added after startup used to crash.
	add(9, true)
	check(7, true, 9)
	check(9, true, 0)

	// Deleted on the server, and a stale entry from an earlier connection.
	delete(client.Channels, 9)
	check(7, true, 0)
	check(0, false, 7)
}
