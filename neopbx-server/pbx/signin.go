package pbx

import (
	"context"
	"regexp"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// One sign-in of a trunk at a time (#1867, P159).
//
// "pjsip send register" sends an unregister first and the REGISTER after
// it. A second one for the same trunk while they are under way can start a
// second unregister at a moment that ends the wait NeoPBX's Asterisk patch
// adds (A2, docker/asterisk/defer-register.patch) too early. So, on an
// Asterisk that has that patch (level LevelSignInGuard and up), the trunk
// takes no other sign-in until Asterisk shows the answer (SignInAnswer) or
// signInLimit has passed. On an older or unknown Asterisk, and while the
// server does not know which Asterisk runs, the guard is off and sign-ins
// go out as before: there the overlapping re-sends of the watch are what
// brings a line at a slow provider back.

// LevelSignInGuard is the first level of NeoPBX's Asterisk build with the
// patch the sign-in guard needs (docs/asterisk-build.md).
const LevelSignInGuard = 1

// LevelBulkRegistration is the first level of NeoPBX's Asterisk build whose
// registrations can stand for a block of numbers (RFC 6140, #211,
// docker/asterisk/bulk-registration.patch).
const LevelBulkRegistration = 2

// LevelRequestLimit is the first level of NeoPBX's Asterisk build that
// limits SIP requests (#409, docker/asterisk/res_pjsip_neopbx_limits.c).
const LevelRequestLimit = 4

// LevelPhonesReturn is the first level of NeoPBX's Asterisk build that sets
// a part of an address's limit of SIP requests aside for its phones that
// register again (#2887). An older one limits them like anybody else there.
const LevelPhonesReturn = 6

// LevelHiddenCallers is the first level of NeoPBX's Asterisk build that
// keeps a caller who withholds their number hidden until the call ends,
// whatever the line sends during it (#2933,
// docker/asterisk/hidden-caller.patch).
const LevelHiddenCallers = 7

// LevelHiddenNumbers is the first level of NeoPBX's Asterisk build that
// keeps a person here who hides their number hidden until the call ends
// (#2936, docker/asterisk/hidden-caller.patch) and refuses to move a line's
// call to a new connection (#2940, docker/asterisk/refuse-replaces.patch).
const LevelHiddenNumbers = 8

// LevelLines is the first level of NeoPBX's Asterisk build that keeps the
// caller ID a line's call went out with until the call ends (#2950), marks
// the refreshes of a hidden call private like its other messages (#2958, both
// docker/asterisk/hidden-caller.patch) and ends a call whose line is gone
// (#2959, docker/asterisk/silent-line.patch).
const LevelLines = 9

// LevelLineConnections is the first level of NeoPBX's Asterisk build that
// takes a line that refuses the connection for one that gives no answer
// (#2975, docker/asterisk/silent-line.patch), and has the function GLOBAL,
// with which the failsafe remembers an emergency call that is up (#2976).
const LevelLineConnections = 10

// LevelNames is the first level of NeoPBX's Asterisk build that sends a
// line's requests to the addresses the server looked up and checked
// (docker/asterisk/res_neopbx_names.c, #2991). An older one asks DNS for the
// lines' names itself.
const LevelNames = 11

// LevelRecorderTime is the first level of NeoPBX's Asterisk build whose
// mixed recordings hold silence while somebody presses a key. Before it the
// file is shorter by as much, and the server cuts it earlier (#2996,
// docker/asterisk/recorder-time.patch).
const LevelRecorderTime = 12

// RecordersKeepTime reports whether the connected Asterisk's mixed recordings
// keep their time while keys are pressed (LevelRecorderTime), false while the
// server does not know which Asterisk runs.
func (s *Service) RecordersKeepTime() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.build.Level >= LevelRecorderTime
}

// LevelAnyStream is the first level of NeoPBX's Asterisk build that keeps a
// web caller's call up while media arrives on any of its streams (#3016,
// docker/asterisk/rtp-timeout-any-stream.patch).
const LevelAnyStream = 13

// LevelLocation is the first level of NeoPBX's Asterisk build that can send a
// location with a call (#2696, res_pjsip_geolocation). With an older one an
// emergency call goes out without it.
const LevelLocation = 14

// LevelLineChecks is the first level of NeoPBX's Asterisk build that asks a line
// that gave no answer again after seconds (#3224, docker/asterisk/line-check.patch).
// With an older one the server has such a line checked (watchDownLines).
const LevelLineChecks = 15

// LevelBlockedEmergency is the first level of NeoPBX's Asterisk build that lets a
// phone at a blocked address reach emergency numbers, when neopbx_limits.conf has
// the section [blocked] (#3205).
const LevelBlockedEmergency = 15

// ExpectedAsteriskLevel is the level of Asterisk build this server
// expects; any other build, older or one that names no build, shows on
// Admin Home and in the event log (AsteriskOutdated).
const ExpectedAsteriskLevel = LevelLineChecks

// AsteriskBuild is which build of Asterisk the server talks to, from the
// build user NeoPBX's build sets: "neopbx level <level> <recipe ref>".
type AsteriskBuild struct {
	// Read is set once the server asked Asterisk.
	Read bool
	// Level is NeoPBX's level of the build; 0 for a stock Asterisk or one
	// of ours from before the level.
	Level int
	// Ref is the recipe's tag, such as 24.0.0-b8bd3c992d89; empty when
	// Level is 0.
	Ref string
	// User is the build user as Asterisk says it.
	User string
}

// Outdated reports whether the build is not the one the server expects:
// an older one, or one that names no build user. Either way the guard
// stays off.
func (b AsteriskBuild) Outdated() bool {
	return b.Read && b.Level < ExpectedAsteriskLevel
}

// replacedBuilds are the recipe tags of builds of the expected level that a later
// one replaced: they can do all this server asks for, and are to be updated all the
// same. A tag not named here, such as one of somebody's own build, is left alone.
var replacedBuilds = map[string]bool{
	"24.0.0-b2ee9753e4bb": true,
	"24.0.0-97e897fb324e": true,
}

// Replaced reports whether the build is one of replacedBuilds and not Outdated.
func (b AsteriskBuild) Replaced() bool {
	return b.Level >= ExpectedAsteriskLevel && replacedBuilds[b.Ref]
}

var buildUserRE = regexp.MustCompile(`built by (.+?) @ `)
var levelRE = regexp.MustCompile(`^neopbx level ([0-9]+) (\S+)$`)

// ParseAsteriskBuild reads the build from "core show version", such as
// "Asterisk 24.0.0 built by neopbx level 1 24.0.0-b8bd3c992d89 @
// neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC".
func ParseAsteriskBuild(version string) AsteriskBuild {
	b := AsteriskBuild{Read: true}
	m := buildUserRE.FindStringSubmatch(version)
	if m == nil {
		return b
	}
	b.User = m[1]
	if l := levelRE.FindStringSubmatch(b.User); l != nil {
		if n, err := strconv.Atoi(l[1]); err == nil {
			b.Level, b.Ref = n, l[2]
		}
	}
	return b
}

// AsteriskBuild returns the build of the running Asterisk, asking it with
// "core show version" the first time after each connect.
func (s *Service) AsteriskBuild(ctx context.Context) (AsteriskBuild, error) {
	if s == nil || s.o.Control == nil {
		return AsteriskBuild{}, ErrNotRunning
	}
	s.mu.Lock()
	b := s.st.build
	s.mu.Unlock()
	if b.Read {
		return b, nil
	}
	out, err := s.o.Control.Command(ctx, showVersion)
	if err != nil {
		return AsteriskBuild{}, err
	}
	b = ParseAsteriskBuild(out)
	s.mu.Lock()
	s.st.build = b
	s.mu.Unlock()
	return b, nil
}

// readBuild reads the build of the Asterisk that just connected, which may
// be another one than before, and says an older build than the server
// expects in its log and, once per start, through Options.Outdated.
func (s *Service) readBuild(ctx context.Context) {
	s.mu.Lock()
	s.st.build = AsteriskBuild{}
	s.mu.Unlock()
	b, err := s.AsteriskBuild(ctx)
	if err != nil {
		logging.Logf("pbx", "WARN: Asterisk did not say which build it is: %v", err)
		return
	}
	if !b.Outdated() && !b.Replaced() {
		return
	}
	s.mu.Lock()
	said := s.outdatedSaid
	s.outdatedSaid = true
	s.mu.Unlock()
	if b.Replaced() {
		logging.Logf("pbx", "WARN: a later build of Asterisk replaced this one (%s); update it at a moment without calls", b.Ref)
	} else if b.User == "" {
		logging.Logf("pbx", "WARN: Asterisk did not name its build, so it is not the build this server expects (level %d) and the sign-in guard is off; update NeoPBX at a moment without calls, and if the Asterisk image is pinned, remove the pin", ExpectedAsteriskLevel)
	} else {
		logging.Logf("pbx", "WARN: Asterisk is not the build this server expects (level %d, %q; expected level %d); update NeoPBX at a moment without calls, and if the Asterisk image is pinned, remove the pin", b.Level, b.User, ExpectedAsteriskLevel)
	}
	if !said && s.o.Outdated != nil {
		s.o.Outdated(b)
	}
}

// signInGuarded reports whether the running Asterisk has the patch the
// sign-in guard needs. A build that cannot be read counts as older, unless a
// sign-in of the trunk that went out with the guard still waits for its answer.
func (s *Service) signInGuarded(ctx context.Context, resource string) bool {
	b, err := s.AsteriskBuild(ctx)
	if err != nil {
		return s.signInLeft(resource) > 0
	}
	return b.Level >= LevelSignInGuard
}

// signInLimit is how long a sign-in holds the trunk at most: longer than
// the 64 seconds Asterisk's patch waits for an unregister's final answer
// before it registers anyway.
const signInLimit = 70 * time.Second

// answerMargin is how far past the earliest deadline seen the next
// registration must move to count as an answer: "exp." is rounded to the
// second, and two looks a second apart may differ by one.
const answerMargin = 2 * time.Second

// SignInAnswer tells the answer to a sign-in sent with "pjsip send
// register" from what Asterisk shows afterwards. Asterisk drops the
// registration first (Unregistered), then registers again: a change of
// the state since the send, ending in Registered or Rejected, is the
// answer. When no look saw the short drop, or the line was Unregistered or
// Rejected already, the time of the next registration tells: Asterisk sets
// it on each answer (the provider's expiry, or the retry after a refusal),
// later than the 1 to 11 seconds it waits before it sends a new sign-in
// (registrationUnderWay). The connection test and the guard both use it.
type SignInAnswer struct {
	sent     time.Time
	prev     RegistrationLine
	changed  bool
	low      time.Time
	answered bool
}

// NewSignInAnswer starts from what Asterisk showed right before the send.
func NewSignInAnswer(sent time.Time, before RegistrationLine) *SignInAnswer {
	return &SignInAnswer{sent: sent, prev: before, low: sent.Add(time.Duration(before.Next) * time.Second)}
}

// Look takes what Asterisk shows at at and reports whether the answer is
// in. A registration Asterisk no longer knows tells nothing.
func (a *SignInAnswer) Look(at time.Time, r RegistrationLine) bool {
	if !r.Known {
		return a.answered
	}
	if r.Status != a.prev.Status {
		a.changed = true
	}
	a.prev = r
	next := at.Add(time.Duration(r.Next) * time.Second)
	final := r.Status == "Registered" || r.Status == "Rejected"
	moved := next.After(a.low.Add(answerMargin)) && next.After(a.sent.Add(registrationUnderWay))
	if next.Before(a.low) {
		a.low = next
	}
	if final && (a.changed || moved) {
		a.answered = true
	}
	return a.answered
}

// Answered reports whether a look saw the answer.
func (a *SignInAnswer) Answered() bool { return a.answered }

// signIn is a sign-in under way: its answer, or the trunk gone from
// Asterisk.
type signIn struct {
	answer *SignInAnswer
	gone   bool
}

// now is the service's time.
func (s *Service) now() time.Time {
	if s.clock == nil {
		return time.Now()
	}
	return s.clock.Now()
}

// observeSignIns takes a look at every sign-in under way.
func (s *Service) observeSignIns(lines map[string]RegistrationLine) {
	at := s.now()
	s.signMu.Lock()
	defer s.signMu.Unlock()
	for resource, in := range s.signIns {
		r := lines[resource]
		if !r.Known {
			in.gone = true
			continue
		}
		in.answer.Look(at, r)
	}
}

// signInLeft is how long the trunk's sign-in under way still holds it,
// 0 when there is none; one that was answered, whose trunk is gone, or
// that ran out is let go.
func (s *Service) signInLeft(resource string) time.Duration {
	s.signMu.Lock()
	defer s.signMu.Unlock()
	in := s.signIns[resource]
	if in == nil {
		return 0
	}
	left := signInLimit - s.now().Sub(in.answer.sent)
	if in.gone || in.answer.answered || left <= 0 {
		delete(s.signIns, resource)
		return 0
	}
	return left
}

// SignInUnderWay returns a SignInUnderWay while the trunk's last sign-in
// still waits for its answer, nil otherwise. It takes a fresh look first;
// when the look fails, the sign-in counts as still under way. On an
// Asterisk without the guard nothing holds the trunk, also not a record
// left from the Asterisk before.
func (s *Service) SignInUnderWay(ctx context.Context, resource string) error {
	if s == nil || s.o.Control == nil {
		return nil
	}
	if !s.signInGuarded(ctx, resource) {
		s.dropSignIn(resource)
		return nil
	}
	left := s.signInLeft(resource)
	if left == 0 {
		return nil
	}
	if _, err := s.RegistrationNow(ctx, resource); err != nil {
		return SignInUnderWay{RetryAfter: left}
	}
	if left := s.signInLeft(resource); left > 0 {
		return SignInUnderWay{RetryAfter: left}
	}
	return nil
}

// lockTrunk lets one sign-in of a trunk through at a time; another trunk
// does not wait for it. A request whose context ends while it waits gets
// a SignInUnderWay: the other sign-in of the trunk is going out.
func (s *Service) lockTrunk(ctx context.Context, resource string) (unlock func(), err error) {
	s.signMu.Lock()
	if s.trunkLocks == nil {
		s.trunkLocks = map[string]chan struct{}{}
	}
	ch := s.trunkLocks[resource]
	if ch == nil {
		ch = make(chan struct{}, 1)
		s.trunkLocks[resource] = ch
	}
	s.signMu.Unlock()
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		left := s.signInLeft(resource)
		if left == 0 {
			left = time.Second
		}
		return nil, SignInUnderWay{RetryAfter: left}
	}
}

// dropSignIn forgets the trunk's sign-in under way.
func (s *Service) dropSignIn(resource string) {
	s.signMu.Lock()
	defer s.signMu.Unlock()
	delete(s.signIns, resource)
}

// keepSignIn records a sign-in that went out at sent, after before.
func (s *Service) keepSignIn(resource string, sent time.Time, before RegistrationLine) {
	s.signMu.Lock()
	defer s.signMu.Unlock()
	if s.signIns == nil {
		s.signIns = map[string]*signIn{}
	}
	s.signIns[resource] = &signIn{answer: NewSignInAnswer(sent, before)}
}

// sendSignIn is the only code that sends a sign-in by command
// (TestOnlyRefreshRegistrationSendsASignIn).
func (s *Service) sendSignIn(ctx context.Context, resource string) (string, error) {
	return s.o.Control.Command(ctx, "pjsip send register "+resource)
}

// AsteriskOutdated returns the build of the connected Asterisk when it is
// not the one the server expects (Admin Home's notice), ok false otherwise
// or while the server is not connected or has not read it yet.
func (s *Service) AsteriskOutdated() (b AsteriskBuild, ok bool) {
	if s == nil {
		return AsteriskBuild{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.st.connected || !s.st.build.Outdated() {
		return AsteriskBuild{}, false
	}
	return s.st.build, true
}

// AsteriskReplaced returns the build of the connected Asterisk when a later one of
// the same level replaced it (AsteriskBuild.Replaced).
func (s *Service) AsteriskReplaced() (b AsteriskBuild, ok bool) {
	if s == nil {
		return AsteriskBuild{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.build, s.st.connected && s.st.build.Replaced()
}
