package provisioning

import (
	"encoding/xml"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The documents name no User-Agent: this is the form the parser takes
const aleTestAgent = "ALE Myriad M5 2.14.17 00:00:5e:00:53:a1"

// aleSettings reads a settings file: id to value, ids in file order.
func aleSettings(t *testing.T, body []byte) (map[string]string, []string) {
	t.Helper()
	var doc struct {
		XMLName  xml.Name `xml:"settings"`
		Settings []struct {
			ID       string `xml:"id,attr"`
			Value    string `xml:"value,attr"`
			Override string `xml:"override,attr"`
		} `xml:"setting"`
	}
	if err := xml.Unmarshal(body, &doc); err != nil {
		t.Fatalf("%v\n%s", err, body)
	}
	out := map[string]string{}
	var ids []string
	for _, s := range doc.Settings {
		if _, dup := out[s.ID]; dup {
			t.Errorf("%s is written twice", s.ID)
		}
		if s.Override != "true" {
			t.Errorf("%s does not override", s.ID)
		}
		out[s.ID] = s.Value
		ids = append(ids, s.ID)
	}
	return out, ids
}

// The firmware line lists the guide's ids with every index as N
var aleIndex = regexp.MustCompile(`[0-9]+`)

var _ = readsFirmwareSettings("ale", func(t *testing.T, body []byte) []string {
	_, ids := aleSettings(t, body)
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = aleIndex.ReplaceAllString(id, "N")
	}
	return out
})

var _ = checksInjection("ale", injectionCheck{
	model: "ale-m5",
	read: func(t *testing.T, body []byte) map[string][]string {
		s, ids := aleSettings(t, body)
		out := map[string][]string{}
		for _, id := range ids {
			out[id] = []string{s[id]}
		}
		return out
	},
	unwritten: []string{"phonebook_name", "paging_label", "firmware_url"},
})

func TestAleSettingsFile(t *testing.T) {
	c, drivers := testDrivers(t)
	m := c.Model("ale-m5")
	mac := macFor("ale")
	p := richProfile(m, mac)
	p.Server.Transport, p.Server.SRTP, p.Server.Port = TransportTLS, SRTPRequired, 5061
	p.Codecs = []string{CodecG722, CodecOpus, CodecPCMA}
	p.TimeZone = "Europe/Berlin"
	p.Keys = []Key{
		{Index: 3, Kind: KeyBLF, Value: "202", Label: "Reception", Line: 2},
		{Index: 28, Kind: KeySpeedDial, Value: "+493023125000"},
	}
	d := drivers["ale"]
	spec := d.Files(m, mac)[0]
	if spec.Name != "config."+mac+".xml" || !spec.Secret {
		t.Fatalf("the file: %+v", spec)
	}
	r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := aleSettings(t, r.Body)
	for id, want := range map[string]string{
		"SipUserPhoneEnable1":             "true",
		"SIPGroup1DeviceUri":              p.Lines[0].User,
		"SIPGroup1AuthenticationPassword": p.Lines[0].Password,
		"SIPServer1Address":               p.Server.Host,
		"SIPServer1Port":                  "5061",
		"SIPGroup1TransportMode":          "2",
		"SIPGroup1SrtpWorkingMode":        "2",
		// G.722 and G.711 A-law by their RTP payload types; Opus is not
		// in the guide's list
		"SIPPreferredVocoder1":     "9;8",
		"SipUserPhoneEnable8":      "false",
		"SIPGroup8DeviceUri":       "",
		"PhoneProgKey1Type":        "60",
		"PhoneProgKey3Type":        "59",
		"PhoneProgKey3Account":     "2",
		"PhoneProgKey3Number":      "202",
		"PhoneProgKey3Label":       "Reception",
		"PhoneProgKey28Type":       "1",
		"PhoneProgKey28Number":     "+493023125000",
		"DmAdmcfgTimeZoneUtoffset": "+1:00",
		"DmAdmcfgTimeZoneLocation": "Paris",
	} {
		if got, ok := s[id]; !ok || got != want {
			t.Errorf("%s = %q (written %t), want %q", id, got, ok, want)
		}
	}
	if _, ok := s["SIPServer8Address"]; ok {
		t.Error("an unused account names a server")
	}
	if !strings.Contains(strings.Join(r.Warnings, "\n"), "has no codec opus") {
		t.Errorf("no warning for Opus: %v", r.Warnings)
	}

	p.Server.TLSMinVersion = "1.3"
	if _, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac}); err == nil {
		t.Error("TLS 1.3 was accepted")
	}
}

// TestAnAlePhoneFetchesThroughTheGuard: an M5 with its own URL typed in
// fetches its file over HTTPS; plain HTTP, another model's header,
// another MAC address and a new address after the window are refused,
// and the MAC path has nothing for it.
func TestAnAlePhoneFetchesThroughTheGuard(t *testing.T) {
	e := newTestEnv(t)
	mac := macFor("ale")
	ph := e.phone(mac, "ale-m5", "17")
	agent := strings.Replace(aleTestAgent, "00:00:5e:00:53:a1", FormatMAC(mac), 1)
	file := "config." + mac + ".xml"
	got := e.get(e.own(ph, file, agent))
	if got.status != 200 || !strings.Contains(got.body, `value="sip-pass-17"`) {
		t.Fatalf("own file: %d (%s)", got.status, e.lastFetch().Reason)
	}
	plain := e.own(ph, file, agent)
	plain.Secure = false
	if got := e.get(plain); got.status != 404 || e.lastFetch().Reason != ReasonNeedsHTTPS {
		t.Errorf("plain HTTP: %d (%s)", got.status, e.lastFetch().Reason)
	}
	if got := e.get(e.own(ph, file, strings.Replace(agent, "M5", "M7", 1))); got.status != 404 || e.lastFetch().Reason != ReasonUserAgent {
		t.Errorf("another model's header: %d (%s)", got.status, e.lastFetch().Reason)
	}
	if got := e.get(e.own(ph, file, strings.Replace(agent, FormatMAC(mac), "00:00:5e:00:53:09", 1))); got.status != 404 || e.lastFetch().Reason != ReasonMAC {
		t.Errorf("another MAC address: %d (%s)", got.status, e.lastFetch().Reason)
	}
	if got := e.get(PhoneRequest{File: file, UserAgent: agent, Secure: true}); got.status != 404 || strings.Contains(got.body, "sip-pass-17") {
		t.Errorf("the MAC path: %d", got.status)
	}
	e.clock.Add(25 * time.Hour)
	req := e.own(ph, file, agent)
	req.Address = "198.51.100.7"
	if got := e.get(req); got.status != 404 || e.lastFetch().Reason != ReasonFirstContact {
		t.Errorf("a new address after the window: %d (%s)", got.status, e.lastFetch().Reason)
	}
}

func TestAleUserAgents(t *testing.T) {
	_, drivers := testDrivers(t)
	for header, want := range map[string]UserAgent{
		aleTestAgent: {Model: "M5", Firmware: "2.14.17", MAC: "00005e0053a1"},
		"Alcatel-Lucent Enterprise M3/2.14.17.100": {Model: "M3", Firmware: "2.14.17.100"},
		"ALE M7":                       {Model: "M7"},
		"Yealink SIP-T54W 96.86.0.100": {},
		"ALE H6 2.14.17":               {},
	} {
		got, ok := drivers["ale"].ParseUserAgent(header)
		if ok != (want.Model != "") || got != want {
			t.Errorf("%q: %+v (%t), want %+v", header, got, ok, want)
		}
	}
}
