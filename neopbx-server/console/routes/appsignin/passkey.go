package appsignin

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
)

type passkeyInput struct {
	Ceremony   string          `json:"ceremony"`
	Credential json.RawMessage `json:"credential"`
}

func (in passkeyInput) valid() bool {
	return len(in.Credential) >= 2 && len(in.Credential) <= 64<<10 && in.Credential[0] == '{'
}

func (h *handlers) passkeyOptions(stepUp bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		purpose, account, binding := passkeys.PurposeSignIn, int64(0), ""
		if stepUp {
			p := authn.From(r)
			purpose, account, binding = passkeys.PurposeConfirm, p.Account.ID, "app-session:"+p.App.ID
		} else {
			var in struct {
				Install appsession.Install `json:"install"`
			}
			if !kit.Bind(w, r, &in) {
				return
			}
			install, ok := in.Install.Clean()
			if !ok {
				fail(w, r, http.StatusBadRequest, "app_install_invalid")
				return
			}
			key, ok := h.proof(w, r)
			if !ok || !h.canUsePasskey(w, r) {
				return
			}
			binding = installBinding(key, install)
		}
		rp, _, err := h.appRP(r)
		if errors.Is(err, passkeys.ErrUnavailable) {
			fail(w, r, http.StatusConflict, "passkey_unavailable")
			return
		}
		if err != nil {
			routeutil.Internal(w, r, "app passkey RP", err)
			return
		}
		st := passkeys.New(h.d.Store, h.a.Now)
		options, ceremony, err := st.BeginSignIn(r.Context(), rp, purpose, account)
		if errors.Is(err, passkeys.ErrNotFound) {
			fail(w, r, http.StatusConflict, "passkey_none_here")
			return
		}
		if err != nil {
			routeutil.Internal(w, r, "app passkey options", err)
			return
		}
		token, err := st.Keep(r.Context(), ceremony, binding)
		if err != nil {
			routeutil.Internal(w, r, "app passkey ceremony", err)
			return
		}
		kit.OK(w, r, struct {
			Ceremony string `json:"ceremony"`
			Options  any    `json:"options"`
		}{token, options})
	}
}

func (h *handlers) canUsePasskey(w http.ResponseWriter, r *http.Request) bool {
	set, err := h.a.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "sign-in settings", err)
		return false
	}
	if !set.PasskeySignIn {
		fail(w, r, http.StatusForbidden, "passkey_sign_in_off")
		return false
	}
	return true
}

func (h *handlers) assertPasskey(r *http.Request, in passkeyInput, purpose string, account int64, binding string) (passkeys.Result, error) {
	if !in.valid() {
		return passkeys.Result{}, passkeys.ErrCeremony
	}
	rp, _, err := h.appRP(r)
	if err != nil {
		return passkeys.Result{}, err
	}
	ctx := r.Context()
	st := passkeys.New(h.d.Store, h.a.Now)
	ceremony, err := st.Take(ctx, in.Ceremony, binding)
	if err != nil {
		return passkeys.Result{}, err
	}
	return st.FinishSignIn(ctx, rp, ceremony, purpose, account, in.Credential)
}

func (h *handlers) passkey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		passkeyInput
		Install appsession.Install `json:"install"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	install, ok := in.Install.Clean()
	if !ok {
		fail(w, r, http.StatusBadRequest, "app_install_invalid")
		return
	}
	key, ok := h.proof(w, r)
	if !ok || !h.canUsePasskey(w, r) {
		return
	}
	ctx, ip := r.Context(), kit.ClientIP(r)
	res, err := h.assertPasskey(r, in.passkeyInput, passkeys.PurposeSignIn, 0, installBinding(key, install))
	if errors.Is(err, passkeys.ErrCeremony) {
		h.a.RecordFailure(ctx, "", ip)
		h.signInFailure(w, r, appsession.ErrInvalid, "passkey")
		return
	}
	if errors.Is(err, passkeys.ErrUnavailable) {
		fail(w, r, http.StatusConflict, "passkey_unavailable")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "app passkey", err)
		return
	}
	a, found, err := authn.GetAccount(ctx, h.d.Store, res.AccountID)
	if err != nil {
		routeutil.Internal(w, r, "app account", err)
		return
	}
	if !found {
		h.signInFailure(w, r, appsession.ErrInvalid, "passkey")
		return
	}
	if err := h.a.CheckPasskeySignIn(ctx, a, ip); err != nil {
		h.signInFailure(w, r, err, "passkey")
		return
	}
	pair, err := h.s.Create(ctx, signIn(a, install, key, "passkey", ip))
	h.answerPair(w, r, pair, err, "passkey")
}

func (h *handlers) stepUp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string        `json:"password"`
		Code     string        `json:"code"`
		Passkey  *passkeyInput `json:"passkey"`
		// Provider is the answer of a step-up through the identity
		// provider (stepup_provider.go)
		Provider *providerProof `json:"provider"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	p := authn.From(r)
	ctx, ip := r.Context(), kit.ClientIP(r)
	method, confirmed := "password", false
	var stepErr error
	if in.Provider != nil {
		method = "provider"
		confirmed = h.takeProviderProof(r, p, *in.Provider)
	} else if in.Passkey != nil {
		method = "passkey"
		res, err := h.assertPasskey(r, *in.Passkey, passkeys.PurposeConfirm, p.Account.ID, "app-session:"+p.App.ID)
		if err == nil && res.Verified {
			stepErr = h.a.CheckPasskeySignIn(ctx, p.Account, ip)
			confirmed = stepErr == nil
		} else {
			h.a.RecordFailure(ctx, p.Account.Username, ip)
		}
	} else {
		confirmed, stepErr = h.confirmPassword(r, p, in.Password, in.Code)
	}
	var locked *authn.LockedError
	if errors.As(stepErr, &locked) {
		answerLocked(w, r, locked)
		return
	}
	if in.Passkey != nil && stepErr != nil && !authn.EntryRefused(stepErr) {
		routeutil.Internal(w, r, "app step-up", stepErr)
		return
	}
	if !confirmed {
		fail(w, r, http.StatusForbidden, "step_up_failed")
		return
	}
	err := h.s.SetStepUp(ctx, *p.App, authn.Actor(r), method)
	if errors.Is(err, appsession.ErrInvalid) {
		fail(w, r, http.StatusUnauthorized, "token_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "app step-up", err)
		return
	}
	kit.OK(w, r, struct {
		Until httpx.Time `json:"step_up_until"`
	}{httpx.TimeOf(h.a.Now().Add(authn.StepUpWindow))})
}
