package talkkonnect

import (
	"strings"
	"testing"
)

func TestAlertEmailText(t *testing.T) {
	savedConfig := saveConfig()
	savedGNSS := GNSSData
	defer func() {
		setConfig(savedConfig)
		GNSSData = savedGNSS
	}()
	setConfig(&ConfigStruct{})
	smtp := &Config().Global.Software.SMTP
	smtp.Message, smtp.GpsLatLong, smtp.GoogleMapsURL = "Help", true, true
	GNSSData.Lattitude, GNSSData.Longitude = 13.75, 100.5
	b := &Talkkonnect{Username: "tk", Ident: "unit 7"}

	if text := b.alertEmailText(false); !strings.Contains(text, "unit 7") || !strings.Contains(text, "not available") || strings.Contains(text, "13.75") {
		t.Errorf("email without a fix = %q, want the ident and no position", text)
	}
	if text := b.alertEmailText(true); !strings.Contains(text, "Latitude 13.750000 Longitude 100.500000") || !strings.Contains(text, "place/13.750000,100.500000") {
		t.Errorf("email with a fix = %q, want the position", text)
	}
}
