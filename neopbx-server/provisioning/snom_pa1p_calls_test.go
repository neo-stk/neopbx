//go:build calls

package provisioning

import (
	"encoding/xml"
	"strings"
	"testing"
)

// TestASnomPA1PlusProvisionsAndRegisters walks a PA1+ on the MAC path as
// a desk phone does: snomPA1P-<MAC>.htm names its own file, which holds
// its account; the account registers through Asterisk and calls.
func TestASnomPA1PlusProvisionsAndRegisters(t *testing.T) {
	t.Parallel()
	e := startE2E(t)
	e.env.phone("000413aabb41", "snom-pa1p", "a1")
	cert := e.ca.device(t, "000413AABB41")
	pa1 := e.phone("Mozilla/4.0 (compatible; snomPA1P-SIP 10.1.226.13 1.1.5 000413AABB41 SXM:0 UXM:0 UXMC:0)", &cert)
	base, err := e.env.svc.MACURL(e.env.set)
	must(t, err)
	code, body := pa1.fetch(base + "snomPA1P-000413AABB41.htm")
	if code != 200 {
		t.Fatalf("the bootstrap file: %d\n%s", code, body)
	}
	var files struct {
		Files []struct {
			URL string `xml:"url,attr"`
		} `xml:"file"`
	}
	if err := xml.Unmarshal([]byte(body), &files); err != nil || len(files.Files) != 1 {
		t.Fatalf("the bootstrap file lists no file: %v\n%s", err, body)
	}
	code, body = pa1.fetch(files.Files[0].URL)
	if code != 200 {
		t.Fatalf("the own file: %d\n%s", code, body)
	}
	s := parseSnom(t, []byte(body))
	get := func(name string) string {
		v := s.settings(name)
		if len(v) == 0 {
			t.Fatalf("the file has no %s", name)
		}
		return v[0]
	}
	hostport, _, _ := strings.Cut(get("user_outbound"), ";transport=")
	alice := e.register(get("user_name"), get("user_pass"), hostport)
	e.callBob(alice)
	must(t, alice.Unregister(e.pbx.Context()))
}
