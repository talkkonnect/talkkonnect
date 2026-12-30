package talkkonnect

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang/protobuf/proto"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumble/MumbleProto"
	"github.com/talkkonnect/gumble/gumbleutil"
)

// fakePlayer replaces ffplay and returns what was played since the last call.
func fakePlayer(t *testing.T) func() string {
	t.Helper()
	dir := t.TempDir()
	played := filepath.Join(dir, "played")
	saved := ffplayPath
	t.Cleanup(func() { ffplayPath = saved })
	ffplayPath = filepath.Join(dir, "ffplay")
	script := "#!/bin/sh\nfor file; do :; done\necho \"<$(basename \"$file\")\" >> " + played + "\nsleep 0.1\necho \">\" >> " + played + "\n"
	if err := os.WriteFile(ffplayPath, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	return func() string {
		time.Sleep(150 * time.Millisecond) // for the server to be heard
		waitForMessageSounds(t)
		got, _ := os.ReadFile(played)
		os.Remove(played)
		return strings.ReplaceAll(string(got), "\n", "")
	}
}

func TestArrivalsInTheChannel(t *testing.T) {
	restoreConfig(t)
	played := fakePlayer(t)
	useConfig(t, `<document><global><software>
		<sounds><sound event="joinedchannel" file="joined.wav" volume="1" enabled="true"/>
			<sound event="leftchannel" file="left.wav" volume="1" enabled="true"/></sounds>
		<tts enabled="true"><sound action="leftjoinedchannel" file="" enabled="true"/></tts></software></global></document>`)
	b := &Talkkonnect{}
	config := gumble.NewConfig()
	config.Attach(gumbleutil.Listener{
		Connect:    func(e *gumble.ConnectEvent) { b.Client.Store(e.Client) },
		UserChange: b.OnUserChange,
	})
	client, conn := dialTestMumble(t, config, nil)
	move := func(session, channel uint32) {
		conn.WriteProto(&MumbleProto.UserState{Session: proto.Uint32(session), ChannelId: proto.Uint32(channel)})
	}
	connect := func(session, channel uint32) {
		conn.WriteProto(&MumbleProto.UserState{Session: proto.Uint32(session), Name: proto.String(fmt.Sprint("user", session)), ChannelId: proto.Uint32(channel)})
	}
	expect := func(what, want string) {
		t.Helper()
		if got := played(); got != want {
			t.Errorf("%s: played %q, want %q", what, got, want)
		}
	}
	roster.update(client, nil, false)

	connect(2, 0)
	expect("somebody joins", "<joined.wav>")
	connect(3, 50)
	expect("somebody connects to another channel", "")
	move(3, 0)
	expect("and comes here", "<joined.wav>")
	move(1, 50)
	expect("talkkonnect moves away", "")
	move(1, 0)
	expect("and back to a busier channel", "")
	move(2, 50)
	expect("somebody leaves", "<left.wav>")
	conn.WriteProto(&MumbleProto.UserRemove{Session: proto.Uint32(2)})
	expect("somebody elsewhere disconnects", "")
	conn.WriteProto(&MumbleProto.UserRemove{Session: proto.Uint32(3)})
	expect("somebody here disconnects", "<left.wav>")

	for session := uint32(20); session < 30; session++ {
		connect(session, 0)
	}
	if got := played(); len(got) > 3*len("<joined.wav>") || strings.Contains(got, "wav<") {
		t.Errorf("10 users at once: played %q", got)
	}

	Config().Global.Software.TTS.Sound[0].File = "own.wav"
	connect(40, 0)
	expect("with a file of its own", "<joined.wav><own.wav>")
}

// Whoever is there already is not announced after connecting, and nobody else instead.
func TestRosterAfterConnecting(t *testing.T) {
	root, lobby := &gumble.Channel{ID: 0, Users: gumble.Users{}}, &gumble.Channel{ID: 50, Users: gumble.Users{}}
	add := func(session uint32, channel *gumble.Channel) *gumble.User {
		user := &gumble.User{Session: session, Channel: channel}
		channel.Users[session] = user
		return user
	}
	client := &gumble.Client{Self: add(1, root)}
	ann := add(2, root)
	add(3, root)

	var r channelRoster
	for _, step := range []struct {
		what         string
		user         *gumble.User
		disconnected bool
		want         rosterChange
	}{
		{"connected", nil, false, rosterMoved},
		{"somebody arrives elsewhere", add(4, lobby), false, rosterSame},
		{"who was there is changed", ann, false, rosterSame},
		{"who was there disconnects", ann, true, rosterLeft},
		{"again", ann, true, rosterSame},
	} {
		if got := r.update(client, step.user, step.disconnected); got != step.want {
			t.Errorf("%s: %v, want %v", step.what, got, step.want)
		}
	}
	if got := r.update(&gumble.Client{Self: client.Self}, nil, false); got != rosterMoved {
		t.Error("a new connection keeps the users of the last one")
	}
}

func TestArrivalText(t *testing.T) {
	for want, names := range map[string][]string{
		"":                                nil,
		"สมชาย Has Joined Channel ":       {"สมชาย"},
		"a and b Have Joined Channel ":    {"a", "b"},
		"a, b and c Have Joined Channel ": {"a", "b", "c"},
		"4 Users Have Joined Channel ":    {"a", "b", "c", "d"},
	} {
		if got := arrivalText(names, hasJoined); got != want {
			t.Errorf("%q: got %q, want %q", names, got, want)
		}
	}
}

func TestDisplayText(t *testing.T) {
	for _, test := range []struct{ in, text, screen string }{
		{"John Smith", "John Smith", "John Smith"},
		{"Meet at 10:30, OK?", "Meet at 10:30, OK?", "Meet at 10:30, OK?"},
		{"<b>AT&amp;T</b> a &lt; b<br/>next\tline ", "AT&T a < b next line", "AT&T a < b next line"},
		{"สมชาย at 5", "สมชาย at 5", "? at 5"},
	} {
		text := displayText(test.in)
		if text != test.text || screenText(text) != test.screen {
			t.Errorf("%q: got %q and %q", test.in, text, screenText(text))
		}
	}
}

func TestSplitRowsKeepsEveryCharacter(t *testing.T) {
	for length := 0; length <= 120; length++ {
		var text strings.Builder
		for i := 0; i < length; i++ {
			text.WriteByte(byte('!' + i%90))
		}
		rows, complete := splitRows(text.String(), 21, oledMessageRows)
		want := text.String()[:min(length, 105)]
		if got := strings.Join(rows, ""); got != want || len(rows) != oledMessageRows || complete != (length <= 105) {
			t.Fatalf("%d characters: %q complete %v", length, rows, complete)
		}
	}
}

func TestPermissionDeniedWithoutChannel(t *testing.T) {
	b := &Talkkonnect{}
	output := logged(t, func() {
		b.OnPermissionDenied(&gumble.PermissionDeniedEvent{Type: gumble.PermissionDeniedPermission, String: "not you"})
	})
	if !strings.Contains(output, "Permission Denied  not you") {
		t.Errorf("logged %q", output)
	}
}

func TestKickReason(t *testing.T) {
	self := &gumble.User{Name: "tk"}
	client := &gumble.Client{Self: self}
	admin := &gumble.User{Name: "admin"}
	kicked := gumble.UserChangeDisconnected | gumble.UserChangeKicked
	for _, test := range []struct {
		event gumble.UserChangeEvent
		want  string
	}{
		{gumble.UserChangeEvent{Type: kicked, User: self, Actor: admin, String: "too loud"}, "talkkonnect Was Kicked by admin, Reason: too loud"},
		{gumble.UserChangeEvent{Type: kicked | gumble.UserChangeBanned, User: &gumble.User{Name: "bob"}, Actor: admin}, "User bob Was Banned by admin, Reason: None Given"},
		{gumble.UserChangeEvent{Type: gumble.UserChangeDisconnected, User: self}, ""},
	} {
		test.event.Client = client
		output := logged(t, func() { logRemoval(&test.event) })
		if !strings.Contains(output, test.want) || test.want == "" && output != "" {
			t.Errorf("logged %q, want %q", output, test.want)
		}
	}
}

// The reason also has to arrive with the end of the connection.
func TestKickReasonReachesOnDisconnect(t *testing.T) {
	ended := make(chan gumble.DisconnectEvent, 1)
	config := gumble.NewConfig()
	config.Attach(gumbleutil.Listener{Disconnect: func(e *gumble.DisconnectEvent) { ended <- *e }})
	_, conn := dialTestMumble(t, config, nil)
	conn.WriteProto(&MumbleProto.UserRemove{Session: proto.Uint32(1), Actor: proto.Uint32(1), Reason: proto.String("too loud")})
	conn.Close()
	select {
	case e := <-ended:
		if e.Type != gumble.DisconnectKicked || e.String != "too loud" {
			t.Errorf("type %v reason %q", e.Type, e.String)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("not disconnected")
	}
}

type slowOLED struct{ fakeOLED }

func (p *slowOLED) Write(text string) (int, error) {
	time.Sleep(20 * time.Millisecond)
	return p.fakeOLED.Write(text)
}

func TestOLEDDrawsInTheBackground(t *testing.T) {
	columns, rows, enabled, kind, screen, dark := OLEDDisplayColumns, OLEDDisplayRows, OLEDEnabled, OLEDInterfacetype, oledScreen, LCDIsDark.Load()
	defer func() {
		drawOLED()
		OLEDDisplayColumns, OLEDDisplayRows, OLEDEnabled, OLEDInterfacetype, oledScreen = columns, rows, enabled, kind, screen
		LCDIsDark.Store(dark)
		oledShown = oledRows{}
	}()
	panel := &slowOLED{}
	OLEDDisplayColumns, OLEDDisplayRows, OLEDEnabled, OLEDInterfacetype = 3, 8, true, "i2c"
	oledScreen = func() oledPanel { return panel }
	LCDIsDark.Store(false)

	oledDrawMu.Lock() // the display is busy
	start := time.Now()
	oledDisplay(false, 5, OLEDStartColumn, "old")
	oledDisplay(true, 0, 0, "")
	for i := 0; i < 5; i++ {
		oledDisplay(false, 2, OLEDStartColumn, fmt.Sprint("b", i))
		oledDisplay(false, 1, OLEDStartColumn, fmt.Sprint("a", i))
	}
	if took := time.Since(start); took > 15*time.Millisecond {
		t.Errorf("the caller waited %v", took)
	}
	oledDrawMu.Unlock()
	drawOLED()
	if got := panel.take(); got != "clear,1:a4 ,2:b4 " {
		t.Errorf("wrote %q", got)
	}
}
