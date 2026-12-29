package calling

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Two lines that name their server differently are at one provider only
// while both names lead to exactly the same addresses, at the save of a line
// and now (#2728). Nothing is read from the names, and one that does not
// resolve is at no other line's provider, but still may be.
func TestTwoNamesOfOneServerAreOneProvider(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, true) })
		dns := map[string][]string{}
		f.s.SetLookup(func(_ context.Context, name string) ([]netip.Addr, error) {
			var out []netip.Addr
			for _, a := range dns[name] {
				out = append(out, netip.MustParseAddr(a))
			}
			if len(out) == 0 {
				return nil, errors.New("no answer")
			}
			return out, nil
		})
		save := func(id int64, host string, match ...string) int64 {
			t.Helper()
			line := Trunk{ID: id, Name: host, TemplateID: GenericTemplate, Transport: "udp", Enabled: true, Inbound: true, Outbound: true,
				Settings: GenericSettings{Mode: "address", Host: host, Port: 5060, CallerIDMode: "pai", Match: match}}
			f.tx(func(tx *store.Tx) error {
				var err error
				if id == 0 {
					id, err = f.s.CreateTrunk(f.ctx, tx, line, "")
				} else {
					err = f.s.UpdateTrunk(f.ctx, tx, line, nil)
				}
				if err != nil {
					return err
				}
				return f.s.LookUpHosts(f.ctx, tx, nil, id)
			})
			if err := f.s.Directory().lookUpSaved(f.ctx); err != nil {
				t.Fatal(err)
			}
			return id
		}
		d := f.s.Directory()
		var a, b int64
		expect := func(when, sameAs, mayBe string) {
			t.Helper()
			d.Invalidate()
			view, err := d.Fresh(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			r, err := view.Routing(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			list := func(id string) []string {
				if id == "" {
					return nil
				}
				return []string{id}
			}
			if got := r.Trunks[idText(a)]; !slices.Equal(got.SameAs, list(sameAs)) || !slices.Equal(got.MayBeSame, list(mayBe)) {
				t.Errorf("%s: same as %v, may be %v; want %q and %q", when, got.SameAs, got.MayBeSame, sameAs, mayBe)
			}
			other := r.Trunks[idText(b)]
			if back := sameAs != ""; b != 0 && slices.Contains(other.SameAs, idText(a)) != back {
				t.Errorf("%s: the other line says %v", when, other.SameAs)
			}
		}

		dns["sip.carrier.example"], dns["voip.carrier.example"] = []string{"203.0.113.1", "203.0.113.2"}, []string{"203.0.113.2"}
		a = save(0, "sip.carrier.example")
		b = save(0, "voip.carrier.example")
		expect("the names share a domain and one of two addresses", "", "")

		// DNS alone does not join two lines nobody saved since
		dns["voip.carrier.example"] = []string{"203.0.113.2", "::ffff:203.0.113.1"}
		expect("the same addresses, not at the save", "", "")

		B := idText(b)
		save(b, "voip.carrier.example")
		expect("the same addresses at the save and now", B, "")
		save(a, "SIP.Carrier.example")
		expect("the other line saved", B, "")

		dns["voip.carrier.example"] = nil
		expect("a name that does not resolve now", "", B)
		dns["voip.carrier.example"], dns["sip.carrier.example"] = []string{"203.0.113.9"}, []string{"203.0.113.9"}
		expect("both lead to a new address", B, "")

		// The server notices by itself
		dns["voip.carrier.example"] = []string{"198.51.100.7"}
		have := d.want
		if d.checkSameHosts(f.ctx); d.want != have+1 {
			t.Error("the change of an address is not noticed")
		}
		expect("an address moved", "", B)
		parted := f.s.now()
		for range 2 { // the time stays when the tables are read again
			d.Invalidate()
			if mates, err := d.ProviderMates(f.ctx, idText(a)); err != nil || len(mates) != 1 || mates[0].TrunkID != B || mates[0].Agrees ||
				mates[0].Since.IsZero() || mates[0].Since.After(parted) {
				t.Errorf("the lines after an address moved: %+v, %v", mates, err)
			}
		}
		have = d.want
		if d.checkSameHosts(f.ctx); d.want != have {
			t.Error("the tables are read again without a change")
		}

		// A save while nothing answers forgets nothing: the lines count as
		// one provider's again once the names agree again
		dns["voip.carrier.example"], dns["sip.carrier.example"] = nil, []string{"203.0.113.9"}
		save(b, "voip.carrier.example")
		expect("saved while a name does not resolve", "", B)
		dns["voip.carrier.example"] = dns["sip.carrier.example"]
		expect("the name resolves again", B, "")
		dns["voip.carrier.example"] = []string{"198.51.100.7"}

		save(b, "voip.carrier.example")
		expect("saved while the addresses differ", "", "")

		f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, false) })
		dns["voip.carrier.example"] = dns["sip.carrier.example"]
		save(b, "voip.carrier.example")
		expect("one company", "", "")
	})
}

// A name whose lookup hangs takes no time from the others.
func TestASlowNameDoesNotPartTheOthers(t *testing.T) {
	lookup := func(ctx context.Context, name string) ([]netip.Addr, error) {
		if name == "a.slow.example" {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return []netip.Addr{netip.MustParseAddr("203.0.113.1")}, nil
	}
	slow, good := pairOf("a.slow.example", "sip.carrier.example"), pairOf("sip.carrier.example", "voip.carrier.example")
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	agreed, unknown, unanswered := agreeing(ctx, lookup, []hostPair{slow, good})
	if !agreed[good] || agreed[slow] || !slices.Equal(unknown, []hostPair{slow}) || !slices.Equal(unanswered, []string{"a.slow.example"}) {
		t.Errorf("agreed %v, unknown %v, unanswered %v", agreed, unknown, unanswered)
	}
}

// Until the names of a saved line were looked up it may be at any other line's
// provider, also when it takes a name another line had before, so a call on it
// that names no number is taken for nobody's (#2810). The other lines keep
// theirs, and an edit that keeps the names parts nothing. The mark of a line
// saved again during a lookup stays (#2798).
func TestASavedLineIsItsOwnProviderUntilTheLookup(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, true) })
		d := f.s.Directory()
		silent := false
		f.s.SetLookup(func(context.Context, string) ([]netip.Addr, error) {
			if silent {
				return nil, errors.New("no answer")
			}
			return []netip.Addr{netip.MustParseAddr("203.0.113.1")}, nil
		})
		line := func(host string) Trunk {
			return Trunk{Name: host, TemplateID: GenericTemplate, Transport: "udp", Enabled: true, Inbound: true, Outbound: true,
				Settings: GenericSettings{Mode: "address", Host: host, Port: 5060, CallerIDMode: "pai"}}
		}
		create := func(host string) (tr Trunk) {
			t.Helper()
			tr = line(host)
			f.tx(func(tx *store.Tx) (err error) {
				if tr.ID, err = f.s.CreateTrunk(f.ctx, tx, tr, ""); err != nil {
					return err
				}
				return f.s.LookUpHosts(f.ctx, tx, nil, tr.ID)
			})
			return tr
		}
		update := func(tr Trunk) {
			t.Helper()
			f.tx(func(tx *store.Tx) error {
				before, err := GetTrunk(f.ctx, tx, tr.ID)
				if err != nil {
					return err
				}
				if err := f.s.UpdateTrunk(f.ctx, tx, tr, nil); err != nil {
					return err
				}
				return f.s.LookUpHosts(f.ctx, tx, &before, tr.ID)
			})
		}
		lookUp := func() {
			t.Helper()
			if err := d.lookUpSaved(f.ctx); err != nil {
				t.Fatal(err)
			}
		}
		expect := func(when string, tr Trunk, want ...string) {
			t.Helper()
			d.Invalidate()
			r, err := d.Routing(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			if got := r.Trunks[idText(tr.ID)]; !slices.Equal(got.SameAs, want) || len(got.MayBeSame) > 0 {
				t.Errorf("%s: same as %v, may be %v; want %v", when, got.SameAs, got.MayBeSame, want)
			}
		}
		undecided := func(when string, tr Trunk, others ...string) {
			t.Helper()
			d.Invalidate()
			r, err := d.Routing(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			got := r.Trunks[idText(tr.ID)]
			slices.Sort(got.MayBeSame)
			mates, err := d.ProviderMates(f.ctx, idText(tr.ID))
			if err != nil {
				t.Fatal(err)
			}
			if len(got.SameAs) > 0 || !slices.Equal(got.MayBeSame, others) || len(mates) > 0 {
				t.Errorf("%s: same as %v, may be %v, listed at the provider %v; want it undecided against %v", when, got.SameAs, got.MayBeSame, mates, others)
			}
		}
		a, b := create("sip.carrier.example"), create("voip.carrier.example")
		A, B := idText(a.ID), idText(b.ID)
		undecided("before the lookup", a, B)
		undecided("before the lookup", b, A)
		lookUp()
		expect("after the lookup", a, B)
		b.Name = "Another name"
		update(b)
		expect("an edit that keeps the server", b, A)
		lookUp()

		update(b)
		f.tx(func(tx *store.Tx) error { return f.s.DeleteTrunk(f.ctx, tx, b.ID) })
		if waiting, err := waitingHosts(f.ctx, db); err != nil || len(waiting) != 0 {
			t.Errorf("a deleted line leaves its mark: %v, %v", waiting, err)
		}
		b = create("voip.carrier.example")
		B = idText(b.ID)
		expect("a new line with the name of a deleted one", a)
		undecided("the new line itself", b, A)
		lookUp()
		expect("after its lookup", a, B)

		moved := b
		moved.Settings.Host = "elsewhere.example"
		update(moved)
		update(b)
		expect("a name left and taken again", a)
		undecided("a name left and taken again", b, A)

		// Saved again while the lookup runs
		var once sync.Once
		during := func() { once.Do(func() { update(b) }) }
		f.s.SetLookup(func(context.Context, string) ([]netip.Addr, error) {
			during()
			return []netip.Addr{netip.MustParseAddr("203.0.113.1")}, nil
		})
		lookUp()
		if waiting, err := waitingHosts(f.ctx, db); err != nil || len(waiting) != 1 {
			t.Errorf("a line saved during the lookup is not looked up again: %v, %v", waiting, err)
		}
		lookUp()
		if waiting, err := waitingHosts(f.ctx, db); err != nil || len(waiting) != 0 {
			t.Errorf("marks after the lookup: %v, %v", waiting, err)
		}

		unanswered := func(when string, tr Trunk, want bool) {
			t.Helper()
			if got, err := d.NamesUnanswered(f.ctx, tr); err != nil || got != want {
				t.Errorf("%s: names unanswered %v, %v", when, got, err)
			}
		}
		f.s.SetLookup(func(context.Context, string) ([]netip.Addr, error) {
			if silent {
				return nil, errors.New("no answer")
			}
			return nil, &net.DNSError{IsNotFound: true}
		})
		silent = true
		c := create("third.carrier.example")
		lookUp()
		unanswered("the resolver is down", c, true)
		undecided("the resolver is down", c, A, B)
		// Nobody has to save the line again: the next round asks again
		silent = false
		lookUp()
		unanswered("the name has no addresses", c, false)
		expect("the name has no addresses", c)
		if waiting, err := waitingHosts(f.ctx, db); err != nil || len(waiting) != 0 {
			t.Errorf("marks after an answer: %v, %v", waiting, err)
		}
	})
}

// Only a line's own names leave it undecided: another line's name that never
// answers holds up neither a new line nor one that was there before (#2810).
func TestAnothersSilentNameLeavesALineDecided(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, true) })
		f.s.SetLookup(func(_ context.Context, name string) ([]netip.Addr, error) {
			if name == "silent.example" {
				return nil, errors.New("no answer")
			}
			return []netip.Addr{netip.MustParseAddr("203.0.113.1")}, nil
		})
		d := f.s.Directory()
		create := func(host string) (id int64) {
			t.Helper()
			f.tx(func(tx *store.Tx) (err error) {
				id, err = f.s.CreateTrunk(f.ctx, tx, Trunk{Name: host, TemplateID: GenericTemplate, Transport: "udp", Enabled: true, Inbound: true, Outbound: true,
					Settings: GenericSettings{Mode: "address", Host: host, Port: 5060, CallerIDMode: "pai"}}, "")
				if err != nil {
					return err
				}
				return f.s.LookUpHosts(f.ctx, tx, nil, id)
			})
			if err := d.lookUpSaved(f.ctx); err != nil {
				t.Fatal(err)
			}
			return id
		}
		old, silent, late := create("old.example"), create("silent.example"), create("192.0.2.7")
		r, err := d.Routing(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		for id, want := range map[int64]int{old: 0, silent: 2, late: 0} {
			if got := r.Trunks[idText(id)].MayBeSame; len(got) != want {
				t.Errorf("line %d may be at the provider of %v, want %d lines", id, got, want)
			}
		}
	})
}

// The server looks up lines saved one after another in one round, with one
// round at a time, also when the resolver answers nothing, and the lines
// marked before it started.
func TestLinesSavedTogetherAreLookedUpOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, true) })
		var mu sync.Mutex
		asked := map[string]int{}
		f.s.SetLookup(func(_ context.Context, name string) ([]netip.Addr, error) {
			mu.Lock()
			defer mu.Unlock()
			asked[name]++
			if strings.HasSuffix(name, ".carrier.example") {
				return []netip.Addr{netip.MustParseAddr("203.0.113.1")}, nil
			}
			return []netip.Addr{netip.MustParseAddr("203.0.113.2")}, nil
		})
		save := func(host string) {
			t.Helper()
			f.tx(func(tx *store.Tx) error {
				id, err := f.s.CreateTrunk(f.ctx, tx, Trunk{Name: host, TemplateID: GenericTemplate, Transport: "udp", Enabled: true, Inbound: true, Outbound: true,
					Settings: GenericSettings{Mode: "address", Host: host, Port: 5060, CallerIDMode: "pai"}}, "")
				if err != nil {
					return err
				}
				return f.s.LookUpHosts(f.ctx, tx, nil, id)
			})
			f.s.Changed()
			f.s.HostsSaved()
		}
		until := func(what string, ok func() bool) {
			t.Helper()
			for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal(what)
				}
			}
		}
		settled := func() bool {
			waiting, err := waitingHosts(f.ctx, db)
			return err == nil && len(waiting) == 0
		}
		save("sip.lone.example")
		ctx, cancel := context.WithCancel(f.ctx)
		done := make(chan struct{})
		go func() { defer close(done); f.s.Directory().Run(ctx) }()
		t.Cleanup(func() { cancel(); <-done })
		until("lines saved before the start are not looked up", settled)
		time.Sleep(sameHostsQuiet + 500*time.Millisecond) // the kick of that save
		mu.Lock()
		clear(asked)
		mu.Unlock()
		for _, host := range []string{"a.carrier.example", "b.carrier.example", "c.carrier.example"} {
			save(host)
		}
		until("the lines are not looked up", settled)
		until("the tables are not read again", func() bool {
			r, err := f.s.Directory().Routing(ctx)
			if err != nil {
				return false
			}
			n := 0
			for _, tr := range r.Trunks {
				if len(tr.SameAs) == 2 {
					n++
				}
			}
			return n == 3
		})
		mu.Lock()
		defer mu.Unlock()
		// It agrees with none, so only the rounds after a save ask for it
		if n := asked["sip.lone.example"]; n != 1 {
			t.Errorf("three lines saved together took %d rounds", n)
		}
	})
}
