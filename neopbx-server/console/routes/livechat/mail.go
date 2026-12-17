package livechat

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// Mailer sends the widget's mails through the server's mail queue: the
// transcript a visitor asks for, and the offline message to the address a
// widget names. Every text is a key of the language files
// (server.mail.live_chat.*); what visitors wrote goes in as text, and
// the mail layout escapes it in the HTML part.
type Mailer struct{ d *kit.Deps }

// NewMailer returns the mailer.
func NewMailer(d *kit.Deps) *Mailer { return &Mailer{d: d} }

func (m *Mailer) t(lang string) func(key string, vars i18n.Vars) string {
	return func(key string, vars i18n.Vars) string { return m.d.I18n.T(lang, key, vars) }
}

func (m *Mailer) zone() *time.Location {
	if m.d.Config != nil && m.d.Config.TimeZone != nil {
		return m.d.Config.TimeZone
	}
	return time.UTC
}

func (m *Mailer) send(ctx context.Context, kind, to, lang, subject string, c brandmail.Content) error {
	if m.d.Mail == nil {
		return fmt.Errorf("no mail service")
	}
	c.Lang, c.RTL = lang, lang == "ar"
	c.Heading, c.Preheader = subject, subject
	text, html, err := brandmail.Render(c)
	if err != nil {
		return err
	}
	if err := m.d.Mail.Enqueue(ctx, m.d.Store, pbxmail.Mail{Kind: kind, To: to, Lang: lang, Subject: subject, Text: text, HTML: html}); err != nil {
		return err
	}
	m.d.Mail.Wake()
	return nil
}

// Transcript mails the conversation as the visitor saw it.
func (m *Mailer) Transcript(ctx context.Context, to, lang string, w widget.Widget, s widget.Session, msgs []widget.Message) error {
	t := m.t(lang)
	subject := t("server.mail.live_chat.transcript_subject", i18n.Vars{"name": w.Name})
	c := brandmail.Content{
		Paragraphs: []string{t("server.mail.live_chat.transcript_lead", i18n.Vars{"name": w.Name})},
		Footer:     []string{t("server.mail.live_chat.transcript_footer", nil)},
	}
	zone := m.zone()
	for _, msg := range msgs {
		if msg.Direction == widget.DirectionSystem {
			continue
		}
		who := msg.Author
		if msg.Direction == widget.DirectionIn {
			who = t("server.mail.live_chat.you", nil)
		}
		if who == "" {
			who = w.Name
		}
		label := who + ", " + msg.CreatedAt.Time.In(zone).Format("15:04")
		if msg.Text != "" {
			c.Facts = append(c.Facts, brandmail.Fact{Label: label, Value: msg.Text})
		}
		// The files of a visitor's message, by name: the mail carries
		// none of them.
		if len(msg.Files) > 0 {
			names := make([]string, len(msg.Files))
			for i, f := range msg.Files {
				names[i] = f.Name
			}
			c.Facts = append(c.Facts, brandmail.Fact{Label: label, Value: strings.Join(names, ", ")})
		}
	}
	return m.send(ctx, "live_chat_transcript", to, lang, subject, c)
}

// OfflineMessage mails a message of the offline form to the widget's
// address, in the server's language.
func (m *Mailer) OfflineMessage(ctx context.Context, w widget.Widget, s widget.Session, text string) error {
	lang := m.d.DefaultLanguage()
	t := m.t(lang)
	subject := t("server.mail.live_chat.offline_subject", i18n.Vars{"name": w.Name})
	facts := []brandmail.Fact{
		{Label: t("server.mail.live_chat.fact_name", nil), Value: s.Name},
		{Label: t("server.mail.live_chat.fact_email", nil), Value: s.Email},
	}
	if s.Phone != "" {
		facts = append(facts, brandmail.Fact{Label: t("server.mail.live_chat.fact_phone", nil), Value: s.Phone})
	}
	if s.PageURL != "" {
		facts = append(facts, brandmail.Fact{Label: t("server.mail.live_chat.fact_page", nil), Value: s.PageURL})
	}
	c := brandmail.Content{
		Paragraphs: append([]string{t("server.mail.live_chat.offline_lead", i18n.Vars{"name": w.Name})}, strings.Split(text, "\n")...),
		Facts:      facts,
		Footer:     []string{t("server.mail.footer_auto", nil)},
	}
	return m.send(ctx, "live_chat_offline", w.OfflineMailTo, lang, subject, c)
}
