package security

import (
	"net/http"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

// Middleware is the pipeline's step "address list": a request from a
// blocked address gets 403 address_blocked under /api and a plain 403
// elsewhere, before any sign-in, body or route is looked at. A block after
// failed SIP requests holds for SIP alone. Loopback addresses always pass,
// so a command on the server still reaches the API.
func Middleware(s *security.Service) kit.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s == nil || !s.CheckConsole(kit.ClientIP(r)).Blocked() {
				next.ServeHTTP(w, r)
				return
			}
			Refuse(w, r)
		})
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
