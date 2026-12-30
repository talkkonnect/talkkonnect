package talkkonnect

import (
	"sync/atomic"

	"github.com/talkkonnect/gumble/gumble"
)

// sharedString is a string that goroutines may read and change at the same time.
type sharedString struct{ value atomic.Value }

func (s *sharedString) Load() string {
	text, _ := s.value.Load().(string)
	return text
}

func (s *sharedString) Store(text string) { s.value.Store(text) }

// toggle changes the flag over and returns what it is now.
func toggle(flag *atomic.Bool) bool {
	for {
		old := flag.Load()
		if flag.CompareAndSwap(old, !old) {
			return !old
		}
	}
}

// joinedChannel is what the channel talkkonnect is in looked like at one moment.
type joinedChannel struct {
	channel *gumble.Channel // nil when there is none; other goroutines may only send to it
	id      uint32
	name    string
	users   int
}

// currentChannel reads the channel under gumble's lock: users come and go, and we are moved,
// on the goroutine that reads from the server. Not to be called from within Client.Do.
func (b *Talkkonnect) currentChannel() (now joinedChannel) {
	if b == nil {
		return now
	}
	client := b.Client.Load()
	if client == nil {
		return now
	}
	client.Do(func() {
		if client.Self == nil || client.Self.Channel == nil {
			return
		}
		channel := client.Self.Channel
		now = joinedChannel{channel, channel.ID, channel.Name, len(channel.Users)}
	})
	return now
}

// userAndChannel returns the names of a user and of the channel the user is in, which change
// while somebody listens to the user.
func userAndChannel(client *gumble.Client, user *gumble.User) (name, channel string) {
	read := func() {
		name = user.Name
		if user.Channel != nil {
			channel = user.Channel.Name
		}
	}
	if client == nil {
		read() // not from a server
	} else {
		client.Do(read)
	}
	return name, channel
}

func ownComment(client *gumble.Client) (comment string) {
	client.Do(func() { comment = client.Self.Comment })
	return comment
}
