package routeutil

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
)

// RestoreNeedsConsole lets only a signed-in person who confirmed their
// password start a restore (decision P148a), change a standby's settings
// or start a take-over, which restore a backup too (P151): a restore
// replaces every account and setting. An API token or an app is refused
// with 403, code and the text of key, which names the console instead.
func RestoreNeedsConsole(a *authn.Service, key, code string) kit.Middleware {
	return func(next http.Handler) http.Handler {
		step := a.RequireStepUp(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if p := authn.From(r); p != nil && (p.Token != nil || p.App != nil) {
				Fail(w, r, http.StatusForbidden, key, code)
				return
			}
			step.ServeHTTP(w, r)
		})
	}
}
