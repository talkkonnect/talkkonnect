package talkkonnect

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

// fakeAmixer puts a stand-in amixer first on PATH and returns a func with its calls.
func fakeAmixer(t *testing.T) func() string {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	if err := os.WriteFile(filepath.Join(dir, "amixer"), []byte("#!/bin/sh\necho \"$@\" >> "+calls+"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() string {
		data, _ := os.ReadFile(calls)
		return string(data)
	}
}

// Losing the connection while transmitting used to leave the transmit state on, so the
// next PTT press was ignored, and the speaker muted with simplexwithmute.
func TestDisconnectEndsTransmit(t *testing.T) {
	amixer := fakeAmixer(t)
	savedConfig := saveConfig()
	savedConnected := IsConnected.Load()
	savedRunning := mainLoopRunning.Load()
	savedExit := atomic.LoadInt32(&shutdownExitCode)
	defer func() {
		setConfig(savedConfig)
		IsConnected.Store(savedConnected)
		mainLoopRunning.Store(savedRunning)
		atomic.StoreInt32(&shutdownExitCode, savedExit)
	}()
	setConfig(&ConfigStruct{})
	Config().Global.Software.Settings.SimplexWithMute = true
	Config().Global.Software.Settings.OutputDevice = "Speaker"
	mainLoopRunning.Store(true) // a failed reconnect must not exit the test
	atomic.StoreInt32(&shutdownExitCode, 0)

	// With a cancelled daemon context the scheduled reconnect gives up at once.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b := &Talkkonnect{MasterCtx: ctx}
	b.IsTransmitting.Store(true)
	IsConnected.Store(true)
	b.OnDisconnect(&gumble.DisconnectEvent{Type: gumble.DisconnectError})

	if b.IsTransmitting.Load() {
		t.Error("still transmitting after the connection was lost")
	}
	if got := amixer(); !strings.Contains(got, "Speaker unmute") {
		t.Errorf("amixer calls = %q, want the speaker unmuted", got)
	}
	time.Sleep(100 * time.Millisecond)
	mumbleReconnectMu.Lock() // the reconnect goroutine is done
	mumbleReconnectMu.Unlock()
	if atomic.LoadInt32(&shutdownExitCode) != 0 {
		t.Error("stopping while the connection is lost counts as a failure")
	}
}

func TestTransmitStopWhileDisconnected(t *testing.T) {
	savedConnected := IsConnected.Load()
	defer func() { IsConnected.Store(savedConnected) }()
	IsConnected.Store(false)
	b := &Talkkonnect{}
	b.IsTransmitting.Store(true)
	b.TransmitStop(false)
	if b.IsTransmitting.Load() {
		t.Error("still transmitting after releasing PTT while disconnected")
	}
}
