package talkkonnect

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConfigEditorLogin(t *testing.T) {
	savedDelay := configLoginDelay
	t.Cleanup(func() { configLoginDelay = savedDelay })
	configLoginDelay = 0
	path := webConfigTest(t)
	const lan, local = "192.168.1.20:5000", "127.0.0.1:5000"

	for _, test := range []struct {
		name, password    string // in the config
		from, user, login string
		forwarded         bool
		want              int
	}{
		{name: "no password, network", from: lan, want: 403},
		{name: "no password, network, empty login", from: lan, user: "admin", want: 403},
		{name: "no password, device", from: local, want: 200},
		{name: "no password, device ipv6", from: "[::1]:5000", want: 200},
		{name: "no password, through a proxy", from: local, forwarded: true, want: 403},
		{name: "no login", password: "secret", from: lan, want: 401},
		{name: "no login, device", password: "secret", from: local, want: 401},
		{name: "wrong password", password: "secret", from: lan, user: "admin", login: "Secret", want: 401},
		{name: "wrong user", password: "secret", from: lan, user: "root", login: "secret", want: 401},
		{name: "right login", password: "secret", from: lan, user: "admin", login: "secret", want: 200},
	} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			Config().Global.Software.RemoteControl.ConfigEditor.Username = "admin"
			Config().Global.Software.RemoteControl.ConfigEditor.Password = test.password
			r := httptest.NewRequest(method, "/config", strings.NewReader("xmlcontent=broken"))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.RemoteAddr = test.from
			if test.user != "" {
				r.SetBasicAuth(test.user, test.login)
			}
			if test.forwarded {
				r.Header.Set("X-Forwarded-For", "192.168.1.20")
			}
			w := httptest.NewRecorder()
			(&Talkkonnect{}).httpConfig(w, r)

			want := test.want
			if want == 200 && method == http.MethodPost {
				want = 400 // let in, but this is not a config
			}
			if w.Code != want {
				t.Errorf("%s, %s: status %d, want %d", test.name, method, w.Code, want)
			}
			if test.want != 200 && strings.Contains(w.Body.String(), "host:1") {
				t.Errorf("%s: the config was shown", test.name)
			}
			if (w.Header().Get("WWW-Authenticate") != "") != (test.want == 401) {
				t.Errorf("%s: browser asked for a login = %q", test.name, w.Header().Get("WWW-Authenticate"))
			}
		}
	}

	// a new password applies as soon as it is saved
	doc := strings.Replace(webConfigTestDoc, "<global>", "<global><software><remotecontrol><configeditor><username>me</username><password>new</password></configeditor></remotecontrol></software>", 1)
	Config().Global.Software.RemoteControl.ConfigEditor.Password = ""
	if w := postWebConfig(map[string][]string{"xmlcontent": {doc}}); w.Code != 200 || fileText(t, path) != doc {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if w := postWebConfig(map[string][]string{"xmlcontent": {webConfigTestDoc}}); w.Code != 401 || fileText(t, path) != doc {
		t.Errorf("after setting a password: status %d, want 401", w.Code)
	}
}
