package routeutil

import (
	"context"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// NoCallsAs is a guard for routes that place a call: while an admin is signed
// in as somebody, no call is placed for that person. The routes that can reach
// an emergency number ask RefuseCallAs instead.
func NoCallsAs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if signedInAs(r) {
			refuseCallAs(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RefuseCallAs answers a call to number while an admin is signed in as
// somebody and reports that it did, unless the number is an emergency number
// from extension, which stays possible. When the directory cannot tell, the
// emergency numbers the server knows by itself pass (numbering.EmergencyAnywhere).
func RefuseCallAs(w http.ResponseWriter, r *http.Request, dir *calling.Directory, extension, department, number string) bool {
	if !signedInAs(r) || emergency(r.Context(), dir, extension, department, number) {
		return false
	}
	refuseCallAs(w, r)
	return true
}

func emergency(ctx context.Context, dir *calling.Directory, extension, department, number string) bool {
	if dir != nil {
		if ok, err := dir.EmergencyNumber(ctx, extension, department, number); err == nil {
			return ok
		}
	}
	return numbering.EmergencyAnywhere(number)
}

func signedInAs(r *http.Request) bool {
	p := authn.From(r)
	return p != nil && p.Impersonator != nil
}

// The words are those of the web caller, which shows the answer.
func refuseCallAs(w http.ResponseWriter, r *http.Request) {
	Fail(w, r, http.StatusForbidden, "softphone.error.viewing_as", "not_while_impersonating")
}
