package pbx

import (
	"cmp"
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
	// listAgain is the wait after a list that failed: an Asterisk that
	// starts may not have loaded its SIP part yet. After listGiveUp the
	// server goes on without the list, and the wait doubles up to
	// listAgainMax.
	listAgain    = time.Second
	listGiveUp   = 5 * time.Second
	listAgainMax = 5 * time.Minute
	// listTold is how often the log says that the list still fails.
	listTold = time.Hour
	// backFor is how long the server looks after an app that is back: a
	// check of Asterisk's that began before may still run out (qualify_timeout,
	// 3 seconds). One Asterisk calls unreachable is checked backAsks times: at
	// once, after backAgain, since its app may need a moment, and after backLast,
	// when no check that was lost can run out any more and call an app that
	// answered since unreachable again. All that lies within engine.MoveWait.
	backFor   = 4 * time.Second
	backAgain = time.Second
	backLast  = 3200 * time.Millisecond
	backAsks  = 3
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
// the events. When the list keeps failing, or without the control socket, only
// the phones Asterisk calls online are known, and what the events tell; a list
// that comes later is still taken.
func (s *Service) learnContacts(ctx context.Context, conn int) bool {
	began, pause := s.clock.Now(), listAgain
	var told time.Time
	for s.sameConnection(conn) {
		list, err := s.listContacts(ctx)
		if err == nil {
			s.tap.tell(ctx, conn, asterisk.ContactsListed{At: asterisk.At{At: s.clock.Now()}, Contacts: list})
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		now := s.clock.Now()
		if s.o.Control == nil || now.Sub(began) >= listGiveUp {
			if told.IsZero() {
				s.tap.tell(ctx, conn, asterisk.ContactsListed{At: asterisk.At{At: now}, Contacts: s.onlineEndpoints(ctx), Failed: true})
			}
			if s.o.Control == nil {
				return false
			}
			if told.IsZero() || now.Sub(told) >= listTold {
				told = now
				logging.Logf("pbx", "WARN: Asterisk does not list its contacts: calls to a phone it has not checked since its start may not ring: %v", err)
			}
			pause = min(2*pause, listAgainMax)
		}
		if !s.wait(ctx, pause) {
			return false
		}
	}
	return false
}

func (s *Service) listContacts(ctx context.Context) ([]asterisk.ListedContact, error) {
	if s.o.Control == nil {
		return nil, ErrNotRunning
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	text, err := s.o.Control.Command(ctx, listContacts)
	if err != nil {
		return nil, err
	}
	return ParseContactList(text)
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
		sent, ok := s.askDevices(ctx, conn, s.uncheckedDevices(), (*asterisk.Contacts).Unchecked)
		if !ok || sent == 0 || !s.wait(ctx, checkAgain) {
			return
		}
	}
}

// askDevices has Asterisk send an OPTIONS to the devices that are still due,
// spread over time. It returns how many it asked, and false once the
// connection is another one.
func (s *Service) askDevices(ctx context.Context, conn int, devices []string, due func(*asterisk.Contacts, string) bool) (sent int, ok bool) {
	for _, r := range devices {
		if !s.sameConnection(conn) {
			return sent, false
		}
		s.mu.Lock()
		still := due(&s.st.contacts, r)
		s.mu.Unlock()
		if !still {
			continue
		}
		if sent > 0 && sent%checkBurst == 0 && !s.wait(ctx, checkEvery) {
			return sent, false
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
	return sent, true
}

// CheckDevices has Asterisk ask the devices it did not reach ("dev-5") once
// more: their way was away and is back, and Asterisk's own next round is up to
// a minute off. It looks again for those Asterisk asked just before.
func (s *Service) CheckDevices(ctx context.Context, devices []string) {
	if s == nil || s.o.Control == nil {
		return
	}
	for range checkRounds {
		s.mu.Lock()
		conn, ready := s.st.connection, s.st.connected && s.st.contacts.Listed()
		s.mu.Unlock()
		if ready {
			s.askDevices(ctx, conn, devices, (*asterisk.Contacts).Unreached)
		}
		if !s.wait(ctx, checkAgain) {
			return
		}
	}
}

// backDevice is an app that attached its socket again.
type backDevice struct {
	until, next time.Time
	asked       int
	// seen: its first look is over (looksAt)
	seen bool
}

// DeviceBack says that the device's app has its socket again (package sipws).
// When Asterisk's check, once a minute, fell into the time the app was away,
// say while the server restarted and the SIP keeper held its connection,
// Asterisk calls the app unreachable and refuses to dial it until the next
// check, also after a REGISTER, which only refreshes the contact it has (#3247).
// So Asterisk is asked to check such an app now. Many apps come back at once
// after a restart: they are checked at the pace of checkContacts.
func (s *Service) DeviceBack(deviceID string) {
	if s == nil {
		return
	}
	s.eng.DeviceBack(deviceID)
	if s.o.Control == nil {
		s.looksAt(deviceID)
		return
	}
	now := s.clock.Now()
	s.mu.Lock()
	if s.st.back == nil {
		s.st.back = map[string]*backDevice{}
	}
	s.st.back[engine.EndpointPrefix+deviceID] = &backDevice{until: now.Add(backFor), next: now}
	s.mu.Unlock()
	select {
	case s.backDue <- struct{}{}:
	default:
	}
}

// looksAt says that Asterisk is asked about an app that is back, or needs not
// be: from now on it has engine.MoveWait to answer. Many apps wait for their
// turn before (backNow).
func (s *Service) looksAt(deviceID string) {
	s.eng.DeviceChecked(deviceID)
	r, until := engine.EndpointPrefix+deviceID, s.clock.Now().Add(engine.MoveWait)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.kept[r]; ok {
		s.st.kept[r] = until
	}
}

// keptAsk is how long the SIP keeper has to say what it holds; keptEvery is
// how often the server looks whether the wait for an app is over.
const (
	keptAsk   = time.Second
	keptEvery = time.Second
)

// keepDevices asks the SIP keeper which apps it kept over the server's restart.
// They count as registered, and calls to them wait (engine.KeepDevices), also
// when Asterisk calls them unreachable, until they are back or the keeper gives
// them up (#3247).
func (s *Service) keepDevices(ctx context.Context) {
	if s.o.Kept == nil {
		return
	}
	actx, cancel := context.WithTimeout(ctx, keptAsk)
	kept := s.o.Kept(actx)
	cancel()
	if len(kept) == 0 {
		return
	}
	if s.eng.KeepDevices(ctx, kept) != nil {
		return // the server stops
	}
	now := s.clock.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.kept = map[string]time.Time{}
	for id, d := range kept {
		s.st.kept[engine.EndpointPrefix+id] = now.Add(d)
	}
	logging.Logf("pbx", "the SIP keeper holds %d apps that are not back yet; calls wait for them", len(kept))
}

// watchKept ends the wait for the apps that are not back in time.
func (s *Service) watchKept(ctx context.Context) {
	for {
		var gone []string
		s.mu.Lock()
		now := s.clock.Now()
		for r, until := range s.st.kept {
			if now.Before(until) {
				continue
			}
			before := s.registered(r)
			delete(s.st.kept, r)
			if before && !s.registered(r) {
				gone = append(gone, r)
			}
		}
		left := len(s.st.kept)
		s.mu.Unlock()
		if s.o.Live != nil {
			for _, r := range gone {
				s.o.Live.DeviceRegistered(r, false)
			}
		}
		if left == 0 || !s.wait(ctx, keptEvery) {
			return
		}
	}
}

// watchBack checks the devices of DeviceBack until ctx ends.
func (s *Service) watchBack(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.backDue:
		}
		told := false
		for {
			seen, due, more := s.backNow()
			for _, id := range seen {
				s.looksAt(id)
			}
			for _, r := range due {
				s.askedBack(r)
				cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				_, err := s.o.Control.Command(cctx, "pjsip qualify "+r)
				cancel()
				if err != nil {
					// The others would fail too, and so many lines help nobody
					if ctx.Err() == nil && !told {
						logging.Logf("pbx", "WARN: Asterisk did not check %s, whose app is back: %v", r, err)
						told = true
					}
					break
				}
			}
			if !more {
				break
			}
			if !s.wait(ctx, checkEvery) {
				return
			}
		}
	}
}

// askedBack counts a check of a device that is back.
func (s *Service) askedBack(r string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.st.back[r]
	if d == nil {
		return
	}
	d.asked++
	pause, now := backAgain, s.clock.Now()
	if d.asked == backAsks-1 {
		pause = backLast
	}
	d.next, d.until = now.Add(pause), now.Add(backFor)
}

// backNow are up to checkBurst devices Asterisk is to check now, those that wait
// longest first, the devices (without the prefix) whose first look this is, and
// whether any is still looked after.
func (s *Service) backNow() (seen, due []string, more bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock.Now()
	if !s.st.connected || !s.st.contacts.Listed() {
		// Who is unreachable is not known yet: the time counts from then.
		for _, d := range s.st.back {
			d.until = now.Add(backFor)
		}
		return nil, nil, len(s.st.back) > 0
	}
	for r, d := range s.st.back {
		ask := d.asked < backAsks && (s.st.contacts.Unreachable(r) || s.st.contacts.Unsure(r) && !s.st.online[r])
		if !ask && !d.seen {
			d.seen, seen = true, append(seen, strings.TrimPrefix(r, engine.EndpointPrefix))
		}
		switch {
		case ask && !now.Before(d.next):
			due = append(due, r)
		case !ask && !now.Before(d.until):
			delete(s.st.back, r)
		}
	}
	slices.SortFunc(due, func(a, b string) int {
		return cmp.Or(s.st.back[a].next.Compare(s.st.back[b].next), strings.Compare(a, b))
	})
	due = due[:min(len(due), checkBurst)]
	for _, r := range due {
		if d := s.st.back[r]; !d.seen {
			d.seen, seen = true, append(seen, strings.TrimPrefix(r, engine.EndpointPrefix))
		}
	}
	return seen, due, len(s.st.back) > 0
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
	if ev.Failed {
		s.st.contacts.Fail(ev.Contacts)
	} else {
		s.st.contacts.List(ev.Contacts)
	}
	maps.DeleteFunc(s.st.online, func(r string, _ bool) bool { return !s.st.heard[r] })
	for _, c := range ev.Contacts {
		if c.Status == asterisk.ContactReachable && strings.HasPrefix(c.Resource, engine.EndpointPrefix) && !s.st.heard[c.Resource] {
			s.st.online[c.Resource] = true
			delete(s.st.away, c.Resource)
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
	if e.Endpoint.Tech == "PJSIP" && strings.HasPrefix(r, engine.TrunkEndpointPrefix) {
		// For watchDownLines, once a contact: Asterisk tells its change for each
		// endpoint that shares it, and the line's own has its address of record
		if e.Contact.AOR != "" && e.Contact.AOR != r {
			return
		}
		s.mu.Lock()
		s.st.contacts.Note(e)
		s.mu.Unlock()
	}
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

// Refused reports whether Asterisk refuses to dial a device: its app did not
// answer the last check.
func (s *Service) Refused(deviceID string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.contacts.Refused(engine.EndpointPrefix + deviceID)
}

// registered reports whether a device's endpoint is registered: online, with a
// contact Asterisk has not checked yet, or with an app that is not back from the
// server's restart. Called with s.mu held.
func (s *Service) registered(resource string) bool {
	return s.st.online[resource] || s.st.contacts.Unchecked(resource) || s.keptAway(resource)
}

// keptAway reports whether Asterisk calls a device unreachable, or may, only
// because the server restarted: the SIP keeper holds its connection. Called with
// s.mu held.
func (s *Service) keptAway(resource string) bool {
	_, kept := s.st.kept[resource]
	return kept && (s.st.contacts.Refused(resource) || s.st.contacts.Unsure(resource))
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
	for r := range s.st.kept {
		if s.keptAway(r) {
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
