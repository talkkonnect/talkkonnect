package talkkonnect

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang/protobuf/proto"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumble/MumbleProto"
	"github.com/talkkonnect/gumble/gumbleutil"
)

// The server answers every permission query. OnChannelChange used to send a new
// query for each answer, which flooded the server for as long as it was connected.
func TestPermissionQueriesDoNotLoop(t *testing.T) {
	savedMap, savedTop, savedTopID, savedRoot := AccessableChannelMap, TopChannel, TopChannelID, RootChannel
	defer func() {
		AccessableChannelMap, TopChannel, TopChannelID, RootChannel = savedMap, savedTop, savedTopID, savedRoot
	}()
	AccessableChannelMap = make(map[int]string)
	TopChannel, TopChannelID = nil, 0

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
	defer listener.Close()

	var queries atomic.Int64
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
			switch packetType {
			case 2: // Authenticate
				conn.WriteProto(&MumbleProto.ChannelState{ChannelId: proto.Uint32(0), Name: proto.String("Root")})
				conn.WriteProto(&MumbleProto.UserState{Session: proto.Uint32(1), Name: proto.String("tk"), ChannelId: proto.Uint32(0)})
				conn.WriteProto(&MumbleProto.ServerSync{Session: proto.Uint32(1)})
				server <- conn
			case 20: // PermissionQuery
				queries.Add(1)
				var query MumbleProto.PermissionQuery
				if proto.Unmarshal(data, &query) == nil {
					conn.WriteProto(&MumbleProto.PermissionQuery{
						ChannelId: query.ChannelId, Permissions: proto.Uint32(uint32(gumble.PermissionEnter)),
					})
				}
			}
		}
	}()

	var mu sync.Mutex // the event runs on gumble's goroutine, the checks on this one
	config := gumble.NewConfig()
	config.Attach(gumbleutil.Listener{ChannelChange: func(e *gumble.ChannelChangeEvent) {
		mu.Lock()
		defer mu.Unlock()
		(&Talkkonnect{}).OnChannelChange(e)
	}})
	client, err := gumble.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, listener.Addr().String(), config, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect()
	conn := <-server

	const settle = 300 * time.Millisecond

	conn.WriteProto(&MumbleProto.ChannelState{ChannelId: proto.Uint32(1), Parent: proto.Uint32(0), Name: proto.String("A")})
	time.Sleep(settle)
	if got := queries.Load(); got != 1 {
		t.Fatalf("queries after one channel change = %v, want 1", got)
	}
	mu.Lock()
	if AccessableChannelMap[1] != "A" || TopChannelID != 1 {
		t.Errorf("channel A not recorded as accessable: %v top %v", AccessableChannelMap, TopChannelID)
	}
	mu.Unlock()

	// An ACL edit: the server flushes all permissions and sends only one of them again.
	conn.WriteProto(&MumbleProto.PermissionQuery{
		ChannelId: proto.Uint32(0), Permissions: proto.Uint32(uint32(gumble.PermissionEnter)), Flush: proto.Bool(true),
	})
	time.Sleep(settle)
	if got := queries.Load(); got != 2 {
		t.Errorf("queries after a permission flush = %v, want 2 (channel A asked for once more)", got)
	}
}
