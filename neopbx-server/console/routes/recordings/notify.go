package recordings

import (
	"context"
	"fmt"
	"log"
	"net/mail"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/humanize"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// mailKind is the kind of the mails about the recording storage.
const mailKind = "recording_storage"

// mailStorage tells every active owner and system admin with a mail
// address that the recording storage got full, or has room again. Nothing
// goes out while the server has no mail settings.
func mailStorage(ctx context.Context, d *kit.Deps, full bool, st recording.StorageStatus) (int, error) {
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
	type recipient struct {
		id                                     int64
		email, language, first, username, zone string
	}
	var to []recipient
	for rows.Next() {
		var r recipient
		if err := rows.Scan(&r.id, &r.email, &r.language, &r.first, &r.username, &r.zone); err != nil {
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
		lang := r.language
		if lang == "" || !d.I18n.Has(lang) {
			lang = d.DefaultLanguage()
		}
		t := func(key string) string { return d.I18n.T(lang, key, nil) }
		name := r.first
		if name == "" {
			name = r.username
		}
		subject, lead := t("server.mail.recording_storage.subject_ok"), t("server.mail.recording_storage.lead_ok")
		if full {
			subject, lead = t("server.mail.recording_storage.subject_full"), t("server.mail.recording_storage.lead_full")
		}
		zone := serverzone.Location()
		if r.zone != "" {
			if z, err := time.LoadLocation(r.zone); err == nil {
				zone = z
			}
		}
		c := brandmail.Content{Lang: lang, RTL: lang == "ar",
			Greeting:   d.I18n.T(lang, "server.mail.greeting", i18n.Vars{"name": name}),
			Footer:     []string{t("server.mail.footer_auto")},
			Paragraphs: []string{lead},
			Facts:      []brandmail.Fact{{Label: t("server.mail.fact_time"), Value: time.Now().In(zone).Format("2006-01-02 15:04") + " (" + zone.String() + ")"}},
		}
		if full {
			sizes := humanize.ForAccount(humanize.Account{Language: lang})
			reason := t("server.mail.recording_storage.reason_disk")
			if st.Reason == "quota" {
				reason = t("server.mail.recording_storage.reason_quota") + " (" + sizes.Bytes(st.UsedBytes) + ")"
			} else if st.FreeBytes >= 0 {
				reason += " (" + sizes.Bytes(st.FreeBytes) + ")"
			}
			c.Facts = append(c.Facts, brandmail.Fact{Label: t("server.mail.recording_storage.reason"), Value: reason})
		}
		if d.Config != nil && d.Config.PublicURL != "" {
			c.Button, c.URL = t("server.mail.recording_storage.action"), d.ConsoleURL(d.Config.PublicURL, "/admin/settings/recording")
		}
		c.Heading, c.Preheader = subject, lead
		text, html, err := brandmail.Render(c)
		if err != nil {
			return sent, fmt.Errorf("render the mail: %w", err)
		}
		if err := d.Mail.Enqueue(ctx, d.Store, pbxmail.Mail{Kind: mailKind, AccountID: r.id, To: r.email, Lang: lang,
			Subject: subject, Text: text, HTML: html}); err != nil {
			return sent, err
		}
		sent++
	}
	if sent > 0 {
		d.Mail.Wake()
	}
	return sent, nil
}

// alert is the service's storage alert: the log has it already; this
// sends the mail.
func alert(d *kit.Deps) func(ctx context.Context, full bool, st recording.StorageStatus) {
	return func(ctx context.Context, full bool, st recording.StorageStatus) {
		if _, err := mailStorage(ctx, d, full, st); err != nil {
			log.Printf("WARN: recordings: the mail about the recording storage: %v", err)
		}
	}
}
