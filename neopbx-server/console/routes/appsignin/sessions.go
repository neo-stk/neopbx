package appsignin

import (
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
)

func ownAccount(w http.ResponseWriter, r *http.Request) (int64, bool) {
	p := authn.From(r)
	if p.Impersonator != nil {
		fail(w, r, http.StatusForbidden, "not_while_impersonating")
		return 0, false
	}
	return p.Account.ID, true
}

func (h *handlers) listOwn(w http.ResponseWriter, r *http.Request) {
	if id, ok := ownAccount(w, r); ok {
		h.list(w, r, id)
	}
}

func (h *handlers) removeOwn(w http.ResponseWriter, r *http.Request) {
	if id, ok := ownAccount(w, r); ok {
		p := authn.From(r)
		if p.Token != nil && !p.Token.Full && !p.Grants.Has("account.sessions") {
			routeutil.Forbidden(w, r, "account.sessions")
			return
		}
		// The app ends itself freely; another install of the person only
		// after its step-up, as it ends their browsers (#1026)
		if p.App != nil && r.PathValue("session_id") != p.App.ID && !h.a.SessionSteppedUp(r) {
			fail(w, r, http.StatusForbidden, "step_up_required")
			return
		}
		proof := signinproof.Server(signinproof.SignOut)
		if p.App == nil || r.PathValue("session_id") != p.App.ID {
			var ok bool
			// The step-up rule above decides, as before
			if proof, ok = signinsettings.OwnChange(w, r, h.a, true); !ok {
				return
			}
		}
		h.remove(w, r, id, proof)
	}
}

func (h *handlers) managedAccount(w http.ResponseWriter, r *http.Request) (int64, bool) {
	const permission = "account.sessions"
	ctx := r.Context()
	id, ok := routeutil.ID(w, r, "id", "api_errors.account_not_found", "account_not_found")
	if !ok {
		return 0, false
	}
	_, found, err := authn.GetAccount(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read account", err)
		return 0, false
	}
	if !found {
		fail(w, r, http.StatusNotFound, "account_not_found")
		return 0, false
	}
	grants := authn.Grants(r)
	reaches, err := routeutil.Reaches(ctx, h.d.Store, grants, permission, id)
	if err != nil {
		routeutil.Internal(w, r, "account scope", err)
		return 0, false
	}
	if !reaches {
		fail(w, r, http.StatusNotFound, "account_not_found")
		return 0, false
	}
	target, err := access.Load(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "account grants", err)
		return 0, false
	}
	if !grants.CanManage(target, permission) {
		fail(w, r, http.StatusForbidden, "cannot_manage_account")
		return 0, false
	}
	return id, true
}

func (h *handlers) listOther(w http.ResponseWriter, r *http.Request) {
	if id, ok := h.managedAccount(w, r); ok {
		h.list(w, r, id)
	}
}

func (h *handlers) removeOther(w http.ResponseWriter, r *http.Request) {
	id, ok := h.managedAccount(w, r)
	if !ok {
		return
	}
	// The app sign-ins of an account with a system role (P151d)
	a, _, err := authn.GetAccount(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read account", err)
		return
	}
	if a.SystemRole != "" && !signinsettings.ChangeRoles(w, r) {
		return
	}
	h.remove(w, r, id, signinsettings.ProofOf(r))
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request, account int64) {
	limit, offset, ok := kit.PageParams(w, r, 50, 100)
	if !ok {
		return
	}
	items, total, err := h.s.List(r.Context(), account, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "app sessions", err)
		return
	}
	kit.OK(w, r, kit.Page[appsession.Session]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request, account int64, proof signinproof.Proof) {
	err := h.s.Remove(r.Context(), proof, account, r.PathValue("session_id"), authn.Actor(r))
	if errors.Is(err, appsession.ErrInvalid) {
		fail(w, r, http.StatusNotFound, "session_not_found")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "remove app session", err)
		return
	}
	kit.OK(w, r, nil)
}
