package signin

import (
	"context"
	"errors"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// refused reports whether err is a no to a password or code, and not a check
// that could not be made.
func refused(err error) bool {
	return slices.ContainsFunc([]error{authn.ErrCredentials, authn.ErrDisabled, authn.ErrCode, authn.ErrNoAccount, authn.ErrCollision, authn.ErrDirectoryDown},
		func(no error) bool { return errors.Is(err, no) })
}

// codesLocked writes the audit entry of an account whose authenticator codes
// are refused after too many wrong ones, and mails the person, the owners and
// the system admins: whoever entered them knows the password. The codes stay
// refused when one of these fails.
func (h *handlers) codesLocked(ctx context.Context, l authn.CodesLocked) {
	warn := func(what string, err error) {
		if err != nil {
			logging.Logf("auth", "WARN: too many wrong codes for account %d: %s: %v", l.Account.ID, what, err)
		}
	}
	warn("audit entry", auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaSession, IP: l.IP}, auditlog.Entry{
		Action: "auth.sign_in_failed", TargetType: "account", TargetID: routeutil.IDText(l.Account.ID),
		Details: map[string]any{"username": l.Account.Username, "reason": "second_factor_locked"}}))
	sender := securitymail.New(h.d)
	notice := securitymail.Notice{Kind: securitymail.KindFactorLocked, Account: l.Account, IP: l.IP, At: h.a.Now(), Until: l.Until,
		BaseURL: h.a.MailURL(ctx)}
	_, err := sender.Queue(ctx, h.d.Store, notice)
	warn("mail to the person", err)
	notice.About = &securitymail.About{Username: l.Account.Username}
	admins, err := h.admins(ctx, l.Account.ID)
	warn("read the admins", err)
	for _, a := range admins {
		notice.Account = a
		_, err := sender.Queue(ctx, h.d.Store, notice)
		warn("mail to "+a.Username, err)
	}
	sender.Wake()
}

// admins are the active owners and system admins besides the account except.
func (h *handlers) admins(ctx context.Context, except int64) ([]authn.Account, error) {
	rows, err := h.d.Store.Query(ctx, `SELECT id FROM accounts WHERE system_role IN (?, ?) AND status = 'active' AND id <> ? ORDER BY id`,
		auth.RoleOwner, auth.RoleSystemAdmin, except)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []authn.Account
	for _, id := range ids {
		a, found, err := authn.GetAccount(ctx, h.d.Store, id)
		if err != nil {
			return out, err
		}
		if found {
			out = append(out, a)
		}
	}
	return out, nil
}
