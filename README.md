# talKKonnect

### A Headless Mumble Client that can function as a Talkie / Intercom / Gateway for Linux or Single Board Computers (IP Radio / Push-to-Talk)

*If you use talkkonnect, please let us know your use case by sending us pictures, and please also STAR the
talkkonnect/talkkonnect repo on github.com!*

---

* [What is talKKonnect?](#what-is-talkkonnect)
* [Installation / Getting Started](#installation--getting-started)
* [What is New in Version 4](#what-is-new-in-version-4)
* [Functionality and Configurability](#functionality-and-configurability)
* [Documentation](#documentation)
* [History of talKKonnect](#history-and-features-of-talkkonnect)
* [Questions & Contributing](#questions--contributing)
* [License](#license)

----

## What is talKKonnect?

<a id="what-is-talkkonnect"></a>

[talKKonnect](https://www.talkkonnect.com) is an open-source customizable, headless, self-contained Mumble Push to Talk (
PTT) client.

It was originally designed to run on Linux single-board computers (SBCs) such as the Raspberry Pi and Orange Pi. It can
now also be compiled and run on an x86 Linux PC, and works equally well on any reasonably modern Linux distribution.

talKKonnect has been tested and run on bare metal x86 hardware, and it can also run as a virtual machine in a Proxmox
virtualization environment.

#### Functionality for SBCs or as a Hardware Appliance:

talKKonnect offers a flexible form factor with an LCD/OLED display, channel and volume control, making it ideal for
group communication scenarios. The new version also supports a DSI 7 inch screen, which presents a full graphical user
interface on the hardware appliance itself instead of the small 4x20 character LCD. Common use cases include amateur
radio enthusiasts, ad-hoc group communications, and replacing expensive commercial intercom
systems. [Read more about talKKonnect as an appliance and some potential use-cases.](./docs/appliances.md)

## Installation / Getting Started

Diving right in? talKKonnect works on a variety of devices and form factors, and even provides pre-built images for use
on common Raspberry Pi or similar single board computer (SBC) architectures.

On a fresh install of Debian or Raspberry Pi OS (minimal), the `scripts/tk-build-v1.sh` bash script installs
talKKonnect from source for you — dependencies, Go toolchain, source and
binary. [See the installation instructions](./docs/getting-started.md#the-easy-way-the-tk-build-v1sh-script)

Every installation needs a configuration file, `talkkonnect.xml`. Start from
[`talkkonnect-sample-202612.xml`](./sample-configs/talkkonnect-sample-202612.xml), which explains every setting with
examples and has everything that needs extra hardware switched off. An existing installation is updated with
`scripts/update-talkkonnect.sh`, which goes back to the old program if the new one does not start.

* [General Installation instructions](./docs/getting-started.md)
* [Raspberry Pi / Other Pre-made Image Instructions](./docs/hardware-builds.md)
* [Configuration and Running](./docs/running-talkkonnect.md)

**Note on the ready-made SD card images:** the downloadable images are talKKonnect **version 2**, a very old version.
They are an easy way for less technical users to burn a card and preview and test what talKKonnect does, but we are
currently at **version 4** and there are no version 4 images — for version 4 you must build from source using the
[General Installation instructions](./docs/getting-started.md).

----

## What is New in Version 4

The main additions in recent releases, newest first. The complete release notes are in [version.go](./version.go).

| Version | What was added |
| --- | --- |
| 4.24.19 – 4.24.20 | [`radio` command](./docs/terminal-cli.md) in the terminal: list, select and switch internet radio stations and set their volume |
| 4.24.18 | USB keyboards and PTT handsets work again after being unplugged, and `grab="true"` [keeps their keys from the console](./docs/running-talkkonnect.md#the-usb-keyboard-section) |
| 4.24.16 – 4.24.17 | Terminal with shell-like line editing, history search and wider Tab completion. `cfg save` keeps the comments of the XML file |
| 4.24.02 – 4.24.15 | Reliability: reconnects for as long as a server or MQTT broker is down, faster GPIO buttons, about a quarter of the network traffic while transmitting, no passwords in the log, and an internet radio that recovers from silent stations |
| 4.24.01 | [Instant replay](./docs/CONFIGURATION.md#51-settings) of the last call and of missed calls |
| 4.23.01 | [Time limit for every transmission](./docs/CONFIGURATION.md#51-settings), so a stuck PTT button cannot block the channel |
| 4.22.01 | [VOX, noise suppression and automatic gain](./docs/CONFIGURATION.md#51-settings) for the microphone |
| 4.21.01 | [Automatic level control](./docs/CONFIGURATION.md#51-settings) that makes soft and loud talkers equally loud |
| 4.20.01 | Memory channels selected from a USB keyboard |
| 4.18.01 | [Multicast output](./docs/multicast.md) to IP speakers and SIP phones |

Also new is the [Quansheng UV-K5 radio gateway](./docs/quansheng.md), which links a handheld radio to a Mumble channel.

----

## Functionality and Configurability

Because talKKonnect was originally created as software to power hardware-based IP communication devices, it has
extensive optional functionality and configurability for several common hardware
devices. [See a full overview of talKKonnect configuration and support details](./docs/functionality.md)

----

## Documentation

| Document | What is in it |
| --- | --- |
| [Getting Started](./docs/getting-started.md) | Installing, building from source, cross compiling for a Raspberry Pi, updating |
| [Configuring and Running](./docs/running-talkkonnect.md) | Starting talKKonnect, sound cards, screens, and a walkthrough of the configuration file |
| [Configuration Manual](./docs/CONFIGURATION.md) | Reference of every tag in `talkkonnect.xml` |
| [Sample Configurations](./sample-configs/README.md) | Which sample file to start from |
| [Terminal CLI](./docs/terminal-cli.md) | The command prompt, locally and over SSH |
| [HTTP API](./docs/api.md) | Every endpoint, field and command, and how to build your own user interface |
| [Voice Targets](./docs/voice-targets.md) | Whisper to users and shout to channels |
| [Multicast](./docs/multicast.md) | Mumble audio to IP speakers and SIP phones |
| [Quansheng UV-K5 Gateway](./docs/quansheng.md) | Linking a handheld radio to Mumble |
| [Features and Optional Hardware](./docs/functionality.md) | Overview of what is supported |
| [Ready-made Images](./docs/hardware-builds.md) | SD card images, version 2 only |
| [Use Cases](./docs/appliances.md) and [History](./docs/history.md) | Where talKKonnect is used, and where it came from |

----

## Using the Terminal CLI

When talKKonnect runs in a terminal it keeps a command prompt pinned to the bottom row while the log
scrolls above it. Everything the device can do is reachable from there: single keys for the common
actions, typed commands with Tab completion for the rest, and the same prompt remotely over
SSH. Settings can be changed while it runs with `cfg set` and written back to the XML file with `cfg save`. [Read the terminal CLI reference](./docs/terminal-cli.md)

----

## Voice Targets (Whisper and Shout)

A voice target sends your transmitted audio to specific users or a specific channel instead of the
channel you are joined to — whispering and shouting in Mumble terms. It is how one device pages a single
zone rather than everybody, and the `vt` command sets targets up without hand-editing the
XML. [Read about voice targets and the vt command](./docs/voice-targets.md)

----

## Multicast to IP Speakers and SIP Phones

talKKonnect can re-transmit the audio it receives from Mumble to a multicast group as RTP, so hardware IP
PA speakers (CyberData, Algo, Barix, Advanced Network Devices) and SIP desk phones such as Yealink can
hear a Mumble channel without being Mumble clients. This turns a talKKonnect node into a gateway between
a Mumble channel and an existing paging system. [Read about multicast output](./docs/multicast.md)

----

## Radio Gateways

talKKonnect can link a [Quansheng UV-K5 handheld](./docs/quansheng.md) to a Mumble channel, in either or both
directions, and can set the channels of an [SA818/DRA818 radio module](./docs/CONFIGURATION.md#611-radio-sa818-transceiver-module).
Transmit only on frequencies you are licensed for.

----

## HTTP API and Building Your Own User Interface

talKKonnect exposes two HTTP interfaces: a JSON telemetry endpoint (`/uistatus`) that publishes the
complete live state of the client, and a control API (`/?command=...`) that executes remote control
commands. Together they let you build any user interface you like, in any language, with no changes to
talKKonnect itself.

[**Read the full HTTP API specification**](./docs/api.md) — it documents every endpoint, field, command
and status code, and includes build guides for the two interfaces people most often want:

* **A framebuffer screen** — a full-screen status display drawn straight to a Linux framebuffer, HDMI
  monitor or SPI TFT panel on the talkkonnect device itself, with far more room than a 4x20 character
  LCD. [See the guide](./docs/api.md#building-a-framebuffer-screen-client)
* **A web UI** — a browser dashboard showing live state and sending control
  commands. [See the guide](./docs/api.md#building-a-web-ui)

Both are small, well-specified projects that an **AI programming agent** (such as Claude Code) can write
almost end to end. The specification includes ready-to-use starting prompts, guidance on iterating with an
agent, and a review checklist covering the mistakes that actually show up in generated
code. [See the guide](./docs/api.md#building-a-ui-with-an-ai-programming-agent)

If you build a UI this way, please share it with us — we would like to feature community-built interfaces.

## History and Features of talKKonnect

<a id="some-interesting-features"></a>

This project was created by [Suvir Kumar](https://www.linkedin.com/in/suvir-kumar-51a1333b) as a fork
of [talkiepi](http://projectable.me/) by Daniel Chote which was, in turn, a fork
of [barnard](https://github.com/layeh/barnard) a text based mumble client. talKKonnect was developed
using [golang](https://go.dev/) and based on [gumble](https://github.com/layeh/gumble) library by Tim
Cooper. [Read the full history and background of talKKonnect](./docs/history.md)

See [a video explanation of the history and reasons for creating talkkonnect](https://youtu.be/nLmHM48SqFs)

----

## Questions & Contributing

We invite interested individuals to provide feedback and improvements to the project.
You can help with creating youtube videos, documentation, programming, testing and/or feedback of your user experience.

To speak to us, connect with a standard mumble client (Android/iPhone/Windows/Linux), or with talkkonnect itself, to our
community server at mumble.talkkonnect.com port 64738. Use any unique username; no password is required. We are standing
by usually on the HAM-CB channel.

Currently we do not have a WIKI, so send feedback to <suvir@talkkonnect.com> or open an Issue on GitHub.

Please visit our [blog](https://www.talkkonnect.com) for updates on the project,
our [github](https://github.com/talkkonnect) for the latest source code,
and our [facebook](https://www.facebook.com/talkkonnect) page for future updates and information.

Thank you all for your kind feedback sent along with some pictures and use cases for talkkonnect.

----

## License

[talKKonnect](https://www.talkkonnect.com) is open source and available under
the [Mozilla Public License 2.0](./LICENSE).

<suvir@talkkonnect.com> Updated 01/01/2027. talkkonnect version 4.24.20 is the latest release as of this writing.


