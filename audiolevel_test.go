package talkkonnect

import (
	"testing"
	"time"
)

func TestLevelMeter(t *testing.T) {
	var m levelMeter
	at := func(ms int) time.Time { return levelStart.Add(time.Duration(ms) * time.Millisecond) }
	if m.level(at(0)) != 0 {
		t.Error("a level before there was sound")
	}
	m.observe(at(1000), 80)
	m.observe(at(1010), 30)
	for reader := range 3 {
		if got := m.level(at(1100)); got != 80 {
			t.Errorf("reader %d gets %d, reading must not change the level", reader, got)
		}
	}
	if got := m.level(at(1300)); got != 80 {
		t.Errorf("%d after 300 ms, a client that asks every 300 ms misses the peak", got)
	}
	if got := m.level(at(1360)); got != 0 {
		t.Errorf("%d after 360 ms of silence", got)
	}
	// A quieter sound shows when the loud one is over.
	m.observe(at(2000), 90)
	for ms := 2020; ms <= 2600; ms += 20 {
		m.observe(at(ms), 40)
	}
	if got := m.level(at(2600)); got != 40 {
		t.Errorf("%d, want 40", got)
	}
	// Long after it, in the same place of the ring.
	if got := m.level(at(2600 + 1000*levelSlots*50)); got != 0 {
		t.Errorf("%d much later", got)
	}
}

// TestTwoClientsSeeTheSameLevel is a screen and a web page that ask in turns while transmitting.
func TestTwoClientsSeeTheSameLevel(t *testing.T) {
	loud := []int16{pcmLevelFullScale / 2, -pcmLevelFullScale / 2}
	RecordTXAudioLevel(loud)
	recordRXAudioLevelPCM([]byte{0x10, 0x27}) // 10000
	for client := range 4 {
		if rx, tx := AudioLevelSnapshot(); rx != 50 || tx != 50 {
			t.Errorf("client %d gets rx %d and tx %d, want 50", client, rx, tx)
		}
	}
}

func TestLevelMeterTogether(t *testing.T) {
	var m levelMeter
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 1000 {
			m.observe(time.Now(), i%100)
		}
	}()
	for range 1000 {
		if got := m.level(time.Now()); got < 0 || got > 99 {
			t.Fatalf("level %d", got)
		}
	}
	<-done
}
