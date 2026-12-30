package gumble

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang/protobuf/proto"
	"github.com/talkkonnect/gumble/gumble/MumbleProto"
)

// countingListener counts the goroutines that wait for audio, as every listener has them.
type countingListener struct{ running, packets atomic.Int32 }

func (l *countingListener) OnAudioStream(e *AudioStreamEvent) {
	l.running.Add(1)
	go func() {
		defer l.running.Add(-1)
		for range e.C {
			l.packets.Add(1)
		}
	}()
}

func (l *countingListener) wait(t *testing.T, want int32) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if l.running.Load() == want {
			return
		}
	}
	t.Fatalf("%d goroutines wait for audio, want %d", l.running.Load(), want)
}

func speak(t *testing.T, c *Client, session byte) {
	t.Helper()
	user := c.Users[uint32(session)]
	if user == nil {
		user = c.Users.create(uint32(session))
		user.client, user.Channel, user.decoder = c, c.Channels[0], testDecoder{}
	}
	if err := c.handleUDPTunnel([]byte{audioCodecIDOpus << 5, session, 1, 1, 0}); err != nil {
		t.Fatal(err)
	}
}

func TestAudioStreamsEndWithTheUser(t *testing.T) {
	c := testClient()
	listeners := []*countingListener{{}, {}}
	for _, l := range listeners {
		c.Config.AttachAudio(l)
	}
	for session := byte(1); session <= 100; session++ {
		speak(t, c, session)
	}
	speak(t, c, 1) // no second stream
	for session := uint32(2); session <= 100; session++ {
		data, _ := proto.Marshal(&MumbleProto.UserRemove{Session: proto.Uint32(session)})
		if err := c.handleUserRemove(data); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range listeners {
		l.wait(t, 1)
		if l.packets.Load() != 101 {
			t.Errorf("%d packets, want 101", l.packets.Load())
		}
	}
	if n := len(c.Config.AudioListeners.head.streams); n != 1 {
		t.Errorf("%d streams kept, want 1", n)
	}
}

func TestAudioStreamsEndWithTheConnection(t *testing.T) {
	c := testClient()
	l := &countingListener{}
	c.Config.AttachAudio(l)
	speak(t, c, 1)
	local, remote := net.Pipe()
	c.Conn, c.end = NewConn(local), make(chan struct{})
	remote.Close()
	c.readRoutine()
	l.wait(t, 0)
}

func TestAudioStreamsEndWithDetach(t *testing.T) {
	c := testClient()
	stays, goes := &countingListener{}, &countingListener{}
	c.Config.AttachAudio(stays)
	item := c.Config.AttachAudio(goes)
	speak(t, c, 1)
	item.Detach()
	item.Detach() // harmless
	speak(t, c, 1)
	goes.wait(t, 0)
	stays.wait(t, 1)
	if n := len(c.Config.AudioListeners.attached()); n != 1 {
		t.Error("the other listener is disturbed")
	}
}

// Recording and multicast are switched on and off while people speak. For -race.
func TestAudioListenersAttachWhileReceiving(t *testing.T) {
	c := testClient()
	l := &countingListener{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 500; i++ {
			c.Config.AttachAudio(l).Detach()
		}
	}()
	for i := 0; i < 500; i++ {
		speak(t, c, 1)
	}
	<-done
	speak(t, c, 1)
	l.wait(t, 0)
}
