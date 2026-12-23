package astconf

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Lookup resolves a host name to its addresses.
type Lookup func(ctx context.Context, name string) ([]netip.Addr, error)

// NetLookup resolves a name with the system's resolver, as Asterisk does
// for a trunk's match entry: a name without addresses of its own may have
// SRV records that name servers.
func NetLookup(ctx context.Context, name string) ([]netip.Addr, error) {
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", name)
	if !notFound(err) {
		return addrs, err
	}
	for _, s := range [][2]string{{"sip", "udp"}, {"sip", "tcp"}, {"sips", "tcp"}} {
		_, servers, srvErr := net.DefaultResolver.LookupSRV(ctx, s[0], s[1], name)
		if srvErr != nil && !notFound(srvErr) {
			return nil, srvErr
		}
		for _, server := range servers {
			got, hostErr := net.DefaultResolver.LookupNetIP(ctx, "ip", server.Target)
			if hostErr != nil && !notFound(hostErr) {
				return nil, hostErr
			}
			addrs = append(addrs, got...)
		}
	}
	if len(addrs) > 0 {
		return addrs, nil
	}
	return nil, err
}

// notFound reports the answer that a name has no records, as against a
// resolver that did not answer.
func notFound(err error) bool {
	var dns *net.DNSError
	return errors.As(err, &dns) && dns.IsNotFound
}

// Remember is lookup with each name asked once, for several at a time.
func Remember(lookup Lookup) Lookup {
	if lookup == nil {
		return nil
	}
	type answer struct {
		addrs []netip.Addr
		err   error
	}
	var mu sync.Mutex
	known := map[string]answer{}
	return func(ctx context.Context, name string) ([]netip.Addr, error) {
		mu.Lock()
		a, ok := known[name]
		mu.Unlock()
		if !ok {
			a.addrs, a.err = lookup(ctx, name)
			mu.Lock()
			known[name] = a
			mu.Unlock()
		}
		return a.addrs, a.err
	}
}

// WithTrunkSources returns cfg with the names its trunks' calls cannot come
// from now in Trunk.NoSource (#2656): the registrar of a line behind an
// outbound proxy when it is a SIP domain without DNS records, such as
// Telekom's sip-trunk.telekom.de, for which Asterisk would log errors at
// every load, and an outbound proxy whose name leads to this server. A name
// the resolver gave no answer for stays. A nil lookup changes nothing. cfg
// itself is not changed.
func WithTrunkSources(ctx context.Context, cfg Config, lookup Lookup) Config {
	if lookup == nil {
		return cfg
	}
	ctx, cancel := context.WithTimeout(ctx, trunkNamesBudget)
	defer cancel()
	cfg.Trunks = slices.Clone(cfg.Trunks)
	for i := range cfg.Trunks {
		t := &cfg.Trunks[i]
		if t.Mode == TrunkPeer {
			continue
		}
		var out []string
		check := func(host, proxy string) {
			if proxy == "" {
				return
			}
			if _, err := netip.ParseAddr(host); err != nil && host != "" {
				if _, err := lookup(ctx, host); notFound(err) {
					out = append(out, host)
				}
			}
			if _, err := netip.ParseAddr(proxy); err != nil {
				addrs, _ := lookup(ctx, proxy)
				if slices.ContainsFunc(addrs, func(a netip.Addr) bool { return !proxySource(cfg.System, a.Unmap().WithZone("").String()) }) {
					out = append(out, proxy)
				}
			}
		}
		check(t.Host, t.OutboundProxy)
		if t.Second != nil {
			check(t.Second.Host, t.Second.OutboundProxy)
		}
		t.NoSource = out
	}
	return cfg
}

// trunkNamesBudget bounds the lookups of one check, so a slow resolver
// holds up a save or an apply for this long at most.
const trunkNamesBudget = 3 * time.Second

// TrunkNameProblem is a trunk's host or match name that resolves to an
// address no trunk may take requests from.
type TrunkNameProblem struct {
	TrunkID string
	Field   string
	// Name is the host name.
	Name string
	// Address is the refused address the name resolves to.
	Address netip.Addr
	Problem string
}

// TrunkNameProblems resolves the host names among the trunks' hosts and
// match entries and returns those with an address Validate would refuse
// as a literal: loopback, unspecified, link-local, multicast, or the
// address of Asterisk's HTTP server (#112). Every request from such an
// address would be the trunk's, without a password. A name that does not
// resolve, or not in time, passes: Asterisk resolves it again when it
// loads the trunk, so this is a guard, not a guarantee; Unanswered names
// those to look up again. The names are
// looked up side by side: one without an answer takes no time from the
// others. A nil lookup finds nothing.
func TrunkNameProblems(ctx context.Context, cfg Config, lookup Lookup) []TrunkNameProblem {
	if lookup == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, trunkNamesBudget)
	defer cancel()
	var out []TrunkNameProblem
	resolved := resolveNames(ctx, cfg.Trunks, lookup)
	check := func(id, field, v string) {
		for _, a := range resolved[v] {
			a = a.Unmap().WithZone("")
			p := TrunkNameProblem{TrunkID: id, Field: field, Name: v, Address: a}
			if what := notTrunkSource(netip.PrefixFrom(a, a.BitLen())); what != "" {
				p.Problem = fmt.Sprintf("resolves to %s, which is in %s; no provider calls from there", a, what)
			} else if http, err := netip.ParseAddr(cfg.System.HTTP.Address); err == nil && http.Unmap() == a {
				p.Problem = fmt.Sprintf("resolves to %s, the address of Asterisk's HTTP server, which the web callers' requests come from", a)
			} else {
				continue
			}
			out = append(out, p)
			return
		}
	}
	for i, t := range cfg.Trunks {
		f := fmt.Sprintf("trunks[%d]", i)
		if t.Mode != TrunkPeer {
			check(t.ID, f+".host", t.Host)
		}
		for j, m := range t.Match {
			check(t.ID, fmt.Sprintf("%s.match[%d]", f, j), m)
		}
		if t.Second != nil {
			check(t.ID, f+".second.host", t.Second.Host)
		}
	}
	return out
}

// namesAtOnce is how many names are looked up at a time.
const namesAtOnce = 32

// trunkNames are the host names among a trunk's hosts, match entries and
// outbound proxies.
func trunkNames(t Trunk) []string {
	hosts := slices.Clone(t.Match)
	if t.Mode != TrunkPeer {
		hosts = append(hosts, t.Host, t.OutboundProxy)
	}
	if t.Second != nil {
		hosts = append(hosts, t.Second.Host, t.Second.OutboundProxy)
	}
	return slices.DeleteFunc(hosts, func(h string) bool {
		_, notAddr := netip.ParseAddr(h)
		_, notNet := netip.ParsePrefix(h)
		return h == "" || notAddr == nil || notNet == nil
	})
}

// resolveNames looks up the names of the trunks.
func resolveNames(ctx context.Context, trunks []Trunk, lookup Lookup) map[string][]netip.Addr {
	names := map[string]bool{}
	for _, t := range trunks {
		for _, h := range trunkNames(t) {
			names[h] = true
		}
	}
	var mu sync.Mutex
	out := map[string][]netip.Addr{}
	eachName(slices.Collect(maps.Keys(names)), func(name string) {
		addrs, _ := lookup(ctx, name)
		mu.Lock()
		defer mu.Unlock()
		out[name] = addrs
	})
	return out
}

// eachName runs fn for the names side by side, namesAtOnce at a time.
func eachName(names []string, fn func(name string)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, namesAtOnce)
	for _, name := range names {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			fn(name)
		})
	}
	wg.Wait()
}

// Unanswered are the names of each trunk the resolver gives no answer for,
// by the trunk's id, as against the answer that a name has no addresses.
// Nothing says where they lead (#2810). A nil lookup finds none.
func Unanswered(ctx context.Context, trunks []Trunk, lookup Lookup) map[string][]string {
	out := map[string][]string{}
	if lookup == nil {
		return out
	}
	for _, t := range trunks {
		for _, name := range trunkNames(t) {
			if _, err := lookup(ctx, name); err != nil && !notFound(err) {
				out[t.ID] = append(out[t.ID], name)
			}
		}
	}
	return out
}

// AnyAnswers looks the names up side by side and reports whether the
// resolver answers for one of them now. Each name has the time of one check,
// so many without an answer do not keep it from the others.
func AnyAnswers(ctx context.Context, names []string, lookup Lookup) bool {
	var any atomic.Bool
	eachName(names, func(name string) {
		ctx, cancel := context.WithTimeout(ctx, trunkNamesBudget)
		defer cancel()
		if _, err := lookup(ctx, name); err == nil || notFound(err) {
			any.Store(true)
		}
	})
	return any.Load()
}

// CheckTrunkNames is TrunkNameProblems as a ValidationError, for a save:
// nil when no name leads to a refused address.
func CheckTrunkNames(ctx context.Context, cfg Config, lookup Lookup) error {
	problems := TrunkNameProblems(ctx, cfg, lookup)
	if len(problems) == 0 {
		return nil
	}
	errs := make(ValidationError, 0, len(problems))
	for _, p := range problems {
		errs = append(errs, FieldError{Field: p.Field, Problem: p.Problem})
	}
	return errs
}

// WithoutTrunks returns cfg without the trunks in out: no endpoint, no
// registration, no DIDs, and no hop of an emergency route, inbound
// fallback number or failsafe block on them. cfg itself is not changed.
func WithoutTrunks(cfg Config, out map[string]bool) Config {
	if len(out) == 0 {
		return cfg
	}
	keep := func(route []EmergencyHop) []EmergencyHop {
		return slices.DeleteFunc(slices.Clone(route), func(h EmergencyHop) bool { return out[h.TrunkID] })
	}
	cfg.Trunks = slices.DeleteFunc(slices.Clone(cfg.Trunks), func(t Trunk) bool { return out[t.ID] })
	cfg.Emergency.Route = keep(cfg.Emergency.Route)
	cfg.Devices = slices.Clone(cfg.Devices)
	for i := range cfg.Devices {
		if len(cfg.Devices[i].EmergencyRoute) > 0 {
			cfg.Devices[i].EmergencyRoute = keep(cfg.Devices[i].EmergencyRoute)
		}
	}
	cfg.InboundFallback.Blocks.TrunksWithoutPlus = slices.DeleteFunc(slices.Clone(cfg.InboundFallback.Blocks.TrunksWithoutPlus),
		func(id string) bool { return out[id] })
	if out[cfg.InboundFallback.TrunkID] {
		cfg.InboundFallback.Number, cfg.InboundFallback.TrunkID = "", ""
	}
	return cfg
}
