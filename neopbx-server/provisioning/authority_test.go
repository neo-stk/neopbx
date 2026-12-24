package provisioning

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
)

// testAuthorities reads the first n authorities of testdata/authorities.crt.
// Nobody has their keys.
func testAuthorities(t *testing.T, n int) []*x509.Certificate {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "authorities.crt"))
	if err != nil {
		t.Fatal(err)
	}
	var out []*x509.Certificate
	for len(out) < n {
		var block *pem.Block
		if block, data = pem.Decode(data); block == nil {
			t.Fatalf("testdata/authorities.crt holds %d certificates", len(out))
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

// authorityAddress is the name of a file with authorities, in every form.
var authorityAddress = regexp.MustCompile(`neopbx-ca(-[1-9])?\.pem|neopbx-ca-[0-9a-f]{12}\.zip`)

const testAuthorityURL = "https://pbx.example.com/provisioning/7/TOKEN/" + AuthorityFile

// checkSwitches are the settings that make a phone check the server, by
// model, with the value that switches the check off. A maker without an
// entry documents no such switch.
func checkSwitches(m *Model) map[string]string {
	switch {
	case m.VendorID == "yealink":
		return map[string]string{"static.security.trust_certificates": "0", "static.security.cn_validation": "0"}
	case m.VendorID == "panasonic":
		return map[string]string{"HTTP_SSL_VERIFY": "0", "SIP_TLS_VERIFY_1": "0"}
	case m.VendorID == "algo":
		return map[string]string{"prov.download.cert": "0", "sip.tls.validate": "0"}
	case m.VendorID == "audiocodes":
		return map[string]string{"security/SSLCertificateErrorsMode": "Ignore"}
	case m.VendorID == "snom" && snomVtech(m):
		return map[string]string{"provisioning.check_trusted_certificate": "0", "sip_account.1.check_trusted_certificate": "0"}
	case m.VendorID == "grandstream" && m.Vars["format"] == "numbered":
		off := map[string]string{"P2311": "0", "P8463": "0"}
		if m.Family == "GDS372x" {
			off["P8463"] = "1"
		}
		return off
	case m.VendorID == "grandstream":
		return map[string]string{"account.1.sip.validate.certificationChain": "No", grandstreamDialectOf(m).certificates[0]: "No"}
	}
	return nil
}

// settingValues finds a setting in any of the makers' formats.
func settingValues(body, name string) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		for _, f := range [][2]string{{name + " = ", ""}, {name + "=", ""}, {name + ": ", ""}, {"<" + name + ">", "</" + name + ">"},
			{`<item name="` + name + `">`, "</item>"}} {
			// The GHP63x reads its names in lower case
			if len(line) >= len(f[0]) && strings.EqualFold(line[:len(f[0])], f[0]) {
				out = append(out, strings.Trim(strings.TrimSuffix(line[len(f[0]):], f[1]), `"`))
				break
			}
		}
	}
	return out
}

// Every model, with each kind of certificate: one from a public authority
// changes nothing in the files, and with any other the phone gets the
// authority and goes on checking. Only a model that cannot get it has the
// check off, and its warning says so.
func TestAPhoneGetsWhatChecksTheServer(t *testing.T) {
	c, drivers := testDrivers(t)
	authorities := testAuthorities(t, 2)
	encoded := base64.StdEncoding.EncodeToString(authorities[0].Raw)
	for _, v := range c.Vendors() {
		for _, m := range v.Models {
			t.Run(m.ID, func(t *testing.T) {
				t.Parallel()
				d, mac := drivers[m.VendorID], macFor(m.VendorID)
				p := richProfile(m, mac)
				render := func(trust *PhoneTrust) (string, []string) {
					var all bytes.Buffer
					var codes []string
					for _, spec := range d.Files(m, mac) {
						r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac, Trust: trust})
						if err != nil {
							t.Fatal(err)
						}
						all.Write(r.Body)
						for _, w := range r.Coded {
							codes = append(codes, w.Code)
						}
					}
					return all.String(), codes
				}
				public, codes := render(nil)
				for _, code := range []string{WarnServerUnchecked, WarnAuthorityByHand, WarnAuthorityMissing} {
					if slices.Contains(codes, code) {
						t.Errorf("a public certificate warns %s", code)
					}
				}
				for name, off := range checkSwitches(m) {
					if slices.Contains(settingValues(public, name), off) {
						t.Errorf("a public certificate: %s is off", name)
					}
				}

				own, codes := render(&PhoneTrust{HTTPS: true, SIP: true, Held: true, Authorities: authorities, URL: testAuthorityURL})
				way := AuthorityWay(m)
				if got := strings.Contains(strings.ReplaceAll(own, "\n", ""), encoded); got != (way == AuthorityInFile) {
					t.Errorf("way %s: the file holds the authority: %v", way, got)
				}
				if got := authorityAddress.MatchString(own); got != (way == AuthorityByURL || way == AuthorityInZip) {
					t.Errorf("way %s: the file names the authority's address: %v", way, got)
				}
				for name, off := range checkSwitches(m) {
					values := settingValues(own, name)
					if len(values) == 0 {
						t.Errorf("the file does not set %s", name)
					}
					if got := slices.Contains(values, off); got != (way == AuthorityCheckOff) {
						t.Errorf("way %s: %s is %v", way, name, values)
					}
				}
				if got := slices.Contains(codes, WarnServerUnchecked); got != (way == AuthorityCheckOff) {
					t.Errorf("way %s: warned that the check is off: %v", way, got)
				}
				if got := slices.Contains(codes, WarnAuthorityByHand); got != (way == AuthorityByHand) {
					t.Errorf("way %s: warned about the authority by hand: %v", way, got)
				}
				if way == AuthorityByHand && own != public {
					t.Error("the maker documents no setting, yet the file changed")
				}

				// The server does not have its authority: nothing to hand over,
				// and a phone that checks goes on checking
				missing, codes := render(&PhoneTrust{HTTPS: true, SIP: true})
				if way != AuthorityCheckOff && missing != public {
					t.Error("without the authority the file changed")
				}
				if got := slices.Contains(codes, WarnAuthorityMissing); got != (way == AuthorityInFile || way == AuthorityByURL || way == AuthorityInZip) {
					t.Errorf("way %s: warned about the missing authority: %v", way, got)
				}
			})
		}
	}
}

// One model of each layout, as a person reviews it.
func TestGoldenFilesWithTheServersAuthority(t *testing.T) {
	c, drivers := testDrivers(t)
	for _, id := range []string{"yealink-t54w", "yealink-w80dm", "snom-d385", "snom-c620", "snom-c520", "grandstream-grp2614",
		"grandstream-grp2601", "grandstream-gxv3470", "grandstream-gxp1630", "grandstream-ht801v2", "grandstream-gds3725",
		"grandstream-gds3710", "grandstream-gxp2130", "mitel-6930", "avaya-j179", "audiocodes-445hd", "panasonic-hdv230",
		"cisco-ata191", "auerswald-d400", "algo-8301"} {
		t.Run(id, func(t *testing.T) {
			m := c.Model(id)
			if m == nil {
				t.Fatal("no such model")
			}
			d, mac := drivers[m.VendorID], macFor(m.VendorID)
			p := sampleProfile(id, mac, 1)
			p.Keys, p.Phonebook, p.Firmware, p.Paging, p.Syslog = nil, nil, nil, nil, nil
			if m.DECTHandsets > 0 {
				p.Lines[0].Handset = 1
			}
			for _, spec := range d.Files(m, mac) {
				r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac,
					Trust: &PhoneTrust{HTTPS: true, SIP: true, Held: true, Authorities: testAuthorities(t, 2), URL: testAuthorityURL}})
				if err != nil {
					t.Fatal(err)
				}
				compareGolden(t, filepath.Join("testdata", "golden-authority", id, spec.Name), bytes.ReplaceAll(r.Body, []byte("\r\n"), []byte("\n")))
			}
		})
	}
}

func TestAGrandstreamPhoneChecksFromItsBootstrapOn(t *testing.T) {
	c, drivers := testDrivers(t)
	d := drivers["grandstream"]
	for id, check := range map[string]string{"grandstream-grp2614": "Yes", "grandstream-gxp2130": "No"} {
		spec, mac, _ := d.BootstrapFile("cfg00005e005302.xml")
		r, err := d.Render(spec, RenderInput{Model: c.Model(id), MAC: mac, PhoneURL: "https://pbx.example.com/provisioning/7/TOKEN/",
			Trust: &PhoneTrust{HTTPS: true, SIP: true, Authorities: testAuthorities(t, 1)}})
		if err != nil {
			t.Fatal(err)
		}
		if got := settingValues(string(r.Body), "security.validate.serverCertificate"); !slices.Equal(got, []string{check}) {
			t.Errorf("%s: the bootstrap file checks the server: %v, want %s", id, got, check)
		}
		if got := strings.Contains(string(r.Body), "BEGIN CERTIFICATE"); got != (check == "Yes") {
			t.Errorf("%s: the bootstrap file holds the authority: %v", id, got)
		}
	}
}

func TestAPhoneLoadsTheServersAuthority(t *testing.T) {
	e := newTestEnv(t)
	list := testAuthorities(t, 2)
	trust := certs.Trust{Authorities: list}
	e.svc.Trust, e.set.OwnHTTPS = func() certs.Trust { return trust }, true
	stands := func(id string) string { return e.svc.Authority(e.set, FetchedPhone{Phone: e.reload(id)}) }
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	if got := stands(ph.ID); got != AuthorityFine {
		t.Errorf("a phone that never fetched: %q", got)
	}
	if got := e.get(e.own(ph, "y000000000096.cfg", yealinkUAStr)); got.status != 200 ||
		!strings.Contains(got.body, "static.trusted_certificates.url = https://pbx.example.com/provisioning/"+ph.ID+"/"+e.svc.Tokens.For(ph.ID, 0)+"/"+AuthorityFile+"\n") {
		t.Fatalf("the common file: %d\n%s", got.status, got.body)
	}
	if got := stands(ph.ID); got != AuthorityWaits {
		t.Errorf("before the phone loaded the authority: %q", got)
	}

	bad := e.own(ph, AuthorityFile, yealinkUAStr)
	bad.Token = e.svc.Tokens.For(ph.ID, 1)
	if got := e.get(bad); got.status != 404 || e.lastFetch().Reason != ReasonToken {
		t.Errorf("with a wrong token: %d (%s)", got.status, e.lastFetch().Reason)
	}
	plain := e.own(ph, AuthorityFile, yealinkUAStr)
	plain.Secure = false
	if got := e.get(plain); got.status != 404 || e.lastFetch().Reason != ReasonNeedsHTTPS {
		t.Errorf("over plain HTTP: %d (%s)", got.status, e.lastFetch().Reason)
	}

	// Phones load it with another program than their files
	got := e.get(e.own(ph, AuthorityFile, "curl"))
	var want bytes.Buffer
	for _, c := range list {
		_ = pem.Encode(&want, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	if got.status != 200 || got.body != want.String() || e.lastFetch().Reason != ReasonAuthority {
		t.Fatalf("the authority: %d (%s)\n%s", got.status, e.lastFetch().Reason, got.body)
	}
	if got := stands(ph.ID); got != AuthorityFine {
		t.Errorf("a phone that has the authority: %q", got)
	}

	// The server makes its next authority: the phone goes on, and is asked to
	// fetch it before it signs
	trust.Authorities = testAuthorities(t, 3)
	if got := stands(ph.ID); got != AuthorityNext {
		t.Errorf("a phone without the server's next authority: %q", got)
	}
	trust.Authorities = nil
	trust.StandIn = true
	if got := stands(ph.ID); got != AuthorityFine {
		t.Errorf("while another certificate stands in: %q", got)
	}
	trust.StandIn = false

	// The next certificate is checked by the second authority, which the
	// phone has already; a third one it does not have
	trust.Authorities = list[1:]
	if got := stands(ph.ID); got != AuthorityFine {
		t.Errorf("after the change to the second authority: %q", got)
	}
	trust.Authorities = testAuthorities(t, 3)[2:]
	if got := stands(ph.ID); got != AuthorityWaits {
		t.Errorf("after the change to an authority the phone does not have: %q", got)
	}
	trust = certs.Trust{Public: true}
	if got := e.get(e.own(ph, AuthorityFile, yealinkUAStr)); got.status != 404 || stands(ph.ID) != AuthorityFine {
		t.Errorf("with a public certificate: %d", got.status)
	}
}

func TestThePreviewHasTheAuthorityWithoutTheToken(t *testing.T) {
	e := newTestEnv(t)
	e.svc.Trust = func() certs.Trust { return certs.Trust{Authorities: testAuthorities(t, 1)} }
	e.set.OwnHTTPS = true
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	files, err := e.svc.Preview(context.Background(), e.set, ph)
	if err != nil {
		t.Fatal(err)
	}
	if last := files[len(files)-1]; last.Name != AuthorityFile || !strings.HasPrefix(last.Content, "-----BEGIN CERTIFICATE-----") {
		t.Errorf("the last file is %s", last.Name)
	}
	for _, f := range files {
		if strings.Contains(f.Content, e.svc.Tokens.For(ph.ID, 0)) {
			t.Errorf("%s shows the phone's token", f.Name)
		}
	}
}

// Behind a reverse proxy a phone meets the proxy's certificate when it
// fetches. The server's own matters to it for SIP over TLS alone, and not at
// all when it registers without TLS.
func TestBehindAProxyTheServersCertificateIsForSIPAlone(t *testing.T) {
	e := newTestEnv(t)
	e.svc.Trust = func() certs.Trust { return certs.Trust{Authorities: testAuthorities(t, 1)} }
	device := func(transport string) {
		e.store.AddDevice(Device{ID: "17", DepartmentID: 1, Username: "dev-17", Password: "sip-pass-17", Name: "Anna Fischer", Extension: "201", Enabled: true, Transport: transport})
	}
	for _, tc := range []struct{ model, ua, file, fetch, sip string }{
		{"panasonic-hdv230", panasonicTestAgent, "Config00005e0053e5.cfg", "HTTP_SSL_VERIFY", "SIP_TLS_VERIFY_1"},
		{"grandstream-gxp2130", "Grandstream GXP2130 1.0.11.106", "cfg00005e0053e5.xml", "security.validate.serverCertificate", "account.1.sip.validate.certificationChain"},
	} {
		ph := e.phone("00005e0053e5", tc.model, "17")
		body := func(transport string) string {
			t.Helper()
			device(transport)
			got := e.get(e.own(ph, tc.file, tc.ua))
			if got.status != 200 {
				t.Fatalf("%s: %d (%s)", tc.model, got.status, e.lastFetch().Reason)
			}
			return got.body
		}
		udp, tls := body(TransportUDP), body(TransportTLS)
		if strings.Contains(udp, AuthorityFile) || len(e.svc.ListWarnings(context.Background(), e.set, e.reload(ph.ID))) != map[string]int{"panasonic-hdv230": 0, "grandstream-gxp2130": 1}[tc.model] {
			t.Errorf("%s: a phone that never meets the certificate is told of it", tc.model)
		}
		switch tc.model {
		case "panasonic-hdv230":
			// Its check goes on once it has the authority
			if got := e.get(e.own(ph, AuthorityFile, tc.ua)); got.status != 200 {
				t.Fatal(got.status)
			}
			tls = body(TransportTLS)
			if v := settingValues(tls, tc.fetch); len(v) != 0 || !slices.Equal(settingValues(tls, tc.sip), []string{"2"}) {
				t.Errorf("%s: %s %v, %s %v", tc.model, tc.fetch, v, tc.sip, settingValues(tls, tc.sip))
			}
		default:
			if !slices.Equal(settingValues(tls, tc.fetch), []string{"Yes"}) || !slices.Equal(settingValues(tls, tc.sip), []string{"No"}) {
				t.Errorf("%s: %s %v, %s %v", tc.model, tc.fetch, settingValues(tls, tc.fetch), tc.sip, settingValues(tls, tc.sip))
			}
		}
		if err := e.store.DeletePhone(context.Background(), ph.ID); err != nil {
			t.Fatal(err)
		}
	}
}
