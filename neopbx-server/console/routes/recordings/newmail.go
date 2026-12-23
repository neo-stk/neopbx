package recordings

import (
	"context"
	"fmt"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// newKind is the kind of the mails about a new recording.
const newKind = "recording_ready"

// recordingPage is where the mail leads: the person's own recordings, which
// open after the sign-in and only when the person may see the recording.
const recordingPage = "/phone/recordings"

type mailReader struct {
	id                        int64
	email, name, language, tz string
}

// readers are the people who asked for a mail about recordings of their
// extension: those with an extension that took part and has the setting on.
// A recording of a call the extension was in before they got it is the
// previous person's, as in visible.
func readers(ctx context.Context, q store.Querier, row recording.Row) ([]mailReader, error) {
	rows, err := q.Query(ctx, `SELECT a.id, a.email, a.first_name, a.language, a.time_zone FROM recording_parties p
		JOIN recordings r ON r.id = p.recording_id JOIN extensions e ON e.id = p.extension_id JOIN accounts a ON a.id = e.account_id
		WHERE p.recording_id = ? AND e.recording_mail = 1 AND e.enabled = 1 AND a.status = 'active'
		AND (e.account_since IS NULL OR e.account_since <= `+calling.RecordingJoinedSQL("e.id")+`) ORDER BY a.id`, row.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []mailReader
	for rows.Next() {
		var r mailReader
		if err := rows.Scan(&r.id, &r.email, &r.name, &r.language, &r.tz); err != nil {
			return nil, err
		}
		if a, err := mail.ParseAddress(r.email); err == nil && a.Address == r.email {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// helpLineCall reports whether the recording's call went to a help line.
// Such a call is never recorded; were one recorded all the same, no mail
// may name who called (P86).
func helpLineCall(ctx context.Context, q store.Querier, row recording.Row) (bool, error) {
	if calling.IsHelpLine(ctx, q, row.To.Number) || calling.IsHelpLine(ctx, q, row.From.Number) {
		return true, nil
	}
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM calls WHERE id = ? AND help_line = 1`, row.CallID).Scan(&n)
	return n > 0, err
}

// mailNew queues the mails about a recording that got ready. The mail names
// the call and links to the console; it carries neither the audio nor a
// link that plays without the sign-in.
func mailNew(ctx context.Context, d *kit.Deps, baseURL, id string) (int, error) {
	if d.Mail == nil || d.Store == nil || d.I18n == nil {
		return 0, nil
	}
	if _, ready, err := d.Mail.Ready(ctx, d.Store); err != nil || !ready {
		return 0, err
	}
	row, err := recording.Get(ctx, d.Store, id)
	if err != nil {
		return 0, err
	}
	to, err := readers(ctx, d.Store, row)
	if err != nil || len(to) == 0 {
		return 0, err
	}
	if help, err := helpLineCall(ctx, d.Store, row); err != nil || help {
		return 0, err
	}
	sent := 0
	err = d.Store.InTx(ctx, func(tx *store.Tx) error {
		sent = 0
		for _, r := range to {
			m, err := newMail(d, r, row, baseURL)
			if err != nil {
				return err
			}
			if err := d.Mail.Enqueue(ctx, tx, m); err != nil {
				return err
			}
			sent++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	d.Mail.Wake()
	return sent, nil
}

func newMail(d *kit.Deps, r mailReader, row recording.Row, baseURL string) (pbxmail.Mail, error) {
	lang := r.language
	if lang == "" || !d.I18n.Has(lang) {
		lang = d.DefaultLanguage()
	}
	t := func(key string, vars i18n.Vars) string { return d.I18n.T(lang, key, vars) }
	party := func(p recording.CallParty) string {
		switch {
		case p.Name != "" && p.Number != "":
			return p.Name + " (" + p.Number + ")"
		case p.Name != "":
			return p.Name
		case p.Number != "":
			return p.Number
		}
		return t("server.mail.voicemail.unknown_caller", nil)
	}
	zone := serverzone.Location()
	if r.tz != "" {
		if z, err := time.LoadLocation(r.tz); err == nil {
			zone = z
		}
	}
	sec := row.DurationMS / 1000
	subject := t("server.mail.recording_ready.subject", nil)
	c := brandmail.Content{Lang: lang, RTL: rtl(lang), Heading: subject, Preheader: subject,
		Facts: []brandmail.Fact{
			{Label: t("server.mail.fact_from", nil), Value: party(row.From)},
			{Label: t("server.mail.fact_to", nil), Value: party(row.To)},
			{Label: t("server.mail.fact_time", nil), Value: row.StartedAt.In(zone).Format("2006-01-02 15:04") + " (" + zone.String() + ")"},
			{Label: t("server.mail.voicemail.fact_length", nil), Value: fmt.Sprintf("%d:%02d", sec/60, sec%60)},
		},
		Footer: []string{t("server.mail.footer_auto", nil)},
	}
	if r.name != "" {
		c.Greeting = t("server.mail.greeting", i18n.Vars{"name": r.name})
	}
	if baseURL != "" {
		c.Button, c.LinkHint = t("server.mail.voicemail.action", nil), t("server.mail.link_hint", nil)
		c.URL = strings.TrimSuffix(baseURL, "/") + recordingPage + "?id=" + url.QueryEscape(row.ID)
	}
	text, html, err := brandmail.Render(c)
	if err != nil {
		return pbxmail.Mail{}, err
	}
	return pbxmail.Mail{Kind: newKind, AccountID: r.id, To: r.email, Lang: lang, Subject: subject, Text: text, HTML: html}, nil
}

func rtl(code string) bool {
	for _, l := range i18n.Languages {
		if l.Code == code {
			return l.RTL
		}
	}
	return false
}

// mailReady is the service's word that a recording got ready.
func mailReady(d *kit.Deps, a *authn.Service) func(ctx context.Context, id string) {
	return func(ctx context.Context, id string) {
		base := ""
		if a != nil {
			if set, err := a.Settings(ctx); err == nil {
				base = d.ConsoleURL(set.PublicURL, "")
			}
		}
		if _, err := mailNew(ctx, d, base, id); err != nil && ctx.Err() == nil {
			logging.Logf("recording", "WARN: the mail about recording %s: %v", id, err)
		}
	}
}
