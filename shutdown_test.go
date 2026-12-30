package talkkonnect

import (
	"testing"
	"time"
)

// The clean up ends the main loop, and the process used to be gone before the power was off.
func TestShutdownWaitsForPowerOff(t *testing.T) {
	restoreConfig(t)
	setConfig(&ConfigStruct{})
	savedApp, savedExit, savedOff, savedDelay := appTalkkonnect, exitProcess, powerOff, powerOffDelay
	t.Cleanup(func() {
		appTalkkonnect, exitProcess, powerOff, powerOffDelay = savedApp, savedExit, savedOff, savedDelay
		cleanUpRunning.Store(false)
	})
	events := make(chan string, 10)
	powerOff = func() error { events <- "power off"; return nil }
	exitProcess = func(int) { events <- "exit" }
	powerOffDelay = 300 * time.Millisecond

	b := &Talkkonnect{}
	b.initDaemonLifecycle()
	appTalkkonnect = b
	loop := b.MasterCtx
	go func() { // the end of Init
		<-loop.Done()
		waitForCleanUp()
		events <- "init returned"
	}()
	go CleanUp(true)

	for _, want := range []string{"power off", "exit"} {
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("%q came before %q", got, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("no %q", want)
		}
	}
}

func TestQuitDoesNotPowerOff(t *testing.T) {
	restoreConfig(t)
	setConfig(&ConfigStruct{})
	savedApp, savedExit, savedOff := appTalkkonnect, exitProcess, powerOff
	t.Cleanup(func() {
		appTalkkonnect, exitProcess, powerOff = savedApp, savedExit, savedOff
		cleanUpRunning.Store(false)
	})
	appTalkkonnect = nil
	exited := false
	powerOff = func() error { t.Error("powered off"); return nil }
	exitProcess = func(int) { exited = true }
	CleanUp(false)
	if !exited {
		t.Error("still running")
	}
}
