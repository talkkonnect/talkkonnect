package talkkonnect

import (
	"log"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

const (
	// voiceInterval is the length of a voice packet, the same as that of the Mumble client.
	// 10 ms would send twice as many packets, and with them twice the overhead.
	voiceInterval = 2 * gumble.AudioDefaultInterval

	voiceDefaultKbps = 64
	voiceMinimumKbps = 8
	voiceMaximumKbps = 256 // Opus uses no more for one channel
)

// voiceBitrate returns <voicebitratekbps> in bits per second.
func voiceBitrate(kbps int) int {
	if kbps == 0 {
		kbps = voiceDefaultKbps
	}
	return min(max(kbps, voiceMinimumKbps), voiceMaximumKbps) * 1000
}

func logVoiceBitrate(e *gumble.ConnectEvent) {
	const overhead = 32 + 10 // per packet, as the server counts it
	config, perSecond := e.Client.Config, 8*int(time.Second/e.Client.Config.AudioInterval)
	log.Printf("info: Sending Voice With up to %d kbit/s\n", config.AudioDataBytes*perSecond/1000)
	if e.MaximumBitrate != nil && *e.MaximumBitrate < (config.AudioDataBytes+overhead)*perSecond {
		log.Printf("warn: The Server Allows Only %d bit/s, Too Little for Voice. Others May Not Hear This Unit\n", *e.MaximumBitrate)
	}
}
