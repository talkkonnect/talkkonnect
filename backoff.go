/*
 * Retrying with exponential backoff for Mumble and MQTT.
 */

package talkkonnect

import (
	"context"
	"log"
	"time"
)

const (
	// maxBackoff also keeps below the 10 connections in 2 minutes for which a Mumble server
	// bans an address.
	maxBackoff = 30 * time.Second

	// maxRefusals is how often a server may refuse the login before it is taken as final.
	maxRefusals = 5
)

// firstBackoff is the pause after the first failure. Each one after that is twice as long.
var firstBackoff = time.Second

// retryWithBackoff calls try until it succeeds, ctx is cancelled, or it has failed
// maxRefusals times in a row in a way that final says will not get better by itself.
func retryWithBackoff(ctx context.Context, what string, try func() error, final func(error) bool) error {
	refusals, delay := 0, firstBackoff
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := try()
		if err == nil {
			return nil
		}
		if final != nil && final(err) {
			if refusals++; refusals == maxRefusals {
				return err
			}
		} else {
			refusals = 0
		}
		if attempt <= 6 || attempt%20 == 0 { // then every 10 minutes, an outage can last for days
			log.Printf("warn: %s Attempt %d Failed, Trying Again in %v: %v\n", what, attempt, delay, err)
		}
		if err := sleepBackoff(ctx, delay); err != nil {
			return err
		}
		delay = min(2*delay, maxBackoff)
	}
}

func sleepBackoff(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
