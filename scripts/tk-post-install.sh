#!/bin/bash

# talkkonnect post installation script to copy a default xml config and prompt for Mumble server info.
# Start in the "pc" mode for the initial connectivity test, before enabling peripherals like displays, leds, buttons.
# By Zoran D
#
# Nothing is changed before all questions are answered. An existing config is kept as a backup.

# shellcheck disable=SC2154 # ask and choose assign the variables they are given
set -euo pipefail

TK_HOME="${TK_HOME:-/home/talkkonnect}"
TK_SRC=$TK_HOME/gocode/src/github.com/talkkonnect/talkkonnect
TK_BIN=$TK_HOME/bin/talkkonnect
CONFIG=$TK_SRC/talkkonnect.xml
SAMPLE=talkkonnect-version2-usb-gpio-example.xml
SAMPLE_URL=https://raw.githubusercontent.com/talkkonnect/talkkonnect/main/sample-configs/$SAMPLE

die() {
   echo "ERROR: $*" >&2
   exit 1
}

# ask <variable> <question> [default]
ask() {
   local _reply # not a name that a caller asks for
   IFS= read -rp "$2" _reply || die "no answer, nothing was changed"
   printf -v "$1" '%s' "${_reply:-${3:-}}"
}

# choose <variable> <question> <value for 1> <value for 2> ...
choose() {
   local variable=$1 question=$2 answer
   shift 2
   while true; do
      ask answer "$question"
      if [[ "$answer" =~ ^[1-9]$ ]] && [ "$answer" -le "$#" ]; then
         printf -v "$variable" '%s' "${!answer}"
         return
      fi
      echo "Please enter a number from 1 to $#."
   done
}

xml_escape() {
   printf '%s' "$1" | sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g' -e 's/"/\&quot;/g'
}

# set_text <what comes before> <what comes after> <text>
# Replaces what is between the two, only the first time they are in the file. The account comes
# first there, the logins of other things have the same names.
set_text() {
   BEFORE=$1 AFTER=$2 TEXT=$(xml_escape "$3") awk '
      !done && (start = index($0, ENVIRON["BEFORE"])) {
         start += length(ENVIRON["BEFORE"])
         rest = substr($0, start)
         if (end = index(rest, ENVIRON["AFTER"])) {
            $0 = substr($0, 1, start - 1) ENVIRON["TEXT"] substr(rest, end)
            done = 1
         }
      }
      { print }
      END { exit !done }
   ' "$new" > "$new.edit" || die "could not find $1 in the sample config, nothing was changed"
   mv "$new.edit" "$new"
}

[ -d "$TK_SRC" ] || die "talkkonnect code was not found in $TK_SRC. Run tk-build-v1.sh first."
[ -w "$TK_SRC" ] || die "cannot write to $TK_SRC. Run this script as root, for example: sudo bash $0"

work=$(mktemp -d "$TK_SRC/.tk-post-install.XXXXXX") # same file system, so that mv replaces in one step
trap 'rm -rf "$work"' EXIT
new=$work/talkkonnect.xml

if [ -f "$TK_SRC/sample-configs/$SAMPLE" ]; then
   cp "$TK_SRC/sample-configs/$SAMPLE" "$new"
elif ! curl -fsSL --retry 3 -o "$new" "$SAMPLE_URL"; then
   die "could not download the default config, nothing was changed"
fi

if [ -f "$CONFIG" ]; then
   echo "There is a talkkonnect.xml already. It will be backed up and replaced by a new one."
fi
echo "You will be asked to enable one default Mumble server connection."
echo "If you need to connect to more Mumble servers, please edit your talkkonnect xml configuration manually."

echo "Choose targetboard Raspberry Pi (1) or PC (2)"
echo "(1) Raspberry Pi"
echo "(2) PC"
choose targetboard "Targetboard: " rpi pc

echo "Choose talkkonnect logging mode (1), (2) or (3)"
echo "(1) Screen"
echo "(2) Screen with line number"
echo "(3) Screen and file with line number"
choose logging "Logging mode: " screen screenwithlineno screenandfilewithlineno

ask description "Enter Mumble server description (example: talkkonnect-community-server): " talkkonnect-community-server
ask server "Enter Mumble server name and port (example: mumble.talkkonnect.com:64738): " mumble.talkkonnect.com:64738
case "$server" in *:*) ;; *) server=$server:64738 ;; esac
username=""
while [ -z "$username" ]; do ask username "Enter Mumble user name: "; done
IFS= read -rsp "Enter Mumble user password (not shown, none if empty): " password || die "no answer, nothing was changed"
echo
ask channel "Enter Mumble channel (none for /): "
ask ident "User identity: "

set_text '<hardware targetboard="' '"' "$targetboard"
set_text '<logging>' '</logging>' "$logging"
set_text '<account name="' '"' "${description// /-}"
set_text '<serverandport>' '</serverandport>' "$server"
set_text '<username>' '</username>' "$username"
set_text '<password>' '</password>' "$password"
set_text '<channel>' '</channel>' "$channel"
set_text '<ident>' '</ident>' "$ident"

chmod 644 "$new"
if [ -f "$CONFIG" ]; then
   backup=$TK_SRC/talkkonnect-$(date '+%Y%m%d-%H%M%S').xml
   cp -p "$CONFIG" "$backup"
   echo "Your old config is now in $backup"
   chmod --reference="$CONFIG" "$new"
   chown --reference="$CONFIG" "$new"
fi
mv -f "$new" "$CONFIG"
echo "talkkonnect xml config is ready: $CONFIG"

if [ "$(systemctl is-active talkkonnect 2>/dev/null)" = active ]; then
   ask answer "The talkkonnect service is running. Restart it with the new config? [Y/n] " y
   case "$answer" in
      [Yy]*) systemctl restart talkkonnect && echo "Restarted the talkkonnect service." ;;
      *) echo "The new config is used from the next start." ;;
   esac
elif pgrep -x talkkonnect >/dev/null; then
   echo "talkkonnect is running. Stop it and start it again to use the new config."
elif [ -x "$TK_BIN" ]; then
   ask answer "Start talkkonnect now for a test? Ctrl-C ends it. [Y/n] " y
   case "$answer" in
      [Yy]*)
         rm -rf "$work"
         cd "$TK_SRC"
         exec "$TK_BIN" -config="$CONFIG"
         ;;
   esac
   echo "You can now launch your talkkonnect instance!"
else
   echo "There is no $TK_BIN yet. Run tk-build-v1.sh to build it."
fi
