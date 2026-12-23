package astconf

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// The limit of SIP requests (#409). NeoPBX's own Asterisk module
// res_pjsip_neopbx_limits (docker/asterisk/res_pjsip_neopbx_limits.c)
// counts every SIP request per address and per phone before Asterisk looks
// up an endpoint or asks for a password, and leaves out what is over.
// docs/security.md has the rules.

// ModuleLimits is the module that reads FileLimits. An Asterisk from
// before it (pbx.LevelRequestLimit) runs without it and limits nothing.
const ModuleLimits = "res_pjsip_neopbx_limits.so"

// RequestLimit is what the module counts against.
type RequestLimit struct {
	// AddressPerSecond is how many requests a second one address may send
	// in all, an IPv6 address counted as its /64, without those of phones
	// that registered; 0 is no limit. Ten seconds' worth may come at once.
	AddressPerSecond int
	// PhonePerSecond is how many one phone (a user at an address) may
	// send, in the same way.
	PhonePerSecond int
	// Exempt are the networks nothing is counted for: the lines'
	// providers, all of whose calls come from a few addresses.
	Exempt []string
	// Shared are the networks where only the limit per phone counts: the
	// server's own addresses, where web phones and the gateways of remote
	// sites come from, and the addresses an admin allowed.
	Shared []string
}

// MaxRequestsPerSecond is the highest limit, MaxLimitNetworks the most
// networks Exempt and Shared hold together: the module goes through them
// for every request.
const (
	MaxRequestsPerSecond = 10000
	MaxLimitNetworks     = 2000
)

func (c *checker) requestLimit(l RequestLimit) {
	for _, r := range []struct {
		name string
		n    int
	}{{"address_per_second", l.AddressPerSecond}, {"phone_per_second", l.PhonePerSecond}} {
		if r.n < 0 || r.n > MaxRequestsPerSecond {
			c.add("request_limit."+r.name, "must be 0 to %d", MaxRequestsPerSecond)
		}
	}
	if len(l.Exempt)+len(l.Shared) > MaxLimitNetworks {
		c.add("request_limit", "holds more than %d networks", MaxLimitNetworks)
	}
	for _, list := range []struct {
		name string
		nets []string
	}{{"exempt", l.Exempt}, {"shared", l.Shared}} {
		for i, n := range list.nets {
			if p, err := netip.ParsePrefix(n); err != nil || p.Addr().Zone() != "" {
				c.add(fmt.Sprintf("request_limit.%s[%d]", list.name, i), "is not a network in CIDR form")
			}
		}
	}
}

func renderLimits(cfg Config) *confWriter {
	w := newConfWriter(FileLimits)
	l := cfg.RequestLimit
	w.comment("", "How many SIP requests an address and a phone may send (docs/security.md). 0 is no limit.")
	w.section("general")
	w.setInt("address_per_second", l.AddressPerSecond)
	w.setInt("phone_per_second", l.PhonePerSecond)
	if l.AddressPerSecond == 0 && l.PhonePerSecond == 0 {
		return w
	}
	w.section("exempt", "Nothing is counted: the lines' providers.")
	for _, n := range sortedNetworks(l.Exempt) {
		w.set("network", n)
	}
	w.section("shared", "Only the limit per phone counts: the server itself and allowed addresses.")
	for _, n := range sortedNetworks(l.Shared) {
		w.set("network", n)
	}
	w.section("emergency", "A call to a number that ends in one of these is never limited.")
	for _, n := range emergencyEndings(cfg.Emergency) {
		w.set("number", n)
	}
	return w
}

// emergencyEndings are the digits every way of dialling an emergency
// number ends in: the numbers and their other forms, and what is left of
// them to dial after an outside line whose rule puts digits in front. The
// module lets a call through whose number ends in one of them, whatever
// comes before, so it takes every number the engine and the failsafe read
// as an emergency number (numbering.EmergencyReadingOf), and more.
func emergencyEndings(e Emergency) []string {
	digits := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, s)
	}
	seen := map[string]bool{}
	for _, n := range emergencyNumberSet(e) {
		seen[digits(n)] = true
	}
	for a, n := range emergencyAliases(e) {
		seen[digits(a)] = true
		seen[digits(n)] = true
	}
	forms := make([]string, 0, len(seen))
	for f := range seen {
		forms = append(forms, f)
	}
	for _, l := range e.OutsideLines {
		pre := digits(l.Prepend)
		for i := range pre {
			for _, f := range forms {
				rest, ok := strings.CutPrefix(f, pre[i:])
				if !ok || rest == "" {
					continue
				}
				if l.Digits == 0 {
					rest = digits(l.Prefix) + rest
				}
				seen[rest] = true
			}
		}
	}
	delete(seen, "")
	out := make([]string, 0, len(seen))
	for f := range seen {
		// Another one it ends in covers it
		covered := false
		for i := 1; i < len(f) && !covered; i++ {
			covered = seen[f[i:]]
		}
		if !covered {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return out
}
