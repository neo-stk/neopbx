// Package me holds the routes of the signed-in person's own account: the
// profile, the password, the second factor and the sessions; and the
// server's sign-in settings.
package me

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/allowfrom"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/emailconfirm"
	"github.com/neodeskapp/neopbx/neopbx-server/console/firstowner"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	secroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/security"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/signin"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/users"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	h := &handlers{d: d, a: a}
	own := []kit.Middleware{d.RequireAuth, a.SessionOnly}
	d.Router.Get("/api/me", h.get, d.RequireAuth)
	d.Router.Patch("/api/me", h.update, own...)
	d.Router.Post("/api/me/email-confirmation", h.sendConfirmation, own...)
	d.Router.Delete("/api/me/email-confirmation", h.cancelConfirmation, own...)
	d.Router.Put("/api/me/avatar", h.setPicture, d.RequireAuth, a.SessionOnly, d.Limits.Picture.Middleware, kit.TakesUpload("*/*"))
	d.Router.Delete("/api/me/avatar", h.removePicture, d.RequireAuth, a.SessionOnly)
	d.Router.Put("/api/me/password", h.password, d.RequireAuth, a.SessionOnly, d.Limits.PasswordChange.Middleware)
	d.Router.Get("/api/me/sessions", h.sessions, d.RequireAuth, a.OwnSignIns)
	d.Router.Get("/api/me/security-events", h.securityEvents, d.RequireAuth, a.OwnSignIns)
	d.Router.Delete("/api/me/sessions/{id}", h.endSession, d.RequireAuth, a.OwnSignIns, a.AppStepUp)
	d.Router.Post("/api/me/second-factor/totp", h.startTOTP, own...)
	d.Router.Post("/api/me/second-factor/totp/confirm", h.confirmTOTP, d.RequireAuth, a.SessionOnly, d.Limits.SecondFactor.Middleware)
	d.Router.Delete("/api/me/second-factor", h.removeFactor, d.RequireAuth, a.RequireStepUp)
	d.Router.Post("/api/me/second-factor/recovery-codes", h.newCodes, d.RequireAuth, a.RequireStepUp)
	d.Router.Get("/api/settings/accounts", h.settings, d.RequirePermission("server.config"))
	d.Router.Patch("/api/settings/accounts", h.saveSettings, d.RequirePermission("server.config"), signinsettings.SessionOnly(a))
	h.registerPasskeys(d, a)
}

// meView is the own account with what only its owner sees.
type meView struct {
	routeutil.User
	// Theme is the account's own theme: "" follows the console's default.
	Theme             string `json:"theme"`
	RecoveryCodesLeft int    `json:"recovery_codes_left"`
	MustEnrol         bool   `json:"must_enrol"`
	// SecondFactorMethods are "totp" and "passkey" as far as they are on.
	SecondFactorMethods []string `json:"second_factor_methods"`
	// PasskeysAvailable says passkeys work at this address (a host name
	// and HTTPS, or localhost); PasskeyRPID is the domain they are made
	// for, "" when they do not work.
	PasskeysAvailable bool   `json:"passkeys_available"`
	PasskeyRPID       string `json:"passkey_rp_id"`
	// EmailPending is the address that becomes the account's once the
	// link mailed to it is opened, "" when no change waits;
	// EmailPendingUntil is when that link ends.
	EmailPending      string      `json:"email_pending"`
	EmailPendingUntil *httpx.Time `json:"email_pending_until"`
	// AvatarVersion names the profile picture, nil without one;
	// AvatarSource is where it came from (upload, admin, provider,
	// directory), "" without one.
	AvatarVersion *string `json:"avatar_version"`
	AvatarSource  string  `json:"avatar_source"`
	// PictureOnWebsites says the person agreed that visitors of the
	// company's websites see their picture when they answer a chat there.
	PictureOnWebsites bool `json:"picture_on_websites"`
	// EmailConfirmForReset says a password reset does not reach the
	// address until its holder confirms it through the mailed link: an
	// account with a system role that signs in with a password, whose
	// address someone else confirmed or nobody did (decision P151e).
	EmailConfirmForReset bool `json:"email_confirm_for_reset"`
}

func (h *handlers) view(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	ctx := r.Context()
	a, _, err := authn.GetAccount(ctx, h.d.Store, p.Account.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	u, err := routeutil.UserOf(ctx, r, h.d.Store, a)
	if err != nil {
		routeutil.Internal(w, r, "view", err)
		return
	}
	out := meView{User: u, Theme: a.Theme, RecoveryCodesLeft: auth.CountRecoveryCodes(a.RecoveryCodes),
		EmailConfirmForReset: a.SystemRole != "" && a.Email != "" && !a.EmailByHolder &&
			(a.IdentitySource == "" || a.IdentitySource == authn.SourceLocal)}
	if p.Session != nil && a.SecondFactor == "" {
		out.MustEnrol = p.Session.MustEnrol
	}
	if out.SecondFactorMethods, err = h.a.MethodsOf(ctx, h.d.Store, a); err != nil {
		routeutil.Internal(w, r, "methods", err)
		return
	}
	if rp, err := h.passkeyRP(r); err == nil {
		out.PasskeysAvailable, out.PasskeyRPID = true, rp.ID
	}
	pending, ok, err := emailconfirm.Of(ctx, h.d.Store, a.ID, h.a.Now())
	if err != nil {
		routeutil.Internal(w, r, "pending address", err)
		return
	}
	if ok {
		out.EmailPending, out.EmailPendingUntil = pending.Email, routeutil.Pointer(httpx.TimeOf(pending.ExpiresAt))
	}
	pic, _, err := pictures.Get(ctx, h.d.Store, a.ID)
	if err != nil {
		routeutil.Internal(w, r, "picture", err)
		return
	}
	if out.PictureOnWebsites, err = pictures.OnWebsites(ctx, h.d.Store, a.ID); err != nil {
		routeutil.Internal(w, r, "picture", err)
		return
	}
	if pic.Version != "" {
		out.AvatarVersion, out.AvatarSource = &pic.Version, pic.Source
	}
	kit.OK(w, r, out)
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) { h.view(w, r) }

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email     *string `json:"email"`
		FirstName *string `json:"first_name"`
		LastName  *string `json:"last_name"`
		Language  *string `json:"language"`
		TimeZone  *string `json:"time_zone"`
		Formats   *string `json:"formats"`
		Clock     *string `json:"clock"`
		Theme     *string `json:"theme"`
		// PictureOnWebsites is the person's own word; no admin sets it.
		PictureOnWebsites *bool `json:"picture_on_websites"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Theme != nil && *in.Theme != "" && !branding.ValidThemeMode(*in.Theme) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.theme_mode_invalid", "theme_mode_invalid")
		return
	}
	p := authn.From(r)
	if in.PictureOnWebsites != nil && p.Impersonator != nil {
		// Nobody agrees for somebody else
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.not_while_impersonating", "not_while_impersonating")
		return
	}
	ctx := r.Context()
	// The account as it is now: the address is compared with the stored one
	a, _, err := authn.GetAccount(ctx, h.d.Store, p.Account.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	prof := authn.ProfileOf(a)
	for _, f := range []struct {
		dst *string
		v   *string
	}{{&prof.Email, in.Email}, {&prof.FirstName, in.FirstName}, {&prof.LastName, in.LastName}, {&prof.Language, in.Language},
		{&prof.TimeZone, in.TimeZone}, {&prof.Formats, in.Formats}, {&prof.Clock, in.Clock}} {
		if f.v != nil {
			*f.dst = strings.TrimSpace(*f.v)
		}
	}
	// A new address of one's own needs a step-up and is the account's only
	// once the link mailed to it is opened; until then the old one stays.
	// Taking the address away needs the step-up too.
	change := prof.Email != a.Email
	var proof signinproof.Proof
	if change {
		if err := prof.Check(); err != nil {
			signin.AccountError(w, r, err)
			return
		}
		if !h.a.SessionSteppedUp(r) {
			routeutil.Fail(w, r, http.StatusForbidden, "api_errors.step_up_required", "step_up_required")
			return
		}
		var ok bool
		if proof, ok = signinsettings.OwnChange(w, r, h.a, false); !ok {
			return
		}
	}
	now := h.a.Now()
	var base string
	if change && prof.Email != "" {
		// One confirmation mail a minute, so a step-up cannot mail any
		// address again and again
		if !h.cooledDown(w, r, a.ID, now) || !h.mailLimits(w, r, prof.Email, false) {
			return
		}
		var ok bool
		if base, ok = h.confirmationBase(w, r); !ok {
			return
		}
	}
	sender := securitymail.New(h.d)
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := authn.UpdateProfile(ctx, tx, a.ID, prof, now); err != nil {
			return err
		}
		if in.Theme != nil {
			if _, err := tx.Exec(ctx, `UPDATE accounts SET theme = ? WHERE id = ?`, *in.Theme, a.ID); err != nil {
				return err
			}
		}
		if in.PictureOnWebsites != nil {
			if err := pictures.SetOnWebsites(ctx, tx, a.ID, *in.PictureOnWebsites); err != nil {
				return err
			}
		}
		if change && prof.Email == "" {
			if err := authn.SetEmail(ctx, tx, proof, a.ID, "", false, now); err != nil {
				return err
			}
			if err := auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "profile.email_removed", TargetType: "account",
				TargetID: routeutil.IDText(a.ID)}); err != nil {
				return err
			}
		}
		if change && prof.Email != "" {
			if err := h.queueConfirmation(r, tx, proof, false, sender, a, prof.Email, base, now); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "profile.updated", TargetType: "account", TargetID: routeutil.IDText(a.ID)})
	})
	if err != nil {
		if signin.AccountError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "update", err)
		return
	}
	sender.Wake()
	h.view(w, r)
}

// confirmationBase is the console address of confirmation links: the one
// an admin set, never the request's, whose Host the asker chooses. Without
// it, or without mail, it answers 409 itself.
func (h *handlers) confirmationBase(w http.ResponseWriter, r *http.Request) (string, bool) {
	ctx := r.Context()
	ready := false
	if h.d.Mail != nil {
		var err error
		if _, ready, err = h.d.Mail.Ready(ctx, nil); err != nil {
			routeutil.Internal(w, r, "mail settings", err)
			return "", false
		}
	}
	set, err := h.a.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return "", false
	}
	if !ready {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.email_confirmation_unavailable", "email_confirmation_unavailable")
		return "", false
	}
	return set.PublicURL, routeutil.RequireMailAddress(w, r, set.PublicURL)
}

// cooledDown answers 429 itself when the account's last confirmation mail
// went out less than emailconfirm.Cooldown ago, whether its change was
// cancelled since or not.
func (h *handlers) cooledDown(w http.ResponseWriter, r *http.Request, account int64, now time.Time) bool {
	last, ok, err := emailconfirm.LastSent(r.Context(), h.d.Store, account)
	if err != nil {
		routeutil.Internal(w, r, "last confirmation", err)
		return false
	}
	if ok && now.Sub(last) < emailconfirm.Cooldown {
		w.Header().Set("Retry-After", strconv.Itoa(int((emailconfirm.Cooldown-now.Sub(last)).Seconds())+1))
		routeutil.Fail(w, r, http.StatusTooManyRequests, "api_errors.email_confirmation_recent", "email_confirmation_recent")
		return false
	}
	return true
}

// mailLimits counts a confirmation mail to email against the limits per
// recipient address and per address of the asker (limits.Set), so several
// accounts cannot mail one address, or one source many, once a minute
// each. It answers 429 itself. own is set for a mail to the account's own
// stored address, which counts against a budget of its own per address:
// others asking for changes to that address cannot keep its holder from
// getting the link, and accounts that have it stored still cannot mail it
// more than three times an hour.
func (h *handlers) mailLimits(w http.ResponseWriter, r *http.Request, email string, own bool) bool {
	l := h.d.Limits
	if l == nil || l.ConfirmMailTo == nil || l.ConfirmMailFrom == nil {
		return true
	}
	// The source first, so that a request it refuses spends nothing of
	// the address's mails
	if !l.ConfirmMailFrom.Allow(w, r) {
		return false
	}
	if own {
		email = "own:" + email
	}
	return l.ConfirmMailTo.Allow(w, limits.ForRecipient(r, email))
}

// queueConfirmation makes the link that gives the account the address and
// mails it there.
// again mails the link again for the address the account has or waits
// for, which needs no proof; otherwise the proof makes the link for a new
// address.
func (h *handlers) queueConfirmation(r *http.Request, tx *store.Tx, proof signinproof.Proof, again bool, sender *securitymail.Sender, a authn.Account,
	email, base string, now time.Time) error {
	ctx := r.Context()
	var token string
	var end time.Time
	var err error
	if again {
		token, end, err = emailconfirm.Again(ctx, tx, a.ID, email, now)
	} else {
		token, end, err = emailconfirm.Create(ctx, tx, proof, a.ID, email, now)
	}
	if err != nil {
		return err
	}
	queued, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindEmailConfirm, Account: a, To: email, Address: email,
		BaseURL: base, Link: h.d.ConsoleURL(base, emailconfirm.Path+"#"+token), LinkExpires: end})
	if err != nil {
		return err
	}
	return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "profile.email_confirmation_sent", TargetType: "account",
		TargetID: routeutil.IDText(a.ID), Details: map[string]any{"email": email, "mailed": queued}})
}

// sendConfirmation mails the link of the change that waits once more, or,
// with none, a link that confirms the address the account has. A minute
// passes between two such mails.
func (h *handlers) sendConfirmation(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	ctx := r.Context()
	a, _, err := authn.GetAccount(ctx, h.d.Store, p.Account.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	now := h.a.Now()
	pending, waiting, err := emailconfirm.Of(ctx, h.d.Store, a.ID, now)
	if err != nil {
		routeutil.Internal(w, r, "pending address", err)
		return
	}
	email := pending.Email
	if !waiting {
		// An account with a system role confirms an address someone else
		// confirmed for it again, so password resets reach it (P151e)
		if a.Email == "" || (a.EmailConfirmed && (a.SystemRole == "" || a.EmailByHolder)) {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.email_nothing_to_confirm", "email_nothing_to_confirm")
			return
		}
		email = a.Email
	}
	own := a.Email != "" && strings.EqualFold(strings.TrimSpace(email), strings.TrimSpace(a.Email))
	if !h.cooledDown(w, r, a.ID, now) || !h.mailLimits(w, r, email, own) {
		return
	}
	base, ok := h.confirmationBase(w, r)
	if !ok {
		return
	}
	sender := securitymail.New(h.d)
	if err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		return h.queueConfirmation(r, tx, signinproof.Proof{}, true, sender, a, email, base, now)
	}); err != nil {
		routeutil.Internal(w, r, "confirmation", err)
		return
	}
	sender.Wake()
	h.view(w, r)
}

// cancelConfirmation ends the change that waits; the address stays.
func (h *handlers) cancelConfirmation(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	ctx := r.Context()
	if err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := emailconfirm.End(ctx, tx, p.Account.ID, h.a.Now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "profile.email_change_cancelled", TargetType: "account",
			TargetID: routeutil.IDText(p.Account.ID)})
	}); err != nil {
		routeutil.Internal(w, r, "cancel", err)
		return
	}
	h.view(w, r)
}

// password changes the own password: the current one must fit, the new
// one follow the rule. The account's other sessions end.
func (h *handlers) password(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	p := authn.From(r)
	if p.Account.IdentitySource != authn.SourceLocal {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.not_local_account", "not_local_account")
		return
	}
	if p.Account.PasswordHash == "" || !auth.VerifyPassword(p.Account.PasswordHash, in.CurrentPassword) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.current_password_wrong", "current_password_wrong")
		return
	}
	switch auth.CheckNewPassword(in.NewPassword) {
	case auth.ErrPasswordTooShort:
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.password_too_short", "password_too_short")
		return
	case auth.ErrPasswordTooLong:
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.password_too_long", "password_too_long")
		return
	}
	if !secroutes.PasswordAllowed(w, r, h.d.Store, in.NewPassword, p.Account.Username) {
		return
	}
	hash, err := auth.HashPassword(in.NewPassword)
	if err != nil {
		routeutil.Internal(w, r, "hash", err)
		return
	}
	ctx := r.Context()
	var ended int64
	sender := securitymail.New(h.d)
	// The current password was checked above
	proof, ok := signinsettings.OwnChange(w, r, h.a, true)
	if !ok {
		return
	}
	forget := func(context.Context) {}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := authn.SetPassword(ctx, tx, proof, p.Account.ID, hash, h.a.Now()); err != nil {
			return err
		}
		var err error
		forget = firstowner.Forget(h.d.Store, h.d.DataDir(), authn.Actor(r), p.Account.ID, p.Account.Username)
		if ended, err = h.a.Sessions().DeleteAccount(ctx, tx, proof, p.Account.ID, p.Session.ID); err != nil {
			return err
		}
		if _, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindPasswordChanged, Account: p.Account,
			Method: securitymail.PasswordBySelf, BaseURL: h.a.MailURL(ctx), At: h.a.Now()}); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "profile.password_changed", TargetType: "account",
			TargetID: routeutil.IDText(p.Account.ID), Details: map[string]any{"sessions_ended": ended}})
	})
	if err != nil {
		routeutil.Internal(w, r, "password", err)
		return
	}
	forget(ctx)
	if h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	sender.Wake()
	kit.OK(w, r, struct {
		SessionsEnded int64 `json:"sessions_ended"`
	}{ended})
}

func (h *handlers) sessions(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	list, err := h.a.Sessions().List(r.Context(), p.Account.ID)
	if err != nil {
		routeutil.Internal(w, r, "sessions", err)
		return
	}
	// The phone app asks with its app session: no browser session is its own.
	var current int64
	if p.Session != nil {
		current = p.Session.ID
	}
	kit.WholePage(w, r, users.Sessions(list, current))
}

func (h *handlers) endSession(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	id, ok := routeutil.ID(w, r, "id", "api_errors.session_not_found", "session_not_found")
	if !ok {
		return
	}
	ctx := r.Context()
	s, found, err := h.a.Sessions().Get(ctx, id)
	if err != nil {
		routeutil.Internal(w, r, "session", err)
		return
	}
	if !found || s.AccountID != p.Account.ID {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.session_not_found", "session_not_found")
		return
	}
	// Ending another sign-in of one's own takes nothing from anyone
	proof, ok := signinsettings.OwnChange(w, r, h.a, true)
	if !ok {
		return
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := authn.ProvedForOwnSignIn(ctx, tx, proof, p.Account.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE id = ?`, id); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "session.ended", TargetType: "session", TargetID: routeutil.IDText(id)})
	})
	if err != nil {
		routeutil.Internal(w, r, "end", err)
		return
	}
	kit.OK(w, r, nil)
}

type totpStart struct {
	Secret string `json:"secret"`
	URI    string `json:"otpauth_uri"`
}

// startTOTP makes a new TOTP secret to confirm. An account that has a
// second factor already must step up first to replace it.
func (h *handlers) startTOTP(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	if p.Account.SecondFactor != "" && (p.Session.StepUpAt.IsZero() || h.a.Now().Sub(p.Session.StepUpAt) > authn.StepUpWindow) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.step_up_required", "step_up_required")
		return
	}
	secret, err := auth.NewTOTPSecret()
	if err != nil {
		routeutil.Internal(w, r, "secret", err)
		return
	}
	sealed, err := h.a.Sealer().Seal(secret)
	if err != nil {
		routeutil.Internal(w, r, "seal", err)
		return
	}
	ctx := r.Context()
	// Setting up a second factor of one's own takes nothing from anyone;
	// the code confirms it (confirmTOTP)
	proof, ok := signinsettings.OwnChange(w, r, h.a, true)
	if !ok {
		return
	}
	if err := authn.ProvedForOwnSignIn(ctx, h.d.Store, proof, p.Account.ID); err != nil {
		routeutil.Internal(w, r, "second factor", err)
		return
	}
	if _, err := h.d.Store.Exec(ctx, `UPDATE accounts SET totp_pending_secret = ? WHERE id = ?`, sealed, p.Account.ID); err != nil {
		routeutil.Internal(w, r, "store", err)
		return
	}
	if err := h.a.ForgetSetupCodes(ctx, h.d.Store, p.Account.Username, false); err != nil {
		routeutil.Internal(w, r, "store", err)
		return
	}
	kit.OK(w, r, totpStart{Secret: secret, URI: auth.TOTPURI(secret, "NeoPBX", p.Account.Username)})
}

type codes struct {
	RecoveryCodes []string `json:"recovery_codes"`
}

// errSetupEnded: the setup of the authenticator app ended while its code was
// checked, as a passkey was added or another setup began.
var errSetupEnded = errors.New("me: the setup of the authenticator app has ended")

// confirmTOTP turns TOTP on with a code of the pending secret and answers
// the recovery codes, shown this once.
func (h *handlers) confirmTOTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	p := authn.From(r)
	ctx := r.Context()
	a, _, err := authn.GetAccount(ctx, h.d.Store, p.Account.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	if a.TOTPPending == "" {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.totp_not_started", "totp_not_started")
		return
	}
	secret, err := h.a.Sealer().Open(a.TOTPPending)
	if err != nil {
		routeutil.Internal(w, r, "open", err)
		return
	}
	step, ended, err := h.a.CheckSetupCode(ctx, a, secret, in.Code)
	if ended {
		// Too many wrong codes end this setup; the next has a new secret
		if err := h.dropPending(r, a); err != nil {
			routeutil.Internal(w, r, "end the setup", err)
			return
		}
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.totp_not_started", "totp_not_started")
		return
	}
	if errors.Is(err, authn.ErrCode) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.code_invalid", "code_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "check the code", err)
		return
	}
	list, err := auth.NewRecoveryCodes()
	if err != nil {
		routeutil.Internal(w, r, "codes", err)
		return
	}
	hashed, err := auth.HashRecoveryCodes(list)
	if err != nil {
		routeutil.Internal(w, r, "codes", err)
		return
	}
	sender := securitymail.New(h.d)
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if _, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindFactorAdded, Account: a, Method: securitymail.MethodTOTP,
			BaseURL: h.a.MailURL(ctx), At: h.a.Now()}); err != nil {
			return err
		}
		// The pending secret was written with the person's proof; the code
		// from it shows the authenticator app holds it
		proof := signinsettings.Own(r, h.a, true)
		if err := authn.ProvedForOwnSignIn(ctx, tx, proof, a.ID); err != nil {
			return err
		}
		res, err := tx.Exec(ctx, `UPDATE accounts SET second_factor = ?, totp_secret = ?, totp_pending_secret = '', totp_last_step = ?,
			recovery_codes = ? WHERE id = ? AND totp_pending_secret = ?`, auth.MethodTOTP, a.TOTPPending, step, hashed, a.ID, a.TOTPPending)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errSetupEnded
		}
		if _, err := tx.Exec(ctx, `UPDATE sessions SET must_enrol = 0 WHERE account_id = ?`, a.ID); err != nil {
			return err
		}
		if err := h.a.ForgetSetupCodes(ctx, tx, a.Username, true); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "profile.second_factor_enabled", TargetType: "account",
			TargetID: routeutil.IDText(a.ID), Details: map[string]any{"method": auth.MethodTOTP}})
	})
	if errors.Is(err, errSetupEnded) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.totp_not_started", "totp_not_started")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "enable", err)
		return
	}
	sender.Wake()
	kit.OK(w, r, codes{RecoveryCodes: list})
}

// dropPending forgets the secret of a setup, unless another one began since.
func (h *handlers) dropPending(r *http.Request, a authn.Account) error {
	ctx := r.Context()
	if err := authn.ProvedForOwnSignIn(ctx, h.d.Store, signinsettings.Own(r, h.a, true), a.ID); err != nil {
		return err
	}
	_, err := h.d.Store.Exec(ctx, `UPDATE accounts SET totp_pending_secret = '' WHERE id = ? AND totp_pending_secret = ?`, a.ID, a.TOTPPending)
	return err
}

// removeFactor turns the authenticator app off. Passkeys stay; with none
// left the second factor is off and the recovery codes go. While the
// server requires a second factor, a local account keeps its last one.
func (h *handlers) removeFactor(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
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
		if err := authn.ProvedForOwnSignIn(ctx, tx, proof, a.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET totp_secret = '', totp_pending_secret = '' WHERE id = ?`,
			a.ID); err != nil {
			return err
		}
		still, err := authn.SyncSecondFactor(ctx, tx, proof, a.ID, now)
		if err != nil {
			return err
		}
		if !still && set.RequireSecondFactor && a.IdentitySource != authn.SourceOIDC {
			return errLastFactor
		}
		if a.TOTPSecret != "" {
			if _, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindFactorRemoved, Account: a,
				Method: securitymail.MethodTOTP, BaseURL: h.a.MailURL(ctx), At: now}); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "profile.second_factor_removed", TargetType: "account",
			TargetID: routeutil.IDText(a.ID), Details: map[string]any{"method": auth.MethodTOTP, "second_factor_left": still}})
	})
	if errors.Is(err, errLastFactor) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.second_factor_required", "second_factor_required")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "remove", err)
		return
	}
	sender.Wake()
	kit.OK(w, r, nil)
}

func (h *handlers) newCodes(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	if p.Account.SecondFactor == "" {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.no_second_factor", "no_second_factor")
		return
	}
	list, err := auth.NewRecoveryCodes()
	if err != nil {
		routeutil.Internal(w, r, "codes", err)
		return
	}
	hashed, err := auth.HashRecoveryCodes(list)
	if err != nil {
		routeutil.Internal(w, r, "codes", err)
		return
	}
	ctx := r.Context()
	proof, ok := signinsettings.OwnChange(w, r, h.a, false)
	if !ok {
		return
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := authn.ProvedForOwnSignIn(ctx, tx, proof, p.Account.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET recovery_codes = ? WHERE id = ?`, hashed, p.Account.ID); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "profile.recovery_codes_renewed", TargetType: "account", TargetID: routeutil.IDText(p.Account.ID)})
	})
	if err != nil {
		routeutil.Internal(w, r, "codes", err)
		return
	}
	kit.OK(w, r, codes{RecoveryCodes: list})
}

// accountSettings are the server's sign-in settings.
type accountSettings struct {
	RequireSecondFactor bool     `json:"require_second_factor"`
	MultiCompany        bool     `json:"multi_company"`
	SessionIdleSeconds  int64    `json:"session_idle_seconds"`
	SessionMaxSeconds   int64    `json:"session_max_age_seconds"`
	RememberMeSeconds   int64    `json:"remember_me_seconds"`
	SessionsPerAccount  int      `json:"sessions_per_account"`
	LoginMaxFailures    int      `json:"login_max_failures"`
	LoginLockoutSeconds int64    `json:"login_lockout_seconds"`
	AddressMaxFailures  int      `json:"address_max_failures"`
	ConsoleAllowFrom    []string `json:"console_allow_from"`
	YourAddress         string   `json:"your_address"`
	// PasskeySignIn lets a passkey sign in without a password.
	PasskeySignIn bool `json:"passkey_sign_in"`
	// PicturesFromSignIn takes people's pictures from the sign-in
	// provider and the directory (on by default).
	PicturesFromSignIn bool `json:"pictures_from_sign_in"`
	// PublicURL is the console's address as people reach it, for links in
	// mails and passkeys; "" uses each request's address.
	PublicURL string `json:"public_url"`
	// APITokensChangeSignIn lets API tokens change single sign-on, the
	// directory connection and the mail relay (decision P148).
	APITokensChangeSignIn bool `json:"api_tokens_change_sign_in"`
}

func (h *handlers) current(r *http.Request) (accountSettings, error) {
	ctx := r.Context()
	set, err := h.a.Settings(ctx)
	if err != nil {
		return accountSettings{}, err
	}
	multi, err := access.MultiCompany(ctx, h.d.Store)
	if err != nil {
		return accountSettings{}, err
	}
	allow := []string{}
	if s := allowfrom.Format(set.AllowFrom); s != "" {
		allow = strings.Split(s, ",")
	}
	pics, err := pictures.FromSignIn(ctx, h.d.Store)
	if err != nil {
		return accountSettings{}, err
	}
	return accountSettings{
		PicturesFromSignIn: pics, RequireSecondFactor: set.RequireSecondFactor, MultiCompany: multi,
		SessionIdleSeconds: int64(set.Session.Idle.Seconds()), SessionMaxSeconds: int64(set.Session.MaxAge.Seconds()),
		RememberMeSeconds: int64(set.Session.RememberMaxAge.Seconds()), SessionsPerAccount: set.Session.MaxPerAccount,
		LoginMaxFailures: set.MaxFailures, LoginLockoutSeconds: int64(set.Lockout.Seconds()), AddressMaxFailures: set.AddressMaxFailures,
		ConsoleAllowFrom: allow, YourAddress: kit.ClientIP(r),
		PasskeySignIn: set.PasskeySignIn, PublicURL: set.PublicURL, APITokensChangeSignIn: set.TokensChangeSignIn,
	}, nil
}

func (h *handlers) settings(w http.ResponseWriter, r *http.Request) {
	out, err := h.current(r)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	kit.OK(w, r, out)
}

// mayUseAddress refuses another console address than the one in use unless an
// owner asks: every link of a sign-in mail follows it.
func (h *handlers) mayUseAddress(w http.ResponseWriter, r *http.Request, address string) bool {
	set, err := h.a.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return false
	}
	return address == set.PublicURL || signinsettings.OwnerOnly(w, r)
}

// saveSettings saves the settings that are sent. An allow list that does
// not hold the request's own address is refused, so nobody locks
// themselves out by accident.
func (h *handlers) saveSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RequireSecondFactor *bool     `json:"require_second_factor"`
		MultiCompany        *bool     `json:"multi_company"`
		SessionIdleSeconds  *int64    `json:"session_idle_seconds"`
		SessionMaxSeconds   *int64    `json:"session_max_age_seconds"`
		RememberMeSeconds   *int64    `json:"remember_me_seconds"`
		SessionsPerAccount  *int64    `json:"sessions_per_account"`
		LoginMaxFailures    *int64    `json:"login_max_failures"`
		LoginLockoutSeconds *int64    `json:"login_lockout_seconds"`
		AddressMaxFailures  *int64    `json:"address_max_failures"`
		ConsoleAllowFrom    *[]string `json:"console_allow_from"`
		PasskeySignIn       *bool     `json:"passkey_sign_in"`
		PicturesFromSignIn  *bool     `json:"pictures_from_sign_in"`
		PublicURL           *string   `json:"public_url"`
		// The route takes a browser session with a step-up only: a token
		// never switches this (decision P148)
		APITokensChangeSignIn *bool `json:"api_tokens_change_sign_in"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	values := map[string]string{}
	if in.PasskeySignIn != nil {
		values[authn.KeyPasskeySignIn] = map[bool]string{true: "1", false: "0"}[*in.PasskeySignIn]
	}
	if in.PublicURL != nil {
		u, err := config.ParsePublicURL(*in.PublicURL)
		if err != nil {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.public_url_invalid", "public_url_invalid")
			return
		}
		if !h.mayUseAddress(w, r, u) {
			return
		}
		values[authn.KeyPublicURL] = u
	}
	changed := []string{}
	num := func(v *int64, key, name string, min, max int64) bool {
		if v == nil {
			return true
		}
		if *v < min || *v > max {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.setting_out_of_range", "setting_out_of_range")
			return false
		}
		values[key] = strconv.FormatInt(*v, 10)
		changed = append(changed, name)
		return true
	}
	if (in.SessionIdleSeconds != nil && config.SessionLimit(*in.SessionIdleSeconds, config.MinIdleSeconds) != *in.SessionIdleSeconds) ||
		(in.SessionMaxSeconds != nil && config.SessionLimit(*in.SessionMaxSeconds, config.MinSessionAgeSeconds) != *in.SessionMaxSeconds) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.setting_out_of_range", "setting_out_of_range")
		return
	}
	if !num(in.SessionIdleSeconds, authn.KeySessionIdle, "session_idle_seconds", 0, 366*86400) ||
		!num(in.SessionMaxSeconds, authn.KeySessionMaxAge, "session_max_age_seconds", 0, 366*86400) ||
		!num(in.RememberMeSeconds, authn.KeySessionRemember, "remember_me_seconds", 60, 366*86400) ||
		!num(in.SessionsPerAccount, authn.KeySessionMax, "sessions_per_account", 1, 1000) ||
		!num(in.LoginMaxFailures, authn.KeyLoginMaxFailures, "login_max_failures", 1, 1000) ||
		!num(in.LoginLockoutSeconds, authn.KeyLoginLockout, "login_lockout_seconds", 1, 86400) ||
		!num(in.AddressMaxFailures, authn.KeyAddressMaxFailures, "address_max_failures", 1, 100000) {
		return
	}
	if in.PasskeySignIn != nil {
		changed = append(changed, "passkey_sign_in")
	}
	if in.PicturesFromSignIn != nil {
		values[pictures.KeyFromSignIn] = map[bool]string{true: "1", false: "0"}[*in.PicturesFromSignIn]
		changed = append(changed, "pictures_from_sign_in")
	}
	if in.PublicURL != nil {
		changed = append(changed, "public_url")
	}
	if in.APITokensChangeSignIn != nil {
		values[authn.KeyTokensChangeSignIn] = map[bool]string{true: "1", false: "0"}[*in.APITokensChangeSignIn]
		changed = append(changed, "api_tokens_change_sign_in")
	}
	if in.RequireSecondFactor != nil {
		values[authn.KeyRequireSecond] = map[bool]string{true: "1", false: "0"}[*in.RequireSecondFactor]
		changed = append(changed, "require_second_factor")
	}
	if in.ConsoleAllowFrom != nil {
		list, err := allowfrom.Parse(strings.Join(*in.ConsoleAllowFrom, ","))
		if err != nil {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.allow_from_invalid", "allow_from_invalid")
			return
		}
		if !allowfrom.Allowed(list, kit.ClientIP(r)) {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.allow_from_locks_you_out", "allow_from_locks_you_out")
			return
		}
		values[allowfrom.Key] = allowfrom.Format(list)
		changed = append(changed, "console_allow_from")
	}
	ctx := r.Context()
	if in.PublicURL != nil {
		ok, err := routeutil.ConsoleAddressAgrees(ctx, h.d, map[string]string{authn.KeyPublicURL: values[authn.KeyPublicURL]})
		if err != nil {
			routeutil.Internal(w, r, "settings", err)
			return
		}
		if !ok {
			routeutil.ConsoleAddressRefusal(w, r)
			return
		}
	}
	var released []calling.Unassigned
	var keys routeutil.PhoneKeys
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if in.MultiCompany != nil {
			was, err := access.MultiCompany(ctx, tx)
			if err != nil {
				return err
			}
			if err := keys.Before(ctx, tx); err != nil {
				return err
			}
			if err := access.SetMultiCompany(ctx, tx, *in.MultiCompany); err != nil {
				return err
			}
			changed = append(changed, "multi_company")
			if !was && *in.MultiCompany {
				// Groups without a department keep their creator's
				// company of now; an extension whose person is not in its
				// company stays there without them (#766)
				if err := chat.StoreGroupCompanies(ctx, tx); err != nil {
					return err
				}
				if released, err = routeutil.ReleaseOutsideCompany(r, h.d, tx, 0); err != nil {
					return err
				}
				// What stops counting the moment the mode goes on
				links, err := inactiveLinks(ctx, tx)
				if err != nil {
					return err
				}
				if err := auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.multi_company_links_inactive",
					TargetType: "settings", TargetID: "accounts", Details: map[string]any{"links": links,
						"unassigned_extensions": len(released)}}); err != nil {
					return err
				}
			}
			if err := keys.After(ctx, tx); err != nil {
				return err
			}
		}
		for k, v := range values {
			if err := store.PutConfigProved(ctx, tx, signinsettings.ProofOf(r), k, v, h.a.Now()); err != nil {
				return err
			}
		}
		if in.PicturesFromSignIn != nil && !*in.PicturesFromSignIn {
			// The pictures taken from sign-ins go with the switch
			if _, err := pictures.RemoveTaken(ctx, tx, h.a.Now()); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.accounts_changed", TargetType: "settings",
			TargetID: "accounts", Details: map[string]any{"changed": changed}})
	})
	var refusal *access.MultiCompanyRefusal
	switch {
	case errors.As(err, &refusal) && errors.Is(err, access.ErrManyMemberships):
		kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.many_memberships", kit.Vars{"accounts": firstNames(refusal.Names, ", ")}), "many_memberships")
		return
	case errors.As(err, &refusal) && errors.Is(err, access.ErrRangesOverlap):
		kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.multi_company_ranges_overlap", kit.Vars{"ranges": firstNames(refusal.Names, "; ")}), "number_ranges_overlap")
		return
	case err != nil:
		routeutil.Internal(w, r, "settings", err)
		return
	}
	h.a.SettingsChanged()
	// Multi-company mode decides which lines a department may use and the
	// emergency order (decision P71): the calling directory, the engine
	// and the failsafe read it again.
	if in.MultiCompany != nil && h.d.Media != nil {
		// The default prompt set speaks for everyone or for no one
		if err := h.d.Media.CompaniesChanged(ctx, *in.MultiCompany); err != nil {
			logging.Logf("media", "WARN: %v", err)
		}
	}
	if in.MultiCompany != nil && h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	if h.d.Bus != nil {
		// Open sockets check the allow list again at once.
		h.d.Bus.SettingsChanged(events.SettingsAccounts)
	}
	if in.MultiCompany != nil {
		// Who belongs to which company changed; phones whose keys watch
		// another company fetch their files again (#766)
		routeutil.Released(h.d, released)
		keys.Resync(r, h.d, "multi_company_changed")
	}
	h.settings(w, r)
}
