package talkkonnect

import "testing"

// The SSH console and the HTTP API accept commands before Mumble is connected and
// while it reconnects. These used to dereference a nil client or stream.
func TestCommandsWhileNotConnected(t *testing.T) {
	savedConfig, savedIndex, savedConnected := Config, AccountIndex, IsConnected
	savedPlay, savedStream := IsPlayStream, pstream
	defer func() {
		Config, AccountIndex, IsConnected = savedConfig, savedIndex, savedConnected
		IsPlayStream, pstream = savedPlay, savedStream
	}()
	Config = vtParse(t, vtTestDoc) // account 0 is default and has targets 1 and 3
	AccountIndex, IsConnected, IsPlayStream, pstream = 0, false, false, nil

	b := &Talkkonnect{}
	for name, command := range map[string]func(){
		"list online users":      b.cmdListOnlineUsers,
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
