package talkkonnect

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const webConfigTestDoc = `<?xml version="1.0"?>
<document type="talkkonnect/xml">
  <accounts><account name="a" default="true"><serverandport>host:1</serverandport></account></accounts>
  <global><hardware targetboard="pc"><keyboard>
    <command action="channelup" enabled="true"><usbkeyboard scanid="78" enabled="true"/></command>
  </keyboard></hardware></global>
</document>
`

// webConfigTest gives talkkonnect a config file of its own and returns its path.
func webConfigTest(t *testing.T) string {
	savedConfig := saveConfig()
	savedFile, savedUSB, savedTTY := ConfigXMLFile, USBKeyMap, TTYKeyMap
	t.Cleanup(func() {
		setConfig(savedConfig)
		ConfigXMLFile, USBKeyMap, TTYKeyMap = savedFile, savedUSB, savedTTY
	})
	useConfig(t, webConfigTestDoc)
	ConfigXMLFile = filepath.Join(t.TempDir(), "talkkonnect.xml")
	if err := os.WriteFile(ConfigXMLFile, []byte(webConfigTestDoc), 0600); err != nil {
		t.Fatal(err)
	}
	return ConfigXMLFile
}

func postWebConfig(form url.Values, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "http://radio:8080/config", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	r.RemoteAddr = "127.0.0.1:1234"
	w := httptest.NewRecorder()
	(&Talkkonnect{}).httpConfig(w, r)
	return w
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A mistake in the editor used to replace the working file, and talkkonnect could not
// start any more.
func TestWebConfigKeepsFileWhenInvalid(t *testing.T) {
	path := webConfigTest(t)
	for name, content := range map[string]string{
		"empty":              "",
		"broken xml":         strings.Replace(webConfigTestDoc, "</account>", "", 1),
		"cut off":            webConfigTestDoc[:200],
		"wrong type":         strings.Replace(webConfigTestDoc, `scanid="78"`, `scanid="seven"`, 1),
		"no default account": strings.Replace(webConfigTestDoc, `default="true"`, `default="false"`, 1),
		"no server":          strings.Replace(webConfigTestDoc, "host:1", "", 1),
		"text after the end": webConfigTestDoc + "oops",
		"twice":              webConfigTestDoc + webConfigTestDoc[strings.Index(webConfigTestDoc, "<document"):],
		"something else":     "<html></html>",
	} {
		w := postWebConfig(url.Values{"xmlcontent": {content}})
		if fileText(t, path) != webConfigTestDoc {
			t.Fatalf("%s: the file was overwritten", name)
		}
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Not saved") {
			t.Errorf("%s: status %d, want 400 and a message", name, w.Code)
		}
	}
}

func TestWebConfigSaves(t *testing.T) {
	path := webConfigTest(t)
	updated := strings.Replace(webConfigTestDoc, `action="channelup" enabled="true"><usbkeyboard scanid="78"`, `action="channeldown" enabled="true"><usbkeyboard scanid="79"`, 1)

	w := postWebConfig(url.Values{"xmlcontent": {strings.ReplaceAll(updated, "\n", "\r\n")}}, "Origin", "http://radio:8080")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if fileText(t, path) != updated {
		t.Errorf("saved %q, want the text with its line ends as before", fileText(t, path))
	}
	if fileText(t, path+".bak") != webConfigTestDoc {
		t.Error("the previous config is not in the .bak file")
	}
	for _, file := range []string{path, path + ".bak"} {
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0600 {
			t.Errorf("%s: mode %v, want 0600 as before", file, info.Mode())
		}
	}
	if key, found := USBKeyMap[79]; !found || key.Command != "channeldown" || len(USBKeyMap) != 1 {
		t.Errorf("keys after the reload = %v, want the new one only", USBKeyMap)
	}
}

func TestWebConfigFromOtherSite(t *testing.T) {
	path := webConfigTest(t)
	form := url.Values{"xmlcontent": {strings.Replace(webConfigTestDoc, "host:1", "evil:1", 1)}}
	for _, header := range [][]string{{"Origin", "http://evil.example"}, {"Sec-Fetch-Site", "cross-site"}} {
		if w := postWebConfig(form, header...); w.Code != http.StatusForbidden || fileText(t, path) != webConfigTestDoc {
			t.Errorf("%v: status %d, want 403 and the file untouched", header, w.Code)
		}
	}
}

// Two pages open at once, or "vt add" in between, must not undo each other unnoticed.
func TestWebConfigChangedMeanwhile(t *testing.T) {
	path := webConfigTest(t)
	version := func(w *httptest.ResponseRecorder) string {
		t.Helper()
		match := regexp.MustCompile(`name="version" value="([0-9a-f]+)"`).FindStringSubmatch(w.Body.String())
		if match == nil {
			t.Fatal("no version in the page")
		}
		return match[1]
	}
	page := httptest.NewRecorder()
	get := httptest.NewRequest(http.MethodGet, "/config", nil)
	get.RemoteAddr = "127.0.0.1:1234"
	(&Talkkonnect{}).httpConfig(page, get)

	other := strings.Replace(webConfigTestDoc, "host:1", "other:1", 1)
	if err := os.WriteFile(path, []byte(other), 0600); err != nil {
		t.Fatal(err)
	}
	form := url.Values{"xmlcontent": {strings.Replace(webConfigTestDoc, "host:1", "mine:1", 1)}, "version": {version(page)}}
	conflict := postWebConfig(form)
	if conflict.Code != http.StatusConflict || fileText(t, path) != other || !strings.Contains(conflict.Body.String(), "mine:1") {
		t.Fatalf("status %d, want 409, the file untouched and my text in the page", conflict.Code)
	}
	form.Set("version", version(conflict))
	if w := postWebConfig(form); w.Code != http.StatusOK || !strings.Contains(fileText(t, path), "mine:1") {
		t.Errorf("saving again: status %d, want it saved", w.Code)
	}
}

// Ctrl-B with a mistake in the file used to end talkkonnect.
func TestReloadOfBrokenFile(t *testing.T) {
	path := webConfigTest(t)
	savedRunning := mainLoopRunning.Load()
	t.Cleanup(func() { mainLoopRunning.Store(savedRunning); shutdownExitCode = 0 })
	mainLoopRunning.Store(true)
	shutdownExitCode = 0
	if err := os.WriteFile(path, []byte("<document>"), 0600); err != nil {
		t.Fatal(err)
	}
	(&Talkkonnect{}).cmdLiveReload()
	if shutdownExitCode != 0 {
		t.Error("talkkonnect shuts down")
	}
}

// The checks have to see the settings that were just loaded.
func TestReloadChecksNewSettings(t *testing.T) {
	path := webConfigTest(t)
	doc := strings.Replace(webConfigTestDoc, "<global>", `<global><software><sounds><sound event="alert" file="/not/there.wav" volume="50" enabled="true"/></sounds></software>`, 1)
	if err := os.WriteFile(path, []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	if err := readxmlconfig(path, true); err != nil {
		t.Fatal(err)
	}
	if sounds := Config().Global.Software.Sounds.Sound; len(sounds) != 1 || sounds[0].Enabled {
		t.Errorf("sounds = %+v, want the one without a file disabled", sounds)
	}
}
