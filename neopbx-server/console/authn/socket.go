package authn

import (
	"context"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/allowfrom"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// SocketSession is the browser session behind a long-lived socket that
// must end with it, such as the web caller's SIP socket. Socket upgrades
// skip the pipeline, so SessionOfSocket runs its checks itself.
type SocketSession struct {
	AccountID int64
	SessionID int64
	App       *appsession.Session
	// ip is the address the socket came from, for the allow list.
	ip string
	// cookie is the session's token, to look the session up again.
	cookie string
	// Ending is the only device the session still carries, after its person
	// signed out during an emergency call of it; "" for any other session.
	Ending string
}

// Why SessionOfSocket refuses a socket.
const (
	SocketSignedOut         = "signed_out"          // no session, or it ended
	SocketImpersonating     = "impersonating"       // signed in as someone else
	SocketMustEnrol         = "must_enrol"          // a second factor must be set up first
	SocketAddressNotAllowed = "address_not_allowed" // outside the console's allow list
	SocketUnavailable       = "unavailable"         // the store did not answer
)

// SessionOfSocket returns the session of a socket upgrade: the session
// cookie of an active session of an active account, from an address the
// console's allow list takes. A session that signs in as someone else is
// refused, and so is one that must enrol a second factor first. One whose
// person signed out during an emergency call comes with the device it may
// still open (Ending); only the phone socket asks here. reason is
// one of the Socket* words when ok is false.
func (s *Service) SessionOfSocket(r *http.Request) (ss SocketSession, reason string, ok bool) {
	ctx := r.Context()
	if token, app := appsession.AccessToken(r); app {
		ip := s.socketIP(r)
		p, reason := s.openAppSocket(r, token, ip)
		if p == nil {
			return ss, reason, false
		}
		return SocketSession{AccountID: p.Account.ID, App: p.App, ip: ip}, "", true
	}
	cookie := session.FromRequest(r)
	if cookie == "" {
		return SocketSession{}, SocketSignedOut, false
	}
	set, err := s.Settings(ctx)
	if err != nil {
		logging.Logf("authn", "ERROR: read the sign-in settings: %v", err)
		return SocketSession{}, SocketUnavailable, false
	}
	ip := httpx.SocketIP(r)
	if s.cfg != nil {
		ip = s.cfg.TrustProxy.ClientIP(r)
	}
	if !allowfrom.Allowed(set.AllowFrom, ip) {
		return SocketSession{}, SocketAddressNotAllowed, false
	}
	sess, state, err := s.sessions.Peek(ctx, cookie, set.Session)
	if err != nil {
		logging.Logf("authn", "ERROR: %v", err)
		return SocketSession{}, SocketUnavailable, false
	}
	if state != session.Active && state != session.Ending {
		return SocketSession{}, SocketSignedOut, false
	}
	a, found, err := GetAccount(ctx, s.db, sess.AccountID)
	if err != nil {
		logging.Logf("authn", "ERROR: read account %d: %v", sess.AccountID, err)
		return SocketSession{}, SocketUnavailable, false
	}
	if !found {
		return SocketSession{}, SocketSignedOut, false
	}
	if usable, err := s.Usable(ctx, a); err != nil {
		logging.Logf("authn", "ERROR: %v", err)
		return SocketSession{}, SocketUnavailable, false
	} else if !usable {
		return SocketSession{}, SocketSignedOut, false
	}
	if sess.Impersonating != 0 && s.now().Before(sess.ImpersonateEnd) {
		return SocketSession{}, SocketImpersonating, false
	}
	if sess.MustEnrol && a.SecondFactor == "" {
		return SocketSession{}, SocketMustEnrol, false
	}
	return SocketSession{AccountID: a.ID, SessionID: sess.ID, ip: ip, cookie: cookie, Ending: sess.EndingDevice}, "", true
}

// SocketSessionActive reports whether the session behind a socket still
// counts: it was not signed out, did not run out, its account is still
// active, the console's allow list still takes its address, and it did not
// start to sign in as someone else. An open socket is activity, so the
// session is touched: a long call does not end the session for being idle.
// The absolute end of a session still applies.
// A store that does not answer counts as active; the next check decides.
func (s *Service) SocketSessionActive(ctx context.Context, ss SocketSession) bool {
	set, err := s.Settings(ctx)
	if err != nil {
		return true
	}
	if !allowfrom.Allowed(set.AllowFrom, ss.ip) {
		return false
	}
	if ss.App != nil {
		active, err := s.apps.Active(ctx, *ss.App)
		if err != nil {
			return true
		}
		return active && s.appAccountUsable(ctx, ss.App.AccountID)
	}
	sess, state, err := s.sessions.Peek(ctx, ss.cookie, set.Session)
	if err != nil {
		return true
	}
	if state == session.Ending && sess.ID == ss.SessionID {
		// Signed out but for the emergency call, for which the socket stays
		// by itself (sipws); it must not end for being idle meanwhile
		if err := s.sessions.Touch(ctx, sess); err != nil {
			logging.Logf("authn", "WARN: record activity: %v", err)
		}
		return false
	}
	if state != session.Active || sess.ID != ss.SessionID {
		return false
	}
	if sess.Impersonating != 0 && s.now().Before(sess.ImpersonateEnd) {
		return false
	}
	a, found, err := GetAccount(ctx, s.db, sess.AccountID)
	if err != nil {
		return true
	}
	if !found || a.ID != ss.AccountID {
		return false
	}
	if usable, err := s.Usable(ctx, a); err != nil {
		return true
	} else if !usable {
		return false
	}
	if err := s.sessions.Touch(ctx, sess); err != nil {
		logging.Logf("authn", "WARN: record activity: %v", err)
	}
	return true
}

// EndingSession is a browser session whose person signed out during an
// emergency call: Device is on that call, At when they signed out.
type EndingSession struct {
	SocketSession
	Device string
	At     time.Time
}

// EndingSessions lists the sessions that wait for the end of an emergency
// call.
func (s *Service) EndingSessions(ctx context.Context) ([]EndingSession, error) {
	list, err := s.sessions.ListEnding(ctx)
	out := make([]EndingSession, 0, len(list))
	for _, x := range list {
		out = append(out, EndingSession{SocketSession: SocketSession{AccountID: x.AccountID, SessionID: x.ID}, Device: x.EndingDevice, At: x.EndingAt})
	}
	return out, err
}

// EndSession ends a session of EndingSessions.
func (s *Service) EndSession(ctx context.Context, id int64) error {
	return s.sessions.EndEnding(ctx, id)
}
