package gumble

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net"
	"testing"
	"time"

	"github.com/golang/protobuf/proto"
	"github.com/talkkonnect/gumble/gumble/MumbleProto"
)

// dialTestServer dials a server that hands its side of the connection to serve.
func dialTestServer(t *testing.T, timeout time.Duration, serve func(net.Conn)) error {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		if conn, err := listener.Accept(); err == nil {
			serve(conn)
		}
	}()
	done := make(chan error, 1)
	go func() {
		_, err := DialWithDialer(&net.Dialer{Timeout: timeout}, listener.Addr().String(), NewConfig(), &tls.Config{InsecureSkipVerify: true})
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("still dialing")
		return nil
	}
}

func TestDialServerClosesBeforeSync(t *testing.T) {
	err := dialTestServer(t, 0, func(conn net.Conn) {
		conn.Read(make([]byte, 100))
		conn.Close()
	})
	if err == nil {
		t.Error("connected to a server that never synchronized")
	}
}

func TestDialSilentServer(t *testing.T) {
	hold := make(chan struct{})
	defer close(hold)
	err := dialTestServer(t, 500*time.Millisecond, func(conn net.Conn) {
		conn.Read(make([]byte, 100))
		<-hold
		conn.Close()
	})
	if err == nil {
		t.Error("connected to a server that never synchronized")
	}
}

func TestDialRejected(t *testing.T) {
	err := dialTestServer(t, 0, func(conn net.Conn) {
		NewConn(conn).WriteProto(&MumbleProto.Reject{Reason: proto.String("full")})
	})
	if reject, ok := err.(*RejectError); !ok || reject.Reason != "full" {
		t.Errorf("got %v", err)
	}
}

func testClient() *Client {
	c := &Client{Config: NewConfig(), Users: make(Users), Channels: make(Channels), permissions: make(map[uint32]*Permission), state: uint32(StateSynced)}
	c.Channels.create(0).client = c
	return c
}

type testDecoder struct{}

func (testDecoder) ID() int                             { return audioCodecIDOpus }
func (testDecoder) Decode([]byte, int) ([]int16, error) { return make([]int16, 480), nil }
func (testDecoder) Reset()                              {}

func TestVoicePacketWithNegativeLength(t *testing.T) {
	c := testClient()
	c.Users.create(1).decoder = testDecoder{}
	for name, length := range map[string][]byte{
		"-1":        {0xFC},
		"-200":      {0xF8, 0x80, 200},
		"min int64": {0xF4, 0x80, 0, 0, 0, 0, 0, 0, 0},
		"too long":  {5},
	} {
		packet := append([]byte{audioCodecIDOpus << 5, 1, 1}, length...)
		if err := c.handleUDPTunnel(packet); err == nil {
			t.Errorf("length %v accepted", name)
		}
	}
	if err := c.handleUDPTunnel([]byte{audioCodecIDOpus << 5, 1, 1, 2, 0, 0}); err != nil {
		t.Errorf("good packet refused: %v", err)
	}
}

func TestUserStateWithUnknownChannel(t *testing.T) {
	c := testClient()
	user := c.Users.create(7)
	user.client, user.Channel = c, c.Channels[0]
	c.Channels[0].Users[7] = user
	data, err := proto.Marshal(&MumbleProto.UserState{Session: proto.Uint32(7), ChannelId: proto.Uint32(99)})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		c.handleUserState(data)
		c.Do(func() {})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("deadlock")
	}
	if user.Channel != c.Channels[0] || c.Channels[0].Users[7] != user {
		t.Error("the user is no longer in the channel it was in")
	}
}
