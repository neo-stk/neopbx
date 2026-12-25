package pbx

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// A line with a second server that registers there only while the first
// fails (#213) moves to the second once the first has not been
// registered for SecondServerAfter, and back once the first is
// registered again and the line has been on the second for at least
// SecondServerStay. The stay keeps a first server that comes and goes
// from moving the line every few minutes.
const (
	SecondServerAfter = 2 * time.Minute
	SecondServerStay  = 15 * time.Minute
)

// The servers a line can be on (ServerOf).
const (
	ServerFirst  = "first"
	ServerSecond = "second"
)

// secondServer is what the service keeps of a line with a second server.
type secondServer struct {
	// address says the line does not sign in: it is on the server that
	// answers Asterisk's checks (followAddressLines), first while both do.
	address bool
	// always says the line registers at both servers all the time.
	always bool
	// firstDown is when the poll first found the first server not
	// registered, zero while it is.
	firstDown time.Time
	// onSecond says the line is on its second server; since is when it
	// moved to the server it is on, zero before any move.
	onSecond bool
	since    time.Time
}

// noteSecondServers takes the lines that sign in, and those with a second
// server, from the configuration an apply is about to write, forgets the others, and
// returns trunks with SecondRegisters set for each line on its second
// server. trunks itself is not changed.
func (s *Service) noteSecondServers(trunks []astconf.Trunk) []astconf.Trunk {
	s.secMu.Lock()
	defer s.secMu.Unlock()
	seen := map[string]bool{}
	s.signsIn = map[string]bool{}
	var out []astconf.Trunk
	for i, t := range trunks {
		if t.Mode == astconf.TrunkRegister {
			s.signsIn[astconf.TrunkEndpoint(t.ID)] = true
		}
		if t.Second == nil || t.Mode == astconf.TrunkPeer {
			continue
		}
		seen[t.ID] = true
		if s.seconds == nil {
			s.seconds = map[string]*secondServer{}
		}
		address := t.Mode != astconf.TrunkRegister
		st := s.seconds[t.ID]
		if st == nil || st.always != t.SecondRegisters || st.address != address {
			st = &secondServer{always: t.SecondRegisters, address: address}
			s.seconds[t.ID] = st
			// A line the server ran on its second server before it
			// restarted stays there, with its time: the configuration it
			// wrote says so, and Asterisk keeps that registration
			if since, ok := s.writtenSeconds()[t.ID]; ok && !address && !t.SecondRegisters {
				st.onSecond, st.since = true, since
			}
		}
		if st.onSecond && !t.SecondRegisters {
			if out == nil {
				out = slices.Clone(trunks)
			}
			out[i].SecondRegisters, out[i].SecondSince = true, st.since
		}
	}
	maps.DeleteFunc(s.seconds, func(id string, _ *secondServer) bool { return !seen[id] })
	if out == nil {
		return trunks
	}
	return out
}

// writtenSeconds reads, once per start, the lines that ran on their
// second server in the configuration the server last wrote.
func (s *Service) writtenSeconds() map[string]time.Time {
	if s.written == nil {
		s.written = map[string]time.Time{}
		if s.o.ConfigDir != "" {
			if b, err := os.ReadFile(filepath.Join(s.o.ConfigDir, astconf.FilePJSIPTrunks)); err == nil {
				s.written = astconf.SecondServersSince(b)
			}
		}
	}
	return s.written
}

// followSecondServers moves the lines between their servers by the
// registrations the poll just read, by endpoint name, and has the
// configuration applied again when one moves.
func (s *Service) followSecondServers(regs map[string]string) {
	now := s.now()
	fresh := s.fresh()
	moved := false
	s.secMu.Lock()
	for id, st := range s.seconds {
		if st.address {
			continue
		}
		first := regs[engine.TrunkEndpointPrefix+id]
		if st.always {
			// Both register: the line is on the second only while that
			// one holds and the first does not.
			second := first != "Registered" && regs[astconf.SecondRegistration(id)] == "Registered"
			if fresh && st.onSecond && first != "Registered" && regs[astconf.SecondRegistration(id)] != "Rejected" {
				// Asterisk has just started: the sign-in there may have no answer yet
				second = true
			}
			if second != st.onSecond {
				st.onSecond, st.since = second, now
			}
			continue
		}
		switch {
		case !st.onSecond && (first == "Registered" || first == ""):
			// Up, or not known (the line is new or Asterisk just started)
			st.firstDown = time.Time{}
		case !st.onSecond && st.firstDown.IsZero():
			st.firstDown = now
		case !st.onSecond && now.Sub(st.firstDown) >= SecondServerAfter:
			st.onSecond, st.since, moved = true, now, true
			logging.Logf("pbx", "WARN: line %s moves to its second server: the first has not been registered since %s",
				id, st.firstDown.UTC().Format(time.RFC3339))
		case st.onSecond && first == "Registered" && now.Sub(st.since) >= SecondServerStay:
			st.onSecond, st.since, st.firstDown, moved = false, now, time.Time{}, true
			logging.Logf("pbx", "line %s moves back to its first server: it is registered again", id)
		}
	}
	s.secMu.Unlock()
	if moved {
		s.Changed()
	}
}

// followAddressLines puts each line that does not sign in on the server
// that answers Asterisk's checks, by endpoint name (reach): the second
// while the first does not answer and the second does, else the first.
func (s *Service) followAddressLines(reach map[string]bool) {
	now := s.now()
	s.secMu.Lock()
	defer s.secMu.Unlock()
	// secondDown reads it here, so the engine never waits for s.mu
	s.reach = reach
	for id, st := range s.seconds {
		if !st.address {
			continue
		}
		first, firstKnown := reach[engine.TrunkEndpointPrefix+id]
		second := reach[engine.TrunkEndpointPrefix+id+engine.SecondServerSuffix]
		on := firstKnown && !first && second
		if on != st.onSecond {
			st.onSecond, st.since = on, now
		}
	}
}

// secondDown reports, for a line with a second server, whether the engine
// counts one of its servers out: the first (second false) or the second.
// A line that signs in counts a server out by its registration, the first
// always (trunkDown) and the second while it registers there; a line that
// does not sign in counts out a server that does not answer Asterisk's
// checks, the first only while the second does. known is false for a line
// without a second server.
func (s *Service) secondDown(trunkID string, second bool, regs map[string]string) (down, known bool) {
	s.secMu.Lock()
	st, reach := s.seconds[trunkID], s.reach
	s.secMu.Unlock()
	if st == nil {
		return false, false
	}
	first := engine.TrunkEndpointPrefix + trunkID
	other := first + engine.SecondServerSuffix
	if !st.address {
		name := first
		if second {
			name = other
		}
		switch regs[name] {
		case "Rejected", "Unregistered":
			return true, true
		}
		return false, true
	}
	if second {
		up, ok := reach[other]
		return ok && !up, true
	}
	up, ok := reach[first]
	otherUp, otherOK := reach[other]
	return ok && !up && (!otherOK || otherUp), true
}

// ServerOf says which server a line with a second server is on (ServerFirst
// or ServerSecond) and since when, zero when it has not moved since the
// server started; "" for a line without one.
func (s *Service) ServerOf(trunkID string) (server string, since time.Time) {
	if s == nil {
		return "", time.Time{}
	}
	s.secMu.Lock()
	defer s.secMu.Unlock()
	st := s.seconds[trunkID]
	switch {
	case st == nil:
		return "", time.Time{}
	case st.onSecond:
		return ServerSecond, st.since
	}
	return ServerFirst, st.since
}

// secondFirst returns cfg with the failsafe's emergency routes trying the
// second server of each line that runs there first, and the line's first
// server right after it, as the engine does (#213). The routes have a
// line's second server right after the line (calling's offeredHops);
// cfg itself is not changed.
func (s *Service) secondFirst(cfg astconf.Config) astconf.Config {
	swap := func(route []astconf.EmergencyHop) []astconf.EmergencyHop {
		var out []astconf.EmergencyHop
		for i := 0; i+1 < len(route); i++ {
			a, b := route[i], route[i+1]
			if a.Second || !b.Second || a.TrunkID != b.TrunkID || !s.onSecond(a.TrunkID) {
				continue
			}
			if out == nil {
				out = slices.Clone(route)
			}
			out[i], out[i+1] = b, a
			i++
		}
		if out == nil {
			return route
		}
		return out
	}
	cfg.Emergency.Route = swap(cfg.Emergency.Route)
	var devices []astconf.Device
	for i, d := range cfg.Devices {
		if r := swap(d.EmergencyRoute); len(r) > 0 && &r[0] != &d.EmergencyRoute[0] {
			if devices == nil {
				devices = slices.Clone(cfg.Devices)
			}
			devices[i].EmergencyRoute = r
		}
	}
	if devices != nil {
		cfg.Devices = devices
	}
	return cfg
}

// onSecond reports whether a line runs on its second server.
func (s *Service) onSecond(trunkID string) bool {
	server, _ := s.ServerOf(trunkID)
	return server == ServerSecond
}

// lineRegistrations is regs as the line sees it: a line registered at
// either server is registered, and the second servers' own entries are
// left out.
func lineRegistrations(regs map[string]string) map[string]string {
	out := make(map[string]string, len(regs))
	for name, status := range regs {
		if base, ok := secondOf(name); ok {
			if status == "Registered" {
				out[base] = status
			}
			continue
		}
		if out[name] != "Registered" {
			out[name] = status
		}
	}
	return out
}

// secondOf returns the line's endpoint name for the name of a second
// server's registration (astconf.SecondRegistration).
func secondOf(name string) (string, bool) {
	const suffix = "-2"
	if len(name) <= len(engine.TrunkEndpointPrefix)+len(suffix) || name[len(name)-len(suffix):] != suffix {
		return "", false
	}
	return name[:len(name)-len(suffix)], true
}
