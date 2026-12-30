package talkkonnect

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/talkkonnect/gumble/gumble"
)

func quickBackoff(t *testing.T) {
	saved := firstBackoff
	firstBackoff = time.Millisecond
	t.Cleanup(func() { firstBackoff = saved })
}

func TestRetryLastsAsLongAsTheOutage(t *testing.T) {
	quickBackoff(t)
	refused := fmt.Errorf("dial: %w", &gumble.RejectError{Type: gumble.RejectServerPassword})
	inUse := fmt.Errorf("dial: %w", &gumble.RejectError{Type: gumble.RejectUsernameInUse})
	down := errors.New("ping: timeout")
	for _, test := range []struct {
		name  string
		fails []error // before it succeeds
		tries int
		want  error
	}{
		{"outage", []error{down, down, down, down, down, down, down, down}, 9, nil},
		{"name in use", []error{inUse, inUse, inUse, inUse, inUse, inUse, inUse}, 8, nil},
		{"wrong password", []error{refused, refused, refused, refused, refused, refused}, maxRefusals, refused},
		{"refused now and then", []error{refused, refused, refused, refused, down, refused, refused}, 8, nil},
	} {
		tries := 0
		err := retryWithBackoff(context.Background(), "Test", func() error {
			if tries++; tries > len(test.fails) {
				return nil
			}
			return test.fails[tries-1]
		}, loginRefused)
		if err != test.want || tries != test.tries {
			t.Errorf("%s: %v after %d tries, want %v after %d", test.name, err, tries, test.want, test.tries)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	if err := retryWithBackoff(ctx, "Test", func() error { return down }, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

// The broker is not there when talkkonnect starts and is switched on later.
func TestMQTTBrokerComesLater(t *testing.T) {
	quickBackoff(t)
	savedConfig, savedClient, savedExit := saveConfig(), MQTTClient.Load(), atomic.LoadInt32(&shutdownExitCode)
	savedRunning := mainLoopRunning.Load()
	mainLoopRunning.Store(true) // giving up must not exit the test
	atomic.StoreInt32(&shutdownExitCode, 0)
	t.Cleanup(func() {
		setConfig(savedConfig)
		MQTTClient.Store(savedClient)
		mainLoopRunning.Store(savedRunning)
		atomic.StoreInt32(&shutdownExitCode, savedExit)
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	useConfig(t, `<document><global><software><remotecontrol><mqtt enabled="true"><settings><mqttbroker>tcp://`+address+`</mqttbroker>
		<mqttsubtopic>tk</mqttsubtopic><mqttid>tk</mqttid></settings></mqtt></remotecontrol></software></global></document>`)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		(&Talkkonnect{MasterCtx: ctx}).mqttsubscribe()
	}()
	time.Sleep(100 * time.Millisecond) // 6 failures, one more than it used to try
	select {
	case <-ended:
		t.Fatal("gave up on the broker")
	default:
	}

	if listener, err = net.Listen("tcp", address); err != nil {
		t.Skip("the port was taken by somebody else: ", err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.Read(make([]byte, 1000))
		conn.Write([]byte{0x20, 2, 0, 0}) // CONNACK
		subscribe := make([]byte, 1000)
		if n, _ := conn.Read(subscribe); n > 3 {
			conn.Write([]byte{0x90, 3, subscribe[2], subscribe[3], 0}) // SUBACK
		}
		io.Copy(io.Discard, conn)
	}()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("not connected to the broker after it was switched on")
	}
	client := *MQTTClient.Load()
	if !client.IsConnected() || atomic.LoadInt32(&shutdownExitCode) != 0 {
		t.Error("not connected, or talkkonnect was told to stop")
	}
	options := client.OptionsReader()
	if wait := options.MaxReconnectInterval(); wait > maxBackoff {
		t.Errorf("waits up to %v after a lost connection", wait)
	}
	client.Disconnect(0)
}

func waitForMessageSounds(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		messageSounds.mu.Lock()
		playing := messageSounds.playing
		messageSounds.mu.Unlock()
		if !playing {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the message sounds do not end")
		}
	}
}

func TestBlockingMessageSoundDoesNotHoldUpTheConnection(t *testing.T) {
	restoreConfig(t)
	savedPlayer := ffplayPath
	defer func() { ffplayPath = savedPlayer }()
	dir := t.TempDir()
	ffplayPath = filepath.Join(dir, "ffplay")
	played := filepath.Join(dir, "played")
	if err := os.WriteFile(ffplayPath, []byte("#!/bin/sh\necho start >> "+played+"\nsleep 0.3\necho end >> "+played+"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal([]byte(`<document><global><software><sounds><sound event="message" file="/m.wav" volume="50" blocking="true" enabled="true"/></sounds></software></global></document>`), Config()); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	afterEarlierMessages(func() { panic("must not end the queue") })
	for i := 0; i < 2; i++ {
		(&Talkkonnect{}).OnTextMessage(&gumble.TextMessageEvent{TextMessage: gumble.TextMessage{Message: "hello"}})
	}
	if took := time.Since(start); took > 250*time.Millisecond {
		t.Errorf("the messages held up the connection for %v", took)
	}
	waitForMessageSounds(t)
	if got, _ := os.ReadFile(played); string(got) != "start\nend\nstart\nend\n" {
		t.Errorf("played %q, want one after the other", got)
	}
}

// stalledTerminal does not read until it is released.
type stalledTerminal struct {
	release chan struct{}
	mu      sync.Mutex
	got     bytes.Buffer
}

func (s *stalledTerminal) Write(p []byte) (int, error) {
	<-s.release
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.got.Write(p)
}

func TestStalledSSHConsoleDoesNotHoldUpTheLog(t *testing.T) {
	terminal := &stalledTerminal{release: make(chan struct{})}
	queue := newSSHOutputQueue(terminal)
	console := &sshDaemonConsoleState{out: &sshSyncedChannelWriter{w: queue, mu: new(sync.Mutex)}}
	console.registerLog()

	logged := make(chan struct{})
	const lines = 3 * sshOutputLimit / 1000
	go func() {
		defer close(logged)
		for i := 0; i < lines; i++ {
			bottomCLIBroadcastLogLineToSSH([]byte(fmt.Sprintf("line %d %s\n", i, strings.Repeat("x", 1000))))
		}
	}()
	select {
	case <-logged:
	case <-time.After(10 * time.Second):
		t.Fatal("logging waits for the terminal")
	}
	queue.mu.Lock()
	waiting, dropped := len(queue.waiting), queue.dropped
	queue.mu.Unlock()
	if waiting > sshOutputLimit || dropped == 0 {
		t.Errorf("%d bytes waiting, %d dropped, want no more than %d", waiting, dropped, sshOutputLimit)
	}

	close(terminal.release)
	for {
		queue.mu.Lock()
		waiting = len(queue.waiting)
		queue.mu.Unlock()
		if waiting == 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	bottomCLIBroadcastLogLineToSSH([]byte("the last one\n"))
	console.unregisterLog()
	queue.flush()
	got := terminal.got.String()
	if !strings.Contains(got, "line 0 ") || !strings.Contains(got, "line 1 ") || !strings.Contains(got, "the last one") {
		t.Error("the terminal does not show the log after it reads again")
	}
}

func TestSSHConsoleClosesWhileStalled(t *testing.T) {
	queue := newSSHOutputQueue(&stalledTerminal{release: make(chan struct{})})
	queue.Write([]byte("bye"))
	start := time.Now()
	queue.flush()
	if took := time.Since(start); took > 2*sshOutputFlushTime {
		t.Errorf("closing took %v", took)
	}
}

func TestGitHubVersion(t *testing.T) {
	savedURL, savedTimeout := gitHubVersionURL, gitHubVersionClient.Timeout
	if savedTimeout <= 0 {
		t.Error("the version check has no timeout")
	}
	t.Cleanup(func() { gitHubVersionURL, gitHubVersionClient.Timeout = savedURL, savedTimeout })
	hang := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			http.ServeFile(w, r, "version.go")
		case "/other":
			fmt.Fprint(w, "const (\n\ttalkkonnectVersion  string = \"9.99.99\"\n)")
		case "/noversion":
			fmt.Fprint(w, "talkkonnectVersion is not here")
		case "/hang":
			w.(http.Flusher).Flush()
			<-hang
		default:
			http.Error(w, `talkkonnectVersion "error"`, http.StatusNotFound)
		}
	}))
	defer server.Close()
	defer close(hang)
	gitHubVersionClient.Timeout = 200 * time.Millisecond
	for path, want := range map[string]string{"/ok": talkkonnectVersion, "/other": "9.99.99", "/noversion": talkkonnectVersion, "/hang": talkkonnectVersion, "/missing": talkkonnectVersion} {
		gitHubVersionURL = server.URL + path
		start := time.Now()
		if got := checkGitHubVersion(); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
		if took := time.Since(start); took > 2*time.Second {
			t.Errorf("%s took %v", path, took)
		}
	}
}
