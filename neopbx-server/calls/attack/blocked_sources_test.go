//go:build calls

package attack_test

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

// TestAPhoneCallsEmergencyNumbersWhateverBlockedItsAddress: with the address
// list as the server writes it for the module, a phone that never registered
// calls 112 with audio from an address an admin blocked, a feed names or the
// protection blocked by itself, and reaches nothing else. The call is an
// event with its address.
func TestAPhoneCallsEmergencyNumbersWhateverBlockedItsAddress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := storetest.Migrated(t)
	var feed string
	sec := security.New(security.Options{DB: db, Fetch: func(context.Context, string) ([]byte, error) { return []byte(feed), nil }})
	sec.SetSIPBlocker(&security.SIPBlocker{S: sec, Reason: security.FirewallOff, InModule: func() bool { return true }})
	p := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1", Offline: true}}},
			{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1", Offline: true}}},
		},
		Carrier:           &carriersim.Options{},
		EmergencyCallerID: carriersim.AddressDID(1),
		Routing:           func(p *calls.PBX) *engine.Routing { return calls.SimRouting(p, nil) },
		Engine: func(_ *calls.PBX, cfg *engine.Config) {
			cfg.FromBlocked = func(dev engine.Device, source string) (string, bool) { return sec.FromBlocked(dev.ID, dev.Web, source) }
			cfg.BlockedCall = func(b engine.BlockedCall) {
				sec.EmergencyCall(ctx, security.EmergencyCall{Address: b.Address, Extension: b.Extension, Number: b.Number})
			}
		},
	})
	// The phone is in a container of its own: the test's address is the server's
	sc := startScanner(t, p.Sandbox, p.Asterisk.IP+":5060")
	ip, password := sc.IP, p.DevicePassword("a1")
	load := func() {
		t.Helper()
		sec.Changed(ctx)
		m := pbx.Model{Asterisk: p.Config}
		if err := (security.Part{S: sec}).Fill(ctx, &m); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Reconfigure(ctx, func(c *astconf.Config) { c.Blocked = m.Asterisk.Blocked }); err != nil {
			t.Fatal(err)
		}
	}
	tx := func(f func(tx *store.Tx) error) {
		t.Helper()
		if err := db.InTx(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	name, url, on := "List", "https://feed.example.com/list.txt", true
	for i, by := range []struct {
		what       string
		block, end func()
	}{
		{"an admin", func() {
			tx(func(tx *store.Tx) error {
				_, err := security.CreateEntry(ctx, tx, time.Now(), security.NewEntry{Action: security.ActionBlock, Address: ip, Source: security.SourceManual})
				return err
			})
		}, func() {
			tx(func(tx *store.Tx) error { _, err := tx.Exec(ctx, `DELETE FROM security_addresses`); return err })
		}},
		{"a feed", func() {
			feed = netip.MustParsePrefix(ip+"/28").Masked().String() + "\n"
			var id int64
			tx(func(tx *store.Tx) (err error) {
				id, err = security.CreateFeed(ctx, tx, time.Now(), security.FeedFields{Name: &name, URL: &url, Enabled: &on})
				return err
			})
			if _, err := sec.FetchFeed(ctx, id); err != nil {
				t.Fatal(err)
			}
		}, func() {
			tx(func(tx *store.Tx) error {
				list, _, err := security.ListFeeds(ctx, tx, 1, 0)
				if err != nil || len(list) == 0 {
					return err
				}
				_, err = tx.Exec(ctx, `DELETE FROM security_feed_addresses`)
				return err
			})
		}},
		{"the protection", func() {
			tx(func(tx *store.Tx) error {
				_, err := security.CreateEntry(ctx, tx, time.Now(), security.NewEntry{Action: security.ActionBlock, Address: ip, Source: security.SourceSIPPassword})
				return err
			})
		}, func() {}},
	} {
		by.block()
		load()
		if v := sec.Check(ip); !v.Blocked() {
			t.Fatalf("blocked by %s: %+v", by.what, v)
		}
		for mode, want := range map[string]int{"right": 403, "call:202": 403, "call:112": 200} {
			if got := sc.run(mode, "dev-a1", password, 1)[0]; got != want {
				t.Errorf("at an address blocked by %s, %s: %d, want %d", by.what, mode, got, want)
			}
		}
		waitFor(t, "the event", 10*time.Second, func() bool {
			list, total, err := security.ListEvents(ctx, db, security.EventFilter{Kind: security.EventKindEmergencyCall, Address: ip}, 1, 0)
			return err == nil && total == i+1 && list[0].Username == "201" && list[0].Detail == "112"
		})
		by.end()
	}
	rec, err := p.WaitEnded(p.Context(), "c1")
	if err != nil || !rec.Emergency {
		t.Fatalf("%+v %v", rec, err)
	}
	noted := false
	for _, s := range rec.Trace {
		noted = noted || s.Kind == engine.TraceBlockedAddress && s.Target.ID == ip
	}
	if !noted || strings.Contains(ip, ":") {
		t.Errorf("the call log does not name %s: %+v", ip, rec.Trace)
	}
	p.AssertIdle(p.Context())
}
