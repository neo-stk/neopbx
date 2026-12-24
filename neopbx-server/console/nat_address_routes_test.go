package console

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// natSource is a server's model with one line, whose id is the first line's
// of the store.
type natSource struct{ controlSource }

func (s *natSource) Model(ctx context.Context) (pbx.Model, error) {
	m, err := s.controlSource.Model(ctx)
	m.Asterisk.Trunks = []astconf.Trunk{{ID: "1", Mode: astconf.TrunkAddress, Host: "sip.provider.example", Transport: astconf.TransportUDP, Codecs: []string{"alaw"}}}
	return m, err
}

// A server on a private address without an external one says on Admin Home
// which line may have no sound, and that the row leads to the setting (#156).
func TestAMissingExternalAddressIsOnAdminHome(t *testing.T) {
	db := storetest.Migrated(t)
	calls, err := calling.New(db, "a-test-secret-of-length")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	service, err := pbx.New(pbx.Options{ConfigDir: dir, Source: &natSource{controlSource{dir: dir}}, Control: &pbxControl{},
		Link: controlLink{fake.New(intclock.Real(), fake.Options{})}, Directory: calls.Directory(), Routing: calls.Directory(),
		Lookup: func(_ context.Context, name string) ([]netip.Addr, error) {
			if name != "sip.provider.example" {
				return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
			}
			return []netip.Addr{netip.MustParseAddr("198.51.100.7")}, nil
		},
		SendsFrom: func(netip.Addr) (netip.Addr, bool) { return netip.MustParseAddr("192.168.7.10"), true }})
	if err != nil {
		t.Fatal(err)
	}
	service.Start(t.Context())
	t.Cleanup(service.Stop)
	s := newServerWith(t, db, nil, func(o *Options) { o.Calling, o.PBX = calls, service })
	owner := s.setup()
	owner.stepUp(ownerPassword)
	if id := owner.do("POST", "/api/trunks", map[string]any{"name": "Office line", "template_id": "generic", "transport": "udp",
		"settings": map[string]any{"mode": "address", "host": "sip.provider.example"}}).want(t, 201, "line").data()["id"]; id != "1" {
		t.Fatalf("the line's id is %v", id)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
		newSchemaCheck(t).want(h, "ConsoleHome")
		if row := homeAttentionMap(t, h)[overview.AttentionNATAddress]; row != nil {
			d, _ := row["details"].(map[string]any)
			if d["problem"] != astconf.NATExternalMissing || d["names"] != "Office line" || row["href"] != "/admin/settings/network#nat-group" {
				t.Errorf("row %v", row)
			}
			return
		}
		if time.Now().After(end) {
			t.Fatalf("no row for the missing external address: %v", h["attention"])
		}
	}
}

// A line can be set to IPv6 towards its provider only while SIP over IPv6 is
// on, by hand and from a template, and IPv6 stays on while such a line needs
// it (#2657).
func TestALineSetToIPv6NeedsIPv6OnTheServer(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		line := map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "sip.example.net", "ip_version": "ipv6"}}
		if a := owner.do("POST", "/api/trunks", line); a.status != 400 || a.code() != "trunk_ipv6_off" {
			t.Fatalf("a line over IPv6 with IPv6 off: %d %s", a.status, a.code())
		}
		owner.do("PATCH", "/api/settings/network", map[string]any{"sip_ipv6": "on"}).want(t, 200, "IPv6 on")
		made := owner.do("POST", "/api/trunks", line).want(t, 201, "a line over IPv6").data()
		newSchemaCheck(t).want(made, "Trunk")
		if v := made["settings"].(map[string]any)["ip_version"]; v != "ipv6" {
			t.Errorf("ip_version %v", v)
		}
		if a := owner.do("PATCH", "/api/settings/network", map[string]any{"sip_ipv6": "off"}); a.status != 409 || !strings.Contains(a.errText(), "Carrier") {
			t.Errorf("IPv6 off under the line: %d %s", a.status, a.errText())
		}
		if a := owner.do("PATCH", "/api/trunks/"+made["id"].(string), map[string]any{"settings": map[string]any{"mode": "address", "host": "sip.example.net", "ip_version": "ipv5"}}); a.status != 400 || a.code() != "trunk_invalid" {
			t.Errorf("an unknown version: %d %s", a.status, a.code())
		}
	})
}
