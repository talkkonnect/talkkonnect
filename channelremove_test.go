package talkkonnect

import (
	"testing"

	"github.com/talkkonnect/gumble/gumble"
)

// Deleting a channel on the server used to crash talkkonnect: gumble clears the
// channel's client before the event, and OnChannelChange then queried permissions.
func TestOnChannelChangeRemoved(t *testing.T) {
	savedMap, savedTop, savedTopID := AccessableChannelMap, TopChannel, TopChannelID
	defer func() { AccessableChannelMap, TopChannel, TopChannelID = savedMap, savedTop, savedTopID }()

	root := &gumble.Channel{ID: 0, Name: "Root"}
	a := &gumble.Channel{ID: 1, Name: "A", Parent: root}
	b := &gumble.Channel{ID: 2, Name: "B", Parent: root}
	temp := &gumble.Channel{ID: 3, Name: "Temp", Parent: root}
	client := &gumble.Client{Channels: gumble.Channels{0: root, 1: a, 2: b, 3: temp}}
	AccessableChannelMap = map[int]string{0: "Root", 1: "A", 2: "B", 3: "Temp"}
	TopChannel, TopChannelID = temp, temp.ID

	remove := func(channel *gumble.Channel) {
		delete(client.Channels, channel.ID) // gumble does this before the event
		(&Talkkonnect{}).OnChannelChange(&gumble.ChannelChangeEvent{
			Client: client, Type: gumble.ChannelChangeRemoved, Channel: channel,
		})
		if _, found := AccessableChannelMap[int(channel.ID)]; found {
			t.Errorf("channel %v still accessable after it was removed", channel.Name)
		}
	}

	remove(temp)
	if TopChannel != b || TopChannelID != b.ID {
		t.Errorf("top channel after removing the top = %v, want B", TopChannelID)
	}
	remove(a)
	if TopChannel != b || TopChannelID != b.ID {
		t.Errorf("top channel changed to %v after removing a lower channel", TopChannelID)
	}
	remove(b)
	if TopChannel != root {
		t.Errorf("top channel = %v, want Root", TopChannelID)
	}
}
