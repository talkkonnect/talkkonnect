package talkkonnect

import "testing"

func vtCurrentValue(accountIndex int) int {
	for _, target := range Config().Accounts.Account[accountIndex].Voicetargets.ID {
		if target.IsCurrent {
			return int(target.Value)
		}
	}
	return -1
}

func vtMoveSetup(t *testing.T, accounts string) {
	savedConfig := saveConfig()
	savedIndex := AccountIndex
	savedConnected := IsConnected.Load()
	t.Cleanup(func() {
		setConfig(savedConfig)
		AccountIndex = savedIndex
		IsConnected.Store(savedConnected)
	})
	useConfig(t, "<document><accounts>"+accounts+"</accounts></document>")
	AccountIndex = 0
	IsConnected.Store(false)
}

// An empty <voicetargets/> used to crash talkkonnect right after connecting.
func TestVoiceTargetsEmpty(t *testing.T) {
	vtMoveSetup(t, `<account default="true"><voicetargets/></account>`)
	markFirstVoiceTargetCurrent()
	(&Talkkonnect{}).VTMove("up")
	(&Talkkonnect{}).VTMove("down")
}

// The account in use is the first default one, not the first one in the file.
func TestVoiceTargetsMoveUsesActiveAccount(t *testing.T) {
	vtMoveSetup(t, `<account default="false"><voicetargets/></account>
		<account default="true"><voicetargets><id value="1"/><id value="3"/><id value="5"/></voicetargets></account>`)
	b := &Talkkonnect{}

	markFirstVoiceTargetCurrent()
	if got := vtCurrentValue(1); got != 1 {
		t.Fatalf("starting target = %v, want 1", got)
	}
	for i, step := range []struct {
		command string
		want    int
	}{{"up", 3}, {"up", 5}, {"up", 1}, {"down", 5}, {"down", 3}} {
		b.VTMove(step.command)
		if got := vtCurrentValue(1); got != step.want {
			t.Errorf("step %v (%v) = target %v, want %v", i, step.command, got, step.want)
		}
	}
}

// Targets added with "vt add" after starting without any have no current one yet.
func TestVoiceTargetsMoveWithoutCurrent(t *testing.T) {
	for command, want := range map[string]int{"up": 1, "down": 3} {
		vtMoveSetup(t, `<account default="true"><voicetargets><id value="1"/><id value="3"/></voicetargets></account>`)
		(&Talkkonnect{}).VTMove(command)
		if got := vtCurrentValue(0); got != want {
			t.Errorf("first %v = target %v, want %v", command, got, want)
		}
	}
}
