package talkkonnect

import (
	"math"
	"testing"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

func TestTalkersAreMeasuredEach(t *testing.T) {
	rxTalkers = map[string]*rxTalker{}
	t.Cleanup(func() { rxTalkers = map[string]*rxTalker{} })
	for i := 0; i < 20; i++ {
		recordRXTalker("loud", "Lobby", 50, true, toneFrame(10000, i))
		recordRXTalker("soft", "Root", 0, false, toneFrame(1000, i))
		recordRXTalker("silent", "Root", 0, false, make([]int16, 480))
	}
	talkers, channels, users := rxTalkersSnapshot()
	got := map[string]UITalker{}
	for _, talker := range talkers {
		got[talker.User] = talker
	}
	if d := got["loud"].SpeechDBFS - got["soft"].SpeechDBFS; math.Abs(d-20) > 0.5 {
		t.Errorf("ten times as loud is %.1f dB more, want 20: %+v", d, got)
	}
	if l := got["loud"]; !l.Talking || !l.Listened || l.Channel != "Lobby" || l.Level < 45 || l.Level > 55 {
		t.Errorf("loud: %+v", l)
	}
	if s := got["silent"]; s.SpeechDBFS != -96 || s.Level != 0 {
		t.Errorf("silent: %+v", s)
	}
	if !channels[50] || !channels[0] || !users["soft"] {
		t.Errorf("talking: %v %v", channels, users)
	}

	rxTalkers["loud"].lastHeard = time.Now().Add(-5 * time.Second)
	rxTalkers["soft"].lastHeard = time.Now().Add(-2 * rxTalkerKeep)
	talkers, channels, _ = rxTalkersSnapshot()
	if len(talkers) != 2 || channels[50] {
		t.Errorf("later: %+v %v", talkers, channels)
	}
	last := talkers[1]
	if last.User != "loud" || last.Talking || last.Level != 0 || last.SecondsAgo != 5 || last.SpeechDBFS < -20 {
		t.Errorf("after talking: %+v", last)
	}
	// the average is that of one transmission
	recordRXTalker("loud", "Lobby", 50, true, toneFrame(100*10, 0))
	if got := rxTalkers["loud"].SpeechDBFS; got > -30 {
		t.Errorf("the next transmission still has the level of the last: %.1f", got)
	}
}

func TestHeardByListening(t *testing.T) {
	b := listenTest(t, gumble.PermissionListen)
	client := b.Client.Load()
	bob := &gumble.User{Name: "bob", Channel: client.Channels[50]}
	if id, listened := heardFrom(client, bob); id != 50 || listened {
		t.Errorf("without listening: %d %v", id, listened)
	}
	callHTTPAPI(b, "listenchannel&channel=Lobby")
	if _, listened := heardFrom(client, bob); !listened {
		t.Error("listening to the channel")
	}
	if _, listened := heardFrom(client, client.Self); listened {
		t.Error("the joined channel is not listened to")
	}
}

func TestListeningVolume(t *testing.T) {
	savedConfig := saveConfig()
	t.Cleanup(func() { setConfig(savedConfig); listeningVolumeSet.Store(0) })
	listeningVolumeSet.Store(0)
	doc := func(settings string) string {
		return `<document type="talkkonnect/xml"><global><software><settings>` + settings + `</settings><remotecontrol><http enabled="true">
			<command action="setlisteningvolume" funcparamname="value" message="Volume" enabled="true"/></http></remotecontrol></software></global></document>`
	}
	for settings, want := range map[string]int{"": 100, "<listeningvolume>0</listeningvolume>": 0, "<listeningvolume>40</listeningvolume>": 40, "<listeningvolume>140</listeningvolume>": 100} {
		useConfig(t, doc(settings))
		if got := listeningVolume(); got != want {
			t.Errorf("%q = %d, want %d", settings, got, want)
		}
	}
	b := &Talkkonnect{}
	if rec := callHTTPAPI(b, "setlisteningvolume&volume=50"); rec.Code != 200 || listeningVolume() != 50 {
		t.Errorf("set: %d %q, now %d", rec.Code, rec.Body, listeningVolume())
	}
	if on, own := listeningGain(true), listeningGain(false); on != 0.25 || own != 1 {
		t.Errorf("gain %v and %v in the joined channel", on, own)
	}
	callHTTPAPI(b, "setlisteningvolume&volume=0")
	if listeningGain(true) != 0 {
		t.Error("0 is not silent")
	}
	if rec := callHTTPAPI(b, "setlisteningvolume&volume=101"); rec.Code != 400 {
		t.Errorf("101: %d", rec.Code)
	}
	if q := b.cliAPIQuery("setlisteningvolume 30"); q.APIVolume != 30 || !q.APIVolumeSet {
		t.Errorf("cli: %+v", q)
	}
}
