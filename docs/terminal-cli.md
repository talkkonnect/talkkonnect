# Using the Terminal CLI

When talKKonnect runs in a terminal it keeps a command prompt pinned to the bottom row while the log
scrolls above it. Everything the device can do is reachable from there: single keys for the common
actions, and typed commands for the rest. The same prompt is available remotely over SSH when
`<remotesshconsole enabled="true">` is set in `talkkonnect.xml` — the sample configs listen on port 9999,
so `ssh -p 9999 user@device`.

Type `?`, `help` or `menu` at the prompt for the full banner. In short:

| Input | What it does |
| --- | --- |
| `2` `3` | Channel up / down |
| `4` `5` `6` | Mute-unmute speaker, digital volume up / down |
| `7` `8` | Start / stop transmitting |
| `9` `0` `t` | List online users, show uptime (`0` and `t` are the same) |
| `r` `v` `b` | Channel scan on/off, online radio on/off, playback/stop stream |
| `m` `n` | SA818 radio module channel up / down |
| `x` `z` | Connect to the previous / next server |
| `d` `w` `h` `u` | Dump the XML config (`d` and `w` are the same), run the config sanity checker, show the version |
| `a` `o` `g` | List API commands, ping the configured servers, show the GPS position |
| `e` `s` | Send the alert email, show the acknowledgements |
| `k` | Repeat TX loop test |
| `l` | Clear the LCD and OLED, and the terminal |
| `c` / `clear` | Clear the screen and repaint the prompt |
| `q` / `quit` | Close the CLI, leaving talKKonnect running |
| `p` | Panic simulation, asks first |
| `...` | Shut talKKonnect down, asks first |

Typed commands, with **Tab completion** throughout:

* `help <command>` — explain one command
* `log pause` / `log only <text>` / `log on` / `log status` — hold the log back on this console while you read
* `cfg get <path>` / `cfg list [text]` / `cfg set <path> <value>` / `cfg diff` / `cfg save` / `cfg restart` — read and change any
  setting in the running configuration by its dotted path, e.g.
  `cfg set global.software.settings.loglevel debug`. `cfg save` writes the
  values changed this way back to `talkkonnect.xml`, keeping its comments and a `.bak` of the previous
  file. `cfg list` shows passwords and tokens as `****`
* `vt …` — voice targets, see [Voice Targets (Whisper and Shout)](./voice-targets.md)
* `radio list` / `radio next` / `radio prev` / `radio <number or name>` / `radio on` / `radio off` — internet
  radio, e.g. `radio 2` or `radio news`. A number or name also switches the radio on.
  `radio volume up` / `radio volume down` / `radio volume 60` change its volume until the next restart. See
  [`<Radio>`](./CONFIGURATION.md#8-globalradio-internet-streaming-radio)
* `mc …` — multicast output, see [Multicast to IP Speakers and SIP Phones](./multicast.md)
* `vox …` — transmit by voice, see [`<txaudio>`](./CONFIGURATION.md#51-settings)
* `replay …` — hear the last or the missed calls again, see [`<replay>`](./CONFIGURATION.md#51-settings)
* any HTTP API action name, typed directly — for example `announcement main_announcement`,
  `voicetargetset 3` or `showuptime`. These go through the same allow-list as the HTTP API, so the action
  must be enabled under `<http>` in the XML

Tab completes commands, `cfg` paths, voice target ids, and the names of online users, channels and radio
stations, and lists the choices when there are several. Names with spaces go in double quotes. The line can be edited as in a
shell:

| Key | What it does |
| --- | --- |
| Left / Right, Home / End, `Ctrl-A` / `Ctrl-E` | Move in the line |
| `Ctrl-Left` / `Ctrl-Right` | Move by a word |
| `Ctrl-W`, `Ctrl-U`, `Ctrl-K` | Delete the word before the cursor, everything before it, everything after it |
| Up / Down | Older and newer lines |
| `Ctrl-R` | Search the older lines, again for the next match, `Ctrl-G` to cancel |
| `Ctrl-L`, `Ctrl-C` | Clear the screen, clear the line |

The last 100 lines are kept in `~/.talkkonnect_history`, without those that set a password or token.
`clearhist` empties it.

Set `TALKKONNECT_NO_BOTTOM_CLI=1` to turn the bottom prompt off when running talKKonnect under a
harness, in a pipeline, or anywhere you want plain unadorned log output. It is also skipped
automatically when there is no terminal, such as under `--daemon` or systemd.
