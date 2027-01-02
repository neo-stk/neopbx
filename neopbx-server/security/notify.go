package security

import (
	"context"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/auth"
	"github.com/neo-stk/neopbx/neopbx-server/console/brandmail"
	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/console/i18n"
	pbxmail "github.com/neo-stk/neopbx/neopbx-server/console/mail"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// Notice is one automatic block the admins hear about.
type Notice struct {
	Address   string
	Source    string
	Attempts  int
	Username  string
	At        time.Time
	ExpiresAt time.Time
	// seq numbers the notices in the order they were made, so a send
	// drops exactly what it sent.
	seq uint64
}

// SourceKeys are the language keys of the sources' names.
var SourceKeys = map[string]string{
	SourceManual:         "security.source.manual",
	SourceLocal:          "security.source.local",
	SourceSIPPassword:    "security.source.sip_password",
	SourceSIPUnknownUser: "security.source.sip_unknown_user",
	SourceSIPBadRequest:  "security.source.sip_bad_request",
	SourceWebSignIn:      "security.source.web_sign_in",
}

// maxNotices is the most blocks one mail lists; older ones are dropped
// while a scan blocks many addresses between two mails.
const maxNotices = 200

// Notifier tells the admins about blocks.
type Notifier interface {
	Notify(ctx context.Context, set Settings, notices []Notice) error
}

// SendNotices sends the blocks since the last mail when notices are on
// and the last mail is at least Settings.NotifyIntervalSeconds old. A
// failed send keeps them for the next try. With notices off they are
// dropped.
func (s *Service) SendNotices(ctx context.Context) error {
	set := s.Settings()
	s.mu.Lock()
	pending := append([]Notice(nil), s.notices...)
	notifier := s.notifierOf()
	if !set.NotifyMail || notifier == nil {
		s.notices = nil
	}
	s.mu.Unlock()
	if len(pending) == 0 || !set.NotifyMail || notifier == nil || s.o.DB == nil {
		return nil
	}
	now := s.now()
	if last, ok, err := s.o.DB.GetConfig(ctx, keyNotifyLastAt); err != nil {
		return err
	} else if ok {
		if t, ok := httpx.ParseStoredTime(last); ok && now.Sub(t) < time.Duration(set.NotifyIntervalSeconds)*time.Second {
			return nil
		}
	}
	if err := notifier.Notify(ctx, set, pending); err != nil {
		return err
	}
	// Drop what went out. New blocks may have come in during the send and
	// pushed old ones out of the list; those that were not sent stay.
	sent := pending[len(pending)-1].seq
	s.mu.Lock()
	s.notices = slices.DeleteFunc(s.notices, func(n Notice) bool { return n.seq <= sent })
	s.mu.Unlock()
	return s.o.DB.SetConfig(ctx, keyNotifyLastAt, httpx.ISOTime(now))
}

// MailNotifier queues the notice mails in the server's mail queue, in
// the server's default language.
type MailNotifier struct {
	DB   *store.DB
	Mail *pbxmail.Service
	I18n *i18n.Bundle
	// Language is the server's default language.
	Language func() string
	// BaseURL is the console's address for the button; "" leaves it out.
	BaseURL func() string
	// Zone is the server's time zone for the times in the mail.
	Zone func() *time.Location
}

// Recipients are the addresses a notice goes to: the setting's, else
// every active owner and system admin with a mail address.
func (m *MailNotifier) Recipients(ctx context.Context, set Settings) ([]string, error) {
	if len(set.NotifyTo) > 0 {
		return set.NotifyTo, nil
	}
	rows, err := m.DB.Query(ctx, `SELECT email FROM accounts WHERE system_role IN (?, ?) AND status = 'active' AND email <> '' ORDER BY id`,
		auth.RoleOwner, auth.RoleSystemAdmin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		e = strings.TrimSpace(e)
		if a, err := mail.ParseAddress(e); err == nil && a.Address == e {
			out = append(out, e)
		}
	}
	return out, rows.Err()
}

// Notify writes one mail per recipient that lists the blocks.
func (m *MailNotifier) Notify(ctx context.Context, set Settings, notices []Notice) error {
	if m.Mail == nil || len(notices) == 0 {
		return nil
	}
	ready := false
	if _, ok, err := m.Mail.Ready(ctx, m.DB); err != nil {
		return err
	} else {
		ready = ok
	}
	if !ready {
		return nil
	}
	to, err := m.Recipients(ctx, set)
	if err != nil || len(to) == 0 {
		return err
	}
	lang := i18n.Fallback
	if m.Language != nil {
		if l := m.Language(); l != "" && m.I18n.Has(l) {
			lang = l
		}
	}
	msg, err := m.Render(lang, notices)
	if err != nil {
		return err
	}
	err = m.DB.InTx(ctx, func(tx *store.Tx) error {
		for _, addr := range to {
			msg.To = addr
			if err := m.Mail.Enqueue(ctx, tx, msg); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		m.Mail.Wake()
	}
	return err
}

// Render writes the mail about the blocks.
func (m *MailNotifier) Render(lang string, notices []Notice) (pbxmail.Mail, error) {
	t := func(key string, vars i18n.Vars) string { return m.I18n.T(lang, key, vars) }
	zone := time.UTC
	if m.Zone != nil && m.Zone() != nil {
		zone = m.Zone()
	}
	when := func(at time.Time) string { return at.In(zone).Format("2006-01-02 15:04") + " (" + zone.String() + ")" }
	count := strconv.Itoa(len(notices))
	subject := t("server.mail.security_blocked.subject", i18n.Vars{"count": count})
	c := brandmail.Content{Lang: lang, Heading: subject, Preheader: subject,
		Greeting:   t("server.mail.security_blocked.greeting", nil),
		Paragraphs: []string{t("server.mail.security_blocked.lead", i18n.Vars{"count": count})},
		LinkHint:   t("server.mail.link_hint", nil),
		Note:       []string{t("server.mail.security_blocked.note", nil)},
		Footer:     []string{t("server.mail.footer_auto", nil)},
	}
	for _, l := range i18n.Languages {
		if l.Code == lang {
			c.RTL = l.RTL
		}
	}
	for _, n := range notices {
		value := t("server.mail.security_blocked.fact", i18n.Vars{"source": t(SourceKeys[n.Source], nil),
			"attempts": strconv.Itoa(n.Attempts), "time": when(n.At)})
		if !n.ExpiresAt.IsZero() {
			value += " " + t("server.mail.security_blocked.until", i18n.Vars{"time": when(n.ExpiresAt)})
		}
		c.Facts = append(c.Facts, brandmail.Fact{Label: n.Address, Value: value})
	}
	if m.BaseURL != nil {
		if u := m.BaseURL(); u != "" {
			c.Button, c.URL = t("server.mail.security_blocked.action", nil), strings.TrimRight(u, "/")+"/admin/settings/security#attack-protection"
			c.Footer = append([]string{t("server.mail.footer_sent", i18n.Vars{"url": u})}, c.Footer...)
		}
	}
	text, html, err := brandmail.Render(c)
	if err != nil {
		return pbxmail.Mail{}, err
	}
	return pbxmail.Mail{Kind: "security_blocked", Lang: lang, Subject: subject, Text: text, HTML: html}, nil
}
