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
// back to its own address under CallbackPath. The answer counts only in the
// session that started it, and only from the provider it started at.

// CallbackPath is followed by a provider's key: each has a redirect address
// of its own.
const CallbackPath = "/api/lookup/callback"

// settingsPage is the page a sign-in goes back to, with its outcome.
const settingsPage = "/admin/settings/integrations?lookup_sign_in="

// serverURL is this server's address, under which every redirect address it
// names is: the console address when one is set, else the host the browser
// used.
func (h *handlers) serverURL(r *http.Request) (string, error) {
	set, err := h.a.Settings(r.Context())
	if err != nil {
		return "", err
	}
	if set.PublicURL != "" {
		return strings.TrimSuffix(set.PublicURL, "/"), nil
	}
	scheme := "http"
	if kit.Secure(r) {
		scheme = "https"
	}
	return scheme + "://" + kit.Host(r), nil
}

// callbackURL is the redirect address with a provider's key.
func callbackURL(server, key string) string { return server + CallbackPath + "/" + key }

// redirectURL makes the address and key of a provider about to be added,
// because a provider gives out a client only for an address.
func (h *handlers) redirectURL(w http.ResponseWriter, r *http.Request) {
	server, err := h.serverURL(r)
	if err != nil {
		routeutil.Internal(w, r, "redirect address", err)
		return
	}
	key := lookup.NewRedirectKey()
	kit.OK(w, r, map[string]string{"redirect_url": callbackURL(server, key), "redirect_key": key})
}

func (h *handlers) signIn(w http.ResponseWriter, r *http.Request) {
	p, ok := h.provider(w, r)
	if !ok {
		return
	}
	server, err := h.serverURL(r)
	if err != nil {
		routeutil.Internal(w, r, "redirect address", err)
		return
	}
	if u, err := url.Parse(server); err != nil || !strings.EqualFold(u.Host, kit.Host(r)) {
		// The browser would come back to an address its session is not
		// for
		kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.lookup_sign_in_address", kit.Vars{"address": server}), "lookup_sign_in_address")
		return
	}
	if p.OAuth == nil {
		fail(w, r, "sign-in", lookup.ErrNoSignIn)
		return
	}
	if p.SendSentiment && !mayReadScores(authn.Grants(r), p.Departments) {
		// The scores would go to the account that signs in
		fail(w, r, "sign-in", errScoresNotAllowed)
		return
	}
	target, err := h.d.Lookup.StartSignIn(r.Context(), p, authn.From(r).Session.ID, callbackURL(server, p.OAuth.RedirectKey))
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
	var ended lookup.Ended
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if ended, err = lookup.SignOut(ctx, tx, p.ID); err != nil {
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
	h.answerEnded(w, r, p, ended)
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
	answer := lookup.SignInAnswer{State: q.Get("state"), Code: code, Path: r.URL.Path, Issuers: q["iss"]}
	p, err := h.d.Lookup.FinishSignIn(ctx, answer, who.Session.ID, who.Account.Username, func(tx *store.Tx, p lookup.Provider) error {
		// The switch may have gone on since the sign-in started
		if now, err := lookup.Get(ctx, tx, p.ID); err != nil {
			return err
		} else if now.SendSentiment && !mayReadScores(grants, now.Departments) {
			return errScoresNotAllowed
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "lookup_provider.signed_in", TargetType: "lookup_provider",
			TargetID: routeutil.IDText(p.ID), Details: map[string]any{"name": p.Name}})
	})
	if errors.Is(err, lookup.ErrSignInEnded) || errors.Is(err, errScoresNotAllowed) {
		back("ended")
		return
	}
	if err != nil {
		outcome := lookup.FailureCode(err)
		if errors.Is(err, lookup.ErrOtherProvider) {
			outcome = "other_provider"
		}
		h.d.Lookup.LogSignIn(p.ID, err)
		back(outcome)
		return
	}
	back("done")
}
