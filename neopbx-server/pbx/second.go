package pbx

import (
	"maps"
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

// noteSecondServers takes the lines with a second server from the
// configuration an apply is about to write, forgets the others, and
// returns trunks with SecondRegisters set for each line on its second
// server. trunks itself is not changed.
func (s *Service) noteSecondServers(trunks []astconf.Trunk) []astconf.Trunk {
	s.secMu.Lock()
	defer s.secMu.Unlock()
	seen := map[string]bool{}
	var out []astconf.Trunk
	for i, t := range trunks {
		if t.Second == nil || t.Mode != astconf.TrunkRegister {
			continue
		}
		seen[t.ID] = true
		if s.seconds == nil {
			s.seconds = map[string]*secondServer{}
		}
		st := s.seconds[t.ID]
		if st == nil || st.always != t.SecondRegisters {
			st = &secondServer{always: t.SecondRegisters}
			s.seconds[t.ID] = st
		}
		if st.onSecond && !t.SecondRegisters {
			if out == nil {
				out = slices.Clone(trunks)
			}
			out[i].SecondRegisters = true
		}
	}
	maps.DeleteFunc(s.seconds, func(id string, _ *secondServer) bool { return !seen[id] })
	if out == nil {
		return trunks
	}
	return out
}

// followSecondServers moves the lines between their servers by the
// registrations the poll just read, by endpoint name, and has the
// configuration applied again when one moves.
func (s *Service) followSecondServers(regs map[string]string) {
	now := s.now()
	moved := false
	s.secMu.Lock()
	for id, st := range s.seconds {
		first := regs[engine.TrunkEndpointPrefix+id]
		if st.always {
			// Both register: the line is on the second only while that
			// one holds and the first does not.
			second := first != "Registered" && regs[astconf.SecondRegistration(id)] == "Registered"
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
