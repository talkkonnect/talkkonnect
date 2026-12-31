package talkkonnect

import (
	"bytes"
	"encoding/xml"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const cfgTestDoc = `<?xml version="1.0" encoding="UTF-8"?>
<document type="talkkonnect/xml">
  <accounts>
    <!-- <account name="old"><username>nobody</username></account> -->
    <account name="one" default="true">
      <serverandport>one:64738</serverandport>
      <username>first</username>
      <password>hunter2</password>
      <tokens><token>opensesame</token></tokens>
    </account>
    <account name="two" default="false">
      <username><!-- call sign -->second</username>
    </account>
  </accounts>
  <global>
    <software>
      <settings>
        <loglevel>info</loglevel> <!-- trace, debug, info -->
        <streamonstartafter>5</streamonstartafter>
      </settings>
      <smtp enabled = 'false'/>
    </software>
  </global>
</document>
`

func useCfgTestDoc(t *testing.T) (file string) {
	t.Helper()
	savedFile, savedConfig := ConfigXMLFile, Config()
	forget := func() {
		cfgUnsavedMu.Lock()
		clear(cfgUnsaved)
		cfgUnsavedMu.Unlock()
		cfgLeafCacheMu.Lock()
		cfgLeafPaths, cfgLeafPathSet, cfgLeafConfig = nil, nil, nil
		cfgLeafCacheMu.Unlock()
	}
	t.Cleanup(func() { ConfigXMLFile = savedFile; setConfig(savedConfig); forget() })
	forget()
	config := &ConfigStruct{}
	if err := xml.Unmarshal([]byte(cfgTestDoc), config); err != nil {
		t.Fatal(err)
	}
	setConfig(config)
	ConfigXMLFile = filepath.Join(t.TempDir(), "talkkonnect.xml")
	if err := os.WriteFile(ConfigXMLFile, []byte(cfgTestDoc), 0600); err != nil {
		t.Fatal(err)
	}
	return ConfigXMLFile
}

func cfgRun(line string) string {
	var out bytes.Buffer
	bottomCLIHandleCfgLine(&out, line)
	return out.String()
}

func TestCfgSaveKeepsTheRestOfTheFile(t *testing.T) {
	file := useCfgTestDoc(t)
	// what the program switches by itself does not belong in the file
	changeConfig(func(config *ConfigStruct) { config.Global.Software.Settings.TXTimeoutSecs = 99 })
	cfgRun("cfg set global.software.settings.streamonstartafter 7s")
	cfgRun("cfg set accounts.account.1.username a & <b>")
	cfgRun("cfg set accounts.account.1.default true")
	cfgRun("cfg set global.software.smtp.enabled true")
	cfgRun("cfg set global.software.smtp.subject alert")
	if out := cfgRun("cfg save"); !strings.HasPrefix(out, "Saved") {
		t.Fatal(out)
	}

	want := strings.NewReplacer(
		"<streamonstartafter>5<", "<streamonstartafter>7000000000<",
		"<!-- call sign -->second", "a &amp; &lt;b&gt;<!-- call sign -->",
		`name="two" default="false"`, `name="two" default="true"`,
		"<smtp enabled = 'false'/>", "<smtp enabled = 'true'>\n        <subject>alert</subject>\n      </smtp>",
	).Replace(cfgTestDoc)
	if got, _ := os.ReadFile(file); string(got) != want {
		t.Errorf("saved:\n%s\nwant:\n%s", got, want)
	}
	if backup, _ := os.ReadFile(file + ".bak"); string(backup) != cfgTestDoc {
		t.Error("the backup is not the previous file")
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0600 {
		t.Errorf("mode %v, %v", info.Mode(), err)
	}
	if out := cfgRun("cfg save"); !strings.HasPrefix(out, "Nothing to save") {
		t.Error(out)
	}
}

func TestCfgSaveRefusesAnotherList(t *testing.T) {
	file := useCfgTestDoc(t)
	cfgRun("cfg set accounts.account.1.username me")
	cfgRun("cfg set global.software.settings.loglevel debug")
	edited := strings.Replace(cfgTestDoc, `<account name="one"`, `<account name="zero"></account><account name="one"`, 1)
	if err := os.WriteFile(file, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	if out := cfgRun("cfg save"); !strings.Contains(out, "Not saved: accounts.account.1.username") {
		t.Error(out)
	}
	if got, _ := os.ReadFile(file); string(got) != strings.Replace(edited, "<loglevel>info<", "<loglevel>debug<", 1) {
		t.Errorf("saved:\n%s", got)
	}
}

// Settings of all kinds find their place in a real config.
func TestCfgXMLUpdateSampleConfigs(t *testing.T) {
	files, _ := filepath.Glob("sample-configs/*.xml")
	if len(files) == 0 {
		t.Fatal("no sample configs")
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			doc := string(data)
			_, config, err := cfgParseLeaves(doc)
			if err != nil {
				t.Skip(err)
			}
			var paths []string
			cfgWalkLeaves(reflect.ValueOf(config).Elem(), "", &paths)
			changed := cloneConfig(config)
			for _, path := range paths {
				leaf, err := cfgNavigateSettable(reflect.ValueOf(changed).Elem(), path)
				if err != nil {
					t.Fatal(err)
				}
				switch {
				case leaf.Kind() == reflect.Bool:
					leaf.SetBool(!leaf.Bool())
				case leaf.CanInt():
					leaf.SetInt(leaf.Int() ^ 1)
				case leaf.CanUint():
					leaf.SetUint(leaf.Uint() ^ 1)
				case leaf.CanFloat():
					leaf.SetFloat(leaf.Float() + 0.3)
				default:
					leaf.SetString(`"x" & <y>`)
				}
			}
			updated, saved, failed, err := cfgXMLUpdate(doc, changed, paths)
			if err != nil {
				t.Fatal(err)
			}
			for path, err := range failed {
				// text between the elements of repeatertone, which nothing reads
				if path != "global.software.sounds.repeatertone.text" {
					t.Errorf("%s: %v", path, err)
				}
			}
			if len(saved) < 1000 {
				t.Errorf("only %d of %d paths saved", len(saved), len(paths))
			}
			if a, b := strings.Count(doc, "<!--"), strings.Count(updated, "<!--"); a != b {
				t.Errorf("%d comments became %d", a, b)
			}
		})
	}
}

func TestCfgListHidesPasswords(t *testing.T) {
	useCfgTestDoc(t)
	out := cfgRun("cfg list")
	for _, secret := range []string{"hunter2", "opensesame"} {
		if strings.Contains(out, secret) {
			t.Errorf("cfg list shows %q", secret)
		}
	}
	for _, line := range []string{"accounts.account.0.password = ****\n", "accounts.account.1.password = \n", "accounts.account.0.username = first\n"} {
		if !strings.Contains(out, line) {
			t.Errorf("cfg list has no %q", line)
		}
	}
}

func TestCfgTabComplete(t *testing.T) {
	useCfgTestDoc(t)
	for _, tc := range []struct {
		line, want string
		bell       bool
		choices    string
	}{
		{"cfg", "cfg ", false, ""},
		{"cfg ", "cfg ", true, "diff get help keys list restart save set"},
		{"cfg s", "cfg s", true, "save set"},
		{"cfg se", "cfg set ", false, ""},
		{"cfg set", "cfg set ", false, ""},
		{"cfg set ", "cfg set ", true, "accounts global"},
		{"cfg set g", "cfg set global.", false, ""},
		{"cfg set global.", "cfg set global.", true, "software hardware radio"},
		{"cfg set global.software.settings.logl", "cfg set global.software.settings.loglevel ", false, ""},
		{"cfg set global.software.settings.loglevel ", "cfg set global.software.settings.loglevel ", true, ""},
		{"cfg set global.software.settings.loglevel de", "cfg set global.software.settings.loglevel de", true, ""},
		{"cfg set nosuch", "cfg set nosuch", true, ""},
		{"cfg save ", "cfg save ", true, ""},
	} {
		got, bell, choices := cliComplete(tc.line)
		if got != tc.want || bell != tc.bell {
			t.Errorf("%q became %q, %v, want %q, %v", tc.line, got, bell, tc.want, tc.bell)
		}
		if !bell {
			continue
		}
		for _, choice := range strings.Fields(tc.choices) {
			found := false
			for _, c := range choices {
				found = found || c == choice
			}
			if !found {
				t.Errorf("%q offers %v, not %q", tc.line, choices, choice)
			}
		}
		if tc.choices == "" && len(choices) > 0 {
			t.Errorf("%q offers %v", tc.line, choices)
		}
	}
}

func TestCfgGetListDiff(t *testing.T) {
	useCfgTestDoc(t)
	for line, want := range map[string]string{
		"cfg get accounts.account.0.username": "accounts.account.0.username = first\n",
		"cfg get accounts.account.0.password": "accounts.account.0.password = ****\n",
		"cfg list hunter2":                    "No setting with \"hunter2\"\n",
		"cfg list = SECOND":                   "accounts.account.1.username = second\n",
		"cfg diff":                            "No unsaved changes.\n",
	} {
		if got := cfgRun(line); got != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
	if out := cfgRun("cfg get global.software.smtp"); strings.Count(out, "\n") < 5 || strings.Contains(out, "loglevel") {
		t.Errorf("cfg get of a section: %s", out)
	}
	cfgRun("cfg set global.software.settings.loglevel debug")
	cfgRun("cfg set accounts.account.0.password other")
	if got, want := cfgRun("cfg diff"), "accounts.account.0.password: **** -> ****\nglobal.software.settings.loglevel: info -> debug\n"; got != want {
		t.Errorf("cfg diff: %q, want %q", got, want)
	}
	cfgRun("cfg save")
	if got := cfgRun("cfg diff"); got != "No unsaved changes.\n" {
		t.Errorf("after cfg save: %q", got)
	}
}
