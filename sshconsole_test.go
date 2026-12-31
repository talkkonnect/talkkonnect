package talkkonnect

import (
	"bytes"
	"crypto/ed25519"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

type syncedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncedBuffer) waitFor(t *testing.T, text string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if b.has(text) {
			return
		}
	}
	t.Fatalf("%q did not come", text)
}

func (b *syncedBuffer) has(text string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Contains(b.buf.String(), text)
}

// Each SSH console follows the size of its own window, also after another one has closed.
func TestSSHConsolesResizeOnTheirOwn(t *testing.T) {
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	useHistory(t)
	t.Setenv("HOME", t.TempDir()) // for the history
	server := &ssh.ServerConfig{NoClientAuth: true}
	server.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go handleDaemonSSHConn(&Talkkonnect{}, conn, server)
		}
	}()

	open := func(rows int) (*ssh.Client, *ssh.Session, *syncedBuffer) {
		client, err := ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{User: "t", HostKeyCallback: ssh.InsecureIgnoreHostKey()})
		if err != nil {
			t.Fatal(err)
		}
		session, err := client.NewSession()
		if err != nil {
			t.Fatal(err)
		}
		out := &syncedBuffer{}
		session.Stdout = out
		stdin, err := session.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := session.RequestPty("xterm", rows, 80, ssh.TerminalModes{}); err != nil {
			t.Fatal(err)
		}
		if err := session.Shell(); err != nil {
			t.Fatal(err)
		}
		out.waitFor(t, "Type ? for menu")
		if _, err := stdin.Write([]byte("vt whisper สมชาย\x15log help\r")); err != nil {
			t.Fatal(err)
		}
		out.waitFor(t, "Usage:")
		if _, err := stdin.Write([]byte("log status\r")); err != nil {
			t.Fatal(err)
		}
		out.waitFor(t, "Log shown.")
		return client, session, out
	}
	firstClient, first, firstOut := open(30)
	defer firstClient.Close()
	secondClient, _, secondOut := open(40)
	defer secondClient.Close()

	if err := first.WindowChange(50, 80); err != nil {
		t.Fatal(err)
	}
	firstOut.waitFor(t, "\033[1;49r")
	if secondOut.has("\033[1;49r") {
		t.Error("the second console took the size of the first")
	}
	secondClient.Close()
	time.Sleep(50 * time.Millisecond)
	if err := first.WindowChange(60, 80); err != nil {
		t.Fatal(err)
	}
	firstOut.waitFor(t, "\033[1;59r")
}
