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


## Installation BASH Script for talkkonnect on a fresh install of Debian or Armbian for Orange Pi boards
## Please RUN this Script as root user
##
## This is an older name of tk-build-v1.sh, which does all the work, on 32 and 64 bit boards.
##
## Usage: bash tkbuild-orangepi-32bit.sh [options for go build]

set -euo pipefail

INSTALLER_URL=https://raw.githubusercontent.com/talkkonnect/talkkonnect/main/scripts/tk-build-v1.sh

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" >/dev/null 2>&1 && pwd)"
if [ -f "$SCRIPT_DIR/tk-build-v1.sh" ]; then
   exec bash "$SCRIPT_DIR/tk-build-v1.sh" "$@"
fi

# This script was downloaded on its own. A fresh system may have only one of curl and wget.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
echo "=> Downloading $INSTALLER_URL"
if command -v curl >/dev/null; then
   download=(curl -fsSL --retry 3 -o "$work/tk-build-v1.sh" "$INSTALLER_URL")
else
   download=(wget -nv -O "$work/tk-build-v1.sh" "$INSTALLER_URL")
fi
if ! "${download[@]}"; then
   echo "=> ERROR: could not download it. Nothing was installed." >&2
   exit 1
fi
bash "$work/tk-build-v1.sh" "$@"
