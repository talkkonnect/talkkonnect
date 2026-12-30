package talkkonnect

import (
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

// channelRoster knows who else is in the channel, to tell who enters and leaves it. Only
// gumble's goroutine uses it, but that is another one after a reconnect.
type channelRoster struct {
	mu      sync.Mutex
	client  *gumble.Client
	channel uint32
	others  map[uint32]bool // by session
}

var roster channelRoster

type rosterChange int

const (
	rosterSame   rosterChange = iota
	rosterMoved               // talkkonnect itself is in another channel now, or has just connected
	rosterJoined              // the user entered the channel
	rosterLeft
)

// update takes the present state of the client. The user is the one that changed, or nil.
func (r *channelRoster) update(client *gumble.Client, user *gumble.User, disconnected bool) rosterChange {
	r.mu.Lock()
	defer r.mu.Unlock()
	self := client.Self
	if self == nil || self.Channel == nil {
		return rosterSame
	}
	if r.client != client || r.channel != self.Channel.ID {
		r.client, r.channel = client, self.Channel.ID
		r.others = make(map[uint32]bool)
		for session := range self.Channel.Users {
			if session != self.Session {
				r.others[session] = true
			}
		}
		return rosterMoved
	}
	if user == nil || user == self {
		return rosterSame
	}
	here := !disconnected && user.Channel == self.Channel
	if here == r.others[user.Session] {
		return rosterSame
	}
	if here {
		r.others[user.Session] = true
		return rosterJoined
	}
	delete(r.others, user.Session)
	return rosterLeft
}

// showParticipants puts how many are in the channel on the output and the screens.
func showParticipants(client *gumble.Client) {
	channel := client.Self.Channel
	if count := len(channel.Users); count > 1 {
		GPIOOutPin("participants", "on")
	} else {
		GPIOOutPin("participants", "off")
	}
	if Config().Global.Hardware.TargetBoard != "rpi" {
		return
	}
	text := "(" + strconv.Itoa(len(channel.Users)) + ")" + channel.Name
	if LCDEnabled {
		showLCD("Online/RX", text, "nil", "nil")
	}
	if OLEDEnabled {
		oledDisplay(false, 0, OLEDStartColumn, "Online/RX") //b.Name
		oledDisplay(false, 1, OLEDStartColumn, text)
		oledDisplay(false, 6, OLEDStartColumn, "Please Visit")
		oledDisplay(false, 7, OLEDStartColumn, "www.talkkonnect.com")
	}
}

// arrival is somebody entering or leaving the channel, to be announced.
type arrival struct {
	name string
	what string // as it is spoken
}

const (
	hasJoined       = "Joined Channel"
	hasLeft         = "Left Channel"
	hasDisconnected = "Disconnected"

	maxSpokenNames = 3
)

var arrivals struct {
	mu      sync.Mutex
	waiting []arrival
}

// announceArrival announces it after what is being played now. Who comes or goes until then
// is announced together, so that a whole group does not take forever.
func (b *Talkkonnect) announceArrival(name, what string) {
	arrivals.mu.Lock()
	arrivals.waiting = append(arrivals.waiting, arrival{name, what})
	first := len(arrivals.waiting) == 1
	arrivals.mu.Unlock()
	if first {
		afterEarlierMessages(func() {
			arrivals.mu.Lock()
			waiting := arrivals.waiting
			arrivals.waiting = nil
			arrivals.mu.Unlock()
			b.playArrivals(waiting)
		})
	}
}

func (b *Talkkonnect) playArrivals(waiting []arrival) {
	names := make(map[string][]string)
	for _, a := range waiting {
		names[a.what] = append(names[a.what], a.name)
	}
	play := func(event string) {
		// always to the end, or the next one would play at the same time
		if sound := findEventSound(event); sound.Enabled {
			if volume, err := strconv.Atoi(sound.Volume); err == nil {
				localMediaPlayer(sound.FileName, volume, true, 0, 1)
			}
		}
	}
	if len(names[hasJoined]) > 0 {
		play("joinedchannel")
	}
	if len(names[hasLeft])+len(names[hasDisconnected]) > 0 {
		play("leftchannel")
	}

	config := &Config().Global.Software
	for _, tts := range config.TTS.Sound {
		if !tts.Enabled {
			continue
		}
		switch tts.Action {
		case "leftjoinedchannel":
			if tts.File != "" && config.TTS.Enabled {
				localMediaPlayer(tts.File, config.TTS.Volumelevel, true, 0, 1)
			}
		case "participants":
			for _, what := range []string{hasJoined, hasLeft, hasDisconnected} {
				if text := arrivalText(names[what], what); text != "" {
					b.Speak(text, "local", config.TTS.Volumelevel, 0, 1, ttsLanguageForMessage(text))
				}
			}
		}
	}
}

func arrivalText(names []string, what string) string {
	switch n := len(names); {
	case n == 0:
		return ""
	case n == 1:
		return names[0] + " Has " + what + " "
	case n > maxSpokenNames:
		return fmt.Sprintf("%d Users Have %s ", n, what)
	default:
		return strings.Join(names[:n-1], ", ") + " and " + names[n-1] + " Have " + what + " "
	}
}

// channelUserChanged shows and announces who enters and leaves the channel.
func (b *Talkkonnect) channelUserChanged(e *gumble.UserChangeEvent) {
	disconnected := e.Type.Has(gumble.UserChangeDisconnected)
	change := roster.update(e.Client, e.User, disconnected)
	if change == rosterSame {
		return
	}
	showParticipants(e.Client)
	if change == rosterMoved {
		return
	}

	what, short := hasJoined, "Joined "
	switch {
	case e.Type.Has(gumble.UserChangeBanned):
		what, short = hasDisconnected, "Ban "
	case e.Type.Has(gumble.UserChangeKicked):
		what, short = hasDisconnected, "Kick "
	case disconnected:
		what, short = hasDisconnected, "Disconn "
	case change == rosterLeft:
		what, short = hasLeft, "Left "
	case e.Type.Has(gumble.UserChangeConnected):
		short = "Conn "
	}
	log.Printf("info: Channel %v User %v Has %v\n", e.Client.Self.Channel.Name, e.User.Name, what)
	name := displayText(e.User.Name)
	joinedLeftScreen(name, short+time.Now().Format("15:04:05"))
	if name == "" {
		name = "Somebody"
	}
	b.announceArrival(name, what)
}

// logRemoval logs who was kicked or banned, by whom and why.
func logRemoval(e *gumble.UserChangeEvent) {
	what := "Kicked"
	if e.Type.Has(gumble.UserChangeBanned) {
		what = "Banned"
	} else if !e.Type.Has(gumble.UserChangeKicked) {
		return
	}
	by, reason := "the Server", "None Given"
	if e.Actor != nil {
		by = e.Actor.Name
	}
	if e.String != "" {
		reason = e.String
	}
	who := "User " + e.User.Name
	if e.User == e.Client.Self {
		who = "talkkonnect"
	}
	log.Printf("warn: %v Was %v by %v, Reason: %v\n", who, what, by, reason)
}
