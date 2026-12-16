package astconf

import (
	"context"
	"fmt"
	"net"
	"net/netip"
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

// CheckTrunkNames resolves the host names among the trunks' hosts and
// match entries and refuses a name with an address Validate would refuse
// as a literal: loopback, unspecified, link-local, multicast, or the
// address of Asterisk's HTTP server (#112). Every request from such an
// address would be the trunk's, without a password. A name that does not
// resolve, or not in time, passes: Asterisk resolves it again when it
// loads the trunk, so this is a guard, not a guarantee.
func CheckTrunkNames(ctx context.Context, cfg Config, lookup Lookup) error {
	if lookup == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, trunkNamesBudget)
	defer cancel()
	c := &checker{}
	resolved := map[string][]netip.Addr{}
	check := func(field, v string) {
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
			p := netip.PrefixFrom(a, a.BitLen())
			if what := notTrunkSource(p); what != "" {
				c.add(field, "resolves to %s, which is in %s; no provider calls from there", a, what)
				return
			}
			if http, err := netip.ParseAddr(cfg.System.HTTP.Address); err == nil && http.Unmap() == a {
				c.add(field, "resolves to %s, the address of Asterisk's HTTP server, which the web callers' requests come from", a)
				return
			}
		}
	}
	for i, t := range cfg.Trunks {
		f := fmt.Sprintf("trunks[%d]", i)
		if t.Mode != TrunkPeer {
			check(f+".host", t.Host)
		}
		for j, m := range t.Match {
			check(fmt.Sprintf("%s.match[%d]", f, j), m)
		}
	}
	if len(c.errs) > 0 {
		return c.errs
	}
	return nil
}
