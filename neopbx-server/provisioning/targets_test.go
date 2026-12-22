package provisioning

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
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

// A phone loads its firmware over https or from this server alone.
func TestAFirmwareAddressIsHTTPSOrThisServer(t *testing.T) {
	set := Settings{BaseURL: "https://pbx.example.com", SIPHost: "sip.example.com"}
	for url, ok := range map[string]bool{
		"https://firmware.example.net/t54w.rom": true, "http://pbx.example.com/firmware/t54w.rom": true,
		"http://SIP.example.com:8080/t54w.rom": true, "http://firmware.example.net/t54w.rom": false,
		"http://pbx.example.com.evil.example/t54w.rom": false, "http://pbx.example.com@evil.example/t54w.rom": false,
		"https://user:secret@firmware.example.net/t54w.rom": false, "ftp://pbx.example.com/t54w.rom": false,
		"https:///t54w.rom": false, "//pbx.example.com/t54w.rom": false,
	} {
		if err := set.CheckFirmware(&FirmwareSet{URL: url}); (err == nil) != ok {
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
	} {
		if err := set.CheckSyslog(context.Background(), &SyslogSet{Host: host}, dns); (err == nil) != ok {
			t.Errorf("%s: %v", host, err)
		}
	}
	set.SyslogOutside = true
	if err := set.CheckSyslog(context.Background(), &SyslogSet{Host: "198.51.100.7"}, dns); err != nil {
		t.Errorf("with the setting on: %v", err)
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
	if strings.Contains(files[0].Content, "firmware.url") || strings.Contains(files[0].Content, "static.syslog") {
		t.Errorf("the file holds a refused target:\n%s", files[0].Content)
	}
	if w := strings.Join(files[0].Warnings, "\n"); !strings.Contains(w, "http://firmware.example.net/t54w.rom") || !strings.Contains(w, "198.51.100.7") {
		t.Errorf("warnings: %s", w)
	}
	e.set.SyslogOutside = true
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
	if seen[0].Vendor != "Yealink[31m" || len(seen[0].Model) != pnpText {
		t.Errorf("vendor %q, model of %d characters", seen[0].Vendor, len(seen[0].Model))
	}
	now = now.Add(pnpKeep + time.Second)
	if n := len(p.Seen()); n != 0 {
		t.Errorf("%d phones after a day", n)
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
