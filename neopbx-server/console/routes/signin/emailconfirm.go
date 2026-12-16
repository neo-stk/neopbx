package signin

import (
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/emailconfirm"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The page /confirm-email#<token> of a mail that confirms a new address
// (console/emailconfirm). It needs no session: the person may open the
// mail on another device. Reading the link changes nothing; the person
// confirms with a button, so a mail scanner that opens links confirms
// nothing.

type confirmationInfo struct {
	Username    string     `json:"username"`
	DisplayName string     `json:"display_name"`
	Email       string     `json:"email"`
	ExpiresAt   httpx.Time `json:"expires_at"`
}

func (h *handlers) peekConfirmation(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := emailconfirm.Peek(ctx, h.d.Store, r.PathValue("token"), h.a.Now())
	if errors.Is(err, emailconfirm.ErrInvalid) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.link_invalid", "link_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "confirmation", err)
		return
	}
	a, found, err := authn.GetAccount(ctx, h.d.Store, c.AccountID)
	if err != nil || !found || a.Status != access.StatusActive {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.link_invalid", "link_invalid")
		return
	}
	kit.OK(w, r, confirmationInfo{Username: a.Username, DisplayName: a.DisplayName(), Email: c.Email, ExpiresAt: httpx.TimeOf(c.ExpiresAt)})
}

// confirm makes the link's address the account's, as a confirmed one, and
// tells the old address. An address another local account has as a
// confirmed one is refused (409 email_confirmed_elsewhere) and the link
// ends: only whoever reads the mail learns it, never which account, and
// the asker only sees the change not happen, as when the mail is ignored.
func (h *handlers) confirm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := h.a.Now()
	sender := securitymail.New(h.d)
	// The notice to the old address links the console address an admin
	// set, never the request's Host, which whoever holds the link chooses
	set, err := h.a.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	var info confirmationInfo
	refused := false
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		c, err := emailconfirm.Take(ctx, tx, r.PathValue("token"), now)
		if err != nil {
			return err
		}
		a, found, err := authn.GetAccount(ctx, tx, c.AccountID)
		if err != nil {
			return err
		}
		if !found || a.Status != access.StatusActive {
			return emailconfirm.ErrInvalid
		}
		elsewhere, err := authn.ConfirmedElsewhere(ctx, tx, a.ID, c.Email)
		if err != nil {
			return err
		}
		if elsewhere {
			refused = true
			return auditlog.Write(ctx, tx, auditlog.Actor{ID: a.ID, Name: a.Username, Via: auditlog.ViaSession, IP: kit.ClientIP(r)},
				auditlog.Entry{Action: "profile.email_confirmation_refused", TargetType: "account", TargetID: routeutil.IDText(a.ID),
					Details: map[string]any{"email": c.Email, "reason": "email_confirmed_elsewhere"}})
		}
		if err := authn.SetEmail(ctx, tx, signinproof.Server(signinproof.EmailConfirmation), a.ID, c.Email, true, now); err != nil {
			return err
		}
		if a.Email != "" && a.Email != c.Email {
			if _, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindEmailChanged, Account: a, To: a.Email,
				Address: c.Email, BaseURL: set.PublicURL, At: now}); err != nil {
				return err
			}
		}
		info = confirmationInfo{Username: a.Username, DisplayName: a.DisplayName(), Email: c.Email, ExpiresAt: httpx.TimeOf(c.ExpiresAt)}
		return auditlog.Write(ctx, tx, auditlog.Actor{ID: a.ID, Name: a.Username, Via: auditlog.ViaSession, IP: kit.ClientIP(r)},
			auditlog.Entry{Action: "profile.email_confirmed", TargetType: "account", TargetID: routeutil.IDText(a.ID),
				Details: map[string]any{"email": c.Email, "previous_email": a.Email}})
	})
	if errors.Is(err, emailconfirm.ErrInvalid) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.link_invalid", "link_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "confirm", err)
		return
	}
	if refused {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.email_confirmed_elsewhere_link", "email_confirmed_elsewhere")
		return
	}
	sender.Wake()
	kit.OK(w, r, info)
}
