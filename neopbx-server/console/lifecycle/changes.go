package lifecycle

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// What others did to how one signs in as an account (SignInChange.What).
const (
	// Someone other than the holder made a password link
	ChangePasswordLink = "password_link"
	// The password was set through a password link
	ChangePasswordSet = "password_set"
	// The password was set on the server (neopbx-server reset-password)
	ChangePasswordReset = "password_reset"
	// Someone other than the holder set or confirmed the address
	ChangeEmail          = "email"
	ChangeEmailConfirmed = "email_confirmed"
	// Someone other than the holder made an app invitation; one was used;
	// the app's set-up with one was finished
	ChangeAppInvitation      = "app_invitation"
	ChangeAppInvitationUsed  = "app_invitation_used"
	ChangeAppSetupFinished   = "app_setup_finished"
	ChangeIdentityLinked     = "identity_linked"
	ChangeSecondFactorRemove = "second_factor_removed"
)

// SignInChangeLimit is how many changes the dialog that gives an account
// its first system role, and the owners' notice of it, list at most; when
// there are more, they say so (decision P151f).
const SignInChangeLimit = 50

// SignInChange is one thing another party did to how one signs in as an
// account, from the event log.
type SignInChange struct {
	At httpx.Time `json:"at"`
	// By is who did it, Via through what (session, token, app, system,
	// ...).
	By   string `json:"by"`
	Via  string `json:"via"`
	What string `json:"what"`
}

// signInChangesSQL finds the changes in the query, so a run of other
// entries cannot push them past the limit (decision P151f): a password
// link, an app invitation and a removed second factor by someone other
// than the holder; a password set through a link or on the server, a
// provider's identity linked, an app invitation used and its set-up
// finished, whoever did it; and the address set or confirmed by someone
// other than the holder.
const signInChangesSQL = `SELECT at, actor_id, actor_name, via, action, details FROM audit_log
	WHERE (target_type = 'account' AND target_id = ? AND (
		(action IN ('account.password_link_created', 'app_invitation.created', 'account.second_factor_removed')
			AND (actor_id IS NULL OR actor_id <> ?))
		OR action IN ('account.password_set_by_link', 'account.password_reset_locally', 'account.identity_linked',
			'app_invitation.used')
		OR (action = 'account.updated' AND (actor_id IS NULL OR actor_id <> ?)
			AND (details LIKE '%"email_changed":true%' OR details LIKE '%"email_confirmed":true%'))))
	OR (target_type = 'app_session' AND action = 'app_invitation.setup_finished'
		AND target_id IN (SELECT id FROM app_sessions WHERE account_id = ?))
	ORDER BY at DESC, id DESC LIMIT ?`

// SignInChanges lists what other parties did to how one signs in as the
// account since it was made, newest first, at most SignInChangeLimit;
// more says there were more. The person who gives the account its first
// system role sees them first, and the owners' notice names them
// (decisions P151e, P151f).
func SignInChanges(ctx context.Context, q store.Querier, id int64) (changes []SignInChange, more bool, err error) {
	key := strconv.FormatInt(id, 10)
	rows, err := q.Query(ctx, signInChangesSQL, key, id, id, id, SignInChangeLimit+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []SignInChange{}
	for rows.Next() {
		var c SignInChange
		var actor *int64
		var action, details string
		if err := rows.Scan(&c.At, &actor, &c.By, &c.Via, &action, &details); err != nil {
			return nil, false, err
		}
		switch action {
		case "account.password_link_created":
			c.What = ChangePasswordLink
		case "account.password_set_by_link":
			c.What = ChangePasswordSet
		case "account.password_reset_locally":
			c.What = ChangePasswordReset
		case "account.identity_linked":
			c.What = ChangeIdentityLinked
		case "app_invitation.created":
			c.What = ChangeAppInvitation
		case "app_invitation.used":
			c.What = ChangeAppInvitationUsed
		case "app_invitation.setup_finished":
			c.What = ChangeAppSetupFinished
		case "account.second_factor_removed":
			c.What = ChangeSecondFactorRemove
		case "account.updated":
			var d struct {
				EmailChanged bool `json:"email_changed"`
			}
			_ = json.Unmarshal([]byte(details), &d)
			c.What = ChangeEmailConfirmed
			if d.EmailChanged {
				c.What = ChangeEmail
			}
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if len(out) > SignInChangeLimit {
		return out[:SignInChangeLimit], true, nil
	}
	return out, false, nil
}

// ProviderName is the name of the sign-in provider an account is linked
// to, "" when it is gone.
func ProviderName(ctx context.Context, q store.Querier, id int64) string {
	var name string
	_ = q.QueryRow(ctx, `SELECT name FROM oidc_providers WHERE id = ?`, id).Scan(&name)
	return name
}
