package astconf

import (
	"context"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The host names of the lines (#2991). The server looks them up, checks where
// they lead and writes the addresses: into FileNames, from which NeoPBX's own
// Asterisk module (docker/asterisk/res_neopbx_names.c) answers when Asterisk
// asks for a line's name, and into the addresses a line's calls come from
// (trunkSources). So no reload and no start of Asterisk waits for a name
// server, and a line's requests go only to addresses the server checked. The
// name itself stays in the Request-URI and is what a certificate is checked
// against.

// ModuleNames is the module that reads FileNames. An Asterisk from before it
// (pbx.LevelNames) runs without it and asks DNS for the lines' names itself.
const ModuleNames = "res_neopbx_names.so"

const (
	// sourceKept is how long an address a name gave counts as one its calls
	// come from: a provider that names a part of its addresses at a time
	// calls from all of them. Only time in which the name had answers counts.
	sourceKept = 24 * time.Hour
	// targetStale is how long requests go to an address the name does not
	// give any more while all it gives now was seen before.
	targetStale = 5 * time.Minute
	// lookGap is the most a look counts for in both.
	lookGap = 15 * time.Minute
	// maxNameAddresses is the most addresses of a name that are kept, and
	// the most targets of one kind of record.
	maxNameAddresses = 64
)

// Target is one address requests to a name go to: of a server of its SRV
// records, or of the host itself, which has no port, priority or weight.
type Target struct {
	Priority, Weight, Port uint16
	Addr                   netip.Addr
}

// NameRecords is what Asterisk is told about a host name.
type NameRecords struct {
	// Known says that the name leads somewhere, also when none of it is for
	// the lines at it.
	Known bool
	// Host are the addresses of the host itself.
	Host []netip.Addr
	// Servers are the targets of its SRV records, by the prefix Asterisk
	// asks with (srvOf).
	Servers map[string][]Target
	// Sources are the addresses its calls come from.
	Sources []netip.Addr
}

// nameServices are the prefixes of the SRV records of SIP.
var nameServices = []string{srvOf(TransportUDP), srvOf(TransportTCP), srvOf(TransportTLS)}

// nameKey is a host name as Names and FileNames have it.
func nameKey(name string) string { return strings.ToLower(strings.TrimSuffix(name, ".")) }

// targetSink is the context key of the list a Lookup of LookupBy puts the
// targets of SRV records into.
type targetSink struct{}

// srvTargets are the targets of one SRV record whose server has the given
// addresses. Its weight is shared out among those of one IP version.
func srvTargets(r *net.SRV, addrs []netip.Addr) []Target {
	of := map[bool]int{}
	for _, a := range addrs {
		of[a.Unmap().Is4()]++
	}
	var out []Target
	for _, a := range addrs {
		a = a.Unmap().WithZone("")
		n := of[a.Is4()]
		out = append(out, Target{Priority: r.Priority, Weight: uint16((int(r.Weight) + n - 1) / n), Port: r.Port, Addr: a})
	}
	return out
}

// targets asks for the SRV records of one service of a name.
func targets(ctx context.Context, lookup Lookup, service, name string) ([]Target, error) {
	var out []Target
	ctx = context.WithValue(context.WithValue(ctx, lookupKind{}, service), targetSink{}, &out)
	addrs, err := lookup(ctx, name)
	if len(out) == 0 && len(addrs) > 0 {
		// A Lookup that knows addresses only
		port := uint16(5060)
		if service == srvOf(TransportTLS) {
			port = 5061
		}
		out = srvTargets(&net.SRV{Port: port}, addrs)
	}
	return out, err
}

// Names holds what is known about the lines' host names. An answer stays
// until there is another one: a name server that is silent or has no records
// any more takes nothing away.
type Names struct {
	mu    sync.Mutex
	names map[string]*nameState
}

type nameState struct {
	// silent: the last look got no answer
	silent bool
	// host and srv are what requests go by
	host targetSet
	srv  map[string]*targetSet
	// sources are the addresses calls come from, with when the name last
	// gave them, on clock
	sources map[netip.Addr]time.Duration
	// clock runs while the name has answers; at is the time of the last one
	clock time.Duration
	at    time.Time
}

type targetSet struct {
	now  []Target
	seen map[Target]time.Duration
}

// set takes an answer and reports whether requests go elsewhere now. A name
// that gives a part of its addresses at a time changes nothing: they go
// elsewhere when it gives a new one, or more than before, or when one of
// those in use was not given for targetStale. now takes the answer as it is.
func (s *targetSet) set(got []Target, clock time.Duration, now bool) bool {
	got = slices.Clone(got)
	slices.SortFunc(got, func(a, b Target) int {
		if a.Priority != b.Priority {
			return int(a.Priority) - int(b.Priority)
		}
		if a.Weight != b.Weight {
			return int(b.Weight) - int(a.Weight)
		}
		if a.Port != b.Port {
			return int(a.Port) - int(b.Port)
		}
		return a.Addr.Compare(b.Addr)
	})
	got = slices.Compact(got)
	if len(got) > maxNameAddresses {
		got = got[:maxNameAddresses]
	}
	if s.seen == nil {
		s.seen = map[Target]time.Duration{}
	}
	change := now || len(got) == 0 || len(s.now) == 0
	for _, t := range got {
		if _, ok := s.seen[t]; !ok {
			change = true
		}
		s.seen[t] = clock
	}
	missing := false
	for _, t := range s.now {
		if !slices.Contains(got, t) {
			missing = true
			change = change || clock-s.seen[t] >= targetStale
		}
	}
	maps.DeleteFunc(s.seen, func(t Target, at time.Duration) bool { return clock-at >= sourceKept })
	if !change && missing || slices.Equal(s.now, got) {
		return false
	}
	s.now = got
	return true
}

func (s *nameState) known() bool {
	if len(s.host.now) > 0 {
		return true
	}
	for _, t := range s.srv {
		if len(t.now) > 0 {
			return true
		}
	}
	return false
}

// leads are the addresses calls to and from the name go by now: of the
// servers of its SRV records, of whatever transport, else of the host.
func (s *nameState) leads() []netip.Addr {
	var out []netip.Addr
	for _, service := range nameServices {
		if t := s.srv[service]; t != nil {
			out = append(out, targetAddrs(t.now)...)
		}
	}
	if len(out) == 0 {
		out = targetAddrs(s.host.now)
	}
	return out
}

func targetAddrs(targets []Target) []netip.Addr {
	out := make([]netip.Addr, 0, len(targets))
	for _, t := range targets {
		if !slices.Contains(out, t.Addr) {
			out = append(out, t.Addr)
		}
	}
	return out
}

// notASource says why no line's calls may come from an address, "" when they
// may.
func (s System) notASource(a netip.Addr) string {
	a = a.Unmap().WithZone("")
	if what := notTrunkSource(netip.PrefixFrom(a, a.BitLen())); what != "" {
		return fmt.Sprintf("resolves to %s, which is in %s; no provider calls from there", a, what)
	}
	if http, err := netip.ParseAddr(s.HTTP.Address); err == nil && http.Unmap() == a {
		return fmt.Sprintf("resolves to %s, the address of Asterisk's HTTP server, which the web callers' requests come from", a)
	}
	return ""
}

// Look is one look at names.
type Look struct {
	Names  []string
	System System
	// Apply is the look before a configuration is written. It takes every
	// answer, also one that leads to this server, which takes the line out,
	// and does not wait again for a name server that was silent about a name
	// it knows. Between applies such an answer changes nothing while
	// another one is known: the line keeps its provider.
	Apply bool
	Now   time.Time
}

// Changed says what a look changed: where requests go, and which addresses
// calls come from. The second needs a reload of the SIP configuration.
type Changed struct{ Targets, Sources bool }

// Look asks for the names, side by side and for trunkNamesBudget at most.
func (n *Names) Look(ctx context.Context, lookup Lookup, l Look) Changed {
	var out Changed
	if lookup == nil {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, trunkNamesBudget)
	defer cancel()
	var ask []string
	n.mu.Lock()
	for _, name := range l.Names {
		name = nameKey(name)
		st := n.names[name]
		if slices.Contains(ask, name) || l.Apply && st != nil && st.silent && st.known() {
			continue
		}
		ask = append(ask, name)
	}
	n.mu.Unlock()
	eachName(ask, func(name string) {
		a := askName(ctx, lookup, name)
		n.mu.Lock()
		defer n.mu.Unlock()
		c := n.state(name).take(a, l)
		out.Targets, out.Sources = out.Targets || c.Targets, out.Sources || c.Sources
	})
	return out
}

func (n *Names) state(name string) *nameState {
	if n.names == nil {
		n.names = map[string]*nameState{}
	}
	st := n.names[name]
	if st == nil {
		st = &nameState{srv: map[string]*targetSet{}, sources: map[netip.Addr]time.Duration{}}
		for _, service := range nameServices {
			st.srv[service] = &targetSet{}
		}
		n.names[name] = st
	}
	return st
}

// nameAnswer is what one look got for a name, by service, "" for the host.
type nameAnswer struct {
	targets map[string][]Target
	silent  map[string]bool
}

// askName asks for a name's SRV records and the host itself. Once the host
// has an answer it waits srvPatience for the others, as LookupBy does.
func askName(ctx context.Context, lookup Lookup, name string) nameAnswer {
	a := nameAnswer{targets: map[string][]Target{}, silent: map[string]bool{}}
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	note := func(kind string, got []Target, err error) {
		mu.Lock()
		defer mu.Unlock()
		a.targets[kind] = got
		a.silent[kind] = err != nil && !notFound(err)
	}
	for _, service := range nameServices {
		wg.Go(func() {
			got, err := targets(sctx, lookup, service, name)
			note(service, got, err)
		})
	}
	addrs, err := lookup(ofHost(ctx), name)
	var got []Target
	for _, addr := range addrs {
		got = append(got, Target{Addr: addr.Unmap().WithZone("")})
	}
	note("", got, err)
	if err == nil {
		defer time.AfterFunc(srvPatience, cancel).Stop()
	}
	wg.Wait()
	return a
}

func (s *nameState) take(a nameAnswer, l Look) Changed {
	var out Changed
	here := func(t Target) bool { return l.System.notASource(t.Addr) != "" }
	some, silent, refused := false, false, false
	for kind, got := range a.targets {
		some = some || len(got) > 0
		silent = silent || a.silent[kind]
		refused = refused || slices.ContainsFunc(got, here)
	}
	s.silent = silent && !some
	if !some || refused && !l.Apply && s.known() {
		return out
	}
	if !s.at.IsZero() {
		s.clock += min(max(l.Now.Sub(s.at), 0), lookGap)
	}
	s.at = l.Now
	for kind, got := range a.targets {
		set := &s.host
		if kind != "" {
			set = s.srv[kind]
		}
		if a.silent[kind] && (len(got) == 0 || len(set.now) > 0) {
			// The last answer holds, also over a part of a new one
			continue
		}
		out.Targets = set.set(got, s.clock, slices.ContainsFunc(got, here) || slices.ContainsFunc(set.now, here)) || out.Targets
	}
	// What the name gives now, not only what requests go by
	var from []netip.Addr
	for _, service := range nameServices {
		if got := a.targets[service]; !a.silent[service] || len(s.srv[service].now) == 0 {
			from = append(from, targetAddrs(got)...)
		} else {
			from = append(from, targetAddrs(s.srv[service].now)...)
		}
	}
	if len(from) == 0 {
		from = append(targetAddrs(a.targets[""]), s.leads()...)
	}
	for _, addr := range from {
		if l.System.notASource(addr) != "" {
			continue
		}
		if _, ok := s.sources[addr]; !ok {
			out.Sources = true
		}
		s.sources[addr] = s.clock
	}
	for addr, at := range s.sources {
		if s.clock-at >= sourceKept {
			delete(s.sources, addr)
			out.Sources = true
		}
	}
	for len(s.sources) > maxNameAddresses {
		oldest := slices.MinFunc(slices.Collect(maps.Keys(s.sources)), func(x, y netip.Addr) int {
			if s.sources[x] != s.sources[y] {
				return int(s.sources[x] - s.sources[y])
			}
			return x.Compare(y)
		})
		delete(s.sources, oldest)
		out.Sources = true
	}
	return out
}

// Lookup is a Lookup that answers from what is known, without asking. For a
// match entry it also gives the addresses calls came from lately. A name
// nobody looked at goes to other.
func (n *Names) Lookup(other Lookup) Lookup {
	return func(ctx context.Context, name string) ([]netip.Addr, error) {
		kind, _ := ctx.Value(lookupKind{}).(string)
		n.mu.Lock()
		defer n.mu.Unlock()
		st := n.names[nameKey(name)]
		if st == nil {
			if other == nil {
				return nil, &net.DNSError{Err: "nobody asked", Name: name, IsTemporary: true}
			}
			n.mu.Unlock()
			defer n.mu.Lock()
			return other(ctx, name)
		}
		var out []netip.Addr
		switch kind {
		case "":
			out = st.leads()
			for _, a := range st.sourceList() {
				if !slices.Contains(out, a) {
					out = append(out, a)
				}
			}
		case hostItself:
			out = targetAddrs(st.host.now)
		default:
			if t := st.srv[kind]; t != nil {
				out = targetAddrs(t.now)
			}
		}
		if len(out) > 0 {
			return out, nil
		}
		if st.silent && !st.known() {
			return nil, &net.DNSError{Err: "no answer", Name: name, IsTimeout: true, IsTemporary: true}
		}
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	}
}

func (s *nameState) sourceList() []netip.Addr {
	return slices.SortedFunc(maps.Keys(s.sources), netip.Addr.Compare)
}

// nameUse is what trunks have a host name for.
type nameUse struct {
	// over4 and over6 are the IP versions of the trunks at the name
	over4, over6 bool
	// provider: it is more than an outbound proxy, which may be on this
	// server (proxySource)
	provider bool
}

func nameUses(trunks []Trunk) map[string]nameUse {
	out := map[string]nameUse{}
	add := func(host string, at Trunk, provider bool) {
		if isHostName(host) {
			u := out[nameKey(host)]
			over6 := at.IPv6()
			out[nameKey(host)] = nameUse{over4: u.over4 || !over6, over6: u.over6 || over6, provider: u.provider || provider}
		}
	}
	for _, t := range trunks {
		for _, m := range t.Match {
			add(m, t, true)
		}
		if t.Mode != TrunkPeer {
			add(t.Host, t, true)
			add(t.OutboundProxy, t, false)
		}
		if t.Second != nil {
			at := t.atSecond()
			add(at.Host, at, true)
			add(at.OutboundProxy, at, false)
		}
	}
	return out
}

// Records are the names of trunks with where they lead, for Config.Names.
// Every address in it was checked here (System.notASource), so FileNames has
// none that was not, whichever of the name's records a trunk's requests go
// by; a trunk whose own requests would go to a refused one is not among
// trunks any more (TrunkNameProblems). A name has the addresses of the IP
// version its trunks run over: Asterisk asks for both, and a request to one
// of the other version would not be sent (#3008).
func (n *Names) Records(sys System, trunks []Trunk) map[string]NameRecords {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := map[string]NameRecords{}
	for name, use := range nameUses(trunks) {
		r := NameRecords{Servers: map[string][]Target{}}
		if st := n.names[name]; st != nil {
			refused := func(a netip.Addr) bool { return sys.notASource(a) != "" }
			drop := func(t Target) bool {
				over := use.over4
				if t.Addr.Is6() {
					over = use.over6
				}
				return !over || use.provider && refused(t.Addr)
			}
			r.Known = st.known()
			r.Host = targetAddrs(slices.DeleteFunc(slices.Clone(st.host.now), drop))
			for service, t := range st.srv {
				if to := slices.DeleteFunc(slices.Clone(t.now), drop); len(to) > 0 {
					r.Servers[service] = to
				}
			}
			r.Sources = slices.DeleteFunc(st.sourceList(), refused)
		}
		out[name] = r
	}
	return out
}

// Keep forgets every name but those given.
func (n *Names) Keep(names []string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	maps.DeleteFunc(n.names, func(name string, _ *nameState) bool { return !slices.Contains(names, name) })
}

// Restore takes what a written FileNames says about names nothing is known
// about yet: the answers from before the server started.
func (n *Names) Restore(conf []byte) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for name, r := range writtenNames(conf) {
		if n.names[name] != nil {
			continue
		}
		st := n.state(name)
		for _, a := range r.Host {
			st.host.now = append(st.host.now, Target{Addr: a})
		}
		for service, t := range r.Servers {
			st.srv[service].now = t
		}
		for _, set := range append(slices.Collect(maps.Values(st.srv)), &st.host) {
			set.seen = map[Target]time.Duration{}
			for _, t := range set.now {
				set.seen[t] = 0
			}
		}
		for _, a := range r.Sources {
			st.sources[a] = 0
		}
	}
}

// FirstLed are the endpoints of trunks whose name leads somewhere now and led
// nowhere before: Asterisk had no address for them and sent nothing, so the
// server asks their provider now (a scheduled registration or qualify is up
// to its interval away). signIn are the registrations among them. A name that
// only changed is left out: Asterisk re-registers it on the new address by
// itself, and touching it could disturb a call or a reachable contact.
func FirstLed(trunks []Trunk, before, now map[string]NameRecords) (endpoints, signIn []string) {
	eachNamed(trunks, func(name, endpoint, registration string) {
		if before[name].Known || !now[name].Known {
			return
		}
		endpoints = append(endpoints, endpoint)
		if registration != "" {
			signIn = append(signIn, registration)
		}
	})
	return endpoints, signIn
}

// LedElsewhere are the endpoints of trunks whose name leads to other addresses
// now than before. Asterisk checks a line once in its interval (a minute): one
// whose last check went to an address that is gone stays unreachable until the
// next, and takes no call, though the provider answers at the new address.
func LedElsewhere(trunks []Trunk, before, now map[string]NameRecords) (endpoints []string) {
	eachNamed(trunks, func(name, endpoint, _ string) {
		was, is := before[name], now[name]
		if was.Known && is.Known && (!slices.Equal(was.Host, is.Host) || !maps.EqualFunc(was.Servers, is.Servers, slices.Equal)) {
			endpoints = append(endpoints, endpoint)
		}
	})
	return endpoints
}

// eachNamed calls fn with the name each trunk's requests go to, for the trunk
// and its second server, their endpoint, and their registration, "" for none.
func eachNamed(trunks []Trunk, fn func(name, endpoint, registration string)) {
	for _, t := range trunks {
		if t.Mode == TrunkPeer {
			continue
		}
		registration, second := "", ""
		if t.Mode == TrunkRegister {
			registration = TrunkEndpoint(t.ID)
			if t.SecondRegisters {
				second = SecondRegistration(t.ID)
			}
		}
		fn(nameKey(t.nextHop()), TrunkEndpoint(t.ID), registration)
		if t.Second != nil {
			fn(nameKey(t.atSecond().nextHop()), SecondEndpoint(t.ID), second)
		}
	}
}

// TrunkNames are the host names among the trunks' hosts, match entries and
// outbound proxies, sorted.
func TrunkNames(trunks []Trunk) []string {
	var out []string
	for _, t := range trunks {
		for _, name := range trunkNames(t) {
			out = append(out, nameKey(name))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// maxNamesLines is the most lines the module takes (MAX_ENTRIES in
// docker/asterisk/res_neopbx_names.c); it refuses a longer file as a whole.
const maxNamesLines = 20000

// namesLines is how many lines FileNames has for names, with at most most
// addresses of each kind of a name.
func namesLines(names map[string]NameRecords, most int) int {
	lines := 1 // the last one
	for _, r := range names {
		lines += 1 + min(len(r.Host), most) + min(len(r.Sources), most)
		for _, service := range nameServices {
			lines += min(len(r.Servers[service]), most)
		}
	}
	return lines
}

// fitNames is what FileNames gets of names: all of it, or when the module would
// not take that many lines (maxNamesLines), fewer addresses of the names with the
// most, those of the first servers. cut are the names whose requests lose an
// address. The sources of a name stay in the SIP configuration all the same
// (trunkSources); here they are for the next start of the server.
func fitNames(names map[string]NameRecords) (fit map[string]NameRecords, cut []string) {
	most := 1
	for _, r := range names {
		most = max(most, len(r.Host), len(r.Sources))
		for _, t := range r.Servers {
			most = max(most, len(t))
		}
	}
	if namesLines(names, most) <= maxNamesLines {
		return names, nil
	}
	// The most that fits, and one of each when nothing does
	most = max(1, sort.Search(most, func(n int) bool { return namesLines(names, n+1) > maxNamesLines }))
	fit = make(map[string]NameRecords, len(names))
	for name, r := range names {
		some := NameRecords{Known: r.Known, Host: r.Host[:min(len(r.Host), most)], Servers: map[string][]Target{}}
		less := len(some.Host) < len(r.Host)
		for service, t := range r.Servers {
			some.Servers[service] = t[:min(len(t), most)]
			less = less || len(t) > most
		}
		some.Sources = r.Sources[:min(len(r.Sources), most)]
		if less {
			cut = append(cut, name)
		}
		fit[name] = some
	}
	return fit, cut
}

// LinesCut are the ids of the trunks whose requests go to only some of the
// addresses their names lead to, as FileNames has no room for all (#3031).
func LinesCut(cfg Config) []string {
	_, cut := fitNames(cfg.Names)
	if len(cut) == 0 {
		return nil
	}
	var out []string
	for _, t := range cfg.Trunks {
		if slices.ContainsFunc(trunkNames(t), func(n string) bool { return slices.Contains(cut, nameKey(n)) }) {
			out = append(out, t.ID)
		}
	}
	return out
}

func renderNames(cfg Config) *confWriter {
	w := newConfWriter(FileNames)
	w.comment("", "Where the lines' host names lead (docs/asterisk-config.md). The server looks",
		"them up and checks them; Asterisk asks no name server for a name listed here.",
		"A source is an address the name's calls come from.")
	w.section("names")
	addr := func(a netip.Addr) string { return a.String() }
	names, _ := fitNames(cfg.Names)
	for _, name := range slices.Sorted(maps.Keys(names)) {
		r := names[name]
		w.set("name", name)
		for _, service := range nameServices {
			for _, t := range r.Servers[service] {
				w.set("srv", fmt.Sprintf("%s%s %d %d %d %s", service, name, t.Priority, t.Weight, t.Port, addr(t.Addr)))
			}
		}
		for _, a := range r.Host {
			w.set("address", name+" "+addr(a))
		}
		for _, a := range r.Sources {
			w.set("source", name+" "+addr(a))
		}
	}
	if lines := namesLines(names, maxNamesLines); lines > maxNamesLines {
		w.fail("the lines have too many host names: %d lines, Asterisk takes %d", lines, maxNamesLines)
	}
	// The module takes no file without it
	w.setBool("complete", true)
	return w
}

// writtenNames reads a FileNames. What it cannot read it leaves out.
func writtenNames(conf []byte) map[string]NameRecords {
	out := map[string]NameRecords{}
	opts := confSections(conf)["names"]
	if len(opts["complete"]) == 0 {
		return out
	}
	for _, name := range opts["name"] {
		out[name] = NameRecords{Servers: map[string][]Target{}}
	}
	for _, option := range []string{"address", "source"} {
		for _, v := range opts[option] {
			name, text, _ := strings.Cut(v, " ")
			r, ok := out[name]
			a, err := netip.ParseAddr(text)
			if !ok || err != nil {
				continue
			}
			if option == "address" {
				r.Host = append(r.Host, a)
			} else {
				r.Sources = append(r.Sources, a)
			}
			out[name] = r
		}
	}
	for _, v := range opts["srv"] {
		f := strings.Fields(v)
		if len(f) != 5 {
			continue
		}
		for _, service := range nameServices {
			name, ok := strings.CutPrefix(f[0], service)
			r, known := out[name]
			a, err := netip.ParseAddr(f[4])
			if !ok || !known || err != nil {
				continue
			}
			var n [3]uint16
			for i := range n {
				v, _ := strconv.ParseUint(f[1+i], 10, 16)
				n[i] = uint16(v)
			}
			r.Servers[service] = append(r.Servers[service], Target{Priority: n[0], Weight: n[1], Port: n[2], Addr: a})
		}
	}
	return out
}
