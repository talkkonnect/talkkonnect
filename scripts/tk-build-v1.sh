#!/bin/bash

## talKKonnect Raspberry Pi or PC installation script By Zoran D
##
## Installs everything talkkonnect needs, downloads its source and builds it.
## Run it as root. It stops at the first step that fails and says which one.
##
## Usage: bash tk-build-v1.sh [options for go build]

set -Eeuo pipefail

TK_HOME=/home/talkkonnect
TK_REPO=https://github.com/talkkonnect/talkkonnect
TK_SRC=$TK_HOME/gocode/src/github.com/talkkonnect/talkkonnect
TK_BIN=$TK_HOME/bin/talkkonnect
LOG=/var/log/tk-install.log

MIN_MEMORY_MB=950     # RAM and swap together
MIN_DISK_MB=3000      # packages, Go, the source and the build
STEP="starting"
WORK=""

say() { echo "=> $*"; }

die() {
   say "ERROR: $*"
   exit 1
}

step() {
   STEP="$*"
   say "$*"
}

finished() {
   local status=$?
   if [ -n "$WORK" ]; then rm -rf "$WORK"; fi
   if [ "$status" -ne 0 ]; then
      say "Failure report from $(date '+%d.%m.%Y at %H:%M:%S')"
      say "talkkonnect was NOT installed. It stopped at this step: $STEP"
      say "The messages above say why. They are also in $LOG"
      say "After fixing it you can run this script again, there is no need to reinstall the system."
      say "Check old or current issues at: https://github.com/talkkonnect/talkkonnect/issues"
   fi
}

mem_mb() { awk -v want="$1" '$1 ~ want {sum += $2} END {print int(sum / 1024)}' /proc/meminfo; }

check_system() {
   step "Checking memory and disk space"
   local total free dir
   total=$(mem_mb '^(MemTotal|SwapTotal):$')
   if [ "$total" -lt "$MIN_MEMORY_MB" ]; then
      say "This system has $total MB of memory and swap, building needs at least $MIN_MEMORY_MB MB."
      say "Add swap space, for example 2 GB until the next restart, and run this script again:"
      say "   fallocate -l 2G /var/tkswap && chmod 600 /var/tkswap && mkswap /var/tkswap && swapon /var/tkswap"
      die "not enough memory"
   fi
   # The packages are already there when this ran before.
   if [ -x "$TK_BIN" ]; then MIN_DISK_MB=1000; fi
   for dir in /home /usr /var/tmp; do
      free=$(df -Pm "$dir" | awk 'NR == 2 {print $4}')
      if [ "$free" -lt "$MIN_DISK_MB" ]; then
         die "not enough disk space: $dir has $free MB free, $MIN_DISK_MB MB are needed"
      fi
   done
   # Compiling several packages at once is what runs a small board out of memory.
   if [ "$total" -lt 2000 ]; then
      say "Only $total MB of memory and swap, building one package at a time. This takes longer."
      export GOFLAGS="${GOFLAGS:+$GOFLAGS }-p=1"
   fi
}

install_packages() {
   step "Installing the packages talkkonnect needs"
   export DEBIAN_FRONTEND=noninteractive
   apt-get update
   apt-get -y install adduser ca-certificates curl screen pkg-config git gccgo libopenal-dev \
      libopus-dev opus-tools pulseaudio pulseaudio-utils libasound2-dev ffmpeg psmisc
}

create_user() {
   step "Setting up the talkkonnect user"
   if id -u talkkonnect >/dev/null 2>&1; then
      say "talkkonnect user already exists"
   else
      adduser --disabled-password --gecos "" talkkonnect
      # Not every system has all of these, gpio is for Raspberry Pi OS only. usermod adds
      # none at all when one is missing.
      local group
      for group in cdrom audio video plugdev users dialout dip input pulse pulse-access gpio; do
         if getent group "$group" >/dev/null; then usermod -a -G "$group" talkkonnect; fi
      done
   fi
   # Needed for pulseaudio when talkkonnect runs as root.
   if getent group pulse-access >/dev/null; then usermod -a -G pulse-access root; fi

   mkdir -p "$TK_HOME/gocode" "$TK_HOME/bin"
   touch /var/log/talkkonnect.log
}

# The new source is complete before the old one is moved away, and nothing is deleted.
download_source() {
   step "Downloading the talkkonnect source"
   local parent new old file
   parent=$(dirname "$TK_SRC")
   new=$parent/.talkkonnect-new
   if [ -d "$TK_SRC/.git" ] && [ -n "$(git -C "$TK_SRC" log --oneline -1 --branches --not --remotes 2>/dev/null)" ]; then
      die "$TK_SRC has commits that are not on GitHub. Push them or move that folder away first"
   fi
   mkdir -p "$parent"
   rm -rf "$new"
   if ! git clone --depth 1 "$TK_REPO" "$new"; then
      rm -rf "$new"
      die "git could not download $TK_REPO"
   fi
   if [ -n "$(ls -A "$TK_SRC" 2>/dev/null)" ]; then
      old=$TK_SRC.old-$(date '+%Y%m%d-%H%M%S')
      mv "$TK_SRC" "$old"
      say "The previous source, with everything in that folder, is now in $old"
      # Configs, certificates and sounds that are not part of the source are the user's own.
      while IFS= read -r file; do
         if [ ! -e "$new/$file" ]; then
            mkdir -p "$new/$(dirname "$file")"
            cp -p "$old/$file" "$new/$file"
            say "Kept your $file"
         fi
      done < <(cd "$old" && find . -maxdepth 1 -type f \( -name '*.xml' -o -name '*.pem' -o -name '*.key' -o -name '*.crt' \) -printf '%P\n'
               cd "$old" && if [ -d soundfiles ]; then find soundfiles -type f; fi)
   elif [ -d "$TK_SRC" ]; then
      rmdir "$TK_SRC"
   fi
   mv "$new" "$TK_SRC"
}

install_opus() {
   step "Installing the Opus codec"
   bash "$TK_SRC/scripts/deps/opus.sh"
}

install_go() {
   step "Installing Go"
   export PATH=/usr/local/go/bin:$PATH
   local needed installed arch goarch latest
   needed=$(awk '$1 == "go" {print $2; exit}' "$TK_SRC/go.mod")
   if command -v go >/dev/null; then
      installed=$(cd / && go env GOVERSION | sed 's/^go//')
      if [ "$(printf '%s\n' "$needed" "$installed" | sort -V | head -n 1)" = "$needed" ]; then
         say "Go $installed is already installed"
         return
      fi
      say "Go $installed is too old, talkkonnect needs $needed"
   fi

   arch=$(dpkg --print-architecture)
   case "$arch" in
      arm64) goarch=arm64 ;;
      armhf | armel) goarch=armv6l ;;
      amd64) goarch=amd64 ;;
      i386) goarch=386 ;;
      *) die "don't know how to install Go on $arch, install it yourself and run this script again" ;;
   esac
   latest=$(curl -fsSL --retry 3 'https://go.dev/VERSION?m=text' | grep -m 1 '^go') || die "could not find out the latest Go version"
   say "Downloading $latest for $goarch"
   curl -fsSL --retry 3 -o "$WORK/go.tar.gz" "https://go.dev/dl/$latest.linux-$goarch.tar.gz"
   mkdir "$WORK/unpack"
   tar -xzf "$WORK/go.tar.gz" -C "$WORK/unpack"
   if [ -e /usr/local/go ]; then
      mv /usr/local/go "/usr/local/go.old-$(date '+%Y%m%d-%H%M%S')"
   fi
   mv "$WORK/unpack/go" /usr/local/go
   rm -rf "$WORK/go.tar.gz" "$WORK/unpack"
   hash -r
   go version
}

add_to_bashrc() { # what to look for, the line to add
   if grep -qF "$1" ~/.bashrc 2>/dev/null; then
      say "$1 is already in .bashrc"
   else
      echo "$2" >> ~/.bashrc
   fi
}

setup_environment() {
   step "Setting up the environment"
   # shellcheck disable=SC2016 # $PATH is for .bashrc to expand
   add_to_bashrc '/usr/local/go/bin' 'export PATH=$PATH:/usr/local/go/bin'
   add_to_bashrc "GOPATH=$TK_HOME/gocode" "export GOPATH=$TK_HOME/gocode"
   add_to_bashrc "GOBIN=$TK_HOME/bin" "export GOBIN=$TK_HOME/bin"
   add_to_bashrc 'GO111MODULE=auto' 'export GO111MODULE=auto'
   add_to_bashrc "alias tk=" "alias tk='cd $TK_SRC/'"
   export GOPATH=$TK_HOME/gocode GOBIN=$TK_HOME/bin GO111MODULE=auto
}

build() {
   step "Building talkkonnect, this can take a long time on a small board"
   cd "$TK_SRC"
   CC=gccgo go build "$@" -o "$TK_BIN.new" ./cmd/talkkonnect
   mv -f "$TK_BIN.new" "$TK_BIN" # also works while the old one is running
}

report() {
   step "Build report from $(date '+%d.%m.%Y at %H:%M:%S')"
   say "Finished building talkkonnect. It's a success!"
   say "Time to build talkkonnect: $((SECONDS / 3600))hrs $(((SECONDS / 60) % 60))min $((SECONDS % 60))sec"
   say "Your talkkonnect version: $(sed -n 's/.*talkkonnectVersion.*"\(.*\)".*/\1/p' "$TK_SRC/version.go")"
   say "Your Opus codec version: $(pkg-config --modversion opus)"
   say "Your Golang version: $(go env GOVERSION)"
   say "talkkonnect binary size: $(du -h "$TK_BIN" | cut -f 1)"
   say "talkkonnect binary path: $TK_BIN"
   say "*** What's left to do before running talkkonnect? ***"
   if [ -f "$TK_SRC/talkkonnect.xml" ]; then
      say "1. Compare your talkkonnect.xml with the current sample-configs"
   else
      say "1. Copy a sample xml config from sample-configs to $TK_SRC/talkkonnect.xml"
      say "   and adjust it for the desired Mumble server settings and program features."
   fi
   say "2. Check your sound system and adjust talkkonnect xml config sound input/output device names"
   say "You can then start talkkonnect."
   say "Happy t-a-l-K-K-o-n-n-e-c-t-i-n-g!"
   say "Keep checking $TK_REPO for the news."
}

main() {
   trap finished EXIT
   SECONDS=0
   check_system
   # Not /tmp: it is often in memory and too small for the build.
   WORK=$(mktemp -d /var/tmp/tk-build.XXXXXX)
   export TMPDIR=$WORK
   install_packages
   create_user
   download_source
   install_opus
   install_go
   setup_environment
   build "$@"
   report
}

if [ "$(id -u)" -ne 0 ]; then
   echo "=> ERROR: run this script as root, for example: sudo bash $0" >&2
   exit 1
fi

set +e # main keeps its own, its status is needed after tee
( set -e; main "$@" ) 2>&1 | tee "$LOG"
exit "${PIPESTATUS[0]}"
