// Package appsignin serves sign-in and device management for native apps.
package appsignin

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
)

const minimumAppVersion = 1

type handlers struct {
	d            *kit.Deps
	a            *authn.Service
	s            *appsession.Store
	id           *identity.Service
	associations associationCache
}

func Register(d *kit.Deps, a *authn.Service, id *identity.Service) func(http.ResponseWriter, *http.Request, identity.Finished, error) {
	h := &handlers{d: d, a: a, s: a.AppSessions(), id: id}
	if d.Calling != nil {
		h.s.SetOnRevoked(d.Calling.Changed)
	}
	login, second := d.Limits.Login.Middleware, d.Limits.SecondFactor.Middleware
	rt := d.Router
	rt.Get("/api/app/discovery", h.discovery)
	rt.Post("/api/app/sign-in/password", h.password, login, kit.MachineCall, appVersion)
	rt.Post("/api/app/sign-in/second-factor", h.secondFactor, second, kit.MachineCall, appVersion)
	rt.Post("/api/app/sign-in/passkey/options", h.passkeyOptions(false), login, kit.MachineCall, appVersion)
	rt.Post("/api/app/sign-in/passkey", h.passkey, login, kit.MachineCall, appVersion)
	rt.Post("/api/app/sign-in/provider/start", h.providerStart, login, kit.MachineCall, appVersion)
	rt.Get("/api/app/sign-in/provider/browser", h.providerBrowser)
	rt.Post(confirmPath, h.providerConfirm)
	rt.Post("/api/app/sign-in/provider/exchange", h.providerExchange, kit.MachineCall, appVersion)
	rt.Post("/api/app/enrolment", h.peekEnrolment, login, kit.MachineCall)
	rt.Post("/api/app/sign-in/enrolment", h.enrol, login, kit.MachineCall, appVersion)
	rt.Post("/api/app/refresh", h.refresh, kit.MachineCall, appVersion)
	rt.Post("/api/app/step-up", h.stepUp, d.RequireAuth, requireApp, second, appVersion)
	rt.Post("/api/app/step-up/passkey/options", h.passkeyOptions(true), d.RequireAuth, requireApp, second, appVersion)
	rt.Post("/api/app/step-up/provider/start", h.stepUpProviderStart, d.RequireAuth, requireApp, second, appVersion)
	rt.Get(stepUpBrowserPath, h.stepUpProviderBrowser)
	h.registerInvitations()
	rt.Post("/api/me/app-enrolments", h.issueEnrolment, d.RequireAuth, second)
	rt.Delete("/api/me/app-enrolments", h.cancelEnrolment, d.RequireAuth)
	rt.Get("/api/me/app-sessions", h.listOwn, d.RequireAuth)
	rt.Delete("/api/me/app-sessions/{session_id}", h.removeOwn, d.RequireAuth)
	rt.Get("/api/users/{id}/app-sessions", h.listOther, d.RequirePermission("account.sessions"))
	rt.Delete("/api/users/{id}/app-sessions/{session_id}", h.removeOther, d.RequirePermission("account.sessions"),
		signinsettings.ChangesPart(d, a, signinsettings.AreaRoles))
	rt.Get("/api/settings/apps", h.getSettings, d.RequirePermission("server.config"))
	// The apps' return addresses, team ID, bundle ID, package name and
	// fingerprints decide where an app's sign-in goes: a token changes
	// them only while the server lets tokens change sign-in settings
	// (decision P151a)
	rt.Patch("/api/settings/apps", h.updateSettings, d.RequirePermission("server.config"),
		signinsettings.Changes(d, a, signinsettings.AreaAppSignIn))
	rt.Get("/.well-known/apple-app-site-association", h.appleAssociation)
	rt.Get("/.well-known/assetlinks.json", h.androidAssociation)
	rt.Get(returnPath, h.returnPage)
	return h.providerComplete
}

func appVersion(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.Header.Get("X-NeoPBX-App-Version"))
		if err != nil || n < minimumAppVersion {
			fail(w, r, http.StatusBadRequest, "app_update_required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requireApp(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := authn.From(r); p == nil || p.App == nil {
			fail(w, r, http.StatusForbidden, "token_not_allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func fail(w http.ResponseWriter, r *http.Request, status int, code string) {
	routeutil.Fail(w, r, status, "api_errors."+code, code)
}

func (h *handlers) loginRefused(w http.ResponseWriter, r *http.Request) bool {
	return h.d.Limits != nil && h.d.Limits.Login != nil && h.d.Limits.Login.Refused(w, r)
}

func (h *handlers) chargeLogin(w http.ResponseWriter, r *http.Request) bool {
	if h.d.Limits == nil || h.d.Limits.Login == nil {
		return true
	}
	return h.d.Limits.Login.Allow(w, r)
}

func (h *handlers) countLogin(r *http.Request) {
	if h.d.Limits != nil && h.d.Limits.Login != nil {
		h.d.Limits.Login.Count(r)
	}
}

func (h *handlers) proof(w http.ResponseWriter, r *http.Request) (string, bool) {
	origin := routeutil.BaseURL(r, "")
	if _, ok := appsession.SecureOrigin(origin); !ok {
		fail(w, r, http.StatusBadRequest, "app_https_required")
		return "", false
	}
	scheme, _, _ := strings.Cut(origin, ":")
	key, err := h.s.Prove(r.Context(), r.Header.Get("DPoP"), r.Method, appsession.Target(r, scheme, kit.Host(r)), "")
	if errors.Is(err, appsession.ErrInvalid) {
		fail(w, r, http.StatusUnauthorized, "token_invalid")
		return "", false
	}
	if err != nil {
		routeutil.Internal(w, r, "app proof", err)
		return "", false
	}
	return key, true
}

func answerLocked(w http.ResponseWriter, r *http.Request, locked *authn.LockedError) {
	w.Header().Set("Retry-After", strconv.FormatInt(max(1, int64(math.Ceil(locked.RetryAfter.Seconds()))), 10))
	fail(w, r, http.StatusTooManyRequests, lockedCode(locked))
}

// lockedCode is the answer's code of a lockout. Too many wrong codes have one
// of their own, whose sentence names what still works.
func lockedCode(locked *authn.LockedError) string {
	if locked.Codes {
		return "second_factor_locked"
	}
	return "login_rate_limited"
}

func (h *handlers) signInFailure(w http.ResponseWriter, r *http.Request, err error, method string) {
	ctx := r.Context()
	status, code := http.StatusUnauthorized, "invalid_credentials"
	var locked *authn.LockedError
	switch {
	case errors.As(err, &locked):
		w.Header().Set("Retry-After", strconv.FormatInt(max(1, int64(math.Ceil(locked.RetryAfter.Seconds()))), 10))
		status, code = http.StatusTooManyRequests, lockedCode(locked)
	case errors.Is(err, authn.ErrChallenge):
		code = "challenge_ended"
	case errors.Is(err, authn.ErrCode):
		code = "code_invalid"
	case errors.Is(err, errMustEnrol):
		status, code = http.StatusForbidden, "second_factor_enrolment_required"
	case errors.Is(err, authn.ErrProviderSignInNeeded):
		status, code = http.StatusForbidden, "provider_sign_in_needed"
	case errors.Is(err, authn.ErrCredentials), errors.Is(err, authn.ErrDisabled), errors.Is(err, authn.ErrNoAccount),
		errors.Is(err, authn.ErrCollision), errors.Is(err, authn.ErrDirectoryDown), errors.Is(err, appsession.ErrInvalid):
	default:
		routeutil.Internal(w, r, "app sign-in", err)
		return
	}
	_ = auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaApp, IP: kit.ClientIP(r)}, auditlog.Entry{
		Action: "app_session.sign_in_failed", TargetType: "account", Details: map[string]any{"method": method, "reason": code}})
	fail(w, r, status, code)
}

func (h *handlers) answerPair(w http.ResponseWriter, r *http.Request, pair appsession.Pair, err error, method string) {
	if err != nil {
		h.signInFailure(w, r, err, method)
		return
	}
	kit.OK(w, r, pair)
}

func (h *handlers) refresh(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RefreshToken string `json:"refresh_token"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	origin := routeutil.BaseURL(r, "")
	if _, ok := appsession.SecureOrigin(origin); !ok {
		fail(w, r, http.StatusBadRequest, "app_https_required")
		return
	}
	scheme, _, _ := strings.Cut(origin, ":")
	pair, err := h.s.Refresh(r.Context(), in.RefreshToken, r.Header.Get("DPoP"), r.Method,
		appsession.Target(r, scheme, kit.Host(r)), kit.ClientIP(r))
	switch {
	case errors.Is(err, appsession.ErrReused):
		fail(w, r, http.StatusUnauthorized, "refresh_reused")
		return
	case errors.Is(err, appsession.ErrNotKept):
		fail(w, r, http.StatusUnauthorized, "session_not_kept")
		return
	case errors.Is(err, appsession.ErrInvalid):
		fail(w, r, http.StatusUnauthorized, "token_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "app refresh", err)
		return
	}
	kit.OK(w, r, pair)
}
