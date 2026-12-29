package talkkonnect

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
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumble/MumbleProto"
	"github.com/talkkonnect/gumble/gumbleutil"
)

// dialTestMumble connects a gumble client to an in-process server that has one user,
// session 1 "tk", in the root channel, and a channel 50 "Lobby" below it. It returns the client and the server's side of
// the connection; onPacket gets everything the client sends after connecting.
func dialTestMumble(t *testing.T, config *gumble.Config, onPacket func(conn *gumble.Conn, packetType uint16, data []byte)) (*gumble.Client, *gumble.Conn) {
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

	server := make(chan *gumble.Conn, 1)
	go func() {
		raw, err := listener.Accept()
		if err != nil {
			return
		}
		conn := gumble.NewConn(raw)
		for {
			packetType, data, err := conn.ReadPacket()
			if err != nil {
				return
			}
			if packetType == 2 { // Authenticate
				conn.WriteProto(&MumbleProto.ChannelState{ChannelId: proto.Uint32(0), Name: proto.String("Root")})
				conn.WriteProto(&MumbleProto.ChannelState{ChannelId: proto.Uint32(50), Parent: proto.Uint32(0), Name: proto.String("Lobby")})
				conn.WriteProto(&MumbleProto.UserState{Session: proto.Uint32(1), Name: proto.String("tk"), ChannelId: proto.Uint32(0)})
				conn.WriteProto(&MumbleProto.ServerSync{Session: proto.Uint32(1)})
				server <- conn
				continue
			}
			if onPacket != nil {
				onPacket(conn, packetType, data)
			}
		}
	}()

	disconnected := make(chan struct{})
	config.Attach(gumbleutil.Listener{Disconnect: func(*gumble.DisconnectEvent) { close(disconnected) }})
	client, err := gumble.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, listener.Addr().String(), config, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	// Wait for gumble's goroutine to end, it may still use state the test restores in a
	// cleanup it registered earlier.
	t.Cleanup(func() {
		client.Disconnect()
		<-disconnected
	})
	return client, <-server
}
