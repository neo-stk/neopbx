package provisioning

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"strings"
	"testing"
	"time"
)

// makerPhones is one fake phone of every maker: a model and the user agent
// its firmware sends.
var makerPhones = []struct{ model, ua string }{
	{"yealink-t54w", yealinkUAStr},
	{"snom-d385", snomUAStr},
	{"fanvil-x303", "Fanvil X303 2.12.24.19 00:00:5E:00:53:01"},
	{"grandstream-dp752", "Grandstream DP752 1.0.21.33 00:00:5E:00:53:06"},
	{"audiocodes-445hd", "AudioCodes 445HD 3.5.1.1 00:00:5e:00:53:c0"},
	{"avaya-j179", "Avaya J179 SIP 4.0.11.0.5 00:00:5e:00:53:a2"},
	{"mitel-6930", "Mitel 6930 SIP 6.4.0.136 00:00:5e:00:53:b0"},
	{"panasonic-hdv230", "Panasonic_KX-HDV230/11.190 (00005e0053e5)"},
	{"mediatrix-4124", "Mediatrix 4124/v50.4.2941 4124-MX-D2000-54 0090f80d5b4a"},
	{"auerswald-d210", "Auerswald COMfortel D-210 2.12.0 00:00:5E:00:53:04"},
	{"ale-m5", "ALE Myriad M5 2.14.17 00:00:5e:00:53:a1"},
	{"algo-8373", "Algo-8373/5.3.4 0022EE0A1B2C"},
	{"cisco-ata192", "Cisco/ATA192-MPP-11-1-0MPP-16(FCH2118DGQP)"},
}

// TestAKnownAddressServesOnlyThePhoneItKnows (decision P98): every maker's
// fake phone gets its file in its window and again from its known address
// after the window closed, also after a firmware update within its line.
// From the same address, a request that names itself differently (another
// firmware line, no MAC, another form) is refused and marked in the fetch
// log; in a window a person opened it is served and marked.
func TestAKnownAddressServesOnlyThePhoneItKnows(t *testing.T) {
	makers := map[string]bool{}
	for i, mp := range makerPhones {
		t.Run(mp.model, func(t *testing.T) {
			e := newTestEnv(t)
			m := e.svc.Catalog.Model(mp.model)
			if m == nil {
				t.Fatalf("no model %s", mp.model)
			}
			makers[m.VendorID] = true
			d := e.svc.Drivers[m.VendorID]
			ua, ok := d.ParseUserAgent(mp.ua)
			if !ok {
				t.Fatalf("%q does not parse", mp.ua)
			}
			mac := ua.MAC
			if mac == "" {
				mac = fmt.Sprintf("00005e0053%02x", 0x10+i)
			}
			ph := e.phone(mac, mp.model, "17")
			var file string
			for _, f := range d.Files(m, ph.MAC) {
				if f.Kind == FileConfig && f.Secret {
					file = f.Name
				}
			}
			if file == "" {
				t.Fatalf("no secret file for %s", mp.model)
			}
			fetch := func(agent string) (int, Fetch) {
				t.Helper()
				r := e.get(e.own(e.reload(ph.ID), file, agent))
				return r.status, e.lastFetch()
			}
			if got, f := fetch(mp.ua); got != 200 || f.IdentityChanged {
				t.Fatalf("in the window: %d %+v", got, f)
			}
			// The window closes; the phone fetches again from its address
			closed := e.reload(ph.ID)
			closed.WindowUntil = time.Time{}
			if err := e.store.UpdatePhone(context.Background(), closed); err != nil {
				t.Fatal(err)
			}
			if got, f := fetch(mp.ua); got != 200 || f.IdentityChanged {
				t.Fatalf("the same phone from its known address: %d %+v", got, f)
			}
			if ua.Firmware != "" {
				newer := strings.Replace(mp.ua, ua.Firmware, ua.Firmware+"9", 1)
				if got, _ := fetch(newer); got != 200 {
					t.Errorf("an update within the line (%q): %d", newer, got)
				}
				otherLine := strings.Replace(mp.ua, ua.Firmware, "9"+ua.Firmware, 1)
				if got, f := fetch(otherLine); got != 404 || f.Reason != ReasonIdentity || !f.IdentityChanged {
					t.Errorf("another firmware line (%q): %d %+v", otherLine, got, f)
				}
				// A window a person opens lets the new identity in, marked
				open := e.reload(ph.ID)
				e.svc.OpenWindow(e.set, &open)
				if err := e.store.UpdatePhone(context.Background(), open); err != nil {
					t.Fatal(err)
				}
				if got, f := fetch(otherLine); got != 200 || !f.IdentityChanged {
					t.Errorf("another firmware line in an open window: %d %+v", got, f)
				}
				if got, f := fetch(otherLine); got != 200 || f.IdentityChanged {
					t.Errorf("the new identity's next fetch is marked: %d %+v", got, f)
				}
			}
		})
	}
	for _, v := range catalogueMakers(t) {
		if !makers[v] {
			t.Errorf("no fake phone of %s", v)
		}
	}
}

// catalogueMakers lists the catalogue's makers.
func catalogueMakers(t *testing.T) []string {
	e := newTestEnv(t)
	var out []string
	for id := range e.svc.Drivers {
		out = append(out, id)
	}
	return out
}

// TestAMACLeftOutIsAnotherIdentity: a request that names no MAC where the
// phone named one is refused from the known address.
func TestAMACLeftOutIsAnotherIdentity(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	if r := e.get(e.own(ph, "001565aabb01.cfg", yealinkUAStr)); r.status != 200 {
		t.Fatalf("in the window: %d", r.status)
	}
	ph = e.reload(ph.ID)
	ph.WindowUntil = time.Time{}
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	if r := e.get(e.own(ph, "001565aabb01.cfg", "Yealink SIP-T54W 96.86.0.100")); r.status != 404 || e.lastFetch().Reason != ReasonIdentity {
		t.Errorf("without the MAC: %d %+v", r.status, e.lastFetch())
	}
	// A window bound to the phone's registered address (a resync) does not
	// let another identity in
	e.svc.OpenWindow(e.set, &ph)
	ph.WindowAddress = "192.0.2.10"
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	if r := e.get(e.own(ph, "001565aabb01.cfg", "Yealink SIP-T54W 96.86.0.100")); r.status != 404 {
		t.Errorf("without the MAC in a resync's window: %d", r.status)
	}
}

// TestAPhoneThatProvedItselfNeedsItsCertificate (decision P98): once a
// phone fetched with its maker's factory certificate, a request for it
// without one is refused even in its window and with the setting at
// "verify"; a SHA-1 certificate counts as none, not as a forged one.
func TestAPhoneThatProvedItselfNeedsItsCertificate(t *testing.T) {
	e := newTestEnv(t)
	e.svc.Now = time.Now
	e.svc.Guard.Now = time.Now
	vendorCA := newTestCA(t, "Snom stand-in CA")
	e.svc.Catalog.Vendor("snom").UseClientCA(vendorCA.cert)
	ph := e.phone("000413aabb01", "snom-d385", "17")
	file := "snom-000413AABB01.xml"
	req := e.own(ph, file, snomUAStr)
	req.TLS = stateWith(vendorCA.device(t, "000413AABB01"))
	if r := e.get(req); r.status != 200 || e.lastFetch().Certificate != CertVerified {
		t.Fatalf("with its certificate: %d %+v", r.status, e.lastFetch())
	}
	if got := e.reload(ph.ID).CertifiedMAC; got != "000413aabb01" {
		t.Fatalf("certified MAC %q", got)
	}
	without := e.own(e.reload(ph.ID), file, snomUAStr)
	if r := e.get(without); r.status != 404 || e.lastFetch().Reason != ReasonCertRequired {
		t.Errorf("without its certificate in its window: %d %+v", r.status, e.lastFetch())
	}
	// Another phone on the entry (a new MAC) starts without the rule
	moved := e.reload(ph.ID)
	moved.MAC = "000413aabb02"
	if err := e.store.UpdatePhone(context.Background(), moved); err != nil {
		t.Fatal(err)
	}
	ua := strings.Replace(snomUAStr, "000413AABB01", "000413AABB02", 1)
	if r := e.get(e.own(e.reload(ph.ID), "snom-000413AABB02.xml", ua)); r.status != 200 {
		t.Errorf("a new phone on the entry without a certificate: %d %+v", r.status, e.lastFetch())
	}

	// A SHA-1 certificate is none
	sha1 := &x509.Certificate{SignatureAlgorithm: x509.SHA1WithRSA}
	if got := CheckDeviceCertificate(&tls.ConnectionState{PeerCertificates: []*x509.Certificate{sha1}}, e.svc.Catalog.Vendor("snom"), "000413aabb01", time.Now()); got != CertNone {
		t.Errorf("a SHA-1 certificate: %s", got)
	}
}

// TestTheFirmwareTheServerPushesKeepsTheIdentity (decision P98): a phone
// that installs the firmware its settings name fetches again from its
// known address after the window, also when the version starts another
// line; another version of that line is still refused.
func TestTheFirmwareTheServerPushesKeepsTheIdentity(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	if r := e.get(e.own(ph, "001565aabb01.cfg", yealinkUAStr)); r.status != 200 {
		t.Fatalf("in the window: %d", r.status)
	}
	ph = e.reload(ph.ID)
	ph.WindowUntil = time.Time{}
	ph.Settings.Firmware = &FirmwareSet{URL: "https://pbx.example.com/fw/T54W-96.87.0.5.rom", Version: "96.87.0.5"}
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		t.Fatal(err)
	}
	if r := e.get(e.own(e.reload(ph.ID), "001565aabb01.cfg", strings.Replace(yealinkUAStr, "96.86.0.100", "96.88.0.1", 1))); r.status != 404 || e.lastFetch().Reason != ReasonIdentity {
		t.Errorf("a firmware line the server did not push: %d %+v", r.status, e.lastFetch())
	}
	if r := e.get(e.own(e.reload(ph.ID), "001565aabb01.cfg", strings.Replace(yealinkUAStr, "96.86.0.100", "96.87.0.5", 1))); r.status != 200 {
		t.Errorf("the firmware the server pushed: %d %+v", r.status, e.lastFetch())
	}
}
