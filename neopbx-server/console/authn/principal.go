package authn

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/admintoken"
	"github.com/neodeskapp/neopbx/neopbx-server/console/allowfrom"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

// Principal is who a request speaks for.
type Principal struct {
	// Account is the account the request acts as: during "sign in as" the
	// account being viewed.
	Account Account
	// Session is the browser session, nil for an API token.
	Session *session.Session
	// App is the native install session.
	App *appsession.Session
	// Token is the API token, nil for a session.
	Token *admintoken.Token
	// Impersonator is the admin behind "sign in as", nil otherwise.
	Impersonator *Account
	// Grants are what the account may do, loaded by Access.
	Grants *access.Grants
	// both are the grants of a request of an admin signed in as somebody,
	// worked out while the request was identified.
	both *access.Grants
}

type principalKey struct{}

// From is the request's principal, nil for nobody.
func From(r *http.Request) *Principal {
	p, _ := r.Context().Value(principalKey{}).(*Principal)
	return p
}

// FromContext is the principal of the request a context belongs to, nil
// for nobody.
func FromContext(ctx context.Context) *Principal {
	p, _ := ctx.Value(principalKey{}).(*Principal)
	return p
}

// WithPrincipal puts a principal into a context, for tests of handlers.
// It panics outside a test binary: in the server only the middleware of
// this package says who a request is from, since a person's own proof
// rests on it (signinsettings.Own, decision P151e).
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	if !inTestBinary() {
		panic("authn: WithPrincipal outside a test")
	}
	return withPrincipal(ctx, p)
}

// inTestBinary reports whether this runs in a test binary; a test of the
// panic replaces it.
var inTestBinary = testing.Testing

func withPrincipal(ctx context.Context, p *Principal) context.Context {
	ctx = context.WithValue(ctx, principalKey{}, p)
	if p != nil && p.Token == nil && p.Impersonator == nil && (p.Session != nil || p.App != nil) {
		ctx = context.WithValue(ctx, ownKey{}, p.Account.ID)
	}
	return ctx
}

type ownKey struct{}

// OwnAccount is the account a browser session or an app sign-in of its
// own sent the request as, never an API token's and never "sign in as",
// as the middleware saw it. It is kept apart from the *Principal, which
// code can change, since a person's own proof rests on it
// (signinsettings.Own).
func OwnAccount(r *http.Request) (int64, bool) {
	id, ok := r.Context().Value(ownKey{}).(int64)
	return id, ok
}

// Grants are the request's grants, nil for nobody.
func Grants(r *http.Request) *access.Grants {
	if p := From(r); p != nil {
		return p.Grants
	}
	return nil
}

// Actor is the request's principal as the audit log records it.
func Actor(r *http.Request) auditlog.Actor {
	a := auditlog.Actor{IP: kit.ClientIP(r), Via: auditlog.ViaSession}
	p := From(r)
	if p == nil {
		a.Via = auditlog.ViaSystem
		return a
	}
	a.ID, a.Name = p.Account.ID, p.Account.Username
	if p.Token != nil {
		a.Via = auditlog.ViaToken
	}
	if p.App != nil {
		a.Via = auditlog.ViaApp
	}
	if p.Impersonator != nil {
		a.ImpersonatorID, a.ImpersonatorName = p.Impersonator.ID, p.Impersonator.Username
	}
	return a
}

// Header names the console sends (web-ui/API-NEEDS.md).
const (
	HeaderBackground = "X-NeoPBX-Background"
	HeaderViewingAs  = "X-NeoPBX-Viewing-As"
)

// bearer is the request's bearer token, "" for none.
func bearer(r *http.Request) string {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// Identify is the pipeline's sign-in step: an npt_ bearer token or the
// session cookie make the principal. A token that does not work is
// answered 401 at once; a cookie whose session ended is cleared, and the
// guards answer with why it ended. A session that could not be checked
// stays, and the guards answer 503. Activity counts for the idle end
// unless the request says it is a background read.
func (s *Service) Identify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if token, app := appsession.AccessToken(r); app {
			p, err := s.appPrincipal(r, token, kit.Secure(r), kit.Host(r))
			if errors.Is(err, appsession.ErrInvalid) {
				w.Header().Set("WWW-Authenticate", `DPoP realm="NeoPBX", error="invalid_token"`)
				kit.FailCode(w, r, http.StatusUnauthorized, kit.T(r, "api_errors.token_invalid", nil), "token_invalid")
				return
			}
			if errors.Is(err, ErrProviderSignInNeeded) {
				// A session_ code, which the phone app takes for a sign-in
				// it must do again
				w.Header().Set("WWW-Authenticate", `DPoP realm="NeoPBX", error="invalid_token"`)
				kit.FailCode(w, r, http.StatusUnauthorized, kit.T(r, "api_errors.session_provider_sign_in", nil), "session_provider_sign_in")
				return
			}
			if err != nil {
				logging.Logf("authn", "ERROR: check an app session: %v", err)
				kit.FailCode(w, r, http.StatusServiceUnavailable, kit.T(r, "api_errors.internal", nil), "internal")
				return
			}
			if p.App.SetupRequired && !SetupRoute(r) {
				kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.sign_in_setup_required", nil), "sign_in_setup_required")
				return
			}
			s.identify(r, p)
			next.ServeHTTP(w, r.WithContext(withPrincipal(ctx, p)))
			return
		}
		if tok := bearer(r); tok != "" && admintoken.LooksLikeToken(tok) {
			t, err := s.tokens.Verify(ctx, tok, kit.ClientIP(r))
			if err != nil {
				if !errors.Is(err, admintoken.ErrInvalid) && !errors.Is(err, admintoken.ErrBadAccount) {
					logging.Logf("authn", "ERROR: check a token: %v", err)
					kit.FailCode(w, r, http.StatusServiceUnavailable, kit.T(r, "api_errors.internal", nil), "internal")
					return
				}
				w.Header().Set("WWW-Authenticate", `Bearer realm="NeoPBX", error="invalid_token"`)
				kit.FailCode(w, r, http.StatusUnauthorized, kit.T(r, "api_errors.token_invalid", nil), "token_invalid")
				return
			}
			a, found, err := GetAccount(ctx, s.db, t.UserID)
			if err == nil && !found {
				kit.FailCode(w, r, http.StatusUnauthorized, kit.T(r, "api_errors.token_invalid", nil), "token_invalid")
				return
			}
			stale := false
			if err == nil {
				stale, err = s.ProviderStale(ctx, a)
			}
			if err != nil {
				logging.Logf("authn", "ERROR: check a token's account: %v", err)
				kit.FailCode(w, r, http.StatusServiceUnavailable, kit.T(r, "api_errors.internal", nil), "internal")
				return
			}
			if stale {
				w.Header().Set("WWW-Authenticate", `Bearer realm="NeoPBX", error="invalid_token"`)
				kit.FailCode(w, r, http.StatusUnauthorized, kit.T(r, "api_errors.provider_sign_in_needed", nil), "provider_sign_in_needed")
				return
			}
			p := &Principal{Account: a, Token: &t}
			s.identify(r, p)
			next.ServeHTTP(w, r.WithContext(withPrincipal(ctx, p)))
			return
		}
		cookie := session.FromRequest(r)
		if cookie == "" {
			next.ServeHTTP(w, r)
			return
		}
		set, err := s.Settings(ctx)
		if err != nil {
			logging.Logf("authn", "ERROR: read the sign-in settings: %v", err)
			kit.SetSessionUnchecked(r)
			next.ServeHTTP(w, r)
			return
		}
		sess, state, err := s.sessions.Lookup(ctx, cookie, set.Session)
		if err != nil {
			logging.Logf("authn", "ERROR: %v", err)
			kit.SetSessionUnchecked(r)
			next.ServeHTTP(w, r)
			return
		}
		switch state {
		case session.Idle:
			kit.SetSessionEnded(r, "session_idle")
		case session.Expired:
			kit.SetSessionEnded(r, "session_expired")
		case session.None:
			kit.SetSessionEnded(r, "session_signed_out")
		}
		if state == session.Ending && !endingRoute(r) {
			// Signed out, but the emergency call still needs the cookie, and
			// the CSRF token its page has: the sign-in page in another tab
			// must not get one of its own in its place
			kit.SetSessionEnded(r, "session_signed_out")
			next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, endingKey{}, sess.Binding)))
			return
		}
		if state != session.Active && state != session.Ending {
			session.ClearCookie(w, kit.Secure(r))
			next.ServeHTTP(w, r)
			return
		}
		own, found, err := GetAccount(ctx, s.db, sess.AccountID)
		stale := false
		if err == nil && found && own.Status == "active" {
			stale, err = s.ProviderStale(ctx, own)
		}
		if err != nil {
			// The session stays: only this request is refused
			logging.Logf("authn", "ERROR: check a session's account: %v", err)
			kit.SetSessionUnchecked(r)
			next.ServeHTTP(w, r)
			return
		}
		if stale {
			kit.SetSessionEnded(r, "session_provider_sign_in")
			session.ClearCookie(w, kit.Secure(r))
			_ = s.sessions.Delete(ctx, signinproof.Server(signinproof.SignIn), sess.ID)
			next.ServeHTTP(w, r)
			return
		}
		if !found || own.Status != "active" {
			kit.SetSessionEnded(r, "session_signed_out")
			session.ClearCookie(w, kit.Secure(r))
			_ = s.sessions.Delete(ctx, signinproof.Server(signinproof.SignIn), sess.ID)
			next.ServeHTTP(w, r)
			return
		}
		p := &Principal{Account: own, Session: &sess}
		if sess.Impersonating != 0 {
			target, found, err := GetAccount(ctx, s.db, sess.Impersonating)
			var both *access.Grants
			stay := false
			if err == nil && found && target.Status == "active" && s.now().Before(sess.ImpersonateEnd) {
				both, stay, err = s.mayStayAs(ctx, own.ID, target.ID)
			}
			switch {
			case err != nil:
				logging.Logf("authn", "ERROR: check the account signed in as: %v", err)
				kit.SetSessionUnchecked(r)
				next.ServeHTTP(w, r)
				return
			case stay:
				admin := own
				p.Account, p.Impersonator, p.both = target, &admin, both
			default:
				_ = s.sessions.StopImpersonation(ctx, sess.ID)
				sess.Impersonating = 0
			}
		}
		if r.Header.Get(HeaderBackground) != "1" {
			if err := s.sessions.Touch(ctx, sess); err != nil {
				logging.Logf("authn", "WARN: record activity: %v", err)
			}
		}
		s.identify(r, p)
		next.ServeHTTP(w, r.WithContext(withPrincipal(ctx, p)))
	})
}

// endingKey holds the CSRF binding of a session that is ending.
type endingKey struct{}

// endingRoute reports whether a session may still make the request after its
// person signed out during an emergency call: what the call's phone socket
// needs to connect again, and the sign-out itself.
func endingRoute(r *http.Request) bool {
	return r.Method == http.MethodPost && (r.URL.Path == "/api/webcaller/credentials" || r.URL.Path == "/api/auth/logout")
}

// mayStayAs reports whether an admin may go on signed in as an account, and
// with which rights. Somebody who can open or set up a door by now takes the
// right to set it up (access.DoorBeyond).
func (s *Service) mayStayAs(ctx context.Context, admin, target int64) (*access.Grants, bool, error) {
	g, beyond, err := s.SignedInAs(ctx, admin, target)
	if errors.Is(err, access.ErrNoAccount) {
		return nil, false, nil
	}
	return g, err == nil && !beyond, err
}

// SignedInAs are the rights of an admin signed in as an account: those both
// hold (access.Both). beyond reports that the account opens a door the admin
// may not set up, which refuses it.
func (s *Service) SignedInAs(ctx context.Context, admin, target int64) (g *access.Grants, beyond bool, err error) {
	each, err := access.LoadMany(ctx, s.db, []int64{admin, target})
	if err != nil {
		return nil, false, err
	}
	if each[admin] == nil || each[target] == nil {
		return nil, false, access.ErrNoAccount
	}
	if beyond, err = access.DoorBeyond(ctx, s.db, each[admin], each[target]); err != nil {
		return nil, false, err
	}
	return access.Both(each[target], each[admin]), beyond, nil
}

// identify sets the kit identity of a principal.
func (s *Service) identify(r *http.Request, p *Principal) {
	role := p.Account.SystemRole
	kit.SetIdentity(r, &kit.Identity{
		UserID: p.Account.ID, Username: p.Account.Username, Role: role,
		Language: p.Account.Language, Token: p.Token != nil,
	})
}

// purposeRoutes are the routes a token made for one purpose reaches, as
// "METHOD path"; HEAD goes with GET. Revoking itself is always allowed.
var purposeRoutes = map[string][]string{
	admintoken.PurposeClickToCall: {
		"GET /api/clicktocall/me",
		"GET /api/clicktocall/calls",
		"POST /api/clicktocall/call",
		"GET /api/tokens/current",
		// The extension asks before a call to one of them (#1258).
		"GET /api/emergency/numbers",
	},
}

// PurposeAllows reports whether a token of the purpose may make the
// request.
func PurposeAllows(purpose, method, path string) bool {
	if method == http.MethodHead {
		method = http.MethodGet
	}
	for _, route := range purposeRoutes[purpose] {
		if route == method+" "+path {
			return true
		}
	}
	return false
}

// openPaths stay open whatever the allow list says.
var openPaths = map[string]bool{"/api/health": true, "/api/openapi.json": true, "/metrics": true}

// providerLogout reports whether an identity provider's server tells of a
// sign-out (console/identity.ProviderLogout). It stays open too: a provider
// outside the allow list still ends sign-ins, and the token it sends proves
// who it is.
func providerLogout(r *http.Request) bool {
	return r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/auth/oidc/") && strings.HasSuffix(r.URL.Path, "/backchannel-logout")
}

// enrolPaths are what a session that must enrol a second factor may use.
var enrolPaths = []string{
	"/api/console/bootstrap", "/api/console/strings/", "/api/console/language",
	"/api/auth/", "/api/me/second-factor", "/api/me/passkeys", "/api/accessibility", "/console-boot.js",
}

// Access is the pipeline's step after the CSRF token: the allow list, the
// grants, and what a principal may not do at all.
func (s *Service) Access(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		set, err := s.Settings(ctx)
		if err != nil {
			kit.FailCode(w, r, http.StatusServiceUnavailable, kit.T(r, "api_errors.internal", nil), "internal")
			return
		}
		if !openPaths[r.URL.Path] && !providerLogout(r) && !allowfrom.Allowed(set.AllowFrom, kit.ClientIP(r)) {
			kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.address_not_allowed", nil), "address_not_allowed")
			return
		}
		p := From(r)
		if p == nil {
			if r.Header.Get(HeaderViewingAs) == "1" && strings.HasPrefix(r.URL.Path, "/api/") {
				if kit.SessionUnchecked(r) {
					kit.SignInRequired(w, r)
					return
				}
				kit.FailCode(w, r, http.StatusUnauthorized, kit.T(r, "api_errors.impersonation_ended", nil), "impersonation_ended")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		g := p.both
		if g == nil {
			g, err = access.Load(ctx, s.db, p.Account.ID)
		}
		if err != nil {
			logging.Logf("authn", "ERROR: load the grants of account %d: %v", p.Account.ID, err)
			kit.FailCode(w, r, http.StatusServiceUnavailable, kit.T(r, "api_errors.permission_service_unavailable", nil), "permission_service_unavailable")
			return
		}
		if t := p.Token; t != nil {
			var limit []string
			if !t.Full {
				limit = t.Permissions
			}
			// A read-only token only reads, but may revoke itself and use
			// the MCP endpoint, whose tools come back through this step
			// as requests of the same token
			self := r.Method == http.MethodDelete && r.URL.Path == "/api/tokens/"+t.ID
			mcp := r.Method == http.MethodPost && r.URL.Path == "/api/mcp"
			// A token made for one purpose holds no permission and reaches
			// only its purpose's routes
			if t.Purpose != "" {
				if !self && !PurposeAllows(t.Purpose, r.Method, r.URL.Path) {
					kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.token_purpose", nil), "token_purpose")
					return
				}
				limit = []string{}
			}
			g.Restrict(limit, t.ReadOnly)
			if t.ReadOnly && !self && !mcp && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
				kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.token_read_only", nil), "token_read_only")
				return
			}
		}
		p.Grants = g
		if r.Header.Get(HeaderViewingAs) == "1" && p.Impersonator == nil && strings.HasPrefix(r.URL.Path, "/api/") {
			kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.impersonation_ended", nil), "impersonation_ended")
			return
		}
		if p.Session != nil && p.Session.MustEnrol && p.Impersonator == nil && p.Account.SecondFactor == "" {
			g.Restricted = true
			if strings.HasPrefix(r.URL.Path, "/api/") {
				allowed := false
				for _, prefix := range enrolPaths {
					if strings.HasPrefix(r.URL.Path, prefix) {
						allowed = true
					}
				}
				if !allowed {
					kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.second_factor_enrolment_required", nil), "second_factor_enrolment_required")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Permitted answers the permission guards: the principal holds the
// permission somewhere, under its token and panel access.
func (s *Service) Permitted(r *http.Request, permission string) (bool, error) {
	p := From(r)
	if p == nil || p.Grants == nil {
		return false, nil
	}
	return p.Grants.Has(permission), nil
}

// CookieAuth reports whether the session cookie made the request's
// principal, for the CSRF gate.
func (s *Service) CookieAuth(r *http.Request) bool {
	p := From(r)
	return p != nil && p.Session != nil
}

// CSRFBinding is the value the CSRF token of the request is bound to: one
// only the request's session has, "" without a session.
func (s *Service) CSRFBinding(r *http.Request) string {
	if p := From(r); p != nil && p.Session != nil {
		return p.Session.Binding
	}
	ending, _ := r.Context().Value(endingKey{}).(string)
	return ending
}

// SocketSubject names who opens a socket: socket upgrades skip the
// pipeline, so it runs the checks of a console socket itself (the allow
// list, the session, the account's status, a second factor to enrol
// first). It is "" when any of them refuses.
func (s *Service) SocketSubject(r *http.Request) string {
	if _, app := appsession.AccessToken(r); app {
		return ""
	}
	cs, _, ok := s.OpenConsoleSocket(r)
	if !ok {
		return ""
	}
	return "account:" + itoa(cs.AccountID)
}

// SessionOnly is a guard for routes that change the signed-in person's own
// sign-in: no API token, and not while signed in as someone else.
func (s *Service) SessionOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := From(r)
		if p == nil {
			kit.SignInRequired(w, r)
			return
		}
		if p.Session == nil {
			kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.token_not_allowed", nil), "token_not_allowed")
			return
		}
		if p.Impersonator != nil {
			kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.not_while_impersonating", nil), "not_while_impersonating")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// OwnSignIns is a guard for routes that list or end the signed-in
// person's own sign-ins: a browser session or the person's own phone app
// (#763), no API token, and not while signed in as someone else. A session
// an invitation made never gets here: it may use only its setup routes.
func (s *Service) OwnSignIns(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := From(r)
		if p == nil {
			kit.SignInRequired(w, r)
			return
		}
		if p.Session == nil && p.App == nil {
			kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.token_not_allowed", nil), "token_not_allowed")
			return
		}
		if p.Impersonator != nil {
			kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.not_while_impersonating", nil), "not_while_impersonating")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// AppStepUp is a guard for routes that end the person's other sign-ins:
// from the phone app it needs the app's own step-up (POST
// /api/app/step-up) within StepUpWindow, so someone holding the unlocked
// phone cannot end the person's browsers before the person reaches
// Sessions to remove the install (#1026). A browser session passes as
// before: OwnSignIns has already refused tokens and "sign in as".
func (s *Service) AppStepUp(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := From(r); p != nil && p.App != nil && !s.SessionSteppedUp(r) {
			kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.step_up_required", nil), "step_up_required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// StepUpWindow is how long a step-up counts.
const StepUpWindow = 5 * time.Minute

// SessionSteppedUp reports whether a request may do what a browser
// session needs a step-up for: true for an API token (made for scripts on
// purpose), and for a session whose step-up is within StepUpWindow.
// Decision P26: restarting Asterisk at once is such an action.
func (s *Service) SessionSteppedUp(r *http.Request) bool {
	p := From(r)
	if p == nil {
		return false
	}
	if p.App != nil {
		return !p.App.StepUpAt.IsZero() && s.now().Sub(p.App.StepUpAt.Time) <= StepUpWindow
	}
	if p.Session == nil {
		return p.Token != nil
	}
	return !p.Session.StepUpAt.IsZero() && s.now().Sub(p.Session.StepUpAt) <= StepUpWindow
}

// RequireStepUp is a guard for sensitive routes: the person proved the
// password (and second factor) again within StepUpWindow. It includes
// SessionOnly.
func (s *Service) RequireStepUp(next http.Handler) http.Handler {
	return s.SessionOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess := From(r).Session
		if sess.StepUpAt.IsZero() || s.now().Sub(sess.StepUpAt) > StepUpWindow {
			kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.step_up_required", nil), "step_up_required")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// StepUpForSessions is RequireStepUp for a browser session, while an API
// token passes: a token was made on purpose for scripts and the command
// line, and has no password to prove. Not while signed in as someone
// else.
func (s *Service) StepUpForSessions(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := From(r)
		if p != nil && p.Impersonator == nil && (p.Token != nil || p.App != nil) {
			if !s.SessionSteppedUp(r) {
				kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.step_up_required", nil), "step_up_required")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		s.RequireStepUp(next).ServeHTTP(w, r)
	})
}

// StartSession starts a session for the account and sets its cookie.
func (s *Service) StartSession(w http.ResponseWriter, r *http.Request, a Account, remember, mustEnrol bool) (session.Session, error) {
	set, err := s.Settings(r.Context())
	if err != nil {
		return session.Session{}, err
	}
	token, sess, err := s.sessions.Create(r.Context(), a.ID, remember, mustEnrol, kit.ClientIP(r), r.UserAgent(), set.Session)
	if err != nil {
		return session.Session{}, err
	}
	session.SetCookie(w, token, sess, kit.Secure(r))
	s.metrics.Login(metrics.LoginSuccess)
	now := s.now()
	_, _ = s.db.Exec(r.Context(), `UPDATE accounts SET last_sign_in_at = ?, last_sign_in_ip = ? WHERE id = ?`,
		storeTime(now), kit.ClientIP(r), a.ID)
	return sess, nil
}

func itoa(n int64) string { return strconvFormat(n) }

// SignedIn reports whether a person signed in made the request for
// themselves, in the console (a session) or in an app (an app session):
// never an API token, also a full one, and never an administrator signed
// in as someone else. Only such a request places a call as the person's
// own (engine.CallRequest.Own, P147a).
func SignedIn(r *http.Request) bool {
	p := From(r)
	return p != nil && p.Token == nil && p.Impersonator == nil && (p.Session != nil || p.App != nil)
}

// CookieSession reports whether a session cookie made the request's
// principal.
func CookieSession(r *http.Request) bool {
	p := From(r)
	return p != nil && p.Session != nil
}
