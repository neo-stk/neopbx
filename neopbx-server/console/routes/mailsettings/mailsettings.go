// Package mailsettings holds the routes of the mail settings: the SMTP
// connection and sender, the notices that can be switched off, a test
// mail, and the outbox of the mail queue. All of them need server.config;
// a save also needs a step-up, because the settings hold a password.
package mailsettings

import (
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"net/http"
	"net/mail"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Mail == nil {
		return
	}
	h := &handlers{d: d, a: a}
	d.Router.Get("/api/settings/mail", h.get, d.RequirePermission("server.config"))
	d.Router.Put("/api/settings/mail", h.save, d.RequirePermission("server.config"), a.StepUpForSessions)
	d.Router.Post("/api/settings/mail/test", h.test, d.RequirePermission("server.config"), d.Limits.PasswordChange.Middleware)
	d.Router.Get("/api/settings/mail/outbox", h.outbox, d.RequirePermission("server.config"))
}

// view is the mail settings as the API answers them. The password never
// leaves the server; password_set says whether one is stored.
type view struct {
	Configured  bool            `json:"configured"`
	Host        string          `json:"host"`
	Port        int             `json:"port"`
	Security    string          `json:"security"`
	Username    string          `json:"username"`
	PasswordSet bool            `json:"password_set"`
	FromAddress string          `json:"from_address"`
	FromName    string          `json:"from_name"`
	Notices     map[string]bool `json:"notices"`
	// Sink says the server writes mails into a test folder
	// (NEOPBX_MAIL_SINK_DIR) instead of sending them.
	Sink bool `json:"sink"`
}

func (h *handlers) view(set pbxmail.Settings) view {
	notices := map[string]bool{}
	for _, n := range pbxmail.Notices {
		notices[n] = set.NoticeOn(n)
	}
	port := set.Port
	if port == 0 {
		port = pbxmail.DefaultPort(set.Security)
	}
	security := set.Security
	if security == "" {
		security = pbxmail.SecurityStartTLS
	}
	return view{Configured: set.Configured(), Host: set.Host, Port: port, Security: security, Username: set.Username,
		PasswordSet: set.Password != "", FromAddress: set.FromAddress, FromName: set.FromName, Notices: notices, Sink: h.d.Mail.SinkMode()}
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	set, err := h.d.Mail.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "mail settings", err)
		return
	}
	kit.OK(w, r, h.view(set))
}

// checkError answers a refusal of pbxmail.Check; false for other errors.
func checkError(w http.ResponseWriter, r *http.Request, err error) bool {
	m := map[error][2]string{
		pbxmail.ErrHost:         {"api_errors.mail_host_invalid", "mail_host_invalid"},
		pbxmail.ErrPort:         {"api_errors.mail_port_invalid", "mail_port_invalid"},
		pbxmail.ErrSecurity:     {"api_errors.mail_security_invalid", "mail_security_invalid"},
		pbxmail.ErrPlainPW:      {"api_errors.mail_login_needs_tls", "mail_login_needs_tls"},
		pbxmail.ErrFrom:         {"api_errors.mail_from_invalid", "mail_from_invalid"},
		pbxmail.ErrFromName:     {"api_errors.mail_from_name_invalid", "mail_from_name_invalid"},
		pbxmail.ErrFromNameLink: {"api_errors.name_has_link", "name_has_link"},
		pbxmail.ErrUsername:     {"api_errors.mail_username_invalid", "mail_username_invalid"},
		pbxmail.ErrNotice:       {"api_errors.mail_notice_invalid", "mail_notice_invalid"},
	}
	for e, v := range m {
		if errors.Is(err, e) {
			routeutil.Fail(w, r, http.StatusBadRequest, v[0], v[1])
			return true
		}
	}
	return false
}

// save replaces the settings. A password that is left out keeps the
// stored one; "" removes it. An empty host turns mail off. A save that
// keeps the stored password while it changes the host, the port or the
// user name is refused: the password goes only to the server it was typed
// for, so whoever changes the server has to know it.
func (h *handlers) save(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Host        *string         `json:"host"`
		Port        int             `json:"port"`
		Security    string          `json:"security"`
		Username    string          `json:"username"`
		Password    *string         `json:"password"`
		FromAddress string          `json:"from_address"`
		FromName    string          `json:"from_name"`
		Notices     map[string]bool `json:"notices"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	old, err := h.d.Mail.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "mail settings", err)
		return
	}
	set := pbxmail.Settings{Port: in.Port, Security: in.Security, Username: in.Username, Password: old.Password,
		FromAddress: in.FromAddress, FromName: in.FromName, Off: []string{}, RelaySaved: old.RelaySaved}
	if in.Host != nil {
		set.Host = *in.Host
	} else {
		// Without a host the relay stays as stored and only the sender and
		// the notices change
		set.Host, set.Port, set.Security, set.Username = old.Host, old.Port, old.Security, old.Username
	}
	if in.Password != nil {
		set.Password = *in.Password
	}
	for name, on := range in.Notices {
		if !on {
			set.Off = append(set.Off, name)
		}
	}
	set, err = pbxmail.Check(set)
	if err != nil {
		if checkError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "check", err)
		return
	}
	// Whoever controls the relay receives every password reset link, the
	// owner's too, and a token carries no second factor: a token changes
	// the relay only while the server lets tokens change sign-in and mail
	// server settings (P142, P148)
	relayByToken := signinsettings.ByToken(r) && relayChanged(old, set, in.Password != nil)
	if relayByToken && signinsettings.TokenRefused(w, r, h.a) {
		return
	}
	if in.Password == nil && set.Password != "" && !sameServer(old, set) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.mail_password_required", "mail_password_required")
		return
	}
	// The owners hear of a token's relay change through the relay as it
	// is, before the change takes effect, or the change does not happen
	// (P151): a notice sent after it would go through the new relay.
	// A server on which no relay was ever saved has none to tell the
	// owners through: a token sets the first one, and the notice goes out
	// through it (P151a, P151b). A server whose mail was switched off is
	// not such a server
	first := relayByToken && !old.RelaySaved
	if relayByToken && !first {
		if err := signinsettings.NotifyNow(ctx, h.d, h.a, r, signinsettings.AreaMail, old); err != nil {
			if !errors.Is(err, signinsettings.ErrNoticeNotSent) {
				routeutil.Internal(w, r, "notice", err)
				return
			}
			kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.relay_notice_not_sent", kit.Vars{"reason": oneLine(err.Error())}), "relay_notice_not_sent")
			return
		}
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := h.d.Mail.Save(ctx, tx, set); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.mail_changed", TargetType: "settings", TargetID: "mail",
			Details: map[string]any{"host": set.Host, "port": set.Port, "security": set.Security, "from_address": set.FromAddress,
				"login": set.Username != "", "password_changed": in.Password != nil, "notices_off": set.Off}})
	})
	if err != nil {
		routeutil.Internal(w, r, "save", err)
		return
	}
	if first {
		signinsettings.Notify(ctx, h.d, h.a, r, signinsettings.AreaMail)
	}
	h.d.Mail.Wake()
	kit.OK(w, r, h.view(set))
}

// relayChanged reports whether a save changes where mail goes or how the
// server signs in there: the host, port, connection type, user name or
// password.
func relayChanged(old, set pbxmail.Settings, password bool) bool {
	return password || set.Host != old.Host || set.Port != old.Port || set.Security != old.Security || set.Username != old.Username
}

// sameServer reports whether the stored settings name the same host,
// port and user name as a save.
func sameServer(old, set pbxmail.Settings) bool {
	port := old.Port
	if port == 0 {
		port = pbxmail.DefaultPort(old.Security)
	}
	return old.Host == set.Host && port == set.Port && old.Username == set.Username
}

// test sends the test mail at once, outside the queue, to the address in
// the body or the admin's own, and answers the mail server's refusal.
func (h *handlers) test(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To string `json:"to"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	p := authn.From(r)
	to := strings.TrimSpace(in.To)
	if to == "" {
		to = strings.TrimSpace(p.Account.Email)
	}
	if a, err := mail.ParseAddress(to); err != nil || a.Address != to {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.mail_to_invalid", "mail_to_invalid")
		return
	}
	set, err := h.d.Mail.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "mail settings", err)
		return
	}
	if !set.Configured() {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.mail_not_configured", "mail_not_configured")
		return
	}
	sender := securitymail.New(h.d)
	acct := p.Account
	acct.Email = to
	set2, err := h.a.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	m, err := sender.Render(securitymail.Notice{Kind: securitymail.KindTest, Account: acct, By: p.Account.Username,
		BaseURL: set2.PublicURL})
	if err != nil {
		routeutil.Internal(w, r, "render", err)
		return
	}
	sendErr := h.d.Mail.SendNow(ctx, set, m)
	_ = auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "settings.mail_test_sent", TargetType: "settings", TargetID: "mail",
		Details: map[string]any{"to": to, "ok": sendErr == nil}})
	if sendErr != nil {
		kit.FailCode(w, r, http.StatusBadGateway, kit.T(r, "api_errors.mail_test_failed", kit.Vars{"reason": oneLine(sendErr.Error())}), "mail_test_failed")
		return
	}
	kit.OK(w, r, struct {
		To string `json:"to"`
	}{to})
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > 300 {
		s = string([]rune(s)[:300])
	}
	return s
}

func (h *handlers) outbox(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	list, total, err := h.d.Mail.Outbox(r.Context(), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "outbox", err)
		return
	}
	kit.OK(w, r, kit.Page[pbxmail.OutboxEntry]{Items: list, Total: total, Limit: limit, Offset: offset})
}
