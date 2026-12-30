package gumble

import (
	"bytes"
	"net"
	"testing"

	"github.com/talkkonnect/gumble/gumble/varint"
)

type recordedConn struct {
	net.Conn
	writes [][]byte
}

func (c *recordedConn) Write(data []byte) (int, error) {
	c.writes = append(c.writes, append([]byte(nil), data...))
	return len(data), nil
}

func TestPacketIsOneWrite(t *testing.T) {
	recorded := &recordedConn{}
	conn := NewConn(recorded)
	x, y, z := float32(1), float32(2), float32(-2)
	conn.WritePacket(3, []byte("a longer one, whose rest must not stay"))
	conn.WriteAudio(4, 2, 5, true, []byte("voice"), nil, nil, nil)
	conn.WriteAudio(4, 0, 300, false, []byte("voice"), &x, &y, &z)
	conn.WritePacket(3, nil)
	want := [][]byte{
		append([]byte{0, 3, 0, 0, 0, 38}, "a longer one, whose rest must not stay"...),
		append([]byte{0, 1, 0, 0, 0, 9, 0x82, 5, 0xA0, 5}, "voice"...),
		append(append([]byte{0, 1, 0, 0, 0, 21, 0x80, 0x81, 0x2C, 5}, "voice"...), 0, 0, 0x80, 0x3F, 0, 0, 0, 0x40, 0, 0, 0, 0xC0),
		{0, 3, 0, 0, 0, 0},
	}
	if len(recorded.writes) != len(want) {
		t.Fatalf("%d writes, want %d", len(recorded.writes), len(want))
	}
	for i := range want {
		if !bytes.Equal(recorded.writes[i], want[i]) {
			t.Errorf("packet %d = % x, want % x", i, recorded.writes[i], want[i])
		}
	}
}

type sizeEncoder struct{}

func (sizeEncoder) ID() int { return 4 }
func (sizeEncoder) Encode(pcm []int16, _, _ int) ([]byte, error) {
	return []byte{byte(len(pcm) / AudioDefaultFrameSize)}, nil
}
func (sizeEncoder) Reset() {}

func TestSequenceCountsTime(t *testing.T) {
	reader, writer := net.Pipe()
	defer reader.Close()
	c := &Client{Config: NewConfig(), Conn: NewConn(writer), AudioEncoder: sizeEncoder{}}
	go func() {
		outgoing := c.AudioOutgoing()
		for _, units := range []int{2, 2, 1, 6, 2} {
			outgoing <- make(AudioBuffer, units*AudioDefaultFrameSize)
		}
		close(outgoing)
	}()
	server := NewConn(reader)
	for _, want := range []int64{0, 2, 4, 5, 11} {
		_, data, err := server.ReadPacket()
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := varint.Decode(data[1:]); got != want {
			t.Errorf("sequence %d, want %d", got, want)
		}
	}
}
