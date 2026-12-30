package talkkonnect

import (
	"encoding/binary"
	"encoding/xml"
	"math"
	"math/rand"
	"sync"
	"testing"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

// fakeMic delivers sound in real time, as a sound card does.
type fakeMic struct {
	mu      sync.Mutex
	level   float64 // amplitude of a 500 Hz tone
	running bool
	since   time.Time
	taken   uint32
	phase   int
}

func (m *fakeMic) set(level float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.level = level
}

func (m *fakeMic) isRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

func (m *fakeMic) CapturedSamples() uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.running {
		return 0
	}
	return uint32(time.Since(m.since).Seconds()*gumble.AudioSampleRate) - m.taken
}

func (m *fakeMic) CaptureSamples(size uint32) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.taken += size
	raw := make([]byte, size*2)
	for i := 0; i < int(size); i++ {
		m.phase++
		v := m.level * math.Sin(2*math.Pi*500*float64(m.phase)/gumble.AudioSampleRate)
		binary.LittleEndian.PutUint16(raw[i*2:], uint16(int16(v)))
	}
	return raw
}

func (m *fakeMic) CaptureStart() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.running {
		m.running, m.since, m.taken = true, time.Now(), 0
	}
}

func (m *fakeMic) CaptureStop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.running = false
}

func (m *fakeMic) CaptureCloseDevice() bool { return true }

func rmsDB(samples []int16) float64 {
	var sum float64
	for _, s := range samples {
		sum += float64(s) * float64(s)
	}
	return powerToDBFS(sum / float64(len(samples)))
}

func suppressed(in []int16, reductionDB float64) []int16 {
	out := append([]int16(nil), in...)
	var n noiseSuppressor
	for i := 0; i+nsHop <= len(out); i += nsHop {
		n.process(out[i:i+nsHop], reductionDB)
	}
	return out
}

// speechAndNoise has "speech" (harmonics of 150 Hz, a syllable each 250 ms) in its second half.
func speechAndNoise(noiseLevel, speechLevel float64) (speech, mixed []int16) {
	random := rand.New(rand.NewSource(1))
	const n = 8 * gumble.AudioSampleRate
	for i := 0; i < n; i++ {
		var v float64
		if i >= n/2 {
			t := float64(i) / gumble.AudioSampleRate
			for h := 1.0; h <= 20; h++ {
				v += math.Sin(2*math.Pi*150*h*t) / h
			}
			v *= speechLevel * math.Pow(math.Max(0, math.Sin(2*math.Pi*2*t)), 0.5)
		}
		speech = append(speech, clampInt16(v))
		mixed = append(mixed, clampInt16(v+random.NormFloat64()*noiseLevel))
	}
	return speech, mixed
}

func TestNoiseSuppressorPassesAudioUnchangedAtZero(t *testing.T) {
	_, in := speechAndNoise(300, 3000)
	out := suppressed(in, 0)
	for i := nsHop; i < len(in); i++ {
		if d := int(out[i]) - int(in[i-nsHop]); d < -1 || d > 1 {
			t.Fatalf("sample %d: got %d, want %d", i, out[i], in[i-nsHop])
		}
	}
}

func TestNoiseSuppressorReducesNoiseAndKeepsSpeech(t *testing.T) {
	speech, mixed := speechAndNoise(300, 4000)
	out := suppressed(mixed, 15)
	second := gumble.AudioSampleRate

	reduced := rmsDB(mixed[2*second:4*second]) - rmsDB(out[2*second:4*second])
	kept := rmsDB(out[5*second:]) - rmsDB(speech[5*second:])
	snr := func(signal []int16, delay int) float64 {
		var error, power float64
		for i := 5 * second; i < len(signal); i++ {
			d := float64(signal[i]) - float64(speech[i-delay])
			error += d * d
			power += float64(speech[i-delay]) * float64(speech[i-delay])
		}
		return 10 * math.Log10(power/error)
	}
	before, after := snr(mixed, 0), snr(out, nsHop)
	t.Logf("noise -%.1f dB, speech %+.1f dB, SNR %.1f -> %.1f dB", reduced, kept, before, after)
	if reduced < 11 {
		t.Errorf("noise is only reduced by %.1f dB", reduced)
	}
	if math.Abs(kept) > 1 {
		t.Errorf("speech changed by %.1f dB", kept)
	}
	if after < before+3 {
		t.Errorf("SNR went from %.1f to %.1f dB", before, after)
	}
}

func TestTXAGC(t *testing.T) {
	var config TXAudioConfig
	config.AGC.Enabled = true
	tone := func(level float64) []int16 {
		frame := make([]int16, nsHop)
		for i := range frame {
			frame[i] = int16(level * math.Sin(2*math.Pi*500*float64(i)/gumble.AudioSampleRate))
		}
		return frame
	}
	var mic micAudio
	var frame []int16
	run := func(level float64, frames int) {
		for i := 0; i < frames; i++ {
			frame = tone(level)
			mic.process(frame, config)
		}
	}
	run(2500, 300) // -25 dBFS
	if got := rmsDB(frame); math.Abs(got+18) > 0.5 {
		t.Errorf("soft voice comes out at %.1f dBFS", got)
	}
	gain := mic.gain
	run(20, 300)
	if mic.gain != gain {
		t.Error("the gain changes in the pauses")
	}
	run(32000, 1) // sudden shout with the high gain still set
	for _, v := range frame {
		if v > txAGCPeakLimit+1 || v < -txAGCPeakLimit-1 {
			t.Fatalf("clips at %d", v)
		}
	}
}

func voxTest(t *testing.T) (*Talkkonnect, *fakeMic) {
	b := txTest(t)
	mic := &fakeMic{}
	b.Stream.Load().deviceSource = mic
	savedReceiving := ReceivingVoice.Load()
	ReceivingVoice.Store(false)
	vox.keyed.Store(false)
	t.Cleanup(func() { ReceivingVoice.Store(savedReceiving); vox.keyed.Store(false) })
	c := &Config.Global.Software.Settings.TXAudio.VOX
	c.Enabled, c.HangTimeMs = true, 200
	return b, mic
}

func runVOX(monitor *voxMonitor, d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); {
		time.Sleep(min(monitor.step(), time.Until(end)))
	}
}

func TestVOXTransmitsWhileSomebodySpeaks(t *testing.T) {
	b, mic := voxTest(t)
	monitor := &voxMonitor{b: b}
	runVOX(monitor, 300*time.Millisecond)
	if b.IsTransmitting.Load() {
		t.Fatal("transmits silence")
	}
	mic.set(8000)
	runVOX(monitor, 150*time.Millisecond)
	if !b.IsTransmitting.Load() || !vox.keyed.Load() {
		t.Fatal("does not transmit speech")
	}
	if got := b.Stream.Load().micBehind; got < 20 || got > 31 {
		t.Errorf("%d frames from before the transmission, want about 29", got)
	}
	runVOX(monitor, 400*time.Millisecond)
	if !b.IsTransmitting.Load() {
		t.Fatal("stopped in mid-sentence")
	}
	mic.set(0)
	runVOX(monitor, 400*time.Millisecond)
	if b.IsTransmitting.Load() || vox.keyed.Load() {
		t.Fatal("still transmitting")
	}
	mic.set(8000)
	runVOX(monitor, 150*time.Millisecond)
	if !b.IsTransmitting.Load() {
		t.Error("does not transmit a second time")
	}
}

func TestVOXStaysQuiet(t *testing.T) {
	for name, set := range map[string]func(){
		"disabled":     func() { Config.Global.Software.Settings.TXAudio.VOX.Enabled = false },
		"receiving":    func() { ReceivingVoice.Store(true) },
		"disconnected": func() { IsConnected.Store(false) },
		"panic":        func() { txLocked.Store(true) },
	} {
		t.Run(name, func(t *testing.T) {
			b, mic := voxTest(t)
			set()
			mic.set(8000)
			runVOX(&voxMonitor{b: b}, 200*time.Millisecond)
			if b.IsTransmitting.Load() {
				t.Error("transmits")
			}
		})
	}
}

func TestVOXLeavesPTTAlone(t *testing.T) {
	b, mic := voxTest(t)
	monitor := &voxMonitor{b: b}
	runVOX(monitor, 100*time.Millisecond)
	b.TransmitStart()
	runVOX(monitor, 400*time.Millisecond)
	if !b.IsTransmitting.Load() {
		t.Fatal("VOX ended a PTT transmission")
	}
	b.TransmitStop(false)
	mic.set(8000)
	runVOX(monitor, 250*time.Millisecond)
	if !b.IsTransmitting.Load() {
		t.Error("VOX does not work after PTT")
	}
}

func TestVOXStoppedByHandWaitsForQuiet(t *testing.T) {
	b, mic := voxTest(t)
	monitor := &voxMonitor{b: b}
	mic.set(8000)
	runVOX(monitor, 250*time.Millisecond)
	if !b.IsTransmitting.Load() {
		t.Fatal("does not transmit")
	}
	b.TransmitStop(false)
	runVOX(monitor, 300*time.Millisecond)
	if b.IsTransmitting.Load() {
		t.Fatal("started again in mid-sentence")
	}
	mic.set(0)
	runVOX(monitor, 300*time.Millisecond)
	mic.set(8000)
	runVOX(monitor, 200*time.Millisecond)
	if !b.IsTransmitting.Load() {
		t.Error("does not transmit after the pause")
	}
}

func TestVOXTimeLimit(t *testing.T) {
	b, mic := voxTest(t)
	Config.Global.Software.Settings.TXAudio.VOX.MaxTXSecs = 1
	mic.set(8000)
	runVOX(&voxMonitor{b: b}, 1600*time.Millisecond)
	if b.IsTransmitting.Load() {
		t.Error("transmits for ever")
	}
}

func TestVOXSwitchedOff(t *testing.T) {
	b, mic := voxTest(t)
	monitor := &voxMonitor{b: b}
	mic.set(8000)
	runVOX(monitor, 250*time.Millisecond)
	b.cmdVOXToggle()
	runVOX(monitor, 150*time.Millisecond)
	if b.IsTransmitting.Load() {
		t.Error("still transmitting")
	}
	if mic.isRunning() {
		t.Error("the microphone is still open")
	}
}

func TestTXAudioConfigParses(t *testing.T) {
	var c struct {
		TXAudio TXAudioConfig `xml:"txaudio"`
	}
	err := xml.Unmarshal([]byte(`<settings><txaudio><noisesuppression enabled="true" reductiondb="12"/>
		<agc enabled="true" targetdbfs="-20"/><vox enabled="true" hangtimems="700"/></txaudio></settings>`), &c)
	v := c.TXAudio.VOX.withDefaults()
	if err != nil || !c.TXAudio.NoiseSuppression.Enabled || c.TXAudio.NoiseSuppression.ReductionDB != 12 ||
		c.TXAudio.AGC.TargetDBFS != -20 || v.HangTimeMs != 700 || v.ThresholdDBFS != voxDefaultThresholdDBFS || v.PrerollMs != voxDefaultPrerollMs {
		t.Errorf("%v %+v", err, c.TXAudio)
	}
}

func BenchmarkNoiseSuppressor10ms(b *testing.B) {
	_, in := speechAndNoise(300, 3000)
	var n noiseSuppressor
	frame := make([]int16, nsHop)
	for i := 0; i < b.N; i++ {
		at := i * nsHop % (len(in) - nsHop)
		copy(frame, in[at:at+nsHop])
		n.process(frame, 15)
	}
}

// The words that started VOX go out first, one frame per tick, and what follows keeps its place.
func TestVOXPrerollIsSentFirst(t *testing.T) {
	b, mic := voxTest(t)
	s := b.Stream.Load()
	for i := int16(1); i <= 5; i++ {
		s.micPending = append(s.micPending, []int16{i})
	}
	s.micBehind = 5
	mic.CaptureStart()
	outgoing := make(chan gumble.AudioBuffer, 100)
	for i := int16(1); i <= 5; i++ {
		time.Sleep(10 * time.Millisecond)
		s.sendProcessed(outgoing, nsHop)
		if got := (<-outgoing)[0]; got != i {
			t.Fatalf("frame %d is sent in place of %d", got, i)
		}
	}
	if len(outgoing) != 0 {
		t.Errorf("%d frames too many", len(outgoing))
	}
	if n := len(s.micPending); n < 4 || n > 7 {
		t.Errorf("%d frames behind, want about 5", n)
	}
}

func TestVOXInput(t *testing.T) {
	restoreConfig(t)
	enabled := &Config.Global.Software.Settings.TXAudio.VOX.Enabled
	*enabled = false
	for i, test := range []struct {
		state            uint
		pushbutton, want bool
	}{
		{0, false, true}, {0, false, true}, {1, false, false}, // the switch decides
		{0, true, true}, {1, true, true}, {0, true, false}, {1, true, false}, // every press changes over
	} {
		voxInput(test.state, test.pushbutton)
		if *enabled != test.want {
			t.Errorf("step %d: VOX = %v, want %v", i, *enabled, test.want)
		}
	}
}

func TestVOXKeyboard(t *testing.T) {
	restoreConfig(t)
	enabled := &Config.Global.Software.Settings.TXAudio.VOX.Enabled
	*enabled = false
	for i, test := range []struct {
		command string
		want    bool
	}{{"voxon", true}, {"voxon", true}, {"voxoff", false}, {"voxtoggle", true}, {"voxtoggle", false}} {
		(&Talkkonnect{}).executeKeyboardCommand(KBStruct{Command: test.command})
		if *enabled != test.want {
			t.Errorf("step %d, %s: VOX = %v, want %v", i, test.command, *enabled, test.want)
		}
	}
}

// The config check must not disable the keys and the pin.
func TestVOXControlsPassConfigCheck(t *testing.T) {
	restoreConfig(t)
	err := xml.Unmarshal([]byte(`<document><accounts><account name="a" default="true"><serverandport>127.0.0.1:64738</serverandport><username>u</username></account></accounts>
		<global><hardware targetboard="rpi">
		<io><pins><pin direction="input" device="toggleswitch" name="vox" pinno="13" type="gpio" enabled="true"/></pins></io>
		<keyboard><command action="voxon" enabled="true"><usbkeyboard scanid="47" enabled="true"/></command>
		<command action="voxoff" enabled="true"><usbkeyboard scanid="48" enabled="true"/></command>
		<command action="voxtoggle" enabled="true"><usbkeyboard scanid="49" enabled="true"/></command></keyboard>
		</hardware></global></document>`), &Config)
	if err != nil {
		t.Fatal(err)
	}
	CheckConfigSanity(false)
	pins, commands := Config.Global.Hardware.IO.Pins.Pin, Config.Global.Hardware.Keyboard.Command
	if len(pins) == 0 || !pins[len(pins)-1].Enabled {
		t.Error("the vox pin is disabled")
	}
	if len(commands) < 3 {
		t.Fatal("no keyboard commands")
	}
	for _, command := range commands[len(commands)-3:] {
		if !command.Enabled || !command.Usbkeyboard.Enabled {
			t.Errorf("%s is disabled", command.Action)
		}
	}
}
