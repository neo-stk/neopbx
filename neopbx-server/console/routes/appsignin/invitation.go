package appsignin

import (
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/invitations"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	secroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/security"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/signin"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An invitation in the phone app (docs/app-sign-in.md, Invitation). The app
// reads whose account it is (POST /api/app/invitation), signs in with it
// once (POST /api/app/sign-in/invitation) and gets a session that can only
// set the person's own password or passkey (/api/app/setup...). A wrong,
// used, withdrawn, replaced or expired secret, and one whose account cannot
// take it any more, all answer 404 invitation_invalid.

func (h *handlers) registerInvitations() {
	login, change := h.d.Limits.Login.Middleware, h.d.Limits.PasswordChange.Middleware
	rt := h.d.Router
	rt.Post("/api/app/invitation", h.peekInvitation, login, kit.MachineCall)
	rt.Post("/api/app/sign-in/invitation", h.redeemInvitation, login, kit.MachineCall, appVersion)
	rt.Get("/api/app/setup", h.setupState, h.d.RequireAuth, requireApp)
	rt.Post("/api/app/setup/password", h.setupPassword, h.d.RequireAuth, requireApp, change, appVersion)
	rt.Post("/api/app/setup/passkey/options", h.setupPasskeyOptions, h.d.RequireAuth, requireApp, appVersion)
	rt.Post("/api/app/setup/passkey", h.setupPasskey, h.d.RequireAuth, requireApp, change, appVersion)
}

// setupMethods are the ways the person can set up their sign-in in the app:
// a password unless the server requires a second factor (the browser sets
// that up), and a passkey on the platforms the server can verify.
type setupMethods struct {
	Password         bool     `json:"password"`
	PasskeyPlatforms []string `json:"passkey_platforms"`
}

func (h *handlers) setupMethods(r *http.Request) (setupMethods, error) {
	set, err := h.a.Settings(r.Context())
	if err != nil {
		return setupMethods{}, err
	}
	m := setupMethods{Password: !set.RequireSecondFactor, PasskeyPlatforms: []string{}}
	if set.PasskeySignIn {
		_, platforms, err := h.appRP(r)
		switch {
		case err == nil:
			m.PasskeyPlatforms = platforms
		case errors.Is(err, passkeys.ErrUnavailable):
		default:
			return setupMethods{}, err
		}
	}
	return m, nil
}

type invitationInfo struct {
	Username    string     `json:"username"`
	DisplayName string     `json:"display_name"`
	ExpiresAt   httpx.Time `json:"expires_at"`
	setupMethods
}

func (h *handlers) invitationRefused(w http.ResponseWriter, r *http.Request) {
	fail(w, r, http.StatusNotFound, "invitation_invalid")
}

// chargeAccount counts a use of a live invitation against its account.
func (h *handlers) chargeAccount(w http.ResponseWriter, r *http.Request, account int64) bool {
	if h.d.Limits == nil || h.d.Limits.Invitation == nil {
		return true
	}
	return h.d.Limits.Invitation.Allow(w, limits.ForAccount(r, account))
}

func (h *handlers) peekInvitation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Secret string `json:"secret"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	inv, a, err := invitations.Peek(r.Context(), h.d.Store, in.Secret, h.a.Now())
	if errors.Is(err, invitations.ErrInvalid) {
		h.invitationRefused(w, r)
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "invitation", err)
		return
	}
	if !h.chargeAccount(w, r, a.ID) {
		return
	}
	m, err := h.setupMethods(r)
	if err != nil {
		routeutil.Internal(w, r, "setup methods", err)
		return
	}
	kit.OK(w, r, invitationInfo{Username: a.Username, DisplayName: a.DisplayName(), ExpiresAt: inv.ExpiresAt, setupMethods: m})
}

func (h *handlers) redeemInvitation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Secret  string             `json:"secret"`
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
	if !ok {
		return
	}
	ctx, ip, now := r.Context(), kit.ClientIP(r), h.a.Now()
	// The per-account count comes before the use, so the limit holds for
	// a code that works too.
	if _, a, err := invitations.Peek(ctx, h.d.Store, in.Secret, now); err == nil {
		if !h.chargeAccount(w, r, a.ID) {
			return
		}
	} else if !errors.Is(err, invitations.ErrInvalid) {
		routeutil.Internal(w, r, "invitation", err)
		return
	}
	sender := securitymail.New(h.d)
	pair, err := h.s.CreateAfter(ctx, appsession.SignIn{Install: install, Thumbprint: key, Method: "invitation", IP: ip, Setup: true},
		func(tx *store.Tx, signIn *appsession.SignIn) error {
			_, a, err := invitations.Take(ctx, tx, in.Secret, invitations.Use{Via: invitations.ViaApp, IP: ip, Install: install.Name}, now)
			if err != nil {
				return err
			}
			signIn.AccountID, signIn.AuthVersion = a.ID, a.AppAuthVersion
			_, err = sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindAppInvitationUsed, Account: a,
				Method: securitymail.InvitationInApp, Name: install.Name, IP: ip, At: now, BaseURL: h.a.MailURL(ctx)})
			return err
		})
	if errors.Is(err, invitations.ErrInvalid) {
		_ = auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaApp, IP: ip}, auditlog.Entry{
			Action: "app_session.sign_in_failed", TargetType: "account", Details: map[string]any{"method": "invitation", "reason": "invitation_invalid"}})
		h.invitationRefused(w, r)
		return
	}
	if err != nil {
		h.signInFailure(w, r, err, "invitation")
		return
	}
	sender.Wake()
	kit.OK(w, r, pair)
}

type setupAnswer struct {
	Required    bool   `json:"required"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	setupMethods
}

func (h *handlers) setupState(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	m, err := h.setupMethods(r)
	if err != nil {
		routeutil.Internal(w, r, "setup methods", err)
		return
	}
	kit.OK(w, r, setupAnswer{Required: p.App.SetupRequired, Username: p.Account.Username, DisplayName: p.Account.DisplayName(), setupMethods: m})
}

// waiting answers 409 setup_not_required for a session that does not wait
// for its setup.
func waiting(w http.ResponseWriter, r *http.Request) (*authn.Principal, bool) {
	p := authn.From(r)
	if !p.App.SetupRequired {
		fail(w, r, http.StatusConflict, "setup_not_required")
		return nil, false
	}
	return p, true
}

// stillNew checks under the account's lock that nobody set a password or
// passkey since the invitation was used.
func stillNew(r *http.Request, tx *store.Tx, id int64) error {
	a, found, err := authn.GetAccount(r.Context(), tx, id)
	if err != nil {
		return err
	}
	if !found || a.PasswordHash != "" {
		return appsession.ErrInvalid
	}
	n, err := passkeys.Count(r.Context(), tx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return appsession.ErrInvalid
	}
	return nil
}

func lockAccount(r *http.Request, tx *store.Tx, id int64) error {
	var got int64
	return tx.QueryRow(r.Context(), `SELECT id FROM accounts WHERE id = ?`+tx.Pick("", " FOR UPDATE"), id).Scan(&got)
}

func (h *handlers) setupPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	p, ok := waiting(w, r)
	if !ok {
		return
	}
	m, err := h.setupMethods(r)
	if err != nil {
		routeutil.Internal(w, r, "setup methods", err)
		return
	}
	if !m.Password {
		fail(w, r, http.StatusForbidden, "second_factor_enrolment_required")
		return
	}
	if !signin.PasswordOK(w, r, in.Password) || !secroutes.PasswordAllowed(w, r, h.d.Store, in.Password, p.Account.Username) {
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		routeutil.Internal(w, r, "hash", err)
		return
	}
	ctx, now, ip := r.Context(), h.a.Now(), kit.ClientIP(r)
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := lockAccount(r, tx, p.Account.ID); err != nil {
			return err
		}
		if err := stillNew(r, tx, p.Account.ID); err != nil {
			return err
		}
		if err := authn.ProvedFor(ctx, tx, signinproof.Server(signinproof.PasswordLink), p.Account.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET password_hash = ?, password_changed_at = ? WHERE id = ?`,
			hash, store.TimeValue(now), p.Account.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM password_links WHERE account_id = ? AND used_at IS NULL`, p.Account.ID); err != nil {
			return err
		}
		if err := h.s.FinishSetup(ctx, tx, *p.App, ip); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "app_invitation.setup_finished", TargetType: "app_session",
			TargetID: p.App.ID, Details: map[string]any{"method": "password", "account_id": routeutil.IDText(p.Account.ID)}})
	})
	h.answerSetup(w, r, p, err, nil)
}

func (h *handlers) answerSetup(w http.ResponseWriter, r *http.Request, p *authn.Principal, err error, recovery []string) {
	if errors.Is(err, appsession.ErrInvalid) {
		fail(w, r, http.StatusConflict, "setup_not_required")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "finish the setup", err)
		return
	}
	_ = h.a.ClearLockout(r.Context(), p.Account.Username)
	if recovery == nil {
		recovery = []string{}
	}
	kit.OK(w, r, struct {
		Required      bool     `json:"required"`
		RecoveryCodes []string `json:"recovery_codes"`
	}{false, recovery})
}

func (h *handlers) setupPasskeyOptions(w http.ResponseWriter, r *http.Request) {
	p, ok := waiting(w, r)
	if !ok {
		return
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
	if !h.canUsePasskey(w, r) {
		return
	}
	st := passkeys.New(h.d.Store, h.a.Now)
	options, c, err := st.BeginRegistration(r.Context(), rp, passkeys.Account{ID: p.Account.ID, Name: p.Account.Username,
		DisplayName: p.Account.DisplayName()})
	if err != nil {
		routeutil.Internal(w, r, "passkey options", err)
		return
	}
	token, err := st.Keep(r.Context(), c, setupBinding(p))
	if err != nil {
		routeutil.Internal(w, r, "keep the ceremony", err)
		return
	}
	kit.OK(w, r, struct {
		Ceremony string `json:"ceremony"`
		Options  any    `json:"options"`
	}{token, options})
}

func setupBinding(p *authn.Principal) string { return "app-setup:" + p.App.ID }

func (h *handlers) setupPasskey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		passkeyInput
		Name string `json:"name"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	p, ok := waiting(w, r)
	if !ok {
		return
	}
	if !in.valid() {
		fail(w, r, http.StatusBadRequest, "passkey_not_accepted")
		return
	}
	if _, err := passkeys.CleanName(in.Name); err != nil {
		fail(w, r, http.StatusBadRequest, "passkey_name_invalid")
		return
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
	ctx, now, ip := r.Context(), h.a.Now(), kit.ClientIP(r)
	st := passkeys.New(h.d.Store, h.a.Now)
	acct := passkeys.Account{ID: p.Account.ID, Name: p.Account.Username, DisplayName: p.Account.DisplayName()}
	c, err := st.Take(ctx, in.Ceremony, setupBinding(p))
	var made passkeys.NewPasskey
	if err == nil {
		made, err = st.FinishRegistration(ctx, rp, c, acct, in.Name, in.Credential)
	}
	if err == nil && !made.Passwordless {
		// The person signs in with this passkey alone, so it must name the
		// account and verify the person.
		err = passkeys.ErrCeremony
	}
	if errors.Is(err, passkeys.ErrCeremony) {
		fail(w, r, http.StatusBadRequest, "passkey_not_accepted")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "passkey registration", err)
		return
	}
	var recovery []string
	sender := securitymail.New(h.d)
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := lockAccount(r, tx, p.Account.ID); err != nil {
			return err
		}
		if err := stillNew(r, tx, p.Account.ID); err != nil {
			return err
		}
		added, err := passkeys.Add(ctx, tx, signinproof.Server(signinproof.PasswordLink), made, now)
		if err != nil {
			return err
		}
		list, err := auth.NewRecoveryCodes()
		if err != nil {
			return err
		}
		hashed, err := auth.HashRecoveryCodes(list)
		if err != nil {
			return err
		}
		if err := authn.ProvedFor(ctx, tx, signinproof.Server(signinproof.PasswordLink), p.Account.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET recovery_codes = ? WHERE id = ?`, hashed, p.Account.ID); err != nil {
			return err
		}
		recovery = list
		if _, err := authn.SyncSecondFactor(ctx, tx, signinproof.Server(signinproof.PasswordLink), p.Account.ID, now); err != nil {
			return err
		}
		if err := h.s.FinishSetup(ctx, tx, *p.App, ip); err != nil {
			return err
		}
		if _, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindFactorAdded, Account: p.Account,
			Method: securitymail.MethodPasskey, Name: added.Name, BaseURL: h.a.MailURL(ctx), At: now}); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "app_invitation.setup_finished", TargetType: "app_session",
			TargetID: p.App.ID, Details: map[string]any{"method": "passkey", "passkey_id": added.ID, "passkey": added.Name,
				"account_id": routeutil.IDText(p.Account.ID)}})
	})
	if errors.Is(err, passkeys.ErrKnown) || errors.Is(err, passkeys.ErrTooMany) {
		fail(w, r, http.StatusBadRequest, "passkey_not_accepted")
		return
	}
	if err == nil {
		sender.Wake()
	}
	h.answerSetup(w, r, p, err, recovery)
}
