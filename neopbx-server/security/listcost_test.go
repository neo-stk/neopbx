package security

import (
	"context"
	"math/rand/v2"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// An automatic block goes into the list in memory: the list is not read
// from the store again, other processes still see the change through the
// revision row (#462).
func TestAnAutomaticBlockDoesNotReadTheListAgain(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	clk := newClock()
	s := newService(t, db, clk, func(set *Settings) { set.SIPUnknownUsers = 1 })
	before := s.loads.Load()
	rev := s.revision.Load()
	for i := range 20 {
		addr := netip.AddrFrom4([4]byte{203, 0, 113, byte(10 + i)}).String()
		if !fail(s, SourceSIPUnknownUser, addr, 1) {
			t.Fatalf("%s was not blocked", addr)
		}
		if v := s.Check(addr); !v.Blocked() || v.EntryID == "" {
			t.Fatalf("%s: %+v", addr, v)
		}
	}
	if n := s.loads.Load() - before; n != 0 {
		t.Fatalf("20 blocks read the whole list %d times", n)
	}
	saved, _, err := db.GetConfig(ctx, keyRevision)
	if err != nil || saved == rev || saved != s.revision.Load() {
		t.Fatalf("revision %q, before %q, in memory %q (%v)", saved, rev, s.revision.Load(), err)
	}
	// The next reading from the store has the same blocks.
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.Check("203.0.113.29").Blocked() {
		t.Fatal("the block is not in the store")
	}
}

// A large feed is answered by prefix: the verdicts are those of a check of
// every network, and many lookups stay fast (#462).
func TestALargeListIsCheckedByPrefix(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 62))
	var rules []Rule
	for i := range 100000 {
		bits := []int{16, 20, 24, 28, 32}[i%5]
		a := netip.AddrFrom4([4]byte{byte(11 + r.IntN(200)), byte(r.IntN(256)), byte(r.IntN(256)), byte(r.IntN(256))})
		p, _ := a.Prefix(bits)
		rules = append(rules, Rule{Action: ActionBlock, Prefix: p, FeedID: "1"})
	}
	allowed := netip.MustParsePrefix("10.0.0.0/8")
	rules = append(rules, Rule{Action: ActionAllow, Prefix: allowed, EntryID: "9"},
		Rule{Action: ActionBlock, Prefix: netip.MustParsePrefix("2001:db8::/32"), EntryID: "8"})
	m := NewMatcher(rules)
	brute := func(a netip.Addr) Verdict {
		if allowed.Contains(a) {
			return Verdict{Action: ActionAllow, EntryID: "9"}
		}
		best := -1
		var v Verdict
		for _, x := range rules {
			if x.Action == ActionBlock && x.Prefix.Contains(a) && x.Prefix.Bits() > best {
				best, v = x.Prefix.Bits(), Verdict{Action: ActionBlock, EntryID: x.EntryID, FeedID: x.FeedID}
			}
		}
		return v
	}
	for i := range 300 {
		a := netip.AddrFrom4([4]byte{byte(r.IntN(224)), byte(r.IntN(256)), byte(r.IntN(256)), byte(r.IntN(256))})
		if i%3 == 0 {
			a = rules[r.IntN(len(rules)-2)].Prefix.Addr() // one that is held
		}
		if got, want := m.Check(a), brute(a); got != want {
			t.Fatalf("%s: %+v, want %+v", a, got, want)
		}
	}
	if !m.Check(netip.MustParseAddr("2001:db8::1")).Blocked() || !m.AllowsAll(netip.MustParsePrefix("10.1.0.0/16")) {
		t.Fatal("IPv6 or allow coverage")
	}
	start := time.Now()
	for i := range 50000 {
		m.Check(netip.AddrFrom4([4]byte{byte(i), byte(i >> 8), 7, 9}))
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("50000 lookups in a list of 100000 networks took %s", took)
	}
	// A block added later is found, and the most specific network wins.
	n := m.With(Rule{Prefix: netip.MustParsePrefix("2001:db8:1::/48"), EntryID: "77"})
	if v := n.Check(netip.MustParseAddr("2001:db8:1::5")); v.EntryID != "77" {
		t.Fatalf("the added block: %+v", v)
	}
	if v := m.Check(netip.MustParseAddr("2001:db8:1::5")); v.EntryID != "8" {
		t.Fatalf("With changed the matcher it came from: %+v", v)
	}
}

// Expiry and notices do not wait for feeds: a feed that hangs does not
// keep an expired block in place (#462).
func TestASlowFeedDoesNotHoldUpExpiry(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	clk := newClock()
	hang := make(chan struct{})
	defer close(hang)
	s := New(Options{DB: db, Now: clk.Now, Fetch: func(ctx context.Context, _ string) ([]byte, error) {
		select {
		case <-hang:
		case <-ctx.Done():
		}
		return nil, ctx.Err()
	}})
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
	name, url := "Slow list", "https://lists.example.com/slow.txt"
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		if _, err := CreateFeed(ctx, tx, clk.Now(), FeedFields{Name: &name, URL: &url}); err != nil {
			return err
		}
		_, err := CreateEntry(ctx, tx, clk.Now(), NewEntry{Action: ActionBlock, Address: "203.0.113.90", Source: SourceManual,
			ExpiresAt: clk.Now().Add(time.Minute)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s.Changed(ctx)
	if !s.Check("203.0.113.90").Blocked() {
		t.Fatal("the entry does not block")
	}
	clk.Add(2 * time.Minute)
	done := make(chan struct{})
	go func() { s.tick(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the tick waits for the feed")
	}
	if s.Check("203.0.113.90").Blocked() {
		t.Fatal("the expired block stays")
	}
}

// Blocks made while a notice mail goes out stay for the next mail, also
// when they pushed sent ones out of the list (#462).
func TestNoticesMadeDuringASendAreKept(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	clk := newClock()
	s := newService(t, db, clk, func(set *Settings) { set.SIPUnknownUsers = 1 })
	sent := 0
	s.SetNotifier(notifierFunc(func(ctx context.Context, set Settings, list []Notice) error {
		sent += len(list)
		// While the mail goes out, enough blocks come in to fill the list.
		s.mu.Lock()
		for i := range maxNotices {
			s.noticeSeq++
			s.notices = append(s.notices, Notice{Address: "198.51.100." + strconv.Itoa(i%250), seq: s.noticeSeq})
		}
		if len(s.notices) > maxNotices {
			s.notices = s.notices[len(s.notices)-maxNotices:]
		}
		s.mu.Unlock()
		return nil
	}))
	fail(s, SourceSIPUnknownUser, "203.0.113.61", 1)
	if err := s.SendNotices(ctx); err != nil {
		t.Fatal(err)
	}
	if sent != 1 {
		t.Fatalf("%d notices sent, want 1", sent)
	}
	s.mu.Lock()
	left := len(s.notices)
	s.mu.Unlock()
	if left != maxNotices {
		t.Fatalf("%d notices kept, want the %d made during the send", left, maxNotices)
	}
}

type notifierFunc func(ctx context.Context, set Settings, list []Notice) error

func (f notifierFunc) Notify(ctx context.Context, set Settings, list []Notice) error {
	return f(ctx, set, list)
}
