package provisioning

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

type fakeDNS map[string]string

func (d fakeDNS) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if d[host] == "" {
		return nil, errors.New("no such host")
	}
	var out []netip.Addr
	for _, a := range strings.Split(d[host], ",") {
		out = append(out, netip.MustParseAddr(a))
	}
	return out, nil
}

// A phone loads its firmware from this server, or over https from its
// maker and the hosts of the setting.
func TestAFirmwareAddressIsOnAnAllowedHost(t *testing.T) {
	set := Settings{BaseURL: "https://pbx.example.com", SIPHost: "sip.example.com", FirmwareHosts: []string{"firmware.example.net"}}
	maker := []string{"downloads.maker.example"}
	for url, ok := range map[string]bool{
		"https://firmware.example.net/t54w.rom": true, "http://pbx.example.com/firmware/t54w.rom": true,
		"http://SIP.example.com:8080/t54w.rom": true, "http://firmware.example.net/t54w.rom": false,
		"http://pbx.example.com.evil.example/t54w.rom": false, "http://pbx.example.com@evil.example/t54w.rom": false,
		"https://user:secret@firmware.example.net/t54w.rom": false, "ftp://pbx.example.com/t54w.rom": false,
		"https:///t54w.rom": false, "//pbx.example.com/t54w.rom": false,
		"https://downloads.maker.example/fw/a.bin": true, "http://downloads.maker.example/fw/a.bin": false,
		"https://Firmware.example.net:8443/t54w.rom?v=2": true, "https://pbx.example.com/../t54w.rom": true,
		"https://other.example.net/t54w.rom": false, "https://firmware.example.net./t54w.rom": false,
		"https://3325256711/t54w.rom": false, "https://[::ffff:198.51.100.7]/t54w.rom": false, "https://0306.51.100.7/t54w.rom": false,
		// An address inside the address: Snom's chained update, Cisco's
		// alternatives
		"https://downloads.maker.example/chain.bin?chained_url=https://downloads.maker.example/a.bin":           true,
		"https://downloads.maker.example/chain.bin?chained_url=https://other.example.net/a.bin":                 false,
		"https://downloads.maker.example/chain.bin?chained_url=https%3A%2F%2Fother.example.net%2Fa.bin":         false,
		"https://downloads.maker.example/chain.bin?chained_url=other.example.net/a.bin":                         false,
		"https://downloads.maker.example/chain.bin?chained_url=https%253A%252F%252Fother.example.net%252Fa.bin": false,
		"https://firmware.example.net/a.loads|https://other.example.net/b.loads":                                false,
	} {
		if err := set.CheckFirmware(&FirmwareSet{URL: url}, maker); (err == nil) != ok {
			t.Errorf("%s: %v", url, err)
		}
	}
}

// A phone sends its log inside the server's networks unless the setting
// allows more.
func TestALogServerIsInsideTheServersNetworks(t *testing.T) {
	set := Settings{BaseURL: "https://pbx.example.com", LocalNetworks: []string{"203.0.113.0/28"}}
	dns := fakeDNS{"log.lan": "192.168.1.9", "log.example.net": "198.51.100.7", "mixed.example.net": "10.0.0.5,198.51.100.7"}
	for host, ok := range map[string]bool{
		"192.168.1.9": true, "fd00::9": true, "203.0.113.5": true, "pbx.example.com": true, "log.lan": true,
		"203.0.113.77": false, "198.51.100.7": false, "::ffff:198.51.100.7": false, "log.example.net": false, "mixed.example.net": false, "unknown.lan": false,
		"::ffff:192.168.1.9": true, "64:ff9b::c633:6407": false, "::198.51.100.7": false, "0.0.0.0": false, "fe80::1%eth0": false,
		"3325256711": false, "0306.063.0144.07": false, "192.168.1.9.": false, "log.lan.": false,
	} {
		if _, err := set.SyslogTarget(context.Background(), host, dns); (err == nil) != ok {
			t.Errorf("%s: %v", host, err)
		}
	}
	set.SyslogOutside = true
	if _, err := set.SyslogTarget(context.Background(), "198.51.100.7", dns); err != nil {
		t.Errorf("with the setting on: %v", err)
	}
}

// The file names the address a log server's name was checked with, so the
// phone sends its log there whatever the name says later. A name that
// leaves the networks is out of the next file.
func TestTheFileHoldsTheLogServersCheckedAddress(t *testing.T) {
	e := newTestEnv(t)
	dns := fakeDNS{"log.lan": "fd00::9,192.168.1.9"}
	e.svc.names.inner = dns
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	ph.Settings.Syslog = &SyslogSet{Host: "log.lan"}
	file := func() (string, string) {
		t.Helper()
		files, err := e.svc.Preview(context.Background(), e.set, ph)
		if err != nil {
			t.Fatal(err)
		}
		return files[0].Content, strings.Join(files[0].Warnings, "\n")
	}
	if body, _ := file(); !strings.Contains(body, "static.syslog.server = 192.168.1.9\n") || strings.Contains(body, "log.lan") {
		t.Errorf("the file does not name the checked address:\n%s", body)
	}
	dns["log.lan"] = "198.51.100.7"
	e.clock.Add(resolverKeep)
	if body, warnings := file(); !strings.Contains(body, "static.syslog.enable = 0\n") || strings.Contains(body, "static.syslog.server") || !strings.Contains(warnings, "log.lan") {
		t.Errorf("a name that went outside: warnings %q\n%s", warnings, body)
	}
	// A name without an address for the moment leaves the phone as it is
	delete(dns, "log.lan")
	e.clock.Add(resolverKeep)
	if body, warnings := file(); strings.Contains(body, "static.syslog") || !strings.Contains(warnings, "log.lan") {
		t.Errorf("a name that does not resolve: warnings %q\n%s", warnings, body)
	}
	e.set.SyslogOutside = true
	if body, _ := file(); !strings.Contains(body, "static.syslog.server = log.lan\n") {
		t.Errorf("allowed outside, the name is missing:\n%s", body)
	}
}

// Text a person types stays one value in every maker's file: it is refused
// or escaped, and adds no setting of its own.
func TestATypedValueStaysOneValue(t *testing.T) {
	e := newTestEnv(t)
	e.set.SyslogOutside, e.set.FirmwareHosts = true, []string{"firmware.example.net"}
	try := []string{"a\nstatic.injected = 1", "a\r\nb", "a\u2028b", `"/><item name="injected">1</item>`, "]]></firmware><injected>1</injected>",
		"--><injected/>", `a" SET injected "1`, "a&injected;", "# injected", "%NULL", "$injected"}
	for i, model := range []string{"yealink-t54w", "yealink-w70b", "snom-d385", "snom-m900", "grandstream-grp2614", "grandstream-gxp1628", "cisco-ata191", "fanvil-x1s"} {
		if e.svc.Catalog.Model(model) == nil {
			t.Fatalf("no model %s", model)
		}
		ph := e.phone(fmt.Sprintf("00005e0053%02x", i+1), model, "17")
		lines := func(s PhoneSettings) (int, bool) {
			ph.Settings = s
			if e.svc.CheckPhone(ph) != nil {
				return 0, false
			}
			files, err := e.svc.Preview(context.Background(), e.set, ph)
			if err != nil {
				return 0, false
			}
			n := 0
			for _, f := range files {
				n += strings.Count(f.Content, "\n")
				if strings.Contains(f.Content[:min(100, len(f.Content))], "<?xml") {
					xmlTexts(t, model, f.Content)
				}
			}
			return n, true
		}
		for _, with := range []func(v string) PhoneSettings{
			func(v string) PhoneSettings {
				return PhoneSettings{Firmware: &FirmwareSet{URL: "https://firmware.example.net/" + v}}
			},
			func(v string) PhoneSettings { return PhoneSettings{Syslog: &SyslogSet{Host: v}} },
			func(v string) PhoneSettings {
				return PhoneSettings{Phonebook: &PhonebookSet{URL: "https://book.example.net/b.xml", Name: v}}
			},
			func(v string) PhoneSettings {
				return PhoneSettings{Phonebook: &PhonebookSet{URL: "https://book.example.net/" + v, Name: "Book"}}
			},
			func(v string) PhoneSettings {
				return PhoneSettings{Paging: []PagingSet{{Address: "239.1.1.1:5000", Label: v}}}
			},
			func(v string) PhoneSettings { return PhoneSettings{Paging: []PagingSet{{Address: v}}} },
		} {
			plain, plainOK := lines(with("plain"))
			for _, v := range try {
				if n, ok := lines(with(v)); ok && plainOK && n > plain {
					t.Errorf("%s: %q adds %d lines", model, v, n-plain)
				}
			}
		}
		if err := e.store.DeletePhone(context.Background(), ph.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// xmlTexts fails when a file is no XML or holds an element or attribute
// named by a typed value.
func xmlTexts(t *testing.T, model, content string) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(content))
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Errorf("%s: %v", model, err)
			return
		}
		if el, ok := tok.(xml.StartElement); ok {
			if el.Name.Local == "injected" {
				t.Errorf("%s: a typed value became an element", model)
			}
			for _, a := range el.Attr {
				if a.Name.Local == "name" && a.Value == "injected" {
					t.Errorf("%s: a typed value became a setting", model)
				}
			}
		}
	}
}

// Targets saved before the rules do not reach the file, and the preview
// says so.
func TestTargetsTheRulesRefuseStayOutOfTheFile(t *testing.T) {
	e := newTestEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	ph.Settings.Firmware = &FirmwareSet{URL: "http://firmware.example.net/t54w.rom"}
	ph.Settings.Syslog = &SyslogSet{Host: "198.51.100.7"}
	files, err := e.svc.Preview(context.Background(), e.set, ph)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(files[0].Content, "firmware.url") || strings.Contains(files[0].Content, "static.syslog.server") {
		t.Errorf("the file holds a refused target:\n%s", files[0].Content)
	}
	if w := strings.Join(files[0].Warnings, "\n"); !strings.Contains(w, "http://firmware.example.net/t54w.rom") || !strings.Contains(w, "198.51.100.7") {
		t.Errorf("warnings: %s", w)
	}
	e.set.SyslogOutside = true
	e.set.FirmwareHosts = []string{"firmware.example.net"}
	ph.Settings.Firmware.URL = "https://firmware.example.net/t54w.rom"
	if files, err = e.svc.Preview(context.Background(), e.set, ph); err != nil || !strings.Contains(files[0].Content, "static.syslog.server = 198.51.100.7") ||
		!strings.Contains(files[0].Content, "static.firmware.url = https://firmware.example.net/t54w.rom") {
		t.Errorf("allowed targets are missing: %v", err)
	}
}

// The transfer method of a phone wins over the server's, each maker gets
// its own value, and nothing is written while nobody chose one (PHN-24).
func TestTheTransferMethodReachesEachMakersFile(t *testing.T) {
	e := newTestEnv(t)
	for i, tc := range []struct{ model, blind, attended, never string }{
		{"yealink-t54w", "transfer.dsskey_deal_type = 2", "transfer.dsskey_deal_type = 1", "dsskey_deal_type"},
		{"snom-d385", ">blind</quick_transfer>", ">attended</quick_transfer>", "quick_transfer"},
		{"grandstream-grp2614", `modeViaVpk">BlindTransfer<`, `modeViaVpk">AttendedTransfer<`, "modeViaVpk"},
		{"grandstream-gxp1628", `<P8390>0<`, `<P8390>1<`, "P8390"},
		{"grandstream-ghp630", `modeviavpk">BlindTransfer<`, `modeviavpk">AttendedTransfer<`, "modeviavpk"},
	} {
		ph := e.phone(fmt.Sprintf("00005e0053%02x", i+1), tc.model, "17")
		body := func() string {
			t.Helper()
			files, err := e.svc.Preview(context.Background(), e.set, ph)
			if err != nil {
				t.Fatalf("%s: %v", tc.model, err)
			}
			return files[0].Content
		}
		if strings.Contains(body(), tc.never) {
			t.Errorf("%s: a method nobody chose", tc.model)
		}
		e.set.KeyTransfer = KeyTransferBlind
		if !strings.Contains(body(), tc.blind) {
			t.Errorf("%s: the server's method is missing", tc.model)
		}
		ph.Settings.KeyTransfer = KeyTransferAttended
		if !strings.Contains(body(), tc.attended) {
			t.Errorf("%s: the phone's own method is missing", tc.model)
		}
		e.set.KeyTransfer = ""
		if err := e.store.DeletePhone(context.Background(), ph.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// A flood of made-up announcements cannot fill the list or push other
// phones out, old ones expire, and what a phone says is cleaned.
func TestAPnPFloodPushesOutOnlyItself(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	p := &PnP{Now: func() time.Time { return now }}
	add := func(mac, address string) {
		now = now.Add(time.Millisecond)
		p.remember(PnPPhone{MAC: mac, Vendor: "Yealink\r\n\x1b[31m", Model: strings.Repeat("x", 500), Address: address, At: now})
	}
	add("001565aabb01", "192.168.1.20")
	for i := range 2000 {
		add(fmt.Sprintf("0200%08x", i), "192.168.1.66")
	}
	if seen := p.Seen(); len(seen) != 1+pnpPerAddress {
		t.Fatalf("%d phones after a flood from one address", len(seen))
	}
	for i := range 4000 {
		add(fmt.Sprintf("0400%08x", i), fmt.Sprintf("10.0.%d.%d", i/8/250, i/8%250))
	}
	seen := p.Seen()
	real := false
	for _, ph := range seen {
		real = real || ph.MAC == "001565aabb01"
	}
	if len(seen) > pnpMax || !real {
		t.Errorf("%d phones, the real one kept: %v", len(seen), real)
	}
	// A phone that starts while the list is full is listed, and stays while
	// the flood goes on for a while
	add("001565aabb02", "192.168.1.21")
	for i := range 100 {
		add(fmt.Sprintf("0600%08x", i), fmt.Sprintf("10.1.0.%d", i))
	}
	if seen := p.Seen(); len(seen) != pnpMax || !slices.ContainsFunc(seen, func(ph PnPPhone) bool { return ph.MAC == "001565aabb02" }) {
		t.Errorf("%d phones, and the new one is not among them", len(seen))
	}
	if seen[0].Vendor != "Yealink[31m" || len(seen[0].Model) != pnpText {
		t.Errorf("vendor %q, model of %d characters", seen[0].Vendor, len(seen[0].Model))
	}
	now = now.Add(pnpKeep + time.Second)
	if n := len(p.Seen()); n != 0 {
		t.Errorf("%d phones after a day", n)
	}
}

// Only phones in the server's networks are listed and answered, and a
// sender gets no more answers than a phone needs.
func TestPnPAnswersItsOwnNetworksWithinLimits(t *testing.T) {
	e := newTestEnv(t)
	p := e.svc.PnP
	p.Now = e.svc.Now
	answers := 0
	from := func(address string) {
		t.Helper()
		a := &net.UDPAddr{IP: net.ParseIP(address), Port: 5060}
		if err := p.Handle(context.Background(), []byte(snomPnPSubscribe), a, a, func([]byte, *net.UDPAddr) error { answers++; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	from("198.51.100.7")
	if answers != 0 || len(p.Seen()) != 0 {
		t.Fatalf("an address outside: %d answers, %d in the list", answers, len(p.Seen()))
	}
	for range 3 * pnpPerMinuteAddress {
		from("192.168.10.67")
	}
	if answers != 2*pnpPerMinuteAddress {
		t.Errorf("%d answers to one sender", answers)
	}
	for i := range 2 * pnpPerMinute {
		from(fmt.Sprintf("10.0.%d.%d", i/250, i%250+1))
	}
	if answers > 2*pnpPerMinute {
		t.Errorf("%d answers in a minute", answers)
	}
	e.clock.Add(time.Minute)
	answers = 0
	from("192.168.10.67")
	if answers != 2 {
		t.Errorf("%d answers in the next minute", answers)
	}
	if p.SetState(PnPOff); len(p.Seen()) != 0 {
		t.Error("turning SIP PnP off keeps the list")
	}
}

// The state says why no phone is found: the setting is off, or another
// program holds the port.
func TestThePnPStateFollowsTheListener(t *testing.T) {
	p := &PnP{}
	if off, on := p.State(false), p.State(true); off != PnPOff || on != PnPStarting {
		t.Errorf("before the listener ran: %s and %s", off, on)
	}
	p.SetState(PnPBlocked)
	if off, on := p.State(false), p.State(true); off != PnPOff || on != PnPBlocked {
		t.Errorf("with the port taken: %s and %s", off, on)
	}
}

func TestADiscoveredPhoneFindsItsModel(t *testing.T) {
	c, _ := testDrivers(t)
	for _, tc := range []struct{ vendor, model, want string }{
		{"Yealink", "SIP-T54W", "yealink-t54w"}, {"yealink", "T46G", "yealink-t46g"}, {"snom", "snomD385", "snom-d385"},
		{"Snom", "D385", "snom-d385"}, {"Grandstream", "GRP2614", "grandstream-grp2614"}, {"Yealink", "T58", "yealink-t58a"},
		{"Yealink", "T58V", "yealink-t58v"}, {"OEM", "OEM", ""}, {"Yealink", "", ""}, {"snom", "T54W", ""},
	} {
		got := ""
		if m := c.DiscoveredModel(tc.vendor, tc.model); m != nil {
			got = m.ID
		}
		if got != tc.want {
			t.Errorf("%s %s: %q, want %q", tc.vendor, tc.model, got, tc.want)
		}
	}
}

// A log server or phone book removed here is switched off on the phone, in
// each maker's own words: a file that only leaves it out changes nothing.
func TestARemovedSettingIsSwitchedOff(t *testing.T) {
	c, drivers := testDrivers(t)
	for model, want := range map[string][]string{
		"yealink-t54w":        {"static.syslog.enable = 0\n", "remote_phonebook.data.1.url = %NULL%\n", "features.remote_phonebook.enable = 0\n"},
		"yealink-w80dm":       {"static.syslog.enable = 0\n", "remote_phonebook.data.1.url = %NULL%\n", "features.remote_phonebook.enable = 0\n"},
		"snom-d385":           {`<syslog_server perm="R"></syslog_server>`},
		"snom-m900":           {"<syslog_server></syslog_server>"},
		"snom-c520":           {"log.syslog_enable = 0\n"},
		"grandstream-grp2614": {`<item name="maintain.syslog.level">None</item>`, `<item name="maintain.syslog.server"></item>`, `<item name="phonebook.download.mode">Disabled</item>`},
		"grandstream-gxp1628": {"<P207></P207>", "<P208>0</P208>"},
		"cisco-ata191":        {"<Syslog_Server_IP></Syslog_Server_IP>"},
		"mitel-6863i":         {"log server ip: 0.0.0.0\n"},
		"panasonic-hdv130":    {"SYSLOG_ADDR=\"\"\r\n"},
		"avaya-j129":          {"SET LOGSRVR \"\"\n"},
		"algo-8301":           {"log.method = local\n"},
		"mediatrix-4102s":     {"Nlm.SyslogRemoteHost = \"\"\n"},
	} {
		m := c.Model(model)
		if m == nil {
			t.Fatalf("no model %s", model)
		}
		mac := macFor(m.VendorID)
		p := sampleProfile(model, mac, 1)
		p.Keys, p.Syslog, p.Phonebook = nil, nil, nil
		var body strings.Builder
		for _, spec := range drivers[m.VendorID].Files(m, mac) {
			r, err := drivers[m.VendorID].Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac})
			if err != nil {
				t.Fatalf("%s: %v", model, err)
			}
			body.Write(r.Body)
		}
		for _, w := range want {
			if !strings.Contains(body.String(), w) {
				t.Errorf("%s: the file lacks %q", model, w)
			}
		}
	}
}

// slowDNS answers as inner does once ready is closed, and an asker that
// goes away before with its own error.
type slowDNS struct {
	inner Resolver
	asked chan struct{}
	ready chan struct{}
}

func (d *slowDNS) LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error) {
	d.asked <- struct{}{}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-d.ready:
		return d.inner.LookupNetIP(ctx, network, host)
	}
}

// A request that ends while a name is looked up leaves nothing behind for
// the next one; a name that does not resolve is remembered.
func TestADroppedRequestIsNoAnswerForAName(t *testing.T) {
	dns := &slowDNS{inner: fakeDNS{"log.lan": "192.168.1.9"}, asked: make(chan struct{}, 10), ready: make(chan struct{})}
	cache := &resolverCache{inner: dns, now: time.Now}
	set := Settings{BaseURL: "https://pbx.example.com"}
	ctx, hangUp := context.WithCancel(context.Background())
	done := make(chan error)
	go func() {
		_, err := set.SyslogTarget(ctx, "log.lan", cache)
		done <- err
	}()
	<-dns.asked
	hangUp()
	if err := <-done; err == nil {
		t.Fatal("the dropped request got an answer")
	}
	close(dns.ready)
	if got, err := set.SyslogTarget(context.Background(), "log.lan", cache); err != nil || got != "192.168.1.9" {
		t.Errorf("the next request: %q %v", got, err)
	}
	for range 2 {
		if _, err := set.SyslogTarget(context.Background(), "unknown.lan", cache); err == nil {
			t.Error("an unknown name resolved")
		}
	}
	if n := len(dns.asked); n != 2 {
		t.Errorf("%d lookups after the dropped one, want one for each name", n)
	}
}

// A maker without Luxembourg's tones gives its phones Germany's, which are the
// same by the ITU's list; for any other country it lacks, the phone keeps its
// own and says so (#1285).
func TestAPhoneTakesTheSameTonesOfAnotherCountry(t *testing.T) {
	c, _ := testDrivers(t)
	for _, vendor := range []string{"yealink", "snom", "auerswald"} {
		v := c.Vendor(vendor)
		warned := 0
		warn := func(string, ...any) { warned++ }
		if got, want := lookup(v, "tones", "LU", "country", warn), lookup(v, "tones", "DE", "country", warn); got == "" || got != want || warned != 0 {
			t.Errorf("%s: Luxembourg gets %q, Germany %q, %d warnings", vendor, got, want, warned)
		}
		for i, country := range []string{"IE", "LI"} {
			if got := lookup(v, "tones", country, "country", warn); got != "" || warned != i+1 {
				t.Errorf("%s: %s gets %q, %d warnings", vendor, country, got, warned)
			}
		}
	}
}
