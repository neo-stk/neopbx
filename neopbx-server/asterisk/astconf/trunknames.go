package astconf

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Lookup resolves a host name to its addresses: those Asterisk takes for an
// identify object's match entry, unless the context asks for others (ofHost,
// ofServers).
type Lookup func(ctx context.Context, name string) ([]netip.Addr, error)

// lookupKind says in a Lookup's context which addresses of the name it is
// about.
type lookupKind struct{}

const hostItself = "host"

// ofHost asks for the addresses of the host itself, without SRV records: where
// Asterisk sends to a name with a port, and what an external address is.
func ofHost(ctx context.Context) context.Context {
	return context.WithValue(ctx, lookupKind{}, hostItself)
}

// ofServers asks for the addresses of the servers the name's SRV records for
// a transport lead to, not found without such records.
func ofServers(ctx context.Context, t Transport) context.Context {
	return context.WithValue(ctx, lookupKind{}, srvOf(t))
}

// srvOf is the prefix of the SRV records Asterisk asks for on a transport.
func srvOf(t Transport) string {
	switch t {
	case TransportTLS:
		return "_sips._tcp."
	case TransportTCP:
		return "_sip._tcp."
	}
	return "_sip._udp."
}

// NetLookup is LookupBy with the system's resolver.
func NetLookup(ctx context.Context, name string) ([]netip.Addr, error) {
	return LookupBy(net.DefaultResolver)(ctx, name)
}

// srvPatience is how long the lookup of a match entry waits for its SRV
// records once the host itself has an answer: some routers' name servers
// never answer a question for SRV records.
const srvPatience = time.Second

// LookupBy resolves names with a resolver. For a match entry it goes as
// Asterisk does: the servers of the name's SRV records, of whatever
// transport, and the host itself only without any.
func LookupBy(r *net.Resolver) Lookup {
	host := func(ctx context.Context, name string) ([]netip.Addr, error) { return r.LookupNetIP(ctx, "ip", name) }
	servers := func(ctx context.Context, name string) ([]netip.Addr, error) {
		_, records, err := r.LookupSRV(ctx, "", "", name)
		if err != nil {
			return nil, err
		}
		// A server without an answer does not hide where the others lead
		var out []netip.Addr
		var silent error
		for _, s := range records {
			got, err := host(ctx, s.Target)
			if err != nil && !notFound(err) {
				silent = err
			}
			out = append(out, got...)
			if sink, ok := ctx.Value(targetSink{}).(*[]Target); ok {
				*sink = append(*sink, srvTargets(s, got)...)
			}
		}
		if silent != nil {
			return out, silent
		}
		if len(out) == 0 {
			return nil, &net.DNSError{Err: "no server has an address", Name: name, IsNotFound: true}
		}
		return out, nil
	}
	return func(ctx context.Context, name string) ([]netip.Addr, error) {
		switch kind, _ := ctx.Value(lookupKind{}).(string); kind {
		case "":
		case hostItself:
			return host(ctx, name)
		default:
			return servers(ctx, kind+name)
		}
		sctx, cancel := context.WithCancel(ctx)
		defer cancel()
		kinds := []Transport{TransportUDP, TransportTCP, TransportTLS}
		found, errs := make([][]netip.Addr, len(kinds)), make([]error, len(kinds))
		var wg sync.WaitGroup
		for i, t := range kinds {
			wg.Go(func() { found[i], errs[i] = servers(sctx, srvOf(t)+name) })
		}
		own, ownErr := host(ctx, name)
		if ownErr == nil {
			defer time.AfterFunc(srvPatience, cancel).Stop()
		}
		wg.Wait()
		if all := slices.Concat(found...); len(all) > 0 {
			return all, nil
		}
		if notFound(ownErr) {
			// Whether the name leads nowhere is known once each question
			// has its answer
			for _, err := range errs {
				if err != nil && !notFound(err) {
					return nil, err
				}
			}
		}
		return own, ownErr
	}
}

// nextHopAddresses are the addresses Asterisk sends a trunk's requests to
// when its next hop is a name: without a port, the servers of its SRV
// records for the trunk's transport, else the host itself.
func (t Trunk) nextHopAddresses(ctx context.Context, lookup Lookup) ([]netip.Addr, error) {
	if t.nextPort() == 0 {
		addrs, err := lookup(ofServers(ctx, t.Transport), t.nextHop())
		if err == nil && len(addrs) > 0 || err != nil && !notFound(err) {
			return addrs, err
		}
	}
	return lookup(ofHost(ctx), t.nextHop())
}

// nextHopKey names the question nextHopAddresses asks, for its last answer.
func (t Trunk) nextHopKey() string {
	if t.nextPort() == 0 {
		return srvOf(t.Transport) + t.nextHop()
	}
	return t.nextHop()
}

// notFound reports the answer that a name has no records, as against a
// resolver that did not answer.
func notFound(err error) bool {
	var dns *net.DNSError
	return errors.As(err, &dns) && dns.IsNotFound
}

// Remember is lookup with each question asked once, for several at a time.
func Remember(lookup Lookup) Lookup {
	if lookup == nil {
		return nil
	}
	type answer struct {
		addrs []netip.Addr
		err   error
	}
	type question struct{ kind, name string }
	var mu sync.Mutex
	known := map[question]answer{}
	return func(ctx context.Context, name string) ([]netip.Addr, error) {
		kind, _ := ctx.Value(lookupKind{}).(string)
		q := question{kind, name}
		mu.Lock()
		a, ok := known[q]
		mu.Unlock()
		if !ok {
			a.addrs, a.err = lookup(ctx, name)
			mu.Lock()
			known[q] = a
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
// resolve, or not in time, passes; Unanswered names those to look up again.
// Looked at are the addresses the trunk's calls may come from and those its
// requests go to (nextHopAddresses). Asterisk does not look the names up
// itself: it gets addresses that passed the same check (Names.Records). The
// names are looked up side by side: one without an answer takes no time from
// the others. A nil lookup finds nothing.
func TrunkNameProblems(ctx context.Context, cfg Config, lookup Lookup) []TrunkNameProblem {
	if lookup == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, trunkNamesBudget)
	defer cancel()
	lookup = withShortAddresses(lookup)
	var out []TrunkNameProblem
	// Asked side by side: they share one budget
	var resolved, to map[string][]netip.Addr
	var wg sync.WaitGroup
	wg.Go(func() { resolved = resolveNames(ctx, cfg.Trunks, lookup) })
	wg.Go(func() { to = requestAddresses(ctx, cfg.Trunks, lookup) })
	wg.Wait()
	check := func(id, field, v string, requests []netip.Addr) {
		for _, a := range slices.Concat(resolved[v], requests) {
			a = a.Unmap().WithZone("")
			if problem := cfg.System.notASource(a); problem != "" {
				out = append(out, TrunkNameProblem{TrunkID: id, Field: field, Name: v, Address: a, Problem: problem})
				return
			}
		}
	}
	for i, t := range cfg.Trunks {
		f := fmt.Sprintf("trunks[%d]", i)
		if t.Mode != TrunkPeer {
			check(t.ID, f+".host", t.Host, to[t.direct().nextHopKey()])
		}
		for j, m := range t.Match {
			check(t.ID, fmt.Sprintf("%s.match[%d]", f, j), m, nil)
		}
		if t.Second != nil {
			check(t.ID, f+".second.host", t.Second.Host, to[t.atSecond().direct().nextHopKey()])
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
	return slices.DeleteFunc(hosts, func(h string) bool { return !isHostName(h) })
}

// isHostName reports whether a host or match entry is a name, not an address,
// a network or empty.
func isHostName(h string) bool {
	_, notAddr := netip.ParseAddr(h)
	_, notNet := netip.ParsePrefix(h)
	return h != "" && notAddr != nil && notNet != nil
}

// withShortAddresses answers for a host that Asterisk takes for an IPv4
// address before it asks any name server, though it is not written as one.
func withShortAddresses(lookup Lookup) Lookup {
	return func(ctx context.Context, host string) ([]netip.Addr, error) {
		if a, ok := shortAddress(host); ok {
			return []netip.Addr{a}, nil
		}
		return lookup(ctx, host)
	}
}

// shortAddress reads an IPv4 address the way inet_aton does: one to four
// numbers, decimal, octal after a 0 or hexadecimal after 0x, of which the
// last one fills the bytes that are left, so 10.1 is 10.0.0.1.
func shortAddress(host string) (netip.Addr, bool) {
	parts := strings.Split(host, ".")
	if len(parts) > 4 {
		return netip.Addr{}, false
	}
	var v uint64
	for i, p := range parts {
		base := 10
		if hex := strings.TrimPrefix(strings.ToLower(p), "0x"); len(hex) < len(p) {
			p, base = hex, 16
		} else if len(p) > 1 && p[0] == '0' {
			base = 8
		}
		n, err := strconv.ParseUint(p, base, 32)
		bits := 8
		if i == len(parts)-1 {
			bits = 8 * (4 - i)
		}
		if err != nil || n>>bits != 0 {
			return netip.Addr{}, false
		}
		v = v<<bits | n
	}
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}), true
}

// ShortHosts are the hosts and match entries of a trunk that Asterisk takes for
// an IPv4 address though they are not written as one, such as 10.1 for 10.0.0.1.
// The rest of the server takes them for names (#3030).
func ShortHosts(t Trunk) []string {
	return slices.DeleteFunc(trunkNames(t), func(h string) bool { return !IsShortAddress(h) })
}

// IsShortAddress reports a host of ShortHosts.
func IsShortAddress(h string) bool {
	_, short := shortAddress(h)
	return short && isHostName(h)
}

// direct is the trunk without its outbound proxy.
func (t Trunk) direct() Trunk {
	t.OutboundProxy, t.OutboundProxyPort = "", 0
	return t
}

// requestAddresses looks up where requests to the trunks' hosts go, by
// nextHopKey. A proxy in front of a host is left aside: it may be on this
// server (proxySource).
func requestAddresses(ctx context.Context, trunks []Trunk, lookup Lookup) map[string][]netip.Addr {
	hosts := map[string]Trunk{}
	for _, t := range trunks {
		if t.Mode == TrunkPeer {
			continue
		}
		at := []Trunk{t.direct()}
		if t.Second != nil {
			at = append(at, t.atSecond().direct())
		}
		for _, h := range at {
			if isHostName(h.Host) {
				hosts[h.nextHopKey()] = h
			}
		}
	}
	var mu sync.Mutex
	out := map[string][]netip.Addr{}
	eachName(slices.Collect(maps.Keys(hosts)), func(key string) {
		// Without an answer for the SRV records they go to the host. Asked
		// side by side, since such an answer takes all the time there is
		var own []netip.Addr
		var wg sync.WaitGroup
		wg.Go(func() { own, _ = lookup(ofHost(ctx), hosts[key].Host) })
		addrs, err := hosts[key].nextHopAddresses(ctx, lookup)
		wg.Wait()
		if err != nil && !notFound(err) {
			addrs = slices.Concat(addrs, own)
		}
		mu.Lock()
		defer mu.Unlock()
		out[key] = addrs
	})
	return out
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

// WithoutFallbackOver returns cfg without the outside number of the inbound
// fallback when its trunk is one of ids, the lines without an address to name
// to their provider: the call would have no sound (#2997). The fallback's
// devices still ring. cfg itself is not changed.
func WithoutFallbackOver(cfg Config, ids []string) Config {
	if slices.Contains(ids, cfg.InboundFallback.TrunkID) {
		cfg.InboundFallback.Number, cfg.InboundFallback.TrunkID = "", ""
	}
	return cfg
}
