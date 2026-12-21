// Package allowfrom is the console's network allow list: when it holds
// entries, the console, its API and its sign-in answer only requests from
// those addresses and networks. The health check, the OpenAPI description
// and the metrics stay open (their own rules apply).
//
// The list is the setting console.allow_from, entries separated by commas
// or new lines. An admin who locks themselves out clears it on the server
// with "neopbx-server console-allow-from clear".
package allowfrom

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

// Key is the server_config key of the list.
const Key = "console.allow_from"

// MaxEntries is the most entries the list takes.
const MaxEntries = 100

// ErrEntry is the error for an entry that is no address or network.
var ErrEntry = errors.New("allowfrom: not an address or network")

// Parse reads a list: addresses (one host) and networks in CIDR form,
// separated by commas, spaces or new lines.
func Parse(text string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' || r == '\r' || r == '\t' }) {
		p, err := ParseEntry(f)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if len(out) > MaxEntries {
		return nil, fmt.Errorf("allowfrom: more than %d entries", MaxEntries)
	}
	return out, nil
}

// ParseEntry reads one address or network.
func ParseEntry(s string) (netip.Prefix, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, fmt.Errorf("%w: %q", ErrEntry, s)
		}
		return p.Masked(), nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("%w: %q", ErrEntry, s)
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), nil
}

// Format writes a list the way Parse reads it.
func Format(list []netip.Prefix) string {
	parts := make([]string, len(list))
	for i, p := range list {
		if p.Bits() == p.Addr().BitLen() {
			parts[i] = p.Addr().String()
		} else {
			parts[i] = p.String()
		}
	}
	return strings.Join(parts, ",")
}

// Allowed reports whether the address may use the console: always for an
// empty list, else when an entry holds it. An address that does not read
// is refused by a list.
func Allowed(list []netip.Prefix, ip string) bool {
	if len(list) == 0 {
		return true
	}
	a, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return false
	}
	a = a.Unmap().WithZone("")
	for _, p := range list {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
