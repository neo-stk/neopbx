package console

import (
	"context"
	"net/netip"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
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
		if a := owner.do("PATCH", "/api/trunks/"+id, map[string]any{"settings": map[string]any{"mode": "address", "host": "sip.example.net",
			"match": []string{"loop.example.net"}}}); a.status != 400 || a.code() != "trunk_host_is_local" {
			t.Fatalf("a provider address that leads to the server: %d %s", a.status, a.code())
		}
	})
}
