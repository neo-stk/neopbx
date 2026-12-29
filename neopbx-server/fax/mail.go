package fax

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// maxAttachBytes is the largest PDF a mail carries; a larger fax is only
// in the console.
const maxAttachBytes = 10 << 20

// recipient is one address a mail goes to, in its reader's language.
type recipient struct {
	address   string
	lang      string
	accountID int64
}

func (s *Service) language(lang string) string {
	if lang != "" && s.o.I18n != nil && s.o.I18n.Has(lang) {
		return lang
	}
	if s.o.DefaultLanguage != nil {
		if l := s.o.DefaultLanguage(); l != "" && s.o.I18n != nil && s.o.I18n.Has(l) {
			return l
		}
	}
	return i18n.Fallback
}

func (s *Service) t(lang, key string, vars i18n.Vars) string {
	if s.o.I18n == nil {
		return key
	}
	return s.o.I18n.T(lang, key, vars)
}

// readers are the accounts that read a box, with their addresses.
func readers(ctx context.Context, q store.Querier, b Box) ([]recipient, error) {
	var query string
	var args []any
	switch b.Kind {
	case KindUser:
		query, args = `SELECT a.id, a.email, a.language FROM accounts a JOIN extensions e ON e.account_id = a.id WHERE e.id = ?`, []any{b.ExtensionID}
	case KindDepartment:
		query, args = `SELECT a.id, a.email, a.language FROM accounts a JOIN memberships m ON m.account_id = a.id WHERE m.department_id = ?`, []any{b.DepartmentID}
	default:
		query, args = `SELECT a.id, a.email, a.language FROM accounts a JOIN fax_box_members m ON m.account_id = a.id WHERE m.box_id = ?
			AND `+access.AccountInCompanySQL("a.id", "?"), []any{b.ID, b.DepartmentID}
	}
	rows, err := q.Query(ctx, query+` AND a.status = 'active' ORDER BY a.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []recipient
	for rows.Next() {
		var r recipient
		if err := rows.Scan(&r.accountID, &r.address, &r.lang); err != nil {
			return nil, err
		}
		if r.address = strings.TrimSpace(r.address); r.address != "" {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func rtl(code string) bool {
	for _, l := range i18n.Languages {
		if l.Code == code {
			return l.RTL
		}
	}
	return false
}

func (s *Service) when(t time.Time) string {
	zone := serverzone.Location()
	return t.In(zone).Format("2006-01-02 15:04") + " (" + zone.String() + ")"
}

// ready reports whether mail can go out.
func (s *Service) ready(ctx context.Context) bool {
	if s.o.Mail == nil {
		return false
	}
	_, ok, err := s.o.Mail.Ready(ctx, nil)
	return err == nil && ok
}

// mailReceived sends a received fax as PDF to the box's addresses and,
// with mail_members, to the people who read it.
func (s *Service) mailReceived(ctx context.Context, f Fax, pdf []byte) error {
	if !s.ready(ctx) {
		return nil
	}
	b, err := GetBox(ctx, s.o.DB, f.BoxID)
	if err != nil {
		return err
	}
	var list []recipient
	for _, a := range b.MailTo {
		list = append(list, recipient{address: a})
	}
	if b.MailMembers {
		rs, err := readers(ctx, s.o.DB, b)
		if err != nil {
			return err
		}
		list = append(list, rs...)
	}
	seen := map[string]bool{}
	var mails []mail.Mail
	for _, r := range list {
		key := strings.ToLower(r.address)
		if seen[key] {
			continue
		}
		seen[key] = true
		m, err := s.receivedMail(ctx, f, pdf, r)
		if err != nil {
			return err
		}
		mails = append(mails, m)
	}
	return s.queue(ctx, mails)
}

func (s *Service) queue(ctx context.Context, mails []mail.Mail) error {
	if len(mails) == 0 {
		return nil
	}
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		for _, m := range mails {
			if err := s.o.Mail.Enqueue(ctx, tx, m); err != nil && err != mail.ErrAddress {
				return err
			}
		}
		return nil
	})
	if err == nil {
		s.o.Mail.Wake()
	}
	return err
}

func (s *Service) footer(ctx context.Context, lang string) []string {
	return []string{s.t(lang, "server.mail.fax_footer", nil), s.t(lang, "server.mail.footer_auto", nil)}
}

// attach is the fax's PDF for a mail: a reference to the file in the media
// folder, read when the mail goes out (#491), so a fax mailed to fifty
// readers is not kept fifty times in the queue.
func attach(f Fax, pdf []byte) []mail.Attachment {
	if len(pdf) == 0 || len(pdf) > maxAttachBytes {
		return nil
	}
	return []mail.Attachment{{Name: fmt.Sprintf("fax-%d.pdf", f.ID), ContentType: "application/pdf", Ref: "fax:" + idText(f.ID)}}
}

// attachment reads the PDF of a fax for a mail going out: gone when the
// fax or its file was deleted meanwhile, or has grown over the limit.
func (s *Service) attachment(ctx context.Context, id string) (mail.Attachment, bool, error) {
	faxID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return mail.Attachment{}, false, nil
	}
	f, err := GetFax(ctx, s.o.DB, faxID)
	if errors.Is(err, ErrFaxNotFound) {
		return mail.Attachment{}, false, nil
	}
	if err != nil {
		return mail.Attachment{}, false, err
	}
	pdf, err := s.Document(ctx, f)
	if errors.Is(err, ErrNoDocument) || (err == nil && (len(pdf) == 0 || len(pdf) > maxAttachBytes)) {
		return mail.Attachment{}, false, nil
	}
	if err != nil {
		return mail.Attachment{}, false, err
	}
	return mail.Attachment{Data: pdf}, true, nil
}

func (s *Service) receivedMail(ctx context.Context, f Fax, pdf []byte, r recipient) (mail.Mail, error) {
	lang := s.language(r.lang)
	from := f.RemoteNumber
	if from == "" {
		from = s.t(lang, "fax.unknown_number", nil)
	}
	subject := s.t(lang, "server.mail.fax_received.subject", i18n.Vars{"from": from})
	c := brandmail.Content{Lang: lang, RTL: rtl(lang), Heading: subject,
		Paragraphs: []string{s.t(lang, "server.mail.fax_received.lead", i18n.Vars{"box": f.BoxName})},
		Facts: []brandmail.Fact{
			{Label: s.t(lang, "server.mail.fact_from", nil), Value: from},
			{Label: s.t(lang, "server.mail.fact_pages", nil), Value: pagesFact(f)},
			{Label: s.t(lang, "server.mail.fact_time", nil), Value: s.when(f.FinishedAtOrNow(s.now()))},
		},
		Footer: s.footer(ctx, lang),
	}
	if f.RemoteStationID != "" && f.RemoteStationID != f.RemoteNumber {
		c.Facts = append(c.Facts, brandmail.Fact{Label: s.t(lang, "server.mail.fact_station_id", nil), Value: f.RemoteStationID})
	}
	files := attach(f, pdf)
	if files != nil {
		c.Note = []string{s.t(lang, "server.mail.fax_received.attached", nil)}
	} else {
		c.Note = []string{s.t(lang, "server.mail.fax_received.too_large", nil)}
	}
	c.Preheader = c.Paragraphs[0]
	text, html, err := brandmail.Render(c)
	if err != nil {
		return mail.Mail{}, err
	}
	return mail.Mail{Kind: "fax_received", AccountID: r.accountID, To: r.address, Lang: lang, Subject: subject, Text: text, HTML: html, Attachments: files}, nil
}

// FinishedAtOrNow is when the fax finished, or now while it has not.
func (f Fax) FinishedAtOrNow(now time.Time) time.Time {
	if f.FinishedAt.IsZero() {
		return now
	}
	return f.FinishedAt.Time
}

// mailReport tells the sender how their fax went, with what was sent.
func (s *Service) mailReport(ctx context.Context, f Fax) error {
	if !s.ready(ctx) || f.SentBy == nil {
		return nil
	}
	var r recipient
	err := s.o.DB.QueryRow(ctx, `SELECT id, email, language FROM accounts WHERE id = ? AND status = 'active'`, *f.SentBy).Scan(&r.accountID, &r.address, &r.lang)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(r.address) == "" {
		return nil
	}
	pdf, _ := s.Document(ctx, f)
	lang := s.language(r.lang)
	to := f.RemoteNumber
	if f.RemoteName != "" {
		to = f.RemoteName + " (" + f.RemoteNumber + ")"
	}
	kind := "fax_sent"
	subject := s.t(lang, "server.mail.fax_sent.subject", i18n.Vars{"to": to})
	lead := s.t(lang, "server.mail.fax_sent.lead", i18n.Vars{"box": f.BoxName})
	if f.Status != StatusSent {
		kind = "fax_failed"
		subject = s.t(lang, "server.mail.fax_failed.subject", i18n.Vars{"to": to})
		lead = s.t(lang, "server.mail.fax_failed.lead", i18n.Vars{"reason": s.t(lang, ErrorKey(f.Error), i18n.Vars{"page": f.PagesDone + 1})})
	}
	c := brandmail.Content{Lang: lang, RTL: rtl(lang), Heading: subject, Paragraphs: []string{lead}, Preheader: lead,
		Facts: []brandmail.Fact{
			{Label: s.t(lang, "server.mail.fact_to", nil), Value: to},
			{Label: s.t(lang, "server.mail.fact_pages", nil), Value: pagesFact(f)},
			{Label: s.t(lang, "server.mail.fact_attempts", nil), Value: fmt.Sprint(f.Attempts)},
			{Label: s.t(lang, "server.mail.fact_time", nil), Value: s.when(f.FinishedAtOrNow(s.now()))},
		},
		Footer: s.footer(ctx, lang),
	}
	text, html, err := brandmail.Render(c)
	if err != nil {
		return err
	}
	return s.queue(ctx, []mail.Mail{{Kind: kind, AccountID: r.accountID, To: strings.TrimSpace(r.address), Lang: lang, Subject: subject,
		Text: text, HTML: html, Attachments: attach(f, pdf)}})
}

// ErrorCodes are the reasons a fax's error can have (progress.go); each
// has the text fax.error.<code> in the language files, or for the
// refusals of a number (refusalCodes) the API's api_errors.fax_<code>.
// The codes after "failed" are those faxes from before the fixed list may
// still carry.
var ErrorCodes = []string{"busy", "no_answer", "unavailable", "trunks_failed", "call_limit", "recipient_invalid", "no_extension", "sender_left",
	"not_a_fax", "negotiation_failed", "line_dropped", "transmission_failed", "document_error", "timeout", "interrupted", "maybe_sent",
	"fax_failed", "incomplete", "no_pages", "too_large", "failed",
	"no_route", "barred", "blocked", "refused", "unknown_number", "hung_up", "cancelled"}

// refusalCodes are the reasons that are the API's refusals of a number.
var refusalCodes = []string{ReasonNumberNotAllowed, ReasonNumberUnreachable, ReasonRecipientEmergency, ReasonRecipientInternal}

// ErrorKey is the language key of an error code.
func ErrorKey(code string) string {
	for _, c := range refusalCodes {
		if c == code {
			return "api_errors.fax_" + code
		}
	}
	for _, c := range ErrorCodes {
		if c == code {
			return "fax.error." + code
		}
	}
	return "fax.error.failed"
}

// pagesFact is the pages of a delivery report: all of them for a fax sent,
// the pages that went out of all for one that failed.
func pagesFact(f Fax) string {
	if f.Status == StatusSent || f.PagesDone == f.Pages {
		return fmt.Sprint(f.Pages)
	}
	return fmt.Sprintf("%d / %d", f.PagesDone, f.Pages)
}
