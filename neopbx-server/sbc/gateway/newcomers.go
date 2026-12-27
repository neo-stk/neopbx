package gateway

import (
	"maps"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

const (
	// maxNewcomers is how many new addresses of a large network get an
	// answer within newcomerTime, and how many more that ask again. Linux
	// looks up 1024 addresses at a time, and the phones the server knows
	// need their place among them.
	maxNewcomers = 256
	newcomerTime = 4 * time.Second
	// maxMissed is how many addresses without an answer are remembered,
	// twice.
	maxMissed = 4096
)

// newcomers spaces out the answers to addresses the server has not dealt
// with yet, in networks with more than 512 addresses. In smaller ones, and
// for phones behind a router, it limits nothing. An address that asks again
// has places of its own: a phone repeats a request after half a second, and
// at least every four.
type newcomers struct {
	mu           sync.Mutex
	large        []netip.Prefix
	first, again places
	// missed are the addresses that got no answer since then, before the
	// ones of the time before.
	missed, before map[netip.Addr]bool
	since          time.Time
}

// places are addresses that get answers, and when each had its last.
type places map[netip.Addr]time.Time

// take gives an address a place, or keeps its own, if there is one.
func (p *places) take(a netip.Addr, now time.Time) bool {
	if _, ok := (*p)[a]; !ok && len(*p) >= maxNewcomers {
		maps.DeleteFunc(*p, func(_ netip.Addr, at time.Time) bool { return now.Sub(at) > newcomerTime })
		if len(*p) >= maxNewcomers {
			return false
		}
	}
	if *p == nil {
		*p = places{}
	}
	(*p)[a] = now
	return true
}

// learn reads which networks this machine is in.
func (n *newcomers) learn() {
	addrs, _ := net.InterfaceAddrs()
	var large []netip.Prefix
	for _, a := range addrs {
		p, err := netip.ParsePrefix(a.String())
		if err == nil && !p.Addr().IsLoopback() && p.Addr().BitLen()-p.Bits() > 9 {
			large = append(large, p.Masked())
		}
	}
	n.mu.Lock()
	n.large = large
	n.mu.Unlock()
}

// admit reports whether a new address gets an answer now.
func (n *newcomers) admit(a netip.Addr, now time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !slices.ContainsFunc(n.large, func(p netip.Prefix) bool { return p.Contains(a) }) {
		return true
	}
	_, had := n.again[a]
	if (had || n.missed[a] || n.before[a]) && n.again.take(a, now) || n.first.take(a, now) {
		return true
	}
	if n.missed == nil || len(n.missed) >= maxMissed || now.Sub(n.since) > newcomerTime {
		n.missed, n.before, n.since = map[netip.Addr]bool{}, n.missed, now
	}
	n.missed[a] = true
	return false
}
