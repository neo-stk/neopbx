package console

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// Admin Home says from a year before a phone maker's shipped authority ends
// that the maker's device certificates cannot be checked after it (#3012),
// and only while phones of the maker are set up.
func TestAdminHomeWarnsBeforeAPhoneMakersAuthorityEnds(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, func(o *Options) { o.PhoneNotifier = &notified{} })
		owner := s.setup()
		head := defaultDepartment(t, owner)
		begin := s.clock.Now().UTC()
		ends := begin.AddDate(0, 13, 0)
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Algo stand-in CA"},
			NotBefore: begin, NotAfter: ends, IsCA: true, BasicConstraintsValid: true}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
		if err != nil {
			t.Fatal(err)
		}
		authority, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		catalog := s.srv.Phones().Catalog
		catalog.Vendor("algo").UseClientCA(authority)
		// Snom's ends on the same day and has no phone here
		catalog.Vendor("snom").UseClientCA(authority)
		for number, p := range map[string][2]string{"201": {"00005e0053a1", "algo-8301"}, "202": {"00005e0053a2", "algo-8373"}, "203": {"001565aabb01", "yealink-t54w"}} {
			dev, _ := storeDevice(t, owner, head, number)
			owner.stepUp(ownerPassword)
			owner.do("POST", "/api/phones", map[string]any{"mac": p[0], "model": p[1], "device_id": dev}).want(t, 201, p[1])
		}
		at := func(months, days int) map[string]any {
			t.Helper()
			s.clock.Add(ends.AddDate(0, months, days).Sub(s.clock.Now()))
			owner = s.login("olivia", ownerPassword, "192.0.2.10")
			home := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
			newSchemaCheck(t).want(home, "ConsoleHome")
			return homeAttentionMap(t, home)[overview.AttentionMakerAuthority]
		}
		if got := at(-13, 0); got != nil {
			t.Errorf("13 months before: %v", got)
		}
		got := at(-11, 0)
		if got == nil || got["severity"] != "warning" || got["count"] != float64(2) {
			t.Fatalf("11 months before: %v", got)
		}
		details := got["details"].(map[string]any)
		if details["maker"] != "Algo" || details["ends"] != ends.Truncate(1e9).Format("2006-01-02T15:04:05.000Z") || details["ended"] != "false" || details["required"] != "false" {
			t.Errorf("11 months before: %v", details)
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"client_certificates": provisioning.CertificatesRequire}).want(t, 200, "require")
		got = at(0, 1)
		if got == nil || got["count"] != float64(2) {
			t.Fatalf("the day after: %v", got)
		}
		if details = got["details"].(map[string]any); details["ended"] != "true" || details["required"] != "true" {
			t.Errorf("the day after: %v", details)
		}
	})
}
