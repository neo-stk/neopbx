package provisioning

import (
	"encoding/xml"
	"regexp"
	"strings"
	"testing"
	"time"
)

// ciscoParameters reads a profile the way the guide lays it out: the
// voice parameters as children of <flat-profile>, the router part nested
// one or two levels in <router-configuration>. It returns name to values
// and the names in order.
func ciscoParameters(t *testing.T, body []byte) (map[string][]string, []string) {
	t.Helper()
	var root xmlNode
	if err := xml.Unmarshal(body, &root); err != nil {
		t.Fatalf("the profile is no XML: %v\n%s", err, body)
	}
	if root.XMLName.Local != "flat-profile" {
		t.Fatalf("the root is <%s>", root.XMLName.Local)
	}
	out := map[string][]string{}
	var order []string
	var walk func(n xmlNode)
	walk = func(n xmlNode) {
		for _, c := range n.Children {
			if len(c.Children) > 0 || c.XMLName.Local == "router-configuration" {
				order = append(order, c.XMLName.Local)
				walk(c)
				continue
			}
			out[c.XMLName.Local] = append(out[c.XMLName.Local], c.Text)
			order = append(order, c.XMLName.Local)
		}
	}
	walk(root)
	return out, order
}

var ciscoLineIndex = regexp.MustCompile(`_[0-9]+_$`)

var _ = readsFirmwareSettings("cisco", func(t *testing.T, body []byte) []string {
	_, order := ciscoParameters(t, body)
	var out []string
	for _, n := range order {
		if n == "router-configuration" {
			continue
		}
		out = append(out, ciscoLineIndex.ReplaceAllString(n, "_N_"))
	}
	return out
})

// An adapter has no line label, keys, phone book or paging
var _ = checksInjection("cisco", injectionCheck{
	model: "cisco-ata192",
	read: func(t *testing.T, body []byte) map[string][]string {
		p, _ := ciscoParameters(t, body)
		return p
	},
	unwritten: []string{"label", "key_label", "phonebook_name", "paging_label"},
})

func ciscoProfile(t *testing.T, change func(*Profile)) (map[string][]string, []string) {
	t.Helper()
	c, drivers := testDrivers(t)
	m := c.Model("cisco-ata192")
	mac := macFor("cisco")
	p := sampleProfile(m.ID, mac, 2)
	p.ProvisioningURL = "https://pbx.example.com/provisioning/7/TOKEN/cisco-$MA.xml"
	change(&p)
	d := drivers["cisco"]
	r, err := d.Render(d.Files(m, mac)[0], RenderInput{Profile: &p, Model: m, MAC: mac})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := ciscoParameters(t, r.Body)
	return s, r.Warnings
}

// TestCiscoATAProfile: port N's parameters with the suffix _N_, the proxy
// with its port, three codecs, SRTP only when required, the profile's own
// URL with the MAC address, and the router part for time, VLAN and the
// admin login.
func TestCiscoATAProfile(t *testing.T) {
	s, warnings := ciscoProfile(t, func(p *Profile) {
		p.Server.Transport, p.Server.Port, p.Server.SRTP = TransportTLS, 5061, SRTPRequired
		p.Codecs = []string{CodecOpus, CodecG722, CodecPCMA, CodecPCMU, CodecG729}
		p.Keys = nil
	})
	mac := macFor("cisco")
	for name, want := range map[string]string{
		"Profile_Rule":              "https://pbx.example.com/provisioning/7/TOKEN/cisco-" + mac + ".xml",
		"Resync_From_SIP":           "Yes",
		"Line_Enable_1_":            "Yes",
		"Proxy_1_":                  "pbx.example.com:5061",
		"SIP_Transport_1_":          "TLS",
		"User_ID_1_":                "dev-17",
		"Password_1_":               "sip-pass-17",
		"Preferred_Codec_1_":        "G722",
		"Second_Preferred_Codec_1_": "G711a",
		"Third_Preferred_Codec_1_":  "G711u",
		"Secure_Call_Setting_1_":    "Yes",
		"User_ID_2_":                "dev-18",
		"Time_Zone":                 "+01 2 2",
		"Time_Server":               "ntp1.example.com",
		"WAN_VLAN_Enable":           "1",
		"WAN_VLAN_ID":               "20",
		"Web_Login_Admin_Password":  "phone-admin-pw",
		"FAX_Enable_T38_1_":         "Yes",
		"FAX_Passthru_Method_1_":    "ReINVITE",
		"FAX_Passthru_Codec_1_":     "G711a",
	} {
		if got := s[name]; len(got) != 1 || got[0] != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if !strings.Contains(strings.Join(warnings, "\n"), "three codecs") {
		t.Errorf("no warning about the fourth codec: %v", warnings)
	}

	// Optional SRTP is no secure call; a single line leaves port 2 off
	// without its password
	s, warnings = ciscoProfile(t, func(p *Profile) {
		p.Server.SRTP = SRTPOptional
		p.Lines = p.Lines[:1]
		p.Keys = nil
	})
	for name, want := range map[string]string{"Secure_Call_Setting_1_": "No", "Line_Enable_2_": "No", "Password_2_": ""} {
		if got := s[name]; len(got) != 1 || got[0] != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if _, ok := s["User_ID_2_"]; ok {
		t.Error("the unused port names a login")
	}
	if !strings.Contains(strings.Join(warnings, "\n"), "*18") {
		t.Errorf("no warning about optional SRTP: %v", warnings)
	}
}

// TestACiscoATAFetchesThroughTheGuard: there is no MAC path; the adapter's
// own file goes to its own header, and to a known address only once the
// window closed. The header names no MAC address.
func TestACiscoATAFetchesThroughTheGuard(t *testing.T) {
	e := newTestEnv(t)
	mac := macFor("cisco")
	ph := e.phone(mac, "cisco-ata192", "17")
	url, err := e.svc.PhoneURL(e.set, ph)
	if err != nil || !strings.HasSuffix(url, "/cisco-$MA.xml") {
		t.Fatalf("the URL to type in: %s %v", url, err)
	}
	ua := "Cisco/ATA192-MPP-11-1-0MPP-16(FCH2118DGQP)"
	if got := e.get(PhoneRequest{File: "ata192.cfg", UserAgent: ua, Secure: true}); got.status != 404 {
		t.Errorf("the factory file on the MAC path: %d", got.status)
	}
	file := "cisco-" + mac + ".xml"
	own := e.get(e.own(ph, file, ua))
	if own.status != 200 || !strings.Contains(own.body, "<Password_1_ ua=\"na\">sip-pass-17</Password_1_>") {
		t.Fatalf("own file: %d (%s)", own.status, e.lastFetch().Reason)
	}
	if got := e.get(e.own(ph, file, strings.Replace(ua, "ATA192", "ATA191", 1))); got.status != 404 || e.lastFetch().Reason != ReasonUserAgent {
		t.Errorf("an ATA 191's header: %d (%s)", got.status, e.lastFetch().Reason)
	}
	e.clock.Add(25 * time.Hour)
	late := e.own(ph, file, ua)
	late.Address = "198.51.100.7"
	if got := e.get(late); got.status != 404 || e.lastFetch().Reason != ReasonFirstContact {
		t.Errorf("a new address after the window: %d (%s)", got.status, e.lastFetch().Reason)
	}
}

func TestCiscoATAUserAgents(t *testing.T) {
	_, drivers := testDrivers(t)
	for header, want := range map[string]UserAgent{
		"Cisco/ATA192-MPP-11-1-0MPP-16(FCH2118DGQP)": {Model: "ATA192-MPP", Firmware: "11-1-0MPP-16"},
		"Cisco/ATA191-MPP-11-2-1MPP-810":             {Model: "ATA191-MPP", Firmware: "11-2-1MPP-810"},
	} {
		got, ok := drivers["cisco"].ParseUserAgent(header)
		if !ok || got != want {
			t.Errorf("%q: %+v (%t), want %+v", header, got, ok, want)
		}
	}
	if _, ok := drivers["cisco"].ParseUserAgent("Cisco/SPA112-1.4.1"); ok {
		t.Error("an SPA112 was read as an ATA 19x")
	}
}
