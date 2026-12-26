package appsignin

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	identityroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The step-up of an app session through the account's identity provider
// (docs/app-sign-in.md, "Step-up through the identity provider"): the app
// starts it with PKCE and a state, the system browser signs the person in
// again at the provider (prompt=login, max_age=300, auth_time checked like
// the console's step-up), and the server sends the browser back to the app
// with a one-time code. POST /api/app/step-up takes the code with the
// verifier, from the same app session.
const (
	stepUpBrowserGrant = "step_up_browser"
	stepUpCodeGrant    = "step_up_code"
	stepUpBrowserPath  = "/api/app/step-up/provider/browser"
	// stepUpCodeLifetime is how long the code the app gets back works.
	stepUpCodeLifetime = time.Minute
)

// stepUpFlow is what binds a step-up through the provider to the app
// session that started it.
type stepUpFlow struct {
	AppSessionID string `json:"app_session_id"`
	// AppSessionCreated tells a session apart from a later one with the
	// same id
	AppSessionCreated time.Time `json:"app_session_created"`
	AccountID         int64     `json:"account_id"`
	ProviderID        int64     `json:"provider_id"`
	ReturnURL         string    `json:"return_url"`
	State             string    `json:"state"`
	Challenge         string    `json:"code_challenge"`
	Origin            string    `json:"origin"`
}

// providerProof is the provider's answer the app hands in to step up.
type providerProof struct {
	Code      string `json:"code"`
	Verifier  string `json:"code_verifier"`
	State     string `json:"state"`
	ReturnURL string `json:"return_url"`
}

func (h *handlers) stepUpProviderStart(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	if p.Account.IdentitySource != authn.SourceOIDC {
		fail(w, r, http.StatusConflict, "not_provider_account")
		return
	}
	var in struct {
		ReturnURL string `json:"return_url"`
		State     string `json:"state"`
		Challenge string `json:"code_challenge"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	s, err := h.settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "app settings", err)
		return
	}
	returnURL, ok := normalizeReturn(in.ReturnURL)
	if !ok || !slices.Contains(s.ReturnURLs, returnURL) {
		fail(w, r, http.StatusBadRequest, "app_return_invalid")
		return
	}
	challenge, err := base64.RawURLEncoding.Strict().DecodeString(in.Challenge)
	if err != nil || len(challenge) != sha256.Size || len(in.State) < 16 || len(in.State) > 128 || !pkceText.MatchString(in.State) {
		fail(w, r, http.StatusBadRequest, "app_provider_invalid")
		return
	}
	origin, secure := appsession.SecureOrigin(routeutil.BaseURL(r, ""))
	if !secure {
		fail(w, r, http.StatusBadRequest, "app_https_required")
		return
	}
	prov, found, err := identity.GetProvider(ctx, h.d.Store, p.Account.IdentityProviderID)
	if err != nil {
		routeutil.Internal(w, r, "app step-up provider", err)
		return
	}
	if !found || !prov.Enabled {
		fail(w, r, http.StatusServiceUnavailable, "provider_unavailable")
		return
	}
	data, _ := json.Marshal(stepUpFlow{AppSessionID: p.App.ID, AppSessionCreated: p.App.CreatedAt.Time, AccountID: p.Account.ID,
		ProviderID: prov.ID, ReturnURL: returnURL, State: in.State, Challenge: in.Challenge, Origin: origin})
	ticket, err := h.s.Issue(ctx, appsession.Grant{Purpose: stepUpBrowserGrant, AccountID: p.Account.ID,
		AuthVersion: p.Account.AppAuthVersion, Data: data, ExpiresAt: h.a.Now().Add(browserLifetime)}, auditlog.Actor{})
	if errors.Is(err, appsession.ErrInvalid) {
		fail(w, r, http.StatusUnauthorized, "token_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "app step-up start", err)
		return
	}
	kit.OK(w, r, struct {
		BrowserURL string `json:"browser_url"`
	}{origin + stepUpBrowserPath + "?ticket=" + ticket})
}

// stepUpProviderBrowser is where the system browser starts: it sends it on
// to the provider with the server's own state cookie, nonce and PKCE.
func (h *handlers) stepUpProviderBrowser(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method != http.MethodGet {
		// A HEAD must not use up the ticket
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ctx := r.Context()
	g, err := h.s.Take(ctx, r.URL.Query().Get("ticket"), stepUpBrowserGrant)
	var f stepUpFlow
	origin, secure := appsession.SecureOrigin(routeutil.BaseURL(r, ""))
	if err != nil || json.Unmarshal(g.Data, &f) != nil || !secure || f.Origin != origin {
		appRedirect(w, identityroutes.ConsolePath(h.d, "/login?error="+identity.ErrSignInEnded.Error()))
		return
	}
	target, state, err := h.id.Start(ctx, identity.StartRequest{ProviderID: f.ProviderID, Purpose: identity.PurposeAppStepUp,
		ReturnTo: string(g.Data), RedirectURL: identityroutes.RedirectURL(r)})
	if err != nil {
		h.stepUpReturn(w, r, f, url.Values{"error": {stepUpAnswerOf(err)}})
		return
	}
	identityroutes.SetSignInCookie(w, r, state)
	appRedirect(w, target)
}

// stepUpAnswerOf is the app's word for a failed step-up, as the console's.
func stepUpAnswerOf(err error) string {
	if a := identityroutes.StepUpAnswer(err); a != "" {
		return a
	}
	return identityroutes.StepUpRefused
}

// stepUpComplete takes the provider's answer of an app's step-up and sends
// the browser back to the app: a one-time code, or why it did not work.
func (h *handlers) stepUpComplete(w http.ResponseWriter, r *http.Request, fin identity.Finished, stepErr error) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	ctx := r.Context()
	var f stepUpFlow
	origin, secure := appsession.SecureOrigin(routeutil.BaseURL(r, ""))
	if json.Unmarshal([]byte(fin.ReturnTo), &f) != nil || !secure || f.Origin != origin {
		appRedirect(w, identityroutes.ConsolePath(h.d, "/login?error="+identity.ErrSignInEnded.Error()))
		return
	}
	answer := ""
	switch {
	case stepErr != nil:
		answer = stepUpAnswerOf(stepErr)
	case fin.Account.ID != f.AccountID:
		answer = identityroutes.StepUpOtherPerson
	}
	var version int64
	if answer == "" || answer == identityroutes.StepUpRefused {
		alive, v, err := h.appSessionAlive(ctx, f)
		if err != nil {
			routeutil.Internal(w, r, "app step-up", err)
			return
		}
		if !alive {
			answer = identityroutes.StepUpSignedOut
		}
		version = v
	}
	if answer != "" {
		_ = auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaApp, IP: kit.ClientIP(r)}, auditlog.Entry{
			Action: "app_session.step_up_failed", TargetType: "app_session", TargetID: f.AppSessionID,
			Details: map[string]any{"method": "provider", "reason": answer}})
		h.stepUpReturn(w, r, f, url.Values{"error": {answer}})
		return
	}
	if err := identity.FollowAppSession(ctx, h.d.Store, f.AppSessionID, f.ProviderID, fin.SIDHash); err != nil {
		routeutil.Internal(w, r, "app step-up", err)
		return
	}
	if err := identity.SignedInAtProvider(ctx, h.d.Store, f.AccountID, h.a.Now()); err != nil {
		routeutil.Internal(w, r, "app step-up", err)
		return
	}
	data, _ := json.Marshal(f)
	code, err := h.s.Issue(ctx, appsession.Grant{Purpose: stepUpCodeGrant, AccountID: f.AccountID, AuthVersion: version, Data: data,
		ExpiresAt: h.a.Now().Add(stepUpCodeLifetime)}, auditlog.Actor{})
	if errors.Is(err, appsession.ErrInvalid) {
		h.stepUpReturn(w, r, f, url.Values{"error": {identityroutes.StepUpSignedOut}})
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "app step-up", err)
		return
	}
	h.stepUpReturn(w, r, f, url.Values{"code": {code}})
}

// appSessionAlive answers whether the app session that started the
// step-up is still the same and in use, and the account's app version.
func (h *handlers) appSessionAlive(ctx context.Context, f stepUpFlow) (bool, int64, error) {
	var created httpx.Time
	var version int64
	err := h.d.Store.QueryRow(ctx, `SELECT s.created_at, a.app_auth_version FROM app_sessions s JOIN accounts a ON a.id = s.account_id
		WHERE s.id = ? AND s.account_id = ? AND s.expires_at > ? AND a.status = 'active'`,
		f.AppSessionID, f.AccountID, store.TimeValue(h.a.Now())).Scan(&created, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, err
	}
	return created.Time.Equal(f.AppSessionCreated), version, nil
}

// stepUpReturn sends the browser to the app's return address with the
// values and the state in the fragment.
func (h *handlers) stepUpReturn(w http.ResponseWriter, r *http.Request, f stepUpFlow, values url.Values) {
	s, err := h.settings(r.Context())
	returnURL, ok := normalizeReturn(f.ReturnURL)
	if err != nil || !ok || !slices.Contains(s.ReturnURLs, returnURL) {
		appRedirect(w, identityroutes.ConsolePath(h.d, "/login?error="+identity.ErrSignInEnded.Error()))
		return
	}
	values.Set("state", f.State)
	appRedirect(w, returnURL+"#"+values.Encode())
}

// takeProviderProof checks the provider's answer an app hands in: a code
// of this app session's own step-up, with the PKCE verifier, the state
// and the return address it started with. The code works once.
func (h *handlers) takeProviderProof(r *http.Request, p *authn.Principal, in providerProof) bool {
	if len(in.Verifier) < 43 || len(in.Verifier) > 128 || !pkceText.MatchString(in.Verifier) {
		return false
	}
	g, err := h.s.Take(r.Context(), in.Code, stepUpCodeGrant)
	var f stepUpFlow
	if err != nil || json.Unmarshal(g.Data, &f) != nil {
		return false
	}
	origin, _ := appsession.SecureOrigin(routeutil.BaseURL(r, ""))
	returnURL, _ := normalizeReturn(in.ReturnURL)
	hash := sha256.Sum256([]byte(in.Verifier))
	return g.AccountID == p.Account.ID && f.AccountID == p.Account.ID && f.AppSessionID == p.App.ID &&
		f.AppSessionCreated.Equal(p.App.CreatedAt.Time) && g.AuthVersion == p.Account.AppAuthVersion &&
		constantTime(f.Challenge, base64.RawURLEncoding.EncodeToString(hash[:])) && constantTime(f.State, in.State) &&
		f.ReturnURL == returnURL && f.Origin == origin
}
