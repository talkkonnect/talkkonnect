package talkkonnect

import (
	"strings"
	"testing"
)

type mqttTestMessage struct{ payload string }

func (m mqttTestMessage) Duplicate() bool   { return false }
func (m mqttTestMessage) Qos() byte         { return 0 }
func (m mqttTestMessage) Retained() bool    { return false }
func (m mqttTestMessage) Topic() string     { return "test" }
func (m mqttTestMessage) MessageID() uint16 { return 0 }
func (m mqttTestMessage) Payload() []byte   { return []byte(m.payload) }
func (m mqttTestMessage) Ack()              {}

// A message from the broker must never take the process down.
func TestMQTTCommandsDoNotPanic(t *testing.T) {
	savedConfig := saveConfig()
	defer func() { setConfig(savedConfig) }()
	useConfig(t, `<document><global><software><remotecontrol><mqtt enabled="true"><commands>
		<command action="mute-toggle" enabled="true"/>
		<command action="ttsannouncement" enabled="true"/>
		<command action="relay" enabled="true"/>
	</commands></mqtt></remotecontrol></software></global></document>`)
	if len(Config().Global.Software.RemoteControl.MQTT.Commands.Command) != 3 {
		t.Fatal("test config did not declare the commands")
	}

	for _, payload := range []string{"mute-toggle", "ttsannouncement", "relay 1 on", "relay 1 off", "relay 1 pulse", "relay 1", "relay", ""} {
		t.Run(payload, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("panic: %v", r)
				}
			}()
			(&Talkkonnect{}).onMessageReceived(nil, mqttTestMessage{payload})
		})
	}
}

func TestCallHandler(t *testing.T) {
	b := &Talkkonnect{}
	var got []string
	handlers := map[string]interface{}{"relay": func(command, number string) { got = append(got, command, number) }}

	if _, err := b.Call(handlers, "nosuch"); err == nil || !strings.Contains(err.Error(), "nosuch") {
		t.Errorf("unknown command error = %v, want one naming it", err)
	}
	if _, err := b.Call(handlers, "relay", "on"); err == nil {
		t.Error("wrong number of params accepted")
	}
	if _, err := b.Call(handlers, "relay", "on", "1"); err != nil || strings.Join(got, " ") != "on 1" {
		t.Errorf("valid call = %v, err %v", got, err)
	}
}
