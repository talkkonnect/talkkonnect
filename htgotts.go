/*
MIT License

Copyright (c) 2017 Tibor Hegedüs

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

Modified for talkkonnect by Suvir Kumar <suvir@talkkonnect.com>
*/

package talkkonnect

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// maxTTSDelaySecs is the longest <predelay> and <postdelay> in <ttsmessages>. Sample configs
// used to have 500 there, from when the delays did nothing.
const maxTTSDelaySecs = 60

var (
	ttsURL    = "http://translate.google.com/translate_tts"
	ttsClient = http.Client{Timeout: 30 * time.Second}

	// ttsMessageMu makes text messages wait for each other instead of being spoken at once.
	ttsMessageMu sync.Mutex
)

// ttsDelay is how long to wait for a <predelay> or <postdelay>, which holds a number of seconds.
func ttsDelay(seconds time.Duration, enabled bool) time.Duration {
	if !enabled || seconds < 0 || seconds > maxTTSDelaySecs {
		return 0
	}
	return seconds * time.Second
}

// downloadSpeech makes sure fileName has the spoken text. A file that is not an MP3, such as an
// error page saved by an earlier version, is downloaded again.
func downloadSpeech(fileName string, text string, language string) error {
	if saved, err := os.ReadFile(fileName); err == nil && isMP3(saved) {
		log.Printf("debug: TTS Module Used Existing File %v From TTS Message=%v\n", fileName, text)
		return nil
	}

	response, err := ttsClient.Get(fmt.Sprintf("%s?ie=UTF-8&total=1&idx=0&textlen=32&client=tw-ob&q=%s&tl=%s", ttsURL, url.QueryEscape(text), url.QueryEscape(language)))
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("the server answered %v", response.Status)
	}
	speech, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}
	if !isMP3(speech) {
		return fmt.Errorf("the server did not send an MP3 but %q", response.Header.Get("Content-Type"))
	}

	// Renamed when complete, so a full disk does not leave half a file to be reused.
	partial := fileName + ".part"
	if err := os.WriteFile(partial, speech, 0600); err != nil {
		os.Remove(partial)
		return err
	}
	if err := os.Rename(partial, fileName); err != nil {
		return err
	}
	log.Printf("debug: TTS Module Created File %v From TTS Message=%v\n", fileName, text)
	return nil
}

func isMP3(data []byte) bool {
	return bytes.HasPrefix(data, []byte("ID3")) || len(data) > 1 && data[0] == 0xFF && data[1]&0xE0 == 0xE0
}

func (b *Talkkonnect) Speak(text string, destination string, playBackVolume int, duration float32, loop int, language string) {
	generatedHashName := generateHashName(text + "\x00" + language)
	fileNameWithPath := Config().Global.Software.TTSMessages.TTSSoundDirectory + "/" + generatedHashName + ".mp3"

	createFolderIfNotExists(Config().Global.Software.TTSMessages.TTSSoundDirectory)
	if err := downloadSpeech(fileNameWithPath, text, language); err != nil {
		log.Println("error: TTS Module Cannot Get the Speech: ", err)
		return
	}

	log.Printf("info: %v, destination=%v playBackVolume=%v duration=%v loop=%v language=%v\n", text, destination, playBackVolume, duration, loop, language)

	if destination == "local" {
		log.Println("debug: Playing TTS Media Locally")
		localMediaPlayer(fileNameWithPath, playBackVolume, true, duration, loop)
	}

	if destination == "intostream" {
		log.Println("debug: Playing TTS Media Into Stream")
		b.BackLightTimer()

		if txLockedAgainst("Speech") {
			return
		}
		if b.IsTransmitting.Load() {
			log.Println("alert: talkkonnect was already transmitting will now stop transmitting and start the stream")
			b.TransmitStop(false)
		}

		IsPlayStream.Store(true)
		NowStreaming.Store(true)

		log.Println("info: Playing Recieved Text Message Into Stream as ", fileNameWithPath)
		if Config().Global.Software.TTSMessages.TTSTone.ToneEnabled && FileExists(Config().Global.Software.TTSMessages.TTSTone.ToneFile) {
			b.playIntoStream(Config().Global.Software.TTSMessages.TTSTone.ToneFile, float32(Config().Global.Software.TTSMessages.TTSTone.ToneVolume))
		}
		b.playIntoStream(fileNameWithPath, Config().Global.Software.TTSMessages.PlayVolumeIntoStream)
		IsPlayStream.Store(false)
		NowStreaming.Store(false)
	}

}

func (b *Talkkonnect) TTSPlayerMessage(ttsMessage string, ttsLocalPlay bool, ttsPlayIntoStream bool, language string) {
	if strings.TrimSpace(ttsMessage) == "" {
		return
	}
	if language == "" {
		language = Config().Global.Software.TTSMessages.TTSLanguage
		if language == "" {
			language = "en"
		}
	}

	if ttsLocalPlay {
		if Config().Global.Software.TTSMessages.GPIO.Enabled {
			GPIOOutPin(Config().Global.Software.TTSMessages.GPIO.Name, "on")
		}
		time.Sleep(ttsDelay(Config().Global.Software.TTSMessages.PreDelay.Value, Config().Global.Software.TTSMessages.PreDelay.Enabled))
		b.Speak(ttsMessage, "local", Config().Global.Software.TTS.Volumelevel, 0, 1, language)
		time.Sleep(ttsDelay(Config().Global.Software.TTSMessages.PostDelay.Value, Config().Global.Software.TTSMessages.PostDelay.Enabled))
		if Config().Global.Software.TTSMessages.GPIO.Enabled {
			GPIOOutPin(Config().Global.Software.TTSMessages.GPIO.Name, "off")
		}
	}

	if ttsPlayIntoStream {
		b.Speak(ttsMessage, "intostream", Config().Global.Software.TTSMessages.SpeakVolumeIntoStream, 0, 1, language)
	}
}

func (b *Talkkonnect) TTSPlayerAPI(ttsMessage string, ttsLocalPlay bool, ttsPlayIntoStream bool, gpioEnabled bool, gpioName string, preDelay time.Duration, postDelay time.Duration, TTSLanguage string) {

	if ttsLocalPlay {
		if gpioEnabled {
			GPIOOutPin(gpioName, "on")
		}
		if preDelay > 0 {
			time.Sleep(preDelay)
		}
		b.Speak(ttsMessage, "local", Config().Global.Software.TTSMessages.SpeakVolumeIntoStream, 0, 1, TTSLanguage)
		if postDelay > 0 {
			time.Sleep(postDelay)
		}
		if gpioEnabled {
			GPIOOutPin(gpioName, "off")
		}
	}

	if ttsPlayIntoStream {
		b.Speak(ttsMessage, "intostream", Config().Global.Software.TTSMessages.SpeakVolumeIntoStream, 0, 1, TTSLanguage)
	}
}

func TTSEvent(name string) {
	if !Config().Global.Software.TTS.Enabled {
		return
	}

	for _, tts := range Config().Global.Software.TTS.Sound {

		if tts.Action == name {
			if tts.Enabled {
				localMediaPlayer(tts.File, Config().Global.Software.TTS.Volumelevel, tts.Blocking, 0, 1)
				return
			}
		}
	}
}
