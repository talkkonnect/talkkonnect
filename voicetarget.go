package talkkonnect

import (
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/talkkonnect/gumble/gumble"
)

type voiceTargetChannel struct {
	Name      string
	Recursive bool
	Links     bool
	Group     string
}

// cmdSendVoiceTargets selects a target configured under <voicetargets>. Entries that
// share an id are merged.
func (b *Talkkonnect) cmdSendVoiceTargets(targetID uint32) error {

	// Target 0 is not a registerable Mumble slot, it is the "talk normally to the
	// joined channel" state, so it never appears under <voicetargets>.
	if targetID == 0 {
		b.clearVoiceTarget("Voice Target Cleared, Broadcasting To Channel")
		return nil
	}

	if !IsConnected.Load() || b.Client.Load() == nil {
		log.Println("warn: Not Connected, Cannot Set Voice Target")
		return commandFailed("Not connected to Mumble; cannot set a voice target.")
	}

	accountIndex := configAccountIndex()
	if accountIndex < 0 {
		return nil
	}
	var users []string
	var channels []voiceTargetChannel
	for _, target := range Config().Accounts.Account[accountIndex].Voicetargets.ID {
		if target.Value != targetID {
			continue
		}
		users = append(users, target.Users.User...)
		for _, channel := range target.Channels.Channel {
			if channel.Name != "" {
				channels = append(channels, voiceTargetChannel{channel.Name, channel.Recursive, channel.Links, channel.Group})
			}
		}
	}
	if targetID <= voiceTargetMaxID && len(users) == 0 && len(channels) == 0 {
		log.Printf("warn: Voice Target %v Has No Users or Channels Configured\n", targetID)
		return commandFailed("Voice target %d has no users or channels configured, nothing changed.", targetID)
	}
	b.applyVoiceTarget(targetID, users, channels)
	return nil
}

// voiceTargetRequest is a voice target as asked for, by name.
type voiceTargetRequest struct {
	ID       uint32
	Users    []string
	Channels []voiceTargetChannel
}

var (
	// voiceTargetMu makes selecting a target and refreshing it, which gumble's goroutine
	// does, take turns.
	voiceTargetMu sync.Mutex
	// activeVoiceTarget is the request behind the target now in use.
	activeVoiceTarget voiceTargetRequest
)

// resolvedVoiceTarget is a request matched with what is on the server now.
type resolvedVoiceTarget struct {
	target         *gumble.VoiceTarget
	names, missing []string
	kind           string
	onlyRoot       bool
}

func resolveVoiceTarget(client *gumble.Client, request voiceTargetRequest) resolvedVoiceTarget {
	out := resolvedVoiceTarget{target: &gumble.VoiceTarget{ID: request.ID}, onlyRoot: true}

	for _, name := range request.Users {
		user := findMumbleUser(client, name)
		if user == nil {
			out.missing = append(out.missing, name)
			continue
		}
		out.target.AddUser(user)
		out.names = append(out.names, name)
		out.onlyRoot = false
	}
	usersFound := len(out.names)

	for _, wanted := range request.Channels {
		channel := findVoiceTargetChannel(client, wanted.Name)
		if channel == nil {
			out.missing = append(out.missing, wanted.Name)
			continue
		}
		out.target.AddChannel(channel, wanted.Recursive, wanted.Links, wanted.Group)
		out.names = append(out.names, channel.Name)
		out.onlyRoot = out.onlyRoot && channel.IsRoot()
	}

	switch usersFound {
	case 0:
		out.kind = "channel"
	case len(out.names):
		out.kind = "user"
	default:
		out.kind = "mixed"
	}
	return out
}

// findVoiceTargetChannel finds a channel by its plain name, when it is the root channel
// or directly below it, or by its path, as in "Root/Ops/North" or "Ops/North".
func findVoiceTargetChannel(client *gumble.Client, name string) (channel *gumble.Channel) {
	client.Do(func() {
		root := client.Channels[0]
		if root == nil {
			return
		}
		if name == root.Name {
			channel = root
			return
		}
		// first as it is, a channel name may contain a slash itself
		if channel = root.Find(name); channel != nil {
			return
		}
		var path []string
		for _, part := range strings.Split(name, "/") {
			if part = strings.TrimSpace(part); part != "" {
				path = append(path, part)
			}
		}
		if len(path) == 0 {
			return
		}
		if channel = root.Find(path...); channel == nil && (path[0] == root.Name || path[0] == "Root") {
			channel = root.Find(path[1:]...)
		}
	})
	return channel
}

// applyVoiceTarget points transmitted audio at all the given users and channels. They
// have to go to the server in one message, since each message replaces what the slot held
// before. Those that are not on the server are left out until they appear.
func (b *Talkkonnect) applyVoiceTarget(targetID uint32, users []string, channels []voiceTargetChannel) {
	if targetID == 0 || targetID > voiceTargetMaxID {
		log.Printf("error: Invalid Voice Target ID %v, It Must Be 1 to %v\n", targetID, voiceTargetMaxID)
		sshRemoteReplyF("%d is not a usable voice target, it must be 1 to %d.\n", targetID, voiceTargetMaxID)
		return
	}

	// Sent after unlocking: a console that is stuck must not hold up gumble's goroutine.
	var reply strings.Builder
	defer func() {
		if reply.Len() > 0 {
			sshRemoteReplyF("%s", reply.String())
		}
	}()
	voiceTargetMu.Lock()
	defer voiceTargetMu.Unlock()

	request := voiceTargetRequest{targetID, users, channels}
	resolved := resolveVoiceTarget(b.Client.Load(), request)

	if len(resolved.missing) > 0 {
		missing := strings.Join(resolved.missing, ", ")
		log.Printf("warn: Voice Target %v: Not on the Server: %v\n", targetID, missing)
		fmt.Fprintf(&reply, "Voice target %d: not on the server right now: %s.\n", targetID, missing)
	}

	if len(resolved.names) == 0 {
		// Staying on the target selected before would send this to the wrong people. It
		// is not released on the server, an announcement may only be borrowing it.
		b.Client.Load().VoiceTarget.Store(nil)
		activeVoiceTarget = voiceTargetRequest{}
		ClearUIVoiceTarget()
		GPIOOutPin("voicetarget", "off")
		b.sevenSegment("voicetarget", "0")
		log.Printf("warn: Voice Target %v Has Nobody to Talk to, Broadcasting To Channel\n", targetID)
		fmt.Fprintf(&reply, "Voice target %d has nobody to talk to, broadcasting to the channel.\n", targetID)
		return
	}

	b.Client.Load().Send(resolved.target)
	b.Client.Load().VoiceTarget.Store(resolved.target)
	activeVoiceTarget = request
	log.Printf("debug: Voice Target %v Set to %v\n", targetID, strings.Join(resolved.names, ", "))

	RecordUIVoiceTarget(targetID, resolved.kind, resolved.names...)
	b.sevenSegment("voicetarget", strconv.Itoa(int(targetID)))
	if resolved.onlyRoot {
		GPIOOutPin("voicetarget", "off")
	} else {
		GPIOOutPin("voicetarget", "on")
	}
}

// refreshVoiceTarget registers the target in use again after its users or channels came,
// went or were renamed. The server knows them by session, which is a new one each time
// somebody connects. When nobody is left the target stays selected, since what was meant
// for a few must not suddenly go to the whole channel.
func (b *Talkkonnect) refreshVoiceTarget() {
	voiceTargetMu.Lock()
	defer voiceTargetMu.Unlock()
	b.refreshVoiceTargetLocked()
}

func (b *Talkkonnect) refreshVoiceTargetLocked() {
	if b.Client.Load() == nil || b.Client.Load().VoiceTarget.Load() == nil || b.Client.Load().VoiceTarget.Load().ID != activeVoiceTarget.ID {
		return
	}
	resolved := resolveVoiceTarget(b.Client.Load(), activeVoiceTarget)
	b.Client.Load().Send(resolved.target)
	RecordUIVoiceTarget(activeVoiceTarget.ID, resolved.kind, resolved.names...)
	if len(resolved.names) == 0 {
		log.Printf("warn: Nobody of Voice Target %v Is on the Server Anymore\n", activeVoiceTarget.ID)
		return
	}
	log.Printf("info: Voice Target %v Now Reaches %v\n", activeVoiceTarget.ID, strings.Join(resolved.names, ", "))
}

// voiceTargetUserChanged keeps the target in use up to date with the users on the server.
func (b *Talkkonnect) voiceTargetUserChanged(e *gumble.UserChangeEvent) {
	const relevant = gumble.UserChangeConnected | gumble.UserChangeDisconnected | gumble.UserChangeName
	if e.User == nil || e.Type&relevant == 0 {
		return
	}
	voiceTargetMu.Lock()
	defer voiceTargetMu.Unlock()
	// The name somebody had before is not known here, so any change of name counts. gumble
	// reports one for everybody who connects too.
	renamed := e.Type.Has(gumble.UserChangeName) && !e.Type.Has(gumble.UserChangeConnected)
	if len(activeVoiceTarget.Users) > 0 && (renamed || slices.Contains(activeVoiceTarget.Users, e.User.Name)) {
		b.refreshVoiceTargetLocked()
	}
}

// voiceTargetChannelChanged does the same for the channels.
func (b *Talkkonnect) voiceTargetChannelChanged(e *gumble.ChannelChangeEvent) {
	const relevant = gumble.ChannelChangeCreated | gumble.ChannelChangeRemoved | gumble.ChannelChangeMoved | gumble.ChannelChangeName
	if e.Type&relevant == 0 {
		return
	}
	voiceTargetMu.Lock()
	defer voiceTargetMu.Unlock()
	if len(activeVoiceTarget.Channels) > 0 {
		b.refreshVoiceTargetLocked()
	}
}

// borrowVoiceTarget returns a func that puts the target now in use back, for an
// announcement that goes somewhere else.
func (b *Talkkonnect) borrowVoiceTarget() (restore func()) {
	voiceTargetMu.Lock()
	defer voiceTargetMu.Unlock()
	client, target, request, ui := b.Client.Load(), b.Client.Load().VoiceTarget.Load(), activeVoiceTarget, uiVoiceTargetSnapshot()

	return func() {
		voiceTargetMu.Lock()
		defer voiceTargetMu.Unlock()
		if b.Client.Load() != client {
			return // reconnected meanwhile, the server has forgotten the target
		}
		client.VoiceTarget.Store(target)
		activeVoiceTarget = request
		restoreUIVoiceTarget(ui)
		if target == nil {
			GPIOOutPin("voicetarget", "off")
			return
		}
		GPIOOutPin("voicetarget", "on")
		b.refreshVoiceTargetLocked() // somebody may have come or gone in the meantime
	}
}

// useJoinedChannel sends audio to the joined channel until a borrowed target is restored.
func (b *Talkkonnect) useJoinedChannel() {
	voiceTargetMu.Lock()
	defer voiceTargetMu.Unlock()
	b.Client.Load().VoiceTarget.Store(nil)
}

// clearVoiceTarget drops whatever voice target is selected so transmitted audio
// goes back to the joined channel, and puts the LED, seven segment display and
// /uistatus telemetry back in step. Shared by voicetargetset 0 and whisperclear,
// which differ only in the line they log and report.
func (b *Talkkonnect) clearVoiceTarget(message string) {
	defer sshRemoteReplyF("%s.\n", message) // after unlocking, see applyVoiceTarget
	voiceTargetMu.Lock()
	defer voiceTargetMu.Unlock()
	activeVoiceTarget = voiceTargetRequest{}
	if IsConnected.Load() && b.Client.Load() != nil {
		// Re-registering the slot with no entries releases it on the server, so a
		// stale registration cannot come back to life. IDs outside 1..30 are not
		// real slots (31 is gumble's loopback target) and must not be sent.
		if vt := b.Client.Load().VoiceTarget.Load(); vt != nil && vt.ID >= 1 && vt.ID <= 30 {
			b.Client.Load().Send(&gumble.VoiceTarget{ID: vt.ID})
		}
		// A nil client target makes gumble transmit on target 0, normal talking.
		b.Client.Load().VoiceTarget.Store(nil)
	}

	ClearUIVoiceTarget()
	GPIOOutPin("voicetarget", "off")
	b.sevenSegment("voicetarget", "0")
	log.Println("info: " + message)
}
