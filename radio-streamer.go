/*
 * talkkonnect headless mumble client/gateway with lcd screen and channel control
 * Copyright (C) 2018-2019, Suvir Kumar <suvir@talkkonnect.com>
 *
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at http://mozilla.org/MPL/2.0/.
 *
 * radio-streamer.go -- streaming internet radio for talkkonnect (ffmpeg → ALSA)
 */

package talkkonnect

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type irStation struct {
	name    string
	url     string
	vol     int
	backend string
}

// irPlayer is one ffmpeg, with yt-dlp in front of it for YouTube.
type irPlayer struct {
	cmd      *exec.Cmd // nil until the player before it has exited
	ytdlpCmd *exec.Cmd
	in       io.WriteCloser
	exited   chan struct{}
}

type streamingFFmpeg struct {
	mu      sync.Mutex
	current *irPlayer     // nil when stopped
	last    chan struct{} // closed when the player started last has exited, nil before the first
}

// irQuitTimeout is how long ffmpeg gets to act on "q" before it is killed. It does not
// read its keyboard input while it is stuck connecting to a station. The next station
// waits for this.
var irQuitTimeout = time.Second

// irNetworkTimeout is how long a station may send nothing before ffmpeg gives up. Without
// it ffmpeg waits forever, and the radio is silent while it seems to play.
const irNetworkTimeout = 15 * time.Second

func (f *streamingFFmpeg) playing() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current != nil
}

// close stops the player without waiting for it to exit.
func (f *streamingFFmpeg) close() {
	f.stop(false)
}

// forceKill terminates the ffmpeg child immediately (graceful quit via stdin is not reliable on exit).
func (f *streamingFFmpeg) forceKill() {
	f.stop(true)
}

func (f *streamingFFmpeg) stop(kill bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.current
	f.current = nil
	if p == nil || p.cmd == nil {
		return
	}
	if p.ytdlpCmd != nil {
		_ = p.ytdlpCmd.Process.Kill()
	}
	if kill || p.in == nil {
		_ = p.cmd.Process.Kill()
		return
	}
	_, _ = p.in.Write([]byte("q"))
	_ = p.in.Close()
	proc := p.cmd.Process
	time.AfterFunc(irQuitTimeout, func() { _ = proc.Kill() }) // no-op once it has exited
}

// start replaces the player by one for streamURL and returns at once. The new player starts
// when the old one has exited, because many sound devices can only be opened once. onExit
// learns if the end was planned, and how long the player ran.
func (f *streamingFFmpeg) start(streamURL string, gain float64, alsaDevice, ffmpegPath string, useYtDlp bool, ytDlpPath, ytFormat string, onExit func(wasPlanned bool, played time.Duration)) {
	f.close()
	p := &irPlayer{exited: make(chan struct{})}
	f.mu.Lock()
	previous := f.last
	f.current, f.last = p, p.exited
	f.mu.Unlock()

	SafeGo(func() {
		if previous != nil {
			<-previous
		}
		var err error
		started := time.Now()
		f.mu.Lock()
		if f.current == p { // not stopped or replaced while waiting
			if useYtDlp {
				err = p.startYoutube(streamURL, gain, alsaDevice, ffmpegPath, ytDlpPath, ytFormat)
			} else {
				err = p.startDirect(streamURL, gain, alsaDevice, ffmpegPath)
			}
		}
		f.mu.Unlock()
		if p.cmd != nil {
			err = p.wait()
		}
		close(p.exited)

		f.mu.Lock()
		wasPlanned := f.current != p
		if !wasPlanned {
			f.current = nil
		}
		f.mu.Unlock()
		if err != nil && !wasPlanned {
			log.Printf("warn: internet radio player failed: %v\n", err)
		}
		onExit(wasPlanned, time.Since(started))
	})
}

// wait returns when ffmpeg has exited. yt-dlp has nobody to download for after that.
func (p *irPlayer) wait() error {
	err := p.cmd.Wait()
	if p.ytdlpCmd != nil {
		_ = p.ytdlpCmd.Process.Kill()
		_ = p.ytdlpCmd.Wait()
	}
	return err
}

func irFFmpegArgs(input string, gain float64, alsaDevice string) []string {
	args := []string{"-hide_banner", "-loglevel", "error"}
	if u := strings.ToLower(input); strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		args = append(args, "-rw_timeout", fmt.Sprint(irNetworkTimeout.Microseconds()))
	}
	return append(args, "-i", input, "-filter:a", fmt.Sprintf("volume=%.6f", gain), "-f", "alsa", alsaDevice)
}

func (p *irPlayer) startDirect(streamURL string, gain float64, alsaDevice, ffmpegPath string) error {
	cmd := exec.Command(ffmpegPath, irFFmpegArgs(streamURL, gain, alsaDevice)...)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	p.cmd, p.in = cmd, in
	return nil
}

// startYoutube streams YouTube / YouTube Music pages via yt-dlp stdout → ffmpeg (pipe:0) → ALSA.
// The pipe connects the two directly, so that each notices when the other ends.
func (p *irPlayer) startYoutube(pageURL string, gain float64, alsaDevice, ffmpegPath, ytDlpPath, format string) error {
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	defer pr.Close()
	defer pw.Close()

	ytCmd := exec.Command(ytDlpPath, "-f", format, "-o", "-", "--no-playlist", "--no-warnings", pageURL)
	ytCmd.Stdout = pw
	ytCmd.Stderr = os.Stderr
	ffCmd := exec.Command(ffmpegPath, irFFmpegArgs("pipe:0", gain, alsaDevice)...)
	ffCmd.Stdin = pr

	if err := ytCmd.Start(); err != nil {
		return err
	}
	if err := ffCmd.Start(); err != nil {
		_ = ytCmd.Process.Kill()
		_ = ytCmd.Wait()
		return err
	}
	p.cmd, p.ytdlpCmd = ffCmd, ytCmd
	return nil
}

type internetRadioMgr struct {
	mu             sync.Mutex
	stations       []irStation
	currentIdx     int
	intentOn       bool
	interrupted    bool
	ducking        bool
	manualPaused   bool
	gainTrim       float64
	autoResume     *time.Timer
	ff             streamingFFmpeg
	retryTimer     *time.Timer
	inhibitRetries bool
	failures       int          // in a row, each makes the wait for the next retry longer
	transmitting   *atomic.Bool // of the unit, nil before its first transmission
}

var ir internetRadioMgr

func irDefaultStations() []irStation {
	return []irStation{
		{"comedy", "https://listen.181fm.com/181-comedy_128k.mp3", 0, ""},
		{"WBEZ 91.5", "http://stream.wbez.org/wbez128.mp3", 0, ""},
		{"WGN", "http://provisioning.streamtheworld.com/pls/WGNPLUSAM.pls", 0, ""},
	}
}

func irLoadStationList() []irStation {
	var out []irStation
	for _, s := range Config().Global.StreamingRadio.Stations.Station {
		u := strings.TrimSpace(s.URL)
		if u == "" {
			continue
		}
		out = append(out, irStation{strings.TrimSpace(s.Name), u, s.Volume, strings.TrimSpace(s.Backend)})
	}
	if len(out) == 0 {
		return irDefaultStations()
	}
	return out
}

func internetRadioConfigureFromXML() {
	ir.mu.Lock()
	defer ir.mu.Unlock()
	ir.stations = irLoadStationList()
	if ir.gainTrim <= 0 {
		ir.gainTrim = 1.0
	}
	if ir.currentIdx >= len(ir.stations) {
		ir.currentIdx = 0
	}
	if !Config().Global.StreamingRadio.Enabled {
		ir.cancelTimerLocked()
		ir.cancelRetryLocked()
		ir.inhibitRetries = true
		ir.ff.close()
		ir.intentOn = false
		ir.interrupted = false
		ir.ducking = false
		ir.manualPaused = false
		ir.currentIdx = -1
	}
}

func internetRadioStationCount() int {
	ir.mu.Lock()
	defer ir.mu.Unlock()
	if !Config().Global.StreamingRadio.Enabled {
		return 0
	}
	return len(ir.stations)
}

func irAlsaDevice() string {
	s := strings.TrimSpace(Config().Global.StreamingRadio.AlsaDevice)
	if s == "" {
		return "default"
	}
	return s
}

func irFFmpegPath() string {
	s := strings.TrimSpace(Config().Global.StreamingRadio.FFmpegPath)
	if s == "" {
		return "/usr/bin/ffmpeg"
	}
	return s
}

func irYtDlpPath() string {
	s := strings.TrimSpace(Config().Global.StreamingRadio.YtDlpPath)
	if s == "" {
		return "/usr/bin/yt-dlp"
	}
	return s
}

func irYtDlpFormat() string {
	s := strings.TrimSpace(Config().Global.StreamingRadio.YtDlpFormat)
	if s == "" {
		return "bestaudio/best"
	}
	return s
}

func irURLLooksLikeYoutube(url string) bool {
	u := strings.ToLower(url)
	return strings.Contains(u, "youtube.com") || strings.Contains(u, "youtu.be")
}

// irStationUsesYtDlp selects yt-dlp→ffmpeg pipe playback for YouTube Music / YouTube URLs when enabled.
// Per-station Backend: empty or "auto" uses global YoutubeMusicPlayback + URL detection; "youtube" forces yt-dlp; "http"/"direct"/"ffmpeg" forces plain ffmpeg -i.
func irStationUsesYtDlp(st irStation) bool {
	b := strings.ToLower(strings.TrimSpace(st.backend))
	switch b {
	case "youtube", "yt-dlp", "ytdlp", "youtubemusic":
		return true
	case "http", "direct", "ffmpeg", "url":
		return false
	default:
		if !Config().Global.StreamingRadio.YoutubeMusicPlayback {
			return false
		}
		return irURLLooksLikeYoutube(st.url)
	}
}

func interruptionModeNormalized() string {
	return strings.ToLower(strings.TrimSpace(Config().Global.StreamingRadio.InterruptionMode))
}

func (ir *internetRadioMgr) cancelTimerLocked() {
	if ir.autoResume != nil {
		ir.autoResume.Stop()
		ir.autoResume = nil
	}
}

func (ir *internetRadioMgr) cancelRetryLocked() {
	if ir.retryTimer != nil {
		ir.retryTimer.Stop()
		ir.retryTimer = nil
	}
}

func (ir *internetRadioMgr) resetAutoResumeTimerLocked() {
	ir.cancelTimerLocked()
	d := time.Duration(Config().Global.StreamingRadio.AutoResumeDelay) * time.Second
	if d <= 0 {
		d = 15 * time.Second
	}
	ir.autoResume = time.AfterFunc(d, func() {
		ir.mu.Lock()
		defer ir.mu.Unlock()
		ir.tryAutoResumeLocked()
	})
}

func (ir *internetRadioMgr) tryAutoResumeLocked() {
	if !Config().Global.StreamingRadio.Enabled || !ir.intentOn || ir.manualPaused {
		return
	}
	if ir.isTransmittingLocked() { // the open microphone would pick it up
		ir.resetAutoResumeTimerLocked()
		return
	}
	if ir.interrupted {
		ir.resumePlaybackLocked()
	}
}

func (ir *internetRadioMgr) isTransmittingLocked() bool {
	return ir.transmitting != nil && ir.transmitting.Load()
}

func (ir *internetRadioMgr) computeGainLocked(duck bool) float64 {
	master := float64(Config().Global.StreamingRadio.MasterVolume) / 100.0
	if master <= 0 {
		master = 0.5
	}
	stVol := 1.0
	if ir.currentIdx >= 0 && ir.currentIdx < len(ir.stations) {
		v := ir.stations[ir.currentIdx].vol
		if v > 0 {
			stVol = float64(v) / 100.0
		}
	}
	if ir.gainTrim <= 0 {
		ir.gainTrim = 1.0
	}
	g := master * stVol * ir.gainTrim
	if duck {
		dp := float64(Config().Global.StreamingRadio.DuckVolumePercent) / 100.0
		if dp <= 0 || dp > 1 {
			dp = 0.1
		}
		g *= dp
	}
	if g > 2.0 {
		g = 2.0
	}
	if g < 0.00005 {
		g = 0.00005
	}
	return g
}

func (ir *internetRadioMgr) applyInterruptLocked() {
	mode := interruptionModeNormalized()
	switch mode {
	case "duck":
		ir.ducking = true
		ir.interrupted = true
		if ir.currentIdx < 0 || ir.currentIdx >= len(ir.stations) {
			return
		}
		g := ir.computeGainLocked(true)
		ir.inhibitRetries = true
		ir.ff.close()
		ir.inhibitRetries = false
		st := ir.stations[ir.currentIdx]
		ir.ff.start(st.url, g, irAlsaDevice(), irFFmpegPath(), irStationUsesYtDlp(st), irYtDlpPath(), irYtDlpFormat(), ir.makeExitHandler())
		internetRadioLCDStatus("[Radio: Duck]")
	default:
		ir.ducking = false
		ir.interrupted = true
		ir.inhibitRetries = true
		ir.ff.close()
		ir.inhibitRetries = false
		internetRadioLCDStatus("[Radio: Paused]")
	}
}

func (ir *internetRadioMgr) makeExitHandler() func(bool, time.Duration) {
	return func(wasPlanned bool, played time.Duration) {
		ir.mu.Lock()
		defer ir.mu.Unlock()
		if wasPlanned || ir.inhibitRetries || ir.ff.playing() { // or replaced just after it failed
			return
		}
		if played > irSteadyAfter {
			ir.failures = 0
		}
		if !ir.intentOn || ir.manualPaused || !Config().Global.StreamingRadio.Enabled {
			return
		}
		// Deliberate stop/pause interrupt: ffmpeg already torn down; do not auto-retry.
		if ir.interrupted && interruptionModeNormalized() != "duck" {
			return
		}
		ir.scheduleReconnectLocked()
	}
}

const (
	// irSteadyAfter is how long a station has to play for its next failure to count as the first.
	irSteadyAfter = time.Minute
	// irMaxRetryWait limits the wait, unless StreamRetrySecs is longer.
	irMaxRetryWait = 5 * time.Minute
)

// irRetryWait is the pause after that many failures in a row, it doubles with each.
func irRetryWait(first time.Duration, failures int) time.Duration {
	wait := first
	for i := 1; i < failures && wait < irMaxRetryWait; i++ {
		wait *= 2
	}
	return max(first, min(wait, irMaxRetryWait))
}

func (ir *internetRadioMgr) scheduleReconnectLocked() {
	ir.cancelRetryLocked()
	first := time.Duration(Config().Global.StreamingRadio.StreamRetrySecs) * time.Second
	if first <= 0 {
		first = 5 * time.Second
	}
	ir.failures++
	wait := irRetryWait(first, ir.failures)
	log.Printf("info: internet radio stream ended, reconnecting in %v\n", wait)
	ir.retryTimer = time.AfterFunc(wait, func() {
		ir.mu.Lock()
		defer ir.mu.Unlock()
		if !ir.intentOn || ir.manualPaused || !Config().Global.StreamingRadio.Enabled {
			return
		}
		// The user may have restarted playback while this retry was pending.
		if ir.interrupted || ir.ff.playing() {
			return
		}
		ir.resumePlaybackLocked()
	})
}

func (ir *internetRadioMgr) resumePlaybackLocked() {
	if ir.currentIdx < 0 || ir.currentIdx >= len(ir.stations) {
		if len(ir.stations) > 0 {
			ir.currentIdx = 0
		} else {
			return
		}
	}
	ir.interrupted = false
	ir.ducking = false
	g := ir.computeGainLocked(false)
	ir.inhibitRetries = true
	ir.ff.close()
	ir.inhibitRetries = false
	st := ir.stations[ir.currentIdx]
	ir.ff.start(st.url, g, irAlsaDevice(), irFFmpegPath(), irStationUsesYtDlp(st), irYtDlpPath(), irYtDlpFormat(), ir.makeExitHandler())
	internetRadioLCDNowPlaying(ir.stations[ir.currentIdx].name)
}

func internetRadioNotifyVoiceOrTX() {
	if !Config().Global.StreamingRadio.Enabled {
		return
	}
	ir.mu.Lock()
	defer ir.mu.Unlock()
	if len(ir.stations) == 0 {
		return
	}
	ir.manualPaused = false
	if !ir.intentOn {
		return
	}
	ir.resetAutoResumeTimerLocked()
	if ir.interrupted {
		return
	}
	ir.applyInterruptLocked()
}

// internetRadioTXStarted interrupts the radio until transmitting has become false again and
// AutoResumeDelay has passed.
func internetRadioTXStarted(transmitting *atomic.Bool) {
	ir.mu.Lock()
	ir.transmitting = transmitting
	ir.mu.Unlock()
	internetRadioNotifyVoiceOrTX()
}

// internetRadioTXEnded makes AutoResumeDelay count from the end of the transmission.
func internetRadioTXEnded() {
	ir.mu.Lock()
	defer ir.mu.Unlock()
	if ir.intentOn && ir.interrupted {
		ir.resetAutoResumeTimerLocked()
	}
}

func internetRadioQuickToggle(b *Talkkonnect) {
	if !Config().Global.StreamingRadio.Enabled {
		log.Println("warn: Internet streaming radio is disabled in config (<Radio><Enabled>)")
		return
	}
	ir.mu.Lock()
	defer ir.mu.Unlock()
	if len(ir.stations) == 0 {
		ir.stations = irLoadStationList()
	}
	if len(ir.stations) == 0 {
		log.Println("warn: No internet radio stations configured")
		return
	}

	onAir := ir.intentOn && (ir.ff.playing() || ir.interrupted)
	if onAir {
		ir.cancelTimerLocked()
		ir.cancelRetryLocked()
		ir.intentOn = false
		ir.manualPaused = false
		ir.interrupted = false
		ir.ducking = false
		ir.inhibitRetries = true
		ir.ff.close()
		ir.inhibitRetries = false
		ir.currentIdx = -1
		internetRadioLCDStatus("[Radio: Off]")
		return
	}

	ir.intentOn = true
	ir.manualPaused = false
	if ir.currentIdx < 0 {
		ir.currentIdx = 0
	}
	ir.cancelTimerLocked()
	ir.cancelRetryLocked()
	ir.failures = 0
	if ir.isTransmittingLocked() { // starts when that ends
		ir.resetAutoResumeTimerLocked()
		ir.applyInterruptLocked()
	} else {
		ir.resumePlaybackLocked()
	}
	internetRadioAnnounceIfNeeded(b, ir.stations[ir.currentIdx].name)
}

func internetRadioNextStation(b *Talkkonnect) {
	if !Config().Global.StreamingRadio.Enabled {
		return
	}
	ir.mu.Lock()
	defer ir.mu.Unlock()
	if len(ir.stations) == 0 {
		return
	}
	ir.currentIdx = (ir.currentIdx + 1) % len(ir.stations)
	name := ir.stations[ir.currentIdx].name
	ir.failures = 0
	if ir.intentOn && !ir.interrupted {
		ir.resumePlaybackLocked()
	} else if ir.intentOn && ir.interrupted {
		internetRadioLCDNowPlaying(name)
	} else {
		internetRadioLCDNowPlaying(name)
	}
	internetRadioAnnounceIfNeeded(b, name)
}

func internetRadioPrevStation(b *Talkkonnect) {
	if !Config().Global.StreamingRadio.Enabled {
		return
	}
	ir.mu.Lock()
	defer ir.mu.Unlock()
	if len(ir.stations) == 0 {
		return
	}
	ir.currentIdx--
	if ir.currentIdx < 0 {
		ir.currentIdx = len(ir.stations) - 1
	}
	name := ir.stations[ir.currentIdx].name
	ir.failures = 0
	if ir.intentOn && !ir.interrupted {
		ir.resumePlaybackLocked()
	} else {
		internetRadioLCDNowPlaying(name)
	}
	internetRadioAnnounceIfNeeded(b, name)
}

func internetRadioVolUp() {
	if !Config().Global.StreamingRadio.Enabled {
		return
	}
	ir.mu.Lock()
	defer ir.mu.Unlock()
	if ir.gainTrim <= 0 {
		ir.gainTrim = 1.0
	}
	ir.gainTrim *= 1.12
	if ir.gainTrim > 4.0 {
		ir.gainTrim = 4.0
	}
	if ir.intentOn && !ir.interrupted && ir.ff.playing() {
		ir.resumePlaybackLocked()
	}
}

func internetRadioVolDown() {
	if !Config().Global.StreamingRadio.Enabled {
		return
	}
	ir.mu.Lock()
	defer ir.mu.Unlock()
	if ir.gainTrim <= 0 {
		ir.gainTrim = 1.0
	}
	ir.gainTrim /= 1.12
	if ir.gainTrim < 0.2 {
		ir.gainTrim = 0.2
	}
	if ir.intentOn && !ir.interrupted && ir.ff.playing() {
		ir.resumePlaybackLocked()
	}
}

func internetRadioAnnounceIfNeeded(b *Talkkonnect, stationName string) {
	if b == nil || !Config().Global.StreamingRadio.AnnounceStationTTS || !Config().Global.Software.TTS.Enabled {
		return
	}
	name := strings.TrimSpace(stationName)
	if name == "" {
		return
	}
	msg := "Radio station: " + name
	go b.Speak(msg, "local", Config().Global.Software.TTS.Volumelevel, 0, 1, Config().Global.Software.TTSMessages.TTSLanguage)
}

func internetRadioLCDStatus(status string) {
	if Config().Global.Hardware.TargetBoard != "rpi" {
		return
	}
	s := strings.TrimSpace(status)
	if OLEDEnabled && s != "" {
		oledDisplay(false, 7, OLEDStartColumn, s)
	}
	if LCDEnabled && s != "" {
		showLCD("nil", "nil", "nil", s)
	}
}

func internetRadioLCDNowPlaying(name string) {
	if Config().Global.Hardware.TargetBoard != "rpi" {
		return
	}
	line := name
	if len(line) > 20 {
		line = line[:17] + "..."
	}
	if OLEDEnabled {
		oledDisplay(false, 6, OLEDStartColumn, "[FM] "+line)
	}
	if LCDEnabled {
		showLCD("nil", "nil", "nil", "[FM] "+line)
	}
}

// InternetRadioStatus is JSON-friendly internet radio state for external UI clients.
type InternetRadioStatus struct {
	Enabled      bool   `json:"enabled"`
	Playing      bool   `json:"playing"`
	Status       string `json:"status"`
	StationName  string `json:"stationName"`
	StationIndex int    `json:"stationIndex"`
	StationCount int    `json:"stationCount"`
	Volume       int    `json:"volume"`
}

func InternetRadioStatusSnapshot() InternetRadioStatus {
	ir.mu.Lock()
	defer ir.mu.Unlock()

	st := InternetRadioStatus{
		Enabled: Config().Global.StreamingRadio.Enabled,
	}
	if !st.Enabled {
		st.Status = "off"
		return st
	}

	st.StationCount = len(ir.stations)
	st.StationIndex = ir.currentIdx

	if ir.currentIdx >= 0 && ir.currentIdx < len(ir.stations) {
		st.StationName = ir.stations[ir.currentIdx].name
	}

	if ir.gainTrim <= 0 {
		ir.gainTrim = 1.0
	}
	st.Volume = int((ir.gainTrim / 4.0) * 100)
	if st.Volume > 100 {
		st.Volume = 100
	}
	if st.Volume < 0 {
		st.Volume = 0
	}

	switch {
	case !ir.intentOn:
		st.Status = "off"
	case ir.ducking:
		st.Status = "ducking"
		st.Playing = ir.ff.playing()
	case ir.interrupted || ir.manualPaused:
		st.Status = "paused"
	case ir.ff.playing():
		st.Status = "playing"
		st.Playing = true
	default:
		st.Status = "idle"
	}

	return st
}

// internetRadioReply reports the radio state reached by a radio command, so a
// remote caller (SSH console, HTTP API) sees the result of the toggle or station
// change and not just an acknowledgement that the command was accepted.
func internetRadioReply(action string) {
	st := InternetRadioStatusSnapshot()
	if !st.Enabled {
		sshRemoteReplyF("%s: internet radio is disabled in the configuration\n", action)
		return
	}
	if st.StationCount == 0 {
		sshRemoteReplyF("%s: no internet radio stations are configured\n", action)
		return
	}

	// "idle" means intent is on but ffmpeg has not reported audio yet.
	state := strings.ToUpper(st.Status)
	if st.Status == "idle" {
		state = "STARTING"
	}

	// Switching the radio off clears the current station, so there is no station
	// to name - report the state on its own.
	if st.StationIndex < 0 || st.StationIndex >= st.StationCount {
		sshRemoteReplyF("%s: %s - %d station(s) configured\n", action, state, st.StationCount)
		return
	}

	name := st.StationName
	if name == "" {
		name = "unknown station"
	}
	sshRemoteReplyF("%s: %s - station %d/%d %q at volume %d%%\n",
		action, state, st.StationIndex+1, st.StationCount, name, st.Volume)
}

// internetRadioShutdownKill stops timers and kills the internet-radio ffmpeg process. Safe to call multiple times.
func internetRadioShutdownKill() {
	ir.mu.Lock()
	defer ir.mu.Unlock()
	ir.cancelTimerLocked()
	ir.cancelRetryLocked()
	ir.inhibitRetries = true
	ir.ff.forceKill()
	ir.intentOn = false
	ir.interrupted = false
	ir.ducking = false
}
