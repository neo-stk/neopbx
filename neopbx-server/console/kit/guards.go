package kit

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The guards go first in a route's middleware list. Each answers with the
// answer envelope:
//
//	RequireAuth          401 session_required             nobody is signed in
//	                     401 session_idle, session_expired, session_signed_out
//	                                                      the request's session ended
//	                     503 internal                     the session could not be checked
//	RequirePermission    401 and 503 like RequireAuth
//	                     403 permission_denied            the identity lacks it
//	                     503 permission_service_unavailable  the lookup failed

type authGuard struct{ http.Handler }

// RequireAuth lets a signed-in identity through.
func (d *Deps) RequireAuth(next http.Handler) http.Handler {
	return &authGuard{http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if Who(r) == nil {
			signInRequired(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})}
}

func signInRequired(w http.ResponseWriter, r *http.Request) {
	if SessionUnchecked(r) {
		FailCode(w, r, http.StatusServiceUnavailable, text(r, "api_errors.internal", "Something went wrong on the server. Try again."), "internal")
		return
	}
	switch code := SessionEnded(r); code {
	case "session_idle":
		FailCode(w, r, http.StatusUnauthorized, text(r, "api_errors.session_idle", "You were signed out after a time without activity. Sign in again."), code)
	case "session_expired":
		FailCode(w, r, http.StatusUnauthorized, text(r, "api_errors.session_expired", "Your session has ended. Sign in again."), code)
	case "session_signed_out":
		FailCode(w, r, http.StatusUnauthorized, text(r, "api_errors.session_signed_out", "You were signed out. Sign in again."), code)
	case "session_provider_sign_in":
		FailCode(w, r, http.StatusUnauthorized, text(r, "api_errors.session_provider_sign_in",
			"Sign in with your identity provider again."), code)
	default:
		FailCode(w, r, http.StatusUnauthorized, text(r, "api_errors.sign_in_required", "Sign in to continue."), "session_required")
	}
}

// SignInRequired answers like the guards do when nobody is signed in: 401
// with the code of a session that ended on this request, 503 when the
// session could not be checked.
func SignInRequired(w http.ResponseWriter, r *http.Request) { signInRequired(w, r) }

// permissionGuard is what RequirePermission puts in front of a route, with
// the permission it asks for, which the route table keeps.
type permissionGuard struct {
	http.Handler
	need string
}

// RequirePermission lets an identity through that has the permission
// (Deps.Permitted). It needs no RequireAuth in front of it.
func (d *Deps) RequirePermission(permission string) Middleware {
	return func(next http.Handler) http.Handler {
		return &permissionGuard{need: permission, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if Who(r) == nil {
				signInRequired(w, r)
				return
			}
			allowed := false
			if d.Permitted != nil {
				var err error
				if allowed, err = d.Permitted(r, permission); err != nil {
					logging.Logf("kit", "ERROR: permission lookup for %s: %v", permission, err)
					FailCode(w, r, http.StatusServiceUnavailable,
						text(r, "api_errors.permission_service_unavailable", "Permissions cannot be checked right now. Try again shortly."),
						"permission_service_unavailable")
					return
				}
			}
			if !allowed {
				msg := T(r, "api_errors.permission_denied", Vars{"permission": permission})
				if msg == "api_errors.permission_denied" {
					msg = "You do not have the permission " + permission + "."
				}
				FailCode(w, r, http.StatusForbidden, msg, "permission_denied")
				return
			}
			next.ServeHTTP(w, r)
		})}
	}
}

// uploadGuard marks a route that takes a file upload as
// multipart/form-data; the route table keeps the mark, and the pipeline
// lets such a body past its JSON rule for this route alone.
type uploadGuard struct {
	http.Handler
}

// Upload marks a route that takes a file (multipart/form-data) and caps
// its body at limit bytes: a larger one is answered 413 body_too_large,
// and reading past the limit fails.
func Upload(limit int64) Middleware {
	return func(next http.Handler) http.Handler {
		return &uploadGuard{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > limit {
				FailCode(w, r, http.StatusRequestEntityTooLarge,
					text(r, "api_errors.upload_too_large", "The upload is too large."), "body_too_large")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			next.ServeHTTP(w, r)
		})}
	}
}
