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
	"math"
	"os"
	"os/exec"
	"slices"
	"strconv"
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
	stalled  *time.Timer  // ends the player when it has played nothing new for too long
	heard    atomic.Int64 // when the first sound was played in Unix nanoseconds, 0 before that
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

// How long a player may take to its first sound, and then between sounds. These also cover
// what irNetworkTimeout does not: rtsp, and yt-dlp, which can take long to start on a small
// board. Longer than irNetworkTimeout, because ffmpeg gives the reason.
var (
	irFirstSoundTimeout        = 30 * time.Second
	irFirstSoundTimeoutYoutube = time.Minute
	irStallTimeout             = 20 * time.Second
)

// playing reports if there is a player, which may still be connecting.
func (f *streamingFFmpeg) playing() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current != nil
}

// audible reports if the player has started to play sound.
func (f *streamingFFmpeg) audible() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current != nil && f.current.heard.Load() != 0
}

// waitReleased returns when the players that were stopped have released the sound device.
func (f *streamingFFmpeg) waitReleased() {
	f.mu.Lock()
	last := f.last
	f.mu.Unlock()
	if last == nil {
		return
	}
	select {
	case <-last:
	case <-time.After(2 * irQuitTimeout):
	}
}

// irProgress reads what ffmpeg -progress writes, and calls advanced each time more has been
// played. While a station stalls ffmpeg repeats the same time.
type irProgress struct {
	line     []byte
	played   int64
	advanced func()
}

func (w *irProgress) Write(data []byte) (int, error) {
	for _, c := range data {
		if c != '\n' {
			if len(w.line) < 100 {
				w.line = append(w.line, c)
			}
			continue
		}
		name, value, _ := strings.Cut(strings.TrimSpace(string(w.line)), "=")
		w.line = w.line[:0]
		if name != "out_time_us" && name != "out_time_ms" { // older versions only have the second, also in microseconds
			continue
		}
		if played, err := strconv.ParseInt(value, 10, 64); err == nil && played > w.played {
			w.played = played
			w.advanced()
		}
	}
	return len(data), nil
}

// watch makes p notice its first sound, and ends it when there is none for too long.
func (f *streamingFFmpeg) watch(p *irPlayer, firstSound time.Duration) *irProgress {
	p.stalled = time.AfterFunc(firstSound, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.current == p && p.cmd != nil {
			log.Println("warn: internet radio station sends no sound")
			_ = p.cmd.Process.Kill()
		}
	})
	return &irProgress{advanced: func() {
		p.heard.CompareAndSwap(0, time.Now().UnixNano())
		p.stalled.Reset(irStallTimeout)
	}}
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
// learns if the end was planned, and how long there was sound.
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
		f.mu.Lock()
		if f.current == p { // not stopped or replaced while waiting
			if useYtDlp {
				err = p.startYoutube(streamURL, gain, alsaDevice, ffmpegPath, ytDlpPath, ytFormat, f.watch(p, irFirstSoundTimeoutYoutube))
			} else {
				err = p.startDirect(streamURL, gain, alsaDevice, ffmpegPath, f.watch(p, irFirstSoundTimeout))
			}
		}
		f.mu.Unlock()
		if p.cmd != nil {
			err = p.wait()
		}
		if p.stalled != nil {
			p.stalled.Stop()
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
		var played time.Duration
		if heard := p.heard.Load(); heard != 0 {
			played = time.Since(time.Unix(0, heard))
		}
		onExit(wasPlanned, played)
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
	args := []string{"-hide_banner", "-loglevel", "error", "-nostats", "-progress", "pipe:1"}
	if u := strings.ToLower(input); strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		args = append(args, "-rw_timeout", fmt.Sprint(irNetworkTimeout.Microseconds()))
	}
	return append(args, "-i", input, "-filter:a", fmt.Sprintf("volume=%.6f", gain), "-f", "alsa", alsaDevice)
}

func (p *irPlayer) startDirect(streamURL string, gain float64, alsaDevice, ffmpegPath string, progress io.Writer) error {
	cmd := exec.Command(ffmpegPath, irFFmpegArgs(streamURL, gain, alsaDevice)...)
	cmd.Stdout, cmd.WaitDelay = progress, time.Second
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
func (p *irPlayer) startYoutube(pageURL string, gain float64, alsaDevice, ffmpegPath, ytDlpPath, format string, progress io.Writer) error {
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
	ffCmd.Stdout, ffCmd.WaitDelay = progress, time.Second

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
	playback       irPlayback   // what the player was last started with
	announcements  int          // playing on the local speaker
	resumeAfter    bool         // the last of them, because nothing else interrupted the radio
}

// irPlayback is everything the player is started with.
type irPlayback struct {
	url                 string
	gain                float64
	alsaDevice          string
	ffmpegPath          string
	useYtDlp            bool
	ytDlpPath, ytFormat string
}

func (ir *internetRadioMgr) playbackLocked() irPlayback {
	st := ir.stations[ir.currentIdx]
	return irPlayback{st.url, ir.computeGainLocked(ir.ducking), irAlsaDevice(), irFFmpegPath(), irStationUsesYtDlp(st), irYtDlpPath(), irYtDlpFormat()}
}

// startPlayerLocked replaces the player by one for the current station.
func (ir *internetRadioMgr) startPlayerLocked() {
	p := ir.playbackLocked()
	ir.playback = p
	ir.ff.start(p.url, p.gain, p.alsaDevice, p.ffmpegPath, p.useYtDlp, p.ytDlpPath, p.ytFormat, ir.makeExitHandler())
}

var ir internetRadioMgr

func irDefaultStations() []irStation {
	return []irStation{
		{"comedy", "https://listen.181fm.com/181-comedy_128k.mp3", 0, ""},
		{"WBEZ 91.5", "http://stream.wbez.org/wbez128.mp3", 0, ""},
		{"NPR News", "https://npr-ice.streamguys1.com/live.mp3", 0, ""},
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

// irFindStation returns where the station selected before a reload is now. It may have been
// moved, renamed or given another address. Without it the first station is selected.
func irFindStation(stations []irStation, selected irStation, idx int) int {
	for _, same := range []func(irStation) bool{
		func(st irStation) bool { return st.name == selected.name && st.url == selected.url },
		func(st irStation) bool { return st.name == selected.name && st.name != "" },
		func(st irStation) bool { return st.url == selected.url },
	} {
		if idx < len(stations) && same(stations[idx]) { // there may be several
			return idx
		}
		if found := slices.IndexFunc(stations, same); found >= 0 {
			return found
		}
	}
	return 0
}

func internetRadioConfigureFromXML() {
	ir.mu.Lock()
	defer ir.mu.Unlock()
	var selected irStation
	if ir.currentIdx < len(ir.stations) {
		selected = ir.stations[ir.currentIdx]
	}
	ir.stations = irLoadStationList()
	ir.currentIdx = irFindStation(ir.stations, selected, ir.currentIdx)
	if !Config().Global.StreamingRadio.Enabled {
		ir.cancelTimerLocked()
		ir.cancelRetryLocked()
		ir.inhibitRetries = true
		ir.ff.close()
		ir.intentOn = false
		ir.interrupted = false
		ir.resumeAfter = false
		ir.ducking = false
		ir.manualPaused = false
		return
	}
	if !ir.intentOn || ir.interrupted && !ir.ducking { // off, or paused and resumes with the new settings
		return
	}
	if ir.playbackLocked() != ir.playback {
		log.Println("info: internet radio restarts with the new settings")
		ir.cancelRetryLocked()
		ir.failures = 0
		ir.startPlayerLocked()
	}
	if name := ir.stations[ir.currentIdx].name; !ir.ducking && name != selected.name {
		internetRadioLCDNowPlaying(name)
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
	if ir.interrupted && ir.announcements > 0 {
		ir.resumeAfter = true
	} else if ir.interrupted {
		ir.resumePlaybackLocked()
	}
}

func (ir *internetRadioMgr) isTransmittingLocked() bool {
	return ir.transmitting != nil && ir.transmitting.Load()
}

const (
	irVolumeStep = 1.12
	irMinTrim    = 0.2
	irMaxTrim    = 4.0
	irMaxGain    = 2.0 // more than 1 amplifies
)

func irMasterGain() float64 {
	if master := Config().Global.StreamingRadio.MasterVolume; master > 0 {
		return float64(master) / 100
	}
	return 0.5
}

// trimLocked is what volume up and down have changed MasterVolume by. It ends where the
// gain does, so that every step can be heard.
func (ir *internetRadioMgr) trimLocked() float64 {
	if ir.gainTrim <= 0 {
		ir.gainTrim = 1.0
	}
	ir.gainTrim = max(irMinTrim, min(ir.gainTrim, irMaxTrim, irMaxGain/irMasterGain()))
	return ir.gainTrim
}

// volumeLocked is the volume in percent, MasterVolume until it is changed. More than 100 amplifies.
func (ir *internetRadioMgr) volumeLocked() int {
	return int(math.Round(irMasterGain() * ir.trimLocked() * 100))
}

func (ir *internetRadioMgr) computeGainLocked(duck bool) float64 {
	stVol := 1.0
	if ir.currentIdx >= 0 && ir.currentIdx < len(ir.stations) {
		v := ir.stations[ir.currentIdx].vol
		if v > 0 {
			stVol = float64(v) / 100.0
		}
	}
	g := irMasterGain() * stVol * ir.trimLocked()
	if duck {
		dp := float64(Config().Global.StreamingRadio.DuckVolumePercent) / 100.0
		if dp <= 0 || dp > 1 {
			dp = 0.1
		}
		g *= dp
	}
	return max(0.00005, min(g, irMaxGain))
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
		ir.inhibitRetries = true
		ir.ff.close()
		ir.inhibitRetries = false
		ir.startPlayerLocked()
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
	ir.resumeAfter = false
	ir.ducking = false
	ir.inhibitRetries = true
	ir.ff.close()
	ir.inhibitRetries = false
	ir.startPlayerLocked()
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
	ir.resumeAfter = false // but AutoResumeDelay after the voice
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

// internetRadioAnnouncement interrupts the radio for an announcement on the local speaker, and
// returns when the speaker is free. The radio resumes when ended is called, unless somebody
// has spoken: then it waits for AutoResumeDelay as usual.
func internetRadioAnnouncement() (ended func()) {
	ir.mu.Lock()
	ir.announcements++
	if ir.intentOn && !ir.interrupted && Config().Global.StreamingRadio.Enabled {
		ir.resumeAfter = true
		ir.applyInterruptLocked()
	}
	silent := ir.intentOn && !ir.ducking
	ir.mu.Unlock()
	if silent {
		ir.ff.waitReleased()
	}

	return sync.OnceFunc(func() {
		ir.mu.Lock()
		defer ir.mu.Unlock()
		ir.announcements--
		if ir.announcements == 0 && ir.resumeAfter && ir.intentOn && ir.interrupted {
			ir.resumePlaybackLocked()
		}
	})
}

// internetRadioInMicrophone reports if a microphone near the speaker may hear the radio, or an
// announcement that interrupts it. A player that seems to connect may already be heard.
func internetRadioInMicrophone() bool {
	ir.mu.Lock()
	defer ir.mu.Unlock()
	return ir.ff.playing() || ir.intentOn && ir.announcements > 0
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

	if ir.intentOn { // also while it waits to try a failing station again
		ir.cancelTimerLocked()
		ir.cancelRetryLocked()
		ir.intentOn = false
		ir.manualPaused = false
		ir.interrupted = false
		ir.resumeAfter = false
		ir.ducking = false
		ir.inhibitRetries = true
		ir.ff.close()
		ir.inhibitRetries = false
		internetRadioLCDStatus("[Radio: Off]")
		return
	}

	ir.switchOnLocked(b)
}

func (ir *internetRadioMgr) switchOnLocked(b *Talkkonnect) {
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
	} else if ir.announcements > 0 {
		ir.resumeAfter = true
		ir.applyInterruptLocked()
	} else {
		ir.resumePlaybackLocked()
	}
	internetRadioAnnounceIfNeeded(b, ir.stations[ir.currentIdx].name)
}

func internetRadioNextStation(b *Talkkonnect) { internetRadioStep(b, 1) }

func internetRadioPrevStation(b *Talkkonnect) { internetRadioStep(b, -1) }

func internetRadioStep(b *Talkkonnect, step int) {
	if !Config().Global.StreamingRadio.Enabled {
		return
	}
	ir.mu.Lock()
	defer ir.mu.Unlock()
	if len(ir.stations) == 0 {
		return
	}
	ir.selectLocked(b, (ir.currentIdx+step+len(ir.stations))%len(ir.stations))
}

// selectLocked changes the station. When the radio is off or interrupted it plays later.
func (ir *internetRadioMgr) selectLocked(b *Talkkonnect, idx int) {
	ir.currentIdx = idx
	name := ir.stations[idx].name
	ir.failures = 0
	if ir.intentOn && !ir.interrupted {
		ir.resumePlaybackLocked()
	} else {
		internetRadioLCDNowPlaying(name)
	}
	internetRadioAnnounceIfNeeded(b, name)
}

// internetRadioPlayStation plays the station with this number or name, and switches the radio on for it.
func internetRadioPlayStation(b *Talkkonnect, wanted string) error {
	ir.mu.Lock()
	defer ir.mu.Unlock()
	idx, err := irMatchStation(ir.stations, wanted)
	if err != nil {
		return err
	}
	if !ir.intentOn {
		ir.currentIdx = idx
		ir.switchOnLocked(b) // announces the station too
	} else if idx != ir.currentIdx || !ir.interrupted && !ir.ff.playing() {
		ir.selectLocked(b, idx)
	}
	return nil
}

func internetRadioVolUp() {
	internetRadioChangeVolume(irVolumeStep)
}

func internetRadioVolDown() {
	internetRadioChangeVolume(1 / irVolumeStep)
}

func internetRadioChangeVolume(factor float64) {
	if !Config().Global.StreamingRadio.Enabled {
		return
	}
	ir.mu.Lock()
	defer ir.mu.Unlock()
	ir.setTrimLocked(ir.trimLocked() * factor)
}

// irVolumeRange is what the volume can be set to in percent, with this MasterVolume.
func irVolumeRange() (lowest, highest int) {
	master := irMasterGain() * 100
	return int(math.Ceil(master*irMinTrim - 1e-9)), int(math.Floor(min(master*irMaxTrim, irMaxGain*100) + 1e-9))
}

func internetRadioSetVolume(percent int) error {
	ir.mu.Lock()
	defer ir.mu.Unlock()
	if lowest, highest := irVolumeRange(); percent < lowest || percent > highest {
		return fmt.Errorf("the volume can be %d to %d with this <MasterVolume>", lowest, highest)
	}
	if percent != ir.volumeLocked() {
		ir.setTrimLocked(float64(percent) / 100 / irMasterGain())
	}
	return nil
}

func (ir *internetRadioMgr) setTrimLocked(trim float64) {
	before := ir.trimLocked()
	ir.gainTrim = trim
	if ir.trimLocked() == before {
		return // at the limit, do not interrupt the station for nothing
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

// irShortName shortens a station name for the screens, by letters and not by bytes.
func irShortName(name string) string {
	if letters := []rune(name); len(letters) > 20 {
		return string(letters[:17]) + "..."
	}
	return name
}

func internetRadioLCDNowPlaying(name string) {
	if Config().Global.Hardware.TargetBoard != "rpi" {
		return
	}
	line := irShortName(name)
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
	VolumeMin    int    `json:"volumeMin"` // what setradiovolume takes
	VolumeMax    int    `json:"volumeMax"`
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

	st.Volume = ir.volumeLocked()
	st.VolumeMin, st.VolumeMax = irVolumeRange()

	switch {
	case !ir.intentOn:
		st.Status = "off"
	case ir.ducking:
		st.Status = "ducking"
		st.Playing = ir.ff.audible()
	case ir.interrupted || ir.manualPaused:
		st.Status = "paused"
	case ir.ff.audible():
		st.Status = "playing"
		st.Playing = true
	default: // connecting, or waiting to try again
		st.Status = "idle"
	}

	return st
}

// internetRadioReply reports the radio state reached by a radio command, so a
// remote caller (SSH console, HTTP API) sees the result of the toggle or station
// change and not just an acknowledgement that the command was accepted.
func internetRadioReply(action string) error {
	state := internetRadioState(action)
	if st := InternetRadioStatusSnapshot(); !st.Enabled || st.StationCount == 0 {
		return commandFailed("%s", strings.TrimSpace(state))
	}
	sshRemoteReplyF("%s", state)
	return nil
}

func internetRadioState(action string) string {
	st := InternetRadioStatusSnapshot()
	if !st.Enabled {
		return fmt.Sprintf("%s: internet radio is disabled in the configuration\n", action)
	}
	if st.StationCount == 0 {
		return fmt.Sprintf("%s: no internet radio stations are configured\n", action)
	}

	// "idle" means intent is on but ffmpeg has not reported audio yet.
	state := strings.ToUpper(st.Status)
	if st.Status == "idle" {
		state = "STARTING"
	}

	if st.StationIndex < 0 || st.StationIndex >= st.StationCount {
		return fmt.Sprintf("%s: %s - %d station(s) configured\n", action, state, st.StationCount)
	}

	name := st.StationName
	if name == "" {
		name = "unknown station"
	}
	return fmt.Sprintf("%s: %s - station %d/%d %q at volume %d%%\n",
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
