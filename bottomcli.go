/*
 * talkkonnect headless mumble client/gateway with lcd screen and channel control
 * Copyright (C) 2018-2019, Suvir Kumar <suvir@talkkonnect.com>
 *
 * Bottom-terminal interactive CLI: terminal layout and input loop are adapted from
 * github.com/talkkonnect/virtualkeyz2 (virtualkeyz2.go technician menu): DECSTBM
 * scrolling region, reserved bottom status row, synchronized log writes, raw /dev/tty
 * line editing with history and Tab completion.
 */

package talkkonnect

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/term"
)

func bottomTerminalCLIShouldWrap() bool {
	if os.Getenv("TALKKONNECT_NO_BOTTOM_CLI") != "" {
		return false
	}
	return term.IsTerminal(int(os.Stdout.Fd()))
}

var (
	bottomCLIMu            sync.Mutex
	bottomCLIEnabled       bool
	bottomCLITerminalRows  int
	bottomCLIView          cliLogView
	bottomCLIInput         = cliInput{view: &bottomCLIView}
	bottomCLIPromptDefault = "talkkonnect"

	bottomCLISSHLogSinks struct {
		mu    sync.Mutex
		sinks []*bottomCLISSHLogSink
	}
)

// bottomCLISSHLogSink mirrors daemon log lines into an SSH console with DECSTBM layout.
type bottomCLISSHLogSink struct {
	out   *sshSyncedChannelWriter
	rows  func() int
	input *cliInput
}

type bottomCLIEchoWriter struct{}

func (bottomCLIEchoWriter) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 {
		return 0, nil
	}
	bottomCLISyncPrint(func(w io.Writer) {
		_, _ = w.Write(sshBytesToCRLF(p)) // the terminal is raw while a line is typed
	})
	return n, nil
}

func bottomCLIQueryRows() int {
	if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && h >= 2 {
		bottomCLIInput.setCols(w)
		return h
	}
	if s := os.Getenv("LINES"); s != "" {
		var n int
		_, _ = fmt.Sscanf(s, "%d", &n)
		if n >= 2 {
			return n
		}
	}
	return 24
}

func bottomCLIPromptLabel() string {
	if index := configAccountIndex(); index >= 0 {
		if n := strings.TrimSpace(Config().Accounts.Account[index].Name); n != "" {
			return n
		}
	}
	return bottomCLIPromptDefault
}

func bottomCLIMoveToScrollRegionBottomW(w io.Writer, rows int) {
	if rows < 2 {
		return
	}
	_, _ = fmt.Fprintf(w, "\033[%d;1H", rows-1)
}

func bottomCLIPaintInputW(w io.Writer, rows int, input *cliInput) {
	if rows < 2 {
		return
	}
	_, _ = fmt.Fprintf(w, "\033[%d;1H\033[K%s", rows, input.row())
}

func bottomCLIApplyScrollLayoutW(w io.Writer, rows int) {
	if rows < 2 {
		return
	}
	_, _ = fmt.Fprintf(w, "\033[1;%dr", rows-1)
}

func bottomCLIMoveToScrollRegionBottomUnlocked(w io.Writer) {
	if !bottomCLIEnabled || bottomCLITerminalRows < 2 {
		return
	}
	bottomCLIMoveToScrollRegionBottomW(w, bottomCLITerminalRows)
}

func bottomCLIPaintPromptAndDraftUnlocked(w io.Writer) {
	if !bottomCLIEnabled || bottomCLITerminalRows < 2 {
		return
	}
	bottomCLIPaintInputW(w, bottomCLITerminalRows, &bottomCLIInput)
}

func bottomCLIEnableLayout() {
	rows := bottomCLIQueryRows()
	if rows < 2 {
		return
	}
	bottomCLIMu.Lock()
	bottomCLITerminalRows = rows
	bottomCLIEnabled = true
	bottomCLIApplyScrollLayoutW(os.Stdout, rows)
	_, _ = fmt.Fprint(os.Stdout, "\033[1;1H")
	bottomCLIPaintPromptAndDraftUnlocked(os.Stdout)
	bottomCLIMu.Unlock()
}

func bottomCLIDisableLayout() {
	bottomCLIMu.Lock()
	bottomCLIEnabled = false
	_, _ = fmt.Fprint(os.Stdout, "\033[r\n")
	bottomCLIMu.Unlock()
}

func bottomCLITerminalHardReset() {
	const seq = "\033[0m\033[?25h\033[r\033c"
	_, _ = fmt.Fprint(os.Stdout, seq)
	if t, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0); err == nil {
		_, _ = fmt.Fprint(t, seq)
		_ = t.Close()
	}
}

func bottomCLIClearScreenAndRelayout() {
	rows := bottomCLIQueryRows()
	if rows < 2 {
		bottomCLIMu.Lock()
		rows = bottomCLITerminalRows
		bottomCLIMu.Unlock()
	}
	if rows < 2 {
		rows = 24
	}
	bottomCLIMu.Lock()
	defer bottomCLIMu.Unlock()
	bottomCLITerminalRows = rows
	bottomCLIEnabled = true
	_, _ = fmt.Fprint(os.Stdout, "\033[2J\033[1;1H")
	bottomCLIApplyScrollLayoutW(os.Stdout, rows)
	_, _ = fmt.Fprint(os.Stdout, "\033[1;1H")
	bottomCLIPaintPromptAndDraftUnlocked(os.Stdout)
}

func bottomCLISyncPrint(f func(w io.Writer)) {
	bottomCLIMu.Lock()
	defer bottomCLIMu.Unlock()
	bottomCLIMoveToScrollRegionBottomUnlocked(os.Stdout)
	f(os.Stdout)
	bottomCLIPaintPromptAndDraftUnlocked(os.Stdout)
}

// bottomCLILogWriter writes the log above the prompt, and to the file if there is one.
type bottomCLILogWriter struct {
	screen io.Writer
	file   io.Writer
	buf    []byte
}

func newBottomCLILogWriter(screen, file io.Writer) io.Writer {
	return &bottomCLILogWriter{screen: screen, file: file}
}

func (c *bottomCLILogWriter) Write(p []byte) (n int, err error) {
	n = len(p)
	c.buf = append(c.buf, p...)
	for {
		idx := bytes.IndexByte(c.buf, '\n')
		if idx < 0 {
			return n, nil
		}
		line := c.buf[:idx+1]
		c.buf = append([]byte(nil), c.buf[idx+1:]...)
		bottomCLIMu.Lock()
		if bottomCLIView.shows(line) {
			bottomCLIMoveToScrollRegionBottomUnlocked(c.screen)
			_, _ = c.screen.Write(line)
			bottomCLIPaintPromptAndDraftUnlocked(c.screen)
		}
		if c.file != nil {
			_, _ = c.file.Write(line)
		}
		bottomCLIMu.Unlock()
		bottomCLIBroadcastLogLineToSSH(line)
	}
}

// bottomCLISSHMirrorLogWriter forwards log bytes to downstream (file/stdout) and mirrors
// complete lines to active SSH daemon consoles. Used when stdout is not a TTY (typical
// go-daemon child): without this, bottomCLIBroadcastLogLineToSSH is never invoked because
// newBottomCLILogWriter is not installed.
type bottomCLISSHMirrorLogWriter struct {
	down io.Writer
	buf  []byte
}

func newBottomCLISSHMirrorLogWriter(downstream io.Writer) io.Writer {
	return &bottomCLISSHMirrorLogWriter{down: downstream}
}

func (c *bottomCLISSHMirrorLogWriter) Write(p []byte) (n int, err error) {
	n = len(p)
	c.buf = append(c.buf, p...)
	for {
		idx := bytes.IndexByte(c.buf, '\n')
		if idx < 0 {
			return n, nil
		}
		line := c.buf[:idx+1]
		c.buf = append([]byte(nil), c.buf[idx+1:]...)
		if _, err = c.down.Write(line); err != nil {
			return n, err
		}
		bottomCLIBroadcastLogLineToSSH(colorizePlainPrefixLogLineForSSH(line))
	}
}

func bottomCLISSHRegisterLogSink(out *sshSyncedChannelWriter, rows func() int, input *cliInput) *bottomCLISSHLogSink {
	sk := &bottomCLISSHLogSink{out: out, rows: rows, input: input}
	bottomCLISSHLogSinks.mu.Lock()
	bottomCLISSHLogSinks.sinks = append(bottomCLISSHLogSinks.sinks, sk)
	bottomCLISSHLogSinks.mu.Unlock()
	return sk
}

func bottomCLISSHUnregisterLogSink(sk *bottomCLISSHLogSink) {
	if sk == nil {
		return
	}
	bottomCLISSHLogSinks.mu.Lock()
	defer bottomCLISSHLogSinks.mu.Unlock()
	for i, x := range bottomCLISSHLogSinks.sinks {
		if x == sk {
			bottomCLISSHLogSinks.sinks = append(bottomCLISSHLogSinks.sinks[:i], bottomCLISSHLogSinks.sinks[i+1:]...)
			return
		}
	}
}

func bottomCLIBroadcastLogLineToSSH(line []byte) {
	bottomCLISSHLogSinks.mu.Lock()
	sinks := append([]*bottomCLISSHLogSink(nil), bottomCLISSHLogSinks.sinks...)
	bottomCLISSHLogSinks.mu.Unlock()
	for _, sk := range sinks {
		if sk == nil || sk.out == nil || !sk.input.view.shows(line) {
			continue
		}
		rs := sk.rows()
		sk.out.WithWireLock(func(w io.Writer) {
			if rs >= 2 {
				bottomCLIMoveToScrollRegionBottomW(w, rs)
				_, _ = w.Write(sshBytesToCRLF(line))
				bottomCLIPaintInputW(w, rs, sk.input)
			} else {
				_, _ = w.Write(sshBytesToCRLF(line))
			}
		})
	}
}

func bottomCLIOnWinch() {
	bottomCLIMu.Lock()
	defer bottomCLIMu.Unlock()
	if !bottomCLIEnabled {
		return
	}
	rows := bottomCLIQueryRows()
	if rows < 2 {
		return
	}
	bottomCLITerminalRows = rows
	bottomCLIApplyScrollLayoutW(os.Stdout, rows)
	bottomCLIPaintPromptAndDraftUnlocked(os.Stdout)
}

func (b *Talkkonnect) runBottomTerminalCLI() {
	// Brief yield so the first log lines flush; layout runs before later Init/ClientStart logs.
	time.Sleep(50 * time.Millisecond)

	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		log.Printf("info: Bottom CLI skipped (no /dev/tty: %v). Set TALKKONNECT_NO_BOTTOM_CLI=1 to silence tries.", err)
		return
	}
	defer tty.Close()

	bottomCLILoadHistory()
	bottomCLIEnableLayout()
	defer bottomCLIView.set(false, "") // nobody could switch the log on again

	sigCh := make(chan os.Signal, 4)
	signal.Notify(sigCh, syscall.SIGWINCH)
	defer signal.Stop(sigCh)
	go func() {
		for range sigCh {
			bottomCLIOnWinch()
		}
	}()

	redraw := func() {
		bottomCLIMu.Lock()
		defer bottomCLIMu.Unlock()
		bottomCLIPaintPromptAndDraftUnlocked(os.Stdout)
	}
	c := &cliConsole{
		in: tty,
		raw: func() (restore func()) {
			fd := int(tty.Fd())
			old, err := term.MakeRaw(fd)
			if err != nil {
				return func() {} // whole lines then, which works too
			}
			return func() { _ = term.Restore(fd, old) }
		},
		w:      bottomCLIEchoWriter{},
		input:  &bottomCLIInput,
		view:   &bottomCLIView,
		redraw: redraw,
		bell:   func() { _, _ = tty.Write([]byte{'\a'}) },
		clear:  bottomCLIClearScreenAndRelayout,
		stopping: func() {
			bottomCLIDisableLayout()
			bottomCLITerminalHardReset()
		},
	}
	for !c.closed {
		line, err := c.readLine("", true)
		if err != nil {
			bottomCLIDisableLayout()
			if err != io.EOF {
				log.Printf("info: Bottom CLI read ended: %v", err)
			}
			return
		}
		redraw()
		b.cliRun(c, line)
	}
	bottomCLIDisableLayout()
}
