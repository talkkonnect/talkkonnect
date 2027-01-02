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
	"encoding/binary"
	"sync"
	"time"
)

const pcmLevelFullScale = 20000 // int16 peak treated as 100% on the VU meter

// The level is the peak of the last 300 ms, so that a client which asks that often or more sees
// every peak. Reading does not change it, so any number of clients can.
const (
	levelSlot  = 50 * time.Millisecond
	levelSlots = 7 // the present one, which is not over yet, and 300 ms before it
)

// levelMeter keeps the peak of each of the last slots of time.
type levelMeter struct {
	mu    sync.Mutex
	peaks [levelSlots]struct {
		slot  int64
		level int
	}
}

var (
	rxAudioPeak levelMeter
	txAudioPeak levelMeter
	levelStart  = time.Now()
)

// slotOf counts from 1, as 0 is a slot that was never used.
func slotOf(now time.Time) int64 {
	return int64(now.Sub(levelStart)/levelSlot) + 1
}

func (m *levelMeter) observe(now time.Time, level int) {
	slot := slotOf(now)
	m.mu.Lock()
	defer m.mu.Unlock()
	p := &m.peaks[slot%levelSlots]
	if p.slot != slot {
		p.slot, p.level = slot, 0
	}
	p.level = max(p.level, level)
}

func (m *levelMeter) level(now time.Time) int {
	oldest := slotOf(now) - levelSlots + 1
	m.mu.Lock()
	defer m.mu.Unlock()
	level := 0
	for _, p := range m.peaks {
		if p.slot > 0 && p.slot >= oldest {
			level = max(level, p.level)
		}
	}
	return level
}

func pcmLevelPercent(samples []int16) int {
	if len(samples) == 0 {
		return 0
	}
	var peak int32
	for _, sample := range samples {
		v := int32(sample)
		if v < 0 {
			v = -v
		}
		if v > peak {
			peak = v
		}
	}
	lvl := int(float64(peak) * 100.0 / pcmLevelFullScale)
	if lvl > 100 {
		lvl = 100
	}
	return lvl
}

// RecordRXAudioLevel tracks peak RX PCM level for /uistatus VU clients.
func RecordRXAudioLevel(samples []int16) {
	rxAudioPeak.observe(time.Now(), pcmLevelPercent(samples))
}

// recordRXAudioLevelPCM tracks peak RX level from little-endian int16 PCM bytes,
// so the VU meter reflects audio after RX ALC gain.
func recordRXAudioLevelPCM(raw []byte) {
	var peak int16
	for i := 0; i+1 < len(raw); i += 2 {
		v := int16(binary.LittleEndian.Uint16(raw[i:]))
		if v < 0 {
			v = -v // -32768 stays negative; ignored below
		}
		if v > peak {
			peak = v
		}
	}
	rxAudioPeak.observe(time.Now(), pcmLevelPercent([]int16{peak}))
}

// RecordTXAudioLevel tracks peak TX PCM level for /uistatus VU clients.
func RecordTXAudioLevel(samples []int16) {
	txAudioPeak.observe(time.Now(), pcmLevelPercent(samples))
}

// AudioLevelSnapshot returns the peak RX/TX levels of the last 300 ms.
func AudioLevelSnapshot() (rxLevel, txLevel int) {
	now := time.Now()
	return rxAudioPeak.level(now), txAudioPeak.level(now)
}
