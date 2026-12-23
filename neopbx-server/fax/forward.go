package fax

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Forwarding a fax by mail (POST /api/faxes/{id}/forward): a person who
// reads a fax sends its PDF to addresses they type, as an office forwards
// a fax to a customer or a colleague at home. The fax settings say where
// it may go (decision P109): any address (the default), only addresses of
// listed domains, or nowhere. Few addresses at a time and few forwards in
// an hour, counted in the database (fax_forward_counts), so the fax
// server cannot be used to spread mail; every forward is in the audit log
// with its addresses.

// ForwardWindow is the hour the setting forwards_per_hour counts in.
const ForwardWindow = time.Hour

var (
	// ErrForwardInvalid answers no address, more than the setting
	// forward_addresses or one that is not a plain address.
	ErrForwardInvalid = problem(http.StatusUnprocessableEntity, "fax_forward_invalid")
	// ErrForwardOff answers a forward while the setting forward is off.
	ErrForwardOff = problem(http.StatusForbidden, "fax_forward_off")
	// ErrForwardDomain answers an address outside the listed domains; the
	// route names the domains.
	ErrForwardDomain = problem(http.StatusUnprocessableEntity, "fax_forward_domain")
	// ErrForwardTooLarge answers a fax larger than a fax mail carries.
	ErrForwardTooLarge = problem(http.StatusRequestEntityTooLarge, "fax_forward_too_large")
	// ErrForwardLimited answers a person who made forwards_per_hour
	// forwards in their hour.
	ErrForwardLimited = problem(http.StatusTooManyRequests, "fax_forward_limited")
	// ErrMailNotConfigured answers a forward on a server without mail
	// settings.
	ErrMailNotConfigured = problem(http.StatusConflict, "mail_not_configured")
)

// countForward counts a forward of an account in its hour and says
// whether it is within limit, else how long until the hour is over. The
// count is one row per account, changed in one statement, so two
// requests at once, also of two server processes, both count.
func countForward(ctx context.Context, db *store.DB, accountID int64, limit int, now time.Time) (bool, time.Duration, error) {
	cutoff := store.TimeValue(now.Add(-ForwardWindow))
	var start httpx.Time
	var n int
	// A write: on SQLite only a transaction runs on the writing connection
	err := db.InTx(ctx, func(tx *store.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO fax_forward_counts (account_id, window_start, forwards) VALUES (?, ?, 1)
		ON CONFLICT (account_id) DO UPDATE SET
			forwards = CASE WHEN fax_forward_counts.window_start <= ? THEN 1 ELSE fax_forward_counts.forwards + 1 END,
			window_start = CASE WHEN fax_forward_counts.window_start <= ? THEN excluded.window_start ELSE fax_forward_counts.window_start END
		RETURNING window_start, forwards`, accountID, store.TimeValue(now), cutoff, cutoff).Scan(&start, &n)
	})
	if err != nil {
		return false, 0, err
	}
	if n > limit {
		return false, max(time.Second, start.Time.Add(ForwardWindow).Sub(now)), nil
	}
	return true, 0, nil
}

// forgetForwards deletes the counts of hours that are over.
func forgetForwards(ctx context.Context, q store.Querier, now time.Time) error {
	_, err := q.Exec(ctx, `DELETE FROM fax_forward_counts WHERE window_start <= ?`, store.TimeValue(now.Add(-ForwardWindow)))
	return err
}

// ForwardInput is a forward of one fax by one person.
type ForwardInput struct {
	Fax       Fax
	AccountID int64
	// By is the person's name, which the mail names as the sender.
	By string
	// To are the addresses as typed.
	To []string
	// Language is the person's, for the mail.
	Language string
}

// ForwardAddressesOf reads the typed addresses: 1 to most plain
// addresses, the same one once.
func ForwardAddressesOf(to []string, most int) ([]string, error) {
	list, err := checkMail(to)
	if err != nil || len(list) == 0 || len(list) > most {
		return nil, ErrForwardInvalid
	}
	seen := map[string]bool{}
	out := list[:0]
	for _, a := range list {
		if k := strings.ToLower(a); !seen[k] {
			seen[k] = true
			out = append(out, a)
		}
	}
	return out, nil
}

// Forward mails a fax as PDF to the addresses. A refusal answers before
// anything is counted or sent; wait is set with ErrForwardLimited.
func (s *Service) Forward(ctx context.Context, in ForwardInput) (to []string, wait time.Duration, err error) {
	set := s.Settings()
	if set.Forward == ForwardOff {
		return nil, 0, ErrForwardOff
	}
	to, err = ForwardAddressesOf(in.To, set.ForwardAddresses)
	if err != nil {
		return nil, 0, err
	}
	for _, a := range to {
		if !set.ForwardAllowed(a) {
			return nil, 0, ErrForwardDomain
		}
	}
	if !s.ready(ctx) {
		return nil, 0, ErrMailNotConfigured
	}
	pdf, err := s.Document(ctx, in.Fax)
	if err != nil {
		return nil, 0, err
	}
	if len(pdf) > maxAttachBytes {
		return nil, 0, ErrForwardTooLarge
	}
	ok, wait, err := countForward(ctx, s.o.DB, in.AccountID, set.ForwardsPerHour, s.now())
	if err != nil {
		return nil, 0, err
	}
	if !ok {
		return nil, wait, ErrForwardLimited
	}
	mails := make([]mail.Mail, 0, len(to))
	for _, a := range to {
		m, err := s.forwardMail(in, pdf, asciiAddress(a))
		if err != nil {
			return nil, 0, err
		}
		mails = append(mails, m)
	}
	return to, 0, s.queue(ctx, mails)
}

// forwardMail is the mail of a forwarded fax: who forwarded it, where it
// came from or went to, and the PDF.
func (s *Service) forwardMail(in ForwardInput, pdf []byte, address string) (mail.Mail, error) {
	f := in.Fax
	lang := s.language(in.Language)
	other := f.RemoteNumber
	if other == "" {
		other = s.t(lang, "fax.unknown_number", nil)
	}
	subject := s.t(lang, "server.mail.fax_forwarded.subject_in", i18n.Vars{"from": other})
	if f.Direction == DirectionOut {
		subject = s.t(lang, "server.mail.fax_forwarded.subject_out", i18n.Vars{"to": other})
	}
	c := brandmail.Content{Lang: lang, RTL: rtl(lang), Heading: subject,
		Paragraphs: []string{s.t(lang, "server.mail.fax_forwarded.lead", i18n.Vars{"name": in.By})},
		Facts: []brandmail.Fact{
			{Label: s.t(lang, "server.mail.fact_pages", nil), Value: fmt.Sprint(f.Pages)},
			{Label: s.t(lang, "server.mail.fact_time", nil), Value: s.when(f.FinishedAtOrNow(s.now()))},
		},
		Note:   []string{s.t(lang, "server.mail.fax_received.attached", nil)},
		Footer: []string{s.t(lang, "server.mail.footer_auto", nil)},
	}
	c.Preheader = c.Paragraphs[0]
	text, html, err := brandmail.Render(c)
	if err != nil {
		return mail.Mail{}, err
	}
	return mail.Mail{Kind: "fax_forwarded", To: address, Lang: lang, Subject: subject, Text: text, HTML: html, Attachments: attach(f, pdf)}, nil
}
