package talkkonnect

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/talkkonnect/gumble/gumble"
)

// userVolumeTest keeps the volumes of this test in its own directory.
func userVolumeTest(t *testing.T) {
	savedFile := ConfigXMLFile
	ConfigXMLFile = filepath.Join(t.TempDir(), "talkkonnect.xml")
	forgetUserVolumes()
	t.Cleanup(func() {
		saveUserVolumes()
		ConfigXMLFile = savedFile
		forgetUserVolumes()
	})
}

func TestUserVolumeIsKept(t *testing.T) {
	userVolumeTest(t)
	loadUserVolumes() // no file yet
	for user, percent := range map[string]int{"loud": 40, "soft": 200, "silent": 0, "มาสด้า v.1": 70} {
		setUserVolume(user, percent)
	}
	saveUserVolumes()
	forgetUserVolumes()
	loadUserVolumes() // the restart
	for user, want := range map[string]int{"loud": 40, "soft": 200, "silent": 0, "มาสด้า v.1": 70, "other": 100} {
		if got := userVolume(user); got != want {
			t.Errorf("%s is at %d, want %d", user, got, want)
		}
	}

	setUserVolume("loud", 100)
	saveUserVolumes()
	if _, kept := userVolumes.percent["loud"]; kept {
		t.Error("100 is the default and needs no entry")
	}
	for _, broken := range []string{"{", "null", `{"a":900,"b":-1}`} {
		os.WriteFile(userVolumesFile(), []byte(broken), 0600)
		loadUserVolumes()
		if userVolume("a") != 100 || userVolume("b") != 100 {
			t.Errorf("%s is used", broken)
		}
		setUserVolume("c", 50)
	}
}

func TestScalePCM(t *testing.T) {
	frame := func(value int16) []byte {
		raw := make([]byte, 960)
		for i := 0; i < 480; i++ {
			binary.LittleEndian.PutUint16(raw[i*2:], uint16(value))
		}
		return raw
	}
	sample := func(raw []byte, i int) int { return int(int16(binary.LittleEndian.Uint16(raw[i*2:]))) }
	for _, test := range []struct {
		in       int16
		from, to float64
		want     int
	}{{1000, 1, 1, 1000}, {1000, 4, 4, 4000}, {1000, 0, 0, 0}, {30000, 4, 4, 32767}, {-30000, 4, 4, -32768}, {1000, 1, 0.25, 250}} {
		raw := frame(test.in)
		scalePCM(raw, test.from, test.to)
		if got := sample(raw, 479); got != test.want {
			t.Errorf("%d from %v to %v = %d, want %d", test.in, test.from, test.to, got, test.want)
		}
	}
	raw := frame(10000)
	scalePCM(raw, 1, 0)
	for i := 1; i < 480; i++ {
		if step := math.Abs(float64(sample(raw, i) - sample(raw, i-1))); step > 25 {
			t.Fatalf("a step of %v would click", step)
		}
	}
}

func TestSetUserVolumeCommand(t *testing.T) {
	b := listenTest(t, gumble.PermissionListen) // the server has a user called tk
	userVolumeTest(t)
	useConfig(t, `<document type="talkkonnect/xml"><global><software><remotecontrol><http enabled="true">
		<command action="setuservolume" funcparamname="value" message="Volume" enabled="true"/></http></remotecontrol></software></global></document>`)
	for query, want := range map[string]int{
		"&user=tk&volume=150": 200, "&user=nobody&volume=50": 409, "&user=tk&volume=201": 409, "&user=tk&volume=-1": 409,
		"&user=tk": 400, "&volume=50": 400, "&user=tk&volume=loud": 400,
	} {
		if rec := callHTTPAPI(b, "setuservolume"+query); rec.Code != want {
			t.Errorf("%s: %d %q, want %d", query, rec.Code, rec.Body, want)
		}
	}
	if got := b.channelUsersSnapshot(nil); len(got) != 1 || got[0].Volume != 150 {
		t.Errorf("status: %+v", got)
	}
	IsConnected.Store(false)
	if rec := callHTTPAPI(b, "setuservolume&user=tk&volume=100"); rec.Code != 200 || userVolume("tk") != 100 {
		t.Errorf("back to normal while away: %d %q", rec.Code, rec.Body)
	}
	for line, want := range map[string]remoteAPIQuery{
		`setuservolume "John Smith" 60`: {APIUser: "John Smith", APIVolume: 60, APIVolumeSet: true},
		"setuservolume bob 60%":         {APIUser: "bob", APIVolume: 60, APIVolumeSet: true},
		"setuservolume bob":             {},
	} {
		want.Command = "setuservolume"
		if got := b.cliAPIQuery(line); got != want {
			t.Errorf("%s: %+v", line, got)
		}
	}
}

func forgetUserVolumes() {
	userVolumes.mu.Lock()
	userVolumes.percent = nil
	userVolumes.mu.Unlock()
}
