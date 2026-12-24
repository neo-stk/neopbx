package provisioning

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

type vtechSetting struct{ name, value string }

var vtechLine = regexp.MustCompile(`^([a-z0-9_]+(?:\.[a-z0-9_]+)+) = (.*)$`)

// parseSnomVtech reads a C620 file the way its manual lays it out: a
// "# " comment, an empty line, or "<module>.<setting> = <value>".
func parseSnomVtech(t *testing.T, body []byte) []vtechSetting {
	t.Helper()
	var out []vtechSetting
	seen := map[string]bool{}
	for i, l := range strings.Split(strings.TrimSuffix(string(body), "\n"), "\n") {
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		m := vtechLine.FindStringSubmatch(l)
		if m == nil {
			t.Fatalf("line %d is not name = value: %q", i+1, l)
		}
		if seen[m[1]] {
			t.Errorf("%s is written twice", m[1])
		}
		seen[m[1]] = true
		out = append(out, vtechSetting{m[1], m[2]})
	}
	return out
}

func vtechValues(t *testing.T, body []byte) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, s := range parseSnomVtech(t, body) {
		out[s.name] = append(out[s.name], s.value)
	}
	return out
}

var (
	vtechAccountIndex = regexp.MustCompile(`^sip_account\.[0-9]+\.`)
	vtechCodecIndex   = regexp.MustCompile(`\.codec_priority\.[0-9]+$`)
)

// vtechGeneric writes a setting the way the manual names it: account x,
// codec n.
func vtechGeneric(name string) string {
	name = vtechAccountIndex.ReplaceAllString(name, "sip_account.x.")
	name = regexp.MustCompile(`^(file\.(?:sips\.trusted\.)?certificate\.)[0-9]+`).ReplaceAllString(name, "${1}x")
	return vtechCodecIndex.ReplaceAllString(name, ".codec_priority.n")
}

func vtechFile(t *testing.T, p Profile) (map[string][]string, []string) {
	t.Helper()
	c, drivers := testDrivers(t)
	m := c.Model("snom-c620")
	mac := macFor("snom")
	r, err := drivers["snom"].Render(drivers["snom"].Files(m, mac)[0], RenderInput{Profile: &p, Model: m, MAC: mac})
	if err != nil {
		t.Fatal(err)
	}
	return vtechValues(t, r.Body), r.Warnings
}

// TestSnomC620ConfigurationFile: the C620's accounts, its own URL with the
// MAC address filled in, the codecs in order, and the unused account off
// with its password cleared.
func TestSnomC620ConfigurationFile(t *testing.T) {
	p := sampleProfile("snom-c620", macFor("snom"), 2)
	p.Server.Transport, p.Server.Port, p.Server.SRTP = TransportTLS, 5061, SRTPOptional
	p.Codecs = []string{CodecOpus, CodecG722, CodecPCMA}
	p.ProvisioningURL = "https://pbx.example.com/provisioning/7/TOKEN/snom-{mac}.xml"
	p.Keys = nil
	p.ResyncMinutes = 30
	s, warnings := vtechFile(t, p)
	for key, want := range map[string]string{
		"provisioning.server_address":                  "https://pbx.example.com/provisioning/7/TOKEN/snom-000413AABB01.xml",
		"provisioning.remote_check_sync_enable":        "1",
		"provisioning.resync_time":                     "60",
		"sip_account.1.user_id":                        "dev-17",
		"sip_account.1.authentication_access_password": "sip-pass-17",
		"sip_account.1.transport_mode":                 "tls",
		"sip_account.1.primary_sip_server_port":        "5061",
		"sip_account.1.voice_encryption_enable":        "1",
		"sip_account.1.codec_priority.1":               "g722",
		"sip_account.1.codec_priority.2":               "g711a",
		"sip_account.1.access_code_retrieve_voicemail": "*97",
		"sip_account.1.mwi_enable":                     "1",
		"sip_account.2.user_id":                        "dev-18",
		"sip_account.2.mwi_enable":                     "0",
		"sip_account.3.sip_account_enable":             "0",
		"sip_account.3.authentication_access_password": "%NULL",
		"time_date.selected_timezone":                  "Europe/Berlin",
		"user_pref.web_language":                       "de",
	} {
		if got := s[key]; len(got) != 1 || got[0] != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if _, ok := s["sip_account.1.codec_priority.3"]; ok {
		t.Error("a third codec was written: Opus is not the C620's")
	}
	if _, ok := s["sip_account.3.user_id"]; ok {
		t.Error("the unused account names a login")
	}
	if !strings.Contains(strings.Join(warnings, "\n"), "60 minutes") {
		t.Errorf("no warning about the shortest check: %v", warnings)
	}
}

// TestSnomC620RefusesWhatALineCannotCarry: a password with spaces at its
// ends, or %NULL, would not reach the phone as written.
func TestSnomC620RefusesWhatALineCannotCarry(t *testing.T) {
	c, drivers := testDrivers(t)
	m := c.Model("snom-c620")
	mac := macFor("snom")
	for _, bad := range []string{" pass", "pass ", "%NULL", "%null"} {
		p := sampleProfile(m.ID, mac, 1)
		p.Lines[0].Password = bad
		if !refusedByDriver(drivers["snom"], m, mac, p) {
			t.Errorf("the password %q was written", bad)
		}
	}
	p := sampleProfile(m.ID, mac, 1)
	p.AdminPassword = "sixteen-chars-xx"
	if !refusedByDriver(drivers["snom"], m, mac, p) {
		t.Error("an admin password of 16 characters was written")
	}
}

// TestASnomC620FetchesThroughTheGuard: on the MAC path both names the
// manual gives lead to the C620's own file, the general names are empty,
// and its own file goes to its own header and address only.
func TestASnomC620FetchesThroughTheGuard(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("000413aabb01", "snom-c620", "17")
	ua := "snomC620/1.0.5.17 (MAC=000413AABB01)"
	for _, name := range []string{"snomC620.htm", "C620.cfg"} {
		if got := e.get(PhoneRequest{File: name, UserAgent: ua, Secure: true}); got.status != 200 || strings.Contains(got.body, "=") {
			t.Errorf("%s: %d\n%s", name, got.status, got.body)
		}
	}
	for _, name := range []string{"snomC620-000413AABB01.htm", "C620_000413AABB01.cfg"} {
		got := e.get(PhoneRequest{File: name, UserAgent: ua, Secure: true})
		s := vtechValues(t, []byte(got.body))
		if got.status != 200 || !strings.HasPrefix(one(t, s, "provisioning.server_address"), "https://pbx.example.com/provisioning/"+ph.ID+"/") || strings.Contains(got.body, "sip-pass") {
			t.Fatalf("%s: %d (%s)\n%s", name, got.status, e.lastFetch().Reason, got.body)
		}
	}
	file := "snom-000413AABB01.xml"
	own := e.get(e.own(ph, file, ua))
	if own.status != 200 || one(t, vtechValues(t, []byte(own.body)), "sip_account.1.authentication_access_password") != "sip-pass-17" {
		t.Fatalf("own file: %d (%s)", own.status, e.lastFetch().Reason)
	}
	if got := e.get(e.own(ph, file, "Mozilla/4.0 (compatible; snomD385-SIP 10.1.159.12 1.1.5 000413AABB01 SXM:0 UXM:0 UXMC:0)")); got.status != 404 || e.lastFetch().Reason != ReasonUserAgent {
		t.Errorf("a desk phone's header: %d (%s)", got.status, e.lastFetch().Reason)
	}
	if got := e.get(e.own(ph, file, strings.Replace(ua, "BB01", "BB02", 1))); got.status != 404 || e.lastFetch().Reason != ReasonMAC {
		t.Errorf("another MAC address: %d (%s)", got.status, e.lastFetch().Reason)
	}
	e.clock.Add(25 * time.Hour)
	late := e.own(ph, file, ua)
	late.Address = "198.51.100.7"
	if got := e.get(late); got.status != 404 || e.lastFetch().Reason != ReasonFirstContact {
		t.Errorf("a new address after the window: %d (%s)", got.status, e.lastFetch().Reason)
	}
}

// The C620's free text goes through the same injections as the desk
// phones' (TestInjectedValuesAreRefusedOrWrittenIntact checks the D385)
func TestSnomC620FileKeepsInjectedValuesIntact(t *testing.T) {
	c, drivers := testDrivers(t)
	m := c.Model("snom-c620")
	d := drivers["snom"]
	mac := macFor("snom")
	fields := map[string]func(p *Profile, v string){
		"label":          func(p *Profile, v string) { p.Lines[0].Label = v },
		"display_name":   func(p *Profile, v string) { p.Lines[0].DisplayName = v },
		"password":       func(p *Profile, v string) { p.Lines[0].Password = v },
		"admin_password": func(p *Profile, v string) { p.AdminPassword = v },
	}
	read := func(t *testing.T, body []byte) map[string][]string { return vtechValues(t, body) }
	want := structure(t, d, m, mac, sampleProfile(m.ID, mac, 1), read)
	for name, set := range fields {
		for _, inj := range injections {
			p := sampleProfile(m.ID, mac, 1)
			set(&p, inj)
			if err := p.Validate(); err != nil || refusedByDriver(d, m, mac, p) {
				continue
			}
			got, values := structureAndValues(t, d, m, mac, p, read)
			if got != want {
				t.Errorf("%s with %q changed the file's structure:\n%s", name, inj, lineDiff(want, got))
			}
			if !values[inj] {
				t.Errorf("%s with %q: the value did not come back intact", name, inj)
			}
		}
	}
}

func TestSnomC620UserAgent(t *testing.T) {
	_, drivers := testDrivers(t)
	got, ok := drivers["snom"].ParseUserAgent("snomC620/1.0.5.17 (MAC=000413BB0634)")
	if want := (UserAgent{Model: "C620", Firmware: "1.0.5.17", MAC: "000413bb0634"}); !ok || got != want {
		t.Errorf("%+v (%t), want %+v", got, ok, want)
	}
}
