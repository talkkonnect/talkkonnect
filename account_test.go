package talkkonnect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/golang/protobuf/proto"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/talkkonnect/gumble/gumble/MumbleProto"
)

const accountTestDoc = `<document><accounts>
	<account name="spare" default="false"><serverandport>spare:1</serverandport>
		<listentochannels><channel>Root2</channel></listentochannels></account>
	<account name="first" default="true"><serverandport>first:1</serverandport>
		<listentochannels><channel>Lobby</channel><channel>Gone</channel></listentochannels></account>
	<account name="second" default="true"><serverandport>second:1</serverandport></account>
</accounts></document>`

func accountTest(t *testing.T) {
	savedConfig := saveConfig()
	savedIndex := AccountIndex
	savedConnected := IsConnected.Load()
	savedCount, savedName, savedServer := AccountCount, Name, Server
	t.Cleanup(func() {
		setConfig(savedConfig)
		AccountIndex = savedIndex
		IsConnected.Store(savedConnected)
		AccountCount, Name, Server = savedCount, savedName, savedServer
	})
	useConfig(t, accountTestDoc)
	AccountIndex = 0
}

// AccountIndex counts only the accounts marked default, not all of those in the file.
func TestListenToChannelsOfTheAccountInUse(t *testing.T) {
	accountTest(t)
	listening := make(chan []uint32, 1)
	client, _ := dialTestMumble(t, gumble.NewConfig(), func(conn *gumble.Conn, packetType uint16, data []byte) {
		var state MumbleProto.UserState
		if packetType == 9 && proto.Unmarshal(data, &state) == nil {
			listening <- state.ListeningChannelAdd
		}
	})
	IsConnected.Store(true)
	testUnit(client, nil).listeningToChannels("start")
	if got := <-listening; len(got) != 1 || got[0] != 50 {
		t.Errorf("listening to channels %v, want 50, the Lobby", got)
	}
	if got := bottomCLIPromptLabel(); got != "first" {
		t.Errorf("prompt = %q, want the account in use", got)
	}
}

func TestStartAccountIndex(t *testing.T) {
	accountTest(t)
	AccountCount = 2
	for _, test := range []struct {
		next int
		flag string
		want int
	}{{0, "0", 0}, {0, "1", 1}, {1, "0", 1}, {0, "2", 0}, {0, "-1", 0}, {2, "0", 0}, {0, "x", 0}} {
		Config().Global.Software.Settings.NextServerIndex = test.next
		if got := startAccountIndex(test.flag); got != test.want {
			t.Errorf("nextserverindex %d, -serverindex %s = account %d, want %d", test.next, test.flag, got, test.want)
		}
	}
}

// Autoprovisioning loads the file again after it was replaced.
func TestLoadingAnotherConfigReplacesTheFirst(t *testing.T) {
	accountTest(t)
	path := filepath.Join(t.TempDir(), "talkkonnect.xml")
	for _, doc := range []string{accountTestDoc, strings.ReplaceAll(accountTestDoc, "first", "provisioned")} {
		if err := os.WriteFile(path, []byte(doc), 0600); err != nil {
			t.Fatal(err)
		}
		if err := readxmlconfig(path, false); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(Name, ",") != "provisioned,second" || strings.Join(Server, ",") != "provisioned:1,second:1" || AccountCount != 2 || len(Config().Accounts.Account) != 3 {
		t.Errorf("accounts = %v at %v, %d in the config, want only those of the second file", Name, Server, len(Config().Accounts.Account))
	}
}

func TestSanityCheckOfNextServerIndex(t *testing.T) {
	savedConfig := saveConfig()
	t.Cleanup(func() { setConfig(savedConfig) })
	setConfig(&ConfigStruct{})
	Config().Accounts = vtParse(t, accountTestDoc).Accounts
	Config().Global.Software.Settings.NextServerIndex = 2
	CheckConfigSanity()
	if got := Config().Global.Software.Settings.NextServerIndex; got != 0 {
		t.Errorf("nextserverindex 2 with two accounts became %d, want 0", got)
	}
}
