package pbx

import (
	"context"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The external address as a host name (#2980): the server looks it up, not
// Asterisk, and writes the address into the transports. What it knows only
// changes with an answer, so neither a reload nor a restart loses it while
// the name server is away. Over a restart it is in the
// pjsip_transports.conf the server wrote.
type externalAddress struct {
	mu sync.Mutex
	// read says the written file was read; name is the name ip was asked for.
	read bool
	name string
	ip   netip.Addr
	// told is the address Asterisk has.
	told netip.Addr
}

// lookupEvery is how often the server looks the external address and the
// lines' names up again.
const lookupEvery = time.Minute

const (
	movesAnHour = 6
	movesApart  = 15 * time.Minute
)

// externalIP is the address of the external host name for an apply. It asks
// only for a name it has not asked for yet: watchAddresses follows one it
// has, so no apply waits for a silent name server twice. A name without an
// answer keeps the address calls had until then.
func (s *Service) externalIP(ctx context.Context, sys astconf.System, lookup astconf.Lookup) netip.Addr {
	e := &s.external
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.read {
		e.read = true
		if b, err := os.ReadFile(filepath.Join(s.o.ConfigDir, astconf.FilePJSIPTransport)); err == nil {
			e.ip = astconf.WrittenExternalIP(b)
			e.told = e.ip
		}
	}
	if ip, err := netip.ParseAddr(sys.ExternalAddress); err == nil || sys.ExternalAddress == "" {
		e.name, e.ip = "", ip.Unmap()
		return netip.Addr{}
	}
	if e.name != sys.ExternalAddress {
		e.name = sys.ExternalAddress
		var ok bool
		if e.ip, ok = astconf.LookupExternal(ctx, lookup, e.name, e.ip); !ok {
			has := "no address is known"
			if e.ip.IsValid() {
				has = "calls keep " + e.ip.String()
			}
			logging.Logf("pbx", "WARN: the external address %s has no public IPv4 address now: %s", e.name, has)
		}
	}
	return e.ip
}

// lookExternal asks for the external host name again and reports whether it
// has another address now.
func (s *Service) lookExternal(ctx context.Context) bool {
	e := &s.external
	e.mu.Lock()
	name, was := e.name, e.ip
	e.mu.Unlock()
	if name == "" {
		return false
	}
	ip, ok := astconf.LookupExternal(ctx, s.o.Lookup, name, was)
	if !ok || ip == was {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.name != name {
		return false
	}
	e.ip = ip
	logging.Logf("pbx", "The external address %s is %s now", name, ip)
	return true
}

// externalKnown is false while the external address is a name without any
// known address.
func (s *Service) externalKnown() bool {
	s.external.mu.Lock()
	defer s.external.mu.Unlock()
	return s.external.name == "" || s.external.ip.IsValid()
}

// externalTold notes the address Asterisk has after a reload, and reports
// whether it is a new one: the lines then sign in again, since the provider
// sends their calls to the old address until the next registration.
func (s *Service) externalTold(files astconf.Files) bool {
	ip := astconf.WrittenExternalIP(files[astconf.FilePJSIPTransport])
	s.external.mu.Lock()
	defer s.external.mu.Unlock()
	moved := ip.IsValid() && ip != s.external.told
	s.external.told = ip
	return moved
}

// lineFamilies are the lines of the last written apply and the IP versions
// decided for those that leave it to the server, by the name asked for. An
// apply decides only for a name that has none yet; watchAddresses changes
// one, so a change of a setting moves no line.
type lineFamilies struct {
	cfg astconf.Config
	// names are the host names of all lines, also of those left out
	names []string
	over6 map[string]bool
	// public is the server's own public address in From (#2973)
	public netip.Addr
}

// lookNames asks for the lines' names before an apply and returns the lookup
// everything in it goes by: what is checked is what is written. The first
// apply starts from the answers in the written file.
func (s *Service) lookNames(ctx context.Context, cfg astconf.Config) astconf.Lookup {
	if s.o.Lookup == nil {
		return nil
	}
	if !s.readNames {
		s.readNames = true
		if b, err := os.ReadFile(filepath.Join(s.o.ConfigDir, astconf.FileNames)); err == nil {
			s.names.Restore(b)
		}
	}
	names := astconf.TrunkNames(cfg.Trunks)
	s.names.Keep(names)
	s.names.Look(ctx, s.o.Lookup, astconf.Look{Names: names, System: cfg.System, Apply: true, Now: s.clock.Now()})
	return s.knownNames()
}

// knownNames answers for the lines' names from what is known, and asks for
// any other name once.
func (s *Service) knownNames() astconf.Lookup {
	if s.o.Lookup == nil {
		return nil
	}
	return s.names.Lookup(astconf.Remember(s.o.Lookup))
}

// LineAddresses are the addresses a line's host name leads to: of the host,
// of the servers of its SRV records, and those its calls came from lately.
func (s *Service) LineAddresses(ctx context.Context, name string) ([]netip.Addr, error) {
	return s.names.Lookup(s.o.Lookup)(ctx, name)
}

// lookAgain looks the lines' names up between applies.
func (s *Service) lookAgain(ctx context.Context) astconf.Changed {
	f := s.families.Load()
	if f == nil {
		return astconf.Changed{}
	}
	c := s.names.Look(ctx, s.o.Lookup, astconf.Look{Names: f.names, System: f.cfg.System, Now: s.clock.Now()})
	if c.Targets || c.Sources {
		logging.Logf("pbx", "The host names of lines lead to other addresses now")
	}
	return c
}

// followNames asks a line's provider at once when the line's name leads
// somewhere for the first time, so a call out or in works without waiting for
// the scheduled registration or qualify. A name that only changed is left to
// Asterisk, which re-registers it by itself; touching it could disturb a call
// or a reachable contact. Only a line Asterisk holds for unreachable then is
// asked again (askUnreachable).
func (s *Service) followNames(cfg astconf.Config) {
	before := s.ledTo
	s.ledTo = cfg.Names
	if s.o.Control == nil {
		return
	}
	endpoints, signIn := astconf.FirstLed(cfg.Trunks, before, cfg.Names)
	moved := astconf.LedElsewhere(cfg.Trunks, before, cfg.Names)
	if len(endpoints) == 0 && len(moved) == 0 {
		return
	}
	register := map[string]bool{}
	for _, name := range signIn {
		register[name] = true
	}
	life := s.life
	if life == nil {
		life = context.Background()
	}
	if len(moved) > 0 {
		go s.askUnreachable(life, moved)
	}
	go func() {
		for _, endpoint := range endpoints {
			if register[endpoint] {
				// A line that registers: the sign-in reaches the provider and
				// makes its contact reachable. One under way brings its own answer.
				if err := s.signInNow(life, endpoint); err == nil {
					s.WatchRegistration(endpoint)
				}
				continue
			}
			// A line known by its provider's address does not register: a
			// qualify makes its permanent contact reachable, so calls out go
			// before the scheduled qualify (up to a minute away).
			ctx, cancel := context.WithTimeout(life, 5*time.Second)
			err := s.Qualify(ctx, endpoint)
			cancel()
			if err != nil && life.Err() == nil {
				logging.Logf("pbx", "WARN: Asterisk did not ask the provider of %s after its name first resolved: %v", endpoint, err)
			}
		}
	}()
}

// askAgainAfter are the waits between askUnreachable's looks: Asterisk's own
// check at the reload may still be on its way to an address that is gone.
var askAgainAfter = []time.Duration{500 * time.Millisecond, time.Second, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}

// askUnreachable asks the providers of lines whose names lead elsewhere now,
// as long as Asterisk holds a line for unreachable: the last check may have
// gone to the old address, and until the next one, up to a minute away, no
// call goes out on the line, emergency calls included (#3024). An Asterisk that
// asks such a line again by itself (LevelLineChecks) is told of it once. A line
// that is reachable is not asked, so nothing that works is disturbed.
func (s *Service) askUnreachable(ctx context.Context, endpoints []string) {
	told := map[string]bool{}
	for _, wait := range askAgainAfter {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		look, cancel := context.WithTimeout(ctx, 5*time.Second)
		build, err := s.AsteriskBuild(look)
		var text string
		if err == nil {
			text, err = s.o.Control.Command(look, listContacts)
		}
		contacts := ParseContactLines(text)
		for _, endpoint := range endpoints {
			if err != nil || told[endpoint] || contacts[endpoint].Status != "Unavail" {
				continue
			}
			err := s.Qualify(look, endpoint)
			if err != nil && ctx.Err() == nil {
				logging.Logf("pbx", "WARN: Asterisk did not ask the provider of %s at its new address: %v", endpoint, err)
			}
			told[endpoint] = err == nil && build.Level >= LevelLineChecks
		}
		cancel()
	}
}

// overIPv6 are the decided IP versions.
func (s *Service) overIPv6() map[string]bool {
	if f := s.families.Load(); f != nil {
		return f.over6
	}
	return nil
}

// familiesNow decides again, now, and returns what is different from the
// last apply; nil when nothing is. A name without an answer is no
// difference.
func (s *Service) familiesNow(ctx context.Context) map[string]bool {
	f := s.families.Load()
	if f == nil {
		return nil
	}
	_, now := astconf.WithTrunkFamilies(ctx, f.cfg, s.knownNames(), s.o.HasRoute, f.over6, false)
	maps.DeleteFunc(now, func(name string, v bool) bool { return f.over6[name] == v })
	if len(now) == 0 {
		return nil
	}
	return now
}

// otherVersion are the registrations of the lines that sign in over another
// IP version than in the last apply. Asterisk signs them in there by itself.
// The server must see it at once: until its next poll it would take a look
// in between for a line that is down, and give it no calls.
func (s *Service) otherVersion(trunks []astconf.Trunk) []string {
	s.nat.mu.Lock()
	defer s.nat.mu.Unlock()
	was := map[string]bool{}
	for _, t := range s.nat.cfg.Trunks {
		was[t.ID] = t.IPv6()
	}
	var out []string
	for _, t := range trunks {
		if v, ok := was[t.ID]; ok && t.Mode == astconf.TrunkRegister && v != t.IPv6() {
			out = append(out, astconf.TrunkEndpoint(t.ID))
		}
	}
	return out
}

// publicMoved reports whether the server has another public address of its
// own than the one the lines' From names, or the first one, when the network
// came up after the server. Without one now it stays.
func (s *Service) publicMoved(ctx context.Context) bool {
	f := s.families.Load()
	if f == nil {
		return false
	}
	now := astconf.WithPublicAddress(ctx, f.cfg, s.knownNames(), s.o.SendsFrom).System.PublicAddress
	return now.IsValid() && now != f.public
}

// watchAddresses looks names up again and again and has the configuration
// applied when an answer changes it: the external host name's address, the
// addresses the lines' names lead to (#2991), and the IP version of a line whose provider's name, or this server's way to
// it, changed (#2972). A line moves once two looks in a row say so, so an
// IPv4 route that is gone for a moment moves none; a call that is up stays
// where it is. It looks sooner while no external address is known and before
// a line moves.
//
// An answer that changes all the time, by accident or on purpose, does not
// reload Asterisk and sign the lines in again all the time: after movesAnHour
// changes the next look waits for movesApart. Requests that go to another
// address calls came from before do not count: that reloads only Asterisk's
// list of the names, not its SIP configuration.
func (s *Service) watchAddresses(ctx context.Context) {
	var moves map[string]bool
	var moved []time.Time
	for {
		every := s.o.LookupEvery
		if !s.externalKnown() || moves != nil {
			every = min(every, nameRecheck)
		}
		now := s.clock.Now()
		moved = slices.DeleteFunc(moved, func(at time.Time) bool { return now.Sub(at) >= time.Hour })
		if len(moved) >= movesAnHour && s.externalKnown() {
			every = max(every, movesApart)
			logging.Logf("pbx", "WARN: names of the external address or of lines lead elsewhere all the time: the next look is in %s", every)
		}
		t := s.clock.NewTimer(every)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C():
		}
		names := s.lookAgain(ctx)
		changed := s.lookExternal(ctx) || s.publicMoved(ctx) || names.Sources
		if now := s.familiesNow(ctx); now != nil && maps.Equal(now, moves) {
			f := *s.families.Load()
			f.over6 = maps.Clone(f.over6)
			for name, over6 := range now {
				f.over6[name] = over6
				version := "IPv4"
				if over6 {
					version = "IPv6"
				}
				logging.Logf("pbx", "Lines to %s move to %s: its DNS records or this server's routes changed", name, version)
			}
			s.families.Store(&f)
			changed, moves = true, nil
		} else {
			moves = now
		}
		if changed {
			moved = append(moved, s.clock.Now())
		}
		if (changed || names.Targets) && ctx.Err() == nil {
			s.Changed()
		}
	}
}

// noteLinesWithoutAddress keeps the lines that take emergency calls only
// because the server has no address to name to their provider.
func (s *Service) noteLinesWithoutAddress(ids []string) {
	was := s.withoutAddress.Swap(&ids)
	switch {
	case len(ids) > 0 && (was == nil || !slices.Equal(*was, ids)):
		logging.Logf("pbx", "WARN: no address is known for the external address: lines %v take emergency calls only", ids)
	case len(ids) == 0 && was != nil && len(*was) > 0:
		logging.Logf("pbx", "The external address has an address: lines %v take every call again", *was)
	}
}

// noteLinesCut keeps the lines whose calls go to only some of the addresses
// their host names lead to (astconf.LinesCut).
func (s *Service) noteLinesCut(ids []string) {
	was := s.linesCut.Swap(&ids)
	switch {
	case len(ids) > 0 && (was == nil || !slices.Equal(*was, ids)):
		logging.Logf("pbx", "WARN: the lines' host names lead to more addresses than Asterisk takes: lines %v go to only some of theirs", ids)
	case len(ids) == 0 && was != nil && len(*was) > 0:
		logging.Logf("pbx", "Lines %v go to all addresses of their host names again", *was)
	}
}

// LinesCut are the lines of noteLinesCut.
func (s *Service) LinesCut() []string {
	if s == nil {
		return nil
	}
	if ids := s.linesCut.Load(); ids != nil {
		return *ids
	}
	return nil
}

// addressRouting takes calls out, except emergency calls, off the lines
// without an address to name (noteLinesWithoutAddress): the provider would
// send their sound to a private address. A call that comes in still rings.
type addressRouting struct {
	engine.RoutingSource
	s *Service

	mu     sync.Mutex
	base   *engine.Routing
	ids    *[]string
	cached *engine.Routing
}

func (r *addressRouting) Routing(ctx context.Context) (*engine.Routing, error) {
	base, err := r.RoutingSource.Routing(ctx)
	ids := r.s.withoutAddress.Load()
	if err != nil || base == nil || ids == nil || len(*ids) == 0 {
		return base, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cached != nil && r.base == base && r.ids == ids {
		return r.cached, nil
	}
	out := *base
	out.Trunks = make(map[string]engine.Trunk, len(base.Trunks))
	for id, t := range base.Trunks {
		if slices.Contains(*ids, id) {
			// Emergency calls skip the flag (engine.emergencyDecision)
			t.Outbound = false
		}
		out.Trunks[id] = t
	}
	r.base, r.ids, r.cached = base, ids, &out
	return r.cached, nil
}
