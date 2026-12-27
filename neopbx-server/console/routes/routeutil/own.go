package routeutil

import (
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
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
	own, err := calling.OwnOf(r.Context(), q, p.Account.ID)
	if s := p.Grants.OwnScope("recording.view"); !s.All {
		own.Recordings = &s
	}
	return own, err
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

// Person is the request's person as the call engine knows them, for their
// own part of the live calls: the extensions they have and had, since a
// call that runs while its extension changes hands stays theirs (#2777).
// Nobody is for a request that may not act for itself, as in OwnExtension.
func Person(r *http.Request, q store.Querier) (engine.Person, error) {
	own, err := OwnCalls(r, q)
	return own.Person(), err
}

// CallActor is the extension that acts on live calls: the one named, else
// the one that makes the first call the person's own, else the one they
// have. own says that the person acts for themselves on each of the calls
// (engine.CallSnapshot.OwnPart); everything else needs call.control, also
// for the extension they have now when the call is of someone who had it
// before (#2777). Without a call only the extension they have is theirs. calling.ErrExtensionNotFound is for no such extension.
func CallActor(r *http.Request, q store.Querier, asked string, calls ...engine.CallSnapshot) (person engine.Person, x calling.Extension, own bool, err error) {
	if person, err = Person(r, q); err != nil {
		return person, x, false, err
	}
	now, has, err := OwnExtension(r, q)
	if err != nil {
		return person, x, false, err
	}
	current := ""
	if has {
		current = IDText(now.ID)
	}
	if asked == "" && len(calls) > 0 {
		asked = calls[0].PartOf(person)
	}
	if asked == "" {
		asked = current
	}
	id, ok := ParseID(asked)
	if !ok {
		return person, x, false, calling.ErrExtensionNotFound
	}
	own = len(calls) > 0 || asked == current
	for _, c := range calls {
		own = own && c.OwnPart(person, current, asked)
	}
	switch {
	case has && now.ID == id:
		return person, now, own, nil
	case own:
		// Theirs until the call ends, also when the extension is gone
		x, err = calling.GetExtension(r.Context(), q, id)
		if errors.Is(err, calling.ErrExtensionNotFound) {
			return person, calling.Extension{ID: id}, own, nil
		}
		return person, x, own, err
	}
	x, err = calling.GetExtension(r.Context(), q, id)
	return person, x, own, err
}
