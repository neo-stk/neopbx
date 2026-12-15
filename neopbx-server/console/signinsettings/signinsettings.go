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
	"errors"
	"fmt"
	"net/http"
	"net/mail"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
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
	// AreaPublicHost is the certificate's host name, which the console
	// address and so every link in a sign-in mail follow when the console
	// has no address of its own (P151).
	AreaPublicHost = "public_host"
	// AreaAppSignIn are the phone and desktop apps' sign-in settings:
	// return addresses, team ID, bundle ID, package name, fingerprints.
	AreaAppSignIn = "app_sign_in"
	// AreaStandbyTarget is the backup target of a standby server with
	// automatic take-over, which it restores from (P151a).
	AreaStandbyTarget = "standby_target"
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
	notices, err := notices(ctx, d, a, r, area)
	if err != nil {
		logging.Logf("api", "WARN: owners for the settings notice: %v", err)
		return
	}
	sender := securitymail.New(d)
	for _, n := range notices {
		if _, err := sender.Queue(ctx, d.Store, n); err != nil {
			logging.Logf("api", "WARN: queue the settings notice: %v", err)
		}
	}
	sender.Wake()
}

// ErrNoticeNotSent is NotifyNow's answer when the owners could not be told.
var ErrNoticeNotSent = errors.New("the owners' notice was not sent")

// NotifyNow mails every active owner with an address that an API token
// is changing the area, at once and through the mail settings given,
// before the change takes effect. A relay change by a token must reach
// the owners through the relay as it was (P151), so it fails with
// ErrNoticeNotSent when mail is off there, no owner has an address, or
// the mail server refuses one of the mails.
func NotifyNow(ctx context.Context, d *kit.Deps, a *authn.Service, r *http.Request, area string, through pbxmail.Settings) error {
	if !through.Configured() {
		return fmt.Errorf("%w: mail is off", ErrNoticeNotSent)
	}
	notices, err := notices(ctx, d, a, r, area)
	if err != nil {
		return err
	}
	sender := securitymail.New(d)
	sent := 0
	for _, n := range notices {
		if to, err := mail.ParseAddress(n.Account.Email); err != nil || to.Address != n.Account.Email {
			continue
		}
		m, err := sender.Render(n)
		if err != nil {
			return err
		}
		if err := d.Mail.SendNow(ctx, through, m); err != nil {
			return fmt.Errorf("%w: %v", ErrNoticeNotSent, err)
		}
		sent++
	}
	if sent == 0 {
		return fmt.Errorf("%w: no owner has an email address", ErrNoticeNotSent)
	}
	return nil
}

// notices are the settings notices for every active owner, for a token's
// request.
func notices(ctx context.Context, d *kit.Deps, a *authn.Service, r *http.Request, area string) ([]securitymail.Notice, error) {
	p := authn.From(r)
	if p == nil || p.Token == nil || d.Store == nil {
		return nil, nil
	}
	rows, err := d.Store.Query(ctx, `SELECT id FROM accounts WHERE system_role = ? AND status = 'active' ORDER BY id`, auth.RoleOwner)
	if err != nil {
		return nil, err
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
	var out []securitymail.Notice
	for _, id := range owners {
		owner, found, err := authn.GetAccount(ctx, d.Store, id)
		if err != nil || !found {
			continue
		}
		out = append(out, securitymail.Notice{Kind: securitymail.KindSettingsByToken, Account: owner,
			Name: p.Token.Name, By: p.Account.Username, Method: area, BaseURL: base, At: a.Now()})
	}
	return out, nil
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
