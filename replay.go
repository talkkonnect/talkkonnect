/*
 * talkkonnect headless mumble client/gateway with lcd screen and channel control
 * Copyright (C) 2018-2019, Suvir Kumar <suvir@talkkonnect.com>
 *
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at http://mozilla.org/MPL/2.0/.
 */

package talkkonnect

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/talkkonnect/gopus"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/volume-go"
)

// The <replay> section: the calls received last are kept in memory, as the Opus packets they
// came in, and can be heard again on the speaker. A call that came while the speaker was muted
// is a missed one. Nothing is written to disk; that is what <audiorecordfunction> is for.

const (
	replayDefaultKeepMinutes = 10
	replayDefaultMaxCalls    = 50
	replayDefaultVolume      = 100
	replayMaxBytes           = 16 << 20
	replayCallGap            = time.Second     // of silence, ends a call
	replayMaxCall            = 2 * time.Minute // longer ones are kept in parts
	replayPause              = 500 * time.Millisecond
)

type ReplayConfig struct {
	Enabled     bool `xml:"enabled,attr"`
	KeepMinutes int  `xml:"keepminutes,attr"`
	MaxCalls    int  `xml:"maxcalls,attr"`
	Volume      int  `xml:"volume,attr"`
}

// withDefaults fills in what the config leaves out or gives as 0.
func (c ReplayConfig) withDefaults() ReplayConfig {
	if c.KeepMinutes <= 0 {
		c.KeepMinutes = replayDefaultKeepMinutes
	}
	if c.MaxCalls <= 0 {
		c.MaxCalls = replayDefaultMaxCalls
	}
	if c.Volume <= 0 {
		c.Volume = replayDefaultVolume
	}
	c.Volume = min(c.Volume, 100)
	return c
}

type replayCall struct {
	user, channel string
	start, last   time.Time
	packets       [][]byte
	bytes         int
	duration      time.Duration
	missed        bool
}

func (c *replayCall) String() string {
	missed := ""
	if c.missed {
		missed = ", missed"
	}
	return fmt.Sprintf("%s %s in %s, %.1f s%s", c.start.Format("15:04:05"), c.user, c.channel, c.duration.Seconds(), missed)
}

// ended is false while more may be added to the call.
func (c *replayCall) ended() bool { return time.Since(c.last) >= replayCallGap }

type replayStore struct {
	startMu  sync.Mutex // one replay is started at a time
	mu       sync.Mutex
	calls    []*replayCall // oldest first
	attached bool

	// what is playing now
	cancel  context.CancelFunc
	done    chan struct{}
	playing atomic.Bool
	current *replayCall
	missed  bool // it is a replay of the missed calls
}

var (
	globalReplay replayStore

	// replaced by the tests
	replayOutput         = replayThroughFFPlay
	replaySpeakerIsMuted = speakerIsMuted
)

func speakerIsMuted() bool {
	settings := &Config().Global.Software.Settings
	if muted, err := volume.GetMuted(settings.OutputMuteControlDevice); err == nil && muted {
		return true
	}
	if settings.OutputDevice == settings.OutputMuteControlDevice {
		return false
	}
	muted, err := volume.GetMuted(settings.OutputDevice)
	return err == nil && muted
}

// startReplayStore listens for as long as the program runs, also after a reconnect.
func (b *Talkkonnect) startReplayStore() {
	globalReplay.mu.Lock()
	defer globalReplay.mu.Unlock()
	if b.Config == nil || globalReplay.attached {
		return
	}
	globalReplay.attached = true
	b.Config.AttachAudio(&globalReplay)
}

func (r *replayStore) OnAudioStream(e *gumble.AudioStreamEvent) {
	SafeGo(func() {
		var call *replayCall
		for packet := range e.C {
			if packet == nil || len(packet.OpusPayload) == 0 {
				continue
			}
			call = r.add(call, e.User, packet)
		}
	})
}

// add keeps packet in call, the last one of this user, or in a new one, which it returns.
func (r *replayStore) add(call *replayCall, user *gumble.User, packet *gumble.AudioPacket) *replayCall {
	config := Config().Global.Software.Settings.Replay.withDefaults()
	if !config.Enabled || user == nil {
		return nil
	}
	userName, channelName := userAndChannel(packet.Client, user)
	if replayIgnores(userName) {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if call == nil || now.Sub(call.last) >= replayCallGap || call.duration >= replayMaxCall {
		call = &replayCall{user: userName, channel: channelName, start: now}
		r.calls = append(r.calls, call)
		started, isMuted := call, replaySpeakerIsMuted
		SafeGo(func() { // asking the mixer takes a moment
			if isMuted() {
				r.mu.Lock()
				started.missed = true
				r.mu.Unlock()
			}
		})
	}
	call.last = now
	call.packets = append(call.packets, append([]byte(nil), packet.OpusPayload...))
	call.bytes += len(packet.OpusPayload)
	call.duration += time.Duration(len(packet.AudioBuffer)) * time.Second / gumble.AudioSampleRate
	r.trim(config)
	return call
}

func replayIgnores(user string) bool {
	ignore := &Config().Global.Software.IgnoreUser
	return ignore.IgnoreUserEnabled && ignore.IgnoreUserRegex != "" && checkRegex(ignore.IgnoreUserRegex, user)
}

// trim drops the oldest calls. The caller holds mu.
func (r *replayStore) trim(config ReplayConfig) {
	var size int
	var duration time.Duration
	for i := len(r.calls) - 1; i >= 0; i-- {
		size += r.calls[i].bytes
		duration += r.calls[i].duration
		if i < len(r.calls)-1 && (len(r.calls)-i > config.MaxCalls || size > replayMaxBytes || duration > time.Duration(config.KeepMinutes)*time.Minute) {
			r.calls = append([]*replayCall(nil), r.calls[i+1:]...)
			return
		}
	}
}

// ended returns the calls that are complete. The caller holds mu.
func (r *replayStore) ended() (calls []*replayCall) {
	for _, call := range r.calls {
		if call.ended() {
			calls = append(calls, call)
		}
	}
	return calls
}

// playLast plays the last call or, while one is playing, the one before it.
func (r *replayStore) playLast() (*replayCall, error) {
	r.mu.Lock()
	calls := r.ended()
	at := len(calls) - 1
	if r.playing.Load() && !r.missed {
		for i, call := range calls {
			if call == r.current {
				at = i - 1
			}
		}
		if at < 0 {
			at = 0 // the oldest once more
		}
	}
	r.mu.Unlock()
	if len(calls) == 0 {
		return nil, errNothingToReplay
	}
	r.play(calls[at:at+1], false)
	return calls[at], nil
}

func (r *replayStore) playMissed() (int, error) {
	r.mu.Lock()
	var missed []*replayCall
	for _, call := range r.ended() {
		if call.missed {
			missed = append(missed, call)
		}
	}
	r.mu.Unlock()
	if len(missed) == 0 {
		return 0, errNothingMissed
	}
	r.play(missed, true)
	return len(missed), nil
}

// play plays calls in the background, instead of what is playing.
func (r *replayStore) play(calls []*replayCall, missed bool) {
	r.startMu.Lock()
	defer r.startMu.Unlock()
	r.stop()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	r.mu.Lock()
	r.cancel, r.done, r.current, r.missed = cancel, done, calls[0], missed
	r.playing.Store(true)
	r.mu.Unlock()

	SafeGo(func() {
		defer func() {
			cancel()
			r.mu.Lock()
			if r.done == done {
				r.playing.Store(false)
				r.current = nil
			}
			r.mu.Unlock()
			close(done)
		}()
		for i, call := range calls {
			if i > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(replayPause):
				}
			}
			if ctx.Err() != nil {
				return
			}
			r.mu.Lock()
			r.current = call
			description, packets, user := call.String(), call.packets, call.user
			r.mu.Unlock()
			log.Printf("info: Replaying %s\n", description)
			err := replayOutput(ctx, replayWAV(packets, replayGain(user)))
			if ctx.Err() != nil {
				return // interrupted, a missed call is still one
			}
			if err != nil {
				log.Printf("error: Cannot Replay: %v\n", err)
				return
			}
			r.mu.Lock()
			call.missed = false
			r.mu.Unlock()
		}
	})
}

// stop ends the replay and waits until the speaker is free. It reports if there was one.
func (r *replayStore) stop() bool {
	r.mu.Lock()
	cancel, done, playing := r.cancel, r.done, r.playing.Load()
	r.mu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	<-done
	return playing
}

// interruptReplay makes way for somebody speaking now, here or on the channel.
func interruptReplay() {
	if !globalReplay.playing.Load() {
		return
	}
	globalReplay.mu.Lock()
	defer globalReplay.mu.Unlock()
	if globalReplay.playing.Swap(false) {
		log.Println("info: Replay Interrupted by a Live Call")
		globalReplay.cancel()
	}
}

// replayGain is what the RX ALC has learned about user.
func replayGain(user string) float64 {
	if Config().Global.Software.Settings.RXALC.Enabled {
		if gain, ok := rxALCGains.Load(user); ok {
			return gain.(float64)
		}
	}
	return 1
}

// replayWAV decodes packets to a 48 kHz mono WAV file.
func replayWAV(packets [][]byte, gain float64) []byte {
	const headerSize = 44
	out := make([]byte, headerSize, headerSize+len(packets)*2*gumble.AudioDefaultFrameSize)
	if decoder, err := gopus.NewDecoder(gumble.AudioSampleRate, gumble.AudioChannels); err == nil {
		for _, packet := range packets {
			pcm, err := decoder.Decode(packet, gumble.AudioMaximumFrameSize, false)
			if err != nil {
				continue
			}
			for _, sample := range pcm {
				out = binary.LittleEndian.AppendUint16(out, uint16(clampInt16(float64(sample)*gain)))
			}
		}
	}
	size := uint32(len(out) - headerSize)
	copy(out, "RIFF")
	binary.LittleEndian.PutUint32(out[4:], size+headerSize-8)
	copy(out[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(out[16:], 16)
	binary.LittleEndian.PutUint16(out[20:], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:], gumble.AudioChannels)
	binary.LittleEndian.PutUint32(out[24:], gumble.AudioSampleRate)
	binary.LittleEndian.PutUint32(out[28:], gumble.AudioSampleRate*gumble.AudioChannels*2)
	binary.LittleEndian.PutUint16(out[32:], gumble.AudioChannels*2)
	binary.LittleEndian.PutUint16(out[34:], 16)
	copy(out[36:], "data")
	binary.LittleEndian.PutUint32(out[40:], size)
	return out
}

// replayThroughFFPlay returns when wav has been played or ctx ends.
func replayThroughFFPlay(ctx context.Context, wav []byte) error {
	volume := strconv.Itoa(Config().Global.Software.Settings.Replay.withDefaults().Volume)
	cmd := exec.CommandContext(ctx, "/usr/bin/ffplay", "-nodisp", "-autoexit", "-loglevel", "error", "-volume", volume, "-i", "pipe:0")
	applyLocalPlaybackDevice(cmd)
	cmd.Stdin = bytes.NewReader(wav)
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan struct{})
	defer close(ended)
	SafeGo(func() { // keeps the internet radio out of the way
		for {
			internetRadioNotifyVoiceOrTX()
			select {
			case <-ended:
				return
			case <-time.After(time.Second):
			}
		}
	})
	return cmd.Wait()
}

var (
	errNothingToReplay = fmt.Errorf("there is no call to replay")
	errNothingMissed   = fmt.Errorf("there are no missed calls")
)

// replayAllowed tells the user why there is no replay now.
func (b *Talkkonnect) replayAllowed() error {
	reason := ""
	switch {
	case !Config().Global.Software.Settings.Replay.Enabled:
		reason = "it is disabled in the config (<replay>)"
	case b.IsTransmitting.Load():
		reason = "talkkonnect is transmitting"
	case ReceivingVoice.Load():
		reason = "somebody is speaking"
	case replaySpeakerIsMuted():
		reason = "the speaker is muted"
	default:
		return nil
	}
	log.Printf("warn: No Replay, %s\n", reason)
	return commandFailed("No replay, %s.", reason)
}

func (b *Talkkonnect) cmdReplayLast() error {
	log.Println("info: Replay of the Last Call Requested")
	if err := b.replayAllowed(); err != nil {
		return err
	}
	call, err := globalReplay.playLast()
	if err != nil {
		log.Printf("info: No Replay, %v\n", err)
		return commandFailed("No replay, %v.", err)
	}
	globalReplay.mu.Lock()
	description := call.String()
	globalReplay.mu.Unlock()
	sshRemoteReplyF("Replaying %s.\n", description)
	return nil
}

func (b *Talkkonnect) cmdReplayMissed() error {
	log.Println("info: Replay of the Missed Calls Requested")
	if err := b.replayAllowed(); err != nil {
		return err
	}
	count, err := globalReplay.playMissed()
	if err != nil {
		log.Printf("info: No Replay, %v\n", err)
		return commandFailed("No replay, %v.", err)
	}
	sshRemoteReplyF("Replaying %d missed call(s).\n", count)
	return nil
}

func (b *Talkkonnect) cmdReplayStop() {
	if globalReplay.stop() {
		log.Println("info: Replay Stopped")
		sshRemoteReplyF("Replay stopped.\n")
		return
	}
	sshRemoteReplyF("Nothing is being replayed.\n")
}

// watchReplayButton calls pressed for every press of a push button on a GPIO pin.
func watchReplayButton(used *bool, pin uint, name string, pressed func()) {
	button := openBtnPullup(used, pin, "talkkonnect:"+name)
	if button == nil {
		return
	}
	SafeGo(func() {
		state := uint(1)
		for {
			if !IsConnected.Load() || !*used {
				time.Sleep(time.Second)
				continue
			}
			current, err := button.Next()
			if err != nil || current == state {
				continue
			}
			state = current
			if state == 0 {
				playIOMedia("io" + name)
				pressed()
			}
		}
	})
}

// UIReplay is the replay state in /uistatus.
type UIReplay struct {
	Enabled bool `json:"enabled"`
	Playing bool `json:"playing"`
	Calls   int  `json:"calls"`
	Missed  int  `json:"missed"`
}

func replayUISnapshot() UIReplay {
	r := &globalReplay
	r.mu.Lock()
	defer r.mu.Unlock()
	status := UIReplay{Enabled: Config().Global.Software.Settings.Replay.Enabled, Playing: r.playing.Load()}
	for _, call := range r.ended() {
		status.Calls++
		if call.missed {
			status.Missed++
		}
	}
	return status
}

const replayCLIUsage = "Usage: replay [last | missed | stop | list]\n  last again while a call is playing goes one call further back"

// bottomCLIHandleReplayLine runs one "replay ..." line.
func (b *Talkkonnect) bottomCLIHandleReplayLine(w io.Writer, line string) {
	sub := "last"
	if parts := strings.Fields(line); len(parts) > 1 {
		sub = strings.ToLower(parts[1])
	}
	switch sub {
	case "last":
		b.cmdReplayLast()
	case "missed":
		b.cmdReplayMissed()
	case "stop":
		b.cmdReplayStop()
	case "list":
		globalReplay.mu.Lock()
		var lines []string
		for _, call := range globalReplay.ended() {
			lines = append(lines, call.String())
		}
		globalReplay.mu.Unlock()
		if len(lines) == 0 {
			lines = []string{"No calls to replay."}
		}
		fmt.Fprintln(w, strings.Join(lines, "\n"))
	default:
		fmt.Fprintln(w, replayCLIUsage)
	}
}

func logReplayConfig() {
	c := Config().Global.Software.Settings.Replay
	if !c.Enabled {
		log.Println("info: Replay                           ", false)
		return
	}
	c = c.withDefaults()
	log.Printf("info: Replay                            true (the last %d minutes, at most %d calls, volume %d)\n", c.KeepMinutes, c.MaxCalls, c.Volume)
}
