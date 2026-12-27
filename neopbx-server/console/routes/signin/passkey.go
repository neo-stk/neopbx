package signin

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/middleware"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Signing in with a passkey (console/passkeys). The browser runs each
// ceremony in two requests: the options, answered with a ceremony token,
// then the authenticator's answer with that token.
//
//   - Without a username or password: any passkey of this site whose
//     authenticator verified the person signs its account in, while the
//     setting auth.passkey_sign_in is on (it is by default).
//   - As the second step after the password: a passkey of the account the
//     step waits for, next to the app's code and the recovery codes.
//   - At a step-up: a passkey that verified the person proves both the
//     password and the second factor; one that did not (a security key
//     without a PIN) stands for the second factor, with the password.

// MaxCredentialBytes is the largest authenticator answer the server reads.
const MaxCredentialBytes = 64 << 10

// optionsAnswer is the options for the browser and the ceremony's token.
type optionsAnswer struct {
	Ceremony string `json:"ceremony"`
	// Options are what navigator.credentials.get or create takes:
	// {"publicKey": {...}} with binary values in base64url.
	Options any `json:"options"`
}

// passkeyRP is the relying party of the request's page.
func (h *handlers) passkeyRP(r *http.Request) (passkeys.RP, error) {
	set, err := h.a.Settings(r.Context())
	if err != nil {
		return passkeys.RP{}, err
	}
	return routeutil.PasskeyRP(r, set.PublicURL)
}

func (h *handlers) passkeyStore() *passkeys.Store { return passkeys.New(h.d.Store, h.a.Now) }

// unavailable answers a page passkeys cannot work at.
func unavailable(w http.ResponseWriter, r *http.Request) {
	routeutil.Fail(w, r, http.StatusConflict, "api_errors.passkey_unavailable", "passkey_unavailable")
}

// ceremonyFailed answers an answer that did not pass, and logs why.
func ceremonyFailed(w http.ResponseWriter, r *http.Request, err error) {
	logging.Logf("auth", "WARN: passkey not accepted: %v", err)
	routeutil.Fail(w, r, http.StatusUnauthorized, "api_errors.passkey_not_accepted", "passkey_not_accepted")
}

// credentialOK checks the size and shape of an authenticator's answer.
func credentialOK(raw json.RawMessage) bool {
	return len(raw) >= 2 && len(raw) <= MaxCredentialBytes && raw[0] == '{'
}

// stepLimit puts the limiter of the step in front of a passkey answer:
// second for the second step of a password sign-in (a body with a
// challenge), the one /api/auth/login/second-factor counts on, else login.
// It reads the whole body the pipeline read for the handler, so that
// nothing in front of the challenge hides it. A body it cannot read
// counts on login; the handler refuses it.
func stepLimit(login, second *limits.Limiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			l := login
			var in struct {
				Challenge string `json:"challenge"`
			}
			if body := middleware.Body(r); body != nil && json.Unmarshal(body, &in) == nil && in.Challenge != "" {
				l = second
			}
			l.Middleware(next).ServeHTTP(w, r)
		})
	}
}

// challengeBinding is what a second step's ceremony is bound to.
func challengeBinding(challenge string) string { return "challenge:" + auth.HashToken(challenge) }

// passkeyOptions answers the options of a passkey sign-in: with a
// challenge for the second step of that sign-in, else for a sign-in
// without a username.
func (h *handlers) passkeyOptions(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge string `json:"challenge"`
	}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	ctx := r.Context()
	rp, err := h.passkeyRP(r)
	if err != nil {
		unavailable(w, r)
		return
	}
	purpose, accountID, binding := passkeys.PurposeSignIn, int64(0), ""
	if in.Challenge != "" {
		a, err := h.a.ChallengeAccount(ctx, in.Challenge)
		if err != nil {
			signInError(w, r, err)
			return
		}
		purpose, accountID, binding = passkeys.PurposeSecondFactor, a.ID, challengeBinding(in.Challenge)
	} else if set, err := h.a.Settings(ctx); err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	} else if !set.PasskeySignIn {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.passkey_sign_in_off", "passkey_sign_in_off")
		return
	}
	st := h.passkeyStore()
	options, c, err := st.BeginSignIn(ctx, rp, purpose, accountID)
	if errors.Is(err, passkeys.ErrNotFound) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.passkey_none_here", "passkey_none_here")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "passkey options", err)
		return
	}
	token, err := st.Keep(ctx, c, binding)
	if err != nil {
		routeutil.Internal(w, r, "keep the ceremony", err)
		return
	}
	kit.OK(w, r, optionsAnswer{Ceremony: token, Options: options})
}

// passkeySignIn takes the authenticator's answer: as the second step it
// finishes the password sign-in the challenge waits for; else the account
// the passkey belongs to signs in.
func (h *handlers) passkeySignIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Ceremony   string          `json:"ceremony"`
		Credential json.RawMessage `json:"credential"`
		Challenge  string          `json:"challenge"`
		Remember   bool            `json:"remember"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	rp, err := h.passkeyRP(r)
	if err != nil {
		unavailable(w, r)
		return
	}
	if !credentialOK(in.Credential) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.passkey_not_accepted", "passkey_not_accepted")
		return
	}
	st := h.passkeyStore()
	ip := kit.ClientIP(r)
	if in.Challenge != "" {
		c, err := st.Take(ctx, in.Ceremony, challengeBinding(in.Challenge))
		var why error
		a, remember, err2 := h.a.AnswerChallengeWith(ctx, in.Challenge, ip, func(a authn.Account) (bool, error) {
			if err != nil {
				why = err
				return false, nil
			}
			_, ferr := st.FinishSignIn(ctx, rp, c, passkeys.PurposeSecondFactor, a.ID, in.Credential)
			if errors.Is(ferr, passkeys.ErrCeremony) {
				why = ferr
				return false, nil
			}
			return ferr == nil, ferr
		})
		if errors.Is(err2, authn.ErrCode) {
			ceremonyFailed(w, r, why)
			return
		}
		if err2 != nil {
			signInError(w, r, err2)
			return
		}
		h.finish(w, r, a, remember, false, "passkey")
		return
	}
	if set, err := h.a.Settings(ctx); err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	} else if !set.PasskeySignIn {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.passkey_sign_in_off", "passkey_sign_in_off")
		return
	}
	c, err := st.Take(ctx, in.Ceremony, "")
	var res passkeys.Result
	if err == nil {
		res, err = st.FinishSignIn(ctx, rp, c, passkeys.PurposeSignIn, 0, in.Credential)
	}
	if err != nil {
		if !errors.Is(err, passkeys.ErrCeremony) {
			routeutil.Internal(w, r, "passkey sign-in", err)
			return
		}
		_ = auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaSession, IP: ip}, auditlog.Entry{
			Action: "auth.sign_in_failed", TargetType: "account", Details: map[string]any{"reason": "passkey_not_accepted"}})
		ceremonyFailed(w, r, err)
		return
	}
	a, found, err := authn.GetAccount(ctx, h.d.Store, res.AccountID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	if !found {
		ceremonyFailed(w, r, errors.New("the passkey's account is gone"))
		return
	}
	if err := h.a.CheckPasskeySignIn(ctx, a, ip); err != nil {
		reason := "disabled"
		var locked *authn.LockedError
		switch {
		case errors.As(err, &locked):
			reason = "locked"
		case !authn.EntryRefused(err):
			signInError(w, r, err)
			return
		case errors.Is(err, authn.ErrEntryGone):
			reason = "directory_entry_gone"
		case errors.Is(err, authn.ErrDirectoryDown):
			reason = "directory_unavailable"
		case errors.Is(err, authn.ErrProviderSignInNeeded):
			reason = "provider_sign_in_needed"
		}
		_ = auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaSession, IP: ip}, auditlog.Entry{
			Action: "auth.sign_in_failed", TargetType: "account", Details: map[string]any{"username": a.Username, "reason": reason, "method": "passkey"}})
		signInError(w, r, err)
		return
	}
	h.finish(w, r, a, in.Remember, false, "passkey")
}

// stepUpPasskeyOptions answers the options of a step-up with a passkey of
// the signed-in account.
func (h *handlers) stepUpPasskeyOptions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := authn.From(r)
	rp, err := h.passkeyRP(r)
	if err != nil {
		unavailable(w, r)
		return
	}
	st := h.passkeyStore()
	options, c, err := st.BeginSignIn(ctx, rp, passkeys.PurposeConfirm, p.Account.ID)
	if errors.Is(err, passkeys.ErrNotFound) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.passkey_none_here", "passkey_none_here")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "passkey options", err)
		return
	}
	token, err := st.Keep(ctx, c, sessionBinding(p))
	if err != nil {
		routeutil.Internal(w, r, "keep the ceremony", err)
		return
	}
	kit.OK(w, r, optionsAnswer{Ceremony: token, Options: options})
}

// sessionBinding is what a ceremony of a signed-in session is bound to.
func sessionBinding(p *authn.Principal) string { return "session:" + routeutil.IDText(p.Session.ID) }

// SessionBinding is sessionBinding for the routes of the own account.
func SessionBinding(p *authn.Principal) string { return sessionBinding(p) }

// passkeyProof is the passkey part of a step-up's body.
type passkeyProof struct {
	Ceremony   string          `json:"ceremony"`
	Credential json.RawMessage `json:"credential"`
}

// checkStepUpPasskey checks the passkey of a step-up. verified says the
// authenticator verified the person.
func (h *handlers) checkStepUpPasskey(r *http.Request, p *authn.Principal, proof passkeyProof) (ok, verified bool, err error) {
	if !credentialOK(proof.Credential) {
		return false, false, nil
	}
	rp, err := h.passkeyRP(r)
	if err != nil {
		return false, false, nil
	}
	st := h.passkeyStore()
	c, err := st.Take(r.Context(), proof.Ceremony, sessionBinding(p))
	if err != nil {
		logging.Logf("auth", "WARN: step-up passkey not accepted: %v", err)
		return false, false, nil
	}
	res, err := st.FinishSignIn(r.Context(), rp, c, passkeys.PurposeConfirm, p.Account.ID, proof.Credential)
	if errors.Is(err, passkeys.ErrCeremony) {
		logging.Logf("auth", "WARN: step-up passkey not accepted: %v", err)
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	return true, res.Verified, nil
}
