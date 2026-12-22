package console

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// A trunk whose server or provider address is a name that resolves to the
// loopback address is refused when it is made and when it is changed
// (#112): every request from there, such as the web callers', would be
// the trunk's.
func TestATrunkNameThatLeadsToTheServerIsRefused(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, func(o *Options) {
			c, err := calling.New(o.Store, o.Secret)
			if err != nil {
				t.Fatal(err)
			}
			c.SetLookup(func(_ context.Context, name string) ([]netip.Addr, error) {
				if name == "loop.example.net" {
					return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
				}
				return []netip.Addr{netip.MustParseAddr("203.0.113.20")}, nil
			})
			o.Calling = c
		})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		trunk := func(host string, match ...string) map[string]any {
			settings := map[string]any{"mode": "address", "host": host}
			if len(match) > 0 {
				settings["match"] = match
			}
			return map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp", "settings": settings}
		}
		if a := owner.do("POST", "/api/trunks", trunk("loop.example.net")); a.status != 400 || a.code() != "trunk_host_is_local" {
			t.Fatalf("a host that leads to the server: %d %s", a.status, a.code())
		}
		id := owner.do("POST", "/api/trunks", trunk("sip.example.net")).want(t, 201, "a provider's host").data()["id"].(string)
		// A second name of the same server is kept, for the lines that count as
		// one provider's (#2728), and forgotten with its line's name
		second := trunk("voip.example.org")
		second["name"] = "Carrier too"
		other := owner.do("POST", "/api/trunks", second).want(t, 201, "a second name").data()["id"].(string)
		pairs := func() string {
			v, _, err := db.GetConfig(context.Background(), "calling.same_hosts")
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
		if got := pairs(); got != `[["sip.example.net","voip.example.org"]]` {
			t.Errorf("after the second line: %s", got)
		}
		owner.do("PATCH", "/api/trunks/"+other, map[string]any{"settings": map[string]any{"mode": "address", "host": "other.example.org"}}).want(t, 200, "another host")
		if got := pairs(); got != `[["other.example.org","sip.example.net"]]` {
			t.Errorf("after the change: %s", got)
		}
		if a := owner.do("PATCH", "/api/trunks/"+id, map[string]any{"settings": map[string]any{"mode": "address", "host": "sip.example.net",
			"match": []string{"loop.example.net"}}}); a.status != 400 || a.code() != "trunk_host_is_local" {
			t.Fatalf("a provider address that leads to the server: %d %s", a.status, a.code())
		}
	})
}

// trunkNameSource is the fake model with one line whose host is a name.
type trunkNameSource struct{ pbxSource }

func (s *trunkNameSource) Model(ctx context.Context) (pbx.Model, error) {
	m, err := s.pbxSource.Model(ctx)
	m.Asterisk.Trunks = append(m.Asterisk.Trunks, astconf.Trunk{ID: "1", Mode: astconf.TrunkAddress, Host: "sip.example.net",
		Transport: astconf.TransportUDP, Codecs: []string{"alaw"}})
	return m, err
}

// A line whose host name came to lead to the server itself after it was
// saved is left out of Asterisk, and its page and Admin Home say why
// (#112).
func TestALeftOutLineSaysWhyOnItsPageAndHome(t *testing.T) {
	dir := t.TempDir()
	svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: &trunkNameSource{pbxSource{dir: dir}}, Control: &pbxControl{},
		Link: &pbxLink{Fake: fake.New(intclock.Real(), fake.Options{}), out: make(chan asterisk.Event, 16)},
		Lookup: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	svc.Start(context.Background())
	t.Cleanup(svc.Stop)
	s := newPBXServer(t, svc)
	owner := s.setup()
	owner.stepUp(ownerPassword)
	owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
		"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}}).want(t, 201, "line")
	for deadline := time.Now().Add(5 * time.Second); !svc.Connected() || len(svc.LeftOut()) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the line was not left out")
		}
	}
	st := owner.do("GET", "/api/trunks/states", nil).want(t, 200, "states").items()
	if len(st) != 1 || st[0].(map[string]any)["state"] != "down" || st[0].(map[string]any)["reason"] != "host_is_local" {
		t.Errorf("states %v", st)
	}
	home := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
	found := false
	for _, a := range home["attention"].([]any) {
		item := a.(map[string]any)
		if item["kind"] == "lines_down" {
			found = item["details"].(map[string]any)["reason"] == "host_is_local"
		}
	}
	if !found {
		t.Errorf("Home does not say why: %v", home["attention"])
	}
}
