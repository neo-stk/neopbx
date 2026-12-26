package provisioning

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

var algoLine = regexp.MustCompile(`^([a-z][a-z0-9_]*(?:\.[a-z0-9_]+)+) = (.*)$`)

// algoParameters reads an Algo file: whole-line # comments and
// `parameter = value` lines.
func algoParameters(t *testing.T, body []byte) (map[string][]string, []string) {
	t.Helper()
	out := map[string][]string{}
	var order []string
	for i, l := range strings.Split(strings.TrimSuffix(string(body), "\n"), "\n") {
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		m := algoLine.FindStringSubmatch(l)
		if m == nil {
			t.Fatalf("line %d is not parameter = value: %q", i+1, l)
		}
		if len(out[m[1]]) > 0 {
			t.Errorf("%s is written twice", m[1])
		}
		out[m[1]] = append(out[m[1]], m[2])
		order = append(order, m[1])
	}
	return out, order
}

var _ = readsFirmwareSettings("algo", func(t *testing.T, body []byte) []string {
	_, order := algoParameters(t, body)
	return order
})

// A paging adapter has no line label, keys, phone book or paging zones
// NeoPBX sets
var _ = checksInjection("algo", injectionCheck{
	model: "algo-8301",
	read: func(t *testing.T, body []byte) map[string][]string {
		p, _ := algoParameters(t, body)
		return p
	},
	unwritten: []string{"label", "key_label", "phonebook_name", "paging_label", "firmware_url"},
})

func algoUnitFile(t *testing.T, model string, change func(*Profile)) (map[string][]string, []string) {
	t.Helper()
	c, drivers := testDrivers(t)
	m := c.Model(model)
	mac := macFor("algo")
	p := sampleProfile(m.ID, mac, 2)
	p.ProvisioningURL = "https://pbx.example.com:8443/provisioning/7/TOKEN/"
	p.Keys = nil
	change(&p)
	d := drivers["algo"]
	files := d.Files(m, mac)
	r, err := d.Render(files[len(files)-1], RenderInput{Profile: &p, Model: m, MAC: mac})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := algoParameters(t, r.Body)
	return s, r.Warnings
}

// TestAnAlgoPagingAdapterFile: line 1 is the page extension, line 2 the
// ring extension on the 8301 (the 8373 has none), SRTP and transport as
// asked, the unit's own folder for later fetches, and check-sync without
// a reboot unless the file changed.
func TestAnAlgoPagingAdapterFile(t *testing.T) {
	s, _ := algoUnitFile(t, "algo-8301", func(p *Profile) {
		p.Server.Transport, p.Server.Port, p.Server.SRTP = TransportTLS, 5061, SRTPRequired
		p.Codecs = []string{CodecPCMU}
	})
	algoWant(t, s, map[string]string{
		"prov.server.static":    "pbx.example.com:8443",
		"prov.download.cfgpath": "provisioning/7/TOKEN",
		"prov.download.method":  "https",
		"sip.interop.checksync": "conditional-reboot",
		"sip.proxy":             "pbx.example.com:5061",
		"sip.transp":            "tls",
		"sip.srtp":              "savp",
		"audio.codec.g722":      "0",
		"sip.u1.user":           "dev-17",
		"sip.u1.pwd":            "sip-pass-17",
		"sip.detect.mode":       "1",
		"sip.alert1.user":       "dev-18",
		"sip.alert1.pwd":        "sip-pass-18",
		"admin.timezone":        "Europe/Berlin",
	})
	s, _ = algoUnitFile(t, "algo-8301", func(p *Profile) {
		p.Lines = p.Lines[:1]
		p.TimeZone = "America/Chicago"
	})
	algoWant(t, s, map[string]string{"sip.detect.mode": "0", "admin.timezone": "US/Central"})
	if _, ok := s["sip.alert1.user"]; ok {
		t.Error("a ring extension without a second line")
	}
	s, _ = algoUnitFile(t, "algo-8373", func(p *Profile) { p.Lines = p.Lines[:1] })
	if _, ok := s["sip.detect.mode"]; ok {
		t.Error("the 8373 gets the ring mode it does not have")
	}
}

// TestAnAlgoUnitOnTheMACPath: algop8301.conf, which would set a unit to the
// factory values, is not there; algom<MAC>.conf on the MAC path names the unit's own folder over HTTPS
// and holds no login; the own file goes to its header only.
func TestAnAlgoUnitOnTheMACPath(t *testing.T) {
	e := newTestEnv(t)
	mac := macFor("algo")
	ph := e.phone(mac, "algo-8301", "17")
	ua := "Algo 8301 5.5"
	if got := e.get(PhoneRequest{File: "algop8301.conf", UserAgent: ua, Secure: true}); got.status != 404 {
		t.Fatalf("algop8301.conf: %d\n%s", got.status, got.body)
	}
	file := "algom" + strings.ToUpper(mac) + ".conf"
	got := e.get(PhoneRequest{File: file, UserAgent: ua, Secure: true})
	if got.status != 200 || strings.Contains(got.body, "sip.") {
		t.Fatalf("the MAC file: %d (%s)\n%s", got.status, e.lastFetch().Reason, got.body)
	}
	s, _ := algoParameters(t, []byte(got.body))
	algoWant(t, s, map[string]string{
		"prov.server.static":    "pbx.example.com",
		"prov.download.cfgpath": "provisioning/" + ph.ID + "/" + e.svc.Tokens.For(ph.ID, ph.TokenGeneration),
		"prov.download.method":  "https",
	})
	own := e.get(e.own(ph, file, ua))
	if own.status != 200 || !strings.Contains(own.body, "sip.u1.pwd = sip-pass-17") {
		t.Fatalf("own file: %d (%s)", own.status, e.lastFetch().Reason)
	}
	if got := e.get(e.own(ph, file, "Algo 8305 5.5")); got.status != 404 || e.lastFetch().Reason != ReasonUserAgent {
		t.Errorf("an 8305's header: %d (%s)", got.status, e.lastFetch().Reason)
	}
	e.clock.Add(25 * time.Hour)
	late := e.own(ph, file, ua)
	late.Address = "198.51.100.7"
	if got := e.get(late); got.status != 404 || e.lastFetch().Reason != ReasonFirstContact {
		t.Errorf("a new address after the window: %d (%s)", got.status, e.lastFetch().Reason)
	}
}

func TestAlgoUserAgents(t *testing.T) {
	_, drivers := testDrivers(t)
	for header, want := range map[string]UserAgent{
		"Algo 8301 5.5":                {Model: "8301", Firmware: "5.5"},
		"Algo-8373/5.3.4 0022EE0A1B2C": {Model: "8373", Firmware: "5.3.4", MAC: "0022ee0a1b2c"},
	} {
		got, ok := drivers["algo"].ParseUserAgent(header)
		if !ok || got != want {
			t.Errorf("%q: %+v (%t), want %+v", header, got, ok, want)
		}
	}
}

func algoWant(t *testing.T, s map[string][]string, want map[string]string) {
	t.Helper()
	for name, v := range want {
		if got := s[name]; len(got) != 1 || got[0] != v {
			t.Errorf("%s = %q, want %q", name, got, v)
		}
	}
}
