package pbx

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Which phones are there after a connect (#3064). Asterisk brings the
// registrations back from its database when it starts, says nothing of them,
// and calls each phone offline until it answered an OPTIONS. So the server
// reads the contacts at once, takes a phone with an unchecked one for
// registered, and has Asterisk check those, spread over time.

const (
	// checkBurst contacts are checked every checkEvery: 1000 phones in ten
	// seconds.
	checkBurst = 10
	checkEvery = 100 * time.Millisecond
	// checkAgain is when the server looks whether every check came back;
	// Asterisk gives up on a phone after 3 seconds (qualify_timeout).
	checkAgain  = 5 * time.Second
	checkRounds = 3
	// listAgain is the wait after a list that failed, such as from an
	// Asterisk that has not loaded its SIP part yet.
	listAgain = time.Second
)

var errNoContactList = errors.New("asterisk printed no list of contacts")

// ParseContactList reads "pjsip show contacts" with the hash that names each
// contact: "Contact:  <aor>/<uri>  <hash>  <status>  <rtt>".
func ParseContactList(text string) ([]asterisk.ListedContact, error) {
	if !strings.Contains(text, "Contact:") && !strings.Contains(text, "No objects found") {
		return nil, errNoContactList
	}
	var out []asterisk.ListedContact
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 || f[0] != "Contact:" || strings.HasPrefix(f[1], "<") {
			continue
		}
		aor, _, _ := strings.Cut(f[1], "/")
		c := asterisk.ListedContact{Resource: aor, Key: f[len(f)-3], Status: asterisk.ContactUnknown}
		switch f[len(f)-2] {
		case "Avail":
			c.Status = asterisk.ContactReachable
		case "Unavail":
			c.Status = asterisk.ContactUnreachable
		case "NonQual":
			c.Status = asterisk.ContactNonQualified
		}
		out = append(out, c)
	}
	return out, nil
}

// watchContacts learns the contacts after every connect until ctx ends. A new
// connect ends the work for the one before.
func (s *Service) watchContacts(ctx context.Context) {
	stop := func() {}
	defer func() { stop() }()
	for {
		select {
		case <-ctx.Done():
			return
		case conn := <-s.contactsDue:
			stop()
			one, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			stop = func() { cancel(); <-done }
			go func() {
				defer close(done)
				if s.learnContacts(one, conn) {
					s.checkContacts(one, conn)
				}
			}()
		}
	}
}

// learnContacts reads the contacts and passes them to everybody who follows
// the events. Without the control socket, or until it answers, only the
// phones Asterisk calls online are known.
func (s *Service) learnContacts(ctx context.Context, conn int) bool {
	for try := 0; s.sameConnection(conn); try++ {
		err := ErrNotRunning
		if s.o.Control != nil {
			var text string
			var list []asterisk.ListedContact
			cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			text, err = s.o.Control.Command(cctx, "pjsip show contacts")
			cancel()
			if err == nil {
				list, err = ParseContactList(text)
			}
			if err == nil {
				s.tap.tell(ctx, conn, asterisk.ContactsListed{At: asterisk.At{At: s.clock.Now()}, Contacts: list})
				return true
			}
		}
		if try == 0 {
			if s.o.Control != nil {
				logging.Logf("pbx", "WARN: Asterisk did not list its contacts, asking again: %v", err)
			}
			s.tap.tell(ctx, conn, asterisk.ContactsListed{At: asterisk.At{At: s.clock.Now()}, Contacts: s.onlineEndpoints(ctx), Failed: true})
		}
		if s.o.Control == nil || !s.wait(ctx, listAgain) {
			return false
		}
	}
	return false
}

// onlineEndpoints asks for each device's endpoint.
func (s *Service) onlineEndpoints(ctx context.Context) []asterisk.ListedContact {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out []asterisk.ListedContact
	for _, r := range s.dir.resources() {
		if ep, err := s.o.Link.Endpoint(ctx, "PJSIP", r); err == nil && ep.State == asterisk.EndpointOnline {
			out = append(out, asterisk.ListedContact{Resource: r, Status: asterisk.ContactReachable})
		}
	}
	return out
}

// checkContacts has Asterisk check the phones it has not checked yet.
// Asterisk does so by itself too, later when its configuration is from before
// max_initial_qualify_time; whom it reached meanwhile is left out.
func (s *Service) checkContacts(ctx context.Context, conn int) {
	for range checkRounds {
		sent := 0
		for _, r := range s.uncheckedDevices() {
			if !s.sameConnection(conn) {
				return
			}
			s.mu.Lock()
			due := s.st.contacts.Unchecked(r)
			s.mu.Unlock()
			if !due {
				continue
			}
			if sent > 0 && sent%checkBurst == 0 && !s.wait(ctx, checkEvery) {
				return
			}
			sent++
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_, err := s.o.Control.Command(cctx, "pjsip qualify "+r)
			cancel()
			if err != nil {
				if ctx.Err() == nil {
					logging.Logf("pbx", "WARN: Asterisk did not check %s: %v", r, err)
				}
				break
			}
		}
		if sent == 0 || !s.wait(ctx, checkAgain) {
			return
		}
	}
}

// uncheckedDevices are the endpoints of the devices with an unchecked contact.
func (s *Service) uncheckedDevices() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.DeleteFunc(s.st.contacts.AllUnchecked(), func(r string) bool { return !strings.HasPrefix(r, engine.EndpointPrefix) })
	slices.Sort(out)
	return out
}

func (s *Service) sameConnection(conn int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.connected && s.st.connection == conn
}

// wait waits for d and reports false when ctx ended first.
func (s *Service) wait(ctx context.Context, d time.Duration) bool {
	t := s.clock.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C():
		return true
	}
}

// takeContacts takes the list after a connect. What an event told since then
// is newer and stays.
func (s *Service) takeContacts(ev asterisk.ContactsListed) {
	s.mu.Lock()
	if !ev.Failed {
		s.st.contacts.List(ev.Contacts)
	}
	maps.DeleteFunc(s.st.online, func(r string, _ bool) bool { return !s.st.heard[r] })
	for _, c := range ev.Contacts {
		if c.Status == asterisk.ContactReachable && strings.HasPrefix(c.Resource, engine.EndpointPrefix) && !s.st.heard[c.Resource] {
			s.st.online[c.Resource] = true
		}
	}
	s.st.devicesKnown = true
	registered := s.registeredLocked()
	s.mu.Unlock()
	s.liveDevices(registered)
}

// noteContact takes a contact's change. The endpoint's own event says nothing
// when a phone Asterisk had not checked turns out to be gone.
func (s *Service) noteContact(e asterisk.ContactStatusChange) {
	r := e.Endpoint.Resource
	if e.Endpoint.Tech != "PJSIP" || !strings.HasPrefix(r, engine.EndpointPrefix) {
		return
	}
	s.mu.Lock()
	before := s.registered(r)
	s.st.contacts.Note(e)
	now := s.registered(r)
	s.mu.Unlock()
	if before != now && s.o.Live != nil {
		s.o.Live.DeviceRegistered(r, now)
	}
}

// registered reports whether a device's endpoint is registered: online, or
// with a contact Asterisk has not checked yet. Called with s.mu held.
func (s *Service) registered(resource string) bool {
	return s.st.online[resource] || s.st.contacts.Unchecked(resource)
}

// registeredLocked are the endpoints registered is true for. Called with s.mu
// held.
func (s *Service) registeredLocked() map[string]bool {
	out := map[string]bool{}
	for r, on := range s.st.online {
		if on {
			out[r] = true
		}
	}
	for _, r := range s.st.contacts.AllUnchecked() {
		if strings.HasPrefix(r, engine.EndpointPrefix) {
			out[r] = true
		}
	}
	return out
}

// DevicesKnown is false from a connect until the server knows which devices
// are registered: OnlineDevices is not to be shown meanwhile.
func (s *Service) DevicesKnown() bool {
	if s == nil {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.st.connected || s.st.devicesKnown
}
