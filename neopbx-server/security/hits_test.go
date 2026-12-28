package security

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// TestOnlyBlocksThatKeepSomebodyOutAreHits: of all blocks those count from
// where a phone registered last, once Asterisk does not spare its address any
// more, and from where somebody signed in tried. A network is one hit with all
// it keeps out, a feed's address one of its own. Where the phones were is
// known after a restart too, until a phone is removed.
func TestOnlyBlocksThatKeepSomebodyOutAreHits(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		now := time.Now().UTC().Truncate(time.Second)
		block := func(network, entry, feed string, reach Reach) Rule {
			r := rule(t, ActionBlock, network)
			r.EntryID, r.FeedID, r.Reach = entry, feed, reach
			return r
		}
		rules := []Rule{block("203.0.113.0/24", "4", "", ReachAll), block("198.51.100.4/32", "", "3", ReachAll),
			block("192.0.2.1/32", "5", "", ReachAll), block("192.0.2.0/28", "", "3", ReachAll), block("192.0.2.200/32", "6", "", ReachSIP)}
		contacts := map[string][]netip.Addr{
			"dev-7": {netip.MustParseAddr("203.0.113.9")}, "dev-8": {netip.MustParseAddr("198.51.100.4")}, "dev-9": {netip.MustParseAddr("192.0.2.99")},
			"trk-1": {netip.MustParseAddr("192.0.2.1")},
		}
		m := &pbx.Model{}
		m.Asterisk.System.UDP = astconf.Listener{Enabled: true, Port: 5060}
		m.Asterisk.Devices = []astconf.Device{{ID: "7"}, {ID: "8"}, {ID: "9"}}
		t.Cleanup(func() { lastSIP.Store(nil) })
		stamp := store.TimeValue(now)
		ext, err := db.Insert(t.Context(), `INSERT INTO extensions (number, department_id, name, created_at, updated_at)
			VALUES ('201', (SELECT MIN(id) FROM departments), 'Ada', ?, ?)`, stamp, stamp)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range m.Asterisk.Devices {
			if _, err := db.Exec(t.Context(), `INSERT INTO devices (id, extension_id, name, kind, sip_password, created_at, updated_at)
				VALUES (?, ?, 'Desk phone', 'phone', 'sealed', ?, ?)`, d.ID, ext, stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		start := func() (*Service, func()) {
			s := New(Options{DB: db, Now: func() time.Time { return now }})
			if err := s.Load(t.Context()); err != nil {
				t.Fatal(err)
			}
			s.matcher.Store(NewMatcher(rules))
			b := &SIPBlocker{S: s, Reason: FirewallOff, Now: s.now, Contacts: func(context.Context) (map[string][]netip.Addr, error) { return contacts, nil }}
			s.SetSIPBlocker(b)
			return s, func() {
				t.Helper()
				for range 2 {
					if err := (Part{S: s}).Fill(t.Context(), m); err != nil {
						t.Fatal(err)
					}
					b.refresh(t.Context())
				}
				s.saveDevices(t.Context())
			}
		}
		s, look := start()
		look()
		if hits := s.Hits(); len(hits) != 0 {
			t.Errorf("phones that are registered are hit: %+v", hits)
		}
		contacts = nil
		now = now.Add(25 * time.Hour)
		check := func(s *Service) {
			t.Helper()
			hits := s.Hits()
			if len(hits) != 2 {
				t.Fatalf("hits %+v", hits)
			}
			if h := hits[0]; h.Address != "198.51.100.4" || h.FeedID != "3" || h.EntryID != "" || len(h.Devices) != 1 || h.Devices[0] != "8" {
				t.Errorf("the feed's: %+v", h)
			}
			if h := hits[1]; h.Address != "203.0.113.9" || h.EntryID != "4" || len(h.Devices) != 1 || h.Devices[0] != "7" {
				t.Errorf("the entry's: %+v", h)
			}
		}
		look()
		check(s)
		s, look = start()
		look()
		check(s)

		s.Tried("5", "203.0.113.50")
		s.Tried("6", "192.0.2.200")
		if hits := s.Hits(); len(hits) != 2 || hits[0].EntryID != "4" || len(hits[0].Accounts) != 1 || hits[0].Accounts[0] != "5" || len(hits[0].Devices) != 1 {
			t.Errorf("with somebody signed in: %+v", hits)
		}
		s.matcher.Store(NewMatcher(append(rules, rule(t, ActionAllow, "198.51.100.4/32"))))
		if hits := s.Hits(); len(hits) != 1 {
			t.Errorf("an allowed address is still a hit: %+v", hits)
		}

		if _, err := db.Exec(t.Context(), `DELETE FROM devices WHERE id = 7`); err != nil {
			t.Fatal(err)
		}
		look()
		row, _, err := db.GetConfig(t.Context(), keyDevices)
		if err != nil || strings.Contains(row, `"7"`) || !strings.Contains(row, `"8"`) {
			t.Errorf("after phone 7 was removed: %s %v", row, err)
		}
	})
}
