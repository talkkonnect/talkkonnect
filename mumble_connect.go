package talkkonnect

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumbleffmpeg"
)

var mumbleReconnectMu sync.Mutex

// mumbleDialTimeout is for connecting, the TLS handshake and the initial state together.
const mumbleDialTimeout = 30 * time.Second

// startSignalShutdownBridge listens for SIGINT/SIGTERM and cancels MasterCtx once.
func (b *Talkkonnect) startSignalShutdownBridge() {
	if b.MasterCtx == nil {
		return
	}
	SafeGo(func() {
		sigs := make(chan os.Signal, 1)
		signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
		defer signal.Stop(sigs)
		select {
		case sig := <-sigs:
			log.Printf("info: Received signal %v, initiating graceful shutdown\n", sig)
			if b.masterCancel != nil {
				b.masterCancel()
			}
		case <-b.MasterCtx.Done():
		}
	})
}

// connectMumbleWithBackoff tries until the server is there. It only gives up when ctx is
// cancelled, or when the server keeps refusing this unit.
func (b *Talkkonnect) connectMumbleWithBackoff(ctx context.Context) error {
	return retryWithBackoff(ctx, "Connecting to Mumble Server "+b.Address, b.tryDialMumbleOnce, loginRefused)
}

// loginRefused is true for what somebody has to put right in the config or on the server. A
// name in use is not among them: it is that of the lost connection until the server notices.
func loginRefused(err error) bool {
	var reject *gumble.RejectError
	if !errors.As(err, &reject) {
		return false
	}
	switch reject.Type {
	case gumble.RejectVersion, gumble.RejectUserName, gumble.RejectUserCredentials, gumble.RejectServerPassword, gumble.RejectNoCertificate:
		return true
	}
	return false
}

func (b *Talkkonnect) tryDialMumbleOnce() error {
	_, err := gumble.Ping(b.Address, time.Second*1, time.Second*5)
	if err != nil {
		return fmt.Errorf("ping: %w", err)
	}
	_, err = gumble.DialWithDialer(&net.Dialer{Timeout: mumbleDialTimeout}, b.Address, b.Config, &b.TLSConfig)
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	log.Printf("info: Connected to Server Successfully\n")
	b.startConnectionContext()
	b.OpenStream()
	pstream.Store(gumbleffmpeg.New(b.Client.Load(), gumbleffmpeg.SourceFile(""), 0))
	IsConnected.Store(true)
	return nil
}

func (b *Talkkonnect) destroyMumbleStreamIfPresent() {
	if playing := pstream.Swap(nil); playing != nil {
		_ = playing.Stop()
	}
	b.Destroy()
}

func (b *Talkkonnect) scheduleMumbleReconnect(reason string) {
	log.Printf("warn: Mumble session ended (%s); reconnecting with exponential backoff\n", reason)
	SafeGo(func() {
		mumbleReconnectMu.Lock()
		defer mumbleReconnectMu.Unlock()

		ctx := b.MasterCtx
		if ctx == nil {
			ctx = context.Background()
		}
		b.destroyMumbleStreamIfPresent()
		IsConnected.Store(false)

		if err := b.connectMumbleWithBackoff(ctx); err != nil {
			if ctx.Err() != nil { // talkkonnect is stopping
				return
			}
			FatalCleanUp("The Mumble Server " + b.Address + " Refuses the Login: " + err.Error())
			return
		}
		if Register[AccountIndex] && b.Client.Load() != nil && !b.Client.Load().Self.IsRegistered() {
			b.Client.Load().Self.Register()
			log.Println("alert: Client Is Now Registered")
		}
		log.Println("info: Mumble session restored after disconnect")
	})
}
