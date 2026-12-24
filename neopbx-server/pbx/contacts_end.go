package pbx

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

type LoginChange struct {
	DeviceID   string
	Generation int64
	Phase      string
}

var (
	contactKey    = regexp.MustCompile(`^/registrar/contact/([a-z0-9][a-z0-9-]{0,62};@[0-9a-f]{1,64})\s*:`)
	contactTotal  = regexp.MustCompile(`^([0-9]+) results? found\.$`)
	maxContacts   = regexp.MustCompile(`(?m)^\s*max_contacts\s*:\s*([0-9]+)\s*$`)
	errListing    = errors.New("incomplete contact listing")
	errDelete     = errors.New("contact deletion not confirmed")
	errFence      = errors.New("registration setting not confirmed")
	errControl    = errors.New("control unavailable")
	errGeneration = errors.New("login generation not confirmed")
)

func contactKeys(out string, endpoints []string) ([]string, error) {
	want := make(map[string]bool, len(endpoints))
	for _, endpoint := range endpoints {
		want[endpoint] = true
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	trailer := contactTotal.FindStringSubmatch(strings.TrimSpace(lines[len(lines)-1]))
	if trailer == nil || trailer[1] != strconv.Itoa(len(lines)-1) {
		return nil, errListing
	}
	var keys []string
	for _, line := range lines[:len(lines)-1] {
		match := contactKey.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			return nil, errListing
		}
		endpoint, _, _ := strings.Cut(match[1], ";@")
		if want[endpoint] {
			keys = append(keys, match[1])
		}
	}
	return keys, nil
}

func (s *Service) checkRegistration(ctx context.Context, endpoint string, paused bool) error {
	if s.o.Control == nil || !notifyName.MatchString(endpoint) {
		return errControl
	}
	answer, err := s.o.Control.Command(ctx, "pjsip show aor "+endpoint)
	if err != nil {
		return errControl
	}
	match := maxContacts.FindStringSubmatch(answer)
	if match == nil || (match[1] == "0") != paused {
		return errFence
	}
	return nil
}

func (s *Service) registeredKeys(ctx context.Context, endpoints []string) ([]string, error) {
	if s.o.Control == nil {
		return nil, errControl
	}
	listing, err := s.o.Control.Command(ctx, "database show registrar/contact")
	if err != nil {
		return nil, errControl
	}
	return contactKeys(listing, endpoints)
}

func (s *Service) DropContacts(ctx context.Context, endpoints []string) (int, error) {
	for _, endpoint := range endpoints {
		if err := s.checkRegistration(ctx, endpoint, true); err != nil {
			return 0, err
		}
	}
	keys, err := s.registeredKeys(ctx, endpoints)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, key := range keys {
		answer, err := s.o.Control.Command(ctx, "database del registrar/contact "+key)
		if err != nil {
			return removed, errControl
		}
		switch strings.TrimSpace(answer) {
		case "Database entry removed.":
			removed++
		case "Database entry does not exist.":
		default:
			return removed, errDelete
		}
	}
	if len(keys) > 0 {
		left, err := s.registeredKeys(ctx, endpoints)
		if err != nil {
			return removed, err
		}
		if len(left) != 0 {
			return removed, errDelete
		}
	}
	for _, endpoint := range endpoints {
		s.mu.Lock()
		delete(s.st.online, endpoint)
		s.st.contacts.Drop(endpoint)
		s.mu.Unlock()
		if s.o.Live != nil {
			s.o.Live.DeviceRegistered(endpoint, false)
		}
	}
	return removed, nil
}

func (s *Service) advanceLogins(ctx context.Context, model Model) (bool, error) {
	var paused []string
	for _, change := range model.LoginChanges {
		endpoint := astconf.DeviceEndpoint(change.DeviceID)
		switch change.Phase {
		case "retire":
			paused = append(paused, endpoint)
		case "publish":
			if err := s.checkRegistration(ctx, endpoint, false); err != nil {
				return false, err
			}
		default:
			return false, errFence
		}
	}
	if len(paused) > 0 {
		removed, err := s.DropContacts(ctx, paused)
		if err != nil {
			return false, err
		}
		logging.Logf("pbx", "Removed %d contacts for %d retired logins", removed, len(paused))
	}
	if model.AdvanceLogins == nil || model.AdvanceLogins(ctx, model.LoginChanges) != nil {
		return false, errGeneration
	}
	return len(paused) != 0, nil
}

func (s *Service) retryLogins() {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	s.loginBackoff = min(max(time.Second, 2*s.loginBackoff), 30*time.Second)
	s.loginRetry = s.clock.Now().Add(s.loginBackoff)
}

func (s *Service) pendingLogins(count int) {
	s.mu.Lock()
	s.st.loginPending = count
	s.mu.Unlock()
	if count == 0 {
		s.cmu.Lock()
		s.loginRetry, s.loginBackoff = time.Time{}, 0
		s.cmu.Unlock()
	}
}
