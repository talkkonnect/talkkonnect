package talkkonnect

import (
	"log"
	"strconv"
	"strings"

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
func (b *Talkkonnect) cmdSendVoiceTargets(targetID uint32) {

	// Target 0 is not a registerable Mumble slot, it is the "talk normally to the
	// joined channel" state, so it never appears under <voicetargets>.
	if targetID == 0 {
		b.clearVoiceTarget("Voice Target Cleared, Broadcasting To Channel")
		return
	}

	if !IsConnected || b.Client == nil {
		log.Println("warn: Not Connected, Cannot Set Voice Target")
		sshRemoteReplyF("Not connected to Mumble; cannot set a voice target.\n")
		return
	}

	accountIndex := voiceTargetConfigAccountIndex()
	if accountIndex < 0 {
		return
	}
	var users []string
	var channels []voiceTargetChannel
	for _, target := range Config.Accounts.Account[accountIndex].Voicetargets.ID {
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
	if len(users) == 0 && len(channels) == 0 {
		log.Printf("warn: Voice Target %v Has No Users or Channels Configured\n", targetID)
		return
	}
	b.applyVoiceTarget(targetID, users, channels)
}

// applyVoiceTarget points transmitted audio at all the given users and channels. They
// have to go to the server in one message, since each message replaces what the slot held
// before. Those that are not on the server are left out.
func (b *Talkkonnect) applyVoiceTarget(targetID uint32, users []string, channels []voiceTargetChannel) {
	if targetID == 0 || targetID > voiceTargetMaxID {
		log.Printf("error: Invalid Voice Target ID %v\n", targetID)
		return
	}

	target := &gumble.VoiceTarget{ID: targetID}
	var names, missing []string
	usersFound, onlyRoot := 0, true

	for _, name := range users {
		user := findMumbleUser(b.Client, name)
		if user == nil {
			missing = append(missing, name)
			continue
		}
		target.AddUser(user)
		names = append(names, name)
		usersFound++
		onlyRoot = false
	}

	root := mumbleChannelByID(b.Client, 0)
	for _, wanted := range channels {
		// Find only looks below the root channel
		channel := root
		if root == nil || wanted.Name != root.Name {
			channel = findMumbleChannel(b.Client, wanted.Name)
			onlyRoot = onlyRoot && channel == nil
		}
		if channel == nil {
			missing = append(missing, wanted.Name)
			continue
		}
		target.AddChannel(channel, wanted.Recursive, wanted.Links, wanted.Group)
		names = append(names, channel.Name)
	}

	if len(missing) > 0 {
		log.Printf("warn: Voice Target %v: Not on the Server: %v\n", targetID, strings.Join(missing, ", "))
		sshRemoteReplyF("Voice target %d: not on the server right now: %s.\n", targetID, strings.Join(missing, ", "))
	}

	if len(names) == 0 {
		// Staying on the target selected before would send this to the wrong people. It
		// is not released on the server, an announcement may only be borrowing it.
		b.Client.VoiceTarget = nil
		ClearUIVoiceTarget()
		GPIOOutPin("voicetarget", "off")
		b.sevenSegment("voicetarget", "0")
		log.Printf("warn: Voice Target %v Has Nobody to Talk to, Broadcasting To Channel\n", targetID)
		sshRemoteReplyF("Voice target %d has nobody to talk to, broadcasting to the channel.\n", targetID)
		return
	}

	b.Client.Send(target)
	b.Client.VoiceTarget = target
	log.Printf("debug: Voice Target %v Set to %v\n", targetID, strings.Join(names, ", "))

	kind := "mixed"
	switch usersFound {
	case 0:
		kind = "channel"
	case len(names):
		kind = "user"
	}
	RecordUIVoiceTarget(targetID, kind, names...)
	b.sevenSegment("voicetarget", strconv.Itoa(int(targetID)))
	if onlyRoot {
		GPIOOutPin("voicetarget", "off")
	} else {
		GPIOOutPin("voicetarget", "on")
	}
}

// clearVoiceTarget drops whatever voice target is selected so transmitted audio
// goes back to the joined channel, and puts the LED, seven segment display and
// /uistatus telemetry back in step. Shared by voicetargetset 0 and whisperclear,
// which differ only in the line they log and report.
func (b *Talkkonnect) clearVoiceTarget(message string) {
	if IsConnected && b.Client != nil {
		// Re-registering the slot with no entries releases it on the server, so a
		// stale registration cannot come back to life. IDs outside 1..30 are not
		// real slots (31 is gumble's loopback target) and must not be sent.
		if vt := b.Client.VoiceTarget; vt != nil && vt.ID >= 1 && vt.ID <= 30 {
			b.Client.Send(&gumble.VoiceTarget{ID: vt.ID})
		}
		// A nil client target makes gumble transmit on target 0, normal talking.
		b.Client.VoiceTarget = nil
	}

	ClearUIVoiceTarget()
	GPIOOutPin("voicetarget", "off")
	b.sevenSegment("voicetarget", "0")
	log.Println("info: " + message)
	sshRemoteReplyF("%s.\n", message)
}
