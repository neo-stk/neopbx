package astconf

import (
	"errors"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

func TestSampleIsValid(t *testing.T) {
	if err := Validate(sampleConfig()); err != nil {
		t.Fatal(err)
	}
}

// TestValidateRefuses breaks one rule at a time and expects an error on
// the field that breaks it.
func TestValidateRefuses(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field string
		edit  func(*Config)
	}{
		{"WebRTC device on UDP", "devices[0].webrtc", func(c *Config) { c.Devices[0].Transport = TransportUDP }},
		{"ws device without WebRTC", "devices[1].webrtc", func(c *Config) { c.Devices[1].Transport = TransportWS }},
		{"SRTP over UDP", "devices[1].srtp", func(c *Config) { c.Devices[1].SRTP = true }},
		{"SRTP on a WebRTC device", "devices[0].srtp", func(c *Config) { c.Devices[0].SRTP = true }},
		{"device on a turned-off transport", "devices[2].transport", func(c *Config) { c.System.TLS.Enabled = false }},
		{"certificate id that is no SHA-256", "system.tls_cert_id", func(c *Config) { c.System.TLSCertID = "abc\n[evil]" }},
		{"ws device without the WebSocket", "devices[0].transport", func(c *Config) { c.System.WebSocket = false }},
		{"public socket peer", "system.http.peers[0]", func(c *Config) { c.System.HTTP.Peers = []string{"192.0.2.0/24"} }},
		{"socket peer wider than a private network", "system.http.peers[0]", func(c *Config) { c.System.HTTP.Peers = []string{"10.0.0.0/7"} }},
		{"socket peer that is no network", "system.http.peers[0]", func(c *Config) { c.System.HTTP.Peers = []string{"10.0.0.1"} }},
		{"IPv4 address for IPv6", "system.ipv6_address", func(c *Config) { c.System.IPv6Address = "0.0.0.0" }},
		{"IPv4 in IPv6 for IPv6", "system.ipv6_address", func(c *Config) { c.System.IPv6Address = "::ffff:192.0.2.1" }},
		{"IPv6 address with a zone", "system.ipv6_address", func(c *Config) { c.System.IPv6Address = "fe80::1%eth0" }},
		{"two devices with one id", "devices[1].id", func(c *Config) { c.Devices[1].ID = c.Devices[0].ID }},
		{"short device password", "devices[1].password", func(c *Config) { c.Devices[1].Password = "short" }},
		{"no codecs", "devices[1].codecs", func(c *Config) { c.Devices[1].Codecs = nil }},
		{"unknown codec", "devices[1].codecs[0]", func(c *Config) { c.Devices[1].Codecs[0] = "mp3" }},
		{"codec twice", "devices[1].codecs[1]", func(c *Config) { c.Devices[1].Codecs[1] = c.Devices[1].Codecs[0] }},
		{"too many contacts", "devices[1].max_contacts", func(c *Config) { c.Devices[1].MaxContacts = 11 }},
		{"unknown hold music", "devices[1].music_on_hold", func(c *Config) { c.Devices[1].MusicOnHold = "rock" }},
		{"display name with a quote", "devices[1].display_name", func(c *Config) { c.Devices[1].DisplayName = `Anna "A" Example` }},
		{"long display name", "devices[1].display_name", func(c *Config) { c.Devices[1].DisplayName = strings.Repeat("a", 81) }},
		{"registration trunk without password", "trunks[1]", func(c *Config) { c.Trunks[1].Password = "" }},
		{"trunk on ws", "trunks[1].transport", func(c *Config) { c.Trunks[1].Transport = TransportWS }},
		{"trunk SRTP over UDP", "trunks[1].srtp", func(c *Config) { c.Trunks[1].SRTP = true }},
		{"address trunk with a registration interval", "trunks[0].registration_seconds", func(c *Config) { c.Trunks[0].RegistrationSeconds = 600 }},
		{"trunk port out of range", "trunks[0].port", func(c *Config) { c.Trunks[0].Port = 70000 }},
		{"auth user without password", "trunks[0].auth_username", func(c *Config) { c.Trunks[0].AuthUsername = "user" }},
		{"address trunk password without user", "trunks[0].username", func(c *Config) { c.Trunks[0].Password = "test-only-secret" }},
		{"emergency route without numbers", "emergency.countries", func(c *Config) { c.Emergency.Countries = nil }},
		{"DID twice", "trunks[1].dids[1]", func(c *Config) { c.Trunks[1].DIDs[1] = c.Trunks[1].DIDs[0] }},
		{"unknown emergency trunk", "emergency.route[0].trunk_id", func(c *Config) { c.Emergency.Route[0].TrunkID = "nope" }},
		{"emergency trunk twice", "emergency.route[1].trunk_id", func(c *Config) { c.Emergency.Route[1].TrunkID = "t1" }},
		{"emergency caller ID that is no number", "emergency.route[0].caller_id", func(c *Config) { c.Emergency.Route[0].CallerID = "Anna" }},
		{"unknown trunk in a device's route", "devices[2].emergency_route[0].trunk_id", func(c *Config) { c.Devices[2].EmergencyRoute[0].TrunkID = "nope" }},
		{"unknown country", "emergency.countries[0]", func(c *Config) { c.Emergency.Countries = []string{"XX"} }},
		{"fallback to an unknown device", "inbound_fallback.device_ids[0]", func(c *Config) { c.InboundFallback.DeviceIDs[0] = "nope" }},
		{"fallback number without trunk", "inbound_fallback", func(c *Config) { c.InboundFallback.TrunkID = "" }},
		{"fallback number without a mark", "inbound_fallback.mark", func(c *Config) { c.InboundFallback.Mark = "" }},
		{"a mark that is not digits", "inbound_fallback.mark", func(c *Config) { c.InboundFallback.Mark = `1234567890" | "1` }},
		{"fallback rings too long", "inbound_fallback.ring_seconds", func(c *Config) { c.InboundFallback.RingSeconds = 601 }},
		{"two hints for one extension", "hints[1].extension", func(c *Config) { c.Hints[1].Extension = c.Hints[0].Extension }},
		{"hint without devices", "hints[0].device_ids", func(c *Config) { c.Hints[0].DeviceIDs = nil }},
		{"hint of stars alone", "hints[0].extension", func(c *Config) { c.Hints[0].Extension = "**" }},
		{"hint with a comma", "hints[0].extension", func(c *Config) { c.Hints[0].Extension = "*64,1,System(id)" }},
		{"hint state with an ampersand", "hints[0].state", func(c *Config) { c.Hints[0].State = "queuelogin-1&PJSIP/x" }},
		{"hint to an unknown device", "hints[0].device_ids[0]", func(c *Config) { c.Hints[0].DeviceIDs[0] = "nope" }},
		{"no default hold music", "music_on_hold", func(c *Config) { c.MusicOnHold = c.MusicOnHold[:1] }},
		{"hold music named general", "music_on_hold[0].name", func(c *Config) { c.MusicOnHold[0].Name = "general" }},
		{"relative hold music folder", "music_on_hold[0].directory", func(c *Config) { c.MusicOnHold[0].Directory = "moh/jazz" }},
		{"unclean hold music folder", "music_on_hold[0].directory", func(c *Config) { c.MusicOnHold[0].Directory = "/var/lib/../moh" }},
		{"module twice", "modules[1]", func(c *Config) { c.Modules[1] = c.Modules[0] + ".so" }},
		{"required module missing", "modules", func(c *Config) { c.Modules = c.Modules[1:] }},
		{"control socket with a slash", "system.control_socket", func(c *Config) { c.System.ControlSocket = "../asterisk.ctl" }},
		{"control socket of dots", "system.control_socket", func(c *Config) { c.System.ControlSocket = ".." }},
		{"no ARI password", "system.ari_password", func(c *Config) { c.System.ARIPassword = "" }},
		{"short ARI password", "system.ari_password", func(c *Config) { c.System.ARIPassword = "short-password" }},
		{"TLS without files", "system.tls", func(c *Config) { c.System.TLSKeyFile = "" }},
		{"TCP and TLS on one port", "system.tls.port", func(c *Config) { c.System.TLS.Port = 5060 }},
		{"RTP range upside down", "system.rtp_port_start", func(c *Config) { c.System.RTPPortStart = 20000 }},
		{"RTP below 1024", "system.rtp_port_start", func(c *Config) { c.System.RTPPortStart = 80 }},
		{"local network without mask", "system.local_networks[0]", func(c *Config) { c.System.LocalNetworks[0] = "10.0.0.1" }},
		{"listener on a host name", "system.udp.address", func(c *Config) { c.System.UDP.Address = "pbx.example.com" }},
		{"HTTP port zero", "system.http.port", func(c *Config) { c.System.HTTP.Port = 0 }},
		{"STUN with a bad port", "system.stun_server", func(c *Config) { c.System.STUNServer = "stun.example.com:99999" }},
		{"unknown tone zone", "system.tone_zone", func(c *Config) { c.System.ToneZone = "xx" }},
		{"device SRTP optional over UDP", "devices[1].srtp_optional", func(c *Config) { c.Devices[1].SRTPOptional = true }},
		{"web caller with SDES offered", "devices[0].srtp_optional", func(c *Config) { c.Devices[0].SRTPOptional = true }},
		{"device SRTP both required and optional", "devices[2].srtp_optional", func(c *Config) { c.Devices[2].SRTPOptional = true }},
		{"device DTMF mode unknown", "devices[1].dtmf", func(c *Config) { c.Devices[1].DTMF = "tones" }},
		{"web caller DTMF in band", "devices[0].dtmf", func(c *Config) { c.Devices[0].DTMF = "inband" }},
		{"web caller without NAT helpers", "devices[0].nat_off", func(c *Config) { c.Devices[0].NATOff = true }},
		{"peer trunk without password", "trunks[3].password", func(c *Config) { c.Trunks[3].Password = "" }},
		{"peer trunk with a short password", "trunks[3].password", func(c *Config) { c.Trunks[3].Password = "short" }},
		{"peer trunk with a host", "trunks[3].host", func(c *Config) { c.Trunks[3].Host = "198.51.100.9" }},
		{"unknown trunk mode", "trunks[3].mode", func(c *Config) { c.Trunks[3].Mode = "listen" }},
		{"TURN without a password", "system.turn_server", func(c *Config) { c.System.TURNPassword = "" }},
		{"TURN login without a server", "system.turn_server", func(c *Config) { c.System.TURNServer = "" }},
		{"ICE candidate on IPv6", "system.ice_host_candidates[0].local", func(c *Config) { c.System.ICEHostCandidates[0].Local = "fd00::1" }},
		{"ICE candidate to a name", "system.ice_host_candidates[0].public", func(c *Config) { c.System.ICEHostCandidates[0].Public = "pbx.example.com" }},
		{"music revision not hex", "music_on_hold[0].revision", func(c *Config) { c.MusicOnHold[0].Revision = "files-1" }},
		{"no tone zone", "system.tone_zone", func(c *Config) { c.System.ToneZone = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := sampleConfig()
			tc.edit(&cfg)
			err := Validate(cfg)
			var ve ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("got %v, want a ValidationError", err)
			}
			for _, e := range ve {
				if e.Field == tc.field {
					return
				}
			}
			t.Fatalf("no error on %s; got %v", tc.field, ve)
		})
	}
}

func TestRequiredModulesFollowTheConfig(t *testing.T) {
	cfg := Defaults()
	cfg.System.ARIPassword = "test-only-ari-password"
	base := requiredModules(cfg)
	has := func(list []string, m string) bool {
		for _, x := range list {
			if x == m {
				return true
			}
		}
		return false
	}
	for _, m := range []string{"res_pjsip_outbound_registration", "res_srtp", "func_presencestate", "res_mwi_external",
		"res_pjsip_dialog_info_body_generator", "res_pjsip_pidf_body_generator", "res_pjsip_mwi_body_generator"} {
		if has(base, m) {
			t.Errorf("a config without trunks, SRTP, hints, presence or mailboxes requires %s", m)
		}
	}
	for _, m := range []string{"res_pjsip_nat", "res_pjsip_caller_id", "bridge_simple", "func_strings", "app_stack", "func_logic"} {
		if !has(base, m) {
			t.Errorf("every config needs %s", m)
		}
	}
	all := requiredModules(sampleConfig())
	if !reflect.DeepEqual(all, sortedCopy(sampleRequiredModules())) {
		t.Errorf("required modules of the sample:\n got %v\nwant %v", all, sortedCopy(sampleRequiredModules()))
	}
	if has(base, "res_pjsip_header_funcs") {
		t.Error("a config without a trunk that sends P-Preferred-Identity requires res_pjsip_header_funcs")
	}
	ppi := sampleConfig()
	// The sample's outside fallback number needs the module too
	ppi.InboundFallback.Number, ppi.InboundFallback.TrunkID = "", ""
	ppi.Modules = slices.DeleteFunc(ppi.Modules, func(m string) bool { return m == "res_pjsip_header_funcs" })
	ppi.Trunks[0].SendPAI, ppi.Trunks[0].SendPPI = false, true
	if err := Validate(ppi); err == nil || !strings.Contains(err.Error(), "res_pjsip_header_funcs") {
		t.Errorf("Validate passes a module list without res_pjsip_header_funcs for a trunk that sends P-Preferred-Identity: %v", err)
	}
	if !has(requiredModules(ppi), "res_pjsip_header_funcs") {
		t.Error("a trunk that sends P-Preferred-Identity does not require res_pjsip_header_funcs, which writes the header")
	}
	cfg.System.WebSocket = false
	if has(requiredModules(cfg), "res_pjsip_transport_websocket") {
		t.Error("the WebSocket module is required with the WebSocket turned off")
	}
}

func sortedCopy(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

func TestParseModuleList(t *testing.T) {
	in := "# comment\nres_pjsip\n\n  chan_pjsip.so  # trailing\nres_pjsip\n"
	got, err := ParseModuleList(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"res_pjsip", "chan_pjsip"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if _, err := ParseModuleList(strings.NewReader("res_pjsip\nbad name\n")); err == nil {
		t.Fatal("a line with a space was taken as a module")
	}
}

func TestEmergencyNumbers(t *testing.T) {
	if got := EmergencyNumbersFor("DE"); !reflect.DeepEqual(got, []string{"110", "112"}) {
		t.Fatalf("DE: %v", got)
	}
	if got := EmergencyNumbersFor("XX"); got != nil {
		t.Fatalf("XX: %v", got)
	}
	got := emergencyNumberSet(Emergency{Countries: []string{"DE"}, Numbers: []string{"112", "19222"}})
	if want := []string{"110", "112", "19222"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("set: %v, want %v", got, want)
	}
}

func TestToneZones(t *testing.T) {
	got := ToneZones()
	if len(got) != 43 || got[0] != "at" || !slices.Contains(got, "de") || !slices.Contains(got, "uk") || !slices.IsSorted(got) {
		t.Fatalf("zones: %v", got)
	}
	// Germany's tones as Asterisk's sample has them: 425 Hz, rings one
	// second in five.
	if z, ok := ToneZoneInfo("de"); !ok || z.Description != "Germany" || z.Ring != "425/1000,0/4000" || z.Dial != "425" {
		t.Fatalf("de: %+v %v", z, ok)
	}
	// Luxembourg's, which Asterisk's sample lacks, from the ITU's list:
	// 425 Hz, busy 0.48 s on and off, rings one second in five.
	if z, ok := ToneZoneInfo("lu"); !ok || z.Busy != "425/480,0/480" || z.Ring != "425/1000,0/4000" || z.Dial != "425" {
		t.Fatalf("lu: %+v %v", z, ok)
	}
	for country, zone := range map[string]string{"DE": "de", "GB": "uk", "US": "us", "AT": "at", "LU": "lu", "IE": "ie", "LI": "li", "BE": "be", "CZ": "cz", "DK": "dk", "ES": "es", "NL": "nl", "PL": "pl", "IT": "it", "FR": "fr", "XX": "", "": ""} {
		if got := ToneZoneForCountry(country); got != zone {
			t.Errorf("ToneZoneForCountry(%q) = %q, want %q", country, got, zone)
		}
	}
	for _, bad := range []string{
		`{"DE": {"description": "Germany", "ringcadence": "1", "dial": "1", "busy": "1", "ring": "1", "congestion": "1"}}`,
		`{"de": {"description": "Germany", "ringcadence": "1", "dial": "1", "busy": "1", "ring": "1"}}`,
		`{"de": {"description": "Germany", "ringcadence": "1", "dial": "1", "busy": "1", "ring": "1", "congestion": "1", "loud": "1"}}`,
		`{"de": {"description": "Germany", "ringcadence": "1", "dial": "1;x", "busy": "1", "ring": "1", "congestion": "1"}}`,
	} {
		if _, err := parseToneZones([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}
