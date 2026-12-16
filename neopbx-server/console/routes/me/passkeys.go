package me

import (
	"encoding/json"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/signin"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The passkeys of the own account. Adding one and removing one need a
// step-up: a passkey signs in without a password, so a session left open
// must not be able to add one. The first passkey of an account without a
// second factor turns the second factor on and answers recovery codes,
// shown this once. While the server requires a second factor, the last
// factor of a local account cannot be removed.

func (h *handlers) registerPasskeys(d *kit.Deps, a *authn.Service) {
	own := []kit.Middleware{d.RequireAuth, a.SessionOnly}
	d.Router.Get("/api/me/passkeys", h.listPasskeys, own...)
	d.Router.Post("/api/me/passkeys/options", h.passkeyOptions, d.RequireAuth, a.RequireStepUp)
	d.Router.Post("/api/me/passkeys", h.addPasskey, own...)
	d.Router.Patch("/api/me/passkeys/{id}", h.renamePasskey, own...)
	d.Router.Delete("/api/me/passkeys/{id}", h.removePasskey, d.RequireAuth, a.RequireStepUp)
}

func (h *handlers) passkeyRP(r *http.Request) (passkeys.RP, error) {
	set, err := h.a.Settings(r.Context())
	if err != nil {
		return passkeys.RP{}, err
	}
	return routeutil.PasskeyRP(r, set.PublicURL)
}

func (h *handlers) listPasskeys(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	list, err := passkeys.List(r.Context(), h.d.Store, p.Account.ID)
	if err != nil {
		routeutil.Internal(w, r, "passkeys", err)
		return
	}
	kit.OK(w, r, kit.Page[passkeys.Passkey]{Items: list, Total: len(list), Limit: len(list)})
}

type optionsAnswer struct {
	Ceremony string `json:"ceremony"`
	Options  any    `json:"options"`
}

func (h *handlers) passkeyOptions(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	ctx := r.Context()
	rp, err := h.passkeyRP(r)
	if err != nil {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.passkey_unavailable", "passkey_unavailable")
		return
	}
	st := passkeys.New(h.d.Store, h.a.Now)
	options, c, err := st.BeginRegistration(ctx, rp, passkeys.Account{ID: p.Account.ID, Name: p.Account.Username, DisplayName: p.Account.DisplayName()})
	if errors.Is(err, passkeys.ErrTooMany) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.passkey_limit", "passkey_limit")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "passkey options", err)
		return
	}
	token, err := st.Keep(ctx, c, signin.SessionBinding(p))
	if err != nil {
		routeutil.Internal(w, r, "keep the ceremony", err)
		return
	}
	kit.OK(w, r, optionsAnswer{Ceremony: token, Options: options})
}

type passkeyAdded struct {
	Passkey passkeys.Passkey `json:"passkey"`
	// RecoveryCodes are new codes when this passkey is the account's
	// first second factor, shown this once; else empty.
	RecoveryCodes []string `json:"recovery_codes"`
}

func (h *handlers) addPasskey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Ceremony   string          `json:"ceremony"`
		Name       string          `json:"name"`
		Credential json.RawMessage `json:"credential"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	p := authn.From(r)
	ctx := r.Context()
	if _, err := passkeys.CleanName(in.Name); err != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.passkey_name_invalid", "passkey_name_invalid")
		return
	}
	if len(in.Credential) < 2 || len(in.Credential) > signin.MaxCredentialBytes || in.Credential[0] != '{' {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.passkey_not_accepted", "passkey_not_accepted")
		return
	}
	rp, err := h.passkeyRP(r)
	if err != nil {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.passkey_unavailable", "passkey_unavailable")
		return
	}
	st := passkeys.New(h.d.Store, h.a.Now)
	acct := passkeys.Account{ID: p.Account.ID, Name: p.Account.Username, DisplayName: p.Account.DisplayName()}
	c, err := st.Take(ctx, in.Ceremony, signin.SessionBinding(p))
	var made passkeys.NewPasskey
	if err == nil {
		made, err = st.FinishRegistration(ctx, rp, c, acct, in.Name, in.Credential)
	}
	if errors.Is(err, passkeys.ErrCeremony) {
		logging.Logf("auth", "WARN: passkey registration not accepted: %v", err)
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.passkey_not_accepted", "passkey_not_accepted")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "passkey registration", err)
		return
	}
	now := h.a.Now()
	var out passkeyAdded
	out.RecoveryCodes = []string{}
	sender := securitymail.New(h.d)
	proof, ok := signinsettings.OwnChange(w, r, h.a, false)
	if !ok {
		return
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		a, _, err := authn.GetAccount(ctx, tx, p.Account.ID)
		if err != nil {
			return err
		}
		added, err := passkeys.Add(ctx, tx, proof, made, now)
		if err != nil {
			return err
		}
		out.Passkey = *added
		if a.SecondFactor == "" {
			list, err := auth.NewRecoveryCodes()
			if err != nil {
				return err
			}
			hashed, err := auth.HashRecoveryCodes(list)
			if err != nil {
				return err
			}
			if err := authn.ProvedForOwnSignIn(ctx, tx, proof, a.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE accounts SET recovery_codes = ? WHERE id = ?`, hashed, a.ID); err != nil {
				return err
			}
			out.RecoveryCodes = list
		}
		if _, err := authn.SyncSecondFactor(ctx, tx, proof, a.ID, now); err != nil {
			return err
		}
		if _, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindFactorAdded, Account: a, Method: securitymail.MethodPasskey,
			Name: added.Name, BaseURL: h.a.MailURL(ctx), At: now}); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "profile.passkey_added", TargetType: "passkey", TargetID: added.ID,
			Details: map[string]any{"name": added.Name, "passwordless": added.Passwordless, "first_factor": a.SecondFactor == ""}})
	})
	switch {
	case errors.Is(err, passkeys.ErrKnown):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.passkey_known", "passkey_known")
		return
	case errors.Is(err, passkeys.ErrTooMany):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.passkey_limit", "passkey_limit")
		return
	case err != nil:
		routeutil.Internal(w, r, "add the passkey", err)
		return
	}
	sender.Wake()
	kit.Created(w, r, out)
}

func (h *handlers) renamePasskey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	p := authn.From(r)
	id, ok := routeutil.ID(w, r, "id", "api_errors.passkey_not_found", "passkey_not_found")
	if !ok {
		return
	}
	ctx := r.Context()
	var out *passkeys.Passkey
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if out, err = passkeys.Rename(ctx, tx, p.Account.ID, id, in.Name); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "profile.passkey_renamed", TargetType: "passkey", TargetID: out.ID,
			Details: map[string]any{"name": out.Name}})
	})
	switch {
	case errors.Is(err, passkeys.ErrBadName):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.passkey_name_invalid", "passkey_name_invalid")
		return
	case errors.Is(err, passkeys.ErrNotFound):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.passkey_not_found", "passkey_not_found")
		return
	case err != nil:
		routeutil.Internal(w, r, "rename", err)
		return
	}
	kit.OK(w, r, out)
}

var errLastFactor = errors.New("the last second factor")

func (h *handlers) removePasskey(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	id, ok := routeutil.ID(w, r, "id", "api_errors.passkey_not_found", "passkey_not_found")
	if !ok {
		return
	}
	ctx := r.Context()
	set, err := h.a.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	now := h.a.Now()
	sender := securitymail.New(h.d)
	proof, ok := signinsettings.OwnChange(w, r, h.a, false)
	if !ok {
		return
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		a, _, err := authn.GetAccount(ctx, tx, p.Account.ID)
		if err != nil {
			return err
		}
		gone, err := passkeys.Remove(ctx, tx, proof, a.ID, id)
		if err != nil {
			return err
		}
		still, err := authn.SyncSecondFactor(ctx, tx, proof, a.ID, now)
		if err != nil {
			return err
		}
		if !still && set.RequireSecondFactor && a.IdentitySource != authn.SourceOIDC {
			return errLastFactor
		}
		if _, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindFactorRemoved, Account: a, Method: securitymail.MethodPasskey,
			Name: gone.Name, BaseURL: h.a.MailURL(ctx), At: now}); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "profile.passkey_removed", TargetType: "passkey", TargetID: gone.ID,
			Details: map[string]any{"name": gone.Name, "second_factor_left": still}})
	})
	switch {
	case errors.Is(err, passkeys.ErrNotFound):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.passkey_not_found", "passkey_not_found")
		return
	case errors.Is(err, errLastFactor):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.second_factor_required", "second_factor_required")
		return
	case err != nil:
		routeutil.Internal(w, r, "remove", err)
		return
	}
	sender.Wake()
	kit.OK(w, r, nil)
}
