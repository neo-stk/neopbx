package astconf

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"time"
)

// Lookup resolves a host name to its addresses.
type Lookup func(ctx context.Context, name string) ([]netip.Addr, error)

// NetLookup resolves a name with the system's resolver.
func NetLookup(ctx context.Context, name string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", name)
}

// trunkNamesBudget bounds the lookups of one check, so a slow resolver
// holds up a save or an apply for this long at most.
const trunkNamesBudget = 3 * time.Second

// TrunkNameProblem is a trunk's host or match name that resolves to an
// address no trunk may take requests from.
type TrunkNameProblem struct {
	TrunkID string
	Field   string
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
// loads the trunk, so this is a guard, not a guarantee. A nil lookup
// finds nothing.
func TrunkNameProblems(ctx context.Context, cfg Config, lookup Lookup) []TrunkNameProblem {
	if lookup == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, trunkNamesBudget)
	defer cancel()
	var out []TrunkNameProblem
	resolved := map[string][]netip.Addr{}
	check := func(id, field, v string) {
		if v == "" {
			return
		}
		if _, err := netip.ParseAddr(v); err == nil {
			return
		}
		if _, err := netip.ParsePrefix(v); err == nil {
			return
		}
		addrs, ok := resolved[v]
		if !ok {
			addrs, _ = lookup(ctx, v)
			resolved[v] = addrs
		}
		for _, a := range addrs {
			a = a.Unmap().WithZone("")
			p := TrunkNameProblem{TrunkID: id, Field: field, Address: a}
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
