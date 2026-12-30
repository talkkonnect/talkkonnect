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
	"log"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// <txtimeoutsecs>: no transmission from the microphone lasts longer, whatever started it, so
// that a PTT button that is stuck cannot block the channel. The button has to be released
// before it transmits again. A panic alert has a limit of its own.

var (
	txTimeoutMu    sync.Mutex
	txTimeoutTimer *time.Timer

	// pttKeyTimedOut is set until the key is released: a key that is held down keeps asking.
	pttKeyTimedOut atomic.Bool

	txTimeoutEnding sync.WaitGroup // stopping a transmission that took too long, for the tests
)

// startTXTimeout limits the transmission that has just started.
func (b *Talkkonnect) startTXTimeout() {
	stopTXTimeout()
	seconds := Config().Global.Software.Settings.TXTimeoutSecs
	if seconds <= 0 || txLocked.Load() {
		return
	}
	txTimeoutMu.Lock()
	defer txTimeoutMu.Unlock()
	var timer *time.Timer
	timer = time.AfterFunc(time.Duration(seconds)*time.Second, func() {
		txTimeoutMu.Lock()
		current := txTimeoutTimer == timer
		if current {
			txTimeoutTimer = nil
			txTimeoutEnding.Add(1)
			defer txTimeoutEnding.Done()
		}
		txTimeoutMu.Unlock()
		if !current || !b.IsTransmitting.Load() || txLocked.Load() {
			return // it has ended by itself, or a panic alert has taken over
		}
		pttKeyTimedOut.Store(true)
		log.Printf("alert: Transmitted for %d Seconds (txtimeoutsecs), Stopping. Is a PTT Button Stuck?\n", seconds)
		b.stopTransmitting()
		if eventSound := findEventSound("txtimeout"); eventSound.Enabled {
			if v, err := strconv.Atoi(eventSound.Volume); err == nil {
				localMediaPlayer(eventSound.FileName, v, eventSound.Blocking, 0, 1)
			}
		}
	})
	txTimeoutTimer = timer
}

func stopTXTimeout() {
	txTimeoutMu.Lock()
	defer txTimeoutMu.Unlock()
	if txTimeoutTimer != nil {
		txTimeoutTimer.Stop()
		txTimeoutTimer = nil
	}
}
