/*
 * talkkonnect headless mumble client/gateway with lcd screen and channel control
 * Copyright (C) 2018-2019, Suvir Kumar <suvir@talkkonnect.com>
 *
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at http://mozilla.org/MPL/2.0/.
 *
 * Software distributed under the License is distributed on an "AS IS" basis,
 * WITHOUT WARRANTY OF ANY KIND, either express or implied. See the License
 * for the specific language governing rights and limitations under the
 * License.
 *
 * The Initial Developer of the Original Code is
 * Suvir Kumar <suvir@talkkonnect.com>
 * Portions created by the Initial Developer are Copyright (C) Suvir Kumar. All Rights Reserved.
 *
 * Contributor(s):
 *
 * Suvir Kumar <suvir@talkkonnect.com>
 *
 * My Blog is at www.talkkonnect.com
 * The source code is hosted at github.com/talkkonnect
 *
 */

package talkkonnect

// The "radio" command of the CLI. Like mc it does not need the actions to be enabled under <http>.

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

const radioCLIUsage = `Usage:
  radio list                list the stations, * marks the selected one
  radio next                select the next station
  radio prev                select the previous station
  radio <number>            play the station with this number in the list
  radio <name>              play the station with this name, a part of it is enough
  radio on / off            switch the radio on or off
  radio volume              show the volume and what it can be set to
  radio volume up / down    change the volume by one step
  radio volume <percent>    set the volume, more than 100 amplifies
Notes:
  A number or name also switches the radio on. next and prev do not, while it is
  off they only select what plays when it is switched on.
  The volume stays until talkkonnect restarts, <MasterVolume> is the one it starts
  with. While a station plays, it is connected again to change its volume.
  The stations are in the <Radio> section of talkkonnect.xml.`

// bottomCLIHandleRadioLine runs one "radio ..." line.
func (b *Talkkonnect) bottomCLIHandleRadioLine(w io.Writer, line string) {
	words := voiceTargetCLITokens(line)
	wanted := ""
	if len(words) > 1 {
		wanted = strings.TrimSpace(strings.Join(words[1:], " "))
	}
	sub := strings.ToLower(wanted)
	if sub == "help" || sub == "?" {
		fmt.Fprintln(w, radioCLIUsage)
		return
	}
	if internetRadioStationCount() == 0 {
		fmt.Fprintln(w, "The internet radio is disabled or has no stations.")
		return
	}

	if first, _, _ := strings.Cut(sub, " "); first == "volume" || first == "vol" {
		radioCLIVolume(w, strings.TrimSpace(strings.TrimPrefix(sub, first)))
		return
	}

	switch sub {
	case "", "list", "status":
		radioCLIList(w)
		return
	case "next":
		internetRadioNextStation(b)
	case "prev", "previous":
		internetRadioPrevStation(b)
	case "on", "off":
		if on := InternetRadioStatusSnapshot().Status != "off"; on != (sub == "on") {
			internetRadioQuickToggle(b)
		}
	default:
		if err := internetRadioPlayStation(b, wanted); err != nil {
			fmt.Fprintf(w, "%v\n", err)
			return
		}
	}
	fmt.Fprint(w, internetRadioState("Radio"))
}

func radioCLIVolume(w io.Writer, value string) {
	switch value {
	case "":
		lowest, highest := irVolumeRange()
		fmt.Fprintf(w, "Radio volume %d%%, it can be %d to %d.\n", InternetRadioStatusSnapshot().Volume, lowest, highest)
		return
	case "up", "+":
		internetRadioVolUp()
	case "down", "-":
		internetRadioVolDown()
	default:
		percent, err := strconv.ParseUint(strings.TrimSuffix(value, "%"), 10, 16) // +5 is not 5
		if err != nil {
			fmt.Fprintf(w, "Unknown volume %q, use up, down or a number such as 60.\n", value)
			return
		}
		if err := internetRadioSetVolume(int(percent)); err != nil {
			fmt.Fprintf(w, "Not changed, %v.\n", err)
			return
		}
	}
	fmt.Fprint(w, internetRadioState("Radio"))
}

func radioCLIList(w io.Writer) {
	stations, selected := internetRadioStations()
	for i, st := range stations {
		mark := " "
		if i == selected {
			mark = "*"
		}
		name := st.name
		if name == "" {
			name = st.url
		}
		fmt.Fprintf(w, "%s %2d  %s\n", mark, i+1, name)
	}
	fmt.Fprint(w, internetRadioState("Radio"))
}

func internetRadioStations() (stations []irStation, selected int) {
	ir.mu.Lock()
	defer ir.mu.Unlock()
	return slices.Clone(ir.stations), ir.currentIdx
}

// irMatchStation finds a station by its number from 1, its name, the start of its name or a part
// of it, in this order.
func irMatchStation(stations []irStation, wanted string) (int, error) {
	number, err := strconv.Atoi(wanted)
	if err == nil && number >= 1 && number <= len(stations) {
		return number - 1, nil
	}
	lower := strings.ToLower(wanted)
	for _, matches := range []func(name, wanted string) bool{
		func(name, wanted string) bool { return name == wanted },
		strings.HasPrefix,
		strings.Contains,
	} {
		var found []int
		for i, st := range stations {
			if lower != "" && matches(strings.ToLower(st.name), lower) {
				found = append(found, i)
			}
		}
		if len(found) == 1 {
			return found[0], nil
		}
		if len(found) > 1 {
			var names []string
			for _, i := range found {
				names = append(names, fmt.Sprintf("%d %s", i+1, stations[i].name))
			}
			return 0, fmt.Errorf("%q fits several stations: %s", wanted, strings.Join(names, ", "))
		}
	}
	if err == nil {
		return 0, fmt.Errorf("no station %d, there are %d", number, len(stations))
	}
	return 0, fmt.Errorf("no station %q, radio list shows them", wanted)
}

func radioComplete(words []string) []string {
	if len(words) == 1 && (strings.EqualFold(words[0], "volume") || strings.EqualFold(words[0], "vol")) {
		return []string{"down", "up"}
	}
	if len(words) > 0 {
		return nil
	}
	out := []string{"list", "next", "off", "on", "prev", "volume"}
	if internetRadioStationCount() == 0 {
		return out
	}
	stations, _ := internetRadioStations()
	for _, st := range stations {
		if st.name != "" {
			out = append(out, st.name)
		}
	}
	return out
}
