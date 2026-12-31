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
 * Code Copied from https://www.socketloop.com/tutorials/golang-convert-seconds-to-human-readable-time-format-example
 *
 * Contributor(s):
 *
 * Suvir Kumar <suvir@talkkonnect.com>
 *
 * My Blog is at www.talkkonnect.com
 * The source code is hosted at github.com/talkkonnect
 *
 *
 */

package talkkonnect

import (
	"archive/zip"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	externalip "github.com/glendc/go-external-ip"
	"github.com/kennygrant/sanitize"
	"github.com/talkkonnect/gumble/gumble"
	"github.com/xackery/gomail"
)

func reset() {
	if !DaemonMode {
		fmt.Print("\033[2J\033[H")
	}
}

func esc(str string) string {
	return sanitize.HTML(str)
}

func cleanstring(str string) string {
	return sanitize.Name(str)
}

const recordUsernameMaxRunes = 255

// recordUsername sanitizes a Mumble username for recording/index storage while preserving Unicode (e.g. Thai, English).
func recordUsername(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == 0 || unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	runes := []rune(b.String())
	if len(runes) > recordUsernameMaxRunes {
		return string(runes[:recordUsernameMaxRunes])
	}
	return b.String()
}

const uiMessageMaxRunes = 200

// uiMessageText sanitizes Mumble text for framebuffer display while preserving Unicode (e.g. Thai).
func uiMessageText(s string) string {
	s = strings.TrimSpace(esc(s))
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) > uiMessageMaxRunes {
		return string(runes[:uiMessageMaxRunes])
	}
	return s
}

// uiMessageSender sanitizes a sender name for framebuffer display while preserving Unicode.
func uiMessageSender(s string) string {
	return strings.TrimSpace(esc(s))
}

func stringNeedsThai(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Thai) {
			return true
		}
	}
	return false
}

func ttsLanguageForMessage(text string) string {
	if stringNeedsThai(text) {
		if lang := Config().Global.Software.TTSMessages.TTSLanguageThai; lang != "" {
			return lang
		}
		return "th"
	}
	if lang := Config().Global.Software.TTSMessages.TTSLanguage; lang != "" {
		return lang
	}
	return "en"
}

func plural(count int, singular string) (result string) {
	if (count == 1) || (count == 0) {
		result = strconv.Itoa(count) + " " + singular + " "
	} else {
		result = strconv.Itoa(count) + " " + singular + "s "
	}
	return
}

func secondsToHuman(input int) (result string) {
	years := math.Floor(float64(input) / 60 / 60 / 24 / 7 / 30 / 12)
	seconds := input % (60 * 60 * 24 * 7 * 30 * 12)
	months := math.Floor(float64(seconds) / 60 / 60 / 24 / 7 / 30)
	seconds = input % (60 * 60 * 24 * 7 * 30)
	weeks := math.Floor(float64(seconds) / 60 / 60 / 24 / 7)
	seconds = input % (60 * 60 * 24 * 7)
	days := math.Floor(float64(seconds) / 60 / 60 / 24)
	seconds = input % (60 * 60 * 24)
	hours := math.Floor(float64(seconds) / 60 / 60)
	seconds = input % (60 * 60)
	minutes := math.Floor(float64(seconds) / 60)
	seconds = input % 60

	if years > 0 {
		result = plural(int(years), "year") + plural(int(months), "month") + plural(int(weeks), "week") + plural(int(days), "day") + plural(int(hours), "hour") + plural(int(minutes), "minute") + plural(int(seconds), "second")
	} else if months > 0 {
		result = plural(int(months), "month") + plural(int(weeks), "week") + plural(int(days), "day") + plural(int(hours), "hour") + plural(int(minutes), "minute") + plural(int(seconds), "second")
	} else if weeks > 0 {
		result = plural(int(weeks), "week") + plural(int(days), "day") + plural(int(hours), "hour") + plural(int(minutes), "minute") + plural(int(seconds), "second")
	} else if days > 0 {
		result = plural(int(days), "day") + plural(int(hours), "hour") + plural(int(minutes), "minute") + plural(int(seconds), "second")
	} else if hours > 0 {
		result = plural(int(hours), "hour") + plural(int(minutes), "minute") + plural(int(seconds), "second")
	} else if minutes > 0 {
		result = plural(int(minutes), "minute") + plural(int(seconds), "second")
	} else {
		result = plural(int(seconds), "second")
	}

	return
}

func localAddresses() {
	ifaces, err := net.Interfaces()
	if err != nil {
		log.Printf("error: localAddresses %v\n", err.Error())
		return
	}

	for _, i := range ifaces {
		addrs, err := i.Addrs()

		if err != nil {
			log.Printf("error: localAddresses %v\n", err.Error())
			continue
		}

		for _, a := range addrs {
			if i.Name != "lo" {
				log.Printf("info: %v %v\n", i.Name, a)
			}
		}
	}
}

func (b *Talkkonnect) pingconnectedserver() {

	resp, err := gumble.Ping(b.Address, time.Second*1, time.Second*5)

	if err != nil {
		log.Printf("error: Ping Error %s", err)
		return
	}

	major, minor, patch := resp.Version.SemanticVersion()

	log.Println("info: Server Address:         ", resp.Address)
	if IsConnected.Load() {
		log.Println("info: Current Channel:        ", b.currentChannel().name)
	}
	log.Println("info: Server Ping:            ", resp.Ping)
	log.Println("info: Server Version:         ", major, ".", minor, ".", patch)
	log.Println("info: Server Users:           ", resp.ConnectedUsers, "/", resp.MaximumUsers)
	log.Println("info: Server Maximum Bitrate: ", resp.MaximumBitrate)
}

func sendviagmail(username string, password string, receiver string, subject string, message string) error {

	err := gomail.Send(username, password, []string{receiver}, subject, message)
	if err != nil {
		return fmt.Errorf("sending Email Via GMAIL Error")
	}

	if Config().Global.Hardware.TargetBoard == "rpi" {
		if LCDEnabled {
			showLCD("nil", "nil", "nil", "Sending Email")
		}
		if OLEDEnabled {
			oledDisplay(false, 6, OLEDStartColumn, "Sending Email")
		}
	}

	return nil
}

func zipit(source, target string) error {
	zipfile, err := os.Create(target)
	if err != nil {
		return err
	}
	defer zipfile.Close()

	archive := zip.NewWriter(zipfile)
	defer archive.Close()

	info, err := os.Stat(source)
	if err != nil {
		return nil
	}

	var baseDir string
	if info.IsDir() {
		baseDir = filepath.Base(source)
	}

	filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}

		if baseDir != "" {
			header.Name = filepath.Join(baseDir, strings.TrimPrefix(path, source))
		}

		if info.IsDir() {
			header.Name += "/"
		} else {
			header.Method = zip.Deflate
		}

		writer, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}

		if info.IsDir() {
			return nil
		}

		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		_, err = io.Copy(writer, file)
		return err
	})

	return err
}

func createDirIfNotExist(dir string) {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		err = os.MkdirAll(dir, 0777)
		if err != nil {
			panic(err)
		}
	}
}

func cleardir(dir string) {
	// The target directory.
	//directory := CamImageSavePath	// path must end on "/"... fix for no "/"?
	directory := dir + "/" // path with "/"
	// Open the directory and read all its files.
	dirRead, _ := os.Open(directory)
	dirFiles, _ := dirRead.Readdir(0)
	// Loop over the directory's files.
	for index := range dirFiles {
		fileHere := dirFiles[index]
		// Get name of file and its full path.
		nameHere := fileHere.Name()
		fullPath := directory + nameHere
		// Remove the files.
		os.Remove(fullPath)
		log.Println("info: Removed file", fullPath)

	}
}

func dirIsEmpty(name string) (bool, error) {
	f, err := os.Open(name)
	if err != nil {
		log.Println("debug: Dir is Not Empty")
		return false, err // Not Empty
	}
	defer f.Close()

	_, err = f.Readdirnames(1) // Or f.Readdir(1)  // empty
	if err == io.EOF {
		log.Println("debug: Dir is Empty")
		return true, nil
	}
	return false, err // Either not empty or error, suits both cases
}

func isCommandAvailable(name string) bool {
	cmd := exec.Command("/bin/sh", "-c", "command -v "+name)
	if err := cmd.Run(); err != nil {
		return false
	}
	return true
}

func check(err error) {
	if err != nil {
		FatalCleanUp(err.Error())
	}
}

func fmtDuration(d time.Duration) string {
	d = d.Round(time.Minute)
	//d = d.Round(time.Second)
	h := d / time.Hour
	d -= h * time.Hour
	m := d / time.Minute
	//s := m / time.Second
	return fmt.Sprintf("%02d:%02d", h, m) // show sec’s also?
}

func before(value string, a string) string { // used for sox time
	// Get substring before a string.
	pos := strings.Index(value, a)
	if pos == -1 {
		return ""
	}
	return value[0:pos]
}

func getMacAddr() ([]string, error) {
	ifas, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var as []string
	for _, ifa := range ifas {
		a := ifa.HardwareAddr.String()
		if a != "" {
			as = append(as, a)
		}
	}
	return as, nil
}

func getOutboundIP() string {
	consensus := externalip.DefaultConsensus(nil, nil)
	ip, err := consensus.ExternalIP()
	if err == nil {
		return ip.String()
	}
	return "Could Not Get Public WAN IP"
}

func FileExists(filepath string) bool {

	fileinfo, err := os.Stat(filepath)

	if os.IsNotExist(err) {
		return false
	}

	return !fileinfo.IsDir()
}

func killSession() {
	time.Sleep(2 * time.Second)
	//c := exec.Command("reset")
	//c.Stdout = os.Stdout
	//c.Run()
	runAtExit()
	os.Exit(0)
}

func checkRegex(regex string, compareto string) bool {
	match, err := regexp.MatchString(regex, compareto)
	if err != nil {
		log.Println("error: Cannot Match Regular Expression Error", err)
		return false
	}
	return match
}

func createFolderIfNotExists(folder string) {
	dir, err := os.Open(folder)
	if os.IsNotExist(err) {
		os.MkdirAll(folder, 0700)
		return
	}

	dir.Close()
}

func generateHashName(name string) string {
	hash := md5.Sum([]byte(name))
	return hex.EncodeToString(hash[:])
}

var (
	gitHubVersionURL    = "https://raw.githubusercontent.com/talkkonnect/talkkonnect/main/version.go"
	gitHubVersionClient = http.Client{Timeout: 10 * time.Second}
	gitHubVersionLine   = regexp.MustCompile(`talkkonnectVersion.*"(.+)"`)
)

// checkGitHubVersion returns the version on GitHub, or that of this one if it cannot be read.
func checkGitHubVersion() string {
	response, err := gitHubVersionClient.Get(gitHubVersionURL)
	if err != nil {
		log.Println("error: Cannot Get Version from GitHub: ", err)
		return talkkonnectVersion
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		log.Println("error: Cannot Get Version from GitHub: ", response.Status)
		return talkkonnectVersion
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		log.Println("error: Cannot Get Version from GitHub: ", err)
		return talkkonnectVersion
	}
	if match := gitHubVersionLine.FindSubmatch(content); match != nil {
		return string(match[1])
	}
	return talkkonnectVersion
}

func checkSBCVersion() string {
	if Config().Global.Hardware.TargetBoard != "rpi" {
		return "unknown"
	}

	fileContent, err := os.ReadFile("/proc/device-tree/model")
	if err != nil {
		log.Println("error: Cannot Check Raspberry Pi Board Version")
		return "unknown"
	}

	return string(fileContent[:])
}

func findMQTTButton(findMQTTButton string) mqttPubButtonStruct {
	for _, button := range Config().Global.Software.RemoteControl.MQTT.Settings.Pubpayload.Mqtt {
		if button.Item == findMQTTButton && button.Enabled {
			return mqttPubButtonStruct{button.Item, button.Payload, button.Enabled}
		}
	}
	return mqttPubButtonStruct{"", "", false}
}

// messageOnLCD is true while a text message is on the first two rows of the LCD.
var messageOnLCD atomic.Bool

// clearLCDMessage puts what the message has overwritten back.
func (b *Talkkonnect) clearLCDMessage(status string) {
	if messageOnLCD.Swap(false) {
		now := b.currentChannel()
		showLCD(status, "("+strconv.Itoa(now.users)+")"+now.name, "nil", "nil")
	}
}

func (b *Talkkonnect) txScreen() {
	if LCDEnabled {
		b.clearLCDMessage("Online/TX")
		showLCD("Online/TX", "nil", "nil", "TX at "+time.Now().Format("15:04:05"))
	}
	if OLEDEnabled {
		Oled.DisplayOn()
		LCDIsDark.Store(false)
		oledDisplay(false, 0, OLEDStartColumn, "Online/TX")
		oledDisplay(false, 2, OLEDStartColumn, "") // "Msg From"
		oledDisplay(false, 3, OLEDStartColumn, "TX at "+time.Now().Format("15:04:05"))
		oledDisplay(false, 4, OLEDStartColumn, "")
		oledDisplay(false, 5, OLEDStartColumn, "")
		oledDisplay(false, 6, OLEDStartColumn, "Please Visit")
		oledDisplay(false, 7, OLEDStartColumn, "www.talkkonnect.com")
	}
}

func (b *Talkkonnect) rxScreen(LastSpeaker string) {
	if LCDEnabled && Config().Global.Hardware.TargetBoard == "rpi" {
		GPIOOutPin("backlight", "on")
		b.clearLCDMessage("Online/RX")
		showLCD() // lights it if it is dark
		resetBackLightTime()
	}
	if OLEDEnabled && Config().Global.Hardware.TargetBoard == "rpi" {
		Oled.DisplayOn()
		oledDisplay(false, 0, OLEDStartColumn, "Online/RX")
		oledDisplay(false, 2, OLEDStartColumn, "") // "Msg From"
		oledDisplay(false, 3, OLEDStartColumn, LastSpeaker+" "+time.Now().Format("15:04:05"))
		oledDisplay(false, 4, OLEDStartColumn, "")
		oledDisplay(false, 5, OLEDStartColumn, "")
		oledDisplay(false, 6, OLEDStartColumn, "Please Visit")
		oledDisplay(false, 7, OLEDStartColumn, "www.talkkonnect.com")
		resetBackLightTime()
	}
	if beacon := Config().Global.Software.Beacon; beacon.Enabled { // read once, a ticker panics on 0
		BeaconTime.Reset(time.Duration(time.Duration(beacon.BeaconTimerSecs) * time.Second))
	}
}

func joinedLeftScreen(user string, info string) {
	if LCDEnabled {
		showLCD("Online/RX", "nil", user, info)
	}
	if OLEDEnabled {
		Oled.DisplayOn()
		LCDIsDark.Store(false)
		oledDisplay(false, 0, OLEDStartColumn, "Online/RX")
		oledDisplay(false, 3, OLEDStartColumn, user)
		oledDisplay(false, 4, OLEDStartColumn, info)
		oledDisplay(false, 5, OLEDStartColumn, "")
		oledDisplay(false, 6, OLEDStartColumn, "Please Visit       ")
		oledDisplay(false, 7, OLEDStartColumn, "www.talkkonnect.com")
	}
}

// markFirstVoiceTargetCurrent makes the first configured voice target the starting
// point for VTMove. An account without any voice targets is valid and left alone.
func markFirstVoiceTargetCurrent() {
	accountIndex := configAccountIndex()
	if accountIndex < 0 {
		return
	}
	changeConfig(func(config *ConfigStruct) {
		if targets := config.Accounts.Account[accountIndex].Voicetargets.ID; len(targets) > 0 {
			targets[0].IsCurrent = true
		}
	})
}

// VTMove steps to the next ("up") or previous ("down") voice target of the account in
// use, wrapping around at the ends.
func (b *Talkkonnect) VTMove(command string) {
	accountIndex := configAccountIndex()
	if accountIndex < 0 {
		return
	}
	var selected uint32
	var moved bool
	changeConfig(func(config *ConfigStruct) {
		targets := config.Accounts.Account[accountIndex].Voicetargets.ID
		if len(targets) == 0 {
			return
		}

		current := -1
		for i := range targets {
			if targets[i].IsCurrent {
				current = i
				break
			}
		}

		last := len(targets) - 1
		next := 0
		switch command {
		case "up":
			// Nothing is current when the first target was added at run time: start at 0.
			if current < last {
				next = current + 1
			}
		case "down":
			next = last
			if current > 0 {
				next = current - 1
			}
		default:
			return
		}

		if current >= 0 {
			targets[current].IsCurrent = false
		}
		targets[next].IsCurrent = true
		selected, moved = targets[next].Value, true
	})
	if moved {
		b.cmdSendVoiceTargets(selected)
	}
}

// displayText is a name or message from Mumble as people read and speak it, in one line.
func displayText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(esc(s))), " ")
}

var notOnScreens = regexp.MustCompile("[^ -~]+")

// screenText replaces what the LCD and OLED have no characters for, such as Thai.
func screenText(in string) string {
	return notOnScreens.ReplaceAllString(in, "?")
}

func UniqueSliceElements[T comparable](inputSlice []T) []T {
	uniqueSlice := make([]T, 0, len(inputSlice))
	seen := make(map[T]bool, len(inputSlice))
	for _, element := range inputSlice {
		if !seen[element] {
			uniqueSlice = append(uniqueSlice, element)
			seen[element] = true
		}
	}
	return uniqueSlice
}
