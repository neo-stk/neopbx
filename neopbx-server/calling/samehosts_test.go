package calling

import (
	"context"
	"errors"
	"net/netip"
	"slices"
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
			same, err := f.s.SameHosts(f.ctx, line)
			if err != nil {
				t.Fatal(err)
			}
			f.tx(func(tx *store.Tx) error {
				if id == 0 {
					id, err = f.s.CreateTrunk(f.ctx, tx, line, "")
				} else {
					err = f.s.UpdateTrunk(f.ctx, tx, line, nil)
				}
				if err != nil {
					return err
				}
				return f.s.SaveSameHosts(f.ctx, tx, same)
			})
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
	agreed, unknown := agreeing(ctx, lookup, []hostPair{slow, good})
	if !agreed[good] || agreed[slow] || !slices.Equal(unknown, []hostPair{slow}) {
		t.Errorf("agreed %v, unknown %v", agreed, unknown)
	}
}
