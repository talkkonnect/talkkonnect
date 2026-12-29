package talkkonnect

import (
	"sync"

	"github.com/talkkonnect/gumble/gumble"
)

// gumble updates its user and channel maps on its own goroutine whenever the server
// reports a change. Reading one of them at the same moment is a fatal error in Go that
// cannot be recovered from, so everything outside gumble's callbacks has to go through
// Client.Do. Do not log or write to a console inside it: that would hold up all
// incoming traffic.

func findMumbleChannel(client *gumble.Client, names ...string) (channel *gumble.Channel) {
	client.Do(func() { channel = client.Channels.Find(names...) })
	return channel
}

func mumbleChannelByID(client *gumble.Client, id uint32) (channel *gumble.Channel) {
	client.Do(func() { channel = client.Channels[id] })
	return channel
}

func findMumbleUser(client *gumble.Client, name string) (user *gumble.User) {
	client.Do(func() { user = client.Users.Find(name) })
	return user
}

// accessableChannelMu guards AccessableChannelMap, which gumble's goroutine fills.
var accessableChannelMu sync.RWMutex

func setAccessableChannel(id uint32, name string) {
	accessableChannelMu.Lock()
	defer accessableChannelMu.Unlock()
	AccessableChannelMap[int(id)] = name
}

func forgetAccessableChannel(id uint32) {
	accessableChannelMu.Lock()
	defer accessableChannelMu.Unlock()
	delete(AccessableChannelMap, int(id))
}

func accessableChannel(id uint32) (name string, found bool) {
	accessableChannelMu.RLock()
	defer accessableChannelMu.RUnlock()
	name, found = AccessableChannelMap[int(id)]
	return name, found
}
