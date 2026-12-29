package queuestore

import (
	"context"
	"fmt"
	stdmail "net/mail"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// DigestEvery is how often the callers who waited past the SLA or hung up
// go out to the supervisors, in one mail per queue (#307).
const DigestEvery = 15 * time.Minute

// MailSender writes the mails to a queue's supervisors (#307) in each
// one's language, laid out by brandmail, from the templates
// server.mail.queue_*, and queues them.
type MailSender struct {
	Mail *pbxmail.Service
	I18n *i18n.Bundle
	// DefaultLanguage is the language of a recipient without one.
	DefaultLanguage func() string
	// BaseURL is the console's address, "" when none is set: the mail
	// then has no link.
	BaseURL func(ctx context.Context) string
}

// supervisor is an account a queue's mails go to.
type supervisor struct {
	accountID      int64
	address, name  string
	language, zone string
}

// supervisors lists the active accounts of the queue's supervisors with a
// usable address, each once, in multi-company mode those of the queue's
// company (#766). One without an address gets none.
func supervisors(ctx context.Context, q store.Querier, queueID int64) ([]supervisor, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT a.id, a.email, a.first_name, a.language, a.time_zone FROM queue_supervisors s
		JOIN queues x ON x.id = s.queue_id JOIN extensions e ON e.id = s.extension_id JOIN accounts a ON a.id = e.account_id
		WHERE s.queue_id = ? AND a.status = 'active' AND `+access.ExtensionInCompanySQL("e.id", "x.department_id")+` ORDER BY a.id`, queueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []supervisor
	for rows.Next() {
		var r supervisor
		if err := rows.Scan(&r.accountID, &r.address, &r.name, &r.language, &r.zone); err != nil {
			return nil, err
		}
		if a, err := stdmail.ParseAddress(r.address); err == nil && a.Address == r.address {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// digestLine is one caller of a digest.
type digestLine struct {
	kind         queues.NoticeKind
	caller, name string
	wait         time.Duration
	at           time.Time
}

// mailOne is what a mail is about: a notice, or the callers of a digest.
type mailOne struct {
	notice *queues.Notice
	agent  string
	lines  []digestLine
}

// send writes the mail about m to every supervisor of queue x on q. It
// reports whether one went in.
func (ms *MailSender) send(ctx context.Context, q store.Querier, x Queue, m mailOne) (bool, error) {
	if ms == nil || ms.Mail == nil || ms.I18n == nil {
		return false, nil
	}
	if _, ready, err := ms.Mail.Ready(ctx, q); err != nil || !ready {
		return false, err
	}
	list, err := supervisors(ctx, q, x.ID)
	if err != nil || len(list) == 0 {
		return false, err
	}
	base := ""
	if ms.BaseURL != nil {
		base = strings.TrimSuffix(ms.BaseURL(ctx), "/")
	}
	queued := false
	for _, r := range list {
		mail, err := ms.render(r, x, m, base)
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

func (ms *MailSender) language(r supervisor) string {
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

// render writes one supervisor's mail.
func (ms *MailSender) render(r supervisor, x Queue, m mailOne, base string) (pbxmail.Mail, error) {
	lang := ms.language(r)
	t := func(key string, vars i18n.Vars) string { return ms.I18n.T(lang, key, vars) }
	zone := serverzone.Location()
	if r.zone != "" {
		if z, err := time.LoadLocation(r.zone); err == nil {
			zone = z
		}
	}
	queue := strings.TrimSpace(x.Number + " " + x.Name)
	// A caller who withheld their number shows as such, never by number
	caller := func(number, name string) string {
		switch {
		case number == "":
			return t("server.mail.queue_digest.withheld", nil)
		case name != "":
			return name + " (" + number + ")"
		}
		return number
	}
	var subject, template string
	var paragraphs []string
	switch {
	case m.notice != nil:
		n := m.notice
		vars := i18n.Vars{"queue": queue, "caller": caller(n.Caller, n.CallerName), "agent": m.agent,
			"count": x.MissedCallsLogout, "time": n.At.In(zone).Format("15:04")}
		switch n.Kind {
		case queues.NoticeCallbackBooked:
			template = "queue_callback_booked"
		case queues.NoticeCallbackFailed:
			template = "queue_callback_failed"
		default:
			template = "queue_agent_logout"
		}
		subject = t("server.mail."+template+".subject", vars)
		paragraphs = []string{t("server.mail."+template+".lead", vars)}
	default:
		template = "queue_digest"
		subject = t("server.mail.queue_digest.subject", i18n.Vars{"queue": queue, "count": len(m.lines)})
		for _, kind := range []queues.NoticeKind{queues.NoticeSLABreached, queues.NoticeAbandoned} {
			var lines []string
			for _, l := range m.lines {
				if l.kind == kind {
					lines = append(lines, t("server.mail.queue_digest.line", i18n.Vars{"caller": caller(l.caller, l.name),
						"wait": formatWait(l.wait), "time": l.at.In(zone).Format("15:04")}))
				}
			}
			if len(lines) == 0 {
				continue
			}
			if kind == queues.NoticeSLABreached {
				paragraphs = append(paragraphs, t("server.mail.queue_digest.sla", i18n.Vars{"seconds": x.SLASeconds}))
			} else {
				paragraphs = append(paragraphs, t("server.mail.queue_digest.abandoned", nil))
			}
			paragraphs = append(paragraphs, strings.Join(lines, "\n"))
		}
	}
	c := brandmail.Content{Lang: lang, RTL: rtlLanguage(lang), Heading: subject, Preheader: subject,
		Paragraphs: paragraphs, LinkHint: t("server.mail.link_hint", nil),
		Footer: []string{t("server.mail.footer_auto", nil)}}
	if r.name != "" {
		c.Greeting = t("server.mail.greeting", i18n.Vars{"name": r.name})
	}
	if base != "" {
		c.Footer = append([]string{t("server.mail.footer_sent", i18n.Vars{"url": base})}, c.Footer...)
		c.Button, c.URL = t("server.mail."+template+".action", nil), base+"/supervisor/live"
	}
	text, html, err := brandmail.Render(c)
	if err != nil {
		return pbxmail.Mail{}, err
	}
	return pbxmail.Mail{Kind: template, AccountID: r.accountID, To: r.address, Lang: lang, Subject: subject, Text: text, HTML: html}, nil
}

// formatWait writes a wait as minutes and seconds, "2:05".
func formatWait(d time.Duration) string {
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
