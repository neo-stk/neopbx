// Package securitymail writes the mails about an account and how it signs
// in, and puts them into the mail queue:
//
//   - welcome: a new account without a password gets its password link;
//   - password_link: an admin sends a new password link;
//   - password_reset: the person asked for one on the sign-in page;
//   - new_sign_in: a sign-in from a browser the account has not used before;
//   - password_changed: the password was changed or set with a link;
//   - second_factor_added and second_factor_removed: the authenticator app
//     or a passkey was turned on or off, or an admin removed them;
//   - second_factor_locked: too many wrong codes after the right password,
//     to the person, the owners and the system admins;
//   - token_created: an API token was made for the account;
//   - email_confirm: the link that makes a new address the account's,
//     sent to that address (console/emailconfirm);
//   - email_changed: the account's address changed, sent to the old one;
//   - identity_linked: the account now signs in through an identity
//     provider, and every earlier way to sign in to it ended;
//   - app_invitation: an admin sends an invitation to set up the phone app
//     and choose a password;
//   - app_invitation_used: the account was set up with an invitation, in
//     the app or in a browser;
//   - test: the test mail of the mail settings.
//
// A mail goes out only when the server can send mail and the account has
// an address (or the notice names its own, To). The notices (new_sign_in to token_created) can each be
// switched off in the mail settings. Every mail is written in the
// account's language, else the server's default language, through the
// language files (keys mail.*), and laid out by brandmail. Each notice
// says what to do when it was not the reader.
package securitymail

import (
	"context"
	"net/mail"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/linktext"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// The kinds of mail.
const (
	KindWelcome         = "welcome"
	KindPasswordLink    = "password_link"
	KindPasswordReset   = "password_reset"
	KindNewSignIn       = "new_sign_in"
	KindPasswordChanged = "password_changed"
	KindFactorAdded     = "second_factor_added"
	KindFactorRemoved   = "second_factor_removed"
	// KindFactorLocked says that the account's authenticator codes are
	// refused until Until, after too many wrong ones. About is set in the
	// one to an admin.
	KindFactorLocked = "second_factor_locked"
	KindTokenCreated = "token_created"
	// KindSettingsByToken tells an owner that an API token changed the
	// settings that decide where a sign-in or a reset goes (decision P148);
	// Method names them: single_sign_on, directory, mail_server,
	// mail_texts or public_host.
	KindSettingsByToken = "settings_by_token"
	// KindSettingsBySession tells the other owners that someone changed a
	// system role in a signed-in session (P151c); Method is the area.
	KindSettingsBySession = "settings_by_session"
	// KindRoleByMapping tells the owners that a directory's or provider's
	// group mapping gave an account its first system role (P151f).
	KindRoleByMapping  = "role_by_mapping"
	KindTest           = "test"
	KindEmailConfirm   = "email_confirm"
	KindEmailChanged   = "email_changed"
	KindIdentityLinked = "identity_linked"
	// KindAppInvitation carries the invitation's link; KindAppInvitationUsed
	// tells the person their account was set up with one.
	KindAppInvitation     = "app_invitation"
	KindAppInvitationUsed = "app_invitation_used"
)

// Where an invitation was used (KindAppInvitationUsed's Method).
const (
	InvitationInApp     = "app"
	InvitationInBrowser = "browser"
)

// switchOf is the mail settings' switch of a notice; the other kinds
// always go out.
var switchOf = map[string]string{
	KindNewSignIn:       pbxmail.NoticeNewSignIn,
	KindPasswordChanged: pbxmail.NoticePasswordChanged,
	KindFactorAdded:     pbxmail.NoticeFactorChanged,
	KindFactorRemoved:   pbxmail.NoticeFactorChanged,
	KindTokenCreated:    pbxmail.NoticeTokenCreated,
}

// The methods of a second factor change.
const (
	MethodTOTP    = "totp"
	MethodPasskey = "passkey"
	// MethodAdmin is an admin who removed every second factor.
	MethodAdmin = "admin"
)

// The ways a password changes.
const (
	PasswordBySelf = "self"
	PasswordByLink = "link"
)

// Notice is what one mail is about.
type Notice struct {
	Kind    string
	Account authn.Account
	// To is the address the mail goes to when it is not the account's:
	// the new address of email_confirm, the old one of email_changed.
	To string
	// Address is the address a mail speaks of: the new one of
	// email_confirm and email_changed.
	Address string
	// BaseURL is the console's address (https://pbx.example.com).
	BaseURL string
	// Link and LinkExpires are the password link of the link kinds.
	Link        string
	LinkExpires time.Time
	// Method is the second factor's (MethodTOTP, MethodPasskey,
	// MethodAdmin), or the way a password changed (PasswordBySelf,
	// PasswordByLink).
	Method string
	// PINsReset says, for identity_linked, that the PINs of the account's
	// extension were reset.
	PINsReset bool
	// Name is the passkey's or the token's name, or the provider's of identity_linked.
	Name string
	// IP and Browser describe a sign-in; At is when it happened.
	IP, Browser string
	At          time.Time
	// Until is when what second_factor_locked tells of ends.
	Until time.Time
	// By is the admin who sent the test mail or the invitation, or who
	// linked the account by hand (identity_linked).
	By string
	// About is the account a change of a system role is about, for the
	// owners' notice: its address and what others changed about how one
	// signs in as it lately (decision P151e).
	About *About
}

// About is an account a notice speaks of: its name, address and sign-in
// source (Source an identity source, Provider the provider's name), and
// what other parties did to how one signs in as it.
type About struct {
	Username, Email  string
	Source, Provider string
	Changes          []Change
}

// Change is one change of how one signs in as an account that someone
// other than its holder made: What is one of lifecycle's Change kinds.
type Change struct {
	// At is the last time, Count how often
	At            time.Time
	By, Via, What string
	Count         int
}

// Sender writes and queues the mails.
type Sender struct {
	Mail *pbxmail.Service
	I18n *i18n.Bundle
	// DefaultLanguage is the language of an account that has none.
	DefaultLanguage func() string
	// Zone is the server's time zone, for an account without its own.
	Zone *time.Location
	// Console is a page of the console on the server at an address
	// (kit.Deps.ConsoleURL); nil for a console at the root.
	Console func(origin, page string) string
}

// Queue writes the mail and puts it into the queue on q (the change's
// transaction). It returns false, and no error, when the mail does not go
// out: no mail settings, no address, or the notice is switched off. Call
// Mail.Wake after the commit.
func (s *Sender) Queue(ctx context.Context, q store.Querier, n Notice) (bool, error) {
	if s == nil || s.Mail == nil {
		return false, nil
	}
	to := n.recipient()
	if a, err := mail.ParseAddress(to); err != nil || a.Address != to {
		return false, nil
	}
	set, ready, err := s.Mail.Ready(ctx, q)
	if err != nil || !ready {
		return false, err
	}
	if sw, ok := switchOf[n.Kind]; ok && !set.NoticeOn(sw) {
		return false, nil
	}
	m, err := s.Render(n)
	if err != nil {
		return false, err
	}
	if err := s.Mail.Enqueue(ctx, q, m); err != nil {
		return false, err
	}
	return true, nil
}

// recipient is the address the notice goes to.
func (n Notice) recipient() string {
	if n.To != "" {
		return strings.TrimSpace(n.To)
	}
	return strings.TrimSpace(n.Account.Email)
}

// Language is the language a mail to the account is written in.
func (s *Sender) Language(a authn.Account) string {
	if a.Language != "" && s.I18n.Has(a.Language) {
		return a.Language
	}
	if s.DefaultLanguage != nil {
		if l := s.DefaultLanguage(); l != "" && s.I18n.Has(l) {
			return l
		}
	}
	return i18n.Fallback
}

// when writes a time for the reader: in the account's time zone, else the
// server's, with the zone's name.
func (s *Sender) when(a authn.Account, t time.Time) string {
	zone := s.Zone
	if a.TimeZone != "" {
		if z, err := time.LoadLocation(a.TimeZone); err == nil {
			zone = z
		}
	}
	if zone == nil {
		zone = time.UTC
	}
	return t.In(zone).Format("2006-01-02 15:04") + " (" + zone.String() + ")"
}

// UnnamedSuffix ends the key of a sentence that says "a token", "a
// passkey" or "an app" in place of a {name} a mail program may link.
const UnnamedSuffix = "_unnamed"

// Render writes the mail of a notice.
func (s *Sender) Render(n Notice) (pbxmail.Mail, error) {
	lang := s.Language(n.Account)
	t := func(key string, vars i18n.Vars) string { return s.I18n.T(lang, key, vars) }
	user := i18n.Vars{"username": n.Account.Username, "name": n.Name}
	// named is the sentence of a key with {name} (a token's, a client's,
	// a passkey's): the one without the name when a mail program may link
	// something in it (decision P151c)
	named := func(key string) string {
		if linktext.InMail(n.Name) {
			return key + UnnamedSuffix
		}
		return key
	}
	c := brandmail.Content{Lang: lang, RTL: rtl(lang),
		Greeting: t("server.mail.greeting", i18n.Vars{"name": n.Account.MailName()}),
		LinkHint: t("server.mail.link_hint", nil),
	}
	if n.BaseURL != "" {
		c.Footer = append(c.Footer, t("server.mail.footer_sent", i18n.Vars{"url": n.BaseURL}))
	}
	c.Footer = append(c.Footer, t("server.mail.footer_auto", nil))
	notYou := t("server.mail.not_you", nil)
	var subject string
	switch n.Kind {
	case KindWelcome, KindPasswordLink, KindPasswordReset:
		subject = t("server.mail."+n.Kind+".subject", nil)
		c.Paragraphs = []string{t("server.mail."+n.Kind+".lead", user)}
		c.Button, c.URL = t("server.mail."+n.Kind+".action", nil), n.Link
		c.Note = []string{t("server.mail.link_expires", i18n.Vars{"time": s.when(n.Account, n.LinkExpires)})}
		if n.Kind == KindPasswordReset {
			c.Note = append(c.Note, t("server.mail.password_reset.ignore", nil))
		}
	case KindAppInvitation:
		subject = t("server.mail.app_invitation.subject", nil)
		c.Paragraphs = []string{t("server.mail.app_invitation.lead", i18n.Vars{"admin": n.By, "username": n.Account.Username}),
			t("server.mail.app_invitation.steps", nil)}
		c.Button, c.URL = t("server.mail.app_invitation.action", nil), n.Link
		c.Note = []string{t("server.mail.link_expires", i18n.Vars{"time": s.when(n.Account, n.LinkExpires)}),
			t("server.mail.app_invitation.once", nil)}
	case KindAppInvitationUsed:
		subject = t("server.mail.app_invitation_used.subject", nil)
		lead := "server.mail.app_invitation_used.lead_browser"
		if n.Method == InvitationInApp {
			lead = named("server.mail.app_invitation_used.lead_app")
		}
		c.Paragraphs = []string{t(lead, user)}
		c.Facts = []brandmail.Fact{{Label: t("server.mail.fact_time", nil), Value: s.when(n.Account, n.At)}}
		if n.IP != "" {
			c.Facts = append(c.Facts, brandmail.Fact{Label: t("server.mail.fact_address", nil), Value: n.IP})
		}
		c.Note = []string{t("server.mail.app_invitation_used.not_you", nil)}
	case KindNewSignIn:
		subject = t("server.mail.new_sign_in.subject", nil)
		c.Paragraphs = []string{t("server.mail.new_sign_in.lead", user)}
		c.Facts = []brandmail.Fact{{Label: t("server.mail.fact_time", nil), Value: s.when(n.Account, n.At)}}
		if n.Browser != "" {
			c.Facts = append(c.Facts, brandmail.Fact{Label: t("server.mail.fact_browser", nil), Value: n.Browser})
		}
		if n.IP != "" {
			c.Facts = append(c.Facts, brandmail.Fact{Label: t("server.mail.fact_address", nil), Value: n.IP})
		}
		c.Note = []string{notYou}
	case KindPasswordChanged:
		subject = t("server.mail.password_changed.subject", nil)
		lead := "server.mail.password_changed.lead_self"
		if n.Method == PasswordByLink {
			lead = "server.mail.password_changed.lead_link"
		}
		c.Paragraphs = []string{t(lead, user)}
		c.Facts = []brandmail.Fact{{Label: t("server.mail.fact_time", nil), Value: s.when(n.Account, n.At)}}
		c.Note = []string{notYou}
	case KindFactorAdded, KindFactorRemoved:
		subject = t("server.mail."+n.Kind+".subject", nil)
		lead := "server.mail." + n.Kind + ".lead_" + n.Method
		if n.Method == MethodPasskey {
			lead = named(lead)
		}
		c.Paragraphs = []string{t(lead, user)}
		c.Facts = []brandmail.Fact{{Label: t("server.mail.fact_time", nil), Value: s.when(n.Account, n.At)}}
		c.Note = []string{notYou}
	case KindFactorLocked:
		of := i18n.Vars{"username": n.Account.Username, "time": s.when(n.Account, n.Until)}
		if n.About != nil {
			of["username"] = n.About.Username
		} else {
			c.Note = []string{notYou}
		}
		subject = t("server.mail.second_factor_locked.subject", of)
		c.Paragraphs = []string{t("server.mail.second_factor_locked.lead", of), t("server.mail.second_factor_locked.until", of)}
		c.Facts = []brandmail.Fact{{Label: t("server.mail.fact_time", nil), Value: s.when(n.Account, n.At)}}
		if n.IP != "" {
			c.Facts = append(c.Facts, brandmail.Fact{Label: t("server.mail.fact_address", nil), Value: n.IP})
		}
	case KindTokenCreated:
		subject = t("server.mail.token_created.subject", nil)
		c.Paragraphs = []string{t(named("server.mail.token_created.lead"), user)}
		c.Facts = []brandmail.Fact{{Label: t("server.mail.fact_time", nil), Value: s.when(n.Account, n.At)}}
		c.Note = []string{t("server.mail.token_created.not_you", nil)}
	case KindSettingsByToken:
		subject = t("server.mail.settings_by_token.subject", nil)
		if n.Method == "roles" {
			subject = t("server.mail.settings_by_token.subject_roles", nil)
		}
		c.Paragraphs = []string{t(named("server.mail.settings_by_token.lead"), i18n.Vars{"name": n.Name, "username": n.By,
			"setting": t("server.mail.settings_by_token.setting_"+n.Method, nil)})}
		c.Facts = []brandmail.Fact{{Label: t("server.mail.fact_time", nil), Value: s.when(n.Account, n.At)}}
		c.Facts = append(c.Facts, s.aboutFacts(n, t)...)
		c.Note = []string{t("server.mail.settings_by_token.not_you", nil)}
	case KindRoleByMapping:
		subject = t("server.mail.role_by_mapping.subject", nil)
		cause := n.Name
		if cause == "" {
			cause = t("server.mail.fact_directory", nil)
		}
		c.Paragraphs = []string{t("server.mail.role_by_mapping.lead", i18n.Vars{"cause": cause})}
		c.Facts = []brandmail.Fact{{Label: t("server.mail.fact_time", nil), Value: s.when(n.Account, n.At)}}
		c.Facts = append(c.Facts, s.aboutFacts(n, t)...)
		c.Note = []string{t("server.mail.role_by_mapping.not_you", nil)}
	case KindSettingsBySession:
		subject = t("server.mail.settings_by_session.subject", nil)
		c.Paragraphs = []string{t("server.mail.settings_by_session.lead", i18n.Vars{"username": n.By,
			"setting": t("server.mail.settings_by_token.setting_"+n.Method, nil)})}
		c.Facts = []brandmail.Fact{{Label: t("server.mail.fact_time", nil), Value: s.when(n.Account, n.At)}}
		c.Facts = append(c.Facts, s.aboutFacts(n, t)...)
		c.Note = []string{t("server.mail.settings_by_session.not_you", nil)}
	case KindEmailConfirm:
		subject = t("server.mail.email_confirm.subject", nil)
		c.Paragraphs = []string{t("server.mail.email_confirm.lead", i18n.Vars{"username": n.Account.Username, "email": n.Address}),
			t("server.mail.email_confirm.single_sign_on", nil)}
		c.Button, c.URL = t("server.mail.email_confirm.action", nil), n.Link
		c.Note = []string{t("server.mail.link_expires", i18n.Vars{"time": s.when(n.Account, n.LinkExpires)}),
			t("server.mail.email_confirm.ignore", nil)}
	case KindEmailChanged:
		subject = t("server.mail.email_changed.subject", nil)
		c.Paragraphs = []string{t("server.mail.email_changed.lead", i18n.Vars{"username": n.Account.Username, "email": n.Address})}
		c.Facts = []brandmail.Fact{{Label: t("server.mail.fact_time", nil), Value: s.when(n.Account, n.At)}}
		c.Note = []string{notYou}
	case KindIdentityLinked:
		// An admin links by hand (By), also to the directory (no Name)
		if n.Name == "" {
			n.Name = t("server.mail.fact_directory", nil)
		}
		provider := i18n.Vars{"username": n.Account.Username, "provider": n.Name}
		subject = t("server.mail.identity_linked.subject", provider)
		lead, unexpected := "server.mail.identity_linked.lead", "server.mail.identity_linked.not_you"
		if n.By != "" {
			lead, unexpected = "server.mail.identity_linked.lead_by_admin", "server.mail.identity_linked.not_you_by_admin"
		}
		c.Paragraphs = []string{t(lead, provider), t("server.mail.identity_linked.ended", nil)}
		if n.PINsReset {
			c.Paragraphs = append(c.Paragraphs, t("server.mail.identity_linked.pins_reset", nil))
		}
		c.Facts = []brandmail.Fact{{Label: t("server.mail.fact_time", nil), Value: s.when(n.Account, n.At)}}
		c.Note = []string{t(unexpected, provider)}
	case KindTest:
		subject = t("server.mail.test.subject", nil)
		c.Paragraphs = []string{t("server.mail.test.lead", i18n.Vars{"username": n.By})}
	}
	if c.URL == "" && n.BaseURL != "" && n.Kind != KindTest {
		c.Button, c.URL = t("server.mail.open_console", nil), n.BaseURL
		if s.Console != nil {
			c.URL = s.Console(n.BaseURL, "")
		}
	}
	c.Heading, c.Preheader = subject, firstOf(c.Paragraphs)
	text, html, err := brandmail.Render(c)
	if err != nil {
		return pbxmail.Mail{}, err
	}
	return pbxmail.Mail{Kind: n.Kind, AccountID: n.Account.ID, To: n.recipient(), Lang: lang,
		Subject: subject, Text: text, HTML: html}, nil
}

func firstOf(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

func rtl(code string) bool {
	for _, l := range i18n.Languages {
		if l.Code == code {
			return l.RTL
		}
	}
	return false
}

// New is the sender of a console.
func New(d *kit.Deps) *Sender {
	return &Sender{Mail: d.Mail, I18n: d.I18n, Zone: serverzone.Location(), Console: d.ConsoleURL,
		DefaultLanguage: func() string { return d.Config.DefaultLanguage }}
}

// Wake makes the queue send what the last commit added.
func (s *Sender) Wake() {
	if s != nil && s.Mail != nil {
		s.Mail.Wake()
	}
}

// aboutFacts are the account a change of a system role is about: its name,
// its address and what others changed about how one signs in as it.
func (s *Sender) aboutFacts(n Notice, t func(string, i18n.Vars) string) []brandmail.Fact {
	if n.About == nil {
		return nil
	}
	email := n.About.Email
	if email == "" {
		email = t("server.mail.fact_no_address", nil)
	}
	out := []brandmail.Fact{{Label: t("server.mail.fact_account", nil), Value: n.About.Username},
		{Label: t("server.mail.fact_address", nil), Value: email}}
	switch n.About.Source {
	case "oidc":
		out = append(out, brandmail.Fact{Label: t("server.mail.fact_signs_in_with", nil), Value: n.About.Provider})
	case "ldap":
		out = append(out, brandmail.Fact{Label: t("server.mail.fact_signs_in_with", nil), Value: t("server.mail.fact_directory", nil)})
	}
	for _, c := range n.About.Changes {
		value := t("users.sign_in_change_"+c.What, i18n.Vars{"who": changeBy(c, t)})
		if c.Count > 1 {
			value += " " + t("users.sign_in_change_count", i18n.Vars{"count": c.Count})
		}
		out = append(out, brandmail.Fact{Label: s.when(n.Account, c.At), Value: value})
	}
	return out
}

func changeBy(c Change, t func(string, i18n.Vars) string) string {
	if c.Via == "token" {
		return t("users.sign_in_change_by_token", i18n.Vars{"username": c.By})
	}
	return c.By
}
