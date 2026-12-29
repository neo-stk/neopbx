package astconf

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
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

// Blocked is the address list as the module holds it from the level
// pbx.LevelBlockedEmergency on: it refuses what comes from Networks like
// Asterisk's own list, except calls to an emergency number.
type Blocked struct {
	// Networks are blocked, Except never is, also inside one of them. IPv4
	// is written in IPv4 form.
	Networks, Except []string
}

// MaxBlockedNetworks is the most networks a Blocked holds together: as many
// as the firewall set took before.
const MaxBlockedNetworks = 100000

func (c *checker) blocked(b *Blocked, http HTTPServer) {
	if b == nil {
		return
	}
	if len(b.Networks)+len(b.Except) > MaxBlockedNetworks {
		c.add("blocked", "holds more than %d networks", MaxBlockedNetworks)
		return
	}
	c.networks("blocked.networks", b.Networks, ownAddresses(http))
	c.networks("blocked.except", b.Except, nil)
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
	if l.AddressPerSecond > 0 || l.PhonePerSecond > 0 {
		renderLimitLists(w, cfg)
	}
	if cfg.Blocked != nil {
		renderBlocked(w, cfg)
	}
	return w
}

func renderLimitLists(w *confWriter, cfg Config) {
	l := cfg.RequestLimit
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
}

// SectionBlocked is the section of neopbx_limits.conf that holds the
// address list. It is there from the level that reads it on, also with
// nothing blocked.
const SectionBlocked = "blocked"

// renderBlocked writes the address list for the module: an address of a
// network reaches nothing but the emergency numbers, unless except holds it.
func renderBlocked(w *confWriter, cfg Config) {
	w.section(SectionBlocked, "The address list (docs/security.md): from these networks only a call to one of",
		"the numbers goes on to the check of its password. The numbers are whole, an X is",
		"any digit, and a code may stand before each.")
	for _, n := range sortedNetworks(inOwnForm(cfg.Blocked.Networks)) {
		w.set("network", n)
	}
	for _, n := range sortedNetworks(inOwnForm(cfg.Blocked.Except)) {
		w.set("except", n)
	}
	numbers, codes := emergencyDialled(cfg.Emergency)
	for _, c := range codes {
		w.set("code", c)
	}
	for _, n := range numbers {
		w.set("number", n)
	}
}

// inOwnForm writes IPv4 networks given in IPv6 form as IPv4: the module
// looks an IPv4 address up among the IPv4 networks alone.
func inOwnForm(list []string) []string {
	out := slices.Clone(list)
	for i, n := range out {
		if p, err := netip.ParsePrefix(n); err == nil && p.Addr().Is4In6() && p.Bits() >= 96 {
			out[i] = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96).String()
		}
	}
	return out
}

// HoldsBlocked reports whether a neopbx_limits.conf has the address list.
func HoldsBlocked(limits []byte) bool {
	return slices.Contains(strings.Split(strings.ReplaceAll(string(limits), "\r", ""), "\n"), "["+SectionBlocked+"]")
}

// emergencyDialled are the whole strings that dial an emergency number of
// the configuration, as numbering.EmergencyKey leaves them, with an X for a
// digit that may be any, and the codes that may stand before each. The module
// takes codes off the start of a number alone, so the forms behind an outside
// line are there with up to two of them: one that the phone adds and one that the
// caller dials. With many countries and lines the list would get longer than
// maxDialled that way, and they are there with one. It is a list for all countries and companies: whether a number is
// one for the phone that calls is the engine's and the failsafe's to say.
func emergencyDialled(e Emergency) (numbers, codes []string) {
	if numbers, codes = emergencyDialledWith(e, true); len(numbers) > maxDialled {
		numbers, codes = emergencyDialledWith(e, false)
	}
	return numbers, codes
}

// maxDialled is how long the list of emergencyDialled may get by the second code
// behind an outside line. Asterisk reads the whole list at every change of the
// address list.
const maxDialled = 200_000

// emergencyDialledWith is emergencyDialled with up to two codes behind an outside
// line or with one. The first stops as soon as it is longer than maxDialled.
func emergencyDialledWith(e Emergency, two bool) (numbers, codes []string) {
	forms := map[string]bool{}
	add := func(s string) {
		if k, ok := numbering.EmergencyKey(s); ok && k != "" {
			forms[k] = true
		}
	}
	for _, n := range emergencyNumberSet(e) {
		add(n)
	}
	for a, n := range emergencyAliases(e) {
		add(a)
		add(n)
	}
	codes = presentationCodes(e.Countries)
	coded := func(f string) bool {
		return slices.ContainsFunc(codes, func(c string) bool { return len(f) > len(c) && strings.HasPrefix(f, c) && forms[f[len(c):]] })
	}
	behind := slices.Clone(codes)
	if two {
		for _, c := range codes {
			for _, second := range codes {
				behind = append(behind, c+second)
			}
		}
	}
	seen := map[string]bool{}
	for f := range forms {
		if two && len(seen) > maxDialled {
			break
		}
		plain := !coded(f)
		if plain {
			seen[f] = true
		}
		for _, l := range e.OutsideLines {
			if l.Prefix == "" && l.Digits == 0 {
				continue
			}
			pre := l.Prefix + strings.Repeat("X", l.Digits)
			seen[pre+f] = true
			if rest, ok := strings.CutPrefix(f, l.Prepend); ok && rest != "" {
				seen[pre+rest] = true
			}
			if !plain {
				continue
			}
			for _, c := range behind {
				seen[pre+c+f] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(seen)), codes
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
