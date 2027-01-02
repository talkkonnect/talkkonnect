package talkkonnect

import (
	"log"
	"math"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

// rxTalkerKeep is how long a talker stays in /uistatus after the last word.
const rxTalkerKeep = time.Hour

// UITalker is somebody who was heard: where, how loud, and if they talk now. Levels are as
// received, before the RX ALC and the volumes.
type UITalker struct {
	User       string  `json:"user"`
	Channel    string  `json:"channel"`
	Listened   bool    `json:"listened"` // heard by listening to their channel, not by being in it
	Talking    bool    `json:"talking"`
	Level      int     `json:"level"`      // peak now, 0-100, and 0 when not talking
	SpeechDBFS float64 `json:"speechDbfs"` // average speech in this or the last transmission, -96 for none
	SecondsAgo int     `json:"secondsAgo"`
	Volume     int     `json:"volume"` // how loud they are played, 0-200
}

type rxTalker struct {
	UITalker
	channelID    uint32
	lastHeard    time.Time
	speechFrames int
	speechPower  float64
}

var (
	rxTalkersMu sync.Mutex
	rxTalkers   = map[string]*rxTalker{}
)

// heardFrom tells in which channel a user is who is heard, and if that is by listening.
func heardFrom(client *gumble.Client, user *gumble.User) (id uint32, listened bool) {
	if client == nil {
		return 0, false
	}
	client.Do(func() {
		if user.Channel == nil || client.Self == nil {
			return
		}
		id = user.Channel.ID
		listened = user.Channel != client.Self.Channel && client.Self.IsListening(id)
	})
	return id, listened
}

// recordRXTalker measures one packet of a talker. A pause ends the transmission, and the
// average starts again with the next. Silence and hiss do not count for it.
func recordRXTalker(user, channel string, channelID uint32, listened bool, samples []int16) {
	if len(samples) == 0 {
		return
	}
	var sum float64
	for _, s := range samples {
		sum += float64(s) * float64(s)
	}
	power := sum / float64(len(samples))
	peak := pcmLevelPercent(samples)
	now := time.Now()

	rxTalkersMu.Lock()
	defer rxTalkersMu.Unlock()
	talker := rxTalkers[user]
	if talker == nil {
		talker = &rxTalker{}
		talker.User, talker.SpeechDBFS = user, powerToDBFS(0)
		rxTalkers[user] = talker
	}
	if now.Sub(talker.lastHeard) > rxALCOverGap {
		talker.speechFrames, talker.speechPower, talker.Level = 0, 0, 0
	}
	talker.Channel, talker.channelID, talker.Listened, talker.lastHeard = channel, channelID, listened, now
	// Falls slowly, so that a client which polls sees the peaks between its requests.
	talker.Level = max(peak, talker.Level*85/100)
	if powerToDBFS(power) > rxALCDefaultGateDBFS {
		talker.speechFrames++
		talker.speechPower += power
		talker.SpeechDBFS = round1(powerToDBFS(talker.speechPower / float64(talker.speechFrames)))
	}
}

// rxTalkersSnapshot returns who was heard, the most recent first, and the channels and users
// that are heard now.
func rxTalkersSnapshot() (talkers []UITalker, channels map[uint32]bool, users map[string]bool) {
	now := time.Now()
	channels, users = map[uint32]bool{}, map[string]bool{}
	rxTalkersMu.Lock()
	recent := make([]rxTalker, 0, len(rxTalkers))
	for name, talker := range rxTalkers {
		silent := now.Sub(talker.lastHeard)
		if silent > rxTalkerKeep {
			delete(rxTalkers, name)
			continue
		}
		t := *talker
		t.SecondsAgo = int(silent.Seconds())
		t.Volume = userVolume(name)
		if t.Talking = silent <= rxALCOverGap; t.Talking {
			channels[t.channelID], users[name] = true, true
		} else {
			t.Level = 0
		}
		recent = append(recent, t)
	}
	rxTalkersMu.Unlock()
	sort.Slice(recent, func(i, j int) bool { return recent[i].lastHeard.After(recent[j].lastHeard) })
	talkers = make([]UITalker, len(recent))
	for i := range recent {
		talkers[i] = recent[i].UITalker
	}
	return talkers, channels, users
}

// listeningVolumeSet is the volume set since the start plus one, or 0 for that of the config.
var listeningVolumeSet atomic.Int32

// listeningVolume is how loud channels are that are listened to, in percent of the joined one.
func listeningVolume() int {
	if set := listeningVolumeSet.Load(); set > 0 {
		return int(set - 1)
	}
	if set := Config().Global.Software.Settings.ListeningVolume; set != nil && *set >= 0 && *set <= 100 {
		return *set
	}
	return 100
}

// listeningGain makes the steps of the volume sound even, half is 12 dB less.
func listeningGain(listened bool) float32 {
	if !listened {
		return 1
	}
	return float32(math.Pow(float64(listeningVolume())/100, 2))
}

// cmdSetListeningVolume sets how loud channels are that are listened to. The joined channel
// stays as it is. It lasts until a restart.
func (b *Talkkonnect) cmdSetListeningVolume(value int) error {
	if value < 0 || value > 100 {
		return commandFailed("Listening volume %d%% is out of range, expected 0 to 100.", value)
	}
	listeningVolumeSet.Store(int32(value) + 1)
	log.Printf("info: Listening Volume Now At %d%%\n", value)
	sshRemoteReplyF("Listening volume now at %d%%\n", value)
	return nil
}
