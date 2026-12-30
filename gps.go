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
 * Zoran Dimitrijevic
 *
 * My Blog is at www.talkkonnect.com
 * The source code is hosted at github.com/talkkonnect
 *
 * gps.go -> talkkonnect function to interface to USB GPS Neo6M
 */

package talkkonnect

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/adrianmo/go-nmea"
	"github.com/jacobsa/go-serial/serial"
)

type GSVDataStruct struct {
	PRNNumber int64
	SNR       int64
	Azimuth   int64
}

type GNSSDataStruct struct {
	DateTime   time.Time
	Date       string
	Variation  float64
	Time       string
	Validity   string
	Lattitude  float64
	Longitude  float64
	Speed      float64
	Course     float64
	FixQuality string
	SatsInUse  int64
	SatsInView int64
	HDOP       float64
	Altitude   float64
	RMCRaw     string
	GSVData    [4]GSVDataStruct
}

var (
	gnssDataMu sync.Mutex
	GNSSData   GNSSDataStruct // the last position, see lastPosition
)

func lastPosition() GNSSDataStruct {
	gnssDataMu.Lock()
	defer gnssDataMu.Unlock()
	return GNSSData
}

// gpsAttemptTime is how long one attempt waits for a position. Receivers report once a second.
const gpsAttemptTime = 4 * time.Second

var gpsMu sync.Mutex // one reader of the serial port at a time, two would each get half

var (
	TCPErrorCount      int
	HTTPErrorCount     int
	TCPErrorThreshold  int = 17280
	HTTPErrorThreshold int = 17280
)

// getGpsPosition reads the GPS until it has a position and passes that on to whoever
// shows or reports it. An error means the receiver cannot be read now. It leaves the GPS
// enabled, so that the next request finds a receiver that was plugged in since.
func getGpsPosition(verbosity int) (bool, error) {
	position, good, err := readGPSReceiver(gpsAttemptTime)
	if err != nil || !good {
		return false, err
	}
	log.Println("debug: GPS Good Read")
	publishGPS(position)
	return true, nil
}

func readGPSReceiver(limit time.Duration) (position GNSSDataStruct, good bool, err error) {
	gpsMu.Lock()
	defer gpsMu.Unlock()

	config := Config().Global.Hardware.GPS
	if !config.Enabled {
		return position, false, errors.New("gnss not enabled")
	}
	if config.Port == "" {
		return position, false, errors.New("gnss port not specified")
	}
	if config.Even && config.Odd {
		return position, false, errors.New("can't specify both even and odd parity")
	}
	if !config.Rx {
		return position, false, errors.New("receiving from the gnss module is not enabled")
	}
	txData, err := hex.DecodeString(config.TxData)
	if err != nil {
		return position, false, errors.New("cannot decode hex data")
	}

	parity := serial.PARITY_NONE
	if config.Even {
		parity = serial.PARITY_EVEN
	} else if config.Odd {
		parity = serial.PARITY_ODD
	}

	// With a minimum read size a silent receiver would block the read for ever. Without
	// one it returns what there is, or io.EOF after half a second of silence.
	port, err := serial.Open(serial.OpenOptions{
		PortName:               config.Port,
		BaudRate:               config.Baud,
		DataBits:               config.DataBits,
		StopBits:               config.StopBits,
		MinimumReadSize:        0,
		InterCharacterTimeout:  500,
		ParityMode:             parity,
		Rs485Enable:            config.Rs485,
		Rs485RtsHighDuringSend: config.Rs485HighDuringSend,
		Rs485RtsHighAfterSend:  config.Rs485HighAfterSend,
	})
	if err != nil {
		return position, false, fmt.Errorf("cannot open serial port: %w", err)
	}
	defer port.Close()

	if len(txData) > 0 {
		log.Println("debug: Sending To Serial ", hex.EncodeToString(txData))
		count, err := port.Write(txData)
		if err != nil {
			return position, false, fmt.Errorf("error writing to serial port: %w", err)
		}
		log.Printf("debug: Wrote %v Bytes To Serial\n", count)
	}

	good, err = readNMEA(port, limit)
	return lastPosition(), good, err
}

// readNMEA reads sentences into GNSSData until each of the three kinds was there or the
// time is up. io.EOF only means that the receiver paused.
func readNMEA(port io.Reader, limit time.Duration) (bool, error) {
	// not into GNSSData itself, who gave up waiting for a position may be reading that
	position := lastPosition()
	defer func() {
		gnssDataMu.Lock()
		GNSSData = position
		gnssDataMu.Unlock()
	}()
	var haveRMC, haveGGA, haveGSV bool
	var pending []byte
	buffer := make([]byte, 512)

	for deadline := time.Now().Add(limit); time.Now().Before(deadline); {
		n, err := port.Read(buffer)
		if err != nil && err != io.EOF {
			return false, fmt.Errorf("error reading from serial port: %w", err)
		}
		if n == 0 {
			time.Sleep(10 * time.Millisecond) // an unplugged port reports io.EOF at once
			continue
		}
		pending = append(pending, buffer[:n]...)
		for {
			end := bytes.IndexByte(pending, '\n')
			if end < 0 {
				break
			}
			line := strings.TrimSpace(string(pending[:end]))
			pending = pending[end+1:]

			sentence, err := nmea.Parse(line)
			if err != nil {
				continue
			}
			switch m := sentence.(type) {
			case nmea.RMC:
				if m.Latitude != 0 && m.Longitude != 0 && !haveRMC {
					haveRMC = true
					position.DateTime = time.Now().UTC()
					position.Date = fmt.Sprintf("%v", m.Date)
					position.Time = fmt.Sprintf("%v", m.Time)
					position.Validity = fmt.Sprintf("%v", m.Validity)
					position.Lattitude = m.Latitude
					position.Longitude = m.Longitude
					position.Speed = m.Speed
					position.Course = m.Course
					position.Variation = m.Variation
					position.RMCRaw = m.Raw
				}
			case nmea.GGA:
				if m.Latitude != 0 && m.Longitude != 0 && !haveGGA {
					haveGGA = true
					position.FixQuality = m.FixQuality
					position.SatsInUse = m.NumSatellites
					position.HDOP = m.HDOP
					position.Altitude = m.Altitude
				}
			case nmea.GSV:
				for i := range m.Info {
					if i < len(position.GSVData) && m.Info[i].SNR > 0 && !haveGSV {
						position.GSVData[i].PRNNumber = m.Info[i].SVPRNNumber
						position.GSVData[i].SNR = m.Info[i].SNR
						position.GSVData[i].Azimuth = m.Info[i].Azimuth
						if i == len(position.GSVData)-1 {
							haveGSV = true
							position.SatsInView = m.NumberSVsInView
						}
					}
				}
			}
			if haveRMC && haveGGA && haveGSV {
				return true, nil
			}
		}
		if len(pending) > 4096 {
			pending = nil // not NMEA, perhaps the wrong baud rate
		}
	}
	return false, nil
}

func consoleScreenLogging(positions <-chan GNSSDataStruct) {
	for GNSSDataTraccar := range positions {
		log.Printf("debug: RMC Validity (%v), GGA GPS Quality Indicator (%v) %v/%v\n", GNSSDataTraccar.Validity, GNSSDataTraccar.FixQuality, GNSSDataTraccar.SatsInUse, GNSSDataTraccar.SatsInView)
		log.Printf("debug: RMC Date Time              %v %v\n", GNSSDataTraccar.Date, GNSSDataTraccar.Time)
		log.Printf("debug: OS  DateTime(UTC)          %v\n", GNSSDataTraccar.DateTime)
		log.Printf("debug: RMC Latitude,Longitude DMS %v,%v\n", GNSSDataTraccar.Lattitude, GNSSDataTraccar.Longitude)
		log.Printf("debug: RMC Speed, Course          %v,%v\n", GNSSDataTraccar.Speed, GNSSDataTraccar.Course)
		log.Printf("debug: RMC Variation, GGA HDOP    %v,%v\n", GNSSDataTraccar.Variation, GNSSDataTraccar.HDOP)
		log.Printf("debug: GGA Altitude               %v\n", GNSSDataTraccar.Altitude)
		for i := range GNSSDataTraccar.GSVData {
			log.Printf("debug: GSV SVPRNNumber,SNR, Azimuth Sat(%v) %v,%v,%v\n", i, GNSSDataTraccar.GSVData[i].PRNNumber, GNSSDataTraccar.GSVData[i].SNR, GNSSDataTraccar.GSVData[i].Azimuth)
		}
	}
}

func gpsDisplayShow(positions <-chan GNSSDataStruct) {
	for GNSSDataTraccar := range positions {
		log.Printf("debug: Device Screen Latitude : %f Longitude : %f\n", GNSSDataTraccar.Lattitude, GNSSDataTraccar.Longitude)

		if Config().Global.Hardware.GPS.Enabled && Config().Global.Hardware.GPS.GpsDiagSounds {
			eventSound := findEventSound("gpsOK")
			if eventSound.Enabled {
				if v, err := strconv.Atoi(eventSound.Volume); err == nil {
					localMediaPlayer(eventSound.FileName, v, eventSound.Blocking, 0, 1)
					log.Printf("debug: Playing a Traccar diagnostic sound")
				}
			}
		}

		tnow := time.Now().Format("15:04:05")
		if Config().Global.Hardware.GPS.Enabled && Config().Global.Hardware.LCD.Enabled && Config().Global.Hardware.GPS.GpsDisplayShow && !Config().Global.Hardware.Traccar.DeviceScreenEnabled {
			showLCD("nil", "GPS OK "+tnow, "lat:"+fmt.Sprintf("%f", GNSSDataTraccar.Lattitude)+" c:"+fmt.Sprintf("%f", GNSSDataTraccar.Course), "lon:"+fmt.Sprintf("%f", GNSSDataTraccar.Longitude)+" s:"+fmt.Sprintf("%.2f", GNSSDataTraccar.Speed*1.852))
		}
		if Config().Global.Hardware.OLED.Enabled {
			oledDisplay(false, 4, OLEDStartColumn, "GPS OK "+GNSSDataTraccar.DateTime.Format("15:04:05"))
			oledDisplay(false, 5, OLEDStartColumn, "lat: "+fmt.Sprintf("%f", GNSSDataTraccar.Lattitude))
			oledDisplay(false, 6, OLEDStartColumn, "lon: "+fmt.Sprintf("%f", GNSSDataTraccar.Longitude))
			oledDisplay(false, 7, OLEDStartColumn, "s:"+fmt.Sprintf("%.2f", (GNSSDataTraccar.Speed*1.852))+" c:"+fmt.Sprintf("%f", GNSSDataTraccar.Course))
		}
	}
}
