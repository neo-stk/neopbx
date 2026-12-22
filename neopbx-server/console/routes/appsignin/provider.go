package appsignin

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	identityroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

const (
	browserGrant = "provider_browser"
	codeGrant    = "provider_code"
	browserPath  = "/api/app/sign-in/provider/browser"
	// browserLifetime is how long the browser link of provider/start
	// works. The app opens it right away; it works once.
	browserLifetime = 2 * time.Minute
)

var pkceText = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)

type providerFlow struct {
	ProviderID int64              `json:"provider_id"`
	ReturnURL  string             `json:"return_url"`
	State      string             `json:"state"`
	Challenge  string             `json:"code_challenge"`
	Thumbprint string             `json:"thumbprint"`
	Origin     string             `json:"origin"`
	Install    appsession.Install `json:"install"`
	// SIDHash is the provider's session the sign-in came from, once the
	// provider sent the person back (identity.Finished.SIDHash).
	SIDHash string `json:"sid_hash,omitempty"`
}

func (h *handlers) providerStart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProviderID string             `json:"provider_id"`
		ReturnURL  string             `json:"return_url"`
		State      string             `json:"state"`
		Challenge  string             `json:"code_challenge"`
		Install    appsession.Install `json:"install"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	s, err := h.settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "app settings", err)
		return
	}
	returnURL, ok := normalizeReturn(in.ReturnURL)
	if !ok || !slices.Contains(s.ReturnURLs, returnURL) {
		fail(w, r, http.StatusBadRequest, "app_return_invalid")
		return
	}
	install, ok := in.Install.Clean()
	if !ok {
		fail(w, r, http.StatusBadRequest, "app_install_invalid")
		return
	}
	id, ok := routeutil.ParseID(in.ProviderID)
	challenge, err := base64.RawURLEncoding.Strict().DecodeString(in.Challenge)
	if !ok || err != nil || len(challenge) != sha256.Size || len(in.State) < 16 || len(in.State) > 128 ||
		!pkceText.MatchString(in.State) {
		fail(w, r, http.StatusBadRequest, "app_provider_invalid")
		return
	}
	key, ok := h.proof(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	p, found, err := identity.GetProvider(ctx, h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "app provider", err)
		return
	}
	if !found || !p.Enabled {
		fail(w, r, http.StatusBadRequest, "provider_unavailable")
		return
	}
	origin, _ := appsession.SecureOrigin(routeutil.BaseURL(r, ""))
	data, _ := json.Marshal(providerFlow{ProviderID: id, ReturnURL: returnURL, State: in.State,
		Challenge: in.Challenge, Thumbprint: key, Origin: origin, Install: install})
	ticket, err := h.s.Issue(ctx, appsession.Grant{Purpose: browserGrant, Data: data, ExpiresAt: h.a.Now().Add(browserLifetime)},
		auditlog.Actor{})
	if err != nil {
		routeutil.Internal(w, r, "app provider start", err)
		return
	}
	kit.OK(w, r, struct {
		BrowserURL string `json:"browser_url"`
	}{origin + browserPath + "?ticket=" + ticket})
}

func (h *handlers) providerBrowser(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ctx := r.Context()
	g, err := h.s.Take(ctx, r.URL.Query().Get("ticket"), browserGrant)
	var f providerFlow
	origin, secure := appsession.SecureOrigin(routeutil.BaseURL(r, ""))
	if err != nil || json.Unmarshal(g.Data, &f) != nil || !secure || f.Origin != origin {
		h.providerFailed(w, r)
		return
	}
	target, state, err := h.id.Start(ctx, identity.StartRequest{ProviderID: f.ProviderID,
		Purpose: identity.PurposeAppSignIn, ReturnTo: string(g.Data), RedirectURL: identityroutes.RedirectURL(r)})
	if err != nil {
		h.providerReturnError(w, r, f, providerErrorCode(err))
		return
	}
	identityroutes.SetSignInCookie(w, r, state)
	appRedirect(w, target)
}

func appRedirect(w http.ResponseWriter, target string) {
	w.Header().Set("Location", target)
	w.WriteHeader(http.StatusFound)
}

func providerErrorCode(err error) string {
	switch {
	case errors.Is(err, authn.ErrDisabled):
		return "account_disabled"
	case errors.Is(err, authn.ErrNoAccount):
		return "no_account"
	case errors.Is(err, authn.ErrCollision):
		return "account_signs_in_otherwise"
	case errors.Is(err, identity.ErrSignInEnded):
		return "sign_in_ended"
	case errors.Is(err, identity.ErrProviderOff):
		return "provider_unavailable"
	case errors.Is(err, identity.ErrUnusableName):
		return "external_name_invalid"
	default:
		return "provider_refused"
	}
}

func (h *handlers) providerFailed(w http.ResponseWriter, r *http.Request) {
	_ = auditlog.Write(r.Context(), h.d.Store, auditlog.Actor{Via: auditlog.ViaApp, IP: kit.ClientIP(r)}, auditlog.Entry{
		Action: "app_session.sign_in_failed", TargetType: "account", Details: map[string]any{"method": "provider", "reason": "provider_refused"}})
	appRedirect(w, identityroutes.ConsolePath(h.d, "/login?error=provider_refused"))
}

func (h *handlers) providerReturnError(w http.ResponseWriter, r *http.Request, flow providerFlow, code string) {
	ctx := r.Context()
	_ = auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaApp, IP: kit.ClientIP(r)}, auditlog.Entry{
		Action: "app_session.sign_in_failed", TargetType: "account", Details: map[string]any{"method": "provider", "reason": code}})
	s, err := h.settings(ctx)
	returnURL, ok := normalizeReturn(flow.ReturnURL)
	if err != nil || !ok || !slices.Contains(s.ReturnURLs, returnURL) {
		appRedirect(w, identityroutes.ConsolePath(h.d, "/login?error="+url.QueryEscape(code)))
		return
	}
	params := url.Values{"error": {code}, "state": {flow.State}}
	appRedirect(w, returnURL+"#"+params.Encode())
}

func (h *handlers) providerComplete(w http.ResponseWriter, r *http.Request, f identity.Finished, signInErr error) {
	if f.Purpose == identity.PurposeAppStepUp {
		h.stepUpComplete(w, r, f, signInErr)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	ctx := r.Context()
	var flow providerFlow
	origin, secure := appsession.SecureOrigin(routeutil.BaseURL(r, ""))
	s, err := h.settings(ctx)
	if err != nil || json.Unmarshal([]byte(f.ReturnTo), &flow) != nil || !secure || flow.Origin != origin {
		h.providerFailed(w, r)
		return
	}
	returnURL, ok := normalizeReturn(flow.ReturnURL)
	if !ok || !slices.Contains(s.ReturnURLs, returnURL) {
		h.providerFailed(w, r)
		return
	}
	if signInErr != nil {
		h.providerReturnError(w, r, flow, providerErrorCode(signInErr))
		return
	}
	flow.SIDHash = f.SIDHash
	data, err := json.Marshal(flow)
	if err != nil {
		h.providerFailed(w, r)
		return
	}
	h.confirmPage(w, r, flow, f.Account, data)
}

func constantTime(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func (h *handlers) providerExchange(w http.ResponseWriter, r *http.Request) {
	if h.loginRefused(w, r) {
		return
	}
	var in struct {
		Code      string `json:"code"`
		Verifier  string `json:"code_verifier"`
		State     string `json:"state"`
		ReturnURL string `json:"return_url"`
	}
	if !kit.Bind(w, r, &in) {
		h.countLogin(r)
		return
	}
	if len(in.Verifier) < 43 || len(in.Verifier) > 128 || !pkceText.MatchString(in.Verifier) {
		if !h.chargeLogin(w, r) {
			return
		}
		h.signInFailure(w, r, appsession.ErrInvalid, "provider")
		return
	}
	origin := routeutil.BaseURL(r, "")
	secureOrigin, secure := appsession.SecureOrigin(origin)
	if !secure {
		if !h.chargeLogin(w, r) {
			return
		}
		fail(w, r, http.StatusBadRequest, "app_https_required")
		return
	}
	scheme, _, _ := strings.Cut(origin, ":")
	ctx := r.Context()
	key, err := h.s.Prove(ctx, r.Header.Get("DPoP"), r.Method, appsession.Target(r, scheme, kit.Host(r)), "")
	if errors.Is(err, appsession.ErrInvalid) {
		if !h.chargeLogin(w, r) {
			return
		}
		fail(w, r, http.StatusUnauthorized, "token_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "app proof", err)
		return
	}
	s, err := h.settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "app settings", err)
		return
	}
	returnURL, ok := normalizeReturn(in.ReturnURL)
	if !ok || !slices.Contains(s.ReturnURLs, returnURL) {
		if !h.chargeLogin(w, r) {
			return
		}
		fail(w, r, http.StatusBadRequest, "app_return_invalid")
		return
	}
	hash := sha256.Sum256([]byte(in.Verifier))
	challenge := base64.RawURLEncoding.EncodeToString(hash[:])
	pair, _, err := h.s.Redeem(ctx, in.Code, codeGrant, appsession.SignIn{Thumbprint: key, Method: "provider", IP: kit.ClientIP(r)},
		func(q store.Querier, g appsession.Grant, signIn *appsession.SignIn) error {
			var flow providerFlow
			if err := json.Unmarshal(g.Data, &flow); err != nil {
				return err
			}
			if !constantTime(flow.Thumbprint, key) || !constantTime(flow.Challenge, challenge) ||
				!constantTime(flow.State, in.State) || flow.ReturnURL != returnURL || flow.Origin != secureOrigin {
				return appsession.ErrInvalid
			}
			// The person signed out at the provider before the app was done
			if ended, err := identity.SessionEnded(ctx, q, flow.ProviderID, flow.SIDHash); err != nil {
				return err
			} else if ended {
				return appsession.ErrInvalid
			}
			signIn.Install, signIn.ProviderID, signIn.ProviderSIDHash = flow.Install, flow.ProviderID, flow.SIDHash
			return nil
		})
	if err != nil && isClientSignInError(err) && !h.chargeLogin(w, r) {
		return
	}
	h.answerPair(w, r, pair, err, "provider")
}

func isClientSignInError(err error) bool {
	var locked *authn.LockedError
	return errors.As(err, &locked) ||
		errors.Is(err, authn.ErrChallenge) ||
		errors.Is(err, authn.ErrCode) ||
		errors.Is(err, errMustEnrol) ||
		errors.Is(err, authn.ErrCredentials) ||
		errors.Is(err, authn.ErrDisabled) ||
		errors.Is(err, authn.ErrNoAccount) ||
		errors.Is(err, authn.ErrCollision) ||
		errors.Is(err, authn.ErrDirectoryDown) ||
		errors.Is(err, appsession.ErrInvalid)
}
