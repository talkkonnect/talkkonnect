package talkkonnect

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/talkkonnect/volume-go"
)

// Every question to the mixer starts a program, and dashboards ask for the status all the
// time. What the status shows may be this old, unless talkkonnect itself changed something.
const mixerStatusAge = time.Second

var (
	mixerChanges atomic.Uint64 // counts what talkkonnect changed

	statusVolume = mixerReading[int]{read: volume.GetVolume}
	statusMuted  = mixerReading[bool]{read: volume.GetMuted}
)

// mixerReading remembers the last answer of the mixer, also when that was an error.
type mixerReading[T any] struct {
	read func(device string) (T, error)

	mu      sync.Mutex // held while asking, so that others wait for the same answer
	device  string
	changes uint64
	at      time.Time
	value   T
	err     error
}

func (m *mixerReading[T]) get(device string) (T, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	changes := mixerChanges.Load() // before asking, a change meanwhile makes the answer old
	if m.at.IsZero() || m.device != device || m.changes != changes || time.Since(m.at) >= mixerStatusAge {
		m.value, m.err = m.read(device)
		m.device, m.changes, m.at = device, changes, time.Now()
	}
	return m.value, m.err
}

// The mixer is changed through these, so that the status shows it at once.

func mixerMute(device string) error {
	defer mixerChanges.Add(1)
	return volume.Mute(device)
}

func mixerUnmute(device string) error {
	defer mixerChanges.Add(1)
	return volume.Unmute(device)
}

func mixerSetVolume(value int, device string) error {
	defer mixerChanges.Add(1)
	return volume.SetVolume(value, device)
}

func mixerIncreaseVolume(diff int, device string) error {
	defer mixerChanges.Add(1)
	return volume.IncreaseVolume(diff, device)
}
