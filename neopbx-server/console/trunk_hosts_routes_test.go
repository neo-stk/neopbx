package console

import (
	"context"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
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
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); s.srv.Deps().Calling.Directory().Run(ctx) }()
		t.Cleanup(func() { cancel(); <-done })
		until := func(when, want string) {
			t.Helper()
			for deadline := time.Now().Add(20 * time.Second); pairs() != want; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("%s: %s, want %s", when, pairs(), want)
				}
			}
		}
		until("after the second line", `[["sip.example.net","voip.example.org"]]`)
		owner.do("PATCH", "/api/trunks/"+other, map[string]any{"settings": map[string]any{"mode": "address", "host": "other.example.org"}}).want(t, 200, "another host")
		until("after the change", `[["other.example.org","sip.example.net"]]`)
		if a := owner.do("PATCH", "/api/trunks/"+id, map[string]any{"settings": map[string]any{"mode": "address", "host": "sip.example.net",
			"match": []string{"loop.example.net"}}}); a.status != 400 || a.code() != "trunk_host_is_local" {
			t.Fatalf("a provider address that leads to the server: %d %s", a.status, a.code())
		}
	})
}

// A save of a line does not wait for a resolver that gives no answer: the
// names are looked up afterwards, and until then the line is at a provider of
// its own (#2798).
func TestASavedLineDoesNotWaitForItsNames(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		answers := make(chan struct{})
		s := newServerWith(t, db, nil, func(o *Options) {
			c, err := calling.New(o.Store, o.Secret)
			if err != nil {
				t.Fatal(err)
			}
			c.SetLookup(func(ctx context.Context, _ string) ([]netip.Addr, error) {
				select {
				case <-answers:
					return []netip.Addr{netip.MustParseAddr("203.0.113.20")}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			})
			o.Calling = c
		})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		if err := db.InTx(context.Background(), func(tx *store.Tx) error { return access.SetMultiCompany(context.Background(), tx, true) }); err != nil {
			t.Fatal(err)
		}
		save := func(method, path string, status int, body map[string]any) string {
			t.Helper()
			start := time.Now()
			id := owner.do(method, path, body).want(t, status, "save").data()["id"].(string)
			// A lookup is given up after 3 seconds
			if took := time.Since(start); took > 2*time.Second {
				t.Errorf("%s %s took %v", method, path, took)
			}
			return id
		}
		line := func(host string) map[string]any {
			return map[string]any{"name": host, "template_id": "generic", "transport": "udp", "settings": map[string]any{"mode": "address", "host": host}}
		}
		first := save("POST", "/api/trunks", 201, line("sip.example.net"))
		second := save("POST", "/api/trunks", 201, line("voip.example.org"))
		save("PATCH", "/api/trunks/"+second, 200, map[string]any{"name": "Carrier too"})

		dir := s.srv.Deps().Calling.Directory()
		sameAs := func() []string {
			t.Helper()
			r, err := dir.Routing(context.Background())
			if err != nil {
				return nil
			}
			return r.Trunks[first].SameAs
		}
		if got := sameAs(); len(got) != 0 {
			t.Errorf("before the lookup the line is at the provider of %v", got)
		}
		close(answers)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); dir.Run(ctx) }()
		t.Cleanup(func() { cancel(); <-done })
		for deadline := time.Now().Add(20 * time.Second); !slices.Equal(sameAs(), []string{second}); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("after the lookup the line is at the provider of %v, want %s", sameAs(), second)
			}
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

// A host in a short form of an IPv4 address is refused with a hint, wherever a
// line has one. A line that had it before is still edited (#3030).
func TestAShortAddressOfALineIsRefused(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		line := func(name, host string, more map[string]any) map[string]any {
			settings := map[string]any{"mode": "address", "host": host}
			maps.Copy(settings, more)
			return map[string]any{"name": name, "template_id": "generic", "transport": "udp", "settings": settings}
		}
		refused := func(what string, a answer) {
			t.Helper()
			if a.status != 400 || a.code() != "trunk_host_short" || !strings.Contains(a.errText(), "10.0.0.1") {
				t.Errorf("%s: %d %s %s", what, a.status, a.code(), a.errText())
			}
		}
		refused("the host", owner.do("POST", "/api/trunks", line("A", "10.1", nil)))
		refused("the proxy", owner.do("POST", "/api/trunks", line("A", "203.0.113.5", map[string]any{"outbound_proxy": "10.1"})))
		refused("a provider address", owner.do("POST", "/api/trunks", line("A", "203.0.113.5", map[string]any{"match": []string{"0x0a.1"}})))
		id := owner.do("POST", "/api/trunks", line("Carrier", "203.0.113.5", nil)).want(t, 201, "a full address").data()["id"].(string)
		if _, err := db.Exec(t.Context(), `UPDATE trunks SET settings = REPLACE(settings, '203.0.113.5', '10.1') WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		owner.do("PATCH", "/api/trunks/"+id, map[string]any{"name": "Carrier 2"}).want(t, 200, "the name of a line that had one")
		refused("another one", owner.do("PATCH", "/api/trunks/"+id, map[string]any{"settings": map[string]any{"mode": "address", "host": "10.2"}}))
	})
}
