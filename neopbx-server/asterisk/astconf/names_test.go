package astconf

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

// nameWorld is a DNS a test changes: answers by question, "" for no answer.
type nameWorld struct {
	t       *testing.T
	names   Names
	records map[string]string
	now     time.Time
}

func (w *nameWorld) lookup(ctx context.Context, name string) ([]netip.Addr, error) {
	kind, _ := ctx.Value(lookupKind{}).(string)
	if kind == hostItself {
		kind = ""
	}
	v, ok := w.records[kind+name]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
	if v == "" {
		return nil, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
	}
	var out []netip.Addr
	for _, a := range strings.Fields(v) {
		out = append(out, netip.MustParseAddr(a))
	}
	return out, nil
}

func (w *nameWorld) look(apply bool, names ...string) Changed {
	return w.names.Look(w.t.Context(), w.lookup, Look{Names: names, Apply: apply, Now: w.now, System: System{HTTP: HTTPServer{Address: "192.0.2.80"}}})
}

func (w *nameWorld) hosts(name string) string {
	r := w.names.Records([]Trunk{{Host: name}})[name]
	return fmt.Sprint(r.Host, r.Servers[srvOf(TransportUDP)])
}

func (w *nameWorld) sources(name string) string {
	return fmt.Sprint(w.names.Records([]Trunk{{Host: name}})[name].Sources)
}

func newNameWorld(t *testing.T, records map[string]string) *nameWorld {
	return &nameWorld{t: t, records: records, now: time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)}
}

const sipName = "sip.example.net"

// What a name gave stays while its name server is silent, says there is no
// such name, or leads to this server between two applies. Nothing is dropped
// for the time that takes, and a new answer is taken at once.
func TestANameKeepsItsLastAnswer(t *testing.T) {
	w := newNameWorld(t, map[string]string{sipName: "203.0.113.5"})
	if c := w.look(true, sipName); !c.Targets || !c.Sources {
		t.Fatalf("the first answer changed %+v", c)
	}
	for _, tc := range []struct{ title, answer string }{{"no answer", ""}, {"no such name", "none"}, {"this server", "127.0.0.1"}, {"Asterisk's HTTP server", "192.0.2.80"}} {
		if w.records[sipName] = tc.answer; tc.answer == "none" {
			delete(w.records, sipName)
		}
		for range 3 {
			w.now = w.now.Add(20 * time.Hour)
			if c := w.look(false, sipName); c != (Changed{}) || w.hosts(sipName) != "[203.0.113.5] []" || w.sources(sipName) != "[203.0.113.5]" {
				t.Errorf("%s: changed %+v, requests to %s, calls from %s", tc.title, c, w.hosts(sipName), w.sources(sipName))
			}
		}
	}
	// An apply sees where the name leads now, and back
	if w.look(true, sipName); w.hosts(sipName) != "[192.0.2.80] []" || w.sources(sipName) != "[203.0.113.5]" {
		t.Errorf("an apply sees %s, calls from %s", w.hosts(sipName), w.sources(sipName))
	}
	w.records[sipName] = "203.0.113.5"
	if c := w.look(false, sipName); !c.Targets || c.Sources || w.hosts(sipName) != "[203.0.113.5] []" {
		t.Errorf("the name is right again: changed %+v, requests to %s", c, w.hosts(sipName))
	}
	w.records[sipName] = "203.0.113.6"
	if c := w.look(false, sipName); !c.Targets || !c.Sources || w.hosts(sipName) != "[203.0.113.6] []" {
		t.Errorf("a new address: changed %+v, requests to %s", c, w.hosts(sipName))
	}
}

// A provider that names a part of its servers at a time changes nothing once
// all were seen, and calls come from all of them. An address it gives no more
// gets no requests after a while, and is no source of calls after a day.
func TestAProviderThatRotatesItsAddressesChangesNothing(t *testing.T) {
	w := newNameWorld(t, map[string]string{sipName: "203.0.113.1 203.0.113.2"})
	w.look(true, sipName)
	parts := []string{"203.0.113.3 203.0.113.4", "203.0.113.2 203.0.113.1", "203.0.113.4 203.0.113.3"}
	changes := 0
	for i := range 60 {
		w.now = w.now.Add(time.Minute)
		w.records[sipName] = parts[i%len(parts)]
		if c := w.look(false, sipName); c != (Changed{}) {
			changes++
		}
	}
	if changes != 1 || w.sources(sipName) != "[203.0.113.1 203.0.113.2 203.0.113.3 203.0.113.4]" {
		t.Errorf("an hour of rotation made %d changes, want the one of the new addresses; calls come from %s", changes, w.sources(sipName))
	}

	// It moves to one of them for good
	w.records[sipName] = "203.0.113.1"
	var after time.Duration
	for w.hosts(sipName) != "[203.0.113.1] []" && after < time.Hour {
		w.now, after = w.now.Add(time.Minute), after+time.Minute
		if c := w.look(false, sipName); c.Sources {
			t.Fatal("the sources changed")
		}
	}
	if after > targetStale+time.Minute {
		t.Errorf("requests follow the name after %s", after)
	}
	for range 24 * 60 {
		w.now = w.now.Add(time.Minute)
		w.look(false, sipName)
	}
	if got := w.sources(sipName); got != "[203.0.113.1]" {
		t.Errorf("a day later calls still come from %s", got)
	}
}

// A name that gives another address each time does not grow without end.
func TestTheAddressesOfANameAreBounded(t *testing.T) {
	w := newNameWorld(t, map[string]string{})
	for i := range 3 * maxNameAddresses {
		w.now = w.now.Add(time.Minute)
		w.records[sipName] = fmt.Sprintf("203.0.%d.%d", i/200, 1+i%200)
		w.look(false, sipName)
	}
	last := w.records[sipName]
	r := w.names.Records([]Trunk{{Host: sipName}})[sipName]
	if len(r.Sources) != maxNameAddresses || !slices.Contains(r.Sources, netip.MustParseAddr(last)) || fmt.Sprint(r.Host) != "["+last+"]" {
		t.Errorf("%d sources, requests to %v, want %d with the last one %s", len(r.Sources), r.Host, maxNameAddresses, last)
	}
}

// SRV records keep their order, weights and ports, a server without an answer
// or a router that never answers for SRV records hides nothing that is known,
// and records that are gone are gone.
func TestTheServersOfANameAreKept(t *testing.T) {
	var got []Target
	lookup := LookupBy(zone{
		addrs: map[string][]string{"a.example": {"203.0.113.1", "203.0.113.2", "2001:db8::1"}},
		srv:   map[string][]string{"_sip._udp.sip.example": {"a.example"}},
	}.resolver(t))
	ctx := context.WithValue(ofServers(t.Context(), TransportUDP), targetSink{}, &got)
	if _, err := lookup(ctx, "sip.example"); err != nil || len(got) != 3 || got[0].Port != 5060 {
		t.Fatalf("the servers are %v (%v)", got, err)
	}
	var shares []uint16
	for _, tg := range srvTargets(&net.SRV{Priority: 10, Weight: 60, Port: 5070}, []netip.Addr{netip.MustParseAddr("203.0.113.1"), netip.MustParseAddr("203.0.113.2"), netip.MustParseAddr("2001:db8::1")}) {
		shares = append(shares, tg.Weight)
	}
	if fmt.Sprint(shares) != "[30 30 60]" {
		t.Errorf("a weight of 60 is shared out as %v, want half for each IPv4 address and all for the IPv6 one", shares)
	}

	udp := srvOf(TransportUDP) + sipName
	w := newNameWorld(t, map[string]string{udp: "203.0.113.10", sipName: "198.51.100.1"})
	w.look(true, sipName)
	srv := "[198.51.100.1] [{0 0 5060 203.0.113.10}]"
	if w.hosts(sipName) != srv || w.sources(sipName) != "[203.0.113.10]" {
		t.Fatalf("requests to %s, calls from %s", w.hosts(sipName), w.sources(sipName))
	}
	w.records[udp] = ""
	if c := w.look(true, sipName); c != (Changed{}) || w.hosts(sipName) != srv {
		t.Errorf("no answer for the SRV records changed %+v: %s", c, w.hosts(sipName))
	}
	delete(w.records, udp)
	if c := w.look(false, sipName); !c.Targets || w.hosts(sipName) != "[198.51.100.1] []" {
		t.Errorf("without SRV records requests go to %s, changed %+v", w.hosts(sipName), c)
	}

	quiet := newNameWorld(t, map[string]string{udp: "", sipName: "198.51.100.1"})
	quiet.look(true, sipName)
	addrs, err := Trunk{Host: sipName, Transport: TransportUDP}.nextHopAddresses(t.Context(), quiet.names.Lookup(nil))
	if err != nil || fmt.Sprint(addrs) != "[198.51.100.1]" {
		t.Errorf("a router silent about SRV records: requests go to %v (%v)", addrs, err)
	}
}

// What is written is what the server knows after a restart, and a file that
// is not whole counts for nothing.
func TestTheWrittenNamesAreReadBack(t *testing.T) {
	names := map[string]NameRecords{
		"sip.example.net": {
			Host: []netip.Addr{netip.MustParseAddr("198.51.100.1"), netip.MustParseAddr("2001:db8::5")},
			Servers: map[string][]Target{"_sips._tcp.": {
				{Priority: 10, Weight: 5, Port: 5061, Addr: netip.MustParseAddr("203.0.113.1")},
				{Priority: 20, Port: 5063, Addr: netip.MustParseAddr("2001:db8::1")}}},
			Sources: []netip.Addr{netip.MustParseAddr("203.0.113.1")},
		},
		"quiet.example.net": {Servers: map[string][]Target{}},
	}
	conf, err := renderNames(Config{Names: names}).bytes()
	if err != nil {
		t.Fatal(err)
	}
	trunks := []Trunk{{Host: "SIP.example.net."}, {Host: "quiet.example.net"}}
	var back Names
	back.Restore(conf)
	if got := back.Records(trunks); fmt.Sprint(got) != fmt.Sprint(names) {
		t.Errorf("read back:\n%v\nwant\n%v", got, names)
	}
	var half Names
	half.Restore(conf[:len(conf)-len("complete = yes\n")])
	if got := half.Records(trunks)["sip.example.net"]; len(got.Host) > 0 {
		t.Errorf("half a file was taken: %v", got)
	}
}

// Calls of a line come from the addresses its names gave, and Asterisk gets
// no name to look up; a name nothing is known about gives none.
func TestALinesCallsComeFromTheAddressesOfItsNames(t *testing.T) {
	addr := netip.MustParseAddr
	names := map[string]NameRecords{
		"sip.example.net":   {Sources: []netip.Addr{addr("203.0.113.9"), addr("203.0.113.10")}},
		"proxy.example.net": {Sources: []netip.Addr{addr("203.0.113.8")}},
		"quiet.example.net": {},
	}
	for _, tc := range []struct {
		title string
		trunk Trunk
		want  string
	}{
		{"host, proxy and networks", Trunk{Host: "Sip.example.net", OutboundProxy: "proxy.example.net", Match: []string{"198.51.100.7/28", "203.0.113.10"}},
			"[[203.0.113.9 203.0.113.10 198.51.100.0/28 203.0.113.8]]"},
		{"a proxy that is no source", Trunk{Host: "sip.example.net", OutboundProxy: "proxy.example.net", NoSource: []string{"proxy.example.net"}},
			"[[203.0.113.9 203.0.113.10]]"},
		{"nothing known", Trunk{Host: "quiet.example.net"}, "[]"},
		{"nothing known of the host", Trunk{Host: "quiet.example.net", Match: []string{"198.51.100.7"}}, "[[198.51.100.7]]"},
		{"a name nobody looked up", Trunk{Host: "other.example.net", Match: []string{"198.51.100.7"}}, "[[other.example.net] [198.51.100.7]]"},
	} {
		if got := fmt.Sprint(trunkSources(Config{Names: names}, tc.trunk)); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.title, got, tc.want)
		}
	}
}

// The failsafe does not dial its outside number over a line without an
// address to name to its provider; its devices ring, and emergency calls
// keep the line (#2997).
func TestTheFailsafeLeavesOutANumberOverALineWithoutAnAddress(t *testing.T) {
	cfg := Config{Emergency: Emergency{Route: []EmergencyHop{{TrunkID: "7"}}},
		InboundFallback: InboundFallback{DeviceIDs: []string{"d1"}, Number: "+493023125500", TrunkID: "7"}}
	if got := WithoutFallbackOver(cfg, []string{"8"}).InboundFallback; got.Number == "" || got.TrunkID != "7" {
		t.Errorf("the number is gone although its line has an address: %+v", got)
	}
	got := WithoutFallbackOver(cfg, []string{"7"})
	if fb := got.InboundFallback; fb.Number != "" || fb.TrunkID != "" || len(fb.DeviceIDs) != 1 {
		t.Errorf("the fallback is %+v, want its device alone", fb)
	}
	if len(got.Emergency.Route) != 1 {
		t.Error("the emergency route lost the line")
	}
	if none := WithoutFallbackOver(Config{}, nil); none.InboundFallback.Number != "" {
		t.Error("a server without a fallback has one")
	}
}
