package provisioning

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// TestEverySnomFamilyFetchesThroughTheGuard: a phone of each Snom family
// and firmware line fetches its own file with the User-Agent its firmware
// sends, and the guard refuses a header that names another model, another
// MAC address, and an address it does not know once the window closed.
func TestEverySnomFamilyFetchesThroughTheGuard(t *testing.T) {
	for _, tc := range []struct{ model, ua string }{
		{"snom-d120", "Mozilla/4.0 (compatible; snomD120-SIP 10.1.64.14 1.1.5 000413AABB01 SXM:0 UXM:0 UXMC:0)"},
		{"snom-d315", "Mozilla/4.0 (compatible; snomD315-SIP 10.1.198.19 1.1.5 000413AABB01 SXM:0 UXM:1 UXMC:0)"},
		{"snom-d785", "Mozilla/4.0 (compatible; snomD785-SIP 10.1.226.13 1.1.5 000413AABB01 SXM:0 UXM:0 UXMC:0)"},
		{"snom-d815wb", "Mozilla/4.0 (compatible; snomD815WB-SIP 10.1.226.13 1.1.5 000413AABB01 SXM:0 UXM:0 UXMC:0)"},
		{"snom-d895m", "Mozilla/4.0 (compatible; snomD895M-SIP 10.1.226.13 1.1.5 000413AABB01 SXM:0 UXM:0 UXMC:0)"},
		{"snom-pa1p", "Mozilla/4.0 (compatible; snomPA1P-SIP 10.1.226.13 1.1.5 000413AABB01 SXM:0 UXM:0 UXMC:0)"},
		{"snom-sp800", "Mozilla/4.0 (compatible; snomSP800-SIP 10.1.226.13 1.1.5 000413AABB01 SXM:0 UXM:0 UXMC:0)"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			e := newTestEnv(t)
			ph := e.phone("000413aabb01", tc.model, "17")
			file := "snom-000413AABB01.xml"
			got := e.get(e.own(ph, file, tc.ua))
			if got.status != 200 || !strings.Contains(got.body, "<user_pass idx=\"1\" perm=\"R\">sip-pass-17</user_pass>") {
				t.Fatalf("own file: %d (%s)", got.status, e.lastFetch().Reason)
			}
			m := e.svc.Catalog.Model(tc.model)
			login := "<http_pass perm=\"R\">"
			if m.Vars["web_login"] == "webserver" {
				login = "<webserver_admin_password perm=\"R\">"
			}
			if !strings.Contains(got.body, login+"phone-admin-pw") {
				t.Errorf("the %s's admin login is not the one of its firmware line:\n%s", m.Name, got.body)
			}
			other := strings.Replace(tc.ua, "snom"+m.UserAgentModel+"-", "snomD385-", 1)
			if got := e.get(e.own(ph, file, other)); got.status != 404 || e.lastFetch().Reason != ReasonUserAgent {
				t.Errorf("another model's header: %d (%s)", got.status, e.lastFetch().Reason)
			}
			otherMAC := strings.Replace(tc.ua, "000413AABB01", "000413AABB02", 1)
			if got := e.get(e.own(ph, file, otherMAC)); got.status != 404 || e.lastFetch().Reason != ReasonMAC {
				t.Errorf("another MAC address: %d (%s)", got.status, e.lastFetch().Reason)
			}
			e.clock.Add(25 * time.Hour)
			req := e.own(ph, file, tc.ua)
			req.Address = "198.51.100.7"
			if got := e.get(req); got.status != 404 || e.lastFetch().Reason != ReasonFirstContact {
				t.Errorf("a new address after the window: %d (%s)", got.status, e.lastFetch().Reason)
			}
			if got := e.get(e.own(ph, file, tc.ua)); got.status != 200 {
				t.Errorf("its known address after the window: %d (%s)", got.status, e.lastFetch().Reason)
			}
		})
	}
}

var _ = readsFirmwareSettings("snom", func(t *testing.T, body []byte) []string {
	if !bytes.HasPrefix(bytes.TrimSpace(body), []byte("<")) {
		var out []string
		for _, s := range parseSnomVtech(t, body) {
			out = append(out, vtechGeneric(s.name))
		}
		return out
	}
	if d := parseSnomDECT(t, body); len(d) > 0 {
		var out []string
		for _, s := range d {
			out = append(out, s.name)
		}
		return out
	}
	s := parseSnom(t, body)
	var out []string
	for _, it := range s.Settings.Items {
		out = append(out, it.XMLName.Local)
	}
	if len(s.Keys) > 0 {
		out = append(out, "fkey")
	}
	if len(s.Certificates) > 0 {
		out = append(out, "certificate")
	}
	return out
})
