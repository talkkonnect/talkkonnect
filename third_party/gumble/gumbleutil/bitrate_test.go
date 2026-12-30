package gumbleutil

import (
	"testing"
	"time"
)

func TestAudioDataBytes(t *testing.T) {
	for _, test := range []struct {
		server, own int
		interval    time.Duration
		want        int
	}{
		{558000, 64000, 20 * time.Millisecond, 160}, // the own limit
		{558000, 0, 20 * time.Millisecond, 1226},
		{72000, 64000, 20 * time.Millisecond, 121}, // that of the server
		{35000, 64000, 20 * time.Millisecond, 37},
		{35000, 0, 10 * time.Millisecond, minimumDataBytes}, // was -1, which sent nothing
		{8000, 64000, 20 * time.Millisecond, minimumDataBytes},
	} {
		if got := audioDataBytes(test.server, test.own, test.interval); got != test.want {
			t.Errorf("server %d, own %d, %v = %d bytes, want %d", test.server, test.own, test.interval, got, test.want)
		}
	}
}
