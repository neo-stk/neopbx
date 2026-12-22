package signin

import (
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passwordlinks"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// "Forgot password" on the sign-in page. A person names their username or
// email address; every active local account it fits with an address gets
// a password link by mail (passwordlinks.ResetLifetime). The answer is the
// same whether an account fits or not, and it takes at least
// ResetAnswerTime, so neither its words nor its timing tell whether an
// account exists. The Login rate limiter counts the requests per address,
// and an account gets at most one such mail per ResetCooldown.
//
// The link is built from the console address an admin set
// (server.public_url, NEOPBX_PUBLIC_URL) and never from the request: the
// asker chooses the request's Host, and a link to their own site would
// hand them the token. Without that address the route answers 409.

// ResetCooldown is the least time between two reset mails of one account.
const ResetCooldown = 5 * time.Minute

// ResetAnswerTime is the least time the answer takes.
var ResetAnswerTime = 400 * time.Millisecond

// resetBase is the console address of reset links: the configured one,
// "" when none is set.
func (h *handlers) resetBase(r *http.Request) (string, error) {
	set, err := h.a.Settings(r.Context())
	if err != nil {
		return "", err
	}
	return set.PublicURL, nil
}

func (h *handlers) requestReset(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	var in struct {
		Login string `json:"login"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	login := strings.TrimSpace(in.Login)
	if login == "" || len(login) > 254 {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.login_required", "login_required")
		return
	}
	ctx := r.Context()
	if h.d.Mail == nil {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.mail_not_configured", "mail_not_configured")
		return
	}
	if _, ready, err := h.d.Mail.Ready(ctx, nil); err != nil {
		routeutil.Internal(w, r, "mail settings", err)
		return
	} else if !ready {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.mail_not_configured", "mail_not_configured")
		return
	}
	base, err := h.resetBase(r)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	if base == "" {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.password_reset_unavailable", "password_reset_unavailable")
		return
	}
	ids, err := h.resetTargets(r, login)
	if err != nil {
		routeutil.Internal(w, r, "find the account", err)
		return
	}
	sender := securitymail.New(h.d)
	now := h.a.Now()
	for _, id := range ids {
		err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
			a, found, err := authn.GetAccount(ctx, tx, id)
			if err != nil || !found || a.Status != access.StatusActive || a.IdentitySource != authn.SourceLocal || a.Email == "" {
				return err
			}
			// An account with a system role gets the mail only at an
			// address its holder confirmed through the mailed link
			// (decision P151e)
			if a.SystemRole != "" && !a.EmailByHolder {
				return nil
			}
			if recent, err := passwordlinks.RecentReset(ctx, tx, id, now.Add(-ResetCooldown)); err != nil || recent {
				return err
			}
			token, end, err := passwordlinks.CreateReset(ctx, tx, id, now)
			if err != nil {
				return err
			}
			queued, err := sender.Queue(ctx, tx, securitymail.Notice{Kind: securitymail.KindPasswordReset, Account: a, BaseURL: base,
				Link: h.d.ConsoleURL(base, passwordlinks.Path+"#"+token), LinkExpires: end})
			if err != nil {
				return err
			}
			return auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSession, IP: kit.ClientIP(r)}, auditlog.Entry{
				Action: "account.password_reset_requested", TargetType: "account", TargetID: routeutil.IDText(id),
				Details: map[string]any{"mailed": queued}})
		})
		if err != nil {
			routeutil.Internal(w, r, "reset", err)
			return
		}
	}
	sender.Wake()
	if wait := ResetAnswerTime - time.Since(start); wait > 0 {
		time.Sleep(wait)
	}
	kit.OK(w, r, nil)
}

// resetTargets are the accounts a reset request names: the one with the
// username, else every one with the email address.
func (h *handlers) resetTargets(r *http.Request, login string) ([]int64, error) {
	ctx := r.Context()
	if a, found, err := authn.FindAccount(ctx, h.d.Store, login); err != nil {
		return nil, err
	} else if found {
		return []int64{a.ID}, nil
	}
	if !strings.Contains(login, "@") {
		return nil, nil
	}
	rows, err := h.d.Store.Query(ctx, `SELECT id FROM accounts WHERE lower(email) = lower(?) ORDER BY id LIMIT 10`, login)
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
	return ids, rows.Err()
}
