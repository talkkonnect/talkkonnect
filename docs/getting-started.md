# Getting Started with talKKonnect

### Introduction
talKKonnect can be run on a variety of modern architectures. It was originally designed to run on single-board computers
(SBCs) such as the Raspberry Pi and Orange Pi, but it can now also be compiled and run on an x86 Linux PC — it has been
tested on bare metal x86 hardware and also runs as a virtual machine in a Proxmox virtualization environment. This page
has instructions for getting and running talKKonnect directly from the repository.

It is even easier, if you already have hardware such as a Raspberry Pi, to put talKKonnect on your device. Take a look at [our instructions for
using pre-made hardware builds](./hardware-builds.md) if you have one. Note that those ready-made SD card images are
talKKonnect **version 2** and are very old — they are a quick way to preview and test the features of a much earlier
talKKonnect without building anything. We are currently at **version 4**, and to run version 4 you have to build from
source using the instructions on this page.

### Build from Source
talKKonnect has been reliably tested on both Debian-based Linux distributions (especially Raspbian), as well as
Arch-based.

#### The easy way: the tk-build-v1.sh script

On a **fresh install of Debian or Raspberry Pi OS (minimal)** you do not have to do any of the steps below by hand.
The [`scripts/tk-build-v1.sh`](../scripts/tk-build-v1.sh) bash script installs talKKonnect from source for you. It:

* installs all the build and runtime dependencies (`git`, `pkg-config`, `gccgo`, PulseAudio, ALSA, `ffmpeg`, libopus and friends)
* checks that there is enough memory (950 MB of RAM and swap together) and disk space (3 GB)
* installs the latest Go toolchain, unless a recent enough one is there, for your architecture (64-bit and 32-bit ARM, and 64-bit and 32-bit x86 PC are all handled)
* creates the `talkkonnect` user and adds it to the `audio`, `dialout`, `gpio` and other required groups
* sets up `GOPATH`, `GOBIN` and the `tk` shell alias in your `.bashrc`
* clones the talKKonnect source into `/home/talkkonnect/gocode/src/github.com/talkkonnect/talkkonnect`
* builds the binary to `/home/talkkonnect/bin/talkkonnect` and prints a build report

Run it as root:

```shell
wget https://raw.githubusercontent.com/talkkonnect/talkkonnect/main/scripts/tk-build-v1.sh
sudo bash tk-build-v1.sh
```

If you have already cloned the repository, just run it from the `scripts` directory instead:

```shell
sudo bash scripts/tk-build-v1.sh
```

The script stops at the first step that fails and says which one. Fix the cause and run it again; there is no need to
reinstall the system. A board with little memory, such as a Pi Zero 2 W, needs swap space first:

```shell
sudo fallocate -l 2G /var/tkswap && sudo chmod 600 /var/tkswap && sudo mkswap /var/tkswap && sudo swapon /var/tkswap
```

The whole run is logged to `/var/log/tk-install.log`. When it finishes you still need a configuration file — copy
[`talkkonnect-sample-202612.xml`](../sample-configs/talkkonnect-sample-202612.xml), which explains every setting, or another
of the [sample configs](../sample-configs/README.md) to the program directory as
`talkkonnect.xml`, or run [`scripts/tk-post-install.sh`](../scripts/tk-post-install.sh), which asks for your
Mumble server details and writes them into a default config. It keeps an existing `talkkonnect.xml` as
`talkkonnect-<date>.xml`. See
[Configuration and Running](./running-talkkonnect.md) for what to put in it.

> **Note:** on an existing installation the script moves the old source folder to `talkkonnect.old-<date>` next to the new
> one, copies your own configs, certificates and sound files back, and replaces the binary. Delete the old folder when you
> no longer need it.

To update later, run [`scripts/update-talkkonnect.sh`](../scripts/update-talkkonnect.sh) as root. It does the same while
the old version keeps running, and restarts the `talkkonnect` service when the new one is ready. If the new version does
not start, it goes back to the old program.

```shell
sudo bash /home/talkkonnect/gocode/src/github.com/talkkonnect/talkkonnect/scripts/update-talkkonnect.sh
```

#### The manual way

If you would rather do it yourself, or you are on a distribution the script does not cover (it is Debian/`apt` based),
build it by hand.

Requirements:
* [Go 1.26.0 or newer](https://go.dev/doc/install). The build downloads the exact release named in `go.mod` when the
  installed one is older
* **libopus 1.6.1** development headers (`libopus-dev` or built from source)

Debian and Raspbian often ship an older `libopus-dev`. The dependency installer builds and installs libopus 1.6.1 automatically when needed. You can also run it directly:

```shell
sudo make deps-opus
```

In Linux (and maybe macOS) talKKonnect can be used simply by cloning the repository and building:
```shell
git clone https://github.com/talkkonnect/talkkonnect.git
cd talkkonnect
make deps # Will attempt to identify your distribution and install build dependencies
make build # Will build talKKonnect.
```

If you have any trouble with the `make deps` command, you may need to try explicitly targeting your specific distribution:
1. Arch (and Manjaro, EndeavourOS, etc.): `make deps-arch`
2. Debian (and Ubuntu, Raspbian, and so on): `make deps-debian`

#### Cross compiling for a Raspberry Pi on a Debian PC

Building on a PC is much faster than on a Pi 3B+. On a Debian PC with Go installed:

```shell
scripts/cross-compile.sh setup   # once, installs the compiler tools (uses sudo)
scripts/cross-compile.sh arm64   # 64-bit Raspberry Pi OS
scripts/cross-compile.sh armhf   # 32-bit Raspberry Pi OS
```

Run `dpkg --print-architecture` on the Pi to see which one you need. The binary is written to `dist/talkkonnect-<arch>`
and runs on Bookworm and newer. libopus is built in; the Pi only needs `sudo apt install libopenal1`, plus the usual
runtime programs such as `ffmpeg`. Stop talkkonnect on the Pi before replacing its binary.


