package pbx

import (
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Asterisk offers every address of the machine for the sound of a call in a
// browser or an app, and the far side tries each. The addresses of Docker's own
// networks and other bridges inside the machine reach nobody outside and only
// cost time, one to two seconds with 68 of them (#3588).

// ClosedAddresses are the machine's addresses in networks that nobody outside
// comes in by: bridges without a network card or a gateway behind them. Asterisk
// shares the server's network, as for HasPublicIPv6. A test may replace it.
var ClosedAddresses = func() []netip.Addr {
	list, err := net.Interfaces()
	if err != nil {
		return nil
	}
	addrs, live := map[string][]netip.Addr{}, map[string]bool{}
	for _, i := range list {
		if i.Flags&net.FlagUp == 0 {
			continue // Asterisk doesn't offer it either
		}
		live[i.Name] = i.Flags&net.FlagRunning != 0
		of, err := i.Addrs()
		if err != nil {
			return nil // half a list could leave out the wrong one
		}
		addrs[i.Name] = []netip.Addr{}
		for _, a := range of {
			if n, ok := a.(*net.IPNet); ok {
				if ip, ok := netip.AddrFromSlice(n.IP); ok {
					addrs[i.Name] = append(addrs[i.Name], ip.Unmap())
				}
			}
		}
	}
	return closedAddresses("/sys/class/net", "/proc/net", addrs, live)
}

// closedAddresses reads sys and proc for the interfaces in addrs; live are those
// with a link. What it can't tell stays offered, and so does everything when no
// address with a link would be left: a card without its cable reaches nobody.
func closedAddresses(sys, proc string, addrs map[string][]netip.Addr, live map[string]bool) []netip.Addr {
	gateways := gatewayInterfaces(proc)
	closed := map[string]bool{}
	for name := range addrs {
		if exists(filepath.Join(sys, name, "bridge")) && !leadsOut(sys, name, gateways, 0) {
			closed[name] = true
			for _, port := range entries(filepath.Join(sys, name, "brif")) {
				closed[port] = true
			}
		}
	}
	var in, out []netip.Addr
	left := false
	for name, of := range addrs {
		for _, ip := range of {
			switch {
			case ip.IsLoopback():
			case closed[name]:
				in = append(in, ip)
			default:
				out = append(out, ip)
				left = left || live[name] && !ip.IsLinkLocalUnicast()
			}
		}
	}
	if !left {
		return nil
	}
	in = slices.DeleteFunc(in, func(ip netip.Addr) bool { return slices.Contains(out, ip) })
	slices.SortFunc(in, netip.Addr.Compare)
	return slices.Compact(in)
}

// leadsOut reports whether an interface, or one below it (a bridge's port, the
// card under a VLAN or a bond), is a network card or has a gateway behind it.
func leadsOut(sys, name string, gateways map[string]bool, depth int) bool {
	if gateways[name] || exists(filepath.Join(sys, name, "device")) {
		return true
	}
	if depth > 8 {
		return true
	}
	below := entries(filepath.Join(sys, name, "brif"))
	for _, e := range entries(filepath.Join(sys, name)) {
		if lower, ok := strings.CutPrefix(e, "lower_"); ok {
			below = append(below, lower)
		}
	}
	return slices.ContainsFunc(below, func(n string) bool { return leadsOut(sys, n, gateways, depth+1) })
}

// gatewayInterfaces are the interfaces a route with a gateway, or a default
// route, goes through.
func gatewayInterfaces(proc string) map[string]bool {
	found := map[string]bool{}
	for _, f := range routeFields(filepath.Join(proc, "route"), 8) {
		// Iface Destination Gateway Flags RefCnt Use Metric Mask
		if none(f[2]) && !(none(f[1]) && none(f[7])) {
			continue
		}
		found[f[0]] = true
	}
	for _, f := range routeFields(filepath.Join(proc, "ipv6_route"), 10) {
		// destination length source length next-hop metric refcnt use flags interface
		if none(f[4]) && !none(f[1]) {
			continue
		}
		found[f[9]] = true
	}
	return found
}

func none(hex string) bool { return strings.Trim(hex, "0") == "" }

func routeFields(path string, atLeast int) [][]string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out [][]string
	for line := range strings.Lines(string(b)) {
		if f := strings.Fields(line); len(f) >= atLeast && f[0] != "Iface" {
			out = append(out, f)
		}
	}
	return out
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func entries(dir string) []string {
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(list))
	for _, e := range list {
		names = append(names, e.Name())
	}
	return names
}

// closedLook is how often WatchClosedAddresses looks.
const closedLook = 10 * time.Second

// WatchClosedAddresses calls changed when a network inside the machine came or
// went, so that Asterisk's list follows without a restart.
func WatchClosedAddresses(ctx context.Context, changed func()) {
	watchClosed(ctx, closedLook, changed)
}

func watchClosed(ctx context.Context, every time.Duration, changed func()) {
	last := ClosedAddresses()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if now := ClosedAddresses(); !slices.Equal(now, last) {
				last = now
				changed()
			}
		}
	}
}
