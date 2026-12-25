package pbx

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Which devices are not back since Asterisk started again (#3149). Asterisk
// keeps the registrations of phones on UDP over a restart and loses those on TCP
// and TLS, whose phones come back with their next registration. The server
// remembers who was registered as the connection went, over its own restart in a
// file next to Asterisk's configuration, since an update restarts both.

// phonesFile holds who was registered as the server stopped.
const phonesFile = ".neopbx-phones"

// awayFor is how long a device that does not come back is named: by then it was
// unplugged or replaced, and counts as any phone that is off.
const awayFor = 24 * time.Hour

// before is who was registered as the connection to Asterisk went.
type before struct {
	// Started is when that Asterisk had started.
	Started   time.Time `json:"asterisk_started"`
	Endpoints []string  `json:"endpoints"`
}

// noteBefore remembers who is registered now, with those still awaited. Called
// with s.mu held.
func (s *Service) noteBefore() {
	if s.st.info == nil || !s.st.devicesKnown {
		return
	}
	b := before{Started: s.st.info.StartedAt}
	who := s.registeredLocked()
	for r := range s.st.away {
		who[r] = true
	}
	b.Endpoints = sortedKeys(who)
	s.st.before = b
}

// asteriskAnswered takes the start time of the Asterisk the server is connected
// to: after a restart it awaits whom the one before had. Called with s.mu held.
func (s *Service) asteriskAnswered(started time.Time) {
	b := s.st.before
	if b.Started.IsZero() || started.IsZero() || b.Started.Equal(started) {
		return
	}
	s.st.before = before{}
	s.st.away, s.st.awaySince = map[string]bool{}, s.clock.Now()
	for _, r := range b.Endpoints {
		if !s.st.online[r] {
			s.st.away[r] = true
		}
	}
}

// DevicesAway are the endpoints (dev-<id>) that were registered before Asterisk
// started the last time and have not come back, and since when they are awaited.
// One that Asterisk still has a registration of is not among them until it turns
// out to be gone.
func (s *Service) DevicesAway() ([]string, time.Time) {
	if s == nil {
		return nil, time.Time{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.st.connected || !s.st.devicesKnown || s.clock.Now().Sub(s.st.awaySince) > awayFor {
		return nil, time.Time{}
	}
	var out []string
	for r := range s.st.away {
		if !s.registered(r) {
			out = append(out, r)
		}
	}
	slices.Sort(out)
	return out, s.st.awaySince
}

// keepBefore writes who is registered as the server stops.
func (s *Service) keepBefore() {
	s.mu.Lock()
	if s.st.connected {
		s.noteBefore()
	}
	b := s.st.before
	s.mu.Unlock()
	if len(b.Endpoints) == 0 {
		return
	}
	data, err := json.Marshal(b)
	if err == nil {
		err = os.WriteFile(filepath.Join(s.o.ConfigDir, phonesFile), data, 0o600)
	}
	if err != nil {
		logging.Logf("pbx", "WARN: could not keep which phones are registered over the restart: %v", err)
	}
}

// recallBefore reads and removes what the server wrote as it stopped.
func (s *Service) recallBefore() {
	path := filepath.Join(s.o.ConfigDir, phonesFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var b before
	if err == nil {
		err = json.Unmarshal(data, &b)
	}
	if err != nil {
		logging.Logf("pbx", "WARN: could not read which phones were registered before the restart: %v", err)
	}
	_ = os.Remove(path)
	s.mu.Lock()
	s.st.before = b
	s.mu.Unlock()
}
