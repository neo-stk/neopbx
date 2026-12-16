package astconf

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
)

// A trunk's host or match name that resolves to an address Validate
// refuses as a literal is refused too (#112): a loopback name would make
// the web callers' requests the trunk's. Names that resolve elsewhere, or
// not at all, pass, and literals are not looked up.
func TestCheckTrunkNamesRefusesNamesThatLeadToTheServer(t *testing.T) {
	answers := map[string][]string{
		"loop.example.net":    {"203.0.113.5", "127.0.0.1"},
		"mapped.example.net":  {"::ffff:127.0.0.2"},
		"v6.example.net":      {"::1"},
		"http.example.net":    {"192.0.2.80"},
		"carrier.example.net": {"203.0.113.20"},
	}
	var asked []string
	lookup := func(_ context.Context, name string) ([]netip.Addr, error) {
		asked = append(asked, name)
		got, ok := answers[name]
		if !ok {
			return nil, errors.New("no such host")
		}
		var out []netip.Addr
		for _, a := range got {
			out = append(out, netip.MustParseAddr(a))
		}
		return out, nil
	}
	check := func(http string, trunks ...Trunk) error {
		cfg := Defaults()
		cfg.System.HTTP.Address = http
		cfg.Trunks = trunks
		return CheckTrunkNames(context.Background(), cfg, lookup)
	}
	for _, c := range []struct {
		host, match, field, says string
	}{
		{host: "loop.example.net", field: "trunks[0].host", says: "loopback"},
		{match: "mapped.example.net", field: "trunks[0].match[0]", says: "127.0.0.2"},
		{host: "v6.example.net", field: "trunks[0].host", says: "loopback"},
		{host: "http.example.net", field: "trunks[0].host", says: "HTTP server"},
		{host: "carrier.example.net", match: "nowhere.example.net"},
	} {
		tr := Trunk{ID: "1", Mode: TrunkAddress, Host: c.host}
		if c.match != "" {
			tr.Match = []string{c.match}
		}
		err := check("192.0.2.80", tr)
		if c.field == "" {
			if err != nil {
				t.Errorf("%s %s: %v", c.host, c.match, err)
			}
			continue
		}
		var ve ValidationError
		if !errors.As(err, &ve) || len(ve) != 1 || ve[0].Field != c.field || !strings.Contains(ve[0].Problem, c.says) {
			t.Errorf("%s %s: %v", c.host, c.match, err)
		}
	}

	// A peer trunk has no host of its own; literals need no lookup.
	asked = nil
	if err := check("", Trunk{ID: "1", Mode: TrunkPeer, Host: "loop.example.net"},
		Trunk{ID: "2", Mode: TrunkAddress, Host: "127.0.0.1", Match: []string{"203.0.113.0/24"}}); err != nil || len(asked) != 0 {
		t.Errorf("peer and literals: %v, looked up %v", err, asked)
	}
	// Without a resolver nothing is checked.
	if err := CheckTrunkNames(context.Background(), Config{Trunks: []Trunk{{ID: "1", Host: "loop.example.net"}}}, nil); err != nil {
		t.Errorf("without a resolver: %v", err)
	}
}
