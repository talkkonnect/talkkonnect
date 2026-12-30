package talkkonnect

import (
	"net"
	"reflect"
	"strings"
	"testing"

	"github.com/talkkonnect/gumble/gumble"
)

func TestPasswordsAreNotLogged(t *testing.T) {
	restoreConfig(t)
	accountTest(t)
	useConfig(t, `<document>
		<accounts><account name="a" default="true"><serverandport>host:64738</serverandport><username>u</username>
			<password>SECRET1</password><tokens enabled="true"><token>SECRET2</token></tokens></account></accounts>
		<global><software>
			<autoprovisioning enabled="true"><url>http://u:SECRET3@host/configs</url></autoprovisioning>
			<remotesshconsole enabled="true"><username>u</username><password>SECRET4</password></remotesshconsole>
			<smtp enabled="true"><username>u</username><password>SECRET5</password></smtp>
			<remotecontrol><configeditor><password>SECRET6</password></configeditor>
				<mqtt enabled="true"><settings><mqttbroker>tcp://u:SECRET7@host:1883</mqttbroker><mqttpassword>SECRET8</mqttpassword></settings></mqtt></remotecontrol>
		</software></global></document>`)
	config := cloneConfig(Config())
	print := reflect.ValueOf(&config.Global.Software.PrintVariables).Elem()
	for i := 0; i < print.NumField(); i++ {
		if print.Field(i).Kind() == reflect.Bool {
			print.Field(i).SetBool(true)
		}
	}
	setConfig(config)
	Server, Username, AccountIndex = []string{"host:64738"}, []string{"u"}, 0

	output := logged(t, printxmlconfig)
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "SECRET") {
			t.Error("logged: ", line)
		}
	}
	for _, want := range []string{"Username u Password ****", "Tokens           ****", "tcp://****@host:1883"} {
		if !strings.Contains(output, want) {
			t.Errorf("%q is not in the log", want)
		}
	}
}

func TestHideURLPassword(t *testing.T) {
	for address, want := range map[string]string{
		"":                       "",
		"tcp://host:1883":        "tcp://host:1883",
		"host:1883":              "host:1883",
		"tcp://u:p@host:1883":    "tcp://****@host:1883",
		"u:p@host:1883":          "****@host:1883",
		"http://u:p@ss@host/dir": "http://****@host/dir",
	} {
		if got := hideURLPassword(address); got != want {
			t.Errorf("%q: got %q, want %q", address, got, want)
		}
	}
}

// A firewall that drops UDP used to keep talkkonnect from connecting.
func TestConnectsWithoutPing(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0") // nothing answers on UDP
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	connected := make(chan struct{})
	go func() {
		if conn, err := listener.Accept(); err == nil {
			close(connected)
			conn.Close() // far enough
		}
	}()
	b := &Talkkonnect{Address: listener.Addr().String(), Config: gumble.NewConfig()}
	if err := b.tryDialMumbleOnce(); err == nil || !strings.HasPrefix(err.Error(), "dial:") {
		t.Errorf("error = %v", err)
	}
	select {
	case <-connected:
	default:
		t.Error("did not connect to the server")
	}
}

func TestHTTPServerHasTimeouts(t *testing.T) {
	server := newHTTPServer(":1")
	if server.Addr != ":1" || server.ReadHeaderTimeout == 0 || server.ReadTimeout == 0 || server.WriteTimeout == 0 || server.IdleTimeout == 0 {
		t.Errorf("%+v", server)
	}
}

func TestRotaryFunctions(t *testing.T) {
	restoreConfig(t)
	t.Cleanup(func() { rotaryFunctions, rotarySelected = nil, 0 })
	start := func(controls string) {
		useConfig(t, `<document><global><hardware><io><rotaryencoder enabled="true">`+controls+`</rotaryencoder></io></hardware></global></document>`)
		startRotaryFunctions()
	}
	start(`<control function="mumblechannel" enabled="false"/>`)
	if got := nextRotaryFunction(); got != "undefined" {
		t.Errorf("nothing enabled: %q", got)
	}
	// the push button used to do nothing when the first one was disabled
	start(`<control function="mumblechannel" enabled="false"/><control function="localvolume" enabled="true"/>
		<control function="radiochannel" enabled="true"/>`)
	got := []string{currentRotaryFunction(), nextRotaryFunction(), nextRotaryFunction()}
	if strings.Join(got, " ") != "localvolume radiochannel localvolume" {
		t.Errorf("got %q", got)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 100; i++ {
			nextRotaryFunction()
		}
	}()
	for i := 0; i < 100; i++ {
		currentRotaryFunction()
	}
	<-done
}
