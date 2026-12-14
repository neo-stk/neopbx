package appsignin

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

type enrolmentData struct {
	Name string `json:"name"`
}

func (h *handlers) issueEnrolment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	p := authn.From(r)
	if p.Impersonator != nil {
		fail(w, r, http.StatusForbidden, "not_while_impersonating")
		return
	}
	switch {
	case p.Token != nil:
		if !p.Token.Full || p.Token.ReadOnly {
			fail(w, r, http.StatusForbidden, "token_not_allowed")
			return
		}
		ok, err := h.confirmPassword(r, p, in.Password, in.Code)
		var locked *authn.LockedError
		if errors.As(err, &locked) {
			answerLocked(w, r, locked)
			return
		}
		if !ok || err != nil {
			fail(w, r, http.StatusForbidden, "step_up_failed")
			return
		}
	case p.App != nil && !h.a.SessionSteppedUp(r):
		fail(w, r, http.StatusForbidden, "step_up_required")
		return
	}
	if p.Session != nil && p.Session.MustEnrol && p.Account.SecondFactor == "" {
		fail(w, r, http.StatusForbidden, "second_factor_enrolment_required")
		return
	}
	name, ok := appsession.CleanName(in.Name)
	if !ok {
		fail(w, r, http.StatusBadRequest, "app_install_invalid")
		return
	}
	set, err := h.a.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "sign-in settings", err)
		return
	}
	if set.RequireSecondFactor && p.Account.IdentitySource != authn.SourceOIDC && p.Account.SecondFactor == "" {
		fail(w, r, http.StatusForbidden, "second_factor_enrolment_required")
		return
	}
	origin, ok := appsession.SecureOrigin(routeutil.BaseURL(r, set.PublicURL))
	if !ok {
		fail(w, r, http.StatusBadRequest, "app_https_required")
		return
	}
	data, _ := json.Marshal(enrolmentData{Name: name})
	expires := h.a.Now().Add(appsession.EnrolLifetime)
	secret, err := h.s.Issue(r.Context(), appsession.Grant{AccountID: p.Account.ID, AuthVersion: p.Account.AppAuthVersion,
		Purpose: appsession.Enrolment, Data: data, ExpiresAt: expires}, authn.Actor(r))
	if errors.Is(err, appsession.ErrInvalid) {
		fail(w, r, http.StatusUnauthorized, "token_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "issue enrolment", err)
		return
	}
	params := url.Values{"v": {"1"}, "server": {origin}, "secret": {secret}}
	link := "neopbx://enrol#" + params.Encode()
	kit.Created(w, r, struct {
		Link      string     `json:"link"`
		ExpiresAt httpx.Time `json:"expires_at"`
	}{link, httpx.TimeOf(expires)})
}

func (h *handlers) cancelEnrolment(w http.ResponseWriter, r *http.Request) {
	id, ok := ownAccount(w, r)
	if !ok {
		return
	}
	if p := authn.From(r); p.Token != nil && (!p.Token.Full || p.Token.ReadOnly) {
		fail(w, r, http.StatusForbidden, "token_not_allowed")
		return
	}
	if err := h.s.CancelEnrolment(r.Context(), id, authn.Actor(r)); err != nil {
		routeutil.Internal(w, r, "cancel enrolment", err)
		return
	}
	kit.OK(w, r, nil)
}

// enrolmentInfo is whose account an enrolment code signs the app into,
// and the name the link gives the install ("" for the phone's own).
type enrolmentInfo struct {
	Username    string     `json:"username"`
	DisplayName string     `json:"display_name"`
	InstallName string     `json:"install_name"`
	ExpiresAt   httpx.Time `json:"expires_at"`
}

// peekEnrolment answers whose account an enrolment code signs in, without
// using it, so the app can show the account next to the server before the
// person confirms (#764). The code holder can sign in with it anyway, so
// the name tells them nothing more. A code that would not sign in answers
// 404 enrolment_invalid, whatever the reason.
func (h *handlers) peekEnrolment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Secret string `json:"secret"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	set, err := h.a.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "sign-in settings", err)
		return
	}
	g, err := h.s.PeekEnrolment(ctx, in.Secret, set.RequireSecondFactor)
	if errors.Is(err, appsession.ErrInvalid) {
		fail(w, r, http.StatusNotFound, "enrolment_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "enrolment", err)
		return
	}
	a, found, err := authn.GetAccount(ctx, h.d.Store, g.AccountID)
	if err != nil {
		routeutil.Internal(w, r, "enrolment account", err)
		return
	}
	// The checks the use makes: an active account whose app sign-ins did
	// not end since the code was made, with a second factor when the
	// server requires one.
	if !found || a.Status != "active" || a.AppAuthVersion != g.AuthVersion ||
		set.RequireSecondFactor && a.IdentitySource != authn.SourceOIDC && a.SecondFactor == "" {
		fail(w, r, http.StatusNotFound, "enrolment_invalid")
		return
	}
	var data enrolmentData
	if err := json.Unmarshal(g.Data, &data); err != nil {
		routeutil.Internal(w, r, "enrolment data", err)
		return
	}
	kit.OK(w, r, enrolmentInfo{Username: a.Username, DisplayName: a.DisplayName(), InstallName: data.Name,
		ExpiresAt: httpx.TimeOf(g.ExpiresAt)})
}

func (h *handlers) enrol(w http.ResponseWriter, r *http.Request) {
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
	ctx := r.Context()
	set, err := h.a.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "sign-in settings", err)
		return
	}
	var accountID int64
	pair, savedName, err := h.s.Redeem(ctx, in.Secret, appsession.Enrolment,
		appsession.SignIn{Install: install, Thumbprint: key, Method: "enrolment", IP: kit.ClientIP(r),
			EnrolmentRequiresSecondFactor: set.RequireSecondFactor},
		func(_ store.Querier, g appsession.Grant, signIn *appsession.SignIn) error {
			var data enrolmentData
			if err := json.Unmarshal(g.Data, &data); err != nil {
				return err
			}
			if data.Name != "" {
				signIn.Install.Name = data.Name
			}
			accountID = g.AccountID
			return nil
		})
	if err == nil {
		live.PublishAppEnrolmentRedeemed(h.d.Bus, accountID, live.AppEnrolment{
			SessionID: pair.SessionID,
			Name:      savedName,
			Kind:      install.Kind,
		})
	}
	h.answerPair(w, r, pair, err, "enrolment")
}
