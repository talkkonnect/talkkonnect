package talkkonnect

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func provisioningTest(t *testing.T, handler http.HandlerFunc) (path string) {
	savedConfig := saveConfig()
	t.Cleanup(func() { setConfig(savedConfig) })
	setConfig(&ConfigStruct{})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	dir := t.TempDir()
	provisioning := &Config().Global.Software.AutoProvisioning
	provisioning.URL, provisioning.SaveFilePath, provisioning.SaveFilename = server.URL+"/configs", dir, "talkkonnect.xml"
	return filepath.Join(dir, "talkkonnect.xml")
}

func TestProvisioningFileName(t *testing.T) {
	var asked string
	provisioningTest(t, func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Path
		w.Write([]byte(accountTestDoc))
	})
	want := map[string]string{"device_1": "/configs/device_1.xml", "unit1.xml": "/configs/unit1.xml", "UNIT1.XML": "/configs/UNIT1.XML"}
	if macs, _ := getMacAddr(); len(macs) > 0 {
		want["abc"] = "/configs/" + strings.ReplaceAll(macs[len(macs)-1], ":", "") + ".xml"
	} else {
		want["abc"] = "/configs/abc.xml"
	}
	for tkid, path := range want {
		Config().Global.Software.AutoProvisioning.TkID = tkid
		if _, err := autoProvision(); err != nil || asked != path {
			t.Errorf("tkid %q asked for %q (%v), want %q", tkid, asked, err, path)
		}
	}
}

// Without a config that works the device could not start again.
func TestProvisioningKeepsTheConfigWhenItFails(t *testing.T) {
	answers := map[string]http.HandlerFunc{
		"not a config": func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>Please log in</html>")) },
		"cut off": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "5000")
			w.Write([]byte(accountTestDoc))
		},
		"missing": http.NotFound,
	}
	for name, answer := range answers {
		t.Run(name, func(t *testing.T) {
			path := provisioningTest(t, answer)
			Config().Global.Software.AutoProvisioning.TkID = "device_1"
			os.WriteFile(path, []byte("working config"), 0600)
			if _, err := autoProvision(); err == nil {
				t.Error("no error")
			}
			if got, _ := os.ReadFile(path); string(got) != "working config" {
				t.Errorf("the config became %q", got)
			}
		})
	}
}
