// Package ssrfguard keeps the server's own requests away from addresses an
// admin did not mean: when an admin types a URL or a host (an identity
// provider, a directory), the server connects only to public addresses,
// and to private ones only inside the networks the admin allowed for that
// target.
//
// The check runs on the address each connection actually goes to (the
// dialer's Control step, after the name was resolved), so a name that
// resolves to another address the second time, or a redirect to a private
// address, is refused as well. The cloud metadata addresses are refused
// even inside an allowed network.
package ssrfguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"
)

// ErrBlocked is the error of every refused address or URL; errors.Is finds
// it in the errors of a dial and of an HTTP request.
var ErrBlocked = errors.New("ssrfguard: address not allowed")

// BlockedError names the address that was refused.
type BlockedError struct {
	Address string
	Reason  string
}

func (e *BlockedError) Error() string {
	return fmt.Sprintf("ssrfguard: %s: %s", e.Address, e.Reason)
}

// Is makes errors.Is(err, ErrBlocked) true.
func (e *BlockedError) Is(target error) bool { return target == ErrBlocked }

// metadata are the cloud metadata services. Nothing reaches them, not
// even inside an allowed network.
var metadata = []netip.Prefix{
	netip.MustParsePrefix("169.254.169.254/32"),
	netip.MustParsePrefix("169.254.170.2/32"),
	netip.MustParsePrefix("100.100.100.200/32"),
	netip.MustParsePrefix("fd00:ec2::254/128"),
}

// blocked are the ranges a request reaches only inside an allowed network:
// this host, private and shared networks, link-local, multicast and the
// reserved ranges.
var blocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("fec0::/10"),
	netip.MustParsePrefix("ff00::/8"),
}

// never are those of blocked that no server to send something to has: no
// address, link-local, multicast and the range nobody uses.
var never = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"),
}

// OwnServer is the policy for a target that is an administrator's own server and
// may be in the office: this host and the private and shared networks are
// allowed. Cloud metadata, link-local and multicast addresses stay refused, in
// each way to write them.
func OwnServer() Policy {
	allowed := slices.DeleteFunc(slices.Clone(blocked), func(p netip.Prefix) bool { return slices.Contains(never, p) })
	return Policy{Allowed: append(allowed, nat64LocalUse), never: never}
}

// The IPv6 ranges that carry an IPv4 address a gateway reaches for them.
var (
	nat64         = netip.MustParsePrefix("64:ff9b::/96")
	nat64LocalUse = netip.MustParsePrefix("64:ff9b:1::/48")
	// The first /96 of it, where every way to read an address gives the last
	// four bytes or nothing a gateway reaches
	nat64Plain = netip.MustParsePrefix("64:ff9b:1::/96")
	sixToFour  = netip.MustParsePrefix("2002::/16")
)

// Policy says where requests to one target may go.
type Policy struct {
	// Allowed are the networks the admin allowed for this target. An
	// address inside one passes even when it is private or this host.
	Allowed []netip.Prefix
	// never are refused inside an allowed network too (OwnServer).
	never []netip.Prefix
	// RedirectToHTTP lets HTTPClient follow a redirect from https to http:
	// for a target the admin allowed http for.
	RedirectToHTTP bool
}

// ParseNetworks reads a list of addresses and networks ("10.20.0.0/16",
// "192.168.50.10", "fd00::/8"). An address is a network of one address.
func ParseNetworks(list []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(list))
	for _, raw := range list {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(s)
		if err != nil || a.Zone() != "" {
			return nil, fmt.Errorf("ssrfguard: %q is no address or network", s)
		}
		out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
	}
	return out, nil
}

// FormatNetworks writes networks back as text, an address of its own as
// the address.
func FormatNetworks(list []netip.Prefix) []string {
	out := make([]string, 0, len(list))
	for _, p := range list {
		if p.Bits() == p.Addr().BitLen() {
			out = append(out, p.Addr().String())
		} else {
			out = append(out, p.String())
		}
	}
	return out
}

// Embedded returns the IPv4 addresses an IPv6 address stands for: mapped,
// 6to4 or NAT64. In the NAT64 range for local use the network's own prefix
// decides where the IPv4 address sits (RFC 6052), and the server does not
// know the prefix, so an address there has one for each possible place.
func Embedded(a netip.Addr) []netip.Addr {
	if a.Is4In6() {
		return []netip.Addr{a.Unmap()}
	}
	if !a.Is6() {
		return nil
	}
	a = a.WithZone("")
	b := a.As16()
	last := netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]})
	switch {
	case sixToFour.Contains(a):
		return []netip.Addr{netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]})}
	case nat64.Contains(a), nat64Plain.Contains(a):
		return []netip.Addr{last}
	case nat64LocalUse.Contains(a):
		out := []netip.Addr{last}
		for _, v4 := range [][4]byte{{b[6], b[7], b[9], b[10]}, {b[7], b[9], b[10], b[11]}, {b[9], b[10], b[11], b[12]}} {
			if v4[0] != 0 { // 0.0.0.0/8 is no host behind a gateway
				out = append(out, netip.AddrFrom4(v4))
			}
		}
		return out
	}
	return nil
}

// Check refuses an address the policy does not let through.
func (p Policy) Check(a netip.Addr) error {
	a = a.WithZone("")
	all := append([]netip.Addr{a}, Embedded(a)...)
	in := func(n netip.Prefix, list []netip.Addr) bool { return slices.ContainsFunc(list, n.Contains) }
	for _, m := range metadata {
		if in(m, all) {
			return &BlockedError{Address: a.String(), Reason: "cloud metadata address"}
		}
	}
	stands := slices.Clone(all)
	if hosts := slices.DeleteFunc(slices.Clone(all[1:]), blocked[0].Contains); len(hosts) > 0 {
		// 0.0.0.0/8 is the padding of another way to read the address
		stands = append(hosts, a)
	}
	for _, n := range p.never {
		if in(n, stands) {
			return &BlockedError{Address: a.String(), Reason: "address no server has"}
		}
	}
	// Which IPv4 address a local gateway makes of it is not known, so only
	// the address itself counts, and only an allowed network lets it through
	unknown := nat64LocalUse.Contains(a) && !nat64Plain.Contains(a)
	if unknown {
		all = all[:1]
	}
	for _, n := range p.Allowed {
		if in(n, all) {
			return nil
		}
	}
	if unknown {
		return &BlockedError{Address: a.String(), Reason: "address of a local gateway"}
	}
	for _, b := range blocked {
		if in(b, all) {
			return &BlockedError{Address: a.String(), Reason: "private or local address"}
		}
	}
	if a.Is4() && a == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return &BlockedError{Address: a.String(), Reason: "broadcast address"}
	}
	return nil
}

// Dialer is a dialer that connects only to addresses Check lets through.
func (p Policy) Dialer(timeout time.Duration) *net.Dialer {
	return &net.Dialer{
		Timeout: timeout,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return &BlockedError{Address: address, Reason: "no address"}
			}
			a, err := netip.ParseAddr(host)
			if err != nil {
				return &BlockedError{Address: address, Reason: "no address"}
			}
			return p.Check(a)
		},
	}
}

// MaxRedirects is how many redirects a request of HTTPClient follows.
const MaxRedirects = 3

// HTTPClient is a client whose every connection goes through Dialer. It
// uses no proxy (a proxy would connect for it), follows at most
// MaxRedirects redirects and only to http and https. A request to an https
// address is never sent on to http, unless the policy has RedirectToHTTP.
func (p Policy) HTTPClient(timeout time.Duration) *http.Client {
	dialer := p.Dialer(timeout)
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= MaxRedirects {
				return errors.New("ssrfguard: too many redirects")
			}
			if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
				return &BlockedError{Address: req.URL.String(), Reason: "not http or https"}
			}
			if req.URL.Scheme == "http" && via[0].URL.Scheme == "https" && !p.RedirectToHTTP {
				return &BlockedError{Address: req.URL.Host, Reason: "a redirect from https to http"}
			}
			return nil
		},
	}
}

// ErrURL is the error of a URL CheckURL refuses.
var ErrURL = errors.New("ssrfguard: not an https URL")

// CheckURL reads a URL an admin typed: absolute, https (http only when
// allowHTTP), a host, no user name or password, no fragment. It does not
// resolve the host; the dialer checks the address at connect.
func CheckURL(raw string, allowHTTP bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return nil, ErrURL
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowHTTP {
			return nil, ErrURL
		}
	default:
		return nil, ErrURL
	}
	return u, nil
}

// Resolve looks a host up and checks every address, for a caller that
// wants to say early that a host is refused. The connection itself is
// checked again by the dialer.
func (p Policy) Resolve(ctx context.Context, host string) error {
	if a, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return p.Check(a)
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return err
	}
	for _, a := range addrs {
		if err := p.Check(a); err != nil {
			return err
		}
	}
	return nil
}
