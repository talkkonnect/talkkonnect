package talkkonnect

import (
	"testing"

	"github.com/talkkonnect/gumble/gumble"
)

// Deleting a channel on the server used to crash talkkonnect: gumble clears the
// channel's client before the event, and OnChannelChange then queried permissions.
func TestOnChannelChangeRemoved(t *testing.T) {
	savedMap := AccessableChannelMap
	defer func() { AccessableChannelMap = savedMap }()
	AccessableChannelMap = map[int]string{0: "Root", 3: "Temp"}

	(&Talkkonnect{}).OnChannelChange(&gumble.ChannelChangeEvent{
		Client: &gumble.Client{}, Type: gumble.ChannelChangeRemoved, Channel: &gumble.Channel{ID: 3, Name: "Temp"},
	})
	if _, found := AccessableChannelMap[3]; found || len(AccessableChannelMap) != 1 {
		t.Errorf("accessable channels after removing Temp = %v, want only Root", AccessableChannelMap)
	}
}
