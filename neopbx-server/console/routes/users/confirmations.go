package users

import (
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// POST /api/users/email-confirmations marks the addresses of many accounts
// as confirmed at once, for an admin who checked that the list is right
// (the addresses from before migration 0050, which link nobody until they
// are confirmed). Each account is checked as PATCH /api/users/{id} with
// email_confirmed true checks it: one the admin may manage (never the
// own, never an owner), with an address, that no other local account has
// as a confirmed one. Each confirmation is audited on its own
// (account.updated). The rest are answered as skipped, with the reason.

// MaxEmailConfirmations is how many accounts one request names at most.
const MaxEmailConfirmations = 200

// The reasons of a skipped account.
const (
	skipNotFound     = "account_not_found"
	skipCannotManage = "cannot_manage_account"
	skipOwner        = "owner_account"
	// Somebody on a door's list, while the admin may not set that door up
	skipOpensDoor = "account_opens_door"
	// An account with another system role: its address decides where a
	// password reset goes, a sign-in setting confirmed on its own page
	// under those rules (decision P151d)
	skipSystemRole    = "system_role_account"
	skipNoAddress     = "email_missing"
	skipConfirmed     = "email_already_confirmed"
	skipElsewhere     = "email_confirmed_elsewhere"
	codeTooManyIDs    = "too_many_accounts"
	codeNoAccountsSet = "accounts_required"
)

type skippedConfirmation struct {
	UserID string `json:"user_id"`
	Code   string `json:"code"`
}

type confirmationsAnswer struct {
	Confirmed []string              `json:"confirmed_ids"`
	Skipped   []skippedConfirmation `json:"skipped"`
}

func (h *handlers) confirmEmails(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserIDs []string `json:"user_ids"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if len(in.UserIDs) == 0 {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.accounts_required", codeNoAccountsSet)
		return
	}
	if len(in.UserIDs) > MaxEmailConfirmations {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.too_many_accounts", codeTooManyIDs)
		return
	}
	ctx := r.Context()
	g := authn.Grants(r)
	now := h.a.Now()
	out := confirmationsAnswer{Confirmed: []string{}, Skipped: []skippedConfirmation{}}
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		seen := map[int64]bool{}
		for _, raw := range in.UserIDs {
			skip := func(code string) { out.Skipped = append(out.Skipped, skippedConfirmation{UserID: raw, Code: code}) }
			id, ok := routeutil.ParseID(raw)
			if !ok || seen[id] {
				if !ok {
					skip(skipNotFound)
				}
				continue
			}
			seen[id] = true
			a, found, err := authn.GetAccount(ctx, tx, id)
			if err != nil {
				return err
			}
			see := false
			if found {
				if see, err = routeutil.Reaches(ctx, tx, g, "account.view", id); err != nil {
					return err
				}
			}
			// An account the admin may not see is not found, so ids
			// cannot be probed
			if !found || !see {
				skip(skipNotFound)
				continue
			}
			tg, err := access.Load(ctx, tx, id)
			if err != nil {
				return err
			}
			switch {
			case !g.CanManage(tg, "account.edit"):
				skip(skipCannotManage)
				continue
			case tg.Owner:
				skip(skipOwner)
				continue
			case a.SystemRole != "":
				skip(skipSystemRole)
				continue
			case a.Email == "":
				skip(skipNoAddress)
				continue
			case a.EmailConfirmed:
				skip(skipConfirmed)
				continue
			}
			beyond, err := access.OpensDoorBeyond(ctx, tx, g, id)
			if err != nil {
				return err
			}
			if beyond {
				skip(skipOpensDoor)
				continue
			}
			elsewhere, err := authn.ConfirmedElsewhere(ctx, tx, id, a.Email)
			if err != nil {
				return err
			}
			if elsewhere {
				skip(skipElsewhere)
				continue
			}
			// The route is not declared and skips accounts with a system
			// role: it holds no proof, and needs none for the others
			if err := authn.SetEmail(ctx, tx, signinproof.Proof{}, id, a.Email, true, now); err != nil {
				return err
			}
			if err := auditAccount(r, tx, id, auditlog.Entry{Action: "account.updated", TargetType: "account",
				TargetID: routeutil.IDText(id), Details: map[string]any{"email_changed": false, "email_confirmed": true, "many": true}}); err != nil {
				return err
			}
			out.Confirmed = append(out.Confirmed, routeutil.IDText(id))
		}
		return nil
	})
	if err != nil {
		routeutil.Internal(w, r, "confirm addresses", err)
		return
	}
	kit.OK(w, r, out)
}
