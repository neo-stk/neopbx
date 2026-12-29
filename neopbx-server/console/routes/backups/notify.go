package backups

import (
	"context"
	"fmt"
	"log"
	"net/mail"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// mailKind is the kind of the mail about a failed backup in the queue.
const mailKind = "backup_failed"

// recipient is an account the mail about a failed backup goes to.
type recipient struct {
	id                         int64
	email, language, firstName string
	username, zone             string
}

// mailFailure queues a mail to every active owner and system admin with
// a mail address when a backup or a copy to a target failed. Nothing
// goes out while the server has no mail settings.
func mailFailure(ctx context.Context, d *kit.Deps, op backup.Operation) (int, error) {
	if d.Mail == nil || d.Store == nil || d.I18n == nil {
		return 0, nil
	}
	if _, ready, err := d.Mail.Ready(ctx, d.Store); err != nil || !ready {
		return 0, err
	}
	rows, err := d.Store.Query(ctx, `SELECT id, email, language, first_name, username, time_zone FROM accounts
		WHERE status = 'active' AND system_role IN (?, ?) AND email <> '' ORDER BY id`, auth.RoleOwner, auth.RoleSystemAdmin)
	if err != nil {
		return 0, err
	}
	var to []recipient
	for rows.Next() {
		var r recipient
		if err := rows.Scan(&r.id, &r.email, &r.language, &r.firstName, &r.username, &r.zone); err != nil {
			rows.Close()
			return 0, err
		}
		to = append(to, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	sent := 0
	for _, r := range to {
		if a, err := mail.ParseAddress(r.email); err != nil || a.Address != r.email {
			continue
		}
		m, err := renderFailure(d, r, op)
		if err != nil {
			return sent, err
		}
		if err := d.Mail.Enqueue(ctx, d.Store, m); err != nil {
			return sent, err
		}
		sent++
	}
	if sent > 0 {
		d.Mail.Wake()
	}
	return sent, nil
}

func renderFailure(d *kit.Deps, r recipient, op backup.Operation) (pbxmail.Mail, error) {
	lang := r.language
	if lang == "" || !d.I18n.Has(lang) {
		lang = d.DefaultLanguage()
	}
	t := func(key string, vars i18n.Vars) string { return d.I18n.T(lang, key, vars) }
	zone := serverzone.Location()
	if r.zone != "" {
		if z, err := time.LoadLocation(r.zone); err == nil {
			zone = z
		}
	}
	at := op.FinishedAt
	if at.IsZero() {
		at = time.Now()
	}
	name := r.firstName
	if name == "" {
		name = r.username
	}
	lead := "server.mail.backup_failed.lead_schedule"
	if op.Trigger != "schedule" {
		lead = "server.mail.backup_failed.lead_manual"
	}
	reason := ""
	if op.ErrorCode != "" {
		reason = t("api_errors."+op.ErrorCode, nil)
	}
	var failed []string
	for _, u := range op.Uploads {
		if !u.OK {
			failed = append(failed, u.TargetName+": "+cleantext.Cut(u.Error, 300))
		}
	}
	c := brandmail.Content{Lang: lang, RTL: lang == "ar",
		Greeting: t("server.mail.greeting", i18n.Vars{"name": name}),
		Footer:   []string{t("server.mail.footer_auto", nil)},
	}
	subject := t("server.mail.backup_failed.subject", nil)
	c.Paragraphs = []string{t(lead, nil)}
	c.Facts = []brandmail.Fact{{Label: t("server.mail.fact_time", nil), Value: at.In(zone).Format("2006-01-02 15:04") + " (" + zone.String() + ")"}}
	if reason != "" {
		c.Facts = append(c.Facts, brandmail.Fact{Label: t("server.mail.backup_failed.reason", nil), Value: reason})
	}
	if len(failed) > 0 {
		c.Facts = append(c.Facts, brandmail.Fact{Label: t("server.mail.backup_failed.targets", nil), Value: strings.Join(failed, ", ")})
	}
	if d.Config != nil && d.Config.PublicURL != "" {
		c.Button, c.URL = t("server.mail.backup_failed.action", nil), d.ConsoleURL(d.Config.PublicURL, "/admin/settings/backup")
	}
	c.Heading, c.Preheader = subject, c.Paragraphs[0]
	text, html, err := brandmail.Render(c)
	if err != nil {
		return pbxmail.Mail{}, fmt.Errorf("render the mail: %w", err)
	}
	return pbxmail.Mail{Kind: mailKind, AccountID: r.id, To: r.email, Lang: lang, Subject: subject, Text: text, HTML: html}, nil
}

// mailFailureLogged is mailFailure for the notification hook: errors go to
// the log.
func mailFailureLogged(d *kit.Deps, op backup.Operation) {
	if _, err := mailFailure(context.Background(), d, op); err != nil {
		log.Printf("WARN: backups: the mail about the failed backup: %v", err)
	}
}
