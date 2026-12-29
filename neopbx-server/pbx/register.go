package pbx

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// ErrNoRegistration is what RefreshRegistration returns for a trunk
// Asterisk has no outbound registration of: it is off, does not
// register, or its configuration is not applied yet.
var ErrNoRegistration = errors.New("pbx: the trunk has no registration in Asterisk")

// ErrSignInUnderWay is what RefreshRegistration returns while the
// trunk's last sign-in still waits for Asterisk's answer (#1867); the
// error is a SignInUnderWay, which says when to try again.
var ErrSignInUnderWay = errors.New("pbx: a sign-in of the trunk is under way")

// SignInUnderWay is ErrSignInUnderWay with the time until the sign-in
// under way is let go at the latest.
type SignInUnderWay struct{ RetryAfter time.Duration }

func (e SignInUnderWay) Error() string { return ErrSignInUnderWay.Error() }
func (e SignInUnderWay) Unwrap() error { return ErrSignInUnderWay }

// RefreshRegistration has Asterisk send the trunk's REGISTER again now,
// over the control socket, and forget the last state it polled, so the
// next status shows the new answer. resource is the trunk's endpoint
// name, trk-<id>. One sign-in of a trunk goes out at a time. On an
// Asterisk with the sign-in guard's patch (signin.go), it sends nothing
// while the trunk's last sign-in waits for its answer and returns a
// SignInUnderWay.
func (s *Service) RefreshRegistration(ctx context.Context, resource string) error {
	if s == nil {
		return ErrOff
	}
	if s.o.Control == nil {
		return ErrNotRunning
	}
	if !strings.HasPrefix(resource, engine.TrunkEndpointPrefix) || strings.ContainsAny(resource, " \t\r\n\x00") {
		return ErrNoRegistration
	}
	unlock, err := s.lockTrunk(ctx, resource)
	if err != nil {
		return err
	}
	defer unlock()
	guarded := s.signInGuarded(ctx, resource)
	if guarded {
		if err := s.SignInUnderWay(ctx, resource); err != nil {
			return err
		}
	}
	before, err := s.RegistrationNow(ctx, resource)
	if err != nil {
		return err
	}
	// The look right before the send updates the record too: a sign-in
	// that one failed look above did not show still holds the trunk
	if guarded {
		if left := s.signInLeft(resource); left > 0 {
			return SignInUnderWay{RetryAfter: left}
		}
	}
	sent := s.now()
	out, err := s.sendSignIn(ctx, resource)
	if err != nil && !errors.Is(err, errUnanswered) {
		return err
	}
	// Asterisk 24 answers "Unable to retrieve registration <name>" for a
	// name it has no registration of.
	if strings.Contains(out, "Unable to retrieve registration") {
		return ErrNoRegistration
	}
	if guarded {
		// Also one whose answer did not come: it may be under way
		s.keepSignIn(resource, sent, before)
	}
	return err
}

// HoldTrunk marks a trunk (its endpoint name, trk-<id>) as under a
// connection test until release is called: the engine keeps using it
// (trunkDown is false), and the live listener hears that the test runs
// and nothing else of the trunk, so the test's own sign-in shows neither
// as an outage nor in the trunk's history. Holds of the same trunk nest.
func (s *Service) HoldTrunk(resource string) (release func()) {
	if s == nil {
		return func() {}
	}
	s.testMu.Lock()
	if s.testing == nil {
		s.testing = map[string]int{}
	}
	s.testing[resource]++
	first := s.testing[resource] == 1
	s.testMu.Unlock()
	if first && s.o.Live != nil {
		s.o.Live.TrunkTesting(resource, true)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			s.testMu.Lock()
			s.testing[resource]--
			last := s.testing[resource] <= 0
			if last {
				delete(s.testing, resource)
			}
			s.testMu.Unlock()
			if !last {
				return
			}
			if s.o.Live != nil {
				s.o.Live.TrunkTesting(resource, false)
			}
			// What Asterisk says now, the test's answer, goes out as usual.
			s.liveTrunks()
		})
	}
}

// TrunkHeld reports whether a connection test holds a trunk, by its id:
// the engine moves an outside call refused on it to the next trunk.
func (s *Service) TrunkHeld(trunkID string) bool {
	if s == nil {
		return false
	}
	return s.underTest(engine.TrunkEndpointPrefix + trunkID)
}

// underTest reports whether a connection test holds the trunk.
func (s *Service) underTest(resource string) bool {
	s.testMu.Lock()
	defer s.testMu.Unlock()
	return s.testing[resource] > 0
}

// RegistrationLine is one outbound registration as "pjsip show
// registrations" prints it.
type RegistrationLine struct {
	// Known is false when Asterisk has no registration of the name.
	Known bool
	// Status is Registered, Unregistered or Rejected.
	Status string
	// Next is how many seconds remain until Asterisk sends the
	// registration again (negative when it is overdue). Asterisk sets it
	// anew each time it schedules a registration: on an answer, and when
	// it is told to register again.
	Next int
}

// ParseRegistrationLines reads "pjsip show registrations" with the time
// to the next registration: "<name>/<server uri>  <auth>  <status>
// (exp. 3585s)" or "(exp. 5s ago)".
func ParseRegistrationLines(text string) map[string]RegistrationLine {
	out := map[string]RegistrationLine{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		name, _, ok := strings.Cut(f[0], "/")
		if !ok || !strings.HasPrefix(name, engine.TrunkEndpointPrefix) {
			continue
		}
		r := RegistrationLine{Known: true}
		for i, w := range f[1:] {
			switch w {
			case "Registered", "Unregistered", "Rejected":
				r.Status = w
			case "(exp.":
				if i+2 < len(f) {
					n := strings.TrimSuffix(strings.TrimSuffix(f[i+2], ")"), "s")
					if v, err := strconv.Atoi(n); err == nil {
						r.Next = v
						if i+3 < len(f) && strings.HasPrefix(f[i+3], "ago") {
							r.Next = -v
						}
					}
				}
			}
		}
		if r.Status != "" {
			out[name] = r
		}
	}
	return out
}

// RegistrationNow asks Asterisk about one trunk's registration now. Like
// the background poll it keeps the answer for trunkDown and the live
// listener (which hear nothing of a trunk under test).
func (s *Service) RegistrationNow(ctx context.Context, resource string) (RegistrationLine, error) {
	if s == nil {
		return RegistrationLine{}, ErrOff
	}
	if s.o.Control == nil {
		return RegistrationLine{}, ErrNotRunning
	}
	s.regMu.Lock()
	text, err := s.o.Control.Command(ctx, listRegistrations)
	if err != nil {
		s.regMu.Unlock()
		return RegistrationLine{}, err
	}
	m := ParseRegistrations(text)
	s.keepRegistrations(m)
	s.regMu.Unlock()
	s.followSecondServers(m)
	s.liveTrunks()
	lines := ParseRegistrationLines(text)
	s.observeSignIns(lines)
	return lines[resource], nil
}

// Contact is what Asterisk knows of the provider a trunk points at, from
// the qualify OPTIONS it sends: Avail, Unavail, NonQual (not checked) or
// Unknown, and the round trip of the last answer ("" when none).
type Contact struct {
	Known  bool
	Status string
	RTT    string
}

// ParseContactLines reads "pjsip show contacts" with each contact's round
// trip: "Contact:  <aor>/<uri>  <hash>  <status>  <rtt>".
func ParseContactLines(text string) map[string]Contact {
	out := map[string]Contact{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[0] != "Contact:" {
			continue
		}
		aor, _, ok := strings.Cut(f[1], "/")
		if !ok || strings.HasPrefix(aor, "<") {
			continue
		}
		c := Contact{Known: true, Status: f[3]}
		if len(f) > 4 {
			c.RTT = f[4]
		}
		// One answering contact is enough.
		if prev, ok := out[aor]; ok && prev.Status == "Avail" {
			continue
		}
		out[aor] = c
	}
	return out
}

// ContactNow asks Asterisk about the provider of one trunk now.
func (s *Service) ContactNow(ctx context.Context, resource string) (Contact, error) {
	if s == nil {
		return Contact{}, ErrOff
	}
	if s.o.Control == nil {
		return Contact{}, ErrNotRunning
	}
	text, err := s.o.Control.Command(ctx, listContacts)
	if err != nil {
		return Contact{}, err
	}
	return ParseContactLines(text)[resource], nil
}

// Qualify has Asterisk send the trunk's provider an OPTIONS request now;
// ContactNow reads the answer. It changes nothing on the line.
func (s *Service) Qualify(ctx context.Context, resource string) error {
	if s == nil {
		return ErrOff
	}
	if s.o.Control == nil {
		return ErrNotRunning
	}
	if !strings.HasPrefix(resource, engine.TrunkEndpointPrefix) || strings.ContainsAny(resource, " \t\r\n\x00") {
		return ErrNoRegistration
	}
	_, err := s.o.Control.Command(ctx, "pjsip qualify "+resource)
	return err
}

// The limits of WatchRegistration.
const (
	// registrationWatchFor is how long a watch follows a registration at
	// most, registrationWatchEvery the step between two looks.
	registrationWatchFor   = 3 * time.Minute
	registrationWatchEvery = 2 * time.Second
	// registrationOverdue is how far past its time a registration may be
	// before the watch counts it as dropped: Asterisk sends a scheduled
	// registration on time, and "exp." is rounded to the second.
	registrationOverdue = 5 * time.Second
	// registrationUnderWay is the time to the next registration that says
	// Asterisk has its answer and keeps the line going on its own: the
	// provider's expiry, or the retry after a refusal or a timeout. A
	// registration it was told to send waits 1 to 11 seconds.
	registrationUnderWay = 12 * time.Second
	// registrationResends is how often a watch sends a dropped sign-in
	// again, registrationResendGap the least time between two sends.
	registrationResends   = 5
	registrationResendGap = 15 * time.Second
	// registrationRetryAfter is how long the background poll leaves a
	// trunk alone after a watch ended with its sign-in still dropped.
	registrationRetryAfter = 30 * time.Minute
)

// resumeDropped starts a watch (WatchRegistration) for every trunk whose
// sign-in the background poll finds overdue: Asterisk dropped it and
// sends none by itself. So a line whose watch a server restart ended, or
// one dropped at any other time, gets its sign-in back (#923). A refused
// line is left to Asterisk's own retry, and one a watch gave up on is
// left alone for registrationRetryAfter.
func (s *Service) resumeDropped(lines map[string]RegistrationLine) {
	now := s.now()
	for resource, r := range lines {
		if r.Status == "Rejected" || time.Duration(-r.Next)*time.Second <= registrationOverdue {
			continue
		}
		s.testMu.Lock()
		last, gave := s.gaveUp[resource]
		s.testMu.Unlock()
		if gave && now.Sub(last) < registrationRetryAfter {
			continue
		}
		s.WatchRegistration(resource)
	}
}

// watchGaveUp notes that a watch ended with the trunk's sign-in still
// dropped.
func (s *Service) watchGaveUp(resource string) {
	s.testMu.Lock()
	defer s.testMu.Unlock()
	if s.gaveUp == nil {
		s.gaveUp = map[string]time.Time{}
	}
	s.gaveUp[resource] = s.now()
}

// WatchRegistration follows a trunk's registration (its endpoint name,
// trk-<id>) in the background after its sign-in was sent again and no
// answer came yet: a connection test that ended without one, or Register
// again. "pjsip send register" sends an unregister first and the new
// sign-in 1 to 11 seconds later; while the unregister still waits for a
// slow provider's answer, Asterisk drops that sign-in and schedules none,
// so the line would stay unregistered (#898). The watch sends the sign-in
// again whenever the registration is overdue, a few times, until Asterisk
// has the provider's answer (registered, or refused with its own retry
// scheduled) or registrationWatchFor ends. A send waits while the last
// sign-in is under way (RefreshRegistration, signIn), so one that is
// never answered goes again only after signInLimit. Each look updates
// the line's state as the background poll does. One watch runs per
// trunk; the service's end ends it.
func (s *Service) WatchRegistration(resource string) {
	if s == nil || s.o.Control == nil {
		return
	}
	s.testMu.Lock()
	if s.watching == nil {
		s.watching = map[string]bool{}
	}
	if s.watching[resource] {
		s.testMu.Unlock()
		return
	}
	s.watching[resource] = true
	ctx := s.life
	s.testMu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		defer func() {
			s.testMu.Lock()
			delete(s.watching, resource)
			s.testMu.Unlock()
		}()
		s.watchRegistration(ctx, resource, func(d time.Duration) bool {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return false
			case <-t.C:
				return true
			}
		})
	}()
}

// watchRegistration is WatchRegistration's loop; sleep waits a step and
// says false when the watch must end.
func (s *Service) watchRegistration(ctx context.Context, resource string, sleep func(time.Duration) bool) {
	var waited time.Duration
	var lastSend time.Duration
	sends := 0
	for {
		qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		reg, err := s.RegistrationNow(qctx, resource)
		cancel()
		switch {
		case errors.Is(err, ErrNotRunning) || err == nil && !reg.Known:
			// Asterisk is gone, or the line with it: nothing to watch.
			return
		case err != nil:
			// It says nothing of the line: look again
		case time.Duration(reg.Next)*time.Second > registrationUnderWay:
			return
		case time.Duration(-reg.Next)*time.Second > registrationOverdue &&
			(sends == 0 || waited-lastSend >= registrationResendGap):
			if sends == registrationResends {
				logging.Logf("pbx", "WARN: %s is still not registered after %d sign-ins sent again", resource, sends)
				s.watchGaveUp(resource)
				return
			}
			qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := s.RefreshRegistration(qctx, resource)
			cancel()
			switch {
			case errors.Is(err, ErrSignInUnderWay):
				// The last sign-in still waits for its answer: look again
			case errors.Is(err, ErrNotRunning) || errors.Is(err, ErrNoRegistration):
				return
			case err != nil && !errors.Is(err, errUnanswered):
				// Asterisk did not take it: again after the next look
			default:
				sends++
				lastSend = waited
			}
		}
		if waited >= registrationWatchFor {
			if time.Duration(-reg.Next)*time.Second > registrationOverdue {
				s.watchGaveUp(resource)
			}
			return
		}
		if !sleep(registrationWatchEvery) {
			return
		}
		waited += registrationWatchEvery
	}
}

// NewControlOnly is a service that talks to Asterisk only through its
// control socket: the registration, contact and qualify commands, and the
// holds of connection tests. Tools and the tests against a real Asterisk
// use it; it runs no engine and applies no configuration.
func NewControlOnly(c Controller, live LiveListener) *Service {
	return &Service{o: Options{Control: c, Live: live}}
}

// trunkLogin is what a line that signs in sends for it: a change of any of
// it can turn a refusal into a sign-in.
func trunkLogin(t astconf.Trunk) string {
	return strings.Join([]string{t.Username, t.AuthUsername, t.Password, t.Realm, t.ServerUser, t.ClientDomain}, "\x00")
}

// signInAgain is how long a line's sign-in for a new external address waits
// before it tries again while another one is under way.
const signInAgain = 2 * time.Second

// signInNow is RefreshRegistration with a limit of its own.
func (s *Service) signInNow(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return s.RefreshRegistration(ctx, name)
}

// signInNewLogins signs in at once every line the provider refused whose
// login the reload just brought to Asterisk. Asterisk tries a refused
// sign-in again only after five minutes (#922) and does not try earlier
// for a new password: it does that only for a sign-in it gave up on.
// trunks are the lines of the apply. With moved, the server has another
// external address since that reload, and every line that names it signs in
// again: the provider sends its calls to the old one until then.
func (s *Service) signInNewLogins(trunks []astconf.Trunk, moved bool) {
	logins := map[string]string{}
	var send []string
	regs := map[string]string{}
	if m := s.regs.Load(); m != nil {
		regs = *m
	}
	for _, t := range trunks {
		if t.Mode != astconf.TrunkRegister {
			continue
		}
		login := trunkLogin(t)
		logins[t.ID] = login
		old, known := s.logins[t.ID]
		again := moved && !t.IPv6() && !t.NameLocal
		if !again && (!known || old == login) {
			continue
		}
		names := []string{astconf.TrunkEndpoint(t.ID)}
		if t.Second != nil && t.SecondRegisters {
			names = append(names, astconf.SecondRegistration(t.ID))
		}
		for _, name := range names {
			if again || regs[name] == "Rejected" {
				send = append(send, name)
			}
		}
	}
	s.logins = logins
	for _, name := range send {
		if moved {
			s.sendAgain(name, true, "the server has a new external address")
		} else {
			s.sendAgain(name, false, "it has a new login after a refusal")
		}
	}
}

// SignInAgain sends the sign-in of every line once more: another server signed
// in at the same accounts and may have taken their calls.
func (s *Service) SignInAgain() {
	if s == nil || s.o.Control == nil {
		return
	}
	if m := s.regs.Load(); m != nil {
		for name := range *m {
			s.sendAgain(name, true, "another server had signed in with its account")
		}
	}
}

// sendAgain signs a line in again in the background and follows the answer.
// With wait it waits for a sign-in that is under way, which may still be from
// before.
func (s *Service) sendAgain(name string, wait bool, why string) {
	life := s.life
	if life == nil {
		life = context.Background()
	}
	go func() {
		err := s.signInNow(life, name)
		for until := s.now().Add(signInLimit); wait && errors.Is(err, ErrSignInUnderWay) && s.now().Before(until); {
			t := s.clock.NewTimer(signInAgain)
			select {
			case <-life.Done():
				t.Stop()
				return
			case <-t.C():
			}
			err = s.signInNow(life, name)
		}
		if err != nil {
			logging.Logf("pbx", "WARN: %s has to sign in again, as %s, and the sign-in did not go out: %v", name, why, err)
			return
		}
		logging.Logf("pbx", "%s signed in again: %s", name, why)
		s.WatchRegistration(name)
	}()
}
