package talkkonnect

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	hd44780 "github.com/talkkonnect/go-hd44780"
)

const (
	minTrackInterval = 10 // seconds, finding a position can take four
	traccarTimeout   = 10 * time.Second
)

// t55Pause is left between the identification and the position.
var t55Pause = 5 * time.Second

var (
	gpsSubscribersMu sync.Mutex
	gpsSubscribers   []chan GNSSDataStruct
)

// subscribeGPS returns a channel that gets every new position. Whoever is too slow finds
// only the latest one there, and holds up nobody else.
func subscribeGPS() <-chan GNSSDataStruct {
	positions := make(chan GNSSDataStruct, 1)
	gpsSubscribersMu.Lock()
	defer gpsSubscribersMu.Unlock()
	gpsSubscribers = append(gpsSubscribers, positions)
	return positions
}

func publishGPS(position GNSSDataStruct) {
	gpsSubscribersMu.Lock()
	defer gpsSubscribersMu.Unlock()
	for _, positions := range gpsSubscribers {
		select {
		case <-positions:
		default:
		}
		positions <- position // there is room, only this function sends
	}
}

var (
	trackingPaused  atomic.Bool
	trackingResumed = make(chan struct{}, 1)
)

// setTracking starts or pauses tracking at an interval, for the tracking button. A position
// that something else asks for, such as the panic function, is reported either way.
func setTracking(on bool) {
	if trackingPaused.Swap(!on) == !on {
		return
	}
	if !on {
		log.Println("info: Tracking Paused")
		return
	}
	log.Println("info: Tracking Resumed")
	select {
	case trackingResumed <- struct{}{}:
	default:
	}
}

// trackingInput handles a change of the tracking input, which is low when closed. A toggle
// switch tracks while it is closed, a push button changes over with every press.
func trackingInput(state uint, pushbutton bool) {
	on := state == 0
	if pushbutton {
		if state != 0 {
			return // released
		}
		on = trackingPaused.Load()
	}
	setTracking(on)
	if on {
		playIOMedia("iotrackingon")
	} else {
		playIOMedia("iotrackingoff")
	}
}

// startTraccar reports every position that is read to the Traccar server, and with
// <trackintervalsecs> set also reads one that often.
func startTraccar(ctx context.Context) {
	traccar := Config.Global.Hardware.Traccar
	if !traccar.Enabled || !traccar.Track {
		return
	}
	if server, port := traccarServer(); server == "" || port == "" {
		log.Printf("error: Not Tracking, No Server Address and Port for Traccar Protocol %q\n", traccar.Protocol.Name)
		return
	}
	positions := subscribeGPS()
	SafeGo(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case position := <-positions:
				reportToTraccar(position)
			}
		}
	})
	if traccar.TrackIntervalSecs > 0 {
		log.Printf("info: Tracking the Position Every %v Seconds\n", traccar.TrackIntervalSecs)
		SafeGo(func() { trackPosition(ctx, time.Duration(traccar.TrackIntervalSecs)*time.Second) })
	}
}

// traccarServer returns the address for the protocol in use. It can be written as an
// attribute or as an element.
func traccarServer() (server, port string) {
	protocol := Config.Global.Hardware.Traccar.Protocol
	switch protocol.Name {
	case "osmand":
		server, port = cmp.Or(protocol.Osmand.ServerURL, protocol.Osmand.ServerURLAttr), protocol.Osmand.Port
	case "opengts":
		server, port = cmp.Or(protocol.Opengts.ServerURL, protocol.Opengts.ServerURLAttr), protocol.Opengts.Port
	case "t55":
		server, port = cmp.Or(protocol.T55.ServerIP, protocol.T55.ServerIPAttr), protocol.T55.Port
	}
	return strings.TrimSuffix(strings.TrimSpace(server), "/"), strings.TrimSpace(port)
}

// trackPosition reads the GPS at every interval. Reading passes the position on to the
// subscribers. Trouble is logged when it starts and when it is over, not every time. While
// tracking is paused nothing is read.
func trackPosition(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	trouble := ""
	for {
		now := trouble
		if !trackingPaused.Load() {
			now = ""
			if good, err := getGpsPosition(3); err != nil {
				now = err.Error()
			} else if !good {
				now = "no position from the satellites"
			}
		}
		if now != trouble {
			if now != "" {
				log.Printf("warn: Tracking Has No Position, Still Trying: %v\n", now)
			} else {
				log.Println("info: Tracking Has a Position Again")
			}
			trouble = now
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-trackingResumed:
			ticker.Reset(interval)
		}
	}
}

// reportToTraccar sends one position and shows and plays how that went.
func reportToTraccar(position GNSSDataStruct) {
	protocol := Config.Global.Hardware.Traccar.Protocol
	if protocol.Name == "t55" {
		if err := sendT55(net.JoinHostPort(traccarServer()), position); err != nil {
			log.Println("error: Failed Communication with Traccar Server with error ", err)
			playTraccarSound("traccarTCPConnRefused")
			showTraccar("TRACK ERR3", position)
			return
		}
		log.Println("debug: Position Sent to Traccar over Protocol t55")
		playTraccarSound("traccarTCPConnOK")
		showTraccar("TRACK OK*", position)
		return
	}

	client := http.Client{Timeout: traccarTimeout}
	response, err := client.Get(traccarURL(position))
	if err != nil {
		log.Println("error: Failed Communication with Traccar Server with error ", err)
		playTraccarSound("traccarTCPConnError")
		showTraccar("TRACK ERR1", position)
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<16))
	response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		log.Printf("error: Traccar Server Refused the Position with Status %v\n", response.Status)
		playTraccarSound("traccarHTTP4XXResponse")
		showTraccar("TRACK ERR2", position)
		return
	}
	log.Printf("debug: %v Protocol Traccar Server HTTP Response %v\n", protocol.Name, response.Status)
	playTraccarSound("traccarHTTP2XXResponse")
	showTraccar("TRACK OK", position)
}

func traccarURL(position GNSSDataStruct) string {
	traccar := Config.Global.Hardware.Traccar
	server, port := traccarServer()
	query := url.Values{"id": {traccar.ClientId}}
	if traccar.Protocol.Name == "opengts" {
		query.Set("gprmc", position.RMCRaw)
		return server + ":" + port + "/?" + query.Encode()
	}
	query.Set("timestamp", position.DateTime.Format("2006-01-02 15:04:05"))
	for name, value := range map[string]float64{
		"lat": position.Lattitude, "lon": position.Longitude, "speed": position.Speed, "course": position.Course,
		"variation": position.Variation, "hdop": position.HDOP, "altitude": position.Altitude,
	} {
		query.Set(name, fmt.Sprintf("%f", value))
	}
	return server + ":" + port + "/?" + query.Encode()
}

func sendT55(address string, position GNSSDataStruct) error {
	conn, err := net.DialTimeout("tcp", address, traccarTimeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(t55Pause + traccarTimeout)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(conn, "$PGID,%s*0F\r\n", Config.Global.Hardware.Traccar.ClientId); err != nil {
		return err
	}
	time.Sleep(t55Pause)
	_, err = fmt.Fprintf(conn, "%s\r\n", position.RMCRaw)
	return err
}

func playTraccarSound(event string) {
	if !Config.Global.Hardware.Traccar.TraccarDiagSounds {
		return
	}
	sound := findEventSound(event)
	if !sound.Enabled {
		return
	}
	if volume, err := strconv.Atoi(sound.Volume); err == nil {
		log.Println("debug: Playing a Traccar diagnostic sound")
		localMediaPlayer(sound.FileName, volume, sound.Blocking, 0, 1)
	}
}

func showTraccar(title string, position GNSSDataStruct) {
	latitude, longitude, course := fmt.Sprintf("%f", position.Lattitude), fmt.Sprintf("%f", position.Longitude), fmt.Sprintf("%f", position.Course)
	speed := fmt.Sprintf("%.2f", position.Speed*1.852)
	if Config.Global.Hardware.LCD.Enabled && Config.Global.Hardware.Traccar.DeviceScreenEnabled {
		LcdText = [4]string{"nil", title + " " + time.Now().Format("15:04:05"), "lat:" + latitude + " c:" + course, "lon:" + longitude + " s:" + speed}
		go hd44780.LcdDisplay(LcdText, LCDRSPin, LCDEPin, LCDD4Pin, LCDD5Pin, LCDD6Pin, LCDD7Pin, LCDInterfaceType, LCDI2CAddress)
	}
	if Config.Global.Hardware.OLED.Enabled {
		oledDisplay(false, 4, OLEDStartColumn, title+" "+position.DateTime.Format("15:04:05"))
		oledDisplay(false, 5, OLEDStartColumn, "lat: "+latitude)
		oledDisplay(false, 6, OLEDStartColumn, "lon: "+longitude)
		oledDisplay(false, 7, OLEDStartColumn, "s:"+speed+" c:"+course)
	}
}
