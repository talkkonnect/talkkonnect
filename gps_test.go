package talkkonnect

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const nmeaBurst = "$GPRMC,220516,A,5133.82,N,00042.24,W,173.8,231.8,130694,004.2,W*70\r\n" +
	"$GPGGA,034225.077,3356.4650,S,15124.5567,E,1,03,9.7,-25.0,M,21.0,M,,0000*51\r\n" +
	"$GPGSV,3,1,11,09,76,148,32,05,55,242,29,17,33,054,30,14,27,314,24*71\r\n"

// testSerialPort returns the receiver's end of a serial line and the path of the other.
func testSerialPort(t *testing.T) (*os.File, string) {
	receiver, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip("no pseudo terminals here: ", err)
	}
	t.Cleanup(func() { receiver.Close() })
	if err := unix.IoctlSetPointerInt(int(receiver.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	number, err := unix.IoctlGetInt(int(receiver.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	return receiver, fmt.Sprintf("/dev/pts/%d", number)
}

func gpsTest(t *testing.T, port string) {
	savedConfig := saveConfig()
	savedData := GNSSData
	t.Cleanup(func() {
		setConfig(savedConfig)
		GNSSData = savedData
	})
	setConfig(&ConfigStruct{})
	GNSSData = GNSSDataStruct{}
	Config().Accounts = vtParse(t, accountTestDoc).Accounts // the sanity check ends talkkonnect without one
	gps := &Config().Global.Hardware.GPS
	gps.Enabled, gps.Rx, gps.Port = true, true, port
	gps.Baud, gps.DataBits, gps.StopBits, gps.MinRead, gps.CharTimeOut = 9600, 8, 1, 1, 100
}

func sendBursts(t *testing.T, receiver *os.File) {
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			fmt.Fprint(receiver, nmeaBurst)
			select {
			case <-stop:
				return
			case <-time.After(200 * time.Millisecond):
			}
		}
	}()
	t.Cleanup(func() { close(stop); <-stopped })
}

// The receiver is not there at start and at the first request, and is plugged in later.
func TestGPSComesBack(t *testing.T) {
	receiver, port := testSerialPort(t)
	link := filepath.Join(t.TempDir(), "ttyGPS")
	gpsTest(t, link)

	CheckConfigSanity()
	if !Config().Global.Hardware.GPS.Enabled {
		t.Fatal("GPS was disabled at start because the port was not there")
	}
	if good, err := getGpsPosition(3); good || err == nil {
		t.Fatalf("without a receiver = %v, %v, want an error", good, err)
	}

	if err := os.Symlink(port, link); err != nil {
		t.Fatal(err)
	}
	sendBursts(t, receiver)
	done := make(chan error, 1)
	go func() {
		good, err := getGpsPosition(3)
		if err == nil && !good {
			err = fmt.Errorf("no position")
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("still reading although the position was sent")
	}
	if got := fmt.Sprintf("%.4f %.4f %d", GNSSData.Lattitude, GNSSData.Longitude, GNSSData.SatsInView); got != "51.5637 -0.7040 11" {
		t.Errorf("position = %s", got)
	}
}

func TestGPSWithoutPositionGivesUp(t *testing.T) {
	receiver, port := testSerialPort(t)
	gpsTest(t, port)
	start := time.Now()
	if _, good, err := readGPSReceiver(700 * time.Millisecond); good || err != nil || time.Since(start) > 3*time.Second {
		t.Errorf("silent receiver = %v, %v after %v", good, err, time.Since(start))
	}
	time.AfterFunc(200*time.Millisecond, func() { receiver.Close() })
	start = time.Now()
	if _, good, _ := readGPSReceiver(700 * time.Millisecond); good || time.Since(start) > 3*time.Second {
		t.Errorf("receiver unplugged while reading = %v after %v", good, time.Since(start))
	}
}
