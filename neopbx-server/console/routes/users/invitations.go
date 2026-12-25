package users

import (
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"net/http"
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/invitations"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// App invitations of an account (docs/app-sign-in.md, Invitation). Making
// one needs account.edit on the account, like a password link, and a
// step-up; reading them needs account.view; withdrawing one needs
// account.edit. The answer of a new invitation carries its link once; the
// server keeps only the secret's hash.

// InvitePath is the console page an invitation's link opens in a browser.
// The secret is in the fragment, which no browser sends to a server.
const InvitePath = "/invite"

func (h *handlers) registerInvitations(d *kit.Deps, a *authn.Service) {
	d.Router.Get("/api/users/{id}/app-invitations", h.listInvitations, d.RequirePermission("account.view"))
	// An app invitation for an account with a system role is a sign-in
	// setting (P151d): the handler calls signinsettings.ChangeRoles
	d.Router.Post("/api/users/{id}/app-invitations", h.createInvitation, d.RequirePermission("account.edit"), a.StepUpForSessions,
		signinsettings.ChangesPart(d, a, signinsettings.AreaRoles))
	d.Router.Delete("/api/users/{id}/app-invitations/{invitation_id}", h.withdrawInvitation, d.RequirePermission("account.edit"))
}

type invitationList struct {
	Items  []invitations.Invitation `json:"items"`
	Total  int                      `json:"total"`
	Limit  int                      `json:"limit"`
	Offset int                      `json:"offset"`
	// Possible says the account can get an invitation now.
	Possible bool `json:"possible"`
}

func (h *handlers) listInvitations(w http.ResponseWriter, r *http.Request) {
	a, ok := h.target(w, r, "account.view")
	if !ok {
		return
	}
	ctx := r.Context()
	list, err := invitations.List(ctx, h.d.Store, a.ID, h.a.Now())
	if err != nil {
		routeutil.Internal(w, r, "invitations", err)
		return
	}
	reason := invitations.Eligible(ctx, h.d.Store, a)
	if reason != nil && !notEligible(reason) {
		routeutil.Internal(w, r, "invitations", reason)
		return
	}
	kit.OK(w, r, invitationList{Items: list, Total: len(list), Limit: invitations.ListLimit, Possible: reason == nil})
}

func notEligible(err error) bool {
	return errors.Is(err, invitations.ErrNotLocal) || errors.Is(err, invitations.ErrDisabled) || errors.Is(err, invitations.ErrSignedIn) ||
		errors.Is(err, invitations.ErrHasPassword) || errors.Is(err, invitations.ErrHasPasskey)
}

type invitationAnswer struct {
	Invitation invitations.Invitation `json:"invitation"`
	// Link opens the setup in the phone app's scanner or in a browser. It is
	// in this answer only.
	Link string `json:"link"`
	// Server is the address the link names.
	Server     string `json:"server"`
	MailQueued bool   `json:"mail_queued"`
}

// invitationLink is the link of an invitation on the server at origin.
func (h *handlers) invitationLink(origin, secret string) string {
	return h.d.ConsoleURL(origin, InvitePath+"#"+url.Values{"v": {"1"}, "secret": {secret}}.Encode())
}

func (h *handlers) createInvitation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hours    *int `json:"hours"`
		SendMail bool `json:"send_mail"`
	}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	hours := invitations.DefaultLifetime
	if in.Hours != nil {
		hours = *in.Hours
	}
	if !invitations.ValidLifetime(hours) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invitation_lifetime_invalid", "invitation_lifetime_invalid")
		return
	}
	a, ok := h.manageable(w, r, "account.edit")
	if !ok || !h.maySignIn(w, r, a) {
		return
	}
	if p := authn.From(r); p.Impersonator != nil {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.not_while_impersonating", "not_while_impersonating")
		return
	}
	ctx := r.Context()
	set, err := h.a.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	if in.SendMail && !routeutil.RequireMailAddress(w, r, set.PublicURL) {
		return
	}
	origin, ok := appsession.SecureOrigin(routeutil.BaseURL(r, set.PublicURL))
	if !ok {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.app_https_required", "app_https_required")
		return
	}
	actor := authn.Actor(r)
	by := authn.From(r).Account.MailName()
	var out invitationAnswer
	sender := securitymail.New(h.d)
	now := h.a.Now()
	if a.SystemRole != "" && !signinsettings.ChangeRoles(w, r) {
		return
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		secret, inv, err := invitations.Create(ctx, tx, signinsettings.ProofOf(r), invitations.New{Account: a, By: actor, Hours: hours}, now)
		if err != nil {
			return err
		}
		out = invitationAnswer{Invitation: inv, Link: h.invitationLink(origin, secret), Server: origin}
		if in.SendMail {
			if out.MailQueued, err = sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindAppInvitation, Account: a,
				BaseURL: origin, Link: out.Link, LinkExpires: inv.ExpiresAt.Time, By: by}); err != nil {
				return err
			}
			if out.MailQueued {
				out.Invitation.Mailed = true
				return invitations.SetMailed(ctx, tx, inv.ID)
			}
		}
		return nil
	})
	switch {
	case errors.Is(err, invitations.ErrNotLocal):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.not_local_account", "not_local_account")
		return
	case notEligible(err):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.invitation_not_possible", "invitation_not_possible")
		return
	case err != nil:
		routeutil.Internal(w, r, "invitation", err)
		return
	}
	sender.Wake()
	kit.Created(w, r, out)
}

func (h *handlers) withdrawInvitation(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.edit")
	if !ok {
		return
	}
	ctx := r.Context()
	var found bool
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		found, err = invitations.Withdraw(ctx, tx, a.ID, r.PathValue("invitation_id"), authn.Actor(r), h.a.Now())
		return err
	})
	if err != nil {
		routeutil.Internal(w, r, "withdraw the invitation", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.invitation_not_found", "invitation_not_found")
		return
	}
	kit.OK(w, r, nil)
}
