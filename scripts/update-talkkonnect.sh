#!/bin/bash

## talkkonnect headless mumble client/gateway with lcd screen and channel control
## Copyright (C) 2018-2019, Suvir Kumar <suvir@talkkonnect.com>
##
## This Source Code Form is subject to the terms of the Mozilla Public
## License, v. 2.0. If a copy of the MPL was not distributed with this
## file, You can obtain one at http://mozilla.org/MPL/2.0/.
##
## Software distributed under the License is distributed on an "AS IS" basis,
## WITHOUT WARRANTY OF ANY KIND, either express or implied. See the License
## for the specific language governing rights and limitations under the
## License.
##
## The Initial Developer of the Original Code is
## Suvir Kumar <suvir@talkkonnect.com>
## Portions created by the Initial Developer are Copyright (C) Suvir Kumar. All Rights Reserved.
##
## Contributor(s):
##
## Suvir Kumar <suvir@talkkonnect.com>
##
## My Blog is at www.talkkonnect.com
## The source code is hosted at github.com/talkkonnect


## Updates talkkonnect to the latest version. Please RUN this Script as root user
##
## tk-build-v1.sh does the work: it downloads and builds the new version before it replaces
## the old one, and keeps your configs, certificates and sounds. The old version runs until then.
##
## Usage: bash update-talkkonnect.sh [options for go build]

set -Eeuo pipefail

SERVICE=talkkonnect
TK_BIN=/home/talkkonnect/bin/talkkonnect
INSTALLER_URL=https://raw.githubusercontent.com/talkkonnect/talkkonnect/main/scripts/tk-build-v1.sh
SETTLE_SECS="${SETTLE_SECS:-8}" # less than the RestartSec of the service, to notice a crash

say() { echo "=> $*"; }

service_runs() { [ "$(systemctl is-active "$SERVICE" 2>/dev/null)" = active ]; }

restart_service() {
   systemctl restart "$SERVICE" || return 1
   sleep "$SETTLE_SECS"
   service_runs
}

if [ "$(id -u)" -ne 0 ]; then
   say "ERROR: run this script as root, for example: sudo bash $0" >&2
   exit 1
fi

WORK=$(mktemp -d /var/tmp/tk-update.XXXXXX)
trap 'rm -rf "$WORK"' EXIT

# A copy, because the folder this script is in is moved away during the update.
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
if [ -f "$SCRIPT_DIR/tk-build-v1.sh" ]; then
   cp "$SCRIPT_DIR/tk-build-v1.sh" "$WORK/"
elif ! curl -fsSL --retry 3 -o "$WORK/tk-build-v1.sh" "$INSTALLER_URL"; then
   say "ERROR: could not download $INSTALLER_URL. Nothing was changed."
   exit 1
fi

was_running=no
if service_runs; then was_running=yes; fi

had_binary=no
if [ -f "$TK_BIN" ]; then
   cp -p "$TK_BIN" "$TK_BIN.previous"
   had_binary=yes
fi

if ! bash "$WORK/tk-build-v1.sh" "$@"; then
   say "ERROR: the update failed, see above. The talkkonnect program was not replaced or restarted."
   exit 1
fi

if [ "$was_running" = no ]; then
   say "Finished updating talkkonnect. The $SERVICE service was not running, start talkkonnect yourself."
   exit 0
fi

say "Restarting the $SERVICE service"
if restart_service; then
   say "Finished updating talkkonnect, the new version is running."
   if [ "$had_binary" = yes ]; then say "The previous program is in $TK_BIN.previous"; fi
   exit 0
fi

say "ERROR: the new version does not keep running. See: journalctl -u $SERVICE, and /var/log/talkkonnect.log"
if [ "$had_binary" = yes ]; then
   mv -f "$TK_BIN" "$TK_BIN.failed"
   cp -p "$TK_BIN.previous" "$TK_BIN"
   if restart_service; then
      say "The previous version is running again. The new one is in $TK_BIN.failed"
   else
      say "The previous version was put back, but does not keep running either."
   fi
fi
exit 1
