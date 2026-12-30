package talkkonnect

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/talkkonnect/gopus"
	"github.com/talkkonnect/gumble/gumble"
)

// replayTest returns an empty store with <replay> enabled. What is played goes to the
// channel; it "plays" until something is received from release.
func replayTest(t *testing.T) (b *Talkkonnect, played chan []byte, release chan error) {
	restoreConfig(t)
	Config().Global.Software.Settings.Replay = ReplayConfig{Enabled: true}
	savedOutput := replayOutput
	savedMuted := replaySpeakerIsMuted
	savedReceiving := ReceivingVoice.Load()
	played, release = make(chan []byte, 10), make(chan error)
	replayOutput = func(ctx context.Context, wav []byte) error {
		played <- wav
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-release:
			return err
		}
	}
	replaySpeakerIsMuted = func() bool { return false }
	ReceivingVoice.Store(false)
	clearReplay()
	t.Cleanup(func() {
		clearReplay()
		replayOutput = savedOutput
		replaySpeakerIsMuted = savedMuted
		ReceivingVoice.Store(savedReceiving)
	})
	return &Talkkonnect{}, played, release
}

func clearReplay() {
	globalReplay.stop()
	globalReplay.mu.Lock()
	defer globalReplay.mu.Unlock()
	globalReplay.calls = nil
}

func addCall(user string, missed bool) *replayCall {
	call := &replayCall{user: user, channel: "Root", start: time.Now(), last: time.Now().Add(-time.Minute),
		packets: [][]byte{{1}}, bytes: 1, duration: time.Second, missed: missed}
	globalReplay.mu.Lock()
	defer globalReplay.mu.Unlock()
	globalReplay.calls = append(globalReplay.calls, call)
	return call
}

func waitReplay(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timed out: ", what)
		}
	}
}

func nowPlaying() string {
	globalReplay.mu.Lock()
	defer globalReplay.mu.Unlock()
	if globalReplay.current == nil {
		return ""
	}
	return globalReplay.current.user
}

func TestReplayStoresCallsFromTheStream(t *testing.T) {
	replayTest(t)
	encoder, err := gopus.NewEncoder(gumble.AudioSampleRate, 1, gopus.Voip)
	if err != nil {
		t.Fatal(err)
	}
	stream := make(chan *gumble.AudioPacket)
	globalReplay.OnAudioStream(&gumble.AudioStreamEvent{User: &gumble.User{Name: "alice", Channel: &gumble.Channel{Name: "Lobby"}}, C: stream})
	send := func(frames int) {
		for i := 0; i < frames; i++ {
			pcm := make([]int16, 960)
			for j := range pcm {
				pcm[j] = int16(8000 * math.Sin(2*math.Pi*500*float64(i*960+j)/gumble.AudioSampleRate))
			}
			payload, err := encoder.Encode(pcm, 960, 1000)
			if err != nil {
				t.Fatal(err)
			}
			stream <- &gumble.AudioPacket{AudioBuffer: pcm, OpusPayload: payload}
		}
	}
	send(50)
	time.Sleep(20 * time.Millisecond)
	if got := replayUISnapshot().Calls; got != 0 {
		t.Errorf("%d calls while the first is still going on", got)
	}
	time.Sleep(replayCallGap + 50*time.Millisecond)
	send(10)
	waitReplay(t, "second call", func() bool {
		globalReplay.mu.Lock()
		defer globalReplay.mu.Unlock()
		return len(globalReplay.calls) == 2 && len(globalReplay.calls[1].packets) == 10
	})
	close(stream)

	call := globalReplay.calls[0]
	if call.user != "alice" || call.channel != "Lobby" || call.duration != time.Second {
		t.Errorf("got %v", call)
	}
	wav := replayWAV(call.packets, 0.5)
	if len(wav) != 44+2*gumble.AudioSampleRate || !bytes.HasPrefix(wav, []byte("RIFF")) || binary.LittleEndian.Uint32(wav[40:]) != uint32(len(wav)-44) {
		t.Fatalf("bad WAV of %d bytes", len(wav))
	}
	want := powerToDBFS(4000 * 4000 / 2)
	if got := rmsDB(pcmFromBytes(wav[44:])); math.Abs(got-want) > 1 {
		t.Errorf("replayed at %.1f dBFS, want %.1f", got, want)
	}
}

func TestReplayLastGoesBackWhilePlaying(t *testing.T) {
	b, played, release := replayTest(t)
	b.cmdReplayLast() // nothing there
	addCall("first", false)
	addCall("second", false)
	for _, want := range []string{"second", "first", "first"} {
		b.cmdReplayLast()
		<-played
		if got := nowPlaying(); got != want {
			t.Fatalf("plays %q, want %q", got, want)
		}
	}
	release <- nil
	waitReplay(t, "end", func() bool { return !globalReplay.playing.Load() })
	b.cmdReplayLast()
	<-played
	if got := nowPlaying(); got != "second" {
		t.Errorf("plays %q after the end, want the last call", got)
	}
}

func TestReplayMissed(t *testing.T) {
	b, played, release := replayTest(t)
	addCall("one", true)
	addCall("heard", false)
	addCall("two", true)
	b.cmdReplayMissed()
	<-played
	if got := nowPlaying(); got != "one" {
		t.Fatalf("plays %q first", got)
	}
	release <- nil
	<-played
	if got, missed := nowPlaying(), replayUISnapshot().Missed; got != "two" || missed != 1 {
		t.Fatalf("plays %q, %d missed", got, missed)
	}
	interruptReplay() // somebody speaks
	waitReplay(t, "interruption", func() bool { return nowPlaying() == "" })
	if status := replayUISnapshot(); status.Missed != 1 || status.Playing || status.Calls != 3 {
		t.Errorf("after the interruption: %+v", status)
	}
	b.cmdReplayMissed()
	<-played
	release <- errors.New("no player")
	waitReplay(t, "failure", func() bool { return nowPlaying() == "" })
	if replayUISnapshot().Missed != 1 {
		t.Error("a call that could not be played counts as heard")
	}
}

func TestReplayMarksCallsMissedWhileMuted(t *testing.T) {
	replayTest(t)
	replaySpeakerIsMuted = func() bool { return true }
	globalReplay.add(nil, &gumble.User{Name: "alice"}, &gumble.AudioPacket{OpusPayload: []byte{1}})
	waitReplay(t, "missed", func() bool {
		globalReplay.mu.Lock()
		defer globalReplay.mu.Unlock()
		return globalReplay.calls[0].missed
	})
}

func TestReplayRefused(t *testing.T) {
	for name, set := range map[string]func(*Talkkonnect){
		"disabled":     func(*Talkkonnect) { Config().Global.Software.Settings.Replay.Enabled = false },
		"transmitting": func(b *Talkkonnect) { b.IsTransmitting.Store(true) },
		"receiving":    func(*Talkkonnect) { ReceivingVoice.Store(true) },
		"muted":        func(*Talkkonnect) { replaySpeakerIsMuted = func() bool { return true } },
	} {
		t.Run(name, func(t *testing.T) {
			b, played, _ := replayTest(t)
			addCall("alice", true)
			set(b)
			b.cmdReplayLast()
			b.cmdReplayMissed()
			if globalReplay.playing.Load() || len(played) > 0 {
				t.Error("plays")
			}
		})
	}
}

func TestReplayLimits(t *testing.T) {
	replayTest(t)
	config := ReplayConfig{Enabled: true, MaxCalls: 3}
	for _, name := range []string{"a", "b", "c", "d"} {
		addCall(name, false)
	}
	trim := func(config ReplayConfig) string {
		globalReplay.mu.Lock()
		defer globalReplay.mu.Unlock()
		globalReplay.trim(config.withDefaults())
		var names []string
		for _, call := range globalReplay.calls {
			names = append(names, call.user)
		}
		return strings.Join(names, "")
	}
	if got := trim(config); got != "bcd" {
		t.Errorf("maxcalls keeps %q", got)
	}
	globalReplay.calls[1].duration = 50 * time.Second
	globalReplay.calls[2].duration = 9 * time.Second
	config.KeepMinutes = 1
	if got := trim(config); got != "bcd" { // exactly a minute
		t.Errorf("keepminutes keeps %q", got)
	}
	globalReplay.calls[2].duration = 10 * time.Second
	if got := trim(config); got != "cd" {
		t.Errorf("keepminutes keeps %q", got)
	}
	globalReplay.calls[1].bytes = replayMaxBytes + 1
	if got := trim(config); got != "d" {
		t.Errorf("the size limit keeps %q", got)
	}
}

func TestReplayIgnoresIgnoredUsers(t *testing.T) {
	replayTest(t)
	Config().Global.Software.IgnoreUser.IgnoreUserEnabled = true
	Config().Global.Software.IgnoreUser.IgnoreUserRegex = "^bot"
	if globalReplay.add(nil, &gumble.User{Name: "bot1"}, &gumble.AudioPacket{OpusPayload: []byte{1}}) != nil {
		t.Error("keeps the call of an ignored user")
	}
}
