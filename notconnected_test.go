package talkkonnect

import "testing"

// The SSH console and the HTTP API accept commands before Mumble is connected and
// while it reconnects. These used to dereference a nil client or stream.
func TestCommandsWhileNotConnected(t *testing.T) {
	savedConfig := saveConfig()
	savedIndex := AccountIndex
	savedConnected := IsConnected.Load()
	savedPlay := IsPlayStream.Load()
	savedStream := pstream.Load()
	defer func() {
		setConfig(savedConfig)
		AccountIndex = savedIndex
		IsConnected.Store(savedConnected)
		IsPlayStream.Store(savedPlay)
		pstream.Store(savedStream)
	}()
	useConfig(t, vtTestDoc) // account 0 is default and has targets 1 and 3
	AccountIndex = 0
	IsConnected.Store(false)
	IsPlayStream.Store(false)
	pstream.Store(nil)

	b := &Talkkonnect{}
	for name, command := range map[string]func(){
		"list online users":      ignoreError(b.cmdListOnlineUsers),
		"set user voice target":  func() { b.cmdSendVoiceTargets(1) },
		"set other voice target": func() { b.cmdSendVoiceTargets(3) },
		"stop the stream":        func() { b.playIntoStream("x.wav", 50) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("panic: %v", r)
				}
			}()
			command()
		})
	}
}
