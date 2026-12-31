package talkkonnect

// cfg save writes the values changed with cfg set into the text of talkkonnect.xml, for the
// same reasons as voicetargetxml.go: comments and layout stay. The config in use is not written
// as a whole, because the checks at startup changed it: what they switched off for this run
// would be off in the file as well.

import (
	"encoding/xml"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
)

var (
	cfgUnsavedMu sync.Mutex
	cfgUnsaved   = make(map[string]struct{}) // paths changed with cfg set
)

func cfgMarkUnsaved(path string) {
	cfgUnsavedMu.Lock()
	defer cfgUnsavedMu.Unlock()
	cfgUnsaved[path] = struct{}{}
}

func cfgUnsavedPaths() []string {
	cfgUnsavedMu.Lock()
	defer cfgUnsavedMu.Unlock()
	return slices.Sorted(maps.Keys(cfgUnsaved))
}

// cfgSave writes the changed values to the config file and returns their paths. Those in
// failed could not be saved, and are tried again by the next cfg save.
func cfgSave() (saved []string, failed map[string]error, err error) {
	file := strings.TrimSpace(ConfigXMLFile)
	if file == "" {
		return nil, nil, errors.New("config file path is empty")
	}
	configFileMu.Lock()
	defer configFileMu.Unlock()
	// also held while writing: a cfg set meanwhile must not be taken for saved
	cfgUnsavedMu.Lock()
	defer cfgUnsavedMu.Unlock()

	original, err := os.ReadFile(file)
	if err != nil {
		return nil, nil, err
	}
	paths := slices.Sorted(maps.Keys(cfgUnsaved))

	updated, saved, failed, err := cfgXMLUpdate(string(original), Config(), paths)
	if err != nil {
		return nil, nil, fmt.Errorf("%w, nothing was written", err)
	}
	if len(saved) > 0 {
		if err := validateConfigXML([]byte(updated)); err != nil {
			return nil, nil, fmt.Errorf("%w, nothing was written", err)
		}
		if err := saveConfigFile(file, original, []byte(updated)); err != nil {
			return nil, nil, err
		}
	}
	clear(cfgUnsaved)
	for path := range failed {
		cfgUnsaved[path] = struct{}{}
	}
	return saved, failed, nil
}

// cfgXMLUpdate gives the paths in doc the values they have in config. It returns those that
// were different and those without a place in doc. It fails if anything else would change.
func cfgXMLUpdate(doc string, config *ConfigStruct, paths []string) (updated string, changed []string, failed map[string]error, err error) {
	before, inFile, err := cfgParseLeaves(doc)
	if err != nil {
		return "", nil, nil, err
	}
	want := make(map[string]string)
	failed = make(map[string]error)
	updated = doc
	for _, path := range paths {
		if err := cfgSameLists(config, inFile, path); err != nil {
			failed[path] = err
			continue
		}
		leaf, err := cfgNavigateSettable(reflect.ValueOf(config).Elem(), path)
		if err != nil {
			failed[path] = err
			continue
		}
		value := cfgXMLValue(leaf)
		if old, ok := before[path]; ok && old == value {
			continue
		}
		edited, err := cfgXMLSet(updated, path, value)
		if err != nil {
			failed[path] = err
			continue
		}
		updated = edited
		want[path] = value
		changed = append(changed, path)
	}
	if len(changed) == 0 {
		return doc, nil, failed, nil
	}

	after, _, err := cfgParseLeaves(updated)
	if err != nil {
		return "", nil, nil, fmt.Errorf("the edited config does not parse: %w", err)
	}
	for path, value := range want {
		if after[path] != value {
			return "", nil, nil, fmt.Errorf("%s did not get its value in the edited config", path)
		}
	}
	for path, value := range after {
		if _, ok := want[path]; !ok && before[path] != value {
			return "", nil, nil, fmt.Errorf("%s would change too", path)
		}
	}
	for path := range before {
		if _, ok := after[path]; !ok {
			return "", nil, nil, fmt.Errorf("%s would be lost", path)
		}
	}
	return updated, changed, failed, nil
}

// cfgParseLeaves returns the value of each path in doc, and all of it parsed.
func cfgParseLeaves(doc string) (map[string]string, *ConfigStruct, error) {
	config := &ConfigStruct{}
	if err := xml.Unmarshal([]byte(doc), config); err != nil {
		return nil, nil, err
	}
	root := reflect.ValueOf(config).Elem()
	var paths []string
	cfgWalkLeaves(root, "", &paths)
	leaves := make(map[string]string, len(paths))
	for _, path := range paths {
		if leaf, err := cfgNavigateSettable(root, path); err == nil {
			leaves[path] = cfgXMLValue(leaf)
		}
	}
	return leaves, config, nil
}

// cfgSameLists fails when a list on the way to path is not as long in the file as in use. The
// file was edited since, and the number in path may now stand for another entry.
func cfgSameLists(config, inFile *ConfigStruct, path string) error {
	segs := strings.Split(path, ".")
	for i, seg := range segs {
		if _, err := strconv.Atoi(seg); err != nil {
			continue
		}
		list := strings.Join(segs[:i], ".")
		used, err := cfgNavigateSettable(reflect.ValueOf(config).Elem(), list)
		if err != nil {
			return fmt.Errorf("%s: %w", list, err)
		}
		filed, err := cfgNavigateSettable(reflect.ValueOf(inFile).Elem(), list)
		if err != nil {
			return fmt.Errorf("%s: %w", list, err)
		}
		if used.Len() != filed.Len() {
			return fmt.Errorf("%s has %d entries in the file but %d in use, change it in the file itself", list, filed.Len(), used.Len())
		}
	}
	return nil
}

// cfgXMLValue is a value the way encoding/xml reads it, which for a duration is a number.
func cfgXMLValue(v reflect.Value) string {
	switch {
	case v.CanInt():
		return strconv.FormatInt(v.Int(), 10)
	case v.CanFloat():
		return strconv.FormatFloat(v.Float(), 'g', -1, v.Type().Bits())
	}
	return formatCfgLeafValue(v)
}

// cfgXMLSet replaces the value at path in doc. An element or attribute that is not there is
// added, an entry of a list is not.
func cfgXMLSet(doc, path, value string) (string, error) {
	element, ok := xmlFindElementSpan(doc, "document", 0, len(doc))
	if !ok {
		return "", errors.New("the file has no <document>")
	}
	typ := reflect.TypeOf(ConfigStruct{})
	segs := strings.Split(path, ".")
	for i := 0; i < len(segs); i++ {
		field, ok := cfgFieldBySegment(typ, segs[i])
		if !ok {
			return "", fmt.Errorf("unknown field %q", segs[i])
		}
		name, option, _ := strings.Cut(field.Tag.Get("xml"), ",")
		if name == "-" {
			return "", errors.New("this is not a setting of the file")
		}
		if name == "" && field.Type.Kind() == reflect.Struct {
			// encoding/xml then takes the name the struct gives itself
			if self, ok := field.Type.FieldByName("XMLName"); ok {
				name, _, _ = strings.Cut(self.Tag.Get("xml"), ",")
			}
		}
		if name == "" {
			name = field.Name
		}
		switch option {
		case "":
		case "attr":
			return xmlSetAttr(doc, element, name, value), nil
		case "chardata":
			return xmlSetText(doc, element, value)
		default:
			return "", fmt.Errorf("cannot save a %q field", option)
		}

		typ = field.Type
		if typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		children := xmlChildSpans(doc, element, name)
		if typ.Kind() == reflect.Slice {
			i++
			if i == len(segs) {
				return "", errors.New("this is a list")
			}
			n, err := strconv.Atoi(segs[i])
			if err != nil || n < 0 || n >= len(children) {
				return "", fmt.Errorf("the file has no <%s> number %s here", name, segs[i])
			}
			element, typ = children[n], typ.Elem()
			continue
		}
		if len(children) == 0 {
			doc, element = xmlExpandSelfClosing(doc, element)
			doc = xmlInsertChildren(doc, element, xmlChildIndent(doc, element), []string{"<" + name + "></" + name + ">"})
			// the start of element is still where it was
			end, _, _ := xmlTagEnd(doc, element.Start)
			closeStart, ok := xmlFindMatchingClose(doc, xmlTagNameAt(doc, element.Start), end)
			if !ok {
				return "", fmt.Errorf("cannot add <%s>", name)
			}
			element.InnerStart, element.InnerEnd = end, closeStart
			if children = xmlChildSpans(doc, element, name); len(children) == 0 {
				return "", fmt.Errorf("cannot add <%s>", name)
			}
		}
		element = children[len(children)-1] // of several, the last is the one that counts
	}
	return xmlSetText(doc, element, value)
}

func cfgFieldBySegment(typ reflect.Type, seg string) (reflect.StructField, bool) {
	if typ.Kind() != reflect.Struct {
		return reflect.StructField{}, false
	}
	for i := 0; i < typ.NumField(); i++ {
		if field := typ.Field(i); field.IsExported() && cfgXMLSegment(field) == seg {
			return field, true
		}
	}
	return reflect.StructField{}, false
}

// xmlChildSpans returns the <name> elements directly inside parent.
func xmlChildSpans(doc string, parent xmlSpan, name string) []xmlSpan {
	var out []xmlSpan
	for from := parent.InnerStart; from < parent.InnerEnd; {
		t, ok := xmlSkipToTag(doc, from, parent.InnerEnd)
		if !ok {
			break
		}
		child := xmlTagNameAt(doc, t)
		span, ok := xmlFindElementSpan(doc, child, t, parent.InnerEnd)
		if !ok {
			break
		}
		if child == name {
			out = append(out, span)
		}
		from = span.End
	}
	return out
}

// xmlExpandSelfClosing turns <name/> into <name></name>, with its attributes.
func xmlExpandSelfClosing(doc string, span xmlSpan) (string, xmlSpan) {
	if !span.SelfClosing {
		return doc, span
	}
	closing := "</" + xmlTagNameAt(doc, span.Start) + ">"
	open := strings.TrimRight(doc[span.Start:span.End-len("/>")], " \t\r\n") + ">"
	doc = doc[:span.Start] + open + closing + doc[span.End:]
	inner := span.Start + len(open)
	return doc, xmlSpan{Start: span.Start, InnerStart: inner, InnerEnd: inner, End: inner + len(closing)}
}

// xmlSetText replaces the text of an element without children, and keeps comments in it.
func xmlSetText(doc string, span xmlSpan, value string) (string, error) {
	if _, ok := xmlSkipToTag(doc, span.InnerStart, span.InnerEnd); ok {
		return "", errors.New("there are other elements inside the text")
	}
	doc, span = xmlExpandSelfClosing(doc, span)
	text := xmlEscapeString(value)
	for rest := doc[span.InnerStart:span.InnerEnd]; ; {
		start := strings.Index(rest, "<!--")
		cdata := strings.Index(rest, "<![CDATA[")
		if cdata >= 0 && (start < 0 || cdata < start) {
			rest = rest[cdata+strings.Index(rest[cdata:], "]]>")+len("]]>"):]
			continue
		}
		if start < 0 {
			break
		}
		end := start + strings.Index(rest[start:], "-->") + len("-->")
		text += rest[start:end]
		rest = rest[end:]
	}
	return doc[:span.InnerStart] + text + doc[span.InnerEnd:], nil
}

// xmlSetAttr replaces an attribute in the open tag of span, or adds it as the last one.
func xmlSetAttr(doc string, span xmlSpan, attr, value string) string {
	end, selfClosing, _ := xmlTagEnd(doc, span.Start)
	last := end - 1 // where the attributes end
	if selfClosing {
		last--
	}
	i := span.Start + 1 + len(xmlTagNameAt(doc, span.Start))
	for i < last {
		for i < last && xmlIsNameBoundary(doc[i]) {
			i++
		}
		eq := strings.IndexByte(doc[i:last], '=')
		if eq < 0 {
			break
		}
		name := strings.TrimSpace(doc[i : i+eq])
		i += eq + 1
		open := strings.IndexAny(doc[i:last], `"'`)
		if open < 0 {
			break
		}
		i += open + 1
		length := strings.IndexByte(doc[i:last], doc[i-1])
		if length < 0 {
			break
		}
		if name == attr {
			return doc[:i] + xmlEscapeString(value) + doc[i+length:]
		}
		i += length + 1
	}
	at := span.Start + len(strings.TrimRight(doc[span.Start:last], " \t\r\n"))
	return doc[:at] + " " + attr + `="` + xmlEscapeString(value) + `"` + doc[at:]
}
