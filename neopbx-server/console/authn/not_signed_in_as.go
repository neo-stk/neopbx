package authn

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
)

// NotSignedInAs is a guard for routes that are closed while an admin is
// signed in as the person: those with the person's voicemail messages and
// chats, and those that leave something behind which goes on with the person's
// rights, such as a report that is sent later, while the session has only the
// rights both have (SignedInAs). An API token passes.
func (s *Service) NotSignedInAs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := From(r); p != nil && p.Impersonator != nil {
			kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.not_while_impersonating", nil), "not_while_impersonating")
			return
		}
		next.ServeHTTP(w, r)
	})
}
