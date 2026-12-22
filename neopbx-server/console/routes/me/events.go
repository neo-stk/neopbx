package me

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
)

// securityEvent is a sign-in of the person's own account or a change of
// how it is signed in to.
type securityEvent struct {
	ID     string     `json:"id"`
	At     httpx.Time `json:"at"`
	Action string     `json:"action"`
	// Own says the person did it themselves; ByName is who else did, ""
	// when nobody signed in (a refused sign-in).
	Own    bool   `json:"own"`
	ByName string `json:"by_name"`
	// IP is where the person, or a refused sign-in, came from. The address
	// of an administrator is theirs and is left out.
	IP string `json:"ip"`
}

// ownActions are what the person did, targetActions what anybody did to
// their account.
var (
	ownActions = []string{"auth.signed_in", "auth.signed_out", "auth.signed_out_everywhere", "app_session.signed_in", "session.ended",
		"app_session.removed", "profile.password_changed", "profile.passkey_added", "profile.passkey_removed",
		"profile.second_factor_enabled", "profile.second_factor_removed", "profile.recovery_codes_renewed", "profile.email_confirmed",
		"account.password_set_by_link"}
	targetActions = []string{"account.password_link_created", "account.password_set_by_link", "account.second_factor_removed",
		"account.sessions_ended", "account.disabled", "account.enabled", "account.system_role_changed"}
)

// maxSecurityEvents is how many events the answer holds.
const maxSecurityEvents = 50

// securityEvents lists the newest sign-ins and security changes of the
// person's own account from the audit log, for anyone about themselves
// (GET /api/audit-log needs audit.view). A sign-in refused under their
// username since the account was made is among them.
func (h *handlers) securityEvents(w http.ResponseWriter, r *http.Request) {
	a := authn.From(r).Account
	rows, err := auditlog.OfAccount(r.Context(), h.d.Store, a.ID, a.Username, a.CreatedAt.Time, ownActions, targetActions, maxSecurityEvents)
	if err != nil {
		routeutil.Internal(w, r, "security events", err)
		return
	}
	out := make([]securityEvent, 0, len(rows))
	for _, x := range rows {
		e := securityEvent{ID: x.ID, At: x.At, Action: x.Action, ByName: x.ActorName, IP: x.IP}
		e.Own = x.ActorID != nil && *x.ActorID == routeutil.IDText(a.ID) && x.ImpersonatorID == nil
		switch {
		case e.Own:
			e.ByName = ""
		case x.ImpersonatorID != nil:
			e.ByName, e.IP = x.ImpersonatorName, ""
		case x.ActorID != nil:
			e.IP = ""
		}
		out = append(out, e)
	}
	kit.WholePage(w, r, out)
}
