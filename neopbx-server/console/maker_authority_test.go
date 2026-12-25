package console

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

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

// Admin Home names the phones that get no settings since their certificate or its
// authority has ended, in one item: the maker's own gives way to it. One that got a
// file since is not among them. Beforehand it names the phones that still have a
// certificate of an authority this version has a newer one of (#3155).
func TestAdminHomeNamesThePhonesWhoseCertificateEnds(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, func(o *Options) { o.PhoneNotifier = &notified{} })
		owner := s.setup()
		head := defaultDepartment(t, owner)
		begin := s.clock.Now().UTC()
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		authority := func(serial int64, ends time.Time) *x509.Certificate {
			t.Helper()
			tmpl := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: "Algo stand-in CA"},
				NotBefore: begin, NotAfter: ends, IsCA: true, BasicConstraintsValid: true}
			der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
			if err != nil {
				t.Fatal(err)
			}
			c, err := x509.ParseCertificate(der)
			if err != nil {
				t.Fatal(err)
			}
			return c
		}
		ends := begin.AddDate(0, 6, 0)
		phones := s.srv.Phones()
		ids := map[string]string{}
		for number, p := range map[string][2]string{"201": {"00005e0053a1", "algo-8301"}, "202": {"00005e0053a2", "algo-8373"}, "203": {"00005e0053a3", "algo-8301"}} {
			dev, _ := storeDevice(t, owner, head, number)
			owner.stepUp(ownerPassword)
			ids[number] = owner.do("POST", "/api/phones", map[string]any{"mac": p[0], "model": p[1], "device_id": dev}).want(t, 201, p[1]).data()["id"].(string)
		}
		fetched := func(number string, at, ends time.Time) {
			t.Helper()
			if err := phones.Store.RecordPhoneFetch(t.Context(), ids[number], provisioning.LastFetch{At: at, Address: "192.0.2.7", Certified: !ends.IsZero(), CertificateEnds: ends}, ""); err != nil {
				t.Fatal(err)
			}
		}
		refused := func(number string, at time.Time, reason, certificate string) {
			t.Helper()
			if err := phones.Store.RecordFetch(t.Context(), provisioning.Fetch{At: at, PhoneID: ids[number], Address: "192.0.2.7", File: "cfg",
				Status: 404, Result: "refused", Reason: reason, Certificate: certificate}); err != nil {
				t.Fatal(err)
			}
		}
		home := func() (maker, ended map[string]any) {
			t.Helper()
			owner = s.login("olivia", ownerPassword, "192.0.2.10")
			data := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
			newSchemaCheck(t).want(data, "ConsoleHome")
			items := homeAttentionMap(t, data)
			return items[overview.AttentionMakerAuthority], items[overview.AttentionPhoneCertificateEnded]
		}
		detail := func(item map[string]any, name string) any {
			d, _ := item["details"].(map[string]any)
			return d[name]
		}
		fetched("201", begin, ends)
		fetched("202", begin, ends)
		fetched("203", begin, begin.AddDate(10, 0, 0)) // from the newer authority

		// The next authority is shipped already: the two of the earlier one are named
		phones.Catalog.Vendor("algo").UseClientCA(authority(2, begin.AddDate(10, 0, 0)))
		maker, ended := home()
		if maker == nil || ended != nil || maker["count"] != float64(2) || detail(maker, "newer") != "true" || !strings.HasPrefix(fmt.Sprint(detail(maker, "names")), "201 ") {
			t.Fatalf("beforehand: %v, %v", maker, ended)
		}

		// It has ended, 201 and 202 are refused, and 202 was let in again
		s.clock.Add(ends.Add(48 * time.Hour).Sub(s.clock.Now()))
		now := s.clock.Now().UTC()
		refused("201", now.Add(-2*time.Hour), provisioning.ReasonFirstContact, provisioning.CertAuthorityExpired)
		refused("202", now.Add(-2*time.Hour), provisioning.ReasonFirstContact, provisioning.CertExpired)
		fetched("202", now.Add(-time.Hour), time.Time{})
		// Refused for something else: not one of them
		refused("203", now.Add(-time.Hour), provisioning.ReasonCertRequired, provisioning.CertNone)
		maker, ended = home()
		if maker != nil || ended == nil || ended["count"] != float64(1) || ended["href"] != "/admin/devices/phones/"+ids["201"] || detail(ended, "required") != "false" {
			t.Fatalf("once refused: %v, %v", maker, ended)
		}

		// Without a newer authority the maker's item stands until phones are refused
		phones.Catalog.Vendor("algo").UseClientCA(authority(1, ends))
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"client_certificates": provisioning.CertificatesRequire}).want(t, 200, "require")
		if maker, ended = home(); maker != nil || detail(ended, "required") != "true" {
			t.Errorf("two items for one maker, or no word about Require: %v, %v", maker, ended)
		}
		fetched("201", now, time.Time{})
		if maker, ended = home(); ended != nil || maker == nil || detail(maker, "ended") != "true" || maker["count"] != float64(3) {
			t.Errorf("nobody refused any more: %v, %v", maker, ended)
		}
	})
}
