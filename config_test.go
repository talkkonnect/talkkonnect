package talkkonnect

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// saveConfig returns the config in use for setConfig at the end of a test, which changes a
// copy of it until then.
func saveConfig() *ConfigStruct {
	saved := Config()
	setConfig(cloneConfig(saved))
	return saved
}

func useConfig(t *testing.T, doc string) {
	config := vtParse(t, doc)
	setConfig(&config)
}

// Everybody reads the config while it is reloaded. Each version of the file has as many
// sounds and profiles as its beacon has seconds, so a mixture is noticed.
func TestReloadWhileTheConfigIsRead(t *testing.T) {
	path := webConfigTest(t)
	write := func(n int) {
		var sounds, profiles string
		for i := 0; i < n; i++ {
			sounds += fmt.Sprintf(`<sound event="s%d" file="http://x/%d" volume="50" enabled="true"/>`, i, n)
			profiles += fmt.Sprintf(`<id value="p%d" enabled="true"><params><localplay>true</localplay></params></id>`, i)
		}
		doc := strings.Replace(webConfigTestDoc, "<global>", fmt.Sprintf(`<global><software><beacon enabled="false"><beacontimersecs>%d</beacontimersecs></beacon><sounds>%s</sounds>
			<memorychannels enabled="true"><channel gpioname="memorychannel1" channelname="a" enabled="true"/></memorychannels></software>`, n, sounds), 1)
		doc = strings.Replace(doc, "</global>", "<multimedia>"+profiles+"</multimedia></global>", 1)
		if err := os.WriteFile(path, []byte(doc), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(1)
	if err := readxmlconfig(path, true); err != nil {
		t.Fatal(err)
	}
	if got := len(Config().Global.Software.Sounds.Sound); got != 1 || Config().Global.Software.Beacon.BeaconTimerSecs != 1 {
		t.Fatalf("the test file is not read as intended: %d sounds, beacon %v", got, Config().Global.Software.Beacon.BeaconTimerSecs)
	}

	stop := make(chan struct{})
	var readers sync.WaitGroup
	for _, read := range []func(){
		func() {
			config := Config()
			n := len(config.Global.Software.Sounds.Sound)
			if want := int(config.Global.Software.Beacon.BeaconTimerSecs); n != want {
				t.Errorf("%d sounds with a beacon of %d", n, want)
			}
			for _, sound := range config.Global.Software.Sounds.Sound {
				if sound.File != fmt.Sprintf("http://x/%d", n) {
					t.Errorf("%s among %d sounds", sound.File, n)
				}
			}
		},
		func() { findEventSound("s0") },
		func() { memoryChannel("memorychannel1") },
		func() { cfgSetPathValue("global.software.settings.streamsendmessage", "true") },
		func() { setVOX(!txAudioConfig().VOX.Enabled) },
	} {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
					read()
					time.Sleep(50 * time.Microsecond)
				}
			}
		}()
	}
	for i := 0; i < 30; i++ {
		write(1 + i%4)
		if err := readxmlconfig(path, true); err != nil {
			t.Error(err)
		}
	}
	close(stop)
	readers.Wait()
}

func TestChangedConfigSharesNothing(t *testing.T) {
	saved := saveConfig()
	defer setConfig(saved)
	useConfig(t, vtTestDoc)
	before := Config()
	name := before.Accounts.Account[0].Name
	target := before.Accounts.Account[0].Voicetargets.ID[0].Value
	changeConfig(func(config *ConfigStruct) {
		config.Accounts.Account[0].Name = "changed"
		config.Accounts.Account[0].Voicetargets.ID[0].Value = 29
	})
	if before.Accounts.Account[0].Name != name || before.Accounts.Account[0].Voicetargets.ID[0].Value != target {
		t.Error("the config somebody may be reading was changed")
	}
	if Config().Accounts.Account[0].Name != "changed" || Config().Accounts.Account[0].Voicetargets.ID[0].Value != 29 {
		t.Error("the change is not in use")
	}
	if err := cfgSetPathValue("global.software.settings.txtimeoutsecs", "soon"); err == nil {
		t.Error("accepted a word for a number")
	}
}

// The profile is looked up, waits for the announcement before it, and is gone by then.
func TestProfileRemovedWhileItWaits(t *testing.T) {
	saved := saveConfig()
	defer setConfig(saved)
	useConfig(t, `<document><global><multimedia><id value="a" enabled="true"><params><localplay>true</localplay></params></id></multimedia></global></document>`)
	if findMultimediaProfileIndex(Config(), "a") != 0 {
		t.Fatal("the test profile is not found")
	}
	announcementPlayMu.Lock()
	done := make(chan any)
	go func() {
		defer func() { done <- recover() }()
		(&Talkkonnect{}).playAnnouncementMedia("a")
	}()
	time.Sleep(100 * time.Millisecond)
	setConfig(&ConfigStruct{})
	announcementPlayMu.Unlock()
	if failure := <-done; failure != nil {
		t.Error("panic: ", failure)
	}
}

// A reload keeps what needs a restart, and takes nothing from a file that is not XML.
func TestReloadKeepsTheRest(t *testing.T) {
	path := webConfigTest(t)
	account := Config().Accounts.Account[0].ServerAndPort
	doc := strings.Replace(webConfigTestDoc, account, "other:1", 1)
	if err := os.WriteFile(path, []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	if err := readxmlconfig(path, true); err != nil || Config().Accounts.Account[0].ServerAndPort != account {
		t.Errorf("%v, server = %q, want %q until the restart", err, Config().Accounts.Account[0].ServerAndPort, account)
	}
	inUse := Config()
	broken := filepath.Join(t.TempDir(), "broken.xml")
	if err := os.WriteFile(broken, []byte("<document><global>"), 0600); err != nil {
		t.Fatal(err)
	}
	if readxmlconfig(broken, true) == nil || Config() != inUse {
		t.Error("the settings were replaced by a broken file")
	}
}
