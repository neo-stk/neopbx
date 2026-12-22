package calling

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Two lines that name one provider's server by different host names are at
// the same provider (engine.Trunk.SameAs, #2728) when the names led to the
// same addresses as one of the lines was saved and do so now. That decides
// whose call it is in multi-company mode, so nothing is read from the names
// themselves, and one that does not resolve agrees with none.

// keySameHosts is the server_config key of the pairs of host names that
// agreed at a save: a JSON list of pairs.
const keySameHosts = "calling.same_hosts"

// sameHostsBudget bounds the lookups of one check, and sameHostsEvery is how
// often the pairs are looked up again without a change. sameHostsAtOnce is
// how many names are looked up at a time.
const (
	sameHostsBudget = 3 * time.Second
	sameHostsEvery  = time.Minute
	sameHostsAtOnce = 32
)

// hostPair are two host names in lower case, the first in order first.
type hostPair [2]string

func pairOf(a, b string) hostPair {
	if b < a {
		a, b = b, a
	}
	return hostPair{a, b}
}

// hostNames are the hosts among a trunk's servers and extra addresses, in
// lower case, without its networks.
func hostNames(servers []string) []string {
	var out []string
	for _, h := range servers {
		h = strings.ToLower(strings.TrimSuffix(h, "."))
		if h != "" && !strings.Contains(h, "/") && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

func trunkHosts(t Trunk) []string {
	at, _, err := TrunkConfig(t, "host-check", nil)
	if err != nil {
		return nil
	}
	return hostNames(append(at.Servers(), at.Match...))
}

// addressesOf are all addresses a host leads to, nil when nothing says.
func addressesOf(ctx context.Context, lookup astconf.Lookup, host string) map[netip.Addr]bool {
	a, err := netip.ParseAddr(host)
	addrs := []netip.Addr{a}
	if err != nil {
		if addrs, err = lookup(ctx, host); err != nil || len(addrs) == 0 {
			return nil
		}
	}
	out := map[netip.Addr]bool{}
	for _, a = range addrs {
		out[a.Unmap().WithZone("")] = true
	}
	return out
}

// agreeing are the pairs whose two hosts lead to exactly the same addresses,
// and unknown those with a host nothing answers for now. The hosts are looked
// up side by side, so one that hangs takes no time from the others.
func agreeing(ctx context.Context, lookup astconf.Lookup, pairs []hostPair) (agreed map[hostPair]bool, unknown []hostPair) {
	agreed = map[hostPair]bool{}
	if lookup == nil || len(pairs) == 0 {
		return agreed, pairs
	}
	ctx, cancel := context.WithTimeout(ctx, sameHostsBudget)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, sameHostsAtOnce)
	known := map[string]map[netip.Addr]bool{}
	asked := map[string]bool{}
	for _, p := range pairs {
		for _, host := range p {
			if asked[host] {
				continue
			}
			asked[host] = true
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				a := addressesOf(ctx, lookup, host)
				mu.Lock()
				defer mu.Unlock()
				known[host] = a
			})
		}
	}
	wg.Wait()
	for _, p := range pairs {
		switch a, b := known[p[0]], known[p[1]]; {
		case a == nil || b == nil:
			unknown = append(unknown, p)
		case maps.Equal(a, b):
			agreed[p] = true
		}
	}
	return agreed, unknown
}

// SameHosts says which host names of a trunk that is about to be saved lead
// to the same addresses as other trunks' do. The routes call it before their
// transaction, as CheckTrunkHosts, and pass it to SaveSameHosts in it.
func (s *Store) SameHosts(ctx context.Context, t Trunk) (SameHosts, error) {
	out := SameHosts{own: trunkHosts(t)}
	others, _, err := ListTrunks(ctx, s.db, access.Scope{All: true}, 100000, 0)
	if err != nil {
		return out, err
	}
	var pairs []hostPair
	for _, o := range others {
		if o.ID == t.ID {
			continue
		}
		theirHosts := trunkHosts(o)
		out.others = append(out.others, theirHosts...)
		for _, theirs := range theirHosts {
			for _, own := range out.own {
				if p := pairOf(own, theirs); own != theirs && !slices.Contains(pairs, p) {
					pairs = append(pairs, p)
				}
			}
		}
	}
	out.agreed, out.unknown = agreeing(ctx, s.lookup, pairs)
	return out, nil
}

// SameHosts is what Store.SameHosts found.
type SameHosts struct {
	own    []string
	others []string // the names of the other trunks
	agreed map[hostPair]bool
	// unknown are the pairs with a name nothing answers for now
	unknown []hostPair
}

// SaveSameHosts keeps it: the pairs of the trunk's names are the ones that
// agree now, those of other trunks' names stay. One that agreed at a former
// save stays too while a name of it does not resolve: a line saved without
// DNS is not taken for one at another provider.
func (s *Store) SaveSameHosts(ctx context.Context, tx *store.Tx, found SameHosts) error {
	had, err := sameHosts(ctx, tx)
	if err != nil {
		return err
	}
	pairs := slices.DeleteFunc(slices.Clone(had), func(p hostPair) bool {
		if slices.Contains(found.unknown, p) {
			return false
		}
		return !slices.Contains(found.others, p[0]) || !slices.Contains(found.others, p[1]) ||
			slices.Contains(found.own, p[0]) || slices.Contains(found.own, p[1])
	})
	pairs = append(pairs, slices.Collect(maps.Keys(found.agreed))...)
	slices.SortFunc(pairs, func(a, b hostPair) int { return slices.Compare(a[:], b[:]) })
	if slices.Equal(pairs, had) {
		return nil
	}
	v, err := json.Marshal(pairs)
	if err != nil {
		return err
	}
	return store.PutConfig(ctx, tx, keySameHosts, string(v), s.now())
}

func sameHosts(ctx context.Context, q store.Querier) ([]hostPair, error) {
	v, err := config(ctx, q, keySameHosts)
	if err != nil || v == "" {
		return nil, err
	}
	var out []hostPair
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		return nil, fmt.Errorf("setting %s: %w", keySameHosts, err)
	}
	return out, nil
}

// joinSameHosts tells the lines of a reading which others are at the same
// provider under another name, and which were and cannot be told now.
func (s *Store) joinSameHosts(ctx context.Context, snap *snapshot) {
	if !snap.routing.MultiCompany {
		snap.sameHosts = nil
		return
	}
	trunks := snap.routing.Trunks
	inUse := map[string]bool{}
	for _, t := range trunks {
		for _, h := range hostNames(t.Servers) {
			inUse[h] = true
		}
	}
	snap.sameHosts = slices.DeleteFunc(snap.sameHosts, func(p hostPair) bool { return !inUse[p[0]] || !inUse[p[1]] })
	snap.agreed, _ = agreeing(ctx, s.lookup, snap.sameHosts)
	for id, t := range trunks {
		mine := hostNames(t.Servers)
		for other, o := range trunks {
			if other == id {
				continue
			}
			known, agrees := false, false
			for _, theirs := range hostNames(o.Servers) {
				for _, own := range mine {
					p := pairOf(own, theirs)
					known = known || slices.Contains(snap.sameHosts, p)
					agrees = agrees || snap.agreed[p]
				}
			}
			if agrees {
				t.SameAs = append(t.SameAs, other)
			} else if known {
				t.MayBeSame = append(t.MayBeSame, other)
			}
		}
		trunks[id] = t
	}
}

// noteSameHosts writes into the log which pairs changed between readings, and
// keeps when names stopped agreeing.
func noteSameHosts(before, now *snapshot, at time.Time) {
	now.parted = map[hostPair]time.Time{}
	if before != nil {
		for p := range before.agreed {
			if !slices.Contains(now.sameHosts, p) {
				logging.Logf("calling", "The lines at %s and %s no longer count as one provider: a line was changed", p[0], p[1])
			}
		}
	}
	for _, p := range now.sameHosts {
		was := before == nil || before.agreed[p]
		switch {
		case before != nil && !was && !now.agreed[p]:
			if t, ok := before.parted[p]; ok {
				now.parted[p] = t
			}
		case was && !now.agreed[p]:
			if before != nil {
				now.parted[p] = at
			}
			logging.Logf("calling", "WARN: the lines at %s and %s no longer lead to the same addresses: a call on one for a number of another company on the other is refused", p[0], p[1])
		case !was && now.agreed[p]:
			logging.Logf("calling", "The lines at %s and %s lead to the same addresses again and count as one provider", p[0], p[1])
		}
	}
}

// ProviderMate is another line at a line's provider.
type ProviderMate struct {
	TrunkID string
	// Agrees is false for one that counted as the same provider until the
	// names of the two servers led to different addresses. Since is when the
	// server saw that, zero when it was so as it started.
	Agrees bool
	Since  time.Time
}

// ProviderMates are the other lines that count as at the provider of a line,
// and those that did under another name, by their id. It matters in
// multi-company mode only and is empty without.
func (d *Directory) ProviderMates(ctx context.Context, trunk string) ([]ProviderMate, error) {
	view, err := d.Fresh(ctx)
	if err != nil {
		return nil, err
	}
	snap := view.snap
	t, ok := snap.routing.Trunks[trunk]
	if !ok || t.Bridge != nil || !snap.routing.MultiCompany {
		return nil, nil
	}
	var out []ProviderMate
	for id, o := range snap.routing.Trunks {
		switch {
		case id == trunk || o.Bridge != nil:
		case t.SameProvider(o):
			out = append(out, ProviderMate{TrunkID: id, Agrees: true})
		case slices.Contains(t.MayBeSame, id):
			m := ProviderMate{TrunkID: id}
			for _, own := range hostNames(t.Servers) {
				for _, theirs := range hostNames(o.Servers) {
					if at := snap.parted[pairOf(own, theirs)]; at.After(m.Since) {
						m.Since = at
					}
				}
			}
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b ProviderMate) int {
		return cmp.Or(cmp.Compare(len(a.TrunkID), len(b.TrunkID)), cmp.Compare(a.TrunkID, b.TrunkID))
	})
	return out, nil
}

// watchSameHosts reads the tables again when the names' addresses changed,
// as DNS changes without anybody saving a line.
func (d *Directory) watchSameHosts(ctx context.Context) {
	tick := time.NewTicker(sameHostsEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			d.checkSameHosts(ctx)
		}
	}
}

func (d *Directory) checkSameHosts(ctx context.Context) {
	snap := d.snap.Load()
	if snap == nil || len(snap.sameHosts) == 0 {
		return
	}
	if agreed, _ := agreeing(ctx, d.s.lookup, snap.sameHosts); !maps.Equal(agreed, snap.agreed) && ctx.Err() == nil {
		d.Invalidate()
	}
}
