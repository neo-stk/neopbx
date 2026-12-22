package lifecycle

import (
	"context"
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
	// Someone other than the holder removed one passkey
	ChangePasskeyRemoved = "passkey_removed"
	// Someone made the account with a password they chose
	ChangeAccountCreated = "account_created"
)

// SignInChange is what one party did to how one signs in as an account,
// from the event log: one row per kind and party, with how often and the
// last time, so a run of one kind never hides another (decision P151f).
type SignInChange struct {
	// At is the last time.
	At httpx.Time `json:"at"`
	// By is who did it, Via through what (session, token, app, system,
	// ...).
	By    string `json:"by"`
	Via   string `json:"via"`
	What  string `json:"what"`
	Count int    `json:"count"`
}

// signInChangesSQL finds the changes, one row per kind and party: a
// password link, an app invitation, a removed second factor or passkey by someone
// other than the holder; the account made with a password its maker chose;
// a password set through a link or on the server, a provider's identity
// linked, an app invitation used and its set-up finished, whoever did it;
// and the address set or confirmed by someone other than the holder.
const signInChangesSQL = `SELECT MAX(at), actor_name, via, action, email_changed, COUNT(*) FROM (
	SELECT id, at, actor_id, actor_name, via, action,
		CASE WHEN action = 'account.updated' AND details LIKE '%"email_changed":true%' THEN 1 ELSE 0 END AS email_changed
	FROM audit_log
	WHERE (target_type = 'account' AND target_id = ? AND (
		(action IN ('account.password_link_created', 'app_invitation.created', 'account.second_factor_removed',
			'account.passkey_removed')
			AND (actor_id IS NULL OR actor_id <> ?))
		OR (action = 'account.created' AND details LIKE '%"maker_set_sign_in":true%' AND (actor_id IS NULL OR actor_id <> ?))
		OR action IN ('account.password_set_by_link', 'account.password_reset_locally', 'account.identity_linked',
			'app_invitation.used')
		OR (action = 'account.updated' AND (actor_id IS NULL OR actor_id <> ?)
			AND (details LIKE '%"email_changed":true%' OR details LIKE '%"email_confirmed":true%'))))
	OR (target_type = 'app_session' AND action = 'app_invitation.setup_finished'
		AND (details LIKE ? OR target_id IN (SELECT id FROM app_sessions WHERE account_id = ?)))) c
	GROUP BY action, email_changed, actor_id, actor_name, via
	ORDER BY MAX(at) DESC, MAX(id) DESC`

// changeKinds are the kinds of the event log's actions.
var changeKinds = map[string]string{
	"account.password_link_created":  ChangePasswordLink,
	"account.password_set_by_link":   ChangePasswordSet,
	"account.password_reset_locally": ChangePasswordReset,
	"account.identity_linked":        ChangeIdentityLinked,
	"account.created":                ChangeAccountCreated,
	"app_invitation.created":         ChangeAppInvitation,
	"app_invitation.used":            ChangeAppInvitationUsed,
	"app_invitation.setup_finished":  ChangeAppSetupFinished,
	"account.second_factor_removed":  ChangeSecondFactorRemove,
	"account.passkey_removed":        ChangePasskeyRemoved,
}

// SignInChanges lists what other parties did to how one signs in as the
// account since it was made, the last first. The person who gives the
// account its first system role sees them first, and the owners' notice
// names them (decisions P151e, P151f).
func SignInChanges(ctx context.Context, q store.Querier, id int64) ([]SignInChange, error) {
	key := strconv.FormatInt(id, 10)
	// The set-up names its account, so it is found after a first system
	// role ended the app sign-in it was made through
	rows, err := q.Query(ctx, signInChangesSQL, key, id, id, id, `%"account_id":"`+key+`"%`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SignInChange{}
	for rows.Next() {
		var c SignInChange
		var action string
		var emailChanged int
		if err := rows.Scan(&c.At, &c.By, &c.Via, &action, &emailChanged, &c.Count); err != nil {
			return nil, err
		}
		c.What = changeKinds[action]
		if action == "account.updated" {
			c.What = ChangeEmailConfirmed
			if emailChanged == 1 {
				c.What = ChangeEmail
			}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ProviderName is the name of the sign-in provider an account is linked
// to, "" when it is gone.
func ProviderName(ctx context.Context, q store.Querier, id int64) string {
	var name string
	_ = q.QueryRow(ctx, `SELECT name FROM oidc_providers WHERE id = ?`, id).Scan(&name)
	return name
}
