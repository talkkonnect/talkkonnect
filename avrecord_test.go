package talkkonnect

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func recordedBytes(t *testing.T, dir string) (total int64) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.mrec"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if info, err := os.Stat(file); err == nil {
			total += info.Size()
		}
	}
	return total
}

func startTestRecorder(dir string) (chan recordEntry, func()) {
	w := &mrecWriter{
		savePath: dir, baseName: "test", maxFileSize: 1 << 20, indexLogPath: filepath.Join(dir, "index.log"),
		flushInterval: 20 * time.Millisecond, retryDelay: 100 * time.Millisecond,
	}
	entries, stop, done := make(chan recordEntry), make(chan struct{}), make(chan struct{})
	go w.run(entries, stop, done)
	return entries, func() { close(stop); <-done }
}

func sendTestEntry(t *testing.T, entries chan recordEntry) {
	t.Helper()
	select {
	case entries <- recordEntry{payload: []byte{1, 2, 3}, received: time.Now()}:
	case <-time.After(time.Second):
		t.Fatal("the recorder no longer takes packets")
	}
}

const testEntrySize = mrecBlockHeaderSize + 3

// One write error used to end recording until talkkonnect was restarted.
func TestRecorderResumesAfterOpenError(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "share") // not there yet
	entries, finish := startTestRecorder(dir)

	sendTestEntry(t, entries) // fails
	sendTestEntry(t, entries) // dropped, too soon to retry
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	sendTestEntry(t, entries)
	finish()

	if got := recordedBytes(t, dir); got != testEntrySize {
		t.Errorf("recorded %d bytes, want the %d of the last packet", got, testEntrySize)
	}
}

// A full disk only shows when the buffer is flushed.
func TestRecorderResumesAfterFlushError(t *testing.T) {
	dir := t.TempDir()
	w := &mrecWriter{savePath: dir, baseName: "test", maxFileSize: 1 << 20, indexLogPath: filepath.Join(dir, "index.log")}
	entry := recordEntry{payload: []byte{1, 2, 3}, received: time.Now()}

	w.record(entry)
	w.file.Close() // writes fail from here on
	err := w.flush()
	if err == nil {
		t.Fatal("flush did not report the write error")
	}
	w.writeFailed(err)
	w.record(entry)
	w.closeFile()

	if got := recordedBytes(t, dir); got != testEntrySize {
		t.Errorf("recorded %d bytes after the error, want %d", got, testEntrySize)
	}
}
