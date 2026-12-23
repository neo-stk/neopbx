package routeutil

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// OwnExtension is the extension of the request's account, for routes where
// a person acts on their own extension without a permission: their calls,
// phones and keys, voicemail, forwarding, recordings. found is false when
// the account has none, and for a request that may not act for itself
// (access.Grants.ActsForSelf): a scoped API token counts as having no
// extension of its own, so the route asks for the permission it needs for
// anyone's extension (#354).
func OwnExtension(r *http.Request, q store.Querier) (calling.Extension, bool, error) {
	p := authn.From(r)
	if p == nil || !p.Grants.ActsForSelf() {
		return calling.Extension{}, false, nil
	}
	return calling.ExtensionOfAccount(r.Context(), q, p.Account.ID)
}

// OwnCalls is what makes a call or a recording the request's person's own:
// the extensions they have and had (calling.Own). Nothing is for a request
// that may not act for itself, as in OwnExtension.
func OwnCalls(r *http.Request, q store.Querier) (calling.Own, error) {
	p := authn.From(r)
	if p == nil || !p.Grants.ActsForSelf() {
		return calling.Own{}, nil
	}
	return calling.OwnOf(r.Context(), q, p.Account.ID)
}

// RefuseTokenNotForSelf answers 403 token_not_for_self and reports true
// for a request that may not act for itself (a scoped API token), so a
// route of the account's own extension tells such a token why it is
// refused instead of saying the account has no extension (#1051).
func RefuseTokenNotForSelf(w http.ResponseWriter, r *http.Request) bool {
	if p := authn.From(r); p == nil || p.Grants.ActsForSelf() {
		return false
	}
	Fail(w, r, http.StatusForbidden, "api_errors.token_not_for_self", "token_not_for_self")
	return true
}
