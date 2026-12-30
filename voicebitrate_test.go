package talkkonnect

import (
	"math"
	"math/rand"
	"testing"
	"time"

	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/opus"
)

func TestVoiceBitrate(t *testing.T) {
	for kbps, want := range map[int]int{0: 64000, 24: 24000, 1: 8000, -5: 8000, 900: 256000} {
		if got := voiceBitrate(kbps); got != want {
			t.Errorf("voicebitratekbps %d = %d, want %d", kbps, got, want)
		}
	}
}

// Every size that can be configured gives frames that keep to it and can be decoded.
func TestVoiceFramesKeepToTheBitrate(t *testing.T) {
	samples := int(voiceInterval / gumble.AudioDefaultInterval * gumble.AudioDefaultFrameSize)
	for _, kbps := range []int{6, 8, 16, 24, 64, 256} {
		encoder, decoder := opus.Codec.NewEncoder(), opus.Codec.NewDecoder()
		size, sent := kbps*1000/8/int(time.Second/voiceInterval), 0
		for frame := 0; frame < 50; frame++ {
			pcm := make([]int16, samples)
			for i := range pcm {
				at := float64(frame*samples+i) / gumble.AudioSampleRate
				pcm[i] = int16(6000*math.Sin(2*math.Pi*200*at)*math.Sin(2*math.Pi*3*at) + 500*rand.Float64())
			}
			data, err := encoder.Encode(pcm, samples, size)
			if err != nil || len(data) > size {
				t.Fatalf("%d kbit/s: %d bytes, %v, want at most %d", kbps, len(data), err, size)
			}
			sent += len(data)
			if out, err := decoder.Decode(data, gumble.AudioMaximumFrameSize); err != nil || len(out) != samples {
				t.Fatalf("%d kbit/s: decoded %d samples, %v", kbps, len(out), err)
			}
		}
		t.Logf("%d kbit/s: used %d", kbps, sent*8/1000)
	}
}
