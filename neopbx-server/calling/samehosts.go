package calling

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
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
// same addresses right after one of the lines was saved and do so now. That
// decides whose call it is in multi-company mode, so nothing is read from the
// names themselves, and one that does not resolve agrees with none. A save
// does not wait for the lookup (#2798): it marks the line, and until
// Directory.lookUpSaved looked the names up, a new name agrees with none. The
// mark stays while a name it is compared by got no answer, so the round of
// each minute asks again.

const (
	// keySameHosts is the server_config key of the pairs of host names that
	// agreed after a save: a JSON list of pairs.
	keySameHosts = "calling.same_hosts"
	// keyHostsUnanswered is the key of the names the lookups after a save
	// got no answer for: a JSON list.
	keyHostsUnanswered = "calling.same_hosts_unanswered"
	// keyHostsWaiting and a line's id are the key that marks a saved line
	// whose names were not looked up yet. Each save writes another value.
	keyHostsWaiting = "calling.same_hosts_waiting."
	// newNames begins the value of a mark whose line has names it did not
	// have before, until those had an answer: nothing says yet whether the
	// line is at another one's provider (#2810).
	newNames = "new:"
)

const (
	// sameHostsBudget bounds the lookups of one check, and sameHostsEvery is
	// how often the pairs are looked up again without a change.
	sameHostsBudget = 3 * time.Second
	sameHostsEvery  = time.Minute
	// sameHostsAtOnce is how many names are looked up at a time.
	sameHostsAtOnce = 32
	// Lines saved one after another share one lookup: it starts when no line
	// was saved for sameHostsQuiet, sameHostsLatest after the first at the
	// latest.
	sameHostsQuiet  = time.Second
	sameHostsLatest = 5 * time.Second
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
// answered is false when the resolver gave no answer, as against the answer
// that the name has no addresses, usual for a SIP domain.
func addressesOf(ctx context.Context, lookup astconf.Lookup, host string) (found map[netip.Addr]bool, answered bool) {
	a, err := netip.ParseAddr(host)
	addrs := []netip.Addr{a}
	if err != nil {
		if addrs, err = lookup(ctx, host); err != nil || len(addrs) == 0 {
			var dns *net.DNSError
			return nil, err == nil || errors.As(err, &dns) && dns.IsNotFound
		}
	}
	out := map[netip.Addr]bool{}
	for _, a = range addrs {
		out[a.Unmap().WithZone("")] = true
	}
	return out, true
}

// agreeing are the pairs whose two hosts lead to exactly the same addresses,
// and unknown those with a host that leads nowhere now. unanswered are the
// hosts the resolver gave no answer for. The hosts are looked up side by side,
// so one that hangs takes no time from the others.
func agreeing(ctx context.Context, lookup astconf.Lookup, pairs []hostPair) (agreed map[hostPair]bool, unknown []hostPair, unanswered []string) {
	agreed = map[hostPair]bool{}
	if lookup == nil || len(pairs) == 0 {
		return agreed, pairs, nil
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
				a, answered := addressesOf(ctx, lookup, host)
				mu.Lock()
				defer mu.Unlock()
				known[host] = a
				if !answered {
					unanswered = append(unanswered, host)
				}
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
	slices.Sort(unanswered)
	return agreed, unknown, unanswered
}

// LookUpHosts marks a line saved in tx: its names are looked up after the
// commit, once HostsSaved was called or the server started again. While the
// phone engine is off, that is the next start with it. before is the line as
// it was, nil for a new one.
func (s *Store) LookUpHosts(ctx context.Context, tx *store.Tx, before *Trunk, id int64) error {
	key, value := keyHostsWaiting+idText(id), rand.Text()
	had, err := config(ctx, tx, key)
	if err != nil {
		return err
	}
	fresh := before == nil || strings.HasPrefix(had, newNames)
	if !fresh {
		now, err := GetTrunk(ctx, tx, id)
		if err != nil {
			return err
		}
		had := trunkHosts(*before)
		fresh = slices.ContainsFunc(trunkHosts(now), func(h string) bool { return !slices.Contains(had, h) })
	}
	if fresh {
		value = newNames + value
	}
	return store.PutConfig(ctx, tx, key, value, s.now())
}

// HostsSaved has the names of the lines marked with LookUpHosts looked up in
// the background. It does not wait.
func (s *Store) HostsSaved() {
	select {
	case s.Directory().saved <- struct{}{}:
	default:
	}
}

// waitingHosts are the marks of LookUpHosts, by their key.
func waitingHosts(ctx context.Context, q store.Querier) (map[string]string, error) {
	rows, err := q.Query(ctx, `SELECT key, value FROM server_config WHERE key LIKE ?`, keyHostsWaiting+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, rows.Err()
}

// lookUpSaved looks up the names of the lines saved since the last time, all
// in one round, against those of the other lines, and has the tables read
// again when that changed which agree.
func (d *Directory) lookUpSaved(ctx context.Context) error {
	s := d.s
	waiting, err := waitingHosts(ctx, s.db)
	if err != nil || len(waiting) == 0 {
		return err
	}
	lines, _, err := ListTrunks(ctx, s.db, access.Scope{All: true}, 100000, 0)
	if err != nil {
		return err
	}
	names := make([][]string, len(lines))
	for i, l := range lines {
		names[i] = trunkHosts(l)
	}
	asked := map[string]bool{}
	seen := map[hostPair]bool{}
	comparedBy := map[string]map[string]bool{} // the names, by the mark's key
	ownBy := map[string][]string{}             // the line's own, in the same way
	for i, l := range lines {
		key := keyHostsWaiting + idText(l.ID)
		if _, ok := waiting[key]; !ok {
			continue
		}
		comparedBy[key], ownBy[key] = map[string]bool{}, names[i]
		for _, own := range names[i] {
			asked[own] = true
			for j := range lines {
				for _, theirs := range names[j] {
					if i != j && own != theirs {
						asked[theirs], comparedBy[key][own], comparedBy[key][theirs] = true, true, true
						seen[pairOf(own, theirs)] = true
					}
				}
			}
		}
	}
	agreed, unknown, unanswered := agreeing(ctx, s.lookup, slices.Collect(maps.Keys(seen)))
	if ctx.Err() != nil {
		return ctx.Err() // the marks stay for the next start
	}
	changed, news, decided := false, false, false
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		changed, decided = false, false
		pairs, err := changeSameHosts(ctx, tx, s.now(), func(had []hostPair) []hostPair {
			// One that agreed after a former save stays while a name of it
			// does not resolve: a line saved without DNS is not taken for
			// one at another provider
			kept := slices.DeleteFunc(had, func(p hostPair) bool {
				return agreed[p] || seen[p] && !slices.Contains(unknown, p)
			})
			return append(kept, slices.Collect(maps.Keys(agreed))...)
		})
		if err != nil {
			return err
		}
		had, err := unansweredHosts(ctx, tx)
		if err != nil {
			return err
		}
		now := slices.DeleteFunc(slices.Clone(had), func(h string) bool { return asked[h] })
		now = append(now, unanswered...)
		slices.Sort(now)
		if !slices.Equal(now, had) {
			v, err := json.Marshal(now)
			if err != nil {
				return err
			}
			if err := store.PutConfig(ctx, tx, keyHostsUnanswered, string(v), s.now()); err != nil {
				return err
			}
		}
		news = !slices.Equal(now, had)
		changed = pairs || news
		for key, value := range waiting {
			silent := func(h string) bool { return slices.Contains(unanswered, h) }
			again := slices.ContainsFunc(unanswered, func(h string) bool { return comparedBy[key][h] })
			if again && (!strings.HasPrefix(value, newNames) || slices.ContainsFunc(ownBy[key], silent)) {
				continue // the next round asks again
			}
			// A line saved again meanwhile has another value and stays
			dropped, err := store.DropConfigIf(ctx, tx, key, value)
			if err != nil {
				return err
			}
			decided = decided || dropped && strings.HasPrefix(value, newNames)
			if dropped && again {
				// The line's own names are known, another one's is asked again
				if err := store.PutConfig(ctx, tx, key, strings.TrimPrefix(value, newNames), s.now()); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err == nil && news && len(unanswered) > 0 {
		logging.Logf("calling", "WARN: no answer for the server names %s of saved lines: under other names than another line's they count as another provider's until the lookup, once a minute, gets one", strings.Join(unanswered, ", "))
	}
	if err == nil && (changed || decided) {
		d.Invalidate()
	}
	return err
}

// changeSameHosts saves what change makes of the pairs, without those with a
// name no line has, and reports whether that is something else than before.
func changeSameHosts(ctx context.Context, tx *store.Tx, now time.Time, change func([]hostPair) []hostPair) (bool, error) {
	// PostgreSQL would let a save and a lookup that end together undo each
	// other's change
	if err := store.LockConfig(ctx, tx, keySameHosts); err != nil {
		return false, err
	}
	had, err := sameHosts(ctx, tx)
	if err != nil {
		return false, err
	}
	pairs := change(slices.Clone(had))
	if len(pairs) > 0 {
		lines, _, err := ListTrunks(ctx, tx, access.Scope{All: true}, 100000, 0)
		if err != nil {
			return false, err
		}
		inUse := map[string]bool{}
		for _, l := range lines {
			for _, h := range trunkHosts(l) {
				inUse[h] = true
			}
		}
		pairs = slices.DeleteFunc(pairs, func(p hostPair) bool { return !inUse[p[0]] || !inUse[p[1]] })
	}
	slices.SortFunc(pairs, func(a, b hostPair) int { return slices.Compare(a[:], b[:]) })
	if slices.Equal(pairs, had) {
		return false, nil
	}
	v, err := json.Marshal(pairs)
	if err != nil {
		return false, err
	}
	return true, store.PutConfig(ctx, tx, keySameHosts, string(v), now)
}

// forgetHosts drops the pairs of names no line has any more, so that a line
// made later with such a name is looked up before it agrees with any.
func (s *Store) forgetHosts(ctx context.Context, tx *store.Tx) error {
	_, err := changeSameHosts(ctx, tx, s.now(), func(had []hostPair) []hostPair { return had })
	return err
}

func unansweredHosts(ctx context.Context, q store.Querier) ([]string, error) {
	v, err := config(ctx, q, keyHostsUnanswered)
	if err != nil || v == "" {
		return nil, err
	}
	var out []string
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		return nil, fmt.Errorf("setting %s: %w", keyHostsUnanswered, err)
	}
	return out, nil
}

// NamesUnanswered reports whether the resolver gave no answer for a name of a
// line, after a save or as the tables were read. It matters in multi-company
// mode only and is false without.
func (d *Directory) NamesUnanswered(ctx context.Context, t Trunk) (bool, error) {
	snap, err := d.current(ctx)
	if errors.Is(err, ErrNotLoaded) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return snap.routing.MultiCompany && slices.ContainsFunc(trunkHosts(t), func(h string) bool {
		return slices.Contains(snap.unanswered, h)
	}), nil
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
// provider under another name, and which were and cannot be told now. For a
// line whose new names had no answer yet that is every other one.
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
	var unanswered []string
	snap.agreed, _, unanswered = agreeing(ctx, s.lookup, snap.sameHosts)
	snap.unanswered = append(snap.unanswered, unanswered...)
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
			} else if known || snap.undecided[id] {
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
		case slices.Contains(t.MayBeSame, id) && !snap.undecided[trunk]:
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
// as DNS changes without anybody saving a line. It also looks up the names of
// saved lines: one goroutine does both, so lookups never pile up.
func (d *Directory) watchSameHosts(ctx context.Context) {
	tick := time.NewTicker(sameHostsEvery)
	defer tick.Stop()
	lookUp := func() {
		if err := d.lookUpSaved(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("calling", "WARN: the server names of saved lines could not be compared, the server tries again in a minute: %v", err)
		}
	}
	lookUp() // lines saved right before the server stopped
	var first time.Time
	var due <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-d.saved:
			if due == nil {
				first = time.Now()
			}
			due = time.After(min(sameHostsQuiet, time.Until(first.Add(sameHostsLatest))))
		case <-due:
			due = nil
			lookUp()
		case <-tick.C:
			if due == nil {
				lookUp()
			}
			d.checkSameHosts(ctx)
		}
	}
}

func (d *Directory) checkSameHosts(ctx context.Context) {
	snap := d.snap.Load()
	if snap == nil || len(snap.sameHosts) == 0 {
		return
	}
	if agreed, _, _ := agreeing(ctx, d.s.lookup, snap.sameHosts); !maps.Equal(agreed, snap.agreed) && ctx.Err() == nil {
		d.Invalidate()
	}
}
