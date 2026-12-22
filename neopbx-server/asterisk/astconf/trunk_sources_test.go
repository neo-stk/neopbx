package astconf

import (
	"context"
	"net"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

// A line behind an outbound proxy takes calls from the proxy's address too
// (#2656), and every host name is an identify object of its own: Asterisk
// drops a whole object when one name in it has no DNS records.
func TestWhereATrunksCallsComeFrom(t *testing.T) {
	noRecords := &net.DNSError{Err: "no such host", IsNotFound: true}
	silent := &net.DNSError{Err: "server misbehaving", IsTemporary: true}
	addr := func(a string) []netip.Addr { return []netip.Addr{netip.MustParseAddr(a)} }
	lookup := func(_ context.Context, name string) ([]netip.Addr, error) {
		switch name {
		case "sip.example.net":
			return addr("203.0.113.20"), nil
		case "proxy.example.net":
			return addr("203.0.113.30"), nil
		case "local-proxy.example.net":
			return addr("127.0.0.1"), nil
		case "domain.example.net":
			return nil, noRecords
		}
		return nil, silent
	}
	for _, c := range []struct {
		name  string
		trunk Trunk
		want  [][]string
	}{
		{"no proxy", Trunk{Host: "sip.example.net", Match: []string{"203.0.113.128/25", "203.0.113.9"}},
			[][]string{{"sip.example.net"}, {"203.0.113.128/25", "203.0.113.9"}}},
		{"no proxy, a host without records: its log line says why the line is dead", Trunk{Host: "domain.example.net"},
			[][]string{{"domain.example.net"}}},
		{"a proxy by name", Trunk{Host: "sip.example.net", OutboundProxy: "proxy.example.net"},
			[][]string{{"sip.example.net"}, {"proxy.example.net"}}},
		{"a proxy by address", Trunk{Host: "203.0.113.20", OutboundProxy: "203.0.113.30"},
			[][]string{{"203.0.113.20", "203.0.113.30"}}},
		{"a registrar that is only a SIP domain", Trunk{Host: "domain.example.net", OutboundProxy: "proxy.example.net", Match: []string{"203.0.113.9"}},
			[][]string{{"203.0.113.9"}, {"proxy.example.net"}}},
		{"a registrar the resolver gave no answer for", Trunk{Host: "timeout.example.net", OutboundProxy: "203.0.113.30"},
			[][]string{{"timeout.example.net"}, {"203.0.113.30"}}},
		{"a second server behind its own proxy", Trunk{Host: "203.0.113.20", Second: &TrunkServer{Host: "domain.example.net", OutboundProxy: "203.0.113.31"}},
			[][]string{{"203.0.113.20", "203.0.113.31"}}},
		// Every request of the web callers comes from the loopback address
		{"a proxy on this server", Trunk{Host: "sip.example.net", OutboundProxy: "127.0.0.1"}, [][]string{{"sip.example.net"}}},
		{"a proxy whose name leads to this server", Trunk{Host: "sip.example.net", OutboundProxy: "local-proxy.example.net"},
			[][]string{{"sip.example.net"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tr := c.trunk
			tr.ID, tr.Mode, tr.Transport, tr.Codecs = "9", TrunkAddress, TransportUDP, []string{"alaw"}
			cfg := WithTrunkSources(context.Background(), Config{Trunks: []Trunk{tr}}, lookup)
			files := renderSample(t, func(c *Config) { c.Trunks = append(c.Trunks, cfg.Trunks[0]) })
			var got [][]string
			for _, name := range []string{"trk-9", "trk-9-match2", "trk-9-match3"} {
				if !strings.Contains(string(files[FilePJSIPTrunks]), "["+name+"]") {
					continue
				}
				for _, s := range sectionsNamed(t, files[FilePJSIPTrunks], name) {
					if s["type"][0] == "identify" {
						if !reflect.DeepEqual(s["endpoint"], []string{"trk-9"}) {
							t.Errorf("%s points at %v", name, s["endpoint"])
						}
						got = append(got, s["match"])
					}
				}
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("matches %v, want %v", got, c.want)
			}
		})
	}
}
