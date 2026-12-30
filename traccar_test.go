package talkkonnect

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func traccarTest(t *testing.T, protocol, address string) {
	gpsTest(t, "/dev/null")
	savedSubscribers, savedPause := gpsSubscribers, t55Pause
	t.Cleanup(func() { gpsSubscribers, t55Pause = savedSubscribers, savedPause })
	gpsSubscribers, t55Pause = nil, 0
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	traccar := &Config().Global.Hardware.Traccar
	traccar.Enabled, traccar.Track, traccar.ClientId, traccar.Protocol.Name = true, true, "unit 7&x", protocol
	traccar.Protocol.Osmand.ServerURL, traccar.Protocol.Osmand.Port = "http://"+host, port
	traccar.Protocol.Opengts.ServerURL, traccar.Protocol.Opengts.Port = "http://"+host, port
	traccar.Protocol.T55.ServerIP, traccar.Protocol.T55.Port = host, port
}

// The whole way: a receiver, the interval and a server.
func TestTraccarTracksAtInterval(t *testing.T) {
	requests := make(chan url.Values, 100)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.URL.Query()
		w.WriteHeader(http.StatusBadGateway) // failing must not end the tracking
	}))
	defer server.Close()
	traccarTest(t, "osmand", server.Listener.Addr().String())
	receiver, port := testSerialPort(t)
	Config().Global.Hardware.GPS.Port = port
	sendBursts(t, receiver)

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	positions := subscribeGPS()
	go func() {
		defer close(stopped)
		done := make(chan struct{})
		go func() { defer close(done); trackPosition(ctx, 100*time.Millisecond) }()
		for {
			select {
			case position := <-positions:
				reportToTraccar(position)
			case <-done:
				return
			}
		}
	}()
	defer func() { cancel(); <-stopped }()

	for i := 0; i < 3; i++ {
		select {
		case query := <-requests:
			if query.Get("id") != "unit 7&x" || query.Get("lat") != "51.563667" || query.Get("lon") != "-0.704000" || query.Get("hdop") != "9.700000" {
				t.Fatalf("report %d = %v", i, query)
			}
			if _, err := time.Parse("2006-01-02 15:04:05", query.Get("timestamp")); err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d reports", i)
		}
	}
}

// Every report left its connection open.
func TestTraccarT55(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	traccarTest(t, "t55", listener.Addr().String())
	received := make(chan string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		all, err := io.ReadAll(bufio.NewReader(conn))
		if err != nil {
			all = append(all, " not closed: "+err.Error()...)
		}
		received <- string(all)
	}()
	reportToTraccar(GNSSDataStruct{RMCRaw: "$GPRMC,1*00"})
	if got, want := <-received, "$PGID,unit 7&x*0F\r\n$GPRMC,1*00\r\n"; got != want {
		t.Errorf("server got %q, want %q", got, want)
	}
}

func TestTraccarOpenGTSURL(t *testing.T) {
	traccarTest(t, "opengts", "127.0.0.1:5177")
	raw := strings.SplitN(nmeaBurst, "\r\n", 2)[0]
	u, err := url.Parse(traccarURL(GNSSDataStruct{RMCRaw: raw}))
	if err != nil || u.Host != "127.0.0.1:5177" || u.Query().Get("gprmc") != raw || u.Query().Get("id") != "unit 7&x" {
		t.Errorf("url = %v, %v", u, err)
	}
}

// One that does not read must not keep the others from getting positions.
func TestGPSSubscribers(t *testing.T) {
	saved := gpsSubscribers
	defer func() { gpsSubscribers = saved }()
	gpsSubscribers = nil
	slow, fast := subscribeGPS(), subscribeGPS()
	for _, latitude := range []float64{1, 2, 3} {
		publishGPS(GNSSDataStruct{Lattitude: latitude})
		if got := (<-fast).Lattitude; got != latitude {
			t.Errorf("got position %v, want %v", got, latitude)
		}
	}
	if got := (<-slow).Lattitude; got != 3 {
		t.Errorf("the slow one got %v, want the latest", got)
	}
}

func TestTrackIntervalMinimum(t *testing.T) {
	gpsTest(t, "/dev/null")
	for configured, want := range map[uint]uint{0: 0, 1: 10, 10: 10, 60: 60} {
		Config().Global.Hardware.Traccar.TrackIntervalSecs = configured
		CheckConfigSanity()
		if got := Config().Global.Hardware.Traccar.TrackIntervalSecs; got != want {
			t.Errorf("trackintervalsecs %d became %d, want %d", configured, got, want)
		}
	}
}

// The current samples write the address as an attribute, the older ones as an element.
func TestTraccarServerForms(t *testing.T) {
	savedConfig := saveConfig()
	defer func() { setConfig(savedConfig) }()
	for form, want := range map[string]string{
		`<protocol name="osmand"><osmand port="5055" serverurl="http://a"/></protocol>`:                    "http://a 5055",
		`<protocol name="osmand"><osmand port="5055"><serverurl>http://a/</serverurl></osmand></protocol>`: "http://a 5055",
		`<protocol name="opengts"><opengts port="5177" serverurl="http://b"/></protocol>`:                  "http://b 5177",
		`<protocol name="t55"><t55 port="5001" serverip="c"/></protocol>`:                                  "c 5001",
		`<protocol name="t55"><t55 port="5001"><serverip>c</serverip></t55></protocol>`:                    "c 5001",
		`<protocol name="gt06"/>`: " ",
	} {
		useConfig(t, `<document><global><hardware><traccar enabled="true">`+form+`</traccar></hardware></global></document>`)
		if server, port := traccarServer(); server+" "+port != want {
			t.Errorf("%s = %q, want %q", form, server+" "+port, want)
		}
	}
}
