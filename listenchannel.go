package talkkonnect

import (
	"log"
	"strings"
	"sync"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

// listenConfirmTimeout is how long the server gets to confirm that it changed what is
// listened to. It answers a refusal in several ways and an old server not at all.
const listenConfirmTimeout = 2 * time.Second

// listenWanted is what is to be listened to on one server, to ask for it again after a lost
// connection. The server holds it for the session only. A restart starts with nothing.
var listenWanted struct {
	mu      sync.Mutex
	address string
	ids     map[uint32]bool
}

func (b *Talkkonnect) rememberListening(ids []uint32, on bool) {
	listenWanted.mu.Lock()
	defer listenWanted.mu.Unlock()
	if listenWanted.ids == nil || listenWanted.address != b.Address {
		listenWanted.address, listenWanted.ids = b.Address, make(map[uint32]bool)
	}
	for _, id := range ids {
		if on {
			listenWanted.ids[id] = true
		} else {
			delete(listenWanted.ids, id)
		}
	}
}

// restoreListening makes a new connection listen to what was listened to before. A server
// can remember it for a registered user, so what nobody asked for here is ended.
func (b *Talkkonnect) restoreListening(client *gumble.Client) {
	listenWanted.mu.Lock()
	wanted := make(map[uint32]bool)
	if listenWanted.address == b.Address {
		for id := range listenWanted.ids {
			wanted[id] = true
		}
	}
	listenWanted.mu.Unlock()

	var add, remove []uint32
	client.Do(func() {
		for id := range client.Channels {
			listening := client.Self.IsListening(id)
			if wanted[id] && !listening {
				add = append(add, id)
			} else if listening && !wanted[id] {
				remove = append(remove, id)
			}
		}
	})
	if len(add) > 0 {
		log.Printf("info: Listening again to channels with IDs %v\n", add)
		client.Self.AddListeningChannel(add)
	}
	if len(remove) > 0 {
		client.Self.RemoveListeningChannel(remove)
	}
}

// channelListenable tells if the server lets us listen to the channel. A server older than
// Mumble 1.4 does not know that permission and so never grants it.
func channelListenable(ch *gumble.Channel) bool {
	permission := ch.Permission()
	return permission != nil && permission.Has(gumble.PermissionListen)
}

// cmdListenChannel hears a channel without joining it, next to the joined one.
func (b *Talkkonnect) cmdListenChannel(channelName string) error {
	return b.setChannelListening(channelName, true)
}

func (b *Talkkonnect) cmdUnlistenChannel(channelName string) error {
	return b.setChannelListening(channelName, false)
}

func (b *Talkkonnect) setChannelListening(channelName string, on bool) error {
	channelName = strings.TrimSpace(channelName)
	log.Printf("debug: Listen To Channel %v %v Requested\n", channelName, on)

	client := b.Client.Load()
	if !IsConnected.Load() || client == nil {
		return commandFailed("Not connected to Mumble; cannot change what is listened to.")
	}
	channel := findMumbleChannel(client, strings.Split(channelName, ",")...)
	if channelName == "" || channel == nil {
		return commandFailed("Channel %s not found on this server.", channelName)
	}

	var joined, refused bool
	client.Do(func() {
		joined = client.Self.Channel == channel
		refused = channel.Permission() != nil && !channelListenable(channel)
	})
	if on && joined {
		return commandFailed("Already in channel %s.", channelName)
	}
	if on && refused {
		return commandFailed("The server does not allow listening to %s. It needs Mumble 1.4 or newer and the Listen permission.", channelName)
	}

	if on {
		b.AddListeningChannelID([]uint32{channel.ID})
	} else {
		b.RemoveListeningChannelID([]uint32{channel.ID})
	}
	for deadline := time.Now().Add(listenConfirmTimeout); ; time.Sleep(20 * time.Millisecond) {
		var listening bool
		client.Do(func() { listening = client.Self.IsListening(channel.ID) })
		if listening == on {
			break
		}
		if time.Now().After(deadline) {
			if on {
				b.rememberListening([]uint32{channel.ID}, false)
			}
			return commandFailed("The server did not confirm the change for %s.", channelName)
		}
	}
	if on {
		sshRemoteReplyF("Listening to channel %s.\n", channelName)
	} else {
		sshRemoteReplyF("No longer listening to channel %s.\n", channelName)
	}
	return nil
}
