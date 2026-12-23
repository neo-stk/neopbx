package lookup

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/lookup"
)

// The sign-in of the server at a provider with OAuth 2 (authorization
// code, docs/lookup.md): an admin starts it from the settings after a
// step-up, signs in at the provider, and the provider sends the browser
// back to CallbackPath. The answer counts only in the session that
// started it.

// CallbackPath is where providers send the browser back to.
const CallbackPath = "/api/lookup/callback"

// settingsPage is the page a sign-in goes back to, with its outcome.
const settingsPage = "/admin/settings/integrations?lookup_sign_in="

// callbackURL is this server's own callback, the only redirect address the
// server ever names: on the console address when one is set, else on the
// host the browser used.
func (h *handlers) callbackURL(r *http.Request) (string, error) {
	set, err := h.a.Settings(r.Context())
	if err != nil {
		return "", err
	}
	if set.PublicURL != "" {
		return strings.TrimSuffix(set.PublicURL, "/") + CallbackPath, nil
	}
	scheme := "http"
	if kit.Secure(r) {
		scheme = "https"
	}
	return scheme + "://" + kit.Host(r) + CallbackPath, nil
}

func (h *handlers) redirectURL(w http.ResponseWriter, r *http.Request) {
	u, err := h.callbackURL(r)
	if err != nil {
		routeutil.Internal(w, r, "redirect address", err)
		return
	}
	kit.OK(w, r, map[string]string{"redirect_url": u})
}

func (h *handlers) signIn(w http.ResponseWriter, r *http.Request) {
	p, ok := h.provider(w, r)
	if !ok {
		return
	}
	back, err := h.callbackURL(r)
	if err != nil {
		routeutil.Internal(w, r, "redirect address", err)
		return
	}
	if u, err := url.Parse(back); err != nil || !strings.EqualFold(u.Host, kit.Host(r)) {
		// The browser would come back to an address its session is not
		// for
		address := strings.TrimSuffix(back, CallbackPath)
		kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.lookup_sign_in_address", kit.Vars{"address": address}), "lookup_sign_in_address")
		return
	}
	target, err := h.d.Lookup.StartSignIn(r.Context(), p, authn.From(r).Session.ID, back)
	if err != nil {
		fail(w, r, "sign-in", err)
		return
	}
	kit.OK(w, r, map[string]string{"authorize_url": target})
}

func (h *handlers) signOut(w http.ResponseWriter, r *http.Request) {
	p, ok := h.provider(w, r)
	if !ok {
		return
	}
	if p.OAuth == nil {
		fail(w, r, "sign-out", lookup.ErrNoSignIn)
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := lookup.SignOut(ctx, tx, p.ID); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "lookup_provider.signed_out", TargetType: "lookup_provider",
			TargetID: routeutil.IDText(p.ID), Details: map[string]any{"name": p.Name}})
	})
	if err != nil {
		fail(w, r, "sign-out", err)
		return
	}
	h.d.Lookup.Invalidate()
	h.answer(w, r, p.ID, http.StatusOK)
}

// callback takes the provider's answer. It always ends on the settings
// page, which says how it went; the query holds only the outcome, so the
// code and the state stay out of the address the page shows.
func (h *handlers) callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	back := func(outcome string) {
		http.Redirect(w, r, h.d.ConsolePath(settingsPage+url.QueryEscape(outcome)+"#caller-lookup"), http.StatusSeeOther)
	}
	who, grants := authn.From(r), authn.Grants(r)
	if who == nil || who.Session == nil || who.Impersonator != nil || !grants.Has("integration.edit") {
		back("ended")
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	code := q.Get("code")
	if q.Get("error") != "" {
		code = ""
	}
	p, err := h.d.Lookup.FinishSignIn(ctx, q.Get("state"), who.Session.ID, code, who.Account.Username, func(tx *store.Tx, p lookup.Provider) error {
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "lookup_provider.signed_in", TargetType: "lookup_provider",
			TargetID: routeutil.IDText(p.ID), Details: map[string]any{"name": p.Name}})
	})
	if errors.Is(err, lookup.ErrSignInEnded) {
		back("ended")
		return
	}
	if err != nil {
		outcome := lookup.FailureCode(err)
		h.d.Lookup.LogSignIn(p.ID, err)
		back(outcome)
		return
	}
	back("done")
}
