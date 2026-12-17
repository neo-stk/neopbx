package pbx

import (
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
		s.o.Live.DeviceRegistered(e.Endpoint.Resource, online)
	case strings.HasPrefix(e.Endpoint.Resource, engine.TrunkEndpointPrefix):
		s.mu.Lock()
		if s.st.trunkReach == nil {
			s.st.trunkReach = map[string]bool{}
		}
		s.st.trunkReach[e.Endpoint.Resource] = online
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
// registrations and the endpoints' reachability.
func (s *Service) liveTrunks() {
	if s.o.Live == nil {
		return
	}
	out := map[string]live.Registration{}
	if m := s.regs.Load(); m != nil {
		// A line registered at its second server is registered (#213)
		for name, status := range lineRegistrations(*m) {
			out[name] = live.Registration{Status: status}
		}
	}
	s.mu.Lock()
	for name, up := range s.st.trunkReach {
		if _, second := secondOf(name); second {
			continue
		}
		reg := out[name]
		reach := up
		reg.Reachable = &reach
		out[name] = reg
	}
	s.mu.Unlock()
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

// RegisteredEndpoints lists the devices' endpoints that are registered now.
func (s *Service) RegisteredEndpoints() map[string]bool {
	out := map[string]bool{}
	if s == nil {
		return out
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for r, on := range s.st.online {
		if on {
			out[r] = true
		}
	}
	return out
}
