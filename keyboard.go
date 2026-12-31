/*
 * Shared keyboard command handling for USB and TTY evdev input devices.
 */

package talkkonnect

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"

	evdev "github.com/gvalkov/golang-evdev"
)

const (
	keyboardRetryInterval = 2 * time.Second
	keyboardQueueLength   = 16
	evdevSynDropped       = 3 // SYN_DROPPED: the kernel lost events, a release may be among them
)

// keyboardDevice is the part of evdev.InputDevice that the listener needs.
type keyboardDevice interface {
	Read() ([]evdev.InputEvent, error)
	Grab() error
	Close() error
}

type evdevDevice struct{ *evdev.InputDevice }

func (d evdevDevice) Close() error { return d.File.Close() }

func openEvdevDevice(path string) (keyboardDevice, error) {
	device, err := evdev.Open(path)
	if err != nil {
		return nil, err
	}
	return evdevDevice{device}, nil
}

// heldKey is a key that is down, with the command it had when it was pressed: a config reload
// must not take away the release of a PTT key.
type heldKey struct {
	kb       KBStruct
	mapped   bool
	repeated bool // it has acted while it was held, so its release does nothing
}

type keyboardCommand struct {
	kb     KBStruct
	repeat bool
}

// keyboardListener reads one input device. PTT keys act at once in the reading goroutine. All
// other commands are queued in order, so that a slow one does not hold up the release of PTT.
type keyboardListener struct {
	b             *Talkkonnect
	path          string
	label         string
	lookup        func(scanID rune) (KBStruct, bool)
	numlockScanID rune
	grab          bool // keep the keys from the console and the desktop
	open          func(path string) (keyboardDevice, error)
	retryInterval time.Duration
	execute       func(command keyboardCommand)

	held  map[uint16]*heldKey
	queue chan keyboardCommand
}

func (b *Talkkonnect) newKeyboardListener(devicePath string, deviceLabel string, lookup func(scanID rune) (KBStruct, bool), numlockScanID rune) *keyboardListener {
	return &keyboardListener{
		b:             b,
		path:          devicePath,
		label:         deviceLabel,
		lookup:        lookup,
		numlockScanID: numlockScanID,
		open:          openEvdevDevice,
		retryInterval: keyboardRetryInterval,
		execute: func(command keyboardCommand) {
			if command.repeat {
				b.executeKeyboardRepeatCommand(command.kb)
			} else {
				b.executeKeyboardCommand(command.kb)
			}
		},
		held:  make(map[uint16]*heldKey),
		queue: make(chan keyboardCommand, keyboardQueueLength),
	}
}

func (b *Talkkonnect) evdevKeyboardListener(devicePath string, deviceLabel string, lookup func(scanID rune) (KBStruct, bool), numlockScanID rune, grab bool) {
	ctx := b.MasterCtx
	if ctx == nil {
		ctx = context.Background()
	}
	l := b.newKeyboardListener(devicePath, deviceLabel, lookup, numlockScanID)
	l.grab = grab
	l.run(ctx)
}

// run listens until ctx ends. A device that is missing or unplugged is opened again when it is back.
func (l *keyboardListener) run(ctx context.Context) {
	go l.runCommands(ctx)

	missing := false // reported once, not at every try
	for ctx.Err() == nil {
		device, err := l.open(l.path)
		if err != nil {
			if !missing {
				log.Printf("error: Unable to open %s input device %s: %v Waiting for it to appear\n", l.label, l.path, err)
			}
			missing = true
		} else {
			missing = false
			log.Printf("info: %s listener started on %s\n", l.label, l.path)
			if l.grab {
				if err := device.Grab(); err != nil {
					log.Printf("warn: Unable to grab %s %s, its keys also reach other programs: %v\n", l.label, l.path, err)
				}
			}
			err = l.read(device)
			l.releaseAll()
			device.Close()
			log.Printf("error: Unable to read event from %s %s: %v Waiting for it to come back\n", l.label, l.path, err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(l.retryInterval):
		}
	}
}

func (l *keyboardListener) read(device keyboardDevice) error {
	for {
		events, err := device.Read()
		if err != nil {
			return err
		}
		for i := range events {
			l.handleEvent(&events[i])
		}
	}
}

func (l *keyboardListener) runCommands(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case command := <-l.queue:
			l.execute(command)
		}
	}
}

func (l *keyboardListener) handleEvent(ev *evdev.InputEvent) {
	if ev.Type == evdev.EV_SYN && ev.Code == evdevSynDropped {
		log.Printf("warn: %s %s lost key events\n", l.label, l.path)
		l.releaseAll()
		return
	}
	if ev.Type != evdev.EV_KEY {
		return
	}
	switch evdev.KeyEventState(ev.Value) {
	case evdev.KeyDown:
		l.keyDown(ev.Code)
	case evdev.KeyHold:
		l.keyHold(ev.Code)
	case evdev.KeyUp:
		l.keyUp(ev.Code)
	}
}

func isPTTCommand(kb KBStruct) bool {
	return strings.EqualFold(kb.Command, "pttkey") || strings.EqualFold(kb.Command, "soundinterfacepttkey")
}

// repeatsWhileHeld is for the commands of executeKeyboardRepeatCommand. The others act once, on release.
func repeatsWhileHeld(kb KBStruct) bool {
	switch strings.ToLower(kb.Command) {
	case "channelup", "channeldown", "volumeup", "volumedown", "volumetxup", "volumetxdown", "radiovolup", "radiovoldown":
		return true
	}
	return false
}

func (l *keyboardListener) keyDown(code uint16) *heldKey {
	kb, mapped := l.lookup(rune(code))
	key := &heldKey{kb: kb, mapped: mapped}
	l.held[code] = key
	if !mapped {
		if rune(code) != l.numlockScanID {
			log.Printf("error: %s key not mapped scanid %v\n", l.label, code)
		}
		return key
	}
	if isPTTCommand(kb) {
		pttKeyTimedOut.Store(false)
		l.b.TransmitStart()
	}
	return key
}

func (l *keyboardListener) keyHold(code uint16) {
	key, found := l.held[code]
	if !found { // it was down before the device was opened, or its press was lost
		key = l.keyDown(code)
	}
	if !key.mapped {
		return
	}
	if isPTTCommand(key.kb) {
		l.b.executeKeyboardRepeatCommand(key.kb) // pttkey asks again, after txlockout for one
		return
	}
	if repeatsWhileHeld(key.kb) && len(l.queue) == 0 { // repeats that pile up would go on after the release
		key.repeated = true
		l.enqueue(keyboardCommand{key.kb, true})
	}
}

func (l *keyboardListener) keyUp(code uint16) {
	key, found := l.held[code]
	if !found {
		return
	}
	delete(l.held, code)
	if !key.mapped {
		return
	}
	if isPTTCommand(key.kb) {
		l.b.pttKeyReleased()
		return
	}
	if !key.repeated {
		l.enqueue(keyboardCommand{key.kb, false})
	}
}

// releaseAll forgets the keys that are down, as their release will not come, and ends PTT.
func (l *keyboardListener) releaseAll() {
	ptt := false
	for _, key := range l.held {
		ptt = ptt || key.mapped && isPTTCommand(key.kb)
	}
	clear(l.held)
	if ptt {
		l.b.pttKeyReleased()
	}
}

func (l *keyboardListener) enqueue(command keyboardCommand) {
	select {
	case l.queue <- command:
	default:
		log.Printf("warn: %s is busy, ignoring %s\n", l.label, command.kb.Command)
	}
}

func (b *Talkkonnect) pttKeyReleased() {
	pttKeyTimedOut.Store(false)
	if b.IsTransmitting.Load() {
		b.TransmitStop(false)
	}
}

func (b *Talkkonnect) executeKeyboardRepeatCommand(kb KBStruct) {
	switch strings.ToLower(kb.Command) {
	case "channelup":
		playIOMedia("usbchannelup")
		b.cmdChannelUp()
	case "channeldown":
		playIOMedia("usbchanneldown")
		b.cmdChannelDown()
	case "volumeup":
		playIOMedia("usbvolup")
		b.cmdVolumeRXUp()
	case "volumedown":
		playIOMedia("usbvoldown")
		b.cmdVolumeRXDown()
	case "volumetxup":
		playIOMedia("usbvolup")
		b.cmdVolumeTXUp()
	case "volumetxdown":
		playIOMedia("usbvoldown")
		b.cmdVolumeTXDown()
	case "radiovolup":
		b.cmdInternetRadioVolUp()
	case "radiovoldown":
		b.cmdInternetRadioVolDown()
	case "pttkey":
		if !b.IsTransmitting.Load() && !pttKeyTimedOut.Load() {
			b.TransmitStart()
		}
	}
}

func (b *Talkkonnect) executeKeyboardCommand(kb KBStruct) {
	switch strings.ToLower(kb.Command) {
	case "channelup":
		playIOMedia("usbchannelup")
		b.cmdChannelUp()
	case "channeldown":
		playIOMedia("usbchanneldown")
		b.cmdChannelDown()
	case "serverup":
		playIOMedia("usbserverup")
		b.cmdConnNextServer()
	case "serverdown":
		playIOMedia("usbpreviousserver")
		b.cmdConnPreviousServer()
	case "mute":
		playIOMedia("usbmute")
		b.cmdMuteUnmute("mute")
	case "unmute":
		b.cmdMuteUnmute("unmute")
		playIOMedia("usbunmute")
	case "mute-toggle":
		playIOMedia("usbmutetoggle")
		b.cmdMuteUnmute("toggle")
		playIOMedia("usbmutetoggle")
	case "stream-toggle":
		playIOMedia("usbstreamtoggle")
		b.cmdPlayback()
	case "currentrxvolume":
		playIOMedia("usbcurrentrxvol")
		b.cmdCurrentRXVolume()
	case "volumerxup", "volumeup", "volup":
		playIOMedia("usbvolup")
		b.cmdVolumeRXUp()
	case "volumerxdown", "volumedown", "voldown":
		playIOMedia("usbvoldown")
		b.cmdVolumeRXDown()
	case "currenttxvolume":
		playIOMedia("usbcurrenttxvol")
		b.cmdCurrentTXVolume()
	case "volumetxup":
		playIOMedia("usbvolup")
		b.cmdVolumeTXUp()
	case "volumetxdown":
		playIOMedia("usbvoldown")
		b.cmdVolumeTXDown()
	case "setcomment":
		if kb.ParamName == "setcomment" {
			log.Println("info: Set Commment ", kb.ParamValue)
			playIOMedia("usbsetcomment")
			b.Client.Load().Self.SetComment(kb.ParamValue)
		}
	case "transmitstart":
		playIOMedia("usbstarttx")
		b.cmdStartTransmitting()
	case "transmitstop":
		playIOMedia("usbstoptx")
		b.cmdStopTransmitting()
	case "record":
		playIOMedia("usbrecord")
		if Config().Global.Hardware.AudioRecordFunction.Enabled && Config().Global.Hardware.AudioRecordFunction.RecordMode == "traffic" {
			go StartOpusTrafficRecording(b)
		} else {
			log.Println("warn: Traffic Recording Not Enabled")
		}
	case "voicetargetset":
		voicetarget, err := strconv.Atoi(kb.ParamValue)
		if err != nil {
			log.Println("error: Target is Non-Numeric Value")
		} else {
			playIOMedia("usbvoicetarget")
			b.cmdSendVoiceTargets(uint32(voicetarget))
		}
	case "mqttpubpayloadset":
		if kb.ParamName == "payloadvalue" {
			playIOMedia("usbmqttpubpayloadset")
			MQTTPublish(kb.ParamValue)
		}
	case "changechannel":
		if kb.ParamName == "channelname" {
			playIOMedia("changechannel")
			b.ChangeChannel(kb.ParamValue)
		}
	case "memorychannel":
		playIOMedia("memorychannel")
		b.cmdMemoryChannel(kb.ParamValue)
	case "repeatertoneplay":
		playIOMedia("iorepeatertone")
		b.cmdPlayRepeaterTone()
	case "listentochannelon":
		playIOMedia("usbstartlisten")
		b.listeningToChannels("start")
	case "listentochanneloff":
		playIOMedia("usbstopliosten")
		b.listeningToChannels("stop")
	case "gpioinput":
		GPIOInputPinControl(kb.ParamName, kb.ParamValue)
	case "gpiooutput":
		GPIOOutputPinControl(kb.ParamName, kb.ParamValue)
	case "radiotoggle":
		b.cmdInternetRadioToggle()
	case "radiovolup":
		b.cmdInternetRadioVolUp()
	case "radiovoldown":
		b.cmdInternetRadioVolDown()
	case "radionext":
		b.cmdInternetRadioNext()
	case "radioprev":
		b.cmdInternetRadioPrev()
	case "voxon":
		playIOMedia("usbvoxon")
		b.cmdVOXOn()
	case "voxoff":
		playIOMedia("usbvoxoff")
		b.cmdVOXOff()
	case "voxtoggle":
		playIOMedia("usbvoxtoggle")
		b.cmdVOXToggle()
	case "replaylast":
		playIOMedia("usbreplaylast")
		b.cmdReplayLast()
	case "replaymissed":
		playIOMedia("usbreplaymissed")
		b.cmdReplayMissed()
	case "replaystop":
		b.cmdReplayStop()
	default:
		log.Println("error: Command Not Defined ", strings.ToLower(kb.Command))
	}
}
