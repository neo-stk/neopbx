// Package identity holds the routes of sign-in through an OpenID Connect
// provider or an LDAP directory: the sign-in page's choices, the start
// and the callback of a provider's sign-in, a step-up through the
// provider, and the settings of providers and the directory.
package identity

import (
	"context"
	"crypto/subtle"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/firstowner"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

type handlers struct {
	d           *kit.Deps
	a           *authn.Service
	id          *identity.Service
	appComplete func(http.ResponseWriter, *http.Request, identity.Finished, error)
}

// Register adds the group's routes and plugs the directory and the
// provider's sign-out into the sign-in service.
func Register(d *kit.Deps, a *authn.Service, id *identity.Service, appComplete func(http.ResponseWriter, *http.Request, identity.Finished, error)) {
	if d.Housekeeping != nil {
		id.Housekeeping(d.Housekeeping)
	}
	if d.Store != nil {
		// Every directory account's DN key before the first sign-in: a DN
		// that two accounts hold waits for the job, which asks the
		// directory (decision P151)
		if err := identity.FillDNKeys(context.Background(), d.Store, id.Now(), nil); err != nil {
			logging.Logf("identity", "WARN: directory DN keys: %v", err)
		}
	}
	if d.Jobs != nil {
		id.OnAccounts(func() {
			if d.Calling != nil {
				d.Calling.Changed()
			}
			d.AccessChanged()
		})
		d.Job("directory entries", id.RunEntryChecks)
		d.Job("provider people", id.RunPeopleChecks)
		d.Job("directory sync", id.RunSyncs)
	}
	h := &handlers{d: d, a: a, id: id, appComplete: appComplete}
	a.SetProviderSignOut(h.signOutURL)
	id.SetLinked(h.linked)
	// A group mapping's first system role tells the owners (P151f)
	id.SetPromoted(func(ctx context.Context, tx *store.Tx, acct authn.Account, source, provider string) error {
		return signinsettings.RoleByMapping(ctx, tx, d, a, acct, source, provider)
	})
	id.SetEndedApps(func() {
		// The owners' notice of a first system role was queued with it
		securitymail.New(d).Wake()
		if d.Calling != nil {
			d.Calling.Changed()
		}
	})
	// A mapping that moves an account between companies leaves its
	// extensions there (#766)
	id.SetMoved(func(ctx context.Context, tx *store.Tx, account int64, actor auditlog.Actor) error {
		_, err := routeutil.ReleaseUnassigned(ctx, tx, d.Calling, actor, account)
		return err
	}, func() {
		if d.Calling != nil {
			d.Calling.Changed()
		}
		d.AccessChanged()
	})
	login := d.Limits.Login.Middleware
	d.Router.Get("/api/auth/sign-in-options", h.options)
	d.Router.Get("/api/auth/oidc/{id}/icon", h.getIcon(true))
	d.Router.Get("/api/auth/oidc/{id}/start", h.start, login)
	d.Router.Get("/api/auth/oidc/callback", h.callback)
	// The provider's own call: no session, no cookie; the logout token
	// proves who sent it
	d.Router.Post("/api/auth/oidc/{id}/backchannel-logout", h.backchannelLogout, kit.MachineCall,
		kit.TakesUpload("application/x-www-form-urlencoded"))
	d.Router.Get("/api/auth/oidc/step-up", h.stepUp, d.RequireAuth, a.SessionOnly)

	view, edit := d.RequirePermission("integration.view"), d.RequirePermission("integration.edit")
	d.Router.Get("/api/settings/oidc/providers", h.listProviders, view)
	// The routes that write or test sign-in settings say so here
	// (signinsettings, decision P151b)
	d.Router.Post("/api/settings/oidc/providers", h.createProvider, edit, signinsettings.Changes(d, a, signinsettings.AreaSingleSignOn))
	d.Router.Post("/api/settings/oidc/discover", h.discover, edit)
	d.Router.Get("/api/settings/oidc/redirect-url", h.redirectURL, view)
	d.Router.Get("/api/settings/oidc/providers/{id}", h.getProvider, view)
	d.Router.Patch("/api/settings/oidc/providers/{id}", h.updateProvider, edit, signinsettings.Changes(d, a, signinsettings.AreaSingleSignOn))
	d.Router.Delete("/api/settings/oidc/providers/{id}", h.deleteProvider, edit, signinsettings.Changes(d, a, signinsettings.AreaSingleSignOn))
	d.Router.Get("/api/settings/oidc/providers/{id}/icon", h.getIcon(false), view)
	d.Router.Put("/api/settings/oidc/providers/{id}/icon", h.setIcon, edit, signinsettings.Changes(d, a, signinsettings.AreaSingleSignOn),
		kit.TakesUpload("*/*"))
	d.Router.Delete("/api/settings/oidc/providers/{id}/icon", h.removeIcon, edit, signinsettings.Changes(d, a, signinsettings.AreaSingleSignOn))
	d.Router.Get("/api/settings/ldap", h.getDirectory, view)
	d.Router.Patch("/api/settings/ldap", h.saveDirectory, edit, signinsettings.Changes(d, a, signinsettings.AreaDirectory))
	d.Router.Post("/api/settings/ldap/sync", h.syncDirectory, edit, signinsettings.Changes(d, a, signinsettings.AreaDirectory))
	d.Router.Post("/api/settings/ldap/test", h.testDirectory, edit, signinsettings.Tests(signinsettings.AreaDirectory))
}

// cookieName holds the states of the provider sign-ins the browser
// started, so a callback in another browser does nothing. It keeps the
// newest maxHeldStates, dot-separated: two tabs that each start a step-up
// both get their answer, and each callback takes out only its own.
const (
	cookieName = "neopbx_oidc"
	cookiePath = "/api/auth/oidc"
	// CallbackPath is where providers send the browser back to.
	CallbackPath = "/api/auth/oidc/callback"
	// maxHeldStates is how many sign-ins one browser can have going at
	// once; the oldest falls out
	maxHeldStates = 4
)

// heldStates are the states the request's cookie holds, newest first.
func heldStates(r *http.Request) []string {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	var out []string
	for _, s := range strings.Split(c.Value, ".") {
		if s != "" && len(out) < maxHeldStates {
			out = append(out, s)
		}
	}
	return out
}

// setHeld writes the states into the cookie, or clears it when none are left.
func setHeld(w http.ResponseWriter, r *http.Request, states []string) {
	c := &http.Cookie{Name: cookieName, Path: cookiePath, HttpOnly: true, Secure: kit.Secure(r), SameSite: http.SameSiteLaxMode}
	if len(states) == 0 {
		c.MaxAge, c.Expires = -1, time.Unix(0, 0)
	} else {
		c.Value, c.MaxAge = strings.Join(states, "."), int(identity.SignInLifetime/time.Second)
	}
	http.SetCookie(w, c)
}

// SetSignInCookie adds the state of a sign-in the browser starts to the
// ones it holds.
func SetSignInCookie(w http.ResponseWriter, r *http.Request, state string) {
	states := append([]string{state}, heldStates(r)...)
	if len(states) > maxHeldStates {
		states = states[:maxHeldStates]
	}
	setHeld(w, r, states)
}

// takeState takes the state out of the ones the browser holds and answers
// whether it held it. A browser that holds none gets its cookie cleared.
func takeState(w http.ResponseWriter, r *http.Request, state string) bool {
	held := heldStates(r)
	found := false
	rest := held[:0:0]
	for _, s := range held {
		if state != "" && subtle.ConstantTimeCompare([]byte(s), []byte(state)) == 1 {
			found = true
			continue
		}
		rest = append(rest, s)
	}
	if found || len(held) == 0 {
		setHeld(w, r, rest)
	}
	return found
}

// redirectURL is the callback address on the host the browser used.
func RedirectURL(r *http.Request) string {
	scheme := "http"
	if kit.Secure(r) {
		scheme = "https"
	}
	return scheme + "://" + kit.Host(r) + CallbackPath
}

// registeredRedirectURL is the callback address to register at a
// provider, which the provider settings show: on the console address when
// one is set (NEOPBX_PUBLIC_URL or the saved setting, the address mails
// link to), else on the host the browser used. A sign-in itself comes back
// to the host it started on (redirectURL), where its cookie is.
func (h *handlers) registeredRedirectURL(r *http.Request) string {
	if set, err := h.a.Settings(r.Context()); err == nil && set.PublicURL != "" {
		return strings.TrimSuffix(set.PublicURL, "/") + CallbackPath
	}
	return RedirectURL(r)
}

// redirectURLView is the callback address to register at a provider.
type redirectURLView struct {
	RedirectURL string `json:"redirect_url"`
}

// redirectURL answers the callback address to register at a provider
// before one is saved (#236): the address a saved provider shows.
func (h *handlers) redirectURL(w http.ResponseWriter, r *http.Request) {
	kit.OK(w, r, redirectURLView{RedirectURL: h.registeredRedirectURL(r)})
}

// SafeReturn is a path on this server to send the browser to after the
// sign-in: it starts with one slash, has no scheme or host and no
// backslash or control character, and lies under the console's base path
// (ConsolePath) also once the browser resolves its dot segments. Anything
// else is the console's start page, base + "/".
func SafeReturn(raw, base string) string {
	home := base + "/"
	if raw == "" || len(raw) > 1000 || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") ||
		strings.ContainsAny(raw, "\\\r\n\t\x00") {
		return home
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return home
	}
	if clean := path.Clean(u.Path); base != "" && clean != base && !strings.HasPrefix(clean, base+"/") {
		return home
	}
	return raw
}

// UIBase is the base path the console is served under, "" at the root
// (kit.Deps.UIBase).
func UIBase(d *kit.Deps) string {
	return d.ConsolePath("")
}

// ConsolePath is the console's page p ("/login?error=...") as the browser
// reaches it: under the base path the web app was built for, so every
// redirect of the server into the console stays under it (#2563).
func ConsolePath(d *kit.Deps, p string) string {
	return UIBase(d) + p
}

type ProviderChoice struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	IconURL string `json:"icon_url"`
}

type signInOptions struct {
	Providers []ProviderChoice `json:"providers"`
	Directory bool             `json:"directory"`
}

// options answers what the sign-in page offers besides the password: the
// enabled providers in their order, and whether the directory signs in.
func (h *handlers) options(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	providers, err := ProviderChoices(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "providers", err)
		return
	}
	out := signInOptions{Providers: providers}
	dir, err := identity.LoadDirectory(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "directory", err)
		return
	}
	out.Directory = dir.Enabled
	kit.OK(w, r, out)
}

// ProviderChoices gives both sign-in screens the same enabled providers.
func ProviderChoices(ctx context.Context, db store.Querier) ([]ProviderChoice, error) {
	list, _, err := identity.ListProviders(ctx, db, 100, 0)
	if err != nil {
		return nil, err
	}
	out := []ProviderChoice{}
	for _, p := range list {
		if p.Enabled {
			out = append(out, ProviderChoice{ID: routeutil.IDText(p.ID), Name: p.Name,
				IconURL: iconURL("/api/auth/oidc/", p.ID, p.IconSHA256)})
		}
	}
	return out, nil
}

// failPage sends the browser to the sign-in page with the reason.
func (h *handlers) failPage(w http.ResponseWriter, r *http.Request, code string) {
	http.Redirect(w, r, ConsolePath(h.d, "/login?error="+url.QueryEscape(code)), http.StatusFound)
}

// start sends the browser to the provider. ?return_to= is the path to
// open after the sign-in, ?remember=1 makes it a remembered session.
func (h *handlers) start(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		h.failPage(w, r, identity.ErrProviderOff.Error())
		return
	}
	q := r.URL.Query()
	target, state, err := h.id.Start(r.Context(), identity.StartRequest{
		ProviderID: id, Purpose: identity.PurposeSignIn, ReturnTo: SafeReturn(q.Get("return_to"), UIBase(h.d)),
		RedirectURL: RedirectURL(r), Remember: q.Get("remember") == "1",
	})
	if err != nil {
		if !errors.Is(err, identity.ErrProviderOff) {
			routeutil.Internal(w, r, "start", err)
			return
		}
		h.failPage(w, r, identity.ErrProviderOff.Error())
		return
	}
	SetSignInCookie(w, r, state)
	http.Redirect(w, r, target, http.StatusFound)
}

// stepUp sends a provider account to its provider to sign in again; the
// callback then counts as a step-up of this session.
func (h *handlers) stepUp(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	returnTo := SafeReturn(r.URL.Query().Get("return_to"), UIBase(h.d))
	if p.Account.IdentitySource != authn.SourceOIDC {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.not_provider_account", "not_provider_account")
		return
	}
	target, state, err := h.id.Start(r.Context(), identity.StartRequest{
		ProviderID: p.Account.IdentityProviderID, Purpose: identity.PurposeStepUp, SessionID: p.Session.ID,
		ReturnTo: returnTo, RedirectURL: RedirectURL(r),
	})
	if errors.Is(err, identity.ErrProviderOff) {
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.provider_unavailable", "provider_unavailable")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "step-up", err)
		return
	}
	SetSignInCookie(w, r, state)
	http.Redirect(w, r, target, http.StatusFound)
}

// withQuery adds name=value to a path.
func withQuery(path, name, value string) string {
	// The query goes before a fragment, which the console would else read
	// it as a part of
	path, fragment, found := strings.Cut(path, "#")
	if found {
		fragment = "#" + fragment
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + name + "=" + url.QueryEscape(value) + fragment
}

// callback takes the provider's answer. It works only in the browser
// whose cookie holds the state; any other goes back to the sign-in page.
func (h *handlers) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	held := takeState(w, r, state)
	ctx := r.Context()
	actor := auditlog.Actor{Via: auditlog.ViaSession, IP: kit.ClientIP(r)}
	var f identity.Finished
	refuse := func(code string, providerID int64) {
		details := map[string]any{"reason": code}
		if f.Subject != "" {
			// Who it was at the provider, so an admin can link their account
			details["subject"], details["username"] = f.Subject, f.Username
		}
		_ = auditlog.Write(ctx, h.d.Store, actor, auditlog.Entry{Action: "auth.provider_sign_in_failed", TargetType: "oidc_provider",
			TargetID: idOrEmpty(providerID), Details: details})
		h.failPage(w, r, code)
	}
	if !held {
		refuse(identity.ErrSignInEnded.Error(), 0)
		return
	}
	if q.Get("error") != "" || q.Get("code") == "" {
		// The provider said no; the stored sign-in is used up all the same
		f, ok := h.id.Drop(ctx, state)
		if ok && (f.Purpose == identity.PurposeAppSignIn || f.Purpose == identity.PurposeAppStepUp) && h.appComplete != nil {
			h.appComplete(w, r, f, identity.ErrRefused)
			return
		}
		if ok && f.Purpose == identity.PurposeStepUp {
			// Back to the page the step-up started on, which still has
			// the change
			h.finishStepUp(w, r, f, identity.ErrRefused)
			return
		}
		refuse(identity.ErrRefused.Error(), 0)
		return
	}
	var err error
	f, err = h.id.Finish(ctx, state, q.Get("code"), kit.ClientIP(r))
	if f.Outcome.Linked {
		if h.d.Calling != nil {
			h.d.Calling.Changed()
		}
		securitymail.New(h.d).Wake()
		// An account that moved to the provider's sign-in has no password
		// here: the installer's file with one goes (#2536)
		firstowner.Forget(h.d.Store, h.d.DataDir(), auditlog.Actor{ID: f.Account.ID, Name: f.Account.Username}, f.Account.ID,
			f.Account.Username)(ctx)
	}
	if (f.Purpose == identity.PurposeAppSignIn || f.Purpose == identity.PurposeAppStepUp) && h.appComplete != nil {
		h.appComplete(w, r, f, err)
		return
	}
	if f.Purpose == identity.PurposeStepUp {
		h.finishStepUp(w, r, f, err)
		return
	}
	switch {
	case err == nil:
	case errors.Is(err, authn.ErrDisabled):
		refuse("account_disabled", f.Provider.ID)
		return
	case errors.Is(err, authn.ErrNoAccount):
		refuse("no_account", f.Provider.ID)
		return
	case errors.Is(err, authn.ErrCollision):
		refuse("account_signs_in_otherwise", f.Provider.ID)
		return
	case errors.Is(err, identity.ErrSignInEnded), errors.Is(err, identity.ErrProviderOff),
		errors.Is(err, identity.ErrRefused), errors.Is(err, identity.ErrUnusableName):
		code := identity.ErrRefused.Error()
		for _, e := range []error{identity.ErrSignInEnded, identity.ErrProviderOff, identity.ErrUnusableName} {
			if errors.Is(err, e) {
				code = e.Error()
			}
		}
		refuse(code, f.Provider.ID)
		return
	default:
		routeutil.Internal(w, r, "provider sign-in", err)
		return
	}
	a := f.Account
	sess, err := h.a.StartSession(w, r, a, f.Remember, false)
	if err != nil {
		routeutil.Internal(w, r, "session", err)
		return
	}
	actor.ID, actor.Name = a.ID, a.Username
	bound := false
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if bound, err = identity.BindSession(ctx, tx, a.ID, sess.ID, f.Provider.ID, f.SIDHash); err != nil || !bound {
			return err
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "auth.signed_in", TargetType: "session", TargetID: routeutil.IDText(sess.ID),
			Details: map[string]any{"remember": f.Remember, "identity_source": authn.SourceOIDC, "provider_id": routeutil.IDText(f.Provider.ID),
				"account_created": f.Outcome.Created, "account_linked": f.Outcome.Linked}})
	})
	if err != nil {
		routeutil.Internal(w, r, "session", err)
		return
	}
	if !bound {
		// The person signed out at the provider before this sign-in was
		// done
		session.ClearCookie(w, kit.Secure(r))
		refuse(identity.ErrSignInEnded.Error(), f.Provider.ID)
		return
	}
	http.Redirect(w, r, SafeReturn(f.ReturnTo, UIBase(h.d)), http.StatusFound)
}

// The answers of a step-up through a provider, in ?step_up= of the page
// it comes back to. The console says each in the person's words.
const (
	StepUpDone = "done"
	// StepUpNotAgain: the provider let the person through on an older
	// sign-in instead of asking them to sign in again.
	StepUpNotAgain = "not_signed_in_again"
	// StepUpOtherPerson: someone else signed in at the provider.
	StepUpOtherPerson = "other_person"
	// StepUpTooLate: the step-up took longer than the sign-in waits.
	StepUpTooLate = "too_late"
	// StepUpRefused: the provider said no, the person cancelled there,
	// or its answer did not pass the checks.
	StepUpRefused = "refused"
	// StepUpUnavailable: the provider could not be reached or is off.
	StepUpUnavailable = "unavailable"
	// StepUpNoSignInTime: the provider confirmed but its token says nothing
	// of when the person signed in (no auth_time).
	StepUpNoSignInTime = "no_sign_in_time"
	// StepUpSignedOut: the session the step-up was for ended before the
	// provider answered, or this browser has another one now. An app's
	// step-up answers it when its app session ended.
	StepUpSignedOut = "signed_out"
)

// StepUpAnswer is the answer of a failed step-up, "" for an error that is
// none of the known refusals. The apps' step-up through the provider
// answers with the same words.
func StepUpAnswer(err error) string {
	switch {
	case errors.Is(err, identity.ErrNotAgain):
		return StepUpNotAgain
	case errors.Is(err, identity.ErrNoSignInTime):
		return StepUpNoSignInTime
	case errors.Is(err, identity.ErrSessionEnded):
		return StepUpSignedOut
	case errors.Is(err, identity.ErrNotYours):
		return StepUpOtherPerson
	case errors.Is(err, identity.ErrSignInEnded):
		return StepUpTooLate
	case errors.Is(err, identity.ErrProviderOff):
		return StepUpUnavailable
	case errors.Is(err, identity.ErrRefused), errors.Is(err, identity.ErrUnusableName):
		return StepUpRefused
	}
	return ""
}

func (h *handlers) finishStepUp(w http.ResponseWriter, r *http.Request, f identity.Finished, err error) {
	back := SafeReturn(f.ReturnTo, UIBase(h.d))
	p := authn.From(r)
	// The browser's session must still be the one that asked: signed out
	// or signed in anew in between, the answer is no use to it
	if !errors.Is(err, identity.ErrNotYours) && (p == nil || p.Session == nil || p.Session.ID != f.SessionID) {
		err = identity.ErrSessionEnded
	}
	if err != nil {
		answer := StepUpAnswer(err)
		if answer == "" {
			routeutil.Internal(w, r, "provider step-up", err)
			return
		}
		// Written against the session that asked; a browser that signed
		// in anew (perhaps as someone else) is not the one that failed
		actor, target := auditlog.Actor{Via: auditlog.ViaSession, IP: kit.ClientIP(r)}, idOrEmpty(f.SessionID)
		if p != nil && p.Session != nil && p.Session.ID == f.SessionID {
			actor = authn.Actor(r)
		}
		_ = auditlog.Write(r.Context(), h.d.Store, actor, auditlog.Entry{Action: "auth.step_up_failed", TargetType: "session",
			TargetID: target, Details: map[string]any{"identity_source": authn.SourceOIDC, "reason": answer}})
		http.Redirect(w, r, withQuery(back, "step_up", answer), http.StatusFound)
		return
	}
	ctx := r.Context()
	if err := h.a.Sessions().SetStepUp(ctx, f.SessionID); err != nil {
		routeutil.Internal(w, r, "step-up", err)
		return
	}
	_ = auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "auth.stepped_up", TargetType: "session",
		TargetID: routeutil.IDText(f.SessionID), Details: map[string]any{"identity_source": authn.SourceOIDC}})
	http.Redirect(w, r, withQuery(back, "step_up", StepUpDone), http.StatusFound)
}

func idOrEmpty(id int64) string {
	if id == 0 {
		return ""
	}
	return routeutil.IDText(id)
}

// signOutURL is the provider's sign-out address of a session signed in
// through a provider that signs out there too.
func (h *handlers) signOutURL(r *http.Request, sessionID int64) string {
	var provider *int64
	if err := h.d.Store.QueryRow(r.Context(), `SELECT identity_provider_id FROM sessions WHERE id = ?`, sessionID).Scan(&provider); err != nil || provider == nil {
		return ""
	}
	scheme := "http"
	if kit.Secure(r) {
		scheme = "https"
	}
	return h.id.SignOutURL(r.Context(), *provider, scheme+"://"+kit.Host(r)+ConsolePath(h.d, "/login"))
}

// linked mails the account that a provider's person took it over and that
// every earlier way to sign in to it ended. The account's address is the
// provider's verified one and the one the account had confirmed, so the
// person who signed in and the account's former holder both read it.
func (h *handlers) linked(ctx context.Context, tx *store.Tx, a authn.Account, provider string, ended lifecycle.Ended) error {
	set, err := h.a.Settings(ctx)
	if err != nil {
		return err
	}
	_, err = securitymail.New(h.d).Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindIdentityLinked, Account: a, Name: provider,
		BaseURL: set.PublicURL, At: h.a.Now(), PINsReset: ended.VoicemailPIN || ended.HotDeskPIN})
	return err
}
