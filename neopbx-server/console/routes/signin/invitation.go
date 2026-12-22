package signin

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/firstowner"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/invitations"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	secroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/security"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An app invitation opened in a browser (/invite#v=1&secret=...): the page
// reads whose account it is and sets the password with it. The secret goes
// in the body, never in the address. Using it here ends it for the app too.
// Every reason it does not work answers 404 invitation_invalid.

func (h *handlers) invitationRefused(w http.ResponseWriter, r *http.Request) {
	routeutil.Fail(w, r, http.StatusNotFound, "api_errors.invitation_invalid", "invitation_invalid")
}

func (h *handlers) chargeInvitation(w http.ResponseWriter, r *http.Request, account int64) bool {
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
	if !h.chargeInvitation(w, r, a.ID) {
		return
	}
	info, err := h.linkFor(r.Context(), a, httpx.TimeOf(inv.ExpiresAt.Time))
	if err != nil {
		routeutil.Internal(w, r, "password rules", err)
		return
	}
	kit.OK(w, r, info)
}

func (h *handlers) useInvitation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Secret   string `json:"secret"`
		Password string `json:"password"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx, now, ip := r.Context(), h.a.Now(), kit.ClientIP(r)
	_, peeked, err := invitations.Peek(ctx, h.d.Store, in.Secret, now)
	if errors.Is(err, invitations.ErrInvalid) {
		h.invitationRefused(w, r)
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "invitation", err)
		return
	}
	if !h.chargeInvitation(w, r, peeked.ID) {
		return
	}
	if !passwordOK(w, r, in.Password) || !secroutes.PasswordAllowed(w, r, h.d.Store, in.Password, peeked.Username) {
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		routeutil.Internal(w, r, "hash", err)
		return
	}
	var a authn.Account
	sender := securitymail.New(h.d)
	forget := func(context.Context) {}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if _, a, err = invitations.Take(ctx, tx, in.Secret, invitations.Use{Via: invitations.ViaBrowser, IP: ip}, now); err != nil {
			return err
		}
		if err := authn.SetPassword(ctx, tx, signinproof.Server(signinproof.PasswordLink), a.ID, hash, now); err != nil {
			return err
		}
		if err := lifecycle.EndAccess(ctx, tx, signinproof.Server(signinproof.PasswordLink), a.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM password_links WHERE account_id = ? AND used_at IS NULL`, a.ID); err != nil {
			return err
		}
		actor := auditlog.Actor{ID: a.ID, Name: a.Username, Via: auditlog.ViaSession, IP: ip}
		forget = firstowner.Forget(h.d.Store, h.d.DataDir(), actor, a.ID, a.Username)
		_, err = sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindAppInvitationUsed, Account: a,
			Method: securitymail.InvitationInBrowser, IP: ip, At: now, BaseURL: h.a.MailURL(ctx)})
		return err
	})
	if errors.Is(err, invitations.ErrInvalid) {
		h.invitationRefused(w, r)
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "use the invitation", err)
		return
	}
	forget(ctx)
	if h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	sender.Wake()
	_ = h.a.ClearLockout(ctx, a.Username)
	kit.OK(w, r, nil)
}
