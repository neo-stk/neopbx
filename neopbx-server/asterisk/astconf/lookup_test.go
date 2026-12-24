package astconf

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// zone answers DNS queries for a test: addresses by name and SRV targets by
// SRV name. A name in silent gets no answer.
type zone struct {
	addrs  map[string][]string
	srv    map[string][]string
	silent map[string]bool
}

// resolver serves the zone on a loopback port.
func (z zone) resolver(t *testing.T) *net.Resolver {
	t.Helper()
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(buf[:n]) != nil || len(m.Questions) != 1 {
				continue
			}
			q := m.Questions[0]
			name := q.Name.String()[:len(q.Name.String())-1]
			if z.silent[name] {
				continue
			}
			known := z.addrs[name] != nil || z.srv[name] != nil
			m.Header = dnsmessage.Header{ID: m.ID, Response: true, Authoritative: true, RecursionAvailable: true}
			if !known {
				m.RCode = dnsmessage.RCodeNameError
			}
			m.Additionals = nil
			head := dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, TTL: 5}
			for _, a := range z.addrs[name] {
				ip := netip.MustParseAddr(a)
				switch {
				case q.Type == dnsmessage.TypeA && ip.Is4():
					m.Answers = append(m.Answers, dnsmessage.Resource{Header: head, Body: &dnsmessage.AResource{A: ip.As4()}})
				case q.Type == dnsmessage.TypeAAAA && ip.Is6():
					m.Answers = append(m.Answers, dnsmessage.Resource{Header: head, Body: &dnsmessage.AAAAResource{AAAA: ip.As16()}})
				}
			}
			for _, target := range z.srv[name] {
				if q.Type == dnsmessage.TypeSRV {
					m.Answers = append(m.Answers, dnsmessage.Resource{Header: head, Body: &dnsmessage.SRVResource{Port: 5060, Target: dnsmessage.MustNewName(target + ".")}})
				}
			}
			if out, err := m.Pack(); err == nil {
				_, _ = c.WriteTo(out, from)
			}
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp4", c.LocalAddr().String())
	}}
}

// The addresses of a name are the ones Asterisk goes by: SRV records before
// the host itself (#2981), so the check of a line's names sees them too.
func TestANameLeadsWhereAsteriskGoes(t *testing.T) {
	lookup := LookupBy(zone{
		addrs: map[string][]string{"plain.example": {"198.51.100.1", "2001:db8::1"}, "web.example": {"2001:db8::2"}, "sip1.example": {"198.51.100.3"},
			"loop.example": {"198.51.100.4"}, "inside.example": {"127.0.0.1"}, "quiet.example": {"198.51.100.5"}},
		srv: map[string][]string{"_sip._udp.web.example": {"sip1.example"}, "_sips._tcp.domain.example": {"sip1.example"},
			"_sip._tcp.loop.example": {"inside.example"}},
		silent: map[string]bool{"_sip._udp.quiet.example": true, "gone.example": true},
	}.resolver(t))
	ctx := context.Background()
	for _, tc := range []struct {
		title string
		ctx   context.Context
		name  string
		want  string
	}{
		{"no SRV records", ctx, "plain.example", "[198.51.100.1 2001:db8::1]"},
		{"SRV records win", ctx, "web.example", "[198.51.100.3]"},
		{"a domain with SRV records only", ctx, "domain.example", "[198.51.100.3]"},
		{"SRV records to this server", ctx, "loop.example", "[127.0.0.1]"},
		{"the host itself", ofHost(ctx), "web.example", "[2001:db8::2]"},
		{"the servers for UDP", ofServers(ctx, TransportUDP), "web.example", "[198.51.100.3]"},
		{"the servers for TCP", ofServers(ctx, TransportTCP), "web.example", "not found"},
		{"no answer for SRV records", ctx, "quiet.example", "[198.51.100.5]"},
		{"no such name", ctx, "none.example", "not found"},
		{"no answer", ctx, "gone.example", "no answer"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(tc.ctx, 2*time.Second)
			defer cancel()
			addrs, err := lookup(ctx, tc.name)
			slices.SortFunc(addrs, netip.Addr.Compare)
			got := fmt.Sprint(addrs)
			var dns *net.DNSError
			switch {
			case notFound(err):
				got = "not found"
			case errors.As(err, &dns) || err != nil:
				got = "no answer"
			}
			if got != tc.want {
				t.Errorf("%s leads to %s (%v), want %s", tc.name, got, err, tc.want)
			}
		})
	}
}

// The check of a line's names finds an address of this server wherever
// Asterisk may take one from: at any server of the SRV records, also when
// another of them gives no answer, and at the name itself, where a line with a
// port sends to.
func TestTheCheckOfALinesNamesSeesEveryAddressAsteriskGoesBy(t *testing.T) {
	lookup := LookupBy(zone{
		addrs: map[string][]string{"good.example": {"198.51.100.1"}, "sip1.example": {"198.51.100.3"}, "inside.example": {"127.0.0.1"},
			"mapped.example": {"::1"}, "half.example": {"198.51.100.4"}, "self.example": {"127.0.0.1"}, "six.example": {"198.51.100.5"},
			"other.example": {"127.0.0.1"}, "unsaid.example": {"127.0.0.1"}},
		srv: map[string][]string{"_sip._udp.good.example": {"sip1.example"}, "_sip._udp.half.example": {"inside.example", "gone.example"},
			"_sip._udp.self.example": {"sip1.example"}, "_sips._tcp.six.example": {"sip1.example", "mapped.example"},
			"_sip._tcp.other.example": {"sip1.example"}, "_sip._tcp.unsaid.example": {"sip1.example"}},
		silent: map[string]bool{"gone.example": true, "_sip._udp.unsaid.example": true},
	}.resolver(t))
	for _, tc := range []struct {
		title, host string
		port        int
		want        string
	}{
		{"servers outside", "good.example", 0, ""},
		{"servers outside, with a port", "good.example", 5060, ""},
		{"one server here, one without an answer", "half.example", 0, "127.0.0.1"},
		{"the second server here, over IPv6", "six.example", 0, "::1"},
		{"the name itself here, with a port", "self.example", 5060, "127.0.0.1"},
		{"the name itself here, servers for another transport only", "other.example", 0, "127.0.0.1"},
		{"the same, no answer for the line's transport", "unsaid.example", 0, "127.0.0.1"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			t.Parallel()
			got := ""
			for _, p := range TrunkNameProblems(context.Background(), Config{Trunks: []Trunk{{ID: "7", Mode: TrunkAddress, Host: tc.host, Port: tc.port}}}, Remember(lookup)) {
				got += p.Address.String()
			}
			if got != tc.want {
				t.Errorf("%s leads to %q here, want %q", tc.host, got, tc.want)
			}
		})
	}
}
