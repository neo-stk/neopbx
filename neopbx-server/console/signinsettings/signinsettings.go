// Package signinsettings guards the settings that decide where a sign-in
// or a password reset goes and what its mails say: single sign-on
// providers, the directory connection, the mail relay (decision P148) and
// the texts of sign-in mails (P148a). A signed-in administrator
// changes them after a step-up. An API token changes them only while the
// server setting "API tokens may change sign-in and mail server settings"
// is on, and every such change by a token is mailed to the owners.
package signinsettings

import (
	"context"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The areas a token may be kept from.
const (
	AreaSingleSignOn = "single_sign_on"
	AreaDirectory    = "directory"
	AreaMail         = "mail_server"
	// AreaMailTexts are the texts of the mails of signing in (P148a).
	AreaMailTexts = "mail_texts"
)

// ByToken reports whether the request is an API token's.
func ByToken(r *http.Request) bool {
	p := authn.From(r)
	return p != nil && p.Token != nil
}

// TokenRefused answers 403 token_sign_in_settings_off and reports true
// for an API token's request while the server does not let tokens change
// these settings.
func TokenRefused(w http.ResponseWriter, r *http.Request, a *authn.Service) bool {
	if !ByToken(r) {
		return false
	}
	set, err := a.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return true
	}
	if set.TokensChangeSignIn {
		return false
	}
	routeutil.Fail(w, r, http.StatusForbidden, "api_errors.token_sign_in_settings_off", "token_sign_in_settings_off")
	return true
}

// Guard keeps API tokens from a route that changes the area unless the
// server lets them, and mails the owners after a token changed it.
func Guard(d *kit.Deps, a *authn.Service, area string) kit.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !ByToken(r) {
				next.ServeHTTP(w, r)
				return
			}
			if TokenRefused(w, r, a) {
				return
			}
			rec := &status{ResponseWriter: w}
			next.ServeHTTP(rec, r)
			if rec.code >= 200 && rec.code < 300 {
				Notify(r.Context(), d, a, r, area)
			}
		})
	}
}

// Notify mails every active owner that an API token changed the area. The
// audit log has the change itself, with the token as its way in.
func Notify(ctx context.Context, d *kit.Deps, a *authn.Service, r *http.Request, area string) {
	p := authn.From(r)
	if p == nil || p.Token == nil || d.Store == nil {
		return
	}
	rows, err := d.Store.Query(ctx, `SELECT id FROM accounts WHERE system_role = ? AND status = 'active' ORDER BY id`, auth.RoleOwner)
	if err != nil {
		logging.Logf("api", "WARN: owners for the settings notice: %v", err)
		return
	}
	var owners []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			owners = append(owners, id)
		}
	}
	rows.Close()
	// Links in mail come from the console address alone, never from the
	// request
	base := ""
	if set, err := a.Settings(ctx); err == nil {
		base = set.PublicURL
	}
	sender := securitymail.New(d)
	for _, id := range owners {
		owner, found, err := authn.GetAccount(ctx, d.Store, id)
		if err != nil || !found {
			continue
		}
		if _, err := sender.Queue(ctx, d.Store, securitymail.Notice{Kind: securitymail.KindSettingsByToken, Account: owner,
			Name: p.Token.Name, By: p.Account.Username, Method: area, BaseURL: base, At: a.Now()}); err != nil {
			logging.Logf("api", "WARN: queue the settings notice: %v", err)
		}
	}
	sender.Wake()
}

// status remembers the answer's status code.
type status struct {
	http.ResponseWriter
	code int
}

func (s *status) WriteHeader(code int) {
	if s.code == 0 {
		s.code = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *status) Write(b []byte) (int, error) {
	if s.code == 0 {
		s.code = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *status) Unwrap() http.ResponseWriter { return s.ResponseWriter }
