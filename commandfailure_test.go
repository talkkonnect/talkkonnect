package talkkonnect

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/talkkonnect/gumble/gumble"
)

const commandFailureTestDoc = `<document type="talkkonnect/xml"><global><software><remotecontrol><http enabled="true">
<command action="joinchannel" funcparamname="value" message="Join" enabled="true"/>
<command action="whisperuser" funcparamname="value" message="Whisper" enabled="true"/>
<command action="channelup" funcparamname="" message="Up" enabled="true"/>
<command action="starttransmitting" funcparamname="" message="TX" enabled="true"/>
<command action="replaylast" funcparamname="" message="Replay" enabled="true"/>
<command action="radiovolup" funcparamname="" message="Radio Volume" enabled="true"/>
<command action="showuptime" funcparamname="" message="Uptime" enabled="true"/>
</http></remotecontrol></software></global></document>`

func callHTTPAPI(b *Talkkonnect, query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	b.httpAPI(rec, httptest.NewRequest(http.MethodGet, "/?command="+query, nil))
	return rec
}

// A command that did nothing used to be answered with 200 OK, so a dashboard showed it as done.
func TestFailedCommandsAreAConflict(t *testing.T) {
	savedConfig, savedConnected := saveConfig(), IsConnected.Load()
	defer func() {
		setConfig(savedConfig)
		IsConnected.Store(savedConnected)
	}()
	useConfig(t, commandFailureTestDoc)
	IsConnected.Store(false)
	b := &Talkkonnect{}

	for query, reason := range map[string]string{
		"joinchannel&channel=Lobby": "Not connected to Mumble",
		"whisperuser&user=bob":      "Not connected to Mumble",
		"channelup":                 "Not connected to Mumble",
		"starttransmitting":         "Not connected to Mumble",
		"replaylast":                "No replay, it is disabled",
		"radiovolup":                "internet radio is disabled",
	} {
		rec := callHTTPAPI(b, query)
		body := rec.Body.String()
		if rec.Code != http.StatusConflict || !strings.HasPrefix(body, "409 conflict: ") || strings.Contains(body, "200 OK") {
			t.Errorf("%s: got %d %q, want a 409", query, rec.Code, body)
		}
		if strings.Count(body, reason) != 1 {
			t.Errorf("%s: %q should say %q once", query, body, reason)
		}
	}
	if rec := callHTTPAPI(b, "showuptime"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Uptime:") {
		t.Errorf("showuptime: got %d %q", rec.Code, rec.Body.String())
	}
}

func TestJoinChannelByPathAndRoot(t *testing.T) {
	savedConfig, savedConnected := saveConfig(), IsConnected.Load()
	t.Cleanup(func() {
		setConfig(savedConfig)
		IsConnected.Store(savedConnected)
	})
	useConfig(t, commandFailureTestDoc)
	client, _ := dialTestMumble(t, gumble.NewConfig(), nil)
	IsConnected.Store(true)
	b := &Talkkonnect{}
	b.Client.Store(client)

	for channel, want := range map[string]int{"Lobby": 200, "Root": 200, "Nowhere": 409, "Root,Nowhere": 409} {
		if rec := callHTTPAPI(b, "joinchannel&channel="+channel); rec.Code != want {
			t.Errorf("joinchannel %s: got %d %q, want %d", channel, rec.Code, rec.Body.String(), want)
		}
	}
	if channel := findMumbleChannel(client, "Root"); channel == nil || !channel.IsRoot() {
		t.Errorf("Root is %v", channel)
	}
}
