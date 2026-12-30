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
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

// The <txaudio> section: what happens to the microphone between the sound card and Mumble
// (noise suppression, then automatic gain), and VOX, which transmits when somebody speaks.

const (
	txAGCPeakLimit = 32000.0

	voxDefaultThresholdDBFS = -35.0
	voxDefaultAttackMs      = 40
	voxDefaultHangTimeMs    = 1000
	voxDefaultPrerollMs     = 250
	voxDefaultMaxTXSecs     = 120
	voxMaxPrerollMs         = 1000
	voxReleaseDB            = 6.0 // speech may drop this far below the threshold and still hold

	voxFrame         = gumble.AudioDefaultInterval
	voxIdlePoll      = 50 * time.Millisecond
	voxMicRetryDelay = 30 * time.Second
)

type TXAudioConfig struct {
	NoiseSuppression struct {
		Enabled     bool    `xml:"enabled,attr"`
		ReductionDB float64 `xml:"reductiondb,attr"`
	} `xml:"noisesuppression"`
	AGC RXALCConfig `xml:"agc"`
	VOX VOXConfig   `xml:"vox"`
}

type VOXConfig struct {
	Enabled        bool    `xml:"enabled,attr"`
	ThresholdDBFS  float64 `xml:"thresholddbfs,attr"`
	AttackMs       int     `xml:"attackms,attr"`
	HangTimeMs     int     `xml:"hangtimems,attr"`
	PrerollMs      int     `xml:"prerollms,attr"`
	MaxTXSecs      int     `xml:"maxtxsecs,attr"`
	WhileReceiving bool    `xml:"whilereceiving,attr"`
}

// withDefaults fills in what the config leaves out or gives as 0.
func (c VOXConfig) withDefaults() VOXConfig {
	if c.ThresholdDBFS == 0 {
		c.ThresholdDBFS = voxDefaultThresholdDBFS
	}
	for _, field := range []struct {
		value *int
		def   int
	}{
		{&c.AttackMs, voxDefaultAttackMs}, {&c.HangTimeMs, voxDefaultHangTimeMs},
		{&c.PrerollMs, voxDefaultPrerollMs}, {&c.MaxTXSecs, voxDefaultMaxTXSecs},
	} {
		if *field.value <= 0 {
			*field.value = field.def
		}
	}
	c.PrerollMs = min(c.PrerollMs, voxMaxPrerollMs)
	return c
}

// micDevice is the part of *openal.CaptureDevice that is used.
type micDevice interface {
	CapturedSamples() uint32
	CaptureSamples(size uint32) []byte
	CaptureStart()
	CaptureStop()
	CaptureCloseDevice() bool
}

// micAudio is the processing of one microphone. While transmitting it belongs to
// sourceRoutine and otherwise to the VOX monitor, see micMu.
type micAudio struct {
	noise noiseSuppressor
	gain  float64 // of the AGC, 0 before the first use
}

// process changes frame and returns how loud it was before the AGC.
func (m *micAudio) process(frame []int16, config TXAudioConfig) (dbfs float64) {
	if config.NoiseSuppression.Enabled {
		reduction := config.NoiseSuppression.ReductionDB
		if reduction == 0 {
			reduction = nsDefaultReductionDB
		}
		m.noise.process(frame, reduction)
	}
	var sum, peak float64
	for _, sample := range frame {
		v := float64(sample)
		sum += v * v
		peak = math.Max(peak, math.Abs(v))
	}
	power := sum / float64(len(frame))
	if config.AGC.Enabled {
		m.level(frame, math.Sqrt(power), peak, config.AGC.params())
	}
	return powerToDBFS(power)
}

// level is the AGC. It holds its gain in the pauses, as the RX ALC does, and never clips.
func (m *micAudio) level(frame []int16, rms, peak float64, p rxALCParams) {
	if m.gain == 0 {
		m.gain = 1
	}
	from := m.gain
	if rms > p.gate {
		want := math.Max(p.minGain, math.Min(p.maxGain, p.target/rms))
		duration := time.Duration(len(frame)) * time.Second / gumble.AudioSampleRate
		coeff := smoothingCoeff(p.releaseMs, duration)
		if want < m.gain {
			coeff = smoothingCoeff(p.attackMs, duration)
		}
		m.gain += (want - m.gain) * coeff
	}
	to := m.gain
	if peak > 0 {
		from, to = math.Min(from, txAGCPeakLimit/peak), math.Min(to, txAGCPeakLimit/peak)
	}
	for i, sample := range frame {
		gain := from + (to-from)*float64(i+1)/float64(len(frame))
		frame[i] = clampInt16(float64(sample) * gain)
	}
}

func pcmFromBytes(raw []byte) []int16 {
	pcm := make([]int16, len(raw)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(raw[i*2:]))
	}
	return pcm
}

// txAudioConfigMu guards <txaudio>, which VOX on and off and a reload of the config change.
var txAudioConfigMu sync.RWMutex

func txAudioConfig() TXAudioConfig {
	txAudioConfigMu.RLock()
	defer txAudioConfigMu.RUnlock()
	return Config.Global.Software.Settings.TXAudio
}

// txAudioActive reports if the microphone needs more than being passed on as it is.
func (s *Stream) txAudioActive() bool {
	config := txAudioConfig()
	return config.NoiseSuppression.Enabled || config.AGC.Enabled || vox.keyed.Load() || len(s.micPending) > 0
}

// sendProcessed sends what the microphone has delivered since the last tick. After VOX has
// started the transmission, the words that did so are still in micPending and go first; what
// follows then stays that much behind, so that nothing has to be sent faster than speech.
func (s *Stream) sendProcessed(outgoing chan<- gumble.AudioBuffer, frameSize int) {
	config := txAudioConfig()
	voxConfig := config.VOX.withDefaults()
	for raw := s.captureRecorded(frameSize); raw != nil; raw = s.captureRecorded(frameSize) {
		frame := pcmFromBytes(raw)
		if s.mic.process(frame, config) >= voxConfig.ThresholdDBFS-voxReleaseDB {
			vox.lastVoice.Store(time.Now().UnixNano())
		}
		s.micPending = append(s.micPending, frame)
	}
	for sent := false; len(s.micPending) > 0 && (!sent || len(s.micPending) > s.micBehind+2); sent = true {
		RecordTXAudioLevel(s.micPending[0])
		outgoing <- gumble.AudioBuffer(s.micPending[0])
		s.micPending = s.micPending[1:]
	}
}

var (
	// micMu is held by the VOX monitor while it uses the microphone, and by what starts a
	// transmission or closes the device, which take the microphone away from it.
	micMu sync.Mutex

	vox struct {
		keyed     atomic.Bool  // VOX started the present transmission
		lastVoice atomic.Int64 // when, in nanoseconds
		started   atomic.Bool
	}
)

// voxMonitor listens to the microphone between transmissions.
type voxMonitor struct {
	b         *Talkkonnect
	listening *Stream // whose microphone is running for us
	frames    [][]int16
	loud      int  // frames, counted down by quiet ones
	needQuiet bool // before VOX may transmit again
	quiet     int
	retryMic  time.Time
	keyedAt   time.Time
}

// startVOX runs the monitor, which does nothing until VOX is enabled, for as long as ctx.
func (b *Talkkonnect) startVOX(ctx context.Context) {
	if !vox.started.CompareAndSwap(false, true) {
		return
	}
	SafeGo(func() {
		defer vox.started.Store(false)
		monitor := voxMonitor{b: b}
		for {
			wait := monitor.step()
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	})
}

// step does what is due now and returns when it wants to be called again.
func (v *voxMonitor) step() time.Duration {
	config := txAudioConfig()
	config.VOX = config.VOX.withDefaults()

	if vox.keyed.Load() {
		v.watchTransmission(config.VOX)
		return voxFrame
	}
	if v.listen(config) {
		v.transmit(config.VOX)
	}
	if v.listening == nil {
		return voxIdlePoll
	}
	return voxFrame
}

// watchTransmission ends the transmission that VOX has started after the last word.
func (v *voxMonitor) watchTransmission(config VOXConfig) {
	switch {
	case !v.b.IsTransmitting.Load(): // somebody else ended it, do not start again in mid-sentence
		v.needQuiet = true
	case txLocked.Load(): // a panic alert has taken over
	case time.Since(v.keyedAt) > time.Duration(config.MaxTXSecs)*time.Second:
		log.Printf("warn: VOX Transmitted for %d Seconds, Stopping Until it is Quiet\n", config.MaxTXSecs)
		v.needQuiet = true
		v.b.TransmitStop(false)
	case !config.Enabled, time.Since(time.Unix(0, vox.lastVoice.Load())) > time.Duration(config.HangTimeMs)*time.Millisecond:
		log.Println("info: VOX Stopped Transmitting")
		v.b.TransmitStop(false)
	default:
		return
	}
	vox.keyed.Store(false)
}

// listen reads the microphone and reports if somebody has started to speak.
func (v *voxMonitor) listen(config TXAudioConfig) bool {
	micMu.Lock()
	defer micMu.Unlock()

	s := v.b.Stream.Load()
	if !config.VOX.Enabled || !IsConnected.Load() || s == nil || v.b.IsTransmitting.Load() || txLocked.Load() {
		if v.listening != nil && v.listening == s && !v.b.IsTransmitting.Load() && s.deviceSource != nil {
			s.deviceSource.CaptureStop()
		}
		v.listening = nil
		return false
	}
	if s.deviceSource == nil {
		v.listening = nil
		if time.Now().Before(v.retryMic) {
			return false
		}
		v.retryMic = time.Now().Add(voxMicRetryDelay)
		if s.ensureCaptureDevice() != nil {
			return false
		}
	}
	size := uint32(s.sourceFrameSize)
	if v.listening != s {
		v.listening = s
		v.forget()
		s.deviceSource.CaptureStart()
		for s.deviceSource.CapturedSamples() >= size { // left from the last transmission
			s.deviceSource.CaptureSamples(size)
		}
		s.mic.noise.restart()
		return false
	}

	s.deviceSource.CaptureStart() // does nothing unless a transmission has just stopped it

	// The speaker is loud in the microphone unless there is a headset.
	deaf := !config.VOX.WhileReceiving && (ReceivingVoice.Load() || IsPlayStream.Load() || InternetRadioStatusSnapshot().Playing || globalReplay.playing.Load())
	frameMs := int(time.Duration(size) * time.Second / gumble.AudioSampleRate / time.Millisecond)
	for s.deviceSource.CapturedSamples() >= size {
		frame := pcmFromBytes(s.deviceSource.CaptureSamples(size))
		if deaf {
			v.forget()
			continue
		}
		if v.hears(s.mic.process(frame, config), config.VOX, frameMs) {
			s.micPending = append(v.frames, frame)
			s.micBehind = len(s.micPending)
			v.forget()
			return true
		}
		v.frames = append(v.frames, frame)
		if keep := (config.VOX.PrerollMs + config.VOX.AttackMs) / frameMs; len(v.frames) > keep {
			v.frames = v.frames[len(v.frames)-keep:]
		}
	}
	return false
}

func (v *voxMonitor) forget() { v.frames, v.loud = nil, 0 }

// hears tells speech from a click: it has to be loud for attackms.
func (v *voxMonitor) hears(dbfs float64, config VOXConfig, frameMs int) bool {
	if dbfs < config.ThresholdDBFS {
		v.loud = max(0, v.loud-1)
		v.quiet++
		if v.quiet*frameMs >= config.HangTimeMs {
			v.needQuiet = false
		}
		return false
	}
	v.quiet = 0
	if v.needQuiet {
		return false
	}
	v.loud++
	return v.loud*frameMs >= config.AttackMs
}

func (v *voxMonitor) transmit(config VOXConfig) {
	log.Println("info: VOX Started Transmitting")
	v.listening = nil
	v.keyedAt = time.Now()
	vox.lastVoice.Store(v.keyedAt.UnixNano())
	vox.keyed.Store(true)
	v.b.TransmitStart()
	if !v.b.IsTransmitting.Load() { // refused, or the microphone is gone
		vox.keyed.Store(false)
		v.needQuiet = true
	}
}

func (b *Talkkonnect) cmdVOXOn()     { setVOX(true) }
func (b *Talkkonnect) cmdVOXOff()    { setVOX(false) }
func (b *Talkkonnect) cmdVOXToggle() { setVOX(!txAudioConfig().VOX.Enabled) }

// setVOX lasts until the config is loaded again.
func setVOX(on bool) {
	txAudioConfigMu.Lock()
	Config.Global.Software.Settings.TXAudio.VOX.Enabled = on
	txAudioConfigMu.Unlock()
	state := "off"
	if on {
		state = "on"
	}
	log.Printf("info: VOX Switched %v\n", state)
	sshRemoteReplyF("VOX is %v.\n", state)
}

// voxInput handles a change of the vox input, which is low when closed. A toggle switch has
// VOX on while it is closed, a push button changes over with every press.
func voxInput(state uint, pushbutton bool) {
	on := state == 0
	if pushbutton {
		if state != 0 {
			return // released
		}
		on = !txAudioConfig().VOX.Enabled
	}
	setVOX(on)
	if on {
		playIOMedia("iovoxon")
	} else {
		playIOMedia("iovoxoff")
	}
}

const voxCLIUsage = "Usage: vox status | on | off | toggle"

// bottomCLIHandleVOXLine runs one "vox ..." line.
func (b *Talkkonnect) bottomCLIHandleVOXLine(w io.Writer, line string) {
	sub := "status"
	if parts := strings.Fields(line); len(parts) > 1 {
		sub = strings.ToLower(parts[1])
	}
	switch sub {
	case "status":
	case "on":
		b.cmdVOXOn()
	case "off":
		b.cmdVOXOff()
	case "toggle":
		b.cmdVOXToggle()
	default:
		fmt.Fprintln(w, voxCLIUsage)
		return
	}
	for _, status := range txAudioStatus() {
		fmt.Fprintln(w, status)
	}
}

func txAudioStatus() []string {
	config := txAudioConfig()
	out := []string{"TX noise suppression: off", "TX AGC: off", "VOX: off"}
	if config.NoiseSuppression.Enabled {
		reduction := math.Abs(config.NoiseSuppression.ReductionDB)
		if reduction == 0 {
			reduction = nsDefaultReductionDB
		}
		out[0] = fmt.Sprintf("TX noise suppression: on, up to %.0f dB", reduction)
	}
	if config.AGC.Enabled {
		p := config.AGC.params()
		out[1] = fmt.Sprintf("TX AGC: on, target %.1f dBFS, gain %.1f to %.1f dB, gate %.1f dBFS",
			20*math.Log10(p.target/rxALCFullScale), 20*math.Log10(p.minGain), 20*math.Log10(p.maxGain), 20*math.Log10(p.gate/rxALCFullScale))
	}
	if config.VOX.Enabled {
		c := config.VOX.withDefaults()
		out[2] = fmt.Sprintf("VOX: on, threshold %.1f dBFS, attack %d ms, hang %d ms, preroll %d ms, at most %d s, while receiving %v",
			c.ThresholdDBFS, c.AttackMs, c.HangTimeMs, c.PrerollMs, c.MaxTXSecs, c.WhileReceiving)
	}
	return out
}

func logTXAudioConfig() {
	for _, status := range txAudioStatus() {
		log.Println("info: " + status)
	}
}
