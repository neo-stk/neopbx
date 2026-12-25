package pbx

import (
	"context"
	"errors"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// An emergency call that carries the caller's location goes out through an
// endpoint of its own (astconf.LocationSuffix), which needs two modules only
// NeoPBX's Asterisk from level LevelLocation has. They load while Asterisk
// runs, once a line sends locations: no other server has them in memory.

// learnLocations reads whether the running Asterisk can send a location, and
// reports whether that changed, like learnBulkRegistration.
func (s *Service) learnLocations(ctx context.Context) bool {
	b, err := s.AsteriskBuild(ctx)
	if err != nil {
		return false
	}
	can := b.Level >= LevelLocation
	s.mu.Lock()
	changed := can == s.st.noLocations
	s.st.noLocations = !can
	s.mu.Unlock()
	return changed
}

// loadLocations loads the modules for locations into the running Asterisk, in
// their order, before res_pjsip.so reads the endpoints that need them. Without
// them the calls go out without their location, so the reload goes on.
func (s *Service) loadLocations(ctx context.Context) {
	if s.o.Control == nil {
		return
	}
	for _, m := range astconf.LocationModules {
		out, err := s.o.Control.Command(ctx, "module load "+m+".so")
		if errors.Is(err, ErrNotRunning) {
			return // its start loads them
		}
		if lower := strings.ToLower(out); err != nil || !strings.Contains(lower, "loaded") || strings.Contains(lower, "unable") {
			logging.Logf("pbx", "WARN: Asterisk did not load %s: emergency calls go out without the caller's location: %v %s", m, err, strings.TrimSpace(out))
			return
		}
	}
}
