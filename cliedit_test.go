package talkkonnect

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/talkkonnect/gumble/gumble"
)

// testConsole types keys at a console and keeps what it prints.
func testConsole(keys string) (*cliConsole, *bytes.Buffer) {
	out := &bytes.Buffer{}
	view := &cliLogView{}
	return &cliConsole{
		in: strings.NewReader(keys), w: out, view: view, input: &cliInput{view: view},
		redraw: func() {}, bell: func() {}, clear: func() {}, stopping: func() {},
	}, out
}

func useHistory(t *testing.T, lines ...string) {
	t.Helper()
	saved, file := bottomCLIHistorySnapshot(), bottomCLIHistoryFile
	t.Cleanup(func() { bottomCLIHistory, bottomCLIHistoryFile = saved, file })
	bottomCLIHistory, bottomCLIHistoryFile = lines, ""
}

func TestLineEditing(t *testing.T) {
	useHistory(t, "vt list", "cfg save", "vt next")
	const up, down, left, right = "\x1b[A", "\x1b[B", "\x1b[D", "\x1b[C"
	for _, tc := range []struct{ name, keys, want string }{
		{"plain", "help", "help"},
		{"thai", "vt whisper สมชาย", "vt whisper สมชาย"},
		{"backspace takes one character", "กข\x7f", "ก"},
		{"insert", "hlp" + left + left + "e", "help"},
		{"home and end", "b\x1b[Ha\x1b[Fc", "abc"},
		{"home and end, other terminals", "b\x1b[1~a\x1bOFc", "abc"},
		{"ctrl-a and ctrl-e", "b\x01a\x05c", "abc"},
		{"delete", "abc\x01\x1b[3~", "bc"},
		{"delete word", "vt set 3\x17", "vt set "},
		{"delete to start and end", "one two" + left + left + left + "\x15", "two"},
		{"delete to end", "one two\x01\x1bf\x0b", "one"},
		{"right stops at the end", "ab" + right + right + "c", "abc"},
		{"ctrl-c clears", "abc\x03d", "d"},
		{"history", up + up, "cfg save"},
		{"history and back to the new line", "new" + up + up + down + down, "new"},
		{"history stops at the oldest", up + up + up + up + up, "vt list"},
		{"search", "\x12save", "cfg save"},
		{"search older", "\x12vt\x12", "vt list"},
		{"search and edit", "\x12save\x1b[D" + "\x7f", "cfg sae"},
		{"search cancelled", "abc\x12save\x07d", "abcd"},
		{"unknown keys", "a\x1b[15~\x1b[[Ab\x00", "ab"},
		{"broken utf-8", "a\xff" + "b", "ab"},
		{"no invisible direction marks", "a\u202eb", "ab"},
	} {
		c, _ := testConsole(tc.keys + "\r")
		if got, err := c.readLine("", true); err != nil || got != tc.want {
			t.Errorf("%s: %q, %v, want %q", tc.name, got, err, tc.want)
		}
	}
}

func TestInputRowFits(t *testing.T) {
	savedConfig := saveConfig()
	t.Cleanup(func() { setConfig(savedConfig) })
	setConfig(&ConfigStruct{}) // the prompt is talkkonnect>
	input := &cliInput{}
	input.setCols(40)
	long := []rune(strings.Repeat("0123456789", 10))
	for cursor := 0; cursor <= len(long); cursor++ {
		input.set("", long, cursor)
		text, move, _ := strings.Cut(string(input.row()), "\033[")
		back := 0
		_, _ = fmt.Sscanf(move, "%dD", &back)
		if len(text) >= 40 {
			t.Fatalf("cursor %d: %d columns", cursor, len(text))
		}
		// the character under the cursor, or none at the end
		if at := len(text) - back; cursor < len(long) && back > 0 && text[at] != byte(long[cursor]) {
			t.Fatalf("cursor %d is at %q", cursor, text[at:])
		}
	}
	// vowels and tone marks take no column
	input.set("", []rune("ที่นี่"), 0)
	if got := string(input.row()); !strings.HasSuffix(got, "\033[2D") {
		t.Errorf("thai: %q", got)
	}
}

func TestHistoryIsKeptWithoutPasswords(t *testing.T) {
	useHistory(t)
	file := filepath.Join(t.TempDir(), "history")
	bottomCLILoadHistoryFrom(file)
	for _, line := range []string{
		"vt list", "vt list", "cfg set accounts.account.0.password hunter2", "cfg set global.hardware.quansheng.token abc",
		"cfg set global.software.remotecontrol.mqtt.settings.mqttbroker tcp://me:hunter2@host", "vt whisper สมชาย",
	} {
		bottomCLIAppendHistory(line)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("%v, %v", info, err)
	}
	bottomCLIHistory, bottomCLIHistoryFile = nil, ""
	bottomCLILoadHistoryFrom(file)
	if got := strings.Join(bottomCLIHistorySnapshot(), "|"); got != "vt list|vt whisper สมชาย" {
		t.Errorf("after a restart: %q", got)
	}
	bottomCLIClearHistory()
	if data, _ := os.ReadFile(file); len(data) > 0 {
		t.Errorf("after clearhist: %q", data)
	}
}

func TestLogViewOfAConsole(t *testing.T) {
	c, out := testConsole("")
	b := &Talkkonnect{}
	useHistory(t)
	shown := func(line string) bool { return c.view.shows([]byte(line + "\n")) }
	if !shown("[  info ] a") {
		t.Error("not shown at first")
	}
	b.cliRun(c, "log pause")
	if shown("[ error ] b") || !strings.Contains(string(c.input.row()), "log paused") {
		t.Error("shown, or no sign of it, while paused")
	}
	b.cliRun(c, "log only Error")
	if shown("\x1b[32m[  info ] c") || !shown("\x1b[31m[ error ] d") {
		t.Error("log only error shows the wrong lines")
	}
	out.Reset()
	b.cliRun(c, "log on")
	if !strings.Contains(out.String(), " 1 lines") || !shown("[  info ] e") {
		t.Errorf("log on: %s", out)
	}

	// the file gets everything, and none of the prompt
	screen, file := &bytes.Buffer{}, &bytes.Buffer{}
	w := newBottomCLILogWriter(screen, file)
	bottomCLIView.set(true, "")
	defer bottomCLIView.set(false, "")
	fmt.Fprintln(w, "held back")
	if screen.Len() > 0 || file.String() != "held back\n" {
		t.Errorf("screen %q, file %q", screen, file)
	}
}

func TestDangerousCommandsAsk(t *testing.T) {
	savedConfig := saveConfig()
	t.Cleanup(func() { setConfig(savedConfig) })
	setConfig(&ConfigStruct{}) // panic function disabled, it says so when it is run
	useHistory(t)
	for _, tc := range []struct {
		line, answer string
		run          bool
	}{
		{"p", "\r", false}, {"p", "n\r", false}, {"p", "", false}, {"p", "y\r", true}, {"p", "YES\r", true}, {"p yes", "", true}, {"p no", "y\r", false},
	} {
		c, out := testConsole(tc.answer)
		c.remote = true
		(&Talkkonnect{}).cliRun(c, tc.line)
		if ran := strings.Contains(out.String(), "panic function is disabled"); ran != tc.run {
			t.Errorf("%q answered %q: %s", tc.line, tc.answer, out)
		}
	}
	for _, name := range []string{"...", "…"} {
		c, out := testConsole("n\r")
		(&Talkkonnect{}).cliRun(c, name)
		if c.closed || !strings.Contains(out.String(), "Not done.") {
			t.Errorf("%s: %s", name, out)
		}
	}
}

// Every name has one meaning, and everything in the table is in the menu and has help.
func TestCommandTable(t *testing.T) {
	seen := make(map[string]bool)
	menu := cliMenu()
	actions := (&Talkkonnect{}).remoteAPICommandHandlers()
	for _, command := range cliCommands {
		for _, name := range command.names {
			if seen[name] {
				t.Errorf("%q is there twice", name)
			}
			seen[name] = true
			if _, ok := actions[name]; ok {
				t.Errorf("%q hides an API action", name)
			}
			var out bytes.Buffer
			cliHelp(&out, name)
			if len(out.String()) < 10 || strings.HasPrefix(out.String(), "No command") {
				t.Errorf("help %s: %q", name, &out)
			}
		}
		for _, form := range command.formsShown() {
			if !strings.Contains(menu, form[1]) {
				t.Errorf("%q is not in the menu", form[1])
			}
		}
	}
	for _, line := range strings.Split(menu, "\n") {
		if len([]rune(line)) > 90 {
			t.Errorf("too wide: %s", line)
		}
	}
	for action := range cliAPIArgument {
		if _, ok := actions[action]; !ok {
			t.Errorf("no API action %q", action)
		}
	}
}

func TestCompleteNames(t *testing.T) {
	savedApp, savedConnected, savedConfig := appTalkkonnect, IsConnected.Load(), saveConfig()
	t.Cleanup(func() { appTalkkonnect = savedApp; IsConnected.Store(savedConnected); setConfig(savedConfig) })
	useConfig(t, `<document><global><software><remotecontrol><http enabled="true">
		<command action="joinchannel" funcparamname="value" enabled="true"/><command action="whisperuser" funcparamname="value" enabled="true"/>
		</http></remotecontrol></software></global></document>`)
	root := &gumble.Channel{ID: 0, Name: "Root", Children: gumble.Channels{}}
	client := &gumble.Client{Channels: gumble.Channels{0: root}, Users: gumble.Users{}}
	add := func(id uint32, name string, parent *gumble.Channel) *gumble.Channel {
		channel := &gumble.Channel{ID: id, Name: name, Parent: parent, Children: gumble.Channels{}}
		parent.Children[id], client.Channels[id] = channel, channel
		return channel
	}
	ops := add(1, "Ops", root)
	add(2, "North Side", ops)
	for i, name := range []string{"สมชาย", "สมหญิง", "John Smith", "evil\x1b[2J"} {
		client.Users[uint32(i+1)] = &gumble.User{Session: uint32(i + 1), Name: name}
	}
	b := testUnit(client, nil)
	appTalkkonnect = b
	IsConnected.Store(true)

	for _, tc := range []struct{ line, want, choices string }{
		{"vt whisper J", `vt whisper "John Smith" `, ""},
		{`vt whisper "John S`, `vt whisper "John Smith" `, ""},
		{"vt whisper ส", "vt whisper สม", ""}, // whole letters
		{"vt whisper สมช", "vt whisper สมชาย ", ""},
		{"vt whisper e", "vt whisper e", ""},
		{"vt add 3 ch", "vt add 3 channel ", ""},
		{"vt add 3 channel Ops/", `vt add 3 channel "Ops/North Side" `, ""},
		{"joinchannel o", "joinchannel Ops", ""},
		{"whisperuser j", `whisperuser "John Smith" `, ""},
		{"vox o", "vox o", "off on"},
		{"replay m", "replay missed ", ""},
		{"help joi", "help joinchannel ", ""},
	} {
		got, _, choices := cliComplete(tc.line)
		if got != tc.want || strings.Join(choices, " ") != tc.choices {
			t.Errorf("%q became %q %v, want %q %q", tc.line, got, choices, tc.want, tc.choices)
		}
	}

	if q := b.cliAPIQuery(`joinchannel "Ops/North Side"`); q.APIChannel != "Ops,North Side" {
		t.Errorf("joinchannel gets %q", q.APIChannel)
	}
	if q := b.cliAPIQuery("joinchannel Ops,North Side"); q.APIChannel != "Ops,North Side" {
		t.Errorf("joinchannel gets %q", q.APIChannel)
	}
	if q := b.cliAPIQuery("joinchannel Root/Ops"); q.APIChannel != "Ops" {
		t.Errorf("joinchannel gets %q", q.APIChannel)
	}
	if q := b.cliAPIQuery(`whisperuser "John Smith"`); q.APIUser != "John Smith" {
		t.Errorf("whisperuser gets %q", q.APIUser)
	}
}
