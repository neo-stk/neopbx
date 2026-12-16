package lifecycle

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// What others changed about how one signs in as an account (SignInChange.What).
const (
	ChangePasswordLink       = "password_link"
	ChangeEmail              = "email"
	ChangeEmailConfirmed     = "email_confirmed"
	ChangeAppInvitation      = "app_invitation"
	ChangeSecondFactorRemove = "second_factor_removed"
)

// SignInChangeDays is how far back the dialog that gives an account its
// first system role, and the owners' notice of it, look (decision P151e).
const SignInChangeDays = 30

// SignInChange is one change of how one signs in as an account that
// someone other than its holder made, from the event log.
type SignInChange struct {
	At httpx.Time `json:"at"`
	// By is the account that made it, Via through what (session, token,
	// app, ...).
	By   string `json:"by"`
	Via  string `json:"via"`
	What string `json:"what"`
}

// SignInChanges lists what others changed about how one signs in as the
// account since the given time, newest first: password links made, the
// address changed or confirmed, app invitations
// made, the second factor removed. The person who gives the account a
// system role sees them first (decision P151e).
func SignInChanges(ctx context.Context, q store.Querier, id int64, since time.Time) ([]SignInChange, error) {
	rows, err := q.Query(ctx, `SELECT at, actor_id, actor_name, via, action, details FROM audit_log
		WHERE target_type = 'account' AND target_id = ? AND at >= ? AND action IN
		('account.password_link_created', 'account.updated', 'app_invitation.created',
		'account.second_factor_removed')
		ORDER BY at DESC, id DESC LIMIT 50`, strconv.FormatInt(id, 10), store.TimeValue(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SignInChange{}
	for rows.Next() {
		var c SignInChange
		var actor *int64
		var action, details string
		if err := rows.Scan(&c.At, &actor, &c.By, &c.Via, &action, &details); err != nil {
			return nil, err
		}
		if actor != nil && *actor == id {
			continue
		}
		switch action {
		case "account.password_link_created":
			c.What = ChangePasswordLink
		case "app_invitation.created":
			c.What = ChangeAppInvitation
		case "account.second_factor_removed":
			c.What = ChangeSecondFactorRemove
		case "account.updated":
			var d struct {
				EmailChanged   bool `json:"email_changed"`
				EmailConfirmed bool `json:"email_confirmed"`
			}
			_ = json.Unmarshal([]byte(details), &d)
			switch {
			case d.EmailChanged:
				c.What = ChangeEmail
			case d.EmailConfirmed:
				c.What = ChangeEmailConfirmed
			default:
				continue
			}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
