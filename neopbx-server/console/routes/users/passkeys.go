package users

import (
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The passkeys of another account (#188): whoever may edit the account
// sees them and removes one, such as the passkey of a lost phone, without
// touching the others.

// accountPasskey is a passkey as an admin sees it.
type accountPasskey struct {
	passkeys.Passkey
	// OnlySignIn says the account signs in with nothing else: it has no
	// password here, no provider and no directory, and no other passkey
	// signs in at this address. Removing it needs allow_no_sign_in.
	OnlySignIn bool `json:"only_sign_in"`
}

// errOnlySignIn refuses the removal of an account's only way to sign in.
var errOnlySignIn = errors.New("the passkey is the account's only way to sign in")

// errOpensDoor: the account's extension opens a door the actor may not change.
var errOpensDoor = errors.New("users: the account opens a door")

// onlySignIn reports whether the account signs in with the passkey and
// nothing else. rpID is the domain passkeys are made for now ("" when
// they do not work at this address: then every domain counts).
func onlySignIn(a authn.Account, list []passkeys.Passkey, id, rpID string) bool {
	if a.IdentitySource != authn.SourceLocal || a.PasswordHash != "" {
		return false
	}
	signsIn := func(p passkeys.Passkey) bool { return p.Passwordless && (rpID == "" || p.RPID == rpID) }
	is := false
	for _, p := range list {
		switch {
		case p.ID == id:
			is = signsIn(p)
		case signsIn(p):
			return false
		}
	}
	return is
}

// passkeyDomain is the domain passkeys are made for at the request's
// address, "" when they do not work there.
func (h *handlers) passkeyDomain(r *http.Request) (string, error) {
	set, err := h.a.Settings(r.Context())
	if err != nil {
		return "", err
	}
	rp, err := routeutil.PasskeyRP(r, set.PublicURL)
	if err != nil {
		return "", nil
	}
	return rp.ID, nil
}

// passkeys answers GET /api/users/{id}/passkeys.
func (h *handlers) passkeys(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.edit")
	if !ok {
		return
	}
	domain, err := h.passkeyDomain(r)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	list, err := passkeys.List(r.Context(), h.d.Store, a.ID)
	if err != nil {
		routeutil.Internal(w, r, "passkeys", err)
		return
	}
	out := make([]accountPasskey, 0, len(list))
	for _, p := range list {
		out = append(out, accountPasskey{Passkey: p, OnlySignIn: onlySignIn(a, list, p.ID, domain)})
	}
	kit.WholePage(w, r, out)
}

// removePasskey answers DELETE /api/users/{id}/passkeys/{passkey_id}: one
// passkey of the account goes, the others stay. The account's only way to
// sign in goes only with ?allow_no_sign_in=true (409 passkey_only_sign_in
// says so first). The person gets the notice of a removed passkey.
func (h *handlers) removePasskey(w http.ResponseWriter, r *http.Request) {
	a, ok := h.manageable(w, r, "account.edit")
	if !ok {
		return
	}
	id, ok := routeutil.ID(w, r, "passkey_id", "api_errors.passkey_not_found", "passkey_not_found")
	if !ok {
		return
	}
	domain, err := h.passkeyDomain(r)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	allowed := r.URL.Query().Get("allow_no_sign_in") == "true"
	// How one signs in as an account with a system role (P151d)
	if a.SystemRole != "" && !signinsettings.ChangeRoles(w, r) {
		return
	}
	ctx := r.Context()
	proof := signinsettings.ProofOf(r)
	sender := securitymail.New(h.d)
	now := h.a.Now()
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		// As the account is now: a password may have been set or another
		// passkey removed since the page was loaded
		current, found, err := authn.GetAccount(ctx, tx, a.ID)
		if err != nil {
			return err
		}
		if !found {
			return passkeys.ErrNotFound
		}
		list, err := passkeys.List(ctx, tx, a.ID)
		if err != nil {
			return err
		}
		only := onlySignIn(current, list, routeutil.IDText(id), domain)
		if only && !allowed {
			return errOnlySignIn
		}
		gone, err := passkeys.Remove(ctx, tx, proof, a.ID, id)
		if err != nil {
			return err
		}
		still, err := authn.SyncSecondFactor(ctx, tx, proof, a.ID, now)
		if err != nil {
			return err
		}
		if !still {
			// It was the second factor
			beyond, err := access.OpensDoorBeyond(ctx, tx, authn.Grants(r), a.ID)
			if err != nil {
				return err
			}
			if beyond {
				return errOpensDoor
			}
		}
		if _, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindFactorRemoved, Account: current,
			Method: securitymail.MethodPasskey, Name: gone.Name, BaseURL: h.a.MailURL(ctx), At: now}); err != nil {
			return err
		}
		return auditAccount(r, tx, a.ID, auditlog.Entry{Action: "account.passkey_removed", TargetType: "account",
			TargetID: routeutil.IDText(a.ID), Details: map[string]any{"username": a.Username, "passkey_id": gone.ID, "name": gone.Name,
				"second_factor_left": still, "no_sign_in_left": only}})
	})
	switch {
	case errors.Is(err, passkeys.ErrNotFound):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.passkey_not_found", "passkey_not_found")
		return
	case errors.Is(err, errOpensDoor):
		opensDoor(w, r)
		return
	case errors.Is(err, errOnlySignIn):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.passkey_only_sign_in", "passkey_only_sign_in")
		return
	case err != nil:
		routeutil.Internal(w, r, "remove passkey", err)
		return
	}
	sender.Wake()
	kit.OK(w, r, nil)
}
