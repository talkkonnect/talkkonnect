package talkkonnect

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// userVolumeMax is how far a user can be amplified, in percent.
const userVolumeMax = 200

// userVolumeSaveDelay collects the changes of a slider that moves into one write.
const userVolumeSaveDelay = 2 * time.Second

// userVolumes is how loud each user is played, by name and in percent. Only who is not at 100
// is in it. It is kept in a file next to the configuration.
var userVolumes struct {
	mu      sync.RWMutex
	percent map[string]int
	timer   *time.Timer // set while there is something to save
}

func userVolumesFile() string {
	return filepath.Join(filepath.Dir(strings.TrimSpace(ConfigXMLFile)), "uservolumes.json")
}

// loadUserVolumes reads what was set before the restart.
func loadUserVolumes() {
	percent := map[string]int{}
	data, err := os.ReadFile(userVolumesFile())
	if err == nil {
		err = json.Unmarshal(data, &percent)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("error: Cannot Read the User Volumes: %v\n", err)
	}
	for user, value := range percent {
		if value < 0 || value > userVolumeMax {
			delete(percent, user)
		}
	}
	userVolumes.mu.Lock()
	userVolumes.percent = percent
	userVolumes.mu.Unlock()
	if len(percent) > 0 {
		log.Printf("info: Volume of %d Users Loaded\n", len(percent))
	}
}

// saveUserVolumes writes the file if there is something to save.
func saveUserVolumes() {
	userVolumes.mu.Lock()
	defer userVolumes.mu.Unlock() // one write at a time
	if userVolumes.timer == nil {
		return
	}
	userVolumes.timer.Stop()
	userVolumes.timer = nil
	data, err := json.MarshalIndent(userVolumes.percent, "", "  ")
	if err == nil {
		partial := userVolumesFile() + ".new"
		if err = os.WriteFile(partial, append(data, '\n'), 0600); err == nil {
			err = os.Rename(partial, userVolumesFile())
		}
	}
	if err != nil {
		log.Printf("error: Cannot Save the User Volumes: %v\n", err)
	}
}

func userVolume(user string) int {
	userVolumes.mu.RLock()
	defer userVolumes.mu.RUnlock()
	if percent, ok := userVolumes.percent[user]; ok {
		return percent
	}
	return 100
}

func setUserVolume(user string, percent int) {
	userVolumes.mu.Lock()
	defer userVolumes.mu.Unlock()
	if userVolumes.percent == nil {
		userVolumes.percent = map[string]int{}
	}
	if percent == 100 {
		delete(userVolumes.percent, user)
	} else {
		userVolumes.percent[user] = percent
	}
	if userVolumes.timer == nil {
		userVolumes.timer = time.AfterFunc(userVolumeSaveDelay, saveUserVolumes)
	}
}

// userGain makes the steps of the volume sound even: 50 is 12 dB less and 200 is 12 dB more.
func userGain(user string) float64 {
	return math.Pow(float64(userVolume(user))/100, 2)
}

// scalePCM changes the level of little-endian PCM from one gain to another over the frame, so
// that a slider that moves does not click. OpenAL itself cannot amplify.
func scalePCM(raw []byte, from, to float64) {
	if from == 1 && to == 1 {
		return
	}
	n := len(raw) / 2
	for i := 0; i < n; i++ {
		gain := from + (to-from)*float64(i+1)/float64(n)
		v := float64(int16(binary.LittleEndian.Uint16(raw[i*2:]))) * gain
		binary.LittleEndian.PutUint16(raw[i*2:], uint16(int16(math.Max(-32768, math.Min(32767, math.Round(v))))))
	}
}

// cmdSetUserVolume sets how loud one user is played here. Nobody else hears a difference.
func (b *Talkkonnect) cmdSetUserVolume(user string, percent int) error {
	user = strings.TrimSpace(user)
	if percent < 0 || percent > userVolumeMax {
		return commandFailed("Volume %d%% is out of range, expected 0 to %d.", percent, userVolumeMax)
	}
	if userVolume(user) == 100 && percent != 100 { // somebody new, so not a typing mistake
		if !IsConnected.Load() || b.Client.Load() == nil {
			return commandFailed("Not connected to Mumble; cannot look up %s.", user)
		}
		if findMumbleUser(b.Client.Load(), user) == nil {
			return commandFailed("User %s is not online; volume unchanged.", user)
		}
	}
	setUserVolume(user, percent)
	log.Printf("info: Volume of %s Now At %d%%\n", user, percent)
	sshRemoteReplyF("Volume of %s now at %d%%\n", user, percent)
	return nil
}
