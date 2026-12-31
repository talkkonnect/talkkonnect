package talkkonnect

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	bottomCLIHistoryMax  = 100
	bottomCLIHistoryName = ".talkkonnect_history"
)

var (
	bottomCLIHistoryMu   sync.Mutex
	bottomCLIHistory     []string
	bottomCLIHistoryFile string // empty: not kept
)

// bottomCLILoadHistory continues with the lines typed before the last restart. Without a home
// directory, as for some services, they are not kept.
func bottomCLILoadHistory() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	bottomCLILoadHistoryFrom(filepath.Join(home, bottomCLIHistoryName))
}

func bottomCLILoadHistoryFrom(file string) {
	bottomCLIHistoryMu.Lock()
	defer bottomCLIHistoryMu.Unlock()
	if bottomCLIHistoryFile != "" {
		return // another console did
	}
	bottomCLIHistoryFile = file
	data, err := os.ReadFile(file)
	if err != nil {
		return
	}
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" && !strings.ContainsFunc(line, func(r rune) bool { return !cliTypable(r) }) {
			lines = append(lines, line)
		}
	}
	bottomCLIHistory = append(lines, bottomCLIHistory...)
	bottomCLIHistory = bottomCLIHistory[max(len(bottomCLIHistory)-bottomCLIHistoryMax, 0):]
}

func bottomCLIAppendHistory(line string) {
	line = strings.TrimSpace(line)
	if line == "" || cliHasSecret(line) {
		return
	}
	bottomCLIHistoryMu.Lock()
	defer bottomCLIHistoryMu.Unlock()
	if n := len(bottomCLIHistory); n > 0 && bottomCLIHistory[n-1] == line {
		return
	}
	bottomCLIHistory = append(bottomCLIHistory, line)
	bottomCLIHistory = bottomCLIHistory[max(len(bottomCLIHistory)-bottomCLIHistoryMax, 0):]
	bottomCLISaveHistory()
}

func bottomCLIClearHistory() {
	bottomCLIHistoryMu.Lock()
	defer bottomCLIHistoryMu.Unlock()
	bottomCLIHistory = nil
	bottomCLISaveHistory()
}

func bottomCLISaveHistory() {
	if bottomCLIHistoryFile == "" {
		return
	}
	var data string
	if len(bottomCLIHistory) > 0 {
		data = strings.Join(bottomCLIHistory, "\n") + "\n"
	}
	if err := os.WriteFile(bottomCLIHistoryFile, []byte(data), 0600); err != nil {
		log.Printf("warn: CLI history is not kept: %v", err)
		bottomCLIHistoryFile = ""
	}
}

func bottomCLIHistorySnapshot() []string {
	bottomCLIHistoryMu.Lock()
	defer bottomCLIHistoryMu.Unlock()
	return append([]string(nil), bottomCLIHistory...)
}

// cliHasSecret finds the lines that set a password or token. Everybody with a console can
// step through the history.
func cliHasSecret(line string) bool {
	words := strings.Fields(line)
	if len(words) < 4 || !strings.EqualFold(words[0], "cfg") || !strings.EqualFold(words[1], "set") {
		return false
	}
	value := strings.Join(words[3:], " ")
	return cfgSecretPath(strings.ToLower(words[2])) || strings.Contains(value, "://") && strings.Contains(value, "@")
}
