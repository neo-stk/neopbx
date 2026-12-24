package astconf

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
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
	// Names are looked up side by side, so the list has a lock.
	var mu sync.Mutex
	var asked []string
	lookup := func(_ context.Context, name string) ([]netip.Addr, error) {
		mu.Lock()
		asked = append(asked, name)
		mu.Unlock()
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
		{host: "127.1", field: "trunks[0].host", says: "loopback"},
		{host: "0x7f.0.0.1", field: "trunks[0].host", says: "loopback"},
		{host: "2130706433", field: "trunks[0].host", says: "loopback"},
		{host: "0300.0.592", field: "trunks[0].host", says: "HTTP server"},
		{host: "10.1", match: "4.example.net"},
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

// A configuration without a left-out trunk still passes Validate and
// renders: no emergency hop, inbound fallback number or failsafe block
// names the trunk any more, and the original is not changed (#112).
func TestWithoutTrunksLeavesAConfigThatRenders(t *testing.T) {
	cfg := sampleConfig()
	cfg.InboundFallback.Blocks.TrunksWithoutPlus = []string{"t1"}
	before := len(cfg.Trunks)
	out := WithoutTrunks(cfg, map[string]bool{"t1": true})
	if _, err := Render(out); err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, tr := range out.Trunks {
		if tr.ID == "t1" {
			t.Error("t1 is still a trunk")
		}
	}
	routes := [][]EmergencyHop{out.Emergency.Route}
	for _, d := range out.Devices {
		routes = append(routes, d.EmergencyRoute)
	}
	for _, r := range routes {
		for _, h := range r {
			if h.TrunkID == "t1" {
				t.Errorf("an emergency route still names t1: %v", r)
			}
		}
	}
	if out.InboundFallback.TrunkID != "" || out.InboundFallback.Number != "" || len(out.InboundFallback.Blocks.TrunksWithoutPlus) != 0 {
		t.Errorf("inbound fallback %+v", out.InboundFallback)
	}
	if len(cfg.Trunks) != before || cfg.Emergency.Route[0].TrunkID != "t1" || cfg.Devices[0].EmergencyRoute[0].TrunkID != "t1" {
		t.Error("the original changed")
	}
}

// A name that answers is found behind more names without an answer than are
// looked up at a time (#2810).
func TestAnyAnswersReachesANameBehindManyDeadOnes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		names := []string{}
		for i := range 2 * namesAtOnce {
			names = append(names, fmt.Sprintf("a%03d.example.net", i))
		}
		lookup := func(ctx context.Context, name string) ([]netip.Addr, error) {
			if name == "z.example.net" && ctx.Err() == nil {
				return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
			}
			<-ctx.Done()
			return nil, ctx.Err()
		}
		if AnyAnswers(t.Context(), names, lookup) {
			t.Error("names without an answer answer")
		}
		if !AnyAnswers(t.Context(), append(names, "z.example.net"), lookup) {
			t.Error("the name that answers was not reached")
		}
	})
}

// Asterisk reads these hosts as addresses before it asks for a name.
func TestAShortAddressIsReadAsAsteriskReadsIt(t *testing.T) {
	for host, want := range map[string]string{
		"10.1": "10.0.0.1", "192.0.592": "192.0.2.80", "0xC0.0.0x250": "192.0.2.80", "0177.1": "127.0.0.1",
		"3221226064": "192.0.2.80", "192.0.2.80": "192.0.2.80", "0": "0.0.0.0", "255.255.255.255": "255.255.255.255",
		"256.1": "", "1.2.3.256": "", "1.2.3.4.5": "", "4294967296": "", "08.1": "", "0x.1": "", "1_0.1": "", "10.": "",
		"sip.example.net": "", "3.example.net": "", "cafe": "", "": "",
	} {
		got, ok := shortAddress(host)
		if ok != (want != "") || ok && got.String() != want {
			t.Errorf("%q is %v (%v), want %q", host, got, ok, want)
		}
	}
}
