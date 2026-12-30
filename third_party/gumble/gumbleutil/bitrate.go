package gumbleutil

import (
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

// minimumDataBytes is the smallest frame that still carries speech.
const minimumDataBytes = 15

var autoBitrate = &Listener{
	Connect: func(e *gumble.ConnectEvent) {
		if e.MaximumBitrate != nil {
			config := e.Client.Config
			config.AudioDataBytes = audioDataBytes(*e.MaximumBitrate, config.AudioMaximumBitrate, config.AudioInterval)
		}
	},
}

// audioDataBytes returns the size of an audio frame. The server counts the overhead of each
// packet as part of its limit, own is without it.
func audioDataBytes(server, own int, interval time.Duration) int {
	const safety = 5
	dataBytes := server/(8*(int(time.Second/interval)+safety)) - 32 - 10
	if ownBytes := own / (8 * int(time.Second/interval)); own > 0 && ownBytes < dataBytes {
		dataBytes = ownBytes
	}
	if dataBytes < minimumDataBytes {
		return minimumDataBytes
	}
	return dataBytes
}

// AutoBitrate is a gumble.EventListener that automatically sets the client's
// AudioDataBytes to suitable value, based on the server's bitrate.
var AutoBitrate gumble.EventListener

func init() {
	AutoBitrate = autoBitrate
}
