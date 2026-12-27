package authn

import (
	"context"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/allowfrom"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// ConsoleSocket is the browser session behind an open console socket
// (the live events). Socket upgrades skip the request pipeline, so
// OpenConsoleSocket and CheckConsoleSocket run its checks themselves:
// the allow list, the session and the account's status. A session that
// must enrol a second factor first gets a socket without permissions.
type ConsoleSocket struct {
	// AccountID is the account the socket acts as: during "sign in as"
	// the account being viewed.
	AccountID int64
	// SessionID is the session it belongs to.
	SessionID int64
	App       *appsession.Session
	// Restricted is set while the session must enrol a second factor
	// first: the socket stays open but holds no permission.
	Restricted bool
	// impersonating is the account viewed at the open, 0 for none.
	impersonating int64
	// admin is the admin behind it, 0 for none
	admin  int64
	cookie string
	ip     string
}

// Impersonating reports whether the socket views another account via "sign in as".
func (cs ConsoleSocket) Impersonating() bool { return cs.impersonating != 0 }

// Why a console socket is refused or closed.
const (
	SocketRefusedSignedOut  = "signed_out"
	SocketRefusedAddress    = "address_not_allowed"
	SocketRefusedNoAnswer   = "unavailable"
	SocketRefusedNoAccount  = "account_inactive"
	SocketRefusedViewChange = "impersonation_changed"
)

// socketIP is the client address of an upgrade, counting a trusted proxy.
func (s *Service) socketIP(r *http.Request) string {
	if s.cfg != nil {
		return s.cfg.TrustProxy.ClientIP(r)
	}
	return httpx.SocketIP(r)
}

// OpenConsoleSocket checks an upgrade to a console socket: the address is
// on the console's allow list and the cookie names an active session of
// an active account. reason is one of the SocketRefused words when ok is
// false.
func (s *Service) OpenConsoleSocket(r *http.Request) (cs ConsoleSocket, reason string, ok bool) {
	if token, app := appsession.AccessToken(r); app {
		ip := s.socketIP(r)
		p, reason := s.openAppSocket(r, token, ip)
		if p == nil {
			return cs, reason, false
		}
		return ConsoleSocket{AccountID: p.Account.ID, App: p.App, ip: ip}, "", true
	}
	cookie := session.FromRequest(r)
	if cookie == "" {
		return cs, SocketRefusedSignedOut, false
	}
	cs = ConsoleSocket{cookie: cookie, ip: s.socketIP(r)}
	reason, ok = s.checkConsoleSocket(r.Context(), &cs, true)
	return cs, reason, ok
}

// CheckConsoleSocket runs the checks of OpenConsoleSocket again for a
// socket that is open, so a sign-out, an ended session, a disabled
// account, a change of the allow list or the end of "sign in as" closes
// it. A store that does not answer counts as a refusal (reason
// "unavailable"); the caller decides whether that ends the socket. It
// answers the socket as it is now (Restricted).
func (s *Service) CheckConsoleSocket(ctx context.Context, cs ConsoleSocket) (ConsoleSocket, string, bool) {
	reason, ok := s.checkConsoleSocket(ctx, &cs, false)
	return cs, reason, ok
}

// activeNow reports whether a session still counts at now under the
// policy, as Lookup decides it, without deleting one that ended.
func activeNow(sess session.Session, p session.Policy, now time.Time) bool {
	switch {
	case !sess.EndingAt.IsZero():
		// Signed out: only an emergency call still uses the session
		return false
	case !sess.ExpiresAt.IsZero() && !now.Before(sess.ExpiresAt):
		return false
	case p.MaxAge > 0 && !sess.Remember && now.Sub(sess.CreatedAt) >= p.MaxAge:
		return false
	case p.Idle > 0 && !sess.Remember && now.Sub(sess.LastSeenAt) >= p.Idle:
		return false
	}
	return true
}

func (s *Service) checkConsoleSocket(ctx context.Context, cs *ConsoleSocket, open bool) (string, bool) {
	set, err := s.Settings(ctx)
	if err != nil {
		logging.Logf("authn", "ERROR: read the sign-in settings: %v", err)
		return SocketRefusedNoAnswer, false
	}
	if !allowfrom.Allowed(set.AllowFrom, cs.ip) {
		return SocketRefusedAddress, false
	}
	if cs.App != nil {
		if !s.now().Before(cs.App.AccessExpiresAt.Time) {
			return SocketRefusedSignedOut, false
		}
		active, err := s.apps.Active(ctx, *cs.App)
		if err != nil {
			return SocketRefusedNoAnswer, false
		}
		if !active || !s.appAccountUsable(ctx, cs.App.AccountID) {
			return SocketRefusedSignedOut, false
		}
		return "", true
	}
	var sess session.Session
	if open {
		var state session.State
		sess, state, err = s.sessions.Peek(ctx, cs.cookie, set.Session)
		if err != nil {
			logging.Logf("authn", "ERROR: %v", err)
			return SocketRefusedNoAnswer, false
		}
		if state != session.Active {
			return SocketRefusedSignedOut, false
		}
	} else {
		// Read without Lookup: Lookup deletes a session that ran out, and
		// the browser's next request must still learn why it ended.
		var found bool
		sess, found, err = s.sessions.Get(ctx, cs.SessionID)
		if err != nil {
			logging.Logf("authn", "ERROR: %v", err)
			return SocketRefusedNoAnswer, false
		}
		if !found || !activeNow(sess, set.Session, s.now()) {
			return SocketRefusedSignedOut, false
		}
	}
	own, found, err := GetAccount(ctx, s.db, sess.AccountID)
	if err != nil {
		logging.Logf("authn", "ERROR: read account %d: %v", sess.AccountID, err)
		return SocketRefusedNoAnswer, false
	}
	if !found {
		return SocketRefusedNoAccount, false
	}
	if usable, err := s.Usable(ctx, own); err != nil {
		logging.Logf("authn", "ERROR: %v", err)
		return SocketRefusedNoAnswer, false
	} else if !usable {
		return SocketRefusedNoAccount, false
	}
	// A session that must enrol a second factor first keeps its socket
	// but gets nothing that needs a permission (Restricted).
	restricted := sess.MustEnrol && own.SecondFactor == ""
	var viewing int64
	if sess.Impersonating != 0 && s.now().Before(sess.ImpersonateEnd) {
		viewing = sess.Impersonating
		target, found, err := GetAccount(ctx, s.db, viewing)
		if err != nil {
			return SocketRefusedNoAnswer, false
		}
		if !found || target.Status != "active" {
			return SocketRefusedNoAccount, false
		}
	}
	cs.Restricted = restricted
	if open {
		cs.SessionID, cs.impersonating, cs.AccountID = sess.ID, viewing, sess.AccountID
		if viewing != 0 {
			cs.AccountID, cs.admin = viewing, sess.AccountID
		}
		return "", true
	}
	if viewing != cs.impersonating {
		// The console loads anew when "sign in as" starts or ends.
		return SocketRefusedViewChange, false
	}
	return "", true
}

// ConsoleSocketGrants are what the socket's account may do now: nothing
// while the session must enrol a second factor first, and during "sign in as"
// what a request of the same session may do (SignedInAs).
func (s *Service) ConsoleSocketGrants(ctx context.Context, cs ConsoleSocket) (*access.Grants, error) {
	if cs.Restricted {
		return &access.Grants{AccountID: cs.AccountID, Restricted: true}, nil
	}
	if cs.admin != 0 {
		g, beyond, err := s.SignedInAs(ctx, cs.admin, cs.AccountID)
		if err == nil && beyond {
			g = &access.Grants{AccountID: cs.AccountID, Restricted: true}
		}
		return g, err
	}
	return access.Load(ctx, s.db, cs.AccountID)
}
