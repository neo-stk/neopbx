package pbx

import (
	"maps"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// LiveListener hears what the link learns about registrations: each
// device's, and each trunk's from the polls and the endpoint events.
// *live.Hub is one. Its methods must not block.
type LiveListener interface {
	DeviceRegistered(resource string, online bool)
	DevicesRegistered(online map[string]bool)
	TrunksRegistered(regs map[string]live.Registration)
	// TrunkTesting says a connection test of a trunk started (true) or
	// ended (false). While it runs the listener hears nothing else of
	// the trunk.
	TrunkTesting(resource string, testing bool)
}

var _ LiveListener = (*live.Hub)(nil)

// liveEndpoint passes an endpoint's change on: a device's registration at
// once, a trunk's reachability together with its registration.
func (s *Service) liveEndpoint(e asterisk.EndpointStateChange) {
	if s.o.Live == nil || e.Endpoint.Tech != "PJSIP" {
		return
	}
	online := e.Endpoint.State == asterisk.EndpointOnline
	switch {
	case strings.HasPrefix(e.Endpoint.Resource, engine.EndpointPrefix):
		s.mu.Lock()
		registered := s.registered(e.Endpoint.Resource)
		s.mu.Unlock()
		s.o.Live.DeviceRegistered(e.Endpoint.Resource, registered)
	case strings.HasSuffix(e.Endpoint.Resource, engine.LocationSuffix):
		// It shares its address with the line's own endpoint, which speaks
		// for both
	case strings.HasPrefix(e.Endpoint.Resource, engine.TrunkEndpointPrefix):
		s.mu.Lock()
		if s.st.trunkReach == nil {
			s.st.trunkReach = map[string]bool{}
		}
		s.st.trunkReach[e.Endpoint.Resource] = online
		s.st.reachEvents++
		s.mu.Unlock()
		s.liveTrunks()
	}
}

// liveDevices passes on every device's registration after a connect.
func (s *Service) liveDevices(online map[string]bool) {
	if s.o.Live != nil {
		s.o.Live.DevicesRegistered(online)
	}
}

// liveTrunks passes on what is known of every trunk: the polled
// registrations and the endpoints' reachability, none for a trunk whose
// contacts Asterisk does not qualify.
func (s *Service) liveTrunks() {
	s.mu.Lock()
	reach := maps.Clone(s.st.trunkReach)
	unqualified := maps.Clone(s.st.trunkUnqualified)
	s.mu.Unlock()
	s.followAddressLines(reach)
	if s.o.Live == nil {
		return
	}
	out := map[string]live.Registration{}
	if m := s.regs.Load(); m != nil {
		// A line registered at its second server is registered (#213)
		for name, status := range lineRegistrations(*m) {
			out[name] = live.Registration{Status: s.signInSaid(name, status)}
		}
	}
	if s.o.Control != nil {
		// Asterisk may list no sign-in of a line yet (#3106)
		s.secMu.Lock()
		for name := range s.signsIn {
			reg := out[name]
			reg.SignsIn = true
			out[name] = reg
		}
		s.secMu.Unlock()
	}
	for name, up := range reach {
		if _, second := secondOf(name); second {
			continue
		}
		from := name
		if s.onSecond(strings.TrimPrefix(name, engine.TrunkEndpointPrefix)) {
			// A line on its second server reaches its provider as that
			// server answers (#213)
			if other, ok := reach[name+engine.SecondServerSuffix]; ok {
				up, from = other, name+engine.SecondServerSuffix
			} else {
				up = true
			}
		}
		reg := out[name]
		reg.Reachable = &up
		if unqualified[from] {
			// Its endpoint's state says nothing about the provider: offline
			// after Asterisk starts, online after a reload (#510)
			reg.Reachable = nil
		}
		out[name] = reg
	}
	// A trunk under a connection test keeps the state it had: the test's
	// own sign-in drops the registration for a moment, which is no outage.
	for name := range out {
		if s.underTest(name) {
			delete(out, name)
		}
	}
	if len(out) > 0 {
		s.o.Live.TrunksRegistered(out)
	}
}

// signInSaid is what Asterisk says of a trunk's sign-in, "" for one that has had
// no answer since Asterisk started: it says Unregistered of that one too.
func (s *Service) signInSaid(name, status string) string {
	if !s.fresh() {
		return status
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if status != "Unregistered" {
		s.st.answered[name] = true
	} else if !s.st.answered[name] {
		return ""
	}
	return status
}

// fresh reports whether Asterisk has started within the last recheckFor.
func (s *Service) fresh() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.st.freshUntil.IsZero() && s.clock.Now().Before(s.st.freshUntil)
}

// RegisteredEndpoints lists the devices' endpoints that are registered now.
func (s *Service) RegisteredEndpoints() map[string]bool {
	if s == nil {
		return map[string]bool{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.registeredLocked()
}
