# talKKonnect sample configuration files

talKKonnect reads one configuration file, `talkkonnect.xml`. Copy one of these to that name in the program directory
and change it to suit.

**Start with [`talkkonnect-sample-202612.xml`](./talkkonnect-sample-202612.xml).** It was written for version 4.24.20,
explains every setting with examples, and runs on a PC, VM or single board computer. Everything that needs extra
hardware or an outside service is switched off until you want it. Use the others as examples of a particular build.

| File | For |
| --- | --- |
| [`talkkonnect-sample-202612.xml`](./talkkonnect-sample-202612.xml) | Any system, with every setting explained |
| [`talkkonnect-current-sample-config.xml`](./talkkonnect-current-sample-config.xml) | An earlier complete file, for a Raspberry Pi with GPIO |
| [`talkkonnect-v4-pc-x86.xml`](./talkkonnect-v4-pc-x86.xml) | PC, VM or server without GPIO |
| [`talkkonnect-v4-rpi4.xml`](./talkkonnect-v4-rpi4.xml) | Raspberry Pi 4 with GPIO and an LCD or OLED |
| [`talkkonnect-v4.xml`](./talkkonnect-v4.xml) | Raspberry Pi with GPIO and USB keyboard |
| [`talkkonnect-version2-pc-nogpio.xml`](./talkkonnect-version2-pc-nogpio.xml) | PC, VM or server without GPIO, older layout |
| [`talkkonnect-version2-usb-gpio-example.xml`](./talkkonnect-version2-usb-gpio-example.xml) | USB sound card with GPIO buttons and LEDs. `scripts/tk-post-install.sh` uses this one |
| [`talkkonnect-version2-respeaker.xml`](./talkkonnect-version2-respeaker.xml) | ReSpeaker HAT with LED strip |
| [`talkkonnect-version2-opi-internal-soundcard.xml`](./talkkonnect-version2-opi-internal-soundcard.xml) | Orange Pi with the internal sound card |
| [`talkkonnect-mcp23017.xml`](./talkkonnect-mcp23017.xml) | MCP23017 GPIO expander |
| [`talkkonnect.tkv1pcb`](./talkkonnect.tkv1pcb) | Pinout of the talKKonnect version 1 PCB |

The files named `version2` have older names but still load in version 4. Version 1 configurations do not, their
format is different, so start again from the sample above.

After the first start, read the lines beginning with `warn:` in the log. They say which settings were wrong and which
features were switched off because of it.

## More information

* [Configuring and Running talKKonnect](../docs/running-talkkonnect.md)
* [Configuration Manual](../docs/CONFIGURATION.md), the reference of every tag
* [Getting Started](../docs/getting-started.md), installing and updating

Questions and corrections are welcome at <suvir@talkkonnect.com> or as an issue on
[GitHub](https://github.com/talkkonnect/talkkonnect). News is on [www.talkkonnect.com](https://www.talkkonnect.com).

talKKonnect is open source, available under the [Mozilla Public License 2.0](../LICENSE).
