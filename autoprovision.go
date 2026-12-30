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
 * talkkonnect is the based on talkiepi and barnard by Daniel Chote and Tim Cooper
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
 * autoprovision.go -- Autoprovisioning function for talkkonnect
 *
 */

package talkkonnect

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// provisioningTimeout keeps a server that does not answer from holding up the start for ever.
const provisioningTimeout = 30 * time.Second

// autoProvision downloads the config and returns where it saved it.
func autoProvision() (string, error) {
	config := Config().Global.Software.AutoProvisioning

	name := config.TkID
	if len(name) < 8 {
		macaddress, err := getMacAddr()
		if err != nil {
			return "", errors.New("TkID Configuration Provisioning XML Filenaame Not Found And Cannot Get Mac Address ")
		}
		if len(macaddress) > 0 {
			name = strings.ReplaceAll(macaddress[len(macaddress)-1], ":", "")
			log.Printf("warn: Autoprovisioning tkid %q Is Shorter Than 8 Characters, Using the MAC Address %v\n", config.TkID, name)
		}
	}
	if name == "" {
		return "", errors.New("no tkid and no MAC address to ask the provisioning server for")
	}
	if !strings.HasSuffix(strings.ToLower(name), ".xml") {
		name += ".xml"
	}

	fileURL := strings.TrimSuffix(config.URL, "/") + "/" + name
	log.Println("info: Trying to Autoprovision with URL: ", hideURLPassword(fileURL))
	path := filepath.Join(config.SaveFilePath, config.SaveFilename)
	if err := downloadConfig(path, fileURL); err != nil {
		return "", fmt.Errorf("error: DownloadFile Module Returned an Error: %q", err.Error())
	}
	return path, nil
}

// downloadConfig replaces the config file at path with the one at url. The file stays as
// it is unless all of a usable config arrived, talkkonnect could not start again without.
func downloadConfig(path string, url string) error {
	client := http.Client{Timeout: provisioningTimeout}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("error: HTTP Provisioning Server Returned Status %v %q", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	log.Println("debug: HTTP Provisioning Server Responded With Status 200 OK ")

	updated, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if err := validateConfigXML(updated); err != nil {
		return fmt.Errorf("the provisioned config is not usable: %w", err)
	}

	configFileMu.Lock()
	defer configFileMu.Unlock()
	original, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return os.WriteFile(path, updated, 0600)
	}
	if err != nil {
		return err
	}
	if bytes.Equal(original, updated) {
		return nil
	}
	return saveConfigFile(path, original, updated)
}
