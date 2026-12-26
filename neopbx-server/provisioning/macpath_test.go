package provisioning

import (
	"context"
	"crypto/tls"
	"slices"
	"strings"
	"testing"
	"time"
)

// macPathPhone is a phone with a file on the MAC path: the file it asks for
// there, by its MAC address in lower and in upper case.
type macPathPhone struct {
	model, mac, ua string
	file           func(lower, upper string) string
	use            macPathUse
}

// macPathPhones is one phone of every kind.
var macPathPhones = []macPathPhone{
	{"yealink-t54w", "001565aabb01", yealinkUAStr, func(l, _ string) string { return l + ".cfg" }, macPathUntilOwnFile},
	{"yealink-w70b", "001565aabb70", "Yealink W70B 146.85.0.10 00:15:65:aa:bb:70", func(l, _ string) string { return l + ".cfg" }, macPathUntilOwnFile},
	{"yealink-w80dm", "001565aabb80", "Yealink W80B 103.83.0.10 00:15:65:aa:bb:80", func(l, _ string) string { return l + ".cfg" }, macPathUntilOwnFile},
	{"grandstream-dp752", "00005e005306", "Grandstream DP752 1.0.21.33 00:00:5E:00:53:06", func(l, _ string) string { return "cfg" + l + ".xml" }, macPathWindow},
	{"panasonic-hdv230", "00005e0053e5", "Panasonic_KX-HDV230/11.190 (00005e0053e5)", func(string, string) string { return "KX-HDV230.cfg" }, macPathWindow},
	{"mediatrix-4124", "0090f80d5b4a", "Mediatrix 4124/v50.4.2941 4124-MX-D2000-54 0090f80d5b4a", func(l, _ string) string { return "mediatrix-" + l + ".cfg" }, macPathWindow},
	{"auerswald-d210", "00005e005304", "Auerswald COMfortel D-210 2.12.0 00:00:5E:00:53:04", func(_, u string) string { return "auerswald-" + u + ".xml" }, macPathWindow},
	{"avaya-j179", "00005e0053a2", "Avaya J179 SIP 4.0.11.0.5 00:00:5e:00:53:a2", func(l, _ string) string { return l + ".txt" }, macPathUntilOwnFile},
	{"mitel-6930", "00005e0053b0", "Mitel 6930 SIP 6.4.0.136 00:00:5e:00:53:b0", func(_, u string) string { return u + ".cfg" }, macPathUntilOwnFile},
	{"algo-8373", "0022ee0a1b2c", "Algo-8373/5.3.4 0022EE0A1B2C", func(_, u string) string { return "algom" + u + ".conf" }, macPathUntilOwnFile},
	{"snom-d385", "000413aabb01", snomUAStr, func(_, u string) string { return "snomD385-" + u + ".htm" }, macPathUntilOwnFile},
	// The name NeoPBX hands out over SIP PnP
	{"snom-d385", "000413aabb01", snomUAStr, func(_, u string) string { return "snom-" + u + ".xml" }, macPathUntilOwnFile},
	{"snom-c520", "000413aabb52", "snomC520/1.1.6.10 (MAC=000413AABB52)", func(_, u string) string { return "C520-WiMi_" + u + ".cfg" }, macPathUntilOwnFile},
	{"snom-c620", "000413aabb62", "snomC620/1.0.5.17 (MAC=000413AABB62)", func(_, u string) string { return "C620_" + u + ".cfg" }, macPathUntilOwnFile},
	{"snom-m900", "000413aabb90", "Mozilla/69.0 (compatible; Snom M900 4.50.0005 000413AABB90)", func(_, u string) string { return "snomM900-" + u + ".htm" }, macPathKnown},
	{"audiocodes-445hd", "00005e0053c0", "AudioCodes 445HD 3.5.1.1 00:00:5e:00:53:c0", func(l, _ string) string { return l + ".cfg" }, macPathKnown},
}

// closeWindow ends the phone's window.
func (e *testEnv) closeWindow(id string) {
	e.t.Helper()
	ph := e.reload(id)
	ph.WindowUntil, ph.WindowAddress = time.Time{}, ""
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		e.t.Fatal(err)
	}
}

// openWindow opens it as a person does.
func (e *testEnv) openWindow(id string) {
	e.t.Helper()
	ph := e.reload(id)
	e.svc.OpenWindow(e.set, &ph)
	if err := e.store.UpdatePhone(context.Background(), ph); err != nil {
		e.t.Fatal(err)
	}
}

// ownFiles are the names of the phone's configuration files, in its order.
func (e *testEnv) ownFiles(ph Phone) (names []string) {
	e.t.Helper()
	m := e.svc.Catalog.Model(ph.Model)
	for _, f := range e.svc.Drivers[m.VendorID].Files(m, ph.MAC) {
		if f.Kind == FileConfig {
			names = append(names, f.Name)
		}
	}
	return names
}

// fetchOwn fetches the phone's configuration files from its own URL and
// reports whether it got them all.
func (e *testEnv) fetchOwn(id, ua string) bool {
	e.t.Helper()
	files := e.ownFiles(e.reload(id))
	for _, f := range files {
		if e.get(e.own(e.reload(id), f, ua)).status != 200 {
			return false
		}
	}
	return len(files) > 0
}

// setMark puts another LastFetch.Config on the phone, as an older version of
// the server left it before the update.
func (e *testEnv) setMark(id, mark string) {
	e.svc.taken = nil
	e.store.mu.Lock()
	defer e.store.mu.Unlock()
	ph := e.store.phones[id]
	last := *ph.LastFetch
	last.Config = mark
	ph.LastFetch = &last
	e.store.phones[id] = ph
}

// TestTheMACPathGivesAPhoneItsAddressInItsWindow: a new phone of every maker
// finds its address on the MAC path and then its file. Once its window is
// closed it goes on with its own address, and the MAC path waits for a person
// to open the window again, also after a new URL. Its refusals do not lock
// out the address it shares with its office.
func TestTheMACPathGivesAPhoneItsAddressInItsWindow(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range macPathPhones {
		t.Run(p.model, func(t *testing.T) {
			e := newTestEnv(t)
			m := e.svc.Catalog.Model(p.model)
			seen[m.VendorID] = true
			if got := macPathUseOf(m); got != p.use {
				t.Fatalf("the rule of the model: %d, want %d", got, p.use)
			}
			ph := e.phone(p.mac, p.model, "17")
			boot := PhoneRequest{File: p.file(p.mac, strings.ToUpper(p.mac)), UserAgent: p.ua, Secure: true}
			given := func() bool {
				t.Helper()
				cur := e.reload(ph.ID)
				r := e.get(boot)
				return r.status == 200 && strings.Contains(r.body, e.svc.Tokens.For(cur.ID, cur.TokenGeneration))
			}
			own := func() bool { return e.fetchOwn(ph.ID, p.ua) }
			if !given() || !own() {
				t.Fatalf("the first set-up: %+v", e.lastFetch())
			}
			e.closeWindow(ph.ID)
			if p.use == macPathKnown {
				if !given() || !own() {
					t.Fatalf("from its known address: %+v", e.lastFetch())
				}
				return
			}
			for range 40 {
				if given() || e.lastFetch().Reason != ReasonWindowClosed || e.lastFetch().PhoneID != ph.ID {
					t.Fatalf("with its window closed: %+v", e.lastFetch())
				}
			}
			if !own() {
				t.Fatalf("its own address after its window closed: %+v", e.lastFetch())
			}
			// The window of a resync is bound to an address others share
			if err := e.store.SetWindow(context.Background(), ph.ID, e.clock.Now().Add(ShortWindow), "192.0.2.10"); err != nil {
				t.Fatal(err)
			}
			if given() || e.lastFetch().Reason != ReasonWindowClosed {
				t.Errorf("in the window of a resync: %+v", e.lastFetch())
			}
			rotated := e.reload(ph.ID)
			rotated.TokenGeneration++
			if err := e.store.UpdatePhone(context.Background(), rotated); err != nil {
				t.Fatal(err)
			}
			if given() {
				t.Error("a new URL without an open window")
			}
			e.openWindow(ph.ID)
			if !given() || !own() {
				t.Errorf("in a window a person opened: %+v", e.lastFetch())
			}
		})
	}
	for _, v := range catalogueMakers(t) {
		if !seen[v] && v != "ale" && v != "cisco" && v != "fanvil" {
			t.Errorf("no phone of %s", v)
		}
	}
}

// TestAPhoneInUseComesBackUntilItKeepsToItsFolder: a phone that got its files
// before they told it to keep to its own folder still finds it from its known
// address, so that it never loses its settings at a start. With the new file
// it needs an open window as every phone does. A request that was answered
// beside that fetch, with the phone as it was before, does not change that.
func TestAPhoneInUseComesBackUntilItKeepsToItsFolder(t *testing.T) {
	for _, p := range macPathPhones {
		if p.use != macPathUntilOwnFile {
			continue
		}
		t.Run(p.model, func(t *testing.T) {
			e := newTestEnv(t)
			ph := e.phone(p.mac, p.model, "17")
			if !e.fetchOwn(ph.ID, p.ua) {
				t.Fatalf("its files: %+v", e.lastFetch())
			}
			older := ""
			if e.svc.Catalog.Model(p.model).DECTHandsets > 0 {
				older = "a mark of the configuration alone"
			}
			e.setMark(ph.ID, older)
			e.closeWindow(ph.ID)
			boot := PhoneRequest{File: p.file(p.mac, strings.ToUpper(p.mac)), UserAgent: p.ua, Secure: true}
			for range 2 {
				if r := e.get(boot); r.status != 200 {
					t.Fatalf("before it has the new file: %+v", e.lastFetch())
				}
			}
			elsewhere := boot
			elsewhere.Address = "198.51.100.7"
			if r := e.get(elsewhere); r.status != 404 || e.lastFetch().Reason != ReasonFirstContact {
				t.Errorf("from another address: %+v", e.lastFetch())
			}
			// The file without the settings that keep it there is not enough
			if files := e.ownFiles(ph); len(files) > 1 {
				if r := e.get(e.own(e.reload(ph.ID), files[1], p.ua)); r.status != 200 || e.get(boot).status != 200 {
					t.Fatalf("with one of its files: %+v", e.lastFetch())
				}
			}
			beside := *e.reload(ph.ID).LastFetch
			if !e.fetchOwn(ph.ID, p.ua) {
				t.Fatalf("the new files: %+v", e.lastFetch())
			}
			for range 2 {
				if r := e.get(boot); r.status != 404 || e.lastFetch().Reason != ReasonWindowClosed {
					t.Errorf("once it has the new files: %+v", e.lastFetch())
				}
				if err := e.store.RecordPhoneFetch(context.Background(), ph.ID, beside, ""); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// TestAnAvayaPhoneGetsTheCommonScriptsWithItsOwn: an Avaya phone clears its
// settings when it gets J100Supgrade.txt, so the two common scripts go to it
// only when its own file does. A request that names no phone gets them.
func TestAnAvayaPhoneGetsTheCommonScriptsWithItsOwn(t *testing.T) {
	const ua = "Mozilla/4.0 (compatible; MSIE 6.0) AVAYA/J179-4.0.11.0.5 (MAC:00005e0053a2)"
	e := newTestEnv(t)
	ph := e.phone("00005e0053a2", "avaya-j179", "17")
	fetch := func(want int, what, agent, address string, secure bool) {
		t.Helper()
		for _, file := range []string{"J100Supgrade.txt", "46xxsettings.txt"} {
			if r := e.get(PhoneRequest{File: file, UserAgent: agent, Address: address, Secure: secure}); r.status != want {
				t.Errorf("%s: %s is %d, want %d", what, file, r.status, want)
			}
		}
	}
	fetch(200, "in its window", ua, "192.0.2.10", true)
	fetch(404, "over plain HTTP, where its own file does not go", ua, "192.0.2.10", false)
	if !e.fetchOwn(ph.ID, ua) {
		t.Fatalf("its file: %+v", e.lastFetch())
	}
	e.closeWindow(ph.ID)
	fetch(404, "with its window closed", ua, "192.0.2.10", true)
	if f := e.lastFetch(); f.Reason != ReasonWindowClosed || f.PhoneID != ph.ID {
		t.Errorf("the fetch log: %+v", f)
	}
	fetch(404, "after its office got another address", ua, "198.51.100.7", true)
	fetch(404, "a phone NeoPBX does not have", strings.Replace(ua, "53a2", "53a3", 1), "198.51.100.8", true)
	fetch(200, "no phone named", "Mozilla/4.0 (compatible; MSIE 6.0)", "192.0.2.10", true)
	e.openWindow(ph.ID)
	fetch(200, "in its window again", ua, "198.51.100.9", true)
}

// TestAPhoneWithItsCertificateNeedsNoWindowOnTheMACPath: the maker's
// certificate proves the phone from any address.
func TestAPhoneWithItsCertificateNeedsNoWindowOnTheMACPath(t *testing.T) {
	e := newTestEnv(t)
	e.svc.Now, e.svc.Guard.Now = time.Now, time.Now
	maker := newTestCA(t, "Snom stand-in CA")
	e.svc.Catalog.Vendor("snom").UseClientCA(maker.cert)
	ph := e.phone("000413aabb01", "snom-d385", "17")
	e.closeWindow(ph.ID)
	req := PhoneRequest{File: "snomD385-000413AABB01.htm", UserAgent: snomUAStr, Secure: true, Address: "198.51.100.7",
		TLS: &tls.ConnectionState{}}
	if r := e.get(req); r.status != 404 {
		t.Errorf("without it: %+v", e.lastFetch())
	}
	req.TLS = stateWith(maker.device(t, "000413AABB01"))
	if r := e.get(req); r.status != 200 || e.lastFetch().Certificate != CertVerified {
		t.Errorf("with it: %+v", e.lastFetch())
	}
}

// TestAPhoneWaitsForItsWindow: a phone that asked for its URL while its window
// was closed waits, until a person opens the window or it gets a file. A unit
// that asks two servers at one start and got its file from its own does not.
func TestAPhoneWaitsForItsWindow(t *testing.T) {
	e := newTestEnv(t)
	p := macPathPhones[slices.IndexFunc(macPathPhones, func(p macPathPhone) bool { return p.model == "mediatrix-4124" })]
	ph := e.phone(p.mac, p.model, "17")
	boot := PhoneRequest{File: p.file(p.mac, ""), UserAgent: p.ua, Secure: true}
	waits := func(want bool, when string) {
		t.Helper()
		got, err := e.svc.WaitsForWindow(context.Background(), e.reload(ph.ID))
		if err != nil || got != want {
			t.Errorf("%s: %t (%v), want %t", when, got, err, want)
		}
	}
	own := func() { e.fetchOwn(ph.ID, p.ua) }
	own()
	e.closeWindow(ph.ID)
	e.clock.Add(5 * time.Second)
	e.get(boot)
	waits(false, "refused at the start that gave it its file")
	e.clock.Add(time.Hour)
	e.get(boot)
	waits(true, "refused at a later start")
	e.openWindow(ph.ID)
	waits(false, "with its window open")
	e.closeWindow(ph.ID)
	own()
	waits(false, "after its next file")
}
