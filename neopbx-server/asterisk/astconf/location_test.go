package astconf

import (
	"slices"
	"strings"
	"testing"
)

func locationConfig(sends bool) Config {
	cfg := Defaults()
	cfg.System.TLS.Enabled, cfg.System.TLSCertFile, cfg.System.TLSKeyFile = true, "/etc/asterisk/check.pem", "/etc/asterisk/check.key"
	cfg.System.ARIPassword = "test-only-ari-password-0123456789"
	cfg.Modules = append(sampleRequiredModules(), LocationModules...)
	cfg.Trunks = []Trunk{{ID: "7", Mode: TrunkAddress, Host: "sip.example.net", Transport: TransportTLS, Codecs: []string{"ulaw"},
		Second: &TrunkServer{Host: "sip2.example.net"}, SendsLocation: sends}}
	return cfg
}

// Asterisk leaves an endpoint that sends locations out when its module is not
// there, and reads a location a caller sent only with a profile for incoming
// calls. So the line's own endpoints never have the first option, and no file
// has the second (#2696).
func TestOnlyEndpointsForLocationsNeedTheModule(t *testing.T) {
	with, err := Render(locationConfig(true))
	if err != nil {
		t.Fatal(err)
	}
	var section string
	var found []string
	for _, l := range strings.Split(string(with[FilePJSIPTrunks]), "\n") {
		if strings.HasPrefix(l, "[") {
			section = strings.Trim(l, "[]")
		} else if strings.HasPrefix(l, "geoloc_") {
			found = append(found, section+": "+l)
		}
	}
	if want := []string{"trk-7-loc: geoloc_outgoing_call_profile = <prefer_incoming>", "trk-7-2-loc: geoloc_outgoing_call_profile = <prefer_incoming>"}; !slices.Equal(found, want) {
		t.Errorf("locations at %q, want %q", found, want)
	}
	for name, data := range with {
		if strings.Contains(string(data), "geoloc_incoming") {
			t.Errorf("%s has Asterisk read the locations callers send", name)
		}
	}
	for _, m := range LocationModules {
		if !strings.Contains(string(with[FileModules]), "load = "+m+".so") {
			t.Errorf("modules.conf does not load %s, or requires it:\n%s", m, with[FileModules])
		}
	}
	without, err := Render(locationConfig(false))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{FileModules, FilePJSIPTrunks} {
		if strings.Contains(string(without[name]), "geoloc") || strings.Contains(string(without[name]), LocationSuffix) {
			t.Errorf("%s has something for locations while no line sends one", name)
		}
	}
	// Turning it on and off asks for no restart of Asterisk; another module does
	if changeNeedsRestart(FileModules, without[FileModules], with[FileModules]) || changeNeedsRestart(FileModules, with[FileModules], without[FileModules]) {
		t.Error("the modules for locations need a restart")
	}
	if !changeNeedsRestart(FileModules, without[FileModules], append(slices.Clone(with[FileModules]), "load = app_new.so\n"...)) {
		t.Error("another new module needs no restart")
	}
}

// Over UDP the call would not fit one packet.
func TestALocationNeedsTCPOrTLS(t *testing.T) {
	cfg := locationConfig(true)
	cfg.Trunks[0].Transport = TransportUDP
	if err := Validate(cfg); err == nil || !strings.Contains(err.Error(), "sends_location") {
		t.Errorf("a line over UDP sends locations: %v", err)
	}
}
