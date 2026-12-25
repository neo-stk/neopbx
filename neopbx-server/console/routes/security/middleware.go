package security

import (
	"net/http"
	"path"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

// Middleware is the pipeline's step "address list": a request from a
// blocked address gets 403 address_blocked under /api and a plain 403
// elsewhere, before any sign-in, body or route is looked at. A block after
// failed SIP requests holds for SIP alone. After failed sign-ins, a request
// that names a sign-in goes on to SignedIn, which refuses it unless that
// sign-in holds. Loopback addresses always pass, so a command on the server
// still reaches the API.
func Middleware(s *security.Service) kit.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s != nil {
				v := s.CheckConsole(kit.ClientIP(r))
				if v.Blocked() && !(v.Reach == security.ReachSignIn && (namesSignIn(r) || renews(r))) {
					Refuse(w, r)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// SignedIn is the pipeline's step after the sign-in: at an address that is
// blocked after failed sign-ins it lets through who is signed in there with
// a session of the console or an app, and an app that renews its sign-in,
// so their phones go on working. Everybody else is refused, and so is
// everything that signs in or proves a password, whoever sends it, except a
// session's step-up: an admin who is signed in there removes the block with
// it, and authn's lockout counts wrong passwords there as elsewhere.
func SignedIn(s *security.Service) kit.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s != nil && !renews(r) && (!signedIn(r) || provesPassword(r)) && s.CheckConsole(kit.ClientIP(r)).Blocked() {
				Refuse(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// namesSignIn reports whether a request carries a session cookie or an
// app's access token, valid or not. One with a bearer token does not,
// whatever else it carries.
func namesSignIn(r *http.Request) bool {
	if scheme, _, _ := strings.Cut(r.Header.Get("Authorization"), " "); strings.EqualFold(scheme, "bearer") {
		return false
	}
	_, app := appsession.AccessToken(r)
	return app || session.FromRequest(r) != ""
}

func signedIn(r *http.Request) bool {
	p := authn.From(r)
	return p != nil && p.Token == nil && (p.Session != nil || p.App != nil)
}

// renews reports whether an app asks for a new access token. The route
// does nothing without a refresh token that holds.
func renews(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/api/app/refresh"
}

// provesPassword reports whether a request signs in or proves a password, a
// code or a link, other than a session's own step-up. A step-up through a
// provider counts, since it comes back over the route that signs in.
func provesPassword(r *http.Request) bool {
	switch p := path.Clean(r.URL.Path); p {
	case "/api/auth/state", "/api/auth/verify", "/api/auth/logout", "/api/auth/logout-everywhere",
		"/api/auth/step-up", "/api/auth/step-up/passkey",
		"/api/app/discovery", "/api/app/sip-credentials":
		return false
	case "/api/setup", "/api/me/password":
		return true
	default:
		return strings.HasPrefix(p, "/api/auth/") || strings.HasPrefix(p, "/api/app/")
	}
}

// Refuse answers a request from a blocked address.
func Refuse(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
		kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.address_blocked", nil), "address_blocked")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte("Forbidden\n"))
}
