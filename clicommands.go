package talkkonnect

// The commands of the CLI. The menu, help, Tab completion and both consoles use this table.

import (
	"fmt"
	"io"
	"log"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unicode"
)

type cliCommand struct {
	names   []string // the first is the one shown, one character for a key of the menu
	help    string
	section string      // of the menu, for commands that are not keys
	forms   [][2]string // in the menu, when there is more to say than names and help
	usage   string      // for help with this command
	args    bool        // takes arguments
	confirm string      // question to ask first, "yes" after the command answers it
	// complete returns what may follow the finished words
	complete func(words []string) []string
	run      func(b *Talkkonnect, c *cliConsole, line string)
}

var cliCommands []cliCommand

// in init because help uses the table it is in
func init() {
	key := func(names, help string, run func(b *Talkkonnect)) cliCommand {
		return cliCommand{names: strings.Fields(names), help: help, run: func(b *Talkkonnect, c *cliConsole, _ string) {
			run(b)
			log.Printf("info: menu: %s", help)
		}}
	}
	showHelp := func(b *Talkkonnect, c *cliConsole, line string) {
		if words := strings.Fields(line); len(words) > 1 {
			cliHelp(c.w, strings.ToLower(words[1]))
			return
		}
		fmt.Fprint(c.w, cliMenu())
	}
	panicKey := key("p", "Panic simulation", (*Talkkonnect).cmdPanicSimulation)
	panicKey.confirm = "Start a panic alert? It transmits and notifies others."

	cliCommands = []cliCommand{
		{names: []string{"?"}, help: "Display this menu", run: showHelp, args: true, complete: cliCompleteHelp},
		key("2", "Channel UP (+)", func(b *Talkkonnect) { _ = b.cmdChannelUp() }),
		key("3", "Channel Down (-)", func(b *Talkkonnect) { _ = b.cmdChannelDown() }),
		key("4", "Mute/Unmute speaker", func(b *Talkkonnect) { b.cmdMuteUnmute("toggle") }),
		key("5", "Digital volume up (+)", func(b *Talkkonnect) { _ = b.cmdVolumeRXUp() }),
		key("6", "Digital volume down (-)", func(b *Talkkonnect) { _ = b.cmdVolumeRXDown() }),
		key("7", "Start transmitting", func(b *Talkkonnect) { _ = b.cmdStartTransmitting() }),
		key("8", "Stop transmitting", (*Talkkonnect).cmdStopTransmitting),
		key("9", "List online users", func(b *Talkkonnect) { _ = b.cmdListOnlineUsers() }),
		key("0 t", "Show uptime", (*Talkkonnect).cmdShowUptime),
		key("a", "List API commands", func(*Talkkonnect) { listAPI() }),
		key("b", "Playback/stop stream", func(b *Talkkonnect) { _ = b.cmdPlayback() }),
		key("d w", "Dump XML config (log)", (*Talkkonnect).cmdDumpXMLConfig),
		key("e", "Send email", (*Talkkonnect).cmdSendEmail),
		key("g", "GPS position", (*Talkkonnect).cmdGPSPosition),
		key("h", "XML sanity check (log)", func(*Talkkonnect) { cmdSanityCheck() }),
		key("k", "Repeat TX loop test", (*Talkkonnect).cmdRepeatTxLoop),
		key("l", "Clear screen (LCD/OLED)", (*Talkkonnect).cmdClearScreen),
		key("m", "Radio channel (+)", func(b *Talkkonnect) { b.cmdRadioChannelMove("Up") }),
		key("n", "Radio channel (-)", func(b *Talkkonnect) { b.cmdRadioChannelMove("Down") }),
		key("o", "Ping servers", (*Talkkonnect).cmdPingServers),
		panicKey,
		key("r", "Scan channels (on/off)", func(b *Talkkonnect) { _ = b.cmdScanChannels() }),
		key("s", "Thanks/acknowledge", func(*Talkkonnect) { cmdThanks() }),
		key("u", "Display version", (*Talkkonnect).cmdDisplayVersion),
		key("v", "Online radio on/off", func(b *Talkkonnect) {
			if internetRadioStationCount() == 0 {
				log.Println("warn: menu: internet radio disabled or has no stations")
				sshRemoteReplyF("The internet radio is disabled or has no stations.\n")
				return
			}
			b.cmdInternetRadioToggle()
		}),
		key("x", "Previous server", (*Talkkonnect).cmdConnPreviousServer),
		key("z", "Next server", (*Talkkonnect).cmdConnNextServer),

		{names: []string{"help", "menu"}, section: "CLI", args: true, complete: cliCompleteHelp, run: showHelp,
			forms: [][2]string{{"menu / ? / help", "Show this menu"}, {"help <command>", "Explain one command"}}},
		{names: []string{"cfg"}, section: "CLI", args: true, complete: cfgComplete, usage: cfgCLIUsage,
			forms: [][2]string{
				{"cfg get <path>", "Show a setting, or all below a part of a path"},
				{"cfg list [text]", "Show all settings, or those that contain text"},
				{"cfg set <path> <value>", "Change a setting"},
				{"cfg diff / save / restart", "Show changes not saved yet, save them, restart"}},
			run: func(_ *Talkkonnect, c *cliConsole, line string) { bottomCLIHandleCfgLine(c.w, line) }},
		{names: []string{"log"}, section: "CLI", args: true, usage: cliLogUsage,
			forms: [][2]string{
				{"log pause / on", "Hold the log back on this console, show it again"},
				{"log only <text>", "Show only lines with this text, such as error"}},
			complete: cliWords("on", "only", "pause", "status"),
			run:      func(_ *Talkkonnect, c *cliConsole, line string) { cliHandleLogLine(c, line) }},
		{names: []string{"clear", "c", "cls"}, section: "CLI", help: "Clear terminal + restore bottom prompt",
			run: func(_ *Talkkonnect, c *cliConsole, _ string) { c.clear() }},
		{names: []string{"clearhist"}, section: "CLI", help: "Forget the lines typed before",
			run: func(_ *Talkkonnect, c *cliConsole, _ string) {
				bottomCLIClearHistory()
				fmt.Fprintln(c.w, "Command history cleared.")
			}},
		{names: []string{"quit", "q", "exit"}, section: "CLI", help: "Close this CLI (talkkonnect keeps running)",
			run: func(_ *Talkkonnect, c *cliConsole, _ string) {
				fmt.Fprintln(c.w, "CLI closed (talkkonnect continues).")
				log.Println("info: CLI closed by user (q).")
				c.closed = true
			}},
		{names: []string{"...", "…"}, section: "CLI", help: "Quit talkkonnect (SIGTERM)", confirm: "Shut talkkonnect down?",
			run: func(_ *Talkkonnect, c *cliConsole, _ string) {
				fmt.Fprintln(c.w, "Shutdown requested; sending SIGTERM.")
				c.stopping()
				log.Println("info: Shutdown requested from the CLI (...); sending SIGTERM.")
				_ = syscall.Kill(syscall.Getpid(), syscall.SIGTERM)
				c.closed = true
			}},

		{names: []string{"vt"}, section: "Voice Target (whisper/shout)", args: true, complete: voiceTargetComplete, usage: voiceTargetCLIUsage,
			forms: [][2]string{
				{"vt list", "List the voice targets in the XML config + active one"},
				{"vt set <id>", "Activate configured target <id> (1-30)"},
				{"vt clear", "Back to normal channel speech (same as vt set 0)"},
				{"vt next / vt prev", "Step through the configured targets"},
				{"vt whisper <name>", "Whisper to one online user, no config entry needed"},
				{"vt add <id> user|channel", "Add a target to the XML config (help vt for options)"}},
			run: func(b *Talkkonnect, c *cliConsole, line string) { b.bottomCLIHandleVoiceTargetLine(c.w, line) }},
		{names: []string{"radio"}, section: "Internet Radio", args: true, complete: radioComplete, usage: radioCLIUsage,
			forms: [][2]string{
				{"radio list", "List the stations, * marks the selected one"},
				{"radio next / prev", "Change the station"},
				{"radio <number or name>", "Play this station, such as radio 2 or radio news"},
				{"radio on / off", "Switch the radio on or off, like v"},
				{"radio volume up / down", "Change its volume, or set it with radio volume 60"}},
			run: func(b *Talkkonnect, c *cliConsole, line string) { b.bottomCLIHandleRadioLine(c.w, line) }},
		{names: []string{"mc"}, section: "Multicast (RTP to IP speakers / SIP phones)", args: true, usage: multicastCLIUsage,
			forms: [][2]string{
				{"mc status", "Destination, filters and live mixing state"},
				{"mc on / off / toggle", "Start or stop sending received audio to the group"}},
			complete: cliWords("help", "off", "on", "status", "toggle"),
			run:      func(b *Talkkonnect, c *cliConsole, line string) { b.bottomCLIHandleMulticastLine(c.w, line) }},
		{names: []string{"vox"}, section: "Microphone", args: true, usage: voxCLIUsage,
			forms: [][2]string{
				{"vox status", "VOX, noise suppression and AGC settings in use"},
				{"vox on / off / toggle", "Transmit by voice, without PTT"}},
			complete: cliWords("off", "on", "status", "toggle"),
			run:      func(b *Talkkonnect, c *cliConsole, line string) { b.bottomCLIHandleVOXLine(c.w, line) }},
		{names: []string{"replay"}, section: "Replay", args: true, usage: replayCLIUsage,
			forms: [][2]string{
				{"replay", "Hear the last call again, once more for the one before it"},
				{"replay missed", "Hear the calls that came while the speaker was muted"},
				{"replay list / stop", "List the calls that are kept / stop the replay"}},
			complete: cliWords("last", "list", "missed", "stop"),
			run:      func(b *Talkkonnect, c *cliConsole, line string) { b.bottomCLIHandleReplayLine(c.w, line) }},
	}
}

func cliWords(words ...string) func([]string) []string {
	return func(before []string) []string {
		if len(before) > 0 {
			return nil
		}
		return words
	}
}

func findCLICommand(name string) *cliCommand {
	for i := range cliCommands {
		for _, n := range cliCommands[i].names {
			if strings.EqualFold(n, name) {
				return &cliCommands[i]
			}
		}
	}
	return nil
}

// cliRun runs one line typed at a console.
func (b *Talkkonnect) cliRun(c *cliConsole, line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	bottomCLIAppendHistory(line)
	fmt.Fprintf(c.w, "> %s\n", line)

	// Many commands answer in the log. The local console sees that unless it holds the log back.
	paused, only, _ := c.view.get()
	if c.remote || paused || only != "" {
		id := sshRemoteReplyAttach(c.w)
		defer sshRemoteReplyDetach(id)
	}

	words := strings.Fields(line)
	command := findCLICommand(words[0])
	if command == nil {
		b.cliRunAPICommand(c, line)
		return
	}
	confirmed := command.confirm != "" && len(words) == 2 && strings.EqualFold(words[1], "yes")
	if len(words) > 1 && !command.args && !confirmed {
		fmt.Fprintf(c.w, "%s takes nothing after it.\n", command.names[0])
		return
	}
	if command.confirm != "" && !confirmed && !c.ask(command.confirm) {
		fmt.Fprintln(c.w, "Not done.")
		return
	}
	command.run(b, c, line)
}

func (b *Talkkonnect) cliRunAPICommand(c *cliConsole, line string) {
	name, _, _ := strings.Cut(line, " ")
	if _, ok := b.remoteAPICommandHandlers()[strings.ToLower(name)]; !ok {
		fmt.Fprintf(c.w, "Unknown command %q. Type ? for the menu, Tab to complete.\n", name)
		return
	}
	b.HandleRemoteAPICommand(c.w, b.cliAPIQuery(line))
}

func cliHandleLogLine(c *cliConsole, line string) {
	words := strings.Fields(line)
	sub := "status"
	if len(words) > 1 {
		sub = strings.ToLower(words[1])
	}
	switch {
	case sub == "pause" || sub == "off":
		c.view.set(true, "")
		fmt.Fprintln(c.w, "Log paused on this console, log on shows it again.")
	case sub == "on":
		held := c.view.set(false, "")
		fmt.Fprintf(c.w, "Log shown again, %d lines were held back.\n", held)
	case sub == "only" && len(words) > 2:
		text := strings.Join(words[2:], " ")
		c.view.set(false, text)
		fmt.Fprintf(c.w, "Showing only log lines with %q, log on shows all again.\n", text)
	case sub == "status":
		paused, only, held := c.view.get()
		switch {
		case paused:
			fmt.Fprintf(c.w, "Log paused, %d lines held back.\n", held)
		case only != "":
			fmt.Fprintf(c.w, "Showing only log lines with %q, %d lines held back.\n", only, held)
		default:
			fmt.Fprintln(c.w, "Log shown.")
		}
	default:
		fmt.Fprintln(c.w, cliLogUsage)
	}
}

const cliLogUsage = `Usage:
  log pause                 hold the log back on this console
  log only <text>           show only the lines with this text, such as error or a user name
  log on                    show all lines again
  log status                what is shown now, and how many lines were held back
Notes:
  Lines that were held back are not shown later. They are in the log file, when there is one.`

const cliRule = "------------------------------------------------------------------------------------\n"

// cliMenu is what ? shows.
func cliMenu() string {
	var out strings.Builder
	out.WriteString("\n" + cliRule + " talkkonnect Mumble SBC Client <suvir@talkkonnect.com>\n" + cliRule)
	column := 0
	for _, command := range cliCommands {
		if command.section != "" {
			continue
		}
		cell := fmt.Sprintf("  %s  %s", strings.Join(command.names, " "), command.help)
		if column++; column%3 == 0 {
			out.WriteString(cell + "\n")
			continue
		}
		fmt.Fprintf(&out, "%-28s", cell)
	}
	if column%3 != 0 {
		out.WriteString("\n")
	}
	section := ""
	for _, command := range cliCommands {
		if command.section == "" {
			continue
		}
		if command.section != section {
			section = command.section
			out.WriteString(cliRule + " " + section + " Commands:\n")
		}
		for _, form := range command.formsShown() {
			fmt.Fprintf(&out, "  %-25s %s\n", form[0], form[1])
		}
	}
	out.WriteString(cliRule + "The actions of the HTTP API can be typed too, Tab completes them.\n" +
		"Visit us at www.talkkonnect.com and github.com/talkkonnect\n" +
		"Thanks to Global Coders Co., Ltd. for their sponsorship\n" + cliRule)
	return out.String()
}

func (command *cliCommand) formsShown() [][2]string {
	if len(command.forms) > 0 {
		return command.forms
	}
	return [][2]string{{strings.Join(command.names, " / "), command.help}}
}

func cliHelp(w io.Writer, name string) {
	if command := findCLICommand(name); command != nil {
		if command.usage != "" {
			fmt.Fprintln(w, command.usage)
			return
		}
		for _, form := range command.formsShown() {
			fmt.Fprintf(w, "  %-25s %s\n", form[0], form[1])
		}
		if command.confirm != "" {
			fmt.Fprintf(w, "  %-25s without being asked\n", command.names[0]+" yes")
		}
		return
	}
	for _, api := range Config().Global.Software.RemoteControl.HTTP.Command {
		if strings.EqualFold(api.Action, name) {
			fmt.Fprintf(w, "  %-25s HTTP API: %s\n", strings.TrimSpace(api.Action+" "+cliAPIArgument[strings.ToLower(name)]), api.Message)
			if !api.Enabled {
				fmt.Fprintln(w, "  It is not enabled in the XML config.")
			}
			return
		}
	}
	fmt.Fprintf(w, "No command %q. Type ? for the menu.\n", name)
}

func cliCompleteHelp(words []string) []string {
	if len(words) > 0 {
		return nil
	}
	return cliCompleteCommands()
}

// cliCompleteCommands lists everything that can start a line, except the single keys.
func cliCompleteCommands() []string {
	seen := make(map[string]bool)
	var out []string
	add := func(name string) {
		if len([]rune(name)) > 1 && !seen[name] && name != "..." {
			seen[name] = true
			out = append(out, name)
		}
	}
	for _, command := range cliCommands {
		for _, name := range command.names {
			add(name)
		}
	}
	for _, api := range Config().Global.Software.RemoteControl.HTTP.Command {
		if api.Enabled {
			add(strings.ToLower(api.Action))
		}
	}
	sort.Strings(out)
	return out
}

// cliAPIArgument names what an API action takes when it is typed.
var cliAPIArgument = map[string]string{
	"announcement":       "<id>",
	"joinchannel":        "<channel>",
	"listenchannel":      "<channel>",
	"quanshengkeys":      "<keys>",
	"setlisteningvolume": "<0-100>",
	"setradiovolume":     "<percent>",
	"setrxvolume":        "<0-100>",
	"setuservolume":      "<name> <0-200>",
	"ttsannouncement":    "<text>",
	"unlistenchannel":    "<channel>",
	"voicetargetset":     "<id>",
	"whisperuser":        "<name>",
}

func cliCompleteAPI(action string, words []string) []string {
	if len(words) > 0 {
		return nil
	}
	switch strings.ToLower(action) {
	case "announcement":
		var out []string
		for _, media := range Config().Global.Multimedia.ID {
			if media.Enabled {
				out = append(out, media.Value)
			}
		}
		return out
	case "joinchannel", "listenchannel", "unlistenchannel":
		return mumbleChannelPaths()
	case "voicetargetset":
		return voiceTargetConfiguredIDs()
	case "whisperuser", "setuservolume":
		return voiceTargetOnlineUserNames()
	}
	return nil
}

// cliAPIQuery gives an API action its argument, which over HTTP is a query parameter.
func (b *Talkkonnect) cliAPIQuery(line string) remoteAPIQuery {
	name, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
	q := remoteAPIQuery{Command: strings.ToLower(name)}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return q
	}
	unquoted := strings.Join(voiceTargetCLITokens(rest), " ")
	switch q.Command {
	case "voicetargetset":
		_, _ = fmt.Sscan(rest, &q.ID)
	case "whisperuser":
		q.APIUser = unquoted
	case "setuservolume": // the volume is the last word
		words := voiceTargetCLITokens(rest)
		last := len(words) - 1
		percent, err := strconv.Atoi(strings.TrimSuffix(words[last], "%"))
		q.APIUser, q.APIVolume, q.APIVolumeSet = strings.Join(words[:last], " "), percent, err == nil
	case "joinchannel", "listenchannel", "unlistenchannel":
		q.APIChannel = b.cliChannelName(unquoted)
	case "setrxvolume", "setlisteningvolume", "setradiovolume":
		_, err := fmt.Sscan(rest, &q.APIVolume)
		q.APIVolumeSet = err == nil
	case "quanshengkeys":
		q.APIKeys = rest
	case "ttsannouncement":
		q.APITTSMessage = rest
	case "announcement":
		q.APIMediaID = unquoted
	}
	return q
}

// cliChannelName turns the path of a channel, as in Ops/North, into what joinchannel takes,
// which is Ops,North.
func (b *Talkkonnect) cliChannelName(name string) string {
	client := b.Client.Load()
	if !IsConnected.Load() || client == nil || findMumbleChannel(client, strings.Split(name, ",")...) != nil {
		return name
	}
	channel := findVoiceTargetChannel(client, name)
	if channel == nil {
		return name
	}
	var path []string
	client.Do(func() {
		for ; channel != nil && channel.ID != 0; channel = channel.Parent {
			path = append([]string{channel.Name}, path...)
		}
	})
	if len(path) == 0 {
		return name
	}
	return strings.Join(path, ",")
}

// mumbleChannelPaths lists the channels of the server by the path from below the root.
func mumbleChannelPaths() []string {
	b := appTalkkonnect
	if !IsConnected.Load() || b == nil || b.Client.Load() == nil {
		return nil
	}
	client := b.Client.Load()
	var out []string
	client.Do(func() {
		for _, channel := range client.Channels {
			path := ""
			for ; channel != nil && channel.ID != 0; channel = channel.Parent {
				path = "/" + channel.Name + path
			}
			if path != "" {
				out = append(out, path[1:])
			}
		}
	})
	sort.Strings(out)
	return out
}

// cliComplete completes the last word of line. When several words fit it returns them as
// choices, unless it could go on some way.
func cliComplete(line string) (completed string, bell bool, choices []string) {
	head, words, partial := cliSplitLast(line)
	var candidates []string
	if len(words) == 0 {
		candidates = cliCompleteCommands()
	} else if command := findCLICommand(words[0]); command != nil {
		if command.complete != nil {
			candidates = command.complete(words[1:])
		}
	} else {
		candidates = cliCompleteAPI(words[0], words[1:])
	}

	var matches []string
	for _, candidate := range candidates {
		// names come from other users and may contain anything
		if strings.HasPrefix(strings.ToLower(candidate), strings.ToLower(partial)) &&
			!strings.ContainsFunc(candidate, func(r rune) bool { return !cliTypable(r) || r == '"' }) {
			matches = append(matches, candidate)
		}
	}
	switch len(matches) {
	case 0:
		return line, true, nil
	case 1:
		return head + cliQuote(matches[0]) + " ", false, nil
	}
	common := bottomCLILongestCommonPrefix(matches)
	if len([]rune(common)) > len([]rune(partial)) {
		return head + strings.TrimSuffix(cliQuote(common), `"`), false, nil
	}
	if len(words) == 2 && strings.EqualFold(words[0], "cfg") {
		matches = cfgNextParts(partial, matches)
	}
	return line, true, matches
}

// cliSplitLast splits off the word at the end of line, which may have an open quote.
func cliSplitLast(line string) (head string, words []string, partial string) {
	start, quoted, inWord := 0, false, false
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case (c == ' ' || c == '\t') && !quoted:
			inWord = false
			start = i + 1
			continue
		case c == '"':
			quoted = !quoted
		}
		if !inWord {
			inWord, start = true, i
		}
	}
	return line[:start], voiceTargetCLITokens(line[:start]), strings.ReplaceAll(line[start:], `"`, "")
}

func cliQuote(word string) string {
	if strings.ContainsFunc(word, unicode.IsSpace) {
		return `"` + word + `"`
	}
	return word
}

func cliChoiceLine(choices []string) string {
	const most = 60
	if more := len(choices) - most; more > 0 {
		return strings.Join(choices[:most], "  ") + fmt.Sprintf("  ... and %d more", more)
	}
	return strings.Join(choices, "  ")
}

func bottomCLILongestCommonPrefix(words []string) string {
	if len(words) == 0 {
		return ""
	}
	common := []rune(words[0])
	for _, word := range words[1:] {
		runes := []rune(word)
		n := 0
		for n < len(common) && n < len(runes) && unicode.ToLower(common[n]) == unicode.ToLower(runes[n]) {
			n++
		}
		common = common[:n]
	}
	return string(common)
}
