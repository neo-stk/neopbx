package provisioning

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5"
	"crypto/x509"
	"encoding/hex"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
)

// changeOf are the certificates of a change: from the first authority to the
// second one, each public or not.
func changeOf(t *testing.T, fromPublic, toPublic bool) (now, next certs.Trust) {
	t.Helper()
	list := testAuthorities(t, 3)
	// The third is the successor of the server's own
	now = certs.Trust{Public: fromPublic, Authorities: list[:1]}
	if !fromPublic {
		now.Authorities = []*x509.Certificate{list[0], list[2]}
	}
	return now, certs.Trust{Public: toPublic, Authorities: list[1:2]}
}

// Every model, with each kind of change: a phone that took its files while
// the next certificate waits is ready for it, or the page says why it never
// is (#2986, #2992).
func TestEveryModelIsReadyBeforeTheCertificateChanges(t *testing.T) {
	c, _ := testDrivers(t)
	onePlace := map[string]bool{"grandstream-gac2570": true, "snom-c520": true}
	for _, v := range c.Vendors() {
		for _, m := range v.Models {
			t.Run(m.ID, func(t *testing.T) {
				t.Parallel()
				for name, ch := range map[string][2]bool{"own to public": {false, true}, "public to own": {true, false}, "own to a company's": {false, false}, "public to public": {true, true}} {
					now, next := changeOf(t, ch[0], ch[1])
					s := &Service{Catalog: c, Tokens: NewTokens("test"), Trust: func() certs.Trust { return now }}
					set := Settings{BaseURL: "https://pbx.example.com", OwnHTTPS: true}
					ph := FetchedPhone{Phone: Phone{ID: "7", Model: m.ID, LastFetch: &LastFetch{Hosts: []string{"pbx.example.com"}}}, OverTLS: true}
					took := func() {
						trust := s.phoneTrust(set, ph.Phone, true)
						ph.LastFetch.Authorities = trust.fingerprints(m)
					}
					took()
					before := s.takes(set, ph, m, next, true)
					now.Next = &next
					asks := s.Behind(set, ph)
					took()
					after := s.takes(set, ph, m, next, true)

					alone := m.VendorID == "panasonic" || onePlace[m.ID]
					way := AuthorityWay(m)
					want := AuthorityFine
					switch {
					case next.Public && !checksGivenOnly(m):
					case way == AuthorityByHand:
						want = AuthorityNever
					case alone && (!now.Public || checksGivenOnly(m)):
						want = AuthorityOnePlace
					}
					if after != want {
						t.Errorf("%s: once it took its files the phone is %q, want %q", name, after, want)
					}
					if needs := !(next.Public && !checksGivenOnly(m)) && !(way == AuthorityCheckOff && !now.Public); needs == (before == AuthorityFine) {
						t.Errorf("%s: before it took them the phone was %q", name, before)
					}
					if want == AuthorityFine && asks != (before == AuthorityWaits) {
						t.Errorf("%s: the server asks the phone to fetch: %v, but it is %q", name, asks, before)
					}
					// What was in use keeps its place through the change
					if got := s.takes(set, ph, m, now, false); got == AuthorityWaits {
						t.Errorf("%s: the phone lost the authority of the certificate in use", name)
					}
				}
			})
		}
	}
}

// A model that is asked for the next certificate while the server's own
// authority has a successor holds the next one's, not the successor's.
func TestTheNextCertificateComesBeforeASuccessor(t *testing.T) {
	c, _ := testDrivers(t)
	now, next := changeOf(t, false, false)
	now.Next = &next
	s := &Service{Catalog: c, Tokens: NewTokens("test"), Trust: func() certs.Trust { return now }}
	got := s.phoneTrust(Settings{BaseURL: "https://pbx.example.com", OwnHTTPS: true}, Phone{ID: "7", Model: "grandstream-grp2614"}, true)
	if want := []string{certs.Fingerprint(now.Authorities[0]), certs.Fingerprint(next.Authorities[0])}; !slices.Equal(got.fingerprints(c.Model("grandstream-grp2614")), want) {
		t.Errorf("the phone holds %v, want %v", got.fingerprints(c.Model("grandstream-grp2614")), want)
	}
}

// A new host name: a phone that was given the old one keeps it while the
// certificate names that one alone, and moves once it names the new one.
func TestAPhoneKeepsItsHostUntilTheCertificateNamesTheNewOne(t *testing.T) {
	e := newTestEnv(t)
	named := func(hosts ...string) func() certs.Trust {
		b, err := certs.NewStore(t.TempDir()).SelfSigned(hosts[0], e.svc.now(), hosts[1:]...)
		if err != nil {
			t.Fatal(err)
		}
		return func() certs.Trust { return certs.Trust{Authorities: testAuthorities(t, 1), Leaf: b.TLS.Leaf} }
	}
	e.svc.Trust, e.set.OwnHTTPS = named("pbx.example.com"), true
	e.store.AddDevice(Device{ID: "17", DepartmentID: 1, Username: "dev-17", Password: "sip-pass-17", Name: "Anna Fischer", Extension: "201", Enabled: true, Transport: TransportTLS})
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	fetch := func() string {
		t.Helper()
		got := e.get(e.own(e.reload(ph.ID), "y000000000096.cfg", yealinkUAStr))
		if got.status != 200 {
			t.Fatalf("%d (%s)", got.status, e.lastFetch().Reason)
		}
		return got.body
	}
	fetch()
	if got := e.reload(ph.ID).LastFetch.Hosts; !slices.Equal(got, []string{"pbx.example.com"}) {
		t.Fatalf("the phone's hosts: %v", got)
	}
	e.set.BaseURL = "https://new.example.com"
	if body := fetch(); strings.Contains(body, "new.example.com") || !strings.Contains(body, "https://pbx.example.com/") {
		t.Error("the phone is sent to a host whose certificate does not name it")
	}
	next := named("new.example.com")()
	if _, why, err := e.svc.Lacking(context.Background(), next); err != nil || !slices.Equal(why, []string{AuthorityWaits}) {
		t.Errorf("before it has the authority: %v, %v", why, err)
	}
	if got := e.get(e.own(e.reload(ph.ID), AuthorityFile, "curl")); got.status != 200 {
		t.Fatal(got.status)
	}
	if _, why, err := e.svc.Lacking(context.Background(), next); err != nil || !slices.Equal(why, []string{AuthorityHost}) {
		t.Errorf("a certificate without the phone's host: %v, %v", why, err)
	}
	if hosts, err := e.svc.Hosts(context.Background()); err != nil || !slices.Equal(hosts, []string{"pbx.example.com"}) {
		t.Errorf("the names phones use: %v, %v", hosts, err)
	}

	e.svc.Trust = named("new.example.com", "pbx.example.com")
	if stands := (FetchedPhone{Phone: e.reload(ph.ID), OverTLS: true}); !e.svc.Behind(e.set, stands) {
		t.Error("the server does not ask the phone to move")
	}
	if body := fetch(); !strings.Contains(body, "https://new.example.com/") || strings.Contains(body, "pbx.example.com") {
		t.Error("the phone does not move to the new host")
	}
	if got := e.reload(ph.ID); !slices.Equal(got.LastFetch.Hosts, []string{"new.example.com"}) || e.svc.Behind(e.set, FetchedPhone{Phone: got, OverTLS: true}) {
		t.Errorf("after the move: hosts %v", got.LastFetch.Hosts)
	}

	// Another host for SIP, whether the phone runs over TLS now or not: it is
	// asked once
	e.set.SIPHost = "pbx.example.com"
	fetch()
	for _, tls := range []bool{true, false} {
		if e.svc.Behind(e.set, FetchedPhone{Phone: e.reload(ph.ID), OverTLS: tls}) {
			t.Errorf("over TLS %v: a phone that has its files is asked again", tls)
		}
	}
	// A name the certificate in use lacks too holds nothing back
	e.svc.Trust = named("new.example.com")
	if _, why, _ := e.svc.Lacking(context.Background(), named("new.example.com")()); slices.Contains(why, AuthorityHost) {
		t.Error("a name no certificate has holds the next one back")
	}
}

// Phones that fetched before the server remembered their hosts get the ones
// of now, and a later change finds them.
func TestTheHostsOfPhonesFromBeforeAreNoted(t *testing.T) {
	ctx := context.Background()
	e := newTestEnv(t)
	e.set.OwnHTTPS = true
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	if err := e.store.RecordPhoneFetch(ctx, ph.ID, LastFetch{At: e.svc.now()}, ""); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"pbx.example.com", "pbx.example.com"} {
		if err := e.svc.NoteHosts(ctx); err != nil {
			t.Fatal(err)
		}
		if got := e.reload(ph.ID).LastFetch.Hosts; !slices.Equal(got, []string{want}) {
			t.Errorf("noted %v, want %s", got, want)
		}
		e.set.BaseURL = "https://new.example.com"
	}
}

// A phone that refuses the server already holds the next certificate back for
// nobody: here the chosen certificate ended, and the server's own stands in.
func TestAPhoneThatRefusesTheServerHoldsNothingBack(t *testing.T) {
	ctx := context.Background()
	e := newTestEnv(t)
	list := testAuthorities(t, 3)
	trust := certs.Trust{Public: true, Authorities: list[:1]}
	e.svc.Trust, e.set.OwnHTTPS = func() certs.Trust { return trust }, true
	ph := e.phone("00005e0053b0", "mitel-6930", "17")
	if err := e.store.RecordPhoneFetch(ctx, ph.ID, LastFetch{At: e.svc.now(), Authorities: []string{certs.Fingerprint(list[0])}}, ""); err != nil {
		t.Fatal(err)
	}
	next := certs.Trust{Public: true, Authorities: list[1:2]}
	lacking := func() int {
		t.Helper()
		phones, _, err := e.svc.Lacking(ctx, next)
		if err != nil {
			t.Fatal(err)
		}
		return len(phones)
	}
	if got := lacking(); got != 1 {
		t.Errorf("while the phone takes the server, %d phones hold the change back", got)
	}
	for name, now := range map[string]certs.Trust{"another authority's": {Authorities: list[2:]}, "a stand-in": {StandIn: true}} {
		if trust = now; lacking() != 0 {
			t.Errorf("%s certificate is in use, which the phone refuses, and it holds the next one back", name)
		}
	}
}

// Panasonic and the Snom C520 and C620 come with their check off. It goes on
// with the file after the one that gave them the authority (#2987).
func TestAPhoneChecksTheServerOnceItHasTheAuthority(t *testing.T) {
	for _, tc := range []struct{ model, mac, ua, file, authority, fetch, sip, on string }{
		{"panasonic-hdv230", "00005e0053e5", panasonicTestAgent, "Config00005e0053e5.cfg", AuthorityFile, "HTTP_SSL_VERIFY", "SIP_TLS_VERIFY_1", "2"},
		{"snom-c620", "000413aabb06", "snomC620/1.0.5.17 (MAC=000413AABB06)", "snom-000413AABB06.xml", "neopbx-ca-1.pem", "provisioning.check_trusted_certificate", "sip_account.1.check_trusted_certificate", "1"},
		{"snom-c520", "000413aabb07", "snomC520/1.1.6 (MAC=000413AABB07)", "snom-000413AABB07.xml", AuthorityFile, "provisioning.check_trusted_certificate", "sip_account.1.check_trusted_certificate", "1"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			e := newTestEnv(t)
			trust := certs.Trust{Public: true, Authorities: testAuthorities(t, 1)}
			e.svc.Trust, e.set.OwnHTTPS = func() certs.Trust { return trust }, true
			e.store.AddDevice(Device{ID: "17", DepartmentID: 1, Username: "dev-17", Password: "sip-pass-17", Name: "Anna Fischer", Extension: "201", Enabled: true, Transport: TransportTLS})
			ph := e.phone(tc.mac, tc.model, "17")
			get := func(file string) string {
				t.Helper()
				got := e.get(e.own(e.reload(ph.ID), file, tc.ua))
				if got.status != 200 {
					t.Fatalf("%s: %d (%s)", file, got.status, e.lastFetch().Reason)
				}
				return got.body
			}
			checks := func(want ...string) {
				t.Helper()
				body := get(tc.file)
				if !strings.Contains(body, tc.authority) {
					t.Error("the file does not name the authority")
				}
				for _, name := range []string{tc.fetch, tc.sip} {
					if got := settingValues(body, name); !slices.Equal(got, want) {
						t.Errorf("%s is %v, want %v", name, got, want)
					}
				}
			}
			behind := func() bool { return e.svc.Behind(e.set, FetchedPhone{Phone: e.reload(ph.ID), OverTLS: true}) }
			checks()
			get(tc.authority)
			if !behind() {
				t.Error("the server does not ask the phone for the file that turns the check on")
			}
			checks(tc.on)
			// It loads the authority again with every file
			if get(tc.authority); behind() {
				t.Error("a phone that has everything is asked again")
			}
			checks(tc.on)
		})
	}
}

// An Algo unit loads the authorities as a ZIP file after a restart. Its check
// goes on with the file after that, never before (#2987).
func TestAnAlgoUnitChecksTheServerOnceItHasTheAuthority(t *testing.T) {
	e := newTestEnv(t)
	trust := certs.Trust{Public: true, Authorities: testAuthorities(t, 1)}
	e.svc.Trust, e.set.OwnHTTPS = func() certs.Trust { return trust }, true
	ph := e.phone("00005e005355", "algo-8301", "17")
	unit := func() string {
		t.Helper()
		got := e.get(e.own(e.reload(ph.ID), algoFileName("00005e005355"), "Algo 8301/5.5"))
		if got.status != 200 {
			t.Fatalf("%d (%s)", got.status, e.lastFetch().Reason)
		}
		return got.body
	}
	behind := func() bool { return e.svc.Behind(e.set, FetchedPhone{Phone: e.reload(ph.ID)}) }
	load := func(body string) []byte {
		t.Helper()
		name := settingValues(body, "prov.data.cacert")
		if len(name) != 1 {
			t.Fatalf("the unit loads %v", name)
		}
		sum := e.get(e.own(e.reload(ph.ID), strings.TrimSuffix(name[0], ".zip")+".md5", "Algo"))
		if len(e.reload(ph.ID).LastFetch.Authorities) != 0 && trust.Next == nil {
			t.Error("the sum counts as the authority")
		}
		file := e.get(e.own(e.reload(ph.ID), name[0], "Algo"))
		if md := md5.Sum([]byte(file.body)); sum.status != 200 || file.status != 200 || strings.TrimSpace(sum.body) != hex.EncodeToString(md[:]) {
			t.Fatalf("the ZIP file: %d, its sum: %d %q", file.status, sum.status, sum.body)
		}
		return []byte(file.body)
	}
	checks := func(body string) bool { return slices.Equal(settingValues(body, "prov.download.cert"), []string{"1"}) }

	first := unit()
	if checks(first) {
		t.Error("the check is on before the unit has the authority")
	}
	data := load(first)
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) != 1 {
		t.Fatalf("%v", err)
	}
	r, _ := z.File[0].Open()
	if got, _ := io.ReadAll(r); string(got) != string(pemFile(trust.Authorities)) {
		t.Errorf("%s holds %s", z.File[0].Name, got)
	}
	if !behind() {
		t.Error("the server does not ask the unit for the file that turns the check on")
	}
	if !checks(unit()) || behind() {
		t.Error("the check is not on, or the unit is asked again")
	}

	// The next certificate's authority joins it
	next := certs.Trust{Authorities: testAuthorities(t, 2)[1:]}
	trust.Next = &next
	if _, why, _ := e.svc.Lacking(context.Background(), next); !slices.Equal(why, []string{AuthorityWaits}) {
		t.Errorf("the unit is %v", why)
	}
	body := unit()
	load(body)
	if _, why, _ := e.svc.Lacking(context.Background(), next); len(why) != 0 || !checks(unit()) {
		t.Errorf("with both authorities the unit is %v", why)
	}
}
