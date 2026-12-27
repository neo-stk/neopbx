package appsignin

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
)

var errMustEnrol = errors.New("app sign-in: the account must enrol a second factor")

type passwordAnswer struct {
	SecondFactorRequired bool             `json:"second_factor_required"`
	Challenge            string           `json:"challenge"`
	Methods              []string         `json:"methods"`
	Session              *appsession.Pair `json:"session,omitempty"`
}

func installBinding(key string, install appsession.Install) string {
	name, _ := json.Marshal(install)
	return "app:" + auth.HashToken(key+":"+string(name))
}

func (h *handlers) password(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string             `json:"username"`
		Password string             `json:"password"`
		Install  appsession.Install `json:"install"`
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
	if !ok {
		return
	}
	ctx, ip := r.Context(), kit.ClientIP(r)
	out, err := h.a.SignInBound(ctx, in.Username, in.Password, ip, false, installBinding(key, install))
	if err != nil {
		h.signInFailure(w, r, err, "password")
		return
	}
	if out.MustEnrol {
		h.signInFailure(w, r, errMustEnrol, "password")
		return
	}
	if out.Challenge != "" {
		methods := []string{}
		if slices.Contains(out.Methods, auth.MethodTOTP) {
			methods = append(methods, auth.MethodTOTP)
		}
		if out.Account.RecoveryCodes != "" {
			methods = append(methods, "recovery_code")
		}
		kit.OK(w, r, passwordAnswer{SecondFactorRequired: true, Challenge: out.Challenge, Methods: methods})
		return
	}
	pair, err := h.s.Create(ctx, signIn(out.Account, install, key, "password", ip))
	if err != nil {
		h.signInFailure(w, r, err, "password")
		return
	}
	kit.OK(w, r, passwordAnswer{Methods: []string{}, Session: &pair})
}

func (h *handlers) secondFactor(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge string             `json:"challenge"`
		Code      string             `json:"code"`
		Install   appsession.Install `json:"install"`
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
	if !ok {
		return
	}
	ctx, ip := r.Context(), kit.ClientIP(r)
	a, _, err := h.a.AnswerChallengeCode(ctx, in.Challenge, in.Code, ip, installBinding(key, install))
	if err != nil {
		h.signInFailure(w, r, err, "second_factor")
		return
	}
	pair, err := h.s.Create(ctx, signIn(a, install, key, "second_factor", ip))
	h.answerPair(w, r, pair, err, "second_factor")
}

func signIn(a authn.Account, install appsession.Install, key, method, ip string) appsession.SignIn {
	return appsession.SignIn{AccountID: a.ID, AuthVersion: a.AppAuthVersion, Install: install, Thumbprint: key, Method: method, IP: ip}
}

// confirmPassword verifies a password and the account's factor, if present.
// The caller already knows this is their account.
func (h *handlers) confirmPassword(r *http.Request, p *authn.Principal, password, code string) (bool, error) {
	ctx, ip := r.Context(), kit.ClientIP(r)
	a, err := h.a.ConfirmCredentials(ctx, p.Account.Username, password, code, ip)
	if err != nil {
		return false, err
	}
	if p.Account.ID != a.ID || p.Account.AppAuthVersion != a.AppAuthVersion {
		return false, appsession.ErrInvalid
	}
	return true, nil
}
