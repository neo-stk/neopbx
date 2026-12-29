package voicemail

import (
	"context"
	"errors"
	"fmt"
	stdmail "net/mail"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// Mailer queues the mails about new messages.
type Mailer interface {
	// Queue writes the mails about a new message into the mail queue on q
	// and reports whether at least one went in.
	Queue(ctx context.Context, q store.Querier, b Box, m Message, wav []byte, set Settings) (bool, error)
	// Wake makes the mail queue send what was queued.
	Wake()
}

// SetMailer sets what sends the mails about new messages.
func (s *Service) SetMailer(m Mailer) {
	s.mu.Lock()
	s.mailer = m
	s.mu.Unlock()
}

func (s *Service) queueMail(ctx context.Context, q store.Querier, b Box, m Message, wav []byte, set Settings) (bool, error) {
	s.mu.Lock()
	mailer := s.mailer
	s.mu.Unlock()
	if mailer == nil || b.Delivery == DeliveryNone || b.Delivery == "" {
		return false, nil
	}
	return mailer.Queue(ctx, q, b, m, wav, set)
}

// MailSender writes the mails about new messages in each recipient's
// language, laid out by brandmail, and queues them.
type MailSender struct {
	Mail *pbxmail.Service
	I18n *i18n.Bundle
	// DefaultLanguage is the language of a recipient without one.
	DefaultLanguage func() string
	// BaseURL is the console's address, "" when none is set: the mail
	// then has no link.
	BaseURL func(ctx context.Context) string
}

// recipient is one address a mail goes to.
type recipient struct {
	accountID int64
	address   string
	name      string
	language  string
	zone      string
}

// recipients lists where the mails of a box go: its own address, else the
// address of its extension's account, else (a shared box) the accounts of
// its members.
func recipients(ctx context.Context, q store.Querier, b Box) ([]recipient, error) {
	if b.MailAddress != "" {
		return []recipient{{address: b.MailAddress}}, nil
	}
	var rows interface {
		Next() bool
		Scan(...any) error
		Close() error
		Err() error
	}
	var err error
	if b.Kind == BoxExtension {
		rows, err = q.Query(ctx, `SELECT a.id, a.email, a.first_name, a.language, a.time_zone FROM accounts a
			WHERE a.id = ? AND a.status = 'active'`, b.AccountID)
	} else {
		rows, err = q.Query(ctx, `SELECT a.id, a.email, a.first_name, a.language, a.time_zone FROM accounts a
			JOIN extensions e ON e.account_id = a.id JOIN voicemail_box_members m ON m.extension_id = e.id
			WHERE m.box_id = ? AND a.status = 'active' AND `+access.ExtensionInCompanySQL("e.id", "?")+` ORDER BY a.id`, b.ID, b.DepartmentID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []recipient
	for rows.Next() {
		var r recipient
		if err := rows.Scan(&r.accountID, &r.address, &r.name, &r.language, &r.zone); err != nil {
			return nil, err
		}
		if a, err := stdmail.ParseAddress(r.address); err == nil && a.Address == r.address {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// attaches reports whether the mails about a message of the box take its
// recording along: nil is one that could not be read.
func attaches(b Box, wav []byte, set Settings) bool {
	return (b.Delivery == DeliveryAttach || b.Delivery == DeliveryAttachDelete) && wav != nil && int64(len(wav)) <= set.AttachMaxBytes
}

// goesWithMail reports whether a mailed message leaves its box. One whose
// recording the mails do not take along stays: nothing else has it.
func goesWithMail(b Box, wav []byte, set Settings) bool {
	return b.Delivery == DeliveryAttachDelete && attaches(b, wav, set)
}

// Queue implements Mailer.
func (ms *MailSender) Queue(ctx context.Context, q store.Querier, b Box, m Message, wav []byte, set Settings) (bool, error) {
	if ms == nil || ms.Mail == nil || ms.I18n == nil {
		return false, nil
	}
	if _, ready, err := ms.Mail.Ready(ctx, q); err != nil || !ready {
		return false, err
	}
	list, err := recipients(ctx, q, b)
	if err != nil || len(list) == 0 {
		return false, err
	}
	base := ""
	if ms.BaseURL != nil {
		base = strings.TrimSuffix(ms.BaseURL(ctx), "/")
	}
	attach := attaches(b, wav, set)
	queued := false
	for _, r := range list {
		mail, err := ms.render(r, b, m, wav, base, attach, b.Delivery != DeliveryNotify && wav != nil && !attach)
		if err != nil {
			return queued, err
		}
		if err := ms.Mail.Enqueue(ctx, q, mail); err != nil {
			return queued, err
		}
		queued = true
	}
	return queued, nil
}

// Wake implements Mailer.
func (ms *MailSender) Wake() {
	if ms != nil && ms.Mail != nil {
		ms.Mail.Wake()
	}
}

func (ms *MailSender) language(r recipient) string {
	if r.language != "" && ms.I18n.Has(r.language) {
		return r.language
	}
	if ms.DefaultLanguage != nil {
		if l := ms.DefaultLanguage(); l != "" && ms.I18n.Has(l) {
			return l
		}
	}
	return i18n.Fallback
}

// render writes the mail about message m to one recipient. tooLarge says
// the box attaches recordings but this one is too large.
func (ms *MailSender) render(r recipient, b Box, m Message, wav []byte, base string, attach, tooLarge bool) (pbxmail.Mail, error) {
	lang := ms.language(r)
	t := func(key string, vars i18n.Vars) string { return ms.I18n.T(lang, key, vars) }
	caller := m.CallerNumber
	if m.CallerName != "" && caller != "" {
		caller = m.CallerName + " (" + caller + ")"
	} else if m.CallerName != "" {
		caller = m.CallerName
	}
	if caller == "" {
		caller = t("server.mail.voicemail.unknown_caller", nil)
	}
	box := b.Name
	if b.Number != "" {
		box = strings.TrimSpace(b.Number + " " + b.Name)
	}
	zone := serverzone.Location()
	if r.zone != "" {
		if z, err := time.LoadLocation(r.zone); err == nil {
			zone = z
		}
	}
	length := formatLength(time.Duration(m.DurationMS) * time.Millisecond)
	vars := i18n.Vars{"caller": caller, "box": box, "length": length}
	subject := t("server.mail.voicemail.subject", vars)
	c := brandmail.Content{Lang: lang, RTL: rtlLanguage(lang), Heading: subject,
		Paragraphs: []string{t("server.mail.voicemail.lead", vars)},
		Facts: []brandmail.Fact{
			{Label: t("server.mail.voicemail.fact_from", nil), Value: caller},
			{Label: t("server.mail.voicemail.fact_received", nil), Value: m.ReceivedAt.In(zone).Format("2006-01-02 15:04") + " (" + zone.String() + ")"},
			{Label: t("server.mail.voicemail.fact_length", nil), Value: length},
			{Label: t("server.mail.voicemail.fact_box", nil), Value: box},
		},
		LinkHint: t("server.mail.link_hint", nil),
		Footer:   []string{t("server.mail.footer_auto", nil)},
	}
	if base != "" {
		c.Footer = append([]string{t("server.mail.footer_sent", i18n.Vars{"url": base})}, c.Footer...)
	}
	if r.name != "" {
		c.Greeting = t("server.mail.greeting", i18n.Vars{"name": r.name})
	}
	// The transcript, when the speech part made one before the mail.
	if text := strings.TrimSpace(m.Transcript); text != "" {
		c.Paragraphs = append(c.Paragraphs, t("server.mail.voicemail.transcript_lead", nil), text)
	}
	switch {
	case attach:
		c.Note = []string{t("server.mail.voicemail.attached", nil)}
	case tooLarge:
		c.Note = []string{t("server.mail.voicemail.too_large", nil)}
	}
	if base != "" && !(attach && b.Delivery == DeliveryAttachDelete) {
		c.Button, c.URL = t("server.mail.voicemail.action", nil), fmt.Sprintf("%s/phone/voicemail/manage?message=%d", base, m.ID)
	}
	c.Preheader = c.Paragraphs[0]
	text, html, err := brandmail.Render(c)
	if err != nil {
		return pbxmail.Mail{}, err
	}
	out := pbxmail.Mail{Kind: "voicemail", AccountID: r.accountID, To: r.address, Lang: lang, Subject: subject, Text: text, HTML: html}
	if attach {
		a := pbxmail.Attachment{Name: fmt.Sprintf("voicemail-%d.wav", m.ID), ContentType: "audio/wav"}
		if b.Delivery == DeliveryAttachDelete {
			// The message is deleted once its mails are queued, so they
			// carry the recording.
			a.Data = wav
		} else {
			// A reference, read when each mail goes out (MailAttachment):
			// a message of a shared box mailed to every member is kept
			// once, not once per mail (#2552).
			a.Ref = MailSource + ":" + strconv.FormatInt(m.ID, 10)
		}
		out.Attachments = []pbxmail.Attachment{a}
	}
	return out, nil
}

// MailSource is the name of the mail service's attachment source of
// voicemail recordings (MailAttachment).
const MailSource = "voicemail"

// MailAttachment reads a message's recording for a mail going out: gone
// when the message was deleted meanwhile or its recording has grown over
// the attachment limit.
func (s *Service) MailAttachment(ctx context.Context, id string) (pbxmail.Attachment, bool, error) {
	msgID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return pbxmail.Attachment{}, false, nil
	}
	m, err := GetMessage(ctx, s.o.DB, msgID)
	if errors.Is(err, ErrMessageNotFound) {
		return pbxmail.Attachment{}, false, nil
	}
	if err != nil {
		return pbxmail.Attachment{}, false, err
	}
	set, err := LoadSettings(ctx, s.o.DB)
	if err != nil {
		return pbxmail.Attachment{}, false, err
	}
	wav, err := s.readMessage(ctx, m)
	if errors.Is(err, os.ErrNotExist) || (err == nil && (len(wav) == 0 || int64(len(wav)) > set.AttachMaxBytes)) {
		return pbxmail.Attachment{}, false, nil
	}
	if err != nil {
		return pbxmail.Attachment{}, false, err
	}
	return pbxmail.Attachment{Data: wav}, true, nil
}

// formatLength writes a duration as minutes and seconds, "1:05".
func formatLength(d time.Duration) string {
	sec := int(d.Round(time.Second) / time.Second)
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func rtlLanguage(code string) bool {
	for _, l := range i18n.Languages {
		if l.Code == code {
			return l.RTL
		}
	}
	return false
}
