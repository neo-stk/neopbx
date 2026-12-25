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
	return w.names.Look(w.t.Context(), w.lookup, Look{Names: names, Apply: apply, Now: w.now, System: w.system()})
}

func (w *nameWorld) system() System { return System{HTTP: HTTPServer{Address: "192.0.2.80"}} }

func (w *nameWorld) hosts(name string) string {
	r := w.names.Records(w.system(), []Trunk{{Host: name}})[name]
	return fmt.Sprint(r.Host, r.Servers[srvOf(TransportUDP)])
}

func (w *nameWorld) sources(name string) string {
	return fmt.Sprint(w.names.Records(w.system(), []Trunk{{Host: name}})[name].Sources)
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
	w.look(true, sipName)
	if to, _ := w.names.Lookup(nil)(ofHost(t.Context()), sipName); fmt.Sprint(to) != "[192.0.2.80]" || w.hosts(sipName) != "[] []" || w.sources(sipName) != "[203.0.113.5]" {
		t.Errorf("an apply sees %s and writes %s, calls from %s", to, w.hosts(sipName), w.sources(sipName))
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
	r := w.names.Records(w.system(), []Trunk{{Host: sipName}})[sipName]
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
			Known: true,
			Host:  []netip.Addr{netip.MustParseAddr("198.51.100.1"), netip.MustParseAddr("2001:db8::5")},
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
	trunks := []Trunk{{Host: "SIP.example.net."}, {Host: "sip.example.net", IPVersion: IPv6}, {Host: "quiet.example.net"}}
	var back Names
	back.Restore(conf)
	if got := back.Records(System{}, trunks); fmt.Sprint(got) != fmt.Sprint(names) {
		t.Errorf("read back:\n%v\nwant\n%v", got, names)
	}
	var half Names
	half.Restore(conf[:len(conf)-len("complete = yes\n")])
	if got := half.Records(System{}, trunks)["sip.example.net"]; len(got.Host) > 0 {
		t.Errorf("half a file was taken: %v", got)
	}
}

// asteriskFinds are the addresses Asterisk finds in the written file for a
// trunk's requests, by the questions it asks: the SRV records of the trunk's
// transport unless it has a port, and the host itself without any.
func asteriskFinds(names map[string]NameRecords, at Trunk) []netip.Addr {
	r := names[nameKey(at.nextHop())]
	if to := r.Servers[srvOf(at.Transport)]; at.nextPort() == 0 && len(to) > 0 {
		return targetAddrs(to)
	}
	return r.Host
}

// A line's requests go only to addresses the server checked, whichever of the
// name's records they go by: a line that would send to another one is
// refused, and the file has none for a line that stays (#3011).
func TestALinesRequestsGoOnlyToCheckedAddresses(t *testing.T) {
	const udp, tcp, tls = "_sip._udp.", "_sip._tcp.", "_sips._tcp."
	const good, other, here, http = "203.0.113.5", "203.0.113.6", "127.0.0.1", "192.0.2.80"
	for _, tc := range []struct {
		title   string
		trunk   Trunk
		records map[string]string
		refused bool
		// found is what Asterisk finds for a line that stays
		found string
	}{
		{"SRV records for another transport only", Trunk{}, map[string]string{tcp: good, "": other}, false, other},
		{"SRV records for another transport only, the host here", Trunk{}, map[string]string{tcp: good, "": here}, true, ""},
		{"the same, the host Asterisk's HTTP server", Trunk{}, map[string]string{tcp: good, "": http}, true, ""},
		{"the same over TCP", Trunk{Transport: TransportTCP}, map[string]string{udp: good, tls: good, "": here}, true, ""},
		{"the same over TLS", Trunk{Transport: TransportTLS}, map[string]string{udp: good, "": here}, true, ""},
		{"the same at the second server", Trunk{Host: "192.0.2.9", Second: &TrunkServer{Host: sipName}}, map[string]string{tcp: good, "": here}, true, ""},
		{"no SRV records, the host here", Trunk{}, map[string]string{"": here}, true, ""},
		{"no answer for the SRV records, the host here", Trunk{}, map[string]string{udp: "", tcp: good, "": here}, true, ""},
		{"no answer for the SRV records", Trunk{}, map[string]string{udp: "", "": good}, false, good},
		{"a port, the host here", Trunk{Port: 5070}, map[string]string{udp: good, "": here}, true, ""},
		{"a port", Trunk{Port: 5070}, map[string]string{udp: good, "": other}, false, other},
		{"SRV records here", Trunk{}, map[string]string{udp: good + " " + here, "": good}, true, ""},
		{"SRV records, and a host here nothing goes to", Trunk{}, map[string]string{udp: good, "": here}, false, good},
		{"a proxy on this server", Trunk{Host: "192.0.2.9", OutboundProxy: sipName, OutboundProxyPort: 5080}, map[string]string{"": here}, false, here},
	} {
		t.Run(tc.title, func(t *testing.T) {
			records := map[string]string{}
			for kind, v := range tc.records {
				records[kind+sipName] = v
			}
			w := newNameWorld(t, records)
			w.look(true, sipName)
			tr := tc.trunk
			if tr.ID = "7"; tr.Host == "" {
				tr.Host = sipName
			}
			known := w.names.Lookup(nil)
			problems := TrunkNameProblems(t.Context(), Config{System: w.system(), Trunks: []Trunk{tr}}, known)
			if len(problems) > 0 != tc.refused {
				t.Errorf("refused for %+v, want refused %v", problems, tc.refused)
			}
			// What is written has no other address, also for a line that
			// should have been refused
			conf, err := renderNames(Config{Names: w.names.Records(w.system(), []Trunk{tr})}).bytes()
			if err != nil {
				t.Fatal(err)
			}
			written := writtenNames(conf)
			if tr.OutboundProxy == "" && (strings.Contains(string(conf), " "+here) || strings.Contains(string(conf), " "+http)) {
				t.Errorf("Asterisk is told an address the check refuses:\n%s", conf)
			}
			if tc.refused {
				return
			}
			found := asteriskFinds(written, tr)
			if goes, err := tr.nextHopAddresses(t.Context(), known); err != nil || !slices.Equal(goes, found) || fmt.Sprint(found) != "["+tc.found+"]" {
				t.Errorf("Asterisk finds %v, and the server goes by %v (%v), want %s", found, goes, err, tc.found)
			}
		})
	}
}

// Asterisk is told the addresses of the IP version a line runs over, in all
// its records and with every server of that version (#3008). Lines of both
// versions at one name have both.
func TestANameHasTheAddressesOfItsLinesIPVersion(t *testing.T) {
	w := newNameWorld(t, map[string]string{sipName: "203.0.113.5 203.0.113.6 2001:db8::5",
		srvOf(TransportUDP) + sipName: "203.0.113.7 2001:db8::7 203.0.113.8 2001:db8::8"})
	w.look(true, sipName)
	four, six := Trunk{Host: sipName}, Trunk{Host: sipName, NameOverIPv6: true}
	only4, only6 := "[203.0.113.5 203.0.113.6] [203.0.113.7 203.0.113.8]", "[2001:db8::5] [2001:db8::7 2001:db8::8]"
	for _, tc := range []struct {
		title  string
		trunks []Trunk
		want   string
	}{
		{"IPv4", []Trunk{four}, only4},
		{"the server chose IPv6", []Trunk{six}, only6},
		{"set to IPv6", []Trunk{{Host: sipName, IPVersion: IPv6}}, only6},
		{"set to IPv4", []Trunk{{Host: sipName, IPVersion: IPv4, NameOverIPv6: true}}, only4},
		{"a second server over IPv6", []Trunk{{Host: "192.0.2.9", Second: &TrunkServer{Host: sipName, NameOverIPv6: true}}}, only6},
		{"a proxy over IPv6", []Trunk{{Host: "192.0.2.9", OutboundProxy: sipName, NameOverIPv6: true}}, only6},
		{"lines of both", []Trunk{four, six}, "[203.0.113.5 203.0.113.6 2001:db8::5] [203.0.113.7 203.0.113.8 2001:db8::7 2001:db8::8]"},
	} {
		r := w.names.Records(w.system(), tc.trunks)[sipName]
		if got := fmt.Sprint(r.Host, targetAddrs(r.Servers[srvOf(TransportUDP)])); got != tc.want || !r.Known {
			t.Errorf("%s: %s (known %v), want %s", tc.title, got, r.Known, tc.want)
		}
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

// The module refuses a file over its limit as a whole, so the names with the
// most addresses get fewer, and the lines at them are named (#3031).
func TestTheNamesFileHasNoMoreLinesThanTheModuleTakes(t *testing.T) {
	many := make([]netip.Addr, maxNamesLines-2)
	for i := range many {
		many[i] = netip.AddrFrom4([4]byte{198, 18, byte(i >> 8), byte(i)})
	}
	written := func(names map[string]NameRecords) (map[string]NameRecords, string) {
		t.Helper()
		cfg := Config{Names: names, Trunks: []Trunk{{ID: "1", Host: "SIP.example.net"}, {ID: "2", Host: "small.example.net"}}}
		b, err := renderNames(cfg).bytes()
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(b), " = "); n > maxNamesLines {
			t.Errorf("%d lines", n)
		}
		return writtenNames(b), fmt.Sprint(LinesCut(cfg))
	}
	if got, cut := written(map[string]NameRecords{"sip.example.net": {Host: many}}); len(got["sip.example.net"].Host) != len(many) || cut != "[]" {
		t.Errorf("as many lines as the module takes: %d of %d addresses, cut %s", len(got["sip.example.net"].Host), len(many), cut)
	}
	few := many[:3]
	got, cut := written(map[string]NameRecords{"sip.example.net": {Host: many}, "small.example.net": {Host: few, Sources: few}})
	if big := got["sip.example.net"].Host; len(big) != len(many)-1-2*len(few) || !slices.Equal(big, many[:len(big)]) || cut != "[1]" {
		t.Errorf("%d of %d addresses of the big name, cut %s", len(big), len(many), cut)
	}
	if small := got["small.example.net"]; !slices.Equal(small.Host, few) || !slices.Equal(small.Sources, few) {
		t.Errorf("the small name lost addresses: %+v", small)
	}
}

// The lines asked again after a change are those whose requests go elsewhere,
// not those of a name that is new, gone or only has other sources.
func TestTheLinesThatLeadElsewhere(t *testing.T) {
	a, b := netip.MustParseAddr("198.51.100.1"), netip.MustParseAddr("198.51.100.2")
	at := func(host netip.Addr, servers ...netip.Addr) NameRecords {
		r := NameRecords{Known: true, Host: []netip.Addr{host}, Servers: map[string][]Target{}}
		for _, s := range servers {
			r.Servers["_sip._udp."] = append(r.Servers["_sip._udp."], Target{Port: 5060, Addr: s})
		}
		return r
	}
	sources := at(a)
	sources.Sources = []netip.Addr{b}
	before := map[string]NameRecords{"host.test": at(a), "srv.test": at(a, b), "same.test": at(a, b), "sources.test": at(a), "gone.test": at(a), "new.test": {}}
	now := map[string]NameRecords{"host.test": at(b), "srv.test": at(a), "same.test": at(a, b), "sources.test": sources, "gone.test": {}, "new.test": at(a)}
	var trunks []Trunk
	for i, host := range []string{"host.test", "SRV.test.", "same.test", "sources.test", "gone.test", "new.test"} {
		trunks = append(trunks, Trunk{ID: fmt.Sprint(i), Mode: TrunkAddress, Host: host})
	}
	trunks = append(trunks, Trunk{ID: "6", Mode: TrunkAddress, Host: "same.test", Second: &TrunkServer{Host: "host.test"}},
		Trunk{ID: "7", Mode: TrunkPeer, Host: "host.test"})
	want := []string{TrunkEndpoint("0"), TrunkEndpoint("1"), SecondEndpoint("6")}
	if got := LedElsewhere(trunks, before, now); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
