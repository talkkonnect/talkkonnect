/*
 * talkkonnect headless mumble client/gateway with lcd screen and channel control
 * Copyright (C) 2018-2019, Suvir Kumar <suvir@talkkonnect.com>
 *
 * Bottom CLI cfg commands: set/save/restart with reflect-driven paths (similar idea to
 * github.com/talkkonnect/virtualkeyz2 technician cfg commands).
 */

package talkkonnect

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	cfgLeafCacheMu sync.Mutex
	cfgLeafPaths   []string
	cfgLeafPathSet map[string]struct{}
	cfgLeafConfig  *ConfigStruct // that the paths are of, its lists may have grown since
)

func cfgXMLSegment(sf reflect.StructField) string {
	if sf.Name == "XMLName" {
		return ""
	}
	tag := sf.Tag.Get("xml")
	if tag == "" || tag == "-" {
		return strings.ToLower(sf.Name)
	}
	first := strings.Split(tag, ",")[0]
	if first == "" {
		return strings.ToLower(sf.Name)
	}
	return strings.ToLower(first)
}

func cfgLeafPathsRefresh() {
	cfgLeafCacheMu.Lock()
	defer cfgLeafCacheMu.Unlock()
	config := Config()
	if cfgLeafConfig == config {
		return
	}
	cfgLeafConfig = config
	var out []string
	cfgWalkLeaves(reflect.ValueOf(config).Elem(), "", &out)
	sort.Strings(out)
	cfgLeafPaths = out
	set := make(map[string]struct{}, len(out))
	for _, p := range out {
		set[p] = struct{}{}
	}
	cfgLeafPathSet = set
}

func cfgWalkLeaves(v reflect.Value, prefix string, out *[]string) {
	if !v.IsValid() {
		return
	}
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}

	switch v.Kind() {
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			if sf.PkgPath != "" {
				continue
			}
			seg := cfgXMLSegment(sf)
			if seg == "" {
				continue
			}
			next := seg
			if prefix != "" {
				next = prefix + "." + seg
			}
			cfgWalkLeaves(v.Field(i), next, out)
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return
		}
		for i := 0; i < v.Len(); i++ {
			seg := strconv.Itoa(i)
			next := seg
			if prefix != "" {
				next = prefix + "." + seg
			}
			cfgWalkLeaves(v.Index(i), next, out)
		}
	default:
		if prefix != "" {
			*out = append(*out, prefix)
		}
	}
}

func cfgIsLeafPath(p string) bool {
	cfgLeafPathsRefresh()
	cfgLeafCacheMu.Lock()
	defer cfgLeafCacheMu.Unlock()
	_, ok := cfgLeafPathSet[strings.ToLower(strings.TrimSpace(p))]
	return ok
}

func cfgFilterLeafPathPrefix(lowPrefix string) []string {
	cfgLeafPathsRefresh()
	cfgLeafCacheMu.Lock()
	defer cfgLeafCacheMu.Unlock()
	if lowPrefix == "" {
		return append([]string(nil), cfgLeafPaths...)
	}
	var m []string
	for _, p := range cfgLeafPaths {
		if strings.HasPrefix(strings.ToLower(p), lowPrefix) {
			m = append(m, p)
		}
	}
	return m
}

func cfgStructFieldBySegment(st reflect.Value, seg string) (reflect.Value, error) {
	if st.Kind() != reflect.Struct {
		return reflect.Value{}, fmt.Errorf("not a struct")
	}
	low := strings.ToLower(seg)
	t := st.Type()
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.PkgPath != "" {
			continue
		}
		name := cfgXMLSegment(sf)
		if name == "" {
			continue
		}
		if name == low {
			return st.Field(i), nil
		}
	}
	return reflect.Value{}, fmt.Errorf("unknown field %q", seg)
}

func cfgEnsureSliceLen(sv reflect.Value, want int) error {
	if sv.Kind() != reflect.Slice || !sv.CanSet() {
		return fmt.Errorf("cannot grow slice")
	}
	elem := sv.Type().Elem()
	for sv.Len() <= want {
		z := reflect.New(elem).Elem()
		sv.Set(reflect.Append(sv, z))
	}
	return nil
}

func cfgNavigateSettable(root reflect.Value, path string) (reflect.Value, error) {
	segs := strings.Split(strings.Trim(strings.TrimSpace(path), "."), ".")
	if len(segs) == 1 && segs[0] == "" {
		return reflect.Value{}, fmt.Errorf("empty path")
	}
	cur := root
	for _, seg := range segs {
		for cur.Kind() == reflect.Pointer {
			if cur.IsNil() {
				return reflect.Value{}, fmt.Errorf("nil pointer in path")
			}
			cur = cur.Elem()
		}
		switch cur.Kind() {
		case reflect.Struct:
			nx, err := cfgStructFieldBySegment(cur, seg)
			if err != nil {
				return reflect.Value{}, err
			}
			cur = nx
		case reflect.Slice:
			idx, err := strconv.Atoi(seg)
			if err != nil {
				return reflect.Value{}, fmt.Errorf("invalid slice index %q", seg)
			}
			if !cur.CanSet() {
				return reflect.Value{}, fmt.Errorf("slice not settable")
			}
			if err := cfgEnsureSliceLen(cur, idx); err != nil {
				return reflect.Value{}, err
			}
			cur = cur.Index(idx)
		default:
			return reflect.Value{}, fmt.Errorf("cannot traverse %s via %q", cur.Kind(), seg)
		}
	}
	for cur.Kind() == reflect.Pointer {
		if cur.IsNil() {
			return reflect.Value{}, fmt.Errorf("nil leaf pointer")
		}
		cur = cur.Elem()
	}
	return cur, nil
}

func cfgAssignLeaf(dst reflect.Value, s string) error {
	if !dst.CanSet() {
		return fmt.Errorf("value not settable")
	}
	s = strings.TrimSpace(s)
	switch dst.Kind() {
	case reflect.String:
		dst.SetString(s)
		return nil
	case reflect.Bool:
		b, err := strconv.ParseBool(s)
		if err != nil {
			return err
		}
		dst.SetBool(b)
		return nil
	case reflect.Int64:
		if dst.Type() == reflect.TypeOf(time.Duration(0)) {
			d, err := time.ParseDuration(s)
			if err != nil {
				return err
			}
			dst.SetInt(int64(d))
			return nil
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return err
		}
		dst.SetInt(n)
		return nil
	case reflect.Int32:
		if dst.Type() == reflect.TypeOf(rune(0)) {
			n, err := strconv.ParseInt(s, 10, 32)
			if err != nil {
				return err
			}
			dst.SetInt(n)
			return nil
		}
		n, err := strconv.ParseInt(s, 10, 32)
		if err != nil {
			return err
		}
		dst.SetInt(n)
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16:
		bits := 32
		switch dst.Kind() {
		case reflect.Int8:
			bits = 8
		case reflect.Int16:
			bits = 16
		}
		n, err := strconv.ParseInt(s, 10, bits)
		if err != nil {
			return err
		}
		dst.SetInt(n)
		return nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		bits := 64
		switch dst.Kind() {
		case reflect.Uint8:
			bits = 8
		case reflect.Uint16:
			bits = 16
		case reflect.Uint32:
			bits = 32
		}
		n, err := strconv.ParseUint(s, 10, bits)
		if err != nil {
			return err
		}
		if dst.OverflowUint(n) {
			return fmt.Errorf("overflow")
		}
		dst.SetUint(n)
		return nil
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return err
		}
		dst.SetFloat(f)
		return nil
	case reflect.Struct:
		return fmt.Errorf("cannot set struct %s", dst.Type())
	default:
		return fmt.Errorf("unsupported type %s", dst.Kind())
	}
}

func cfgSetPathValue(path, value string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("empty path")
	}
	if !cfgIsLeafPath(path) {
		return fmt.Errorf("unknown or non-leaf path %q (use Tab after cfg set)", path)
	}
	err := tryChangeConfig(func(config *ConfigStruct) error {
		dst, err := cfgNavigateSettable(reflect.ValueOf(config).Elem(), path)
		if err != nil {
			return err
		}
		return cfgAssignLeaf(dst, value)
	})
	if err != nil {
		return err
	}
	low := strings.ToLower(path)
	cfgMarkUnsaved(low)
	if strings.HasSuffix(low, ".loglevel") || low == "loglevel" {
		ApplyCologMinLevelFromConfig()
	}
	return nil
}

func cfgExtractAfterCfgSetCI(line string) string {
	li := strings.Index(strings.ToLower(line), "cfg set ")
	if li < 0 {
		return ""
	}
	return line[li+len("cfg set "):]
}

func cfgSetSplitPathValue(tail string) (path, value string) {
	tail = strings.TrimSpace(tail)
	if tail == "" {
		return "", ""
	}
	i := strings.IndexByte(tail, ' ')
	if i < 0 {
		return tail, ""
	}
	return strings.TrimSpace(tail[:i]), strings.TrimSpace(tail[i+1:])
}

const cfgCLIUsage = `Usage:
  cfg get <path>            show a setting, or all below a part of a path
  cfg list [text]           show all settings, or those whose line contains text
  cfg set <path> <value>    change a setting in memory
  cfg diff                  show the changes that cfg save would write
  cfg save                  write the changes to the XML config, the previous file is kept as .bak
  cfg restart               restart talkkonnect
  cfg keys                  explain the paths
Notes:
  A path is made of the XML tags, as in global.software.settings.loglevel, and Tab completes it.
  Passwords and tokens are shown as ****. Some settings take effect after cfg restart only.`

// cfgComplete offers what may follow "cfg" and words.
func cfgComplete(words []string) []string {
	if len(words) == 0 {
		return []string{"diff", "get", "help", "keys", "list", "restart", "save", "set"}
	}
	sub := strings.ToLower(words[0])
	switch {
	case len(words) == 1 && (sub == "set" || sub == "get" || sub == "list"):
		return cfgFilterLeafPathPrefix("")
	case len(words) == 2 && sub == "set" && cfgIsLeafPath(words[1]):
		leaf, err := cfgNavigateSettable(reflect.ValueOf(Config()).Elem(), words[1])
		if err == nil && leaf.Kind() == reflect.Bool {
			return []string{"false", "true"}
		}
	}
	return nil
}

// cfgNextParts cuts paths after the part that comes next, there are too many to show whole.
func cfgNextParts(partial string, paths []string) []string {
	start := strings.LastIndexByte(partial, '.') + 1
	seen := make(map[string]struct{})
	var out []string
	for _, path := range paths {
		next, _, _ := strings.Cut(path[start:], ".")
		if _, ok := seen[next]; !ok {
			seen[next] = struct{}{}
			out = append(out, next)
		}
	}
	return out
}

// cfgShow prints the settings that match.
func cfgShow(w io.Writer, match func(path, line string) bool) (shown int) {
	cfgLeafPathsRefresh()
	root := reflect.ValueOf(Config()).Elem()
	var out strings.Builder
	for _, path := range cfgFilterLeafPathPrefix("") {
		leaf, err := cfgNavigateSettable(root, path)
		if err != nil {
			continue
		}
		line := path + " = " + cfgListValue(path, leaf)
		if match(path, line) {
			out.WriteString(line + "\n")
			shown++
		}
	}
	_, _ = io.WriteString(w, out.String())
	return shown
}

// cfgDiff prints what cfg save would change in the file.
func cfgDiff(w io.Writer) error {
	paths := cfgUnsavedPaths()
	data, err := os.ReadFile(strings.TrimSpace(ConfigXMLFile))
	if err != nil {
		return err
	}
	_, inFile, err := cfgParseLeaves(string(data))
	if err != nil {
		return err
	}
	config := Config()
	changes := 0
	for _, path := range paths {
		if err := cfgSameLists(config, inFile, path); err != nil {
			fmt.Fprintf(w, "%s: %v\n", path, err)
			changes++
			continue
		}
		now, err := cfgNavigateSettable(reflect.ValueOf(config).Elem(), path)
		if err != nil {
			continue
		}
		filed := "(not in the file)"
		if old, err := cfgNavigateSettable(reflect.ValueOf(inFile).Elem(), path); err == nil {
			if cfgXMLValue(old) == cfgXMLValue(now) {
				continue
			}
			filed = cfgListValue(path, old)
		}
		fmt.Fprintf(w, "%s: %s -> %s\n", path, filed, cfgListValue(path, now))
		changes++
	}
	if changes == 0 {
		fmt.Fprintln(w, "No unsaved changes.")
	}
	return nil
}

func restartTalkkonnectProcess() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	self, err = filepath.Abs(self)
	if err != nil {
		return err
	}
	runAtExit() // exec does not return
	args := append([]string{self}, os.Args[1:]...)
	env := os.Environ()
	return syscall.Exec(self, args, env)
}

// ApplyCologMinLevelFromConfig applies Config.Global.Software.Settings.Loglevel to the prefix logger.
func ApplyCologMinLevelFromConfig() {
	switch strings.ToLower(strings.TrimSpace(Config().Global.Software.Settings.Loglevel)) {
	case "trace":
		prefixLogSetMinLevel(prefixLevelTrace)
		log.Println("info: Loglevel Set to Trace")
	case "debug":
		prefixLogSetMinLevel(prefixLevelDebug)
		log.Println("info: Loglevel Set to Debug")
	case "info":
		prefixLogSetMinLevel(prefixLevelInfo)
		log.Println("info: Loglevel Set to Info")
	case "warning":
		prefixLogSetMinLevel(prefixLevelWarning)
		log.Println("info: Loglevel Set to Warning")
	case "error":
		prefixLogSetMinLevel(prefixLevelError)
		log.Println("info: Loglevel Set to Error")
	case "alert":
		prefixLogSetMinLevel(prefixLevelAlert)
		log.Println("info: Loglevel Set to Alert")
	default:
		prefixLogSetMinLevel(prefixLevelInfo)
		log.Println("info: Default Loglevel unset in XML config automatically loglevel to Info")
	}
}

func bottomCLIHandleCfgLine(w io.Writer, line string) {
	parts := strings.Fields(strings.TrimSpace(line))
	if len(parts) < 1 || !strings.EqualFold(parts[0], "cfg") {
		return
	}
	if len(parts) < 2 {
		fmt.Fprintln(w, cfgCLIUsage)
		return
	}
	sub := strings.ToLower(parts[1])
	switch sub {
	case "help", "h", "?":
		fmt.Fprintln(w, cfgCLIUsage)
	case "keys":
		paths := cfgFilterLeafPathPrefix("")
		fmt.Fprintf(w, "%d configurable leaf paths (dot-separated XML tag names, lowercase). Examples:\n", len(paths))
		fmt.Fprintf(w, "  cfg set global.software.settings.loglevel debug\n")
		fmt.Fprintf(w, "  cfg set accounts.account.0.username mycall\n")
		fmt.Fprintln(w, "Note: some runtime data (e.g. account slices filled at startup) updates fully after cfg restart.")
		max := 40
		for i, p := range paths {
			if i >= max {
				fmt.Fprintf(w, "... and %d more (Tab-complete after: cfg set )\n", len(paths)-max)
				break
			}
			fmt.Fprintln(w, p)
		}
	case "list", "show", "l":
		text := strings.ToLower(strings.Join(parts[2:], " "))
		if cfgShow(w, func(_, line string) bool { return strings.Contains(strings.ToLower(line), text) }) == 0 {
			fmt.Fprintf(w, "No setting with %q\n", text)
		}
	case "get":
		if len(parts) != 3 {
			fmt.Fprintln(w, "Usage: cfg get <dotted.path>")
			return
		}
		want := strings.TrimSuffix(strings.ToLower(parts[2]), ".")
		if cfgShow(w, func(path, _ string) bool { return path == want || strings.HasPrefix(path, want+".") }) == 0 {
			fmt.Fprintf(w, "cfg get: no setting %q, Tab completes them and cfg list %s searches\n", parts[2], parts[2])
		}
	case "diff":
		if err := cfgDiff(w); err != nil {
			fmt.Fprintf(w, "cfg diff: %v\n", err)
		}
	case "set":
		tail := cfgExtractAfterCfgSetCI(line)
		path, val := cfgSetSplitPathValue(tail)
		if path == "" {
			fmt.Fprintln(w, "Usage: cfg set <dotted.path> <value>")
			fmt.Fprintln(w, "Example: cfg set global.software.settings.loglevel info")
			return
		}
		if err := cfgSetPathValue(path, val); err != nil {
			fmt.Fprintf(w, "cfg set: %v\n", err)
			log.Printf("warn: cfg set: %v", err)
			return
		}
		fmt.Fprintf(w, "Set %q OK (in memory). Use \"cfg save\" to write %s\n", path, ConfigXMLFile)
		log.Printf("info: cfg set %q", path)
	case "save", "write":
		saved, failed, err := cfgSave()
		if err != nil {
			fmt.Fprintf(w, "cfg save: %v\n", err)
			log.Printf("warn: cfg save: %v", err)
			return
		}
		for path, err := range failed {
			fmt.Fprintf(w, "Not saved: %s: %v\n", path, err)
			log.Printf("warn: cfg save: %s not saved: %v", path, err)
		}
		if len(saved) == 0 {
			if len(failed) > 0 {
				return
			}
			fmt.Fprintf(w, "Nothing to save, %s already has every value changed with cfg set\n", ConfigXMLFile)
			return
		}
		fmt.Fprintf(w, "Saved to %s (previous contents in %s.bak): %s\n", ConfigXMLFile, ConfigXMLFile, strings.Join(saved, ", "))
		log.Printf("info: cfg save wrote %q", ConfigXMLFile)
	case "restart", "reboot":
		fmt.Fprintln(w, "Restarting: replacing process via exec (same binary and arguments).")
		log.Println("info: cfg restart — exec same binary")
		bottomCLIDisableLayout()
		bottomCLITerminalHardReset()
		if err := restartTalkkonnectProcess(); err != nil {
			fmt.Fprintf(w, "cfg restart: %v\n", err)
			log.Printf("error: cfg restart: %v", err)
		}
	default:
		fmt.Fprintf(w, "Unknown cfg subcommand %q. Try: cfg keys\n", parts[1])
	}
}

// cfgListValue is the value for the screen, which also goes to remote consoles.
func cfgListValue(path string, v reflect.Value) string {
	value := formatCfgLeafValue(v)
	if cfgSecretPath(path) {
		return maskPassword(value)
	}
	return hideURLPassword(value)
}

func cfgSecretPath(path string) bool {
	for _, seg := range strings.Split(path, ".") {
		if strings.HasSuffix(seg, "password") || seg == "token" {
			return true
		}
	}
	return false
}

func formatCfgLeafValue(v reflect.Value) string {
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return "<nil>"
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case reflect.Int64:
		if v.Type() == reflect.TypeOf(time.Duration(0)) {
			return v.Interface().(time.Duration).String()
		}
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'g', -1, 64)
	default:
		return fmt.Sprint(v.Interface())
	}
}
