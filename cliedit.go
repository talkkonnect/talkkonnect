package talkkonnect

// The input line of the CLI: keys, editing, history search and how it is drawn. The bottom
// row of the terminal and each SSH console have a cliConsole of their own and share this.

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Keys that are not a character. Control characters stand for themselves.
const (
	keyNone rune = -1 - iota
	keyUp
	keyDown
	keyLeft
	keyRight
	keyWordLeft
	keyWordRight
	keyHome
	keyEnd
	keyDelete
	keyDeleteWord
)

func ctrlKey(letter rune) rune { return letter & 0x1f }

// cliReadKey reads one key: a character in UTF-8 or an escape sequence.
func cliReadKey(in io.Reader) (rune, error) {
	buf := make([]byte, 1, utf8.UTFMax)
	next := func() (byte, error) {
		b := make([]byte, 1)
		_, err := io.ReadFull(in, b)
		return b[0], err
	}
	b, err := next()
	if err != nil {
		return keyNone, err
	}
	if b == 27 {
		return cliReadEscape(next)
	}
	buf[0] = b
	for !utf8.FullRune(buf) {
		if b, err = next(); err != nil {
			return keyNone, err
		}
		buf = append(buf, b)
	}
	r, size := utf8.DecodeRune(buf)
	if r == utf8.RuneError && size <= 1 {
		return keyNone, nil
	}
	return r, nil
}

func cliReadEscape(next func() (byte, error)) (rune, error) {
	b, err := next()
	if err != nil {
		return keyNone, err
	}
	switch b {
	case '[', 'O':
	case 'b':
		return keyWordLeft, nil
	case 'f':
		return keyWordRight, nil
	case 8, 127:
		return keyDeleteWord, nil
	default:
		return keyNone, nil
	}
	var seq []byte
	for {
		if b, err = next(); err != nil {
			return keyNone, err
		}
		seq = append(seq, b)
		if len(seq) == 1 && b == '[' {
			continue // function keys of the Linux console, ESC [ [ A
		}
		if b >= 0x40 && b <= 0x7e {
			break
		}
	}
	switch string(seq) {
	case "A":
		return keyUp, nil
	case "B":
		return keyDown, nil
	case "C":
		return keyRight, nil
	case "D":
		return keyLeft, nil
	case "1;5C", "1;3C", "5C":
		return keyWordRight, nil
	case "1;5D", "1;3D", "5D":
		return keyWordLeft, nil
	case "H", "1~", "7~":
		return keyHome, nil
	case "F", "4~", "8~":
		return keyEnd, nil
	case "3~":
		return keyDelete, nil
	}
	return keyNone, nil
}

// cliTypable reports if r may be in the line. Joiners are part of the spelling in some
// scripts; other invisible characters could make a name look like another one.
func cliTypable(r rune) bool {
	return r >= ' ' && (unicode.IsPrint(r) || r == '\u200c' || r == '\u200d')
}

// cliRuneWidth is how many columns of the terminal r takes. Vowels and tone marks above and
// below Thai letters take none.
func cliRuneWidth(r rune) int {
	switch {
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0
	case r < 0x1100:
		return 1
	case r <= 0x115f, r >= 0x2e80 && r <= 0xa4cf, r >= 0xac00 && r <= 0xd7a3, r >= 0xf900 && r <= 0xfaff,
		r >= 0xfe30 && r <= 0xfe6f, r >= 0xff00 && r <= 0xff60, r >= 0xffe0 && r <= 0xffe6,
		r >= 0x1f300 && r <= 0x1f64f, r >= 0x1f900 && r <= 0x1f9ff, r >= 0x20000 && r <= 0x3fffd:
		return 2
	}
	return 1
}

func cliWidth(text []rune) (width int) {
	for _, r := range text {
		width += cliRuneWidth(r)
	}
	return width
}

// cliInput is what the bottom row shows. It is drawn again after each line of the log.
type cliInput struct {
	mu     sync.Mutex
	prompt string // instead of the account name
	text   []rune
	cursor int
	cols   int
	view   *cliLogView
}

func (i *cliInput) set(prompt string, text []rune, cursor int) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.prompt, i.text, i.cursor = prompt, append([]rune(nil), text...), cursor
}

func (i *cliInput) setCols(cols int) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.cols = cols
}

// row draws the prompt, as much of the text around the cursor as fits, and puts the cursor
// in its place. A row that is too long would scroll the terminal.
func (i *cliInput) row() []byte {
	i.mu.Lock()
	defer i.mu.Unlock()
	prompt := i.prompt
	if prompt == "" {
		prompt = bottomCLIPromptLabel() + i.view.label() + "> "
	}
	cols := i.cols
	if cols <= 0 {
		cols = 80
	}
	if cliWidth([]rune(prompt)) > cols/2 && i.prompt == "" {
		prompt = "> "
	}
	room := max(cols-1-cliWidth([]rune(prompt)), 8)

	start := 0
	for width := cliWidth(i.text[:i.cursor]); width > room; start++ {
		width -= cliRuneWidth(i.text[start])
	}
	for start < i.cursor && cliRuneWidth(i.text[start]) == 0 {
		start++ // a mark whose letter is not shown
	}
	end := start
	for width := 0; end < len(i.text); end++ {
		if width += cliRuneWidth(i.text[end]); width > room {
			break
		}
	}
	out := []byte(prompt + string(i.text[start:end]))
	if back := cliWidth(i.text[i.cursor:end]); back > 0 {
		out = append(out, "\033["...)
		prefixLogItoa(&out, back, -1)
		out = append(out, 'D')
	}
	return out
}

// cliLogView is what one console shows of the log. The log file always gets everything.
type cliLogView struct {
	mu     sync.Mutex
	paused bool
	only   string // lower case
	held   int
}

func (v *cliLogView) set(paused bool, only string) (held int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	held = v.held
	v.paused, v.only, v.held = paused, strings.ToLower(only), 0
	return held
}

func (v *cliLogView) get() (paused bool, only string, held int) {
	if v == nil {
		return false, "", 0
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.paused, v.only, v.held
}

func (v *cliLogView) label() string {
	paused, only, _ := v.get()
	switch {
	case paused:
		return " [log paused]"
	case only != "":
		return " [log only]"
	}
	return ""
}

func (v *cliLogView) shows(line []byte) bool {
	if v == nil {
		return true
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.paused && v.only == "" {
		return true
	}
	if len(line) > 0 && line[0] == 27 { // the colour is not part of the text
		if end := bytes.IndexByte(line, 'm'); end >= 0 {
			line = line[end+1:]
		}
	}
	if !v.paused && strings.Contains(strings.ToLower(string(line)), v.only) {
		return true
	}
	v.held++
	return false
}

// cliConsole is one place where commands are typed.
type cliConsole struct {
	in     io.Reader
	raw    func() (restore func()) // for a terminal that has to be told to send single keys
	w      io.Writer               // prints above the input line
	input  *cliInput
	view   *cliLogView
	redraw func()
	bell   func()
	clear  func()
	// stopping is called before talkkonnect ends by a command typed here
	stopping func()
	remote   bool
	closed   bool
}

func (c *cliConsole) show(prompt string, text []rune, cursor int) {
	c.input.set(prompt, text, cursor)
	c.redraw()
}

// ask reads the answer to a question. Anything but yes is no.
func (c *cliConsole) ask(question string) bool {
	answer, err := c.readLine(question+" [y/N] ", false)
	if err != nil {
		return false
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

// readLine reads one line. Only a command line has history and completion.
func (c *cliConsole) readLine(prompt string, command bool) (string, error) {
	if c.raw != nil {
		defer c.raw()()
	}
	defer c.input.set("", nil, 0)
	var (
		text    []rune
		cursor  int
		history []string
		typed   []rune // the new line, while an old one is shown
		search  *cliSearch
	)
	if command {
		history = bottomCLIHistorySnapshot()
	}
	at := len(history)
	replace := func(line []rune) { text, cursor = line, len(line) }
	remove := func(from, to int) {
		text = append(append([]rune(nil), text[:from]...), text[to:]...)
		cursor = from
	}
	c.show(prompt, text, cursor)

	for {
		key, err := cliReadKey(c.in)
		if err != nil {
			return "", err
		}
		if search != nil {
			if search.key(key) {
				if search.failed {
					c.bell()
				}
				found := []rune(search.found)
				c.show("(search) "+string(search.term)+": ", found, len(found))
				continue
			}
			if key == ctrlKey('C') || key == ctrlKey('G') {
				key = keyNone
			} else if search.found != "" {
				replace([]rune(search.found))
			}
			search = nil
		}

		switch key {
		case '\r', '\n':
			return string(text), nil
		case ctrlKey('C'):
			replace(nil)
			at = len(history)
		case keyLeft, ctrlKey('B'):
			cursor = max(cursor-1, 0)
		case keyRight, ctrlKey('F'):
			cursor = min(cursor+1, len(text))
		case keyWordLeft:
			cursor = cliWordLeft(text, cursor)
		case keyWordRight:
			cursor = cliWordRight(text, cursor)
		case keyHome, ctrlKey('A'):
			cursor = 0
		case keyEnd, ctrlKey('E'):
			cursor = len(text)
		case 8, 127:
			if cursor > 0 {
				remove(cursor-1, cursor)
			}
		case keyDelete, ctrlKey('D'):
			if cursor < len(text) {
				remove(cursor, cursor+1)
			}
		case keyDeleteWord, ctrlKey('W'):
			remove(cliWordLeft(text, cursor), cursor)
		case ctrlKey('U'):
			remove(0, cursor)
		case ctrlKey('K'):
			remove(cursor, len(text))
		case ctrlKey('L'):
			c.clear()
		case keyUp, ctrlKey('P'):
			if at > 0 {
				if at == len(history) {
					typed = text
				}
				at--
				replace([]rune(history[at]))
			}
		case keyDown, ctrlKey('N'):
			if at < len(history) {
				at++
				if at == len(history) {
					replace(typed)
				} else {
					replace([]rune(history[at]))
				}
			}
		case ctrlKey('R'):
			if command {
				search = &cliSearch{history: history, at: len(history)}
				c.show("(search) : ", nil, 0)
				continue
			}
		case '\t':
			if !command {
				break
			}
			line, bell, choices := cliComplete(string(text[:cursor]))
			rest := text[cursor:]
			text = append([]rune(line), rest...)
			cursor = len(text) - len(rest)
			if bell {
				c.bell()
			}
			if len(choices) > 0 {
				_, _ = io.WriteString(c.w, cliChoiceLine(choices)+"\n")
			}
		default:
			if key < 0 || !cliTypable(key) {
				break
			}
			text = append(append(append([]rune(nil), text[:cursor]...), key), text[cursor:]...)
			cursor++
		}
		c.show(prompt, text, cursor)
	}
}

// cliSearch looks for older lines that contain what is typed after Ctrl-R.
type cliSearch struct {
	history []string
	at      int
	term    []rune
	found   string
	failed  bool
}

// key takes a key that belongs to the search. Any other ends it.
func (s *cliSearch) key(key rune) bool {
	from := s.at
	switch {
	case key == ctrlKey('R'):
		from--
	case key == 8 || key == 127:
		if len(s.term) > 0 {
			s.term = s.term[:len(s.term)-1]
		}
		from = len(s.history)
	case key >= 0 && cliTypable(key):
		s.term = append(s.term, key)
	default:
		return false
	}
	s.failed = false
	if len(s.term) == 0 {
		s.at, s.found = len(s.history), ""
		return true
	}
	term := strings.ToLower(string(s.term))
	for i := min(from, len(s.history)-1); i >= 0; i-- {
		if strings.Contains(strings.ToLower(s.history[i]), term) {
			s.at, s.found = i, s.history[i]
			return true
		}
	}
	s.failed = true
	if !strings.Contains(strings.ToLower(s.found), term) {
		s.found = ""
	}
	return true
}

func cliWordLeft(text []rune, cursor int) int {
	for cursor > 0 && text[cursor-1] == ' ' {
		cursor--
	}
	for cursor > 0 && text[cursor-1] != ' ' {
		cursor--
	}
	return cursor
}

func cliWordRight(text []rune, cursor int) int {
	for cursor < len(text) && text[cursor] == ' ' {
		cursor++
	}
	for cursor < len(text) && text[cursor] != ' ' {
		cursor++
	}
	return cursor
}
