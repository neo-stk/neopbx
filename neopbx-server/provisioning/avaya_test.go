package provisioning

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// The guide names no User-Agent: this is the form the parser takes
const avayaTestAgent = "Avaya J179 SIP 4.0.11.0.5 00:00:5e:00:53:a2"

// avayaScript reads a settings script the way the phone does: SET name
// "value" and GET lines, "##" comments. PHONEKEY may repeat.
func avayaScript(t *testing.T, body []byte) (map[string][]string, []string) {
	t.Helper()
	out := map[string][]string{}
	var order []string
	set := regexp.MustCompile(`^SET ([A-Z0-9_]+) "([^"]*)"$`)
	for i, line := range strings.Split(strings.TrimSuffix(string(body), "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "##"):
		case strings.HasPrefix(line, "GET "):
			out["GET"] = append(out["GET"], strings.TrimPrefix(line, "GET "))
			order = append(order, "GET")
		default:
			m := set.FindStringSubmatch(line)
			if m == nil {
				t.Fatalf("line %d is no SET, GET or comment: %q", i+1, line)
			}
			if len(out[m[1]]) > 0 && m[1] != "PHONEKEY" {
				t.Errorf("%s is set twice", m[1])
			}
			out[m[1]] = append(out[m[1]], m[2])
			order = append(order, m[1])
		}
	}
	return out, order
}

var _ = readsFirmwareSettings("avaya", func(t *testing.T, body []byte) []string {
	_, order := avayaScript(t, body)
	return order
})

var _ = checksInjection("avaya", injectionCheck{
	model: "avaya-j179",
	read: func(t *testing.T, body []byte) map[string][]string {
		s, _ := avayaScript(t, body)
		// A key's attributes are fields of one value; a key without a
		// label counts as an empty one, as the phone shows its own then
		for _, key := range s["PHONEKEY"] {
			label := ""
			for _, f := range strings.Split(key, ";") {
				if name, val, ok := strings.Cut(f, "="); ok && name != "Label" {
					s["PHONEKEY/"+name] = append(s["PHONEKEY/"+name], val)
				} else if ok {
					label = val
				}
			}
			s["PHONEKEY/Label"] = append(s["PHONEKEY/Label"], label)
		}
		return s
	},
	unwritten: []string{"label", "display_name", "phonebook_name", "paging_label", "firmware_url"},
	drops: func(field, value string) bool {
		return (field == "key_label" && strings.ContainsAny(value, `";=`)) ||
			(field == "admin_password" && !avayaAdminPassword.MatchString(value))
	},
})

func TestAvayaScripts(t *testing.T) {
	c, drivers := testDrivers(t)
	m := c.Model("avaya-j179")
	mac := macFor("avaya")
	p := richProfile(m, mac)
	p.Server.Host, p.Server.Transport, p.Server.SRTP, p.Server.Port = "pbx.example.com", TransportTLS, SRTPOptional, 5061
	p.Codecs = []string{CodecG722, CodecPCMA, CodecOpus}
	p.TimeZone = "America/New_York"
	p.Keys = []Key{
		{Index: 1, Kind: KeyLine, Line: 1},
		{Index: 3, Kind: KeyBLF, Value: "202", Label: "Reception"},
		{Index: 96, Kind: KeySpeedDial, Value: "+493023125000", Label: "Main"},
		{Index: 5, Kind: KeyDTMF, Value: "*3"},
	}
	d := drivers["avaya"]
	files := d.Files(m, mac)
	if len(files) != 3 || files[0].Name != "J100Supgrade.txt" || files[1].Name != "46xxsettings.txt" || files[2].Name != mac+".txt" || !files[2].Secret {
		t.Fatalf("the files: %+v", files)
	}
	render := func(spec FileSpec) (map[string][]string, []string, []string) {
		t.Helper()
		r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac})
		if err != nil {
			t.Fatal(err)
		}
		s, order := avayaScript(t, r.Body)
		return s, order, r.Warnings
	}
	up, _, _ := render(files[0])
	if strings.Join(up["GET"], ",") != "46xxsettings.txt" {
		t.Errorf("the upgrade script GETs %v", up["GET"])
	}
	_, order, _ := render(files[1])
	if order[len(order)-1] != "GET" {
		t.Errorf("the settings file does not end with its GET: %v", order)
	}
	s, _, warnings := render(files[2])
	for name, want := range map[string]string{
		"SIP_CONTROLLER_LIST": "pbx.example.com:5061;transport=tls",
		"SIPDOMAIN":           "pbx.example.com",
		"FORCE_SIP_USERNAME":  p.Lines[0].User,
		"FORCE_SIP_EXTENSION": p.Lines[0].User,
		"FORCE_SIP_PASSWORD":  p.Lines[0].Password,
		"MEDIAENCRYPTION":     "1,9",
		"TLS_VERSION":         "1",
		"CODEC_PRIORITY":      "G722,G711A,OPUS",
		"GMTOFFSET":           "-5:00",
		"DSTSTART":            "2SunMar2L",
		"DSTSTOP":             "1SunNov2L",
	} {
		if got := s[name]; len(got) != 1 || got[0] != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	keys := strings.Join(s["PHONEKEY"], "\n")
	for _, want := range []string{
		"Key=1;Type=line;Name=primary;attr1=1;Forced",
		"Key=3;Type=feature;Name=blf;attr1=202;Label=Reception;Forced",
		"Key=96;Type=autodial;Name=autodial;attr1=+493023125000;Label=Main;Forced",
	} {
		if !strings.Contains(keys, want) {
			t.Errorf("no key %q in\n%s", want, keys)
		}
	}
	if strings.Contains(keys, "Key=5;") || !strings.Contains(strings.Join(warnings, "\n"), "no dtmf key") {
		t.Errorf("the DTMF key: %s / %v", keys, warnings)
	}

	// Europe: the last Sundays of March and October at 1:00 UTC
	p.TimeZone = "Europe/Berlin"
	s, _, _ = render(files[2])
	for name, want := range map[string]string{"GMTOFFSET": "+1:00", "DAYLIGHT_SAVING_SETTING_MODE": "2", "DSTSTART": "LSunMar1U", "DSTSTOP": "LSunOct1U"} {
		if got := s[name]; len(got) != 1 || got[0] != want {
			t.Errorf("Europe/Berlin: %s = %q, want %q", name, got, want)
		}
	}

	// A phone keeps what its file leaves out: off is written too
	p.Network.LLDP = false
	if s, _, _ = render(files[2]); strings.Join(s["LLDP_ENABLED"], ",") != "0" {
		t.Errorf("LLDP off: LLDP_ENABLED = %q", s["LLDP_ENABLED"])
	}

	p.Server.TLSMinVersion = "1.3"
	if _, err := d.Render(files[2], RenderInput{Profile: &p, Model: m, MAC: mac}); err == nil {
		t.Error("TLS 1.3 was accepted")
	}
}

// TestAnAvayaPhoneOnTheMACPathMovesToItsOwnFolder: on the MAC path the
// two common scripts go to anyone, and $MACADDR.txt names the phone's
// own folder as TLSSRVR, TLSPORT and TLSDIR, without a password and over
// HTTPS only. In its own folder the phone gets its login.
func TestAnAvayaPhoneOnTheMACPathMovesToItsOwnFolder(t *testing.T) {
	e := newTestEnv(t)
	mac := macFor("avaya")
	ph := e.phone(mac, "avaya-j179", "17")
	agent := strings.Replace(avayaTestAgent, "00:00:5e:00:53:a2", FormatMAC(mac), 1)
	for _, name := range []string{"J100Supgrade.txt", "46xxsettings.txt"} {
		if got := e.get(PhoneRequest{File: name, UserAgent: "anything"}); got.status != 200 || !strings.Contains(got.body, "GET ") {
			t.Errorf("%s on the MAC path: %d", name, got.status)
		}
	}
	req := PhoneRequest{File: mac + ".txt", UserAgent: agent, Secure: true}
	got := e.get(req)
	if got.status != 200 || strings.Contains(got.body, "sip-pass-17") {
		t.Fatalf("the bootstrap: %d (%s)\n%s", got.status, e.lastFetch().Reason, got.body)
	}
	s, _ := avayaScript(t, []byte(got.body))
	token := e.svc.Tokens.For(ph.ID, ph.TokenGeneration)
	if s["TLSSRVR"][0] != "pbx.example.com" || s["TLSPORT"][0] != "443" || s["TLSDIR"][0] != "provisioning/"+ph.ID+"/"+token || s["HTTPSRVR"][0] != "" {
		t.Errorf("the bootstrap does not point to the phone's folder: %v", s)
	}
	req.Secure = false
	if got := e.get(req); got.status != 404 || strings.Contains(got.body, token) {
		t.Errorf("the bootstrap over plain HTTP: %d", got.status)
	}
	own := e.get(e.own(ph, mac+".txt", agent))
	if own.status != 200 || !strings.Contains(own.body, `SET FORCE_SIP_PASSWORD "sip-pass-17"`) {
		t.Fatalf("own file: %d (%s)", own.status, e.lastFetch().Reason)
	}
	if got := e.get(e.own(ph, mac+".txt", strings.Replace(agent, "J179", "J189", 1))); got.status != 404 || e.lastFetch().Reason != ReasonUserAgent {
		t.Errorf("another model's header: %d (%s)", got.status, e.lastFetch().Reason)
	}
	e.clock.Add(25 * time.Hour)
	late := e.own(ph, mac+".txt", agent)
	late.Address = "198.51.100.7"
	if got := e.get(late); got.status != 404 || e.lastFetch().Reason != ReasonFirstContact {
		t.Errorf("a new address after the window: %d (%s)", got.status, e.lastFetch().Reason)
	}
}

func TestAvayaUserAgents(t *testing.T) {
	_, drivers := testDrivers(t)
	for header, want := range map[string]UserAgent{
		avayaTestAgent:                 {Model: "J179", Firmware: "4.0.11.0.5", MAC: "00005e0053a2"},
		"AVAYA/J139-4.0.10.3.2":        {Model: "J139", Firmware: "4.0.10.3.2"},
		"Avaya one-X Deskphone J129":   {Model: "J129"},
		"Avaya 9611G SIP 7.1.15":       {},
		"Yealink SIP-T54W 96.86.0.100": {},
	} {
		got, ok := drivers["avaya"].ParseUserAgent(header)
		if ok != (want.Model != "") || got != want {
			t.Errorf("%q: %+v (%t), want %+v", header, got, ok, want)
		}
	}
}

// British Columbia keeps the time it has had since March 2026 (time zone data
// 2026f: UTC-7, no change after it). Avaya and Panasonic phones get rules
// instead of the zone's name, and theirs hold no change either.
func TestVancouverChangesItsClocksNoMore(t *testing.T) {
	c, drivers := testDrivers(t)
	for model, want := range map[string][]string{
		"avaya-j179":       {"SET GMTOFFSET \"-7:00\"", "SET DAYLIGHT_SAVING_SETTING_MODE \"0\""},
		"panasonic-hdv230": {"LOCAL_TIME_ZONE_POSIX=\"MST7\""},
	} {
		m := c.Model(model)
		mac := macFor(m.VendorID)
		p := sampleProfile(model, mac, 1)
		p.TimeZone = "America/Vancouver"
		d, body := drivers[m.VendorID], ""
		for _, spec := range d.Files(m, mac) {
			r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac})
			if err != nil {
				t.Fatal(err)
			}
			body += string(r.Body)
		}
		for _, line := range want {
			if !strings.Contains(body, line) {
				t.Errorf("%s lacks %s", model, line)
			}
		}
		if strings.Contains(body, "DSTSTART") || strings.Contains(body, "PDT") {
			t.Errorf("%s changes the clock", model)
		}
	}
}
