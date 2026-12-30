// Package alerts mails the server's admins about events of the event log
// (docs/system.md): a trunk that went down, a disk that fills up, a
// clock that is wrong, a certificate that cannot be renewed, a failed backup, addresses the
// attack protection blocked, the link to Asterisk, updates and the
// standby server. Each topic is a set of event codes and can be switched
// off; the mails go to the owners and system admins with an address, to
// extra addresses, or both, at most once per code and interval.
//
// The Notifier follows the event log by its ids, so it mails what the
// parts already write there and needs no hook in them. Events from before
// its first run are never mailed.
package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Topic is a kind of alert an admin switches on or off.
type Topic struct {
	Key   string   `json:"key"`
	Codes []string `json:"codes"`
	// On says whether the topic is on in a server that saved nothing.
	// Backups, the recordings and the attack protection mail their own
	// notices, so their topics start off.
	On bool `json:"-"`
}

// Topics are every topic, in the order the settings page lists them.
var Topics = []Topic{
	{Key: "trunk_down", Codes: []string{eventlog.CodeTrunkDown}, On: true},
	{Key: "asterisk", Codes: []string{eventlog.CodeAsteriskLost}, On: true},
	{Key: "disk", Codes: []string{eventlog.CodeStorageLow, eventlog.CodeStorageFull}, On: true},
	{Key: "recording_storage", Codes: []string{eventlog.CodeRecordingFull}},
	{Key: "call_records", Codes: []string{eventlog.CodeCallRecordsFailing, eventlog.CodeCallRecordsDropped}, On: true},
	{Key: "clock", Codes: []string{eventlog.CodeClockWrong}, On: true},
	{Key: "certificate", Codes: []string{eventlog.CodeCertificateFailed, eventlog.CodeCertificateWarning, eventlog.CodeCertificateExpiring,
		eventlog.CodeAuthorityExpiring}, On: true},
	{Key: "backup_failed", Codes: []string{eventlog.CodeBackupFailed}},
	{Key: "attack", Codes: []string{eventlog.CodeAddressBlocked}},
	{Key: "updates", Codes: []string{eventlog.CodeUpdateAvailable, eventlog.CodeUpdateRolledBack, eventlog.CodeUpdateFailed}, On: true},
	{Key: "failover", Codes: []string{eventlog.CodeFailoverSyncFailed, eventlog.CodeFailoverActiveDown, eventlog.CodeFailoverTookOver, eventlog.CodeFailoverTakeoverFailed}, On: true},
	{Key: "accounts", Codes: []string{eventlog.CodeDirectoryDisabled, eventlog.CodeDirectoryCheckHeld, eventlog.CodeDirectoryUnchecked, eventlog.CodeDirectorySyncHeld,
		eventlog.CodeLinkedPhonesKept}, On: true},
}

// Settings are the saved settings, server_config "alerts.settings".
type Settings struct {
	Topics map[string]bool `json:"topics"`
	// ToAdmins mails the active owners and system admins with an address.
	ToAdmins bool `json:"to_admins"`
	// Addresses are more recipients, at most MaxAddresses.
	Addresses []string `json:"addresses"`
	// IntervalMinutes is the least time between two mails of one code.
	IntervalMinutes int `json:"interval_minutes"`
}

// The bounds of the settings.
const (
	SettingsKey     = "alerts.settings"
	cursorKey       = "alerts.cursor"
	lastSentKey     = "alerts.last_sent"
	MaxAddresses    = 10
	MinInterval     = 5
	MaxInterval     = 1440
	DefaultInterval = 60
	// MailKind is the kind of the mails in the queue.
	MailKind = "system_alert"
)

// Defaults are the settings of a server that saved none.
func Defaults() Settings {
	s := Settings{Topics: map[string]bool{}, ToAdmins: true, Addresses: []string{}, IntervalMinutes: DefaultInterval}
	for _, t := range Topics {
		s.Topics[t.Key] = t.On
	}
	return s
}

// ErrSettings names the field that does not check.
type ErrSettings struct{ Field string }

func (e *ErrSettings) Error() string { return "alerts: " + e.Field + " does not check" }

// Check cleans the settings and reports the first field out of range.
func (s *Settings) Check() error {
	known := map[string]bool{}
	for _, t := range Topics {
		known[t.Key] = true
	}
	for k := range s.Topics {
		if !known[k] {
			return &ErrSettings{"topics"}
		}
	}
	for _, t := range Topics {
		if _, ok := s.Topics[t.Key]; !ok {
			s.Topics[t.Key] = t.On
		}
	}
	if s.IntervalMinutes < MinInterval || s.IntervalMinutes > MaxInterval {
		return &ErrSettings{"interval_minutes"}
	}
	if len(s.Addresses) > MaxAddresses {
		return &ErrSettings{"addresses"}
	}
	clean := []string{}
	for _, a := range s.Addresses {
		a = strings.TrimSpace(a)
		p, err := mail.ParseAddress(a)
		if err != nil || p.Address != a || p.Name != "" {
			return &ErrSettings{"addresses"}
		}
		if !slices.Contains(clean, a) {
			clean = append(clean, a)
		}
	}
	s.Addresses = clean
	return nil
}

// Read reads the saved settings, the defaults where nothing is saved.
func Read(ctx context.Context, db *store.DB) (Settings, error) {
	s := Defaults()
	raw, ok, err := db.GetConfig(ctx, SettingsKey)
	if err != nil || !ok {
		return s, err
	}
	var saved Settings
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return s, nil
	}
	if saved.Topics == nil {
		saved.Topics = map[string]bool{}
	}
	if saved.Addresses == nil {
		saved.Addresses = []string{}
	}
	if saved.Check() != nil {
		return s, nil
	}
	return saved, nil
}

// Save writes the settings on q.
func Save(ctx context.Context, q store.Querier, s Settings, now time.Time) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return setConfig(ctx, q, SettingsKey, string(raw), now)
}

func setConfig(ctx context.Context, q store.Querier, key, value string, now time.Time) error {
	err := store.PutConfig(ctx, q, key, value, now)
	return err
}

// topicOf is the topic of an event code, "" for none.
func topicOf(code string) string {
	for _, t := range Topics {
		if slices.Contains(t.Codes, code) {
			return t.Key
		}
	}
	return ""
}

// Notifier mails the events of the topics that are on.
type Notifier struct {
	DB   *store.DB
	Mail *pbxmail.Service
	I18n *i18n.Bundle
	// PublicURL is the console's address for the link, "" for none.
	PublicURL func() string
	// Zone is the server's time zone for the time in the mail.
	Zone func() *time.Location
	// DefaultLanguage is the language of the extra addresses.
	DefaultLanguage func() string
	Now             func() time.Time

	mu       sync.Mutex
	lastSent map[string]time.Time
	loaded   bool
}

func (n *Notifier) now() time.Time {
	if n.Now != nil {
		return n.Now()
	}
	return time.Now()
}

// Recipient is one address an alert goes to.
type Recipient struct {
	AccountID int64
	Address   string
	Lang      string
	Name      string
	Zone      string
}

// Recipients are who the settings send alerts to.
func (n *Notifier) Recipients(ctx context.Context, s Settings) ([]Recipient, error) {
	var out []Recipient
	seen := map[string]bool{}
	if s.ToAdmins {
		rows, err := n.DB.Query(ctx, `SELECT id, email, language, first_name, username, time_zone FROM accounts
			WHERE status = 'active' AND system_role IN (?, ?) AND email <> '' ORDER BY id`, auth.RoleOwner, auth.RoleSystemAdmin)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var r Recipient
			var first, username string
			if err := rows.Scan(&r.AccountID, &r.Address, &r.Lang, &first, &username, &r.Zone); err != nil {
				rows.Close()
				return nil, err
			}
			r.Name = first
			if r.Name == "" {
				r.Name = username
			}
			if a, err := mail.ParseAddress(r.Address); err != nil || a.Address != r.Address || seen[strings.ToLower(r.Address)] {
				continue
			}
			seen[strings.ToLower(r.Address)] = true
			out = append(out, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	for _, a := range s.Addresses {
		if seen[strings.ToLower(a)] {
			continue
		}
		seen[strings.ToLower(a)] = true
		out = append(out, Recipient{Address: a})
	}
	return out, nil
}

func (n *Notifier) loadLastSent(ctx context.Context) {
	if n.loaded {
		return
	}
	n.loaded = true
	n.lastSent = map[string]time.Time{}
	raw, ok, err := n.DB.GetConfig(ctx, lastSentKey)
	if err != nil || !ok {
		return
	}
	_ = json.Unmarshal([]byte(raw), &n.lastSent)
}

// ErrNoMail is the error of a test while the server cannot send mail.
var ErrNoMail = errors.New("alerts: the server has no mail settings")

// ErrNoRecipients is the error of a test without anyone to mail.
var ErrNoRecipients = errors.New("alerts: nobody to mail")

// RunOnce mails the events written since the last run and answers how
// many mails it queued. The first run of a server only notes where the
// event log is.
func (n *Notifier) RunOnce(ctx context.Context) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.loadLastSent(ctx)
	var cursor int64
	raw, ok, err := n.DB.GetConfig(ctx, cursorKey)
	if err != nil {
		return 0, err
	}
	if ok {
		cursor, _ = strconv.ParseInt(raw, 10, 64)
	} else {
		var maxID *int64
		if err := n.DB.QueryRow(ctx, `SELECT MAX(id) FROM event_log`).Scan(&maxID); err != nil {
			return 0, err
		}
		if maxID != nil {
			cursor = *maxID
		}
		return 0, n.DB.SetConfig(ctx, cursorKey, strconv.FormatInt(cursor, 10))
	}
	rows, err := n.DB.Query(ctx, `SELECT id, at, code, details FROM event_log WHERE id > ? ORDER BY id LIMIT 500`, cursor)
	if err != nil {
		return 0, err
	}
	type ev struct {
		id      int64
		at      time.Time
		code    string
		details map[string]string
	}
	var events []ev
	for rows.Next() {
		var e ev
		var at httpx.Time
		var details string
		if err := rows.Scan(&e.id, &at, &e.code, &details); err != nil {
			rows.Close()
			return 0, err
		}
		e.at = at.Time
		_ = json.Unmarshal([]byte(details), &e.details)
		events = append(events, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(events) == 0 {
		return 0, nil
	}
	s, err := Read(ctx, n.DB)
	if err != nil {
		return 0, err
	}
	interval := time.Duration(s.IntervalMinutes) * time.Minute
	_, ready, err := n.Mail.Ready(ctx, n.DB)
	if err != nil {
		return 0, err
	}
	sent := 0
	var to []Recipient
	for _, e := range events {
		cursor = e.id
		topic := topicOf(e.code)
		if topic == "" || !s.Topics[topic] || !ready {
			continue
		}
		if last, ok := n.lastSent[e.code]; ok && n.now().Sub(last) < interval {
			continue
		}
		if to == nil {
			if to, err = n.Recipients(ctx, s); err != nil {
				return sent, err
			}
		}
		for _, r := range to {
			m, err := n.render(r, e.code, e.details, e.at, false)
			if err != nil {
				return sent, err
			}
			if err := n.Mail.Enqueue(ctx, n.DB, m); err != nil {
				return sent, err
			}
			sent++
		}
		n.lastSent[e.code] = n.now()
	}
	if err := n.DB.SetConfig(ctx, cursorKey, strconv.FormatInt(cursor, 10)); err != nil {
		return sent, err
	}
	if raw, err := json.Marshal(n.lastSent); err == nil {
		_ = n.DB.SetConfig(ctx, lastSentKey, string(raw))
	}
	if sent > 0 {
		n.Mail.Wake()
	}
	return sent, nil
}

// Test queues a test alert to every recipient of the settings and answers
// how many.
func (n *Notifier) Test(ctx context.Context, s Settings) (int, error) {
	if _, ready, err := n.Mail.Ready(ctx, n.DB); err != nil {
		return 0, err
	} else if !ready {
		return 0, ErrNoMail
	}
	to, err := n.Recipients(ctx, s)
	if err != nil {
		return 0, err
	}
	if len(to) == 0 {
		return 0, ErrNoRecipients
	}
	for _, r := range to {
		m, err := n.render(r, "", nil, n.now(), true)
		if err != nil {
			return 0, err
		}
		if err := n.Mail.Enqueue(ctx, n.DB, m); err != nil {
			return 0, err
		}
	}
	n.Mail.Wake()
	return len(to), nil
}

// render writes one alert in the recipient's language.
func (n *Notifier) render(r Recipient, code string, details map[string]string, at time.Time, test bool) (pbxmail.Mail, error) {
	lang := r.Lang
	if lang == "" || !n.I18n.Has(lang) {
		lang = n.DefaultLanguage()
	}
	t := func(key string, vars i18n.Vars) string { return n.I18n.T(lang, key, vars) }
	zone := time.UTC
	if n.Zone != nil && n.Zone() != nil {
		zone = n.Zone()
	}
	if r.Zone != "" {
		if z, err := time.LoadLocation(r.Zone); err == nil {
			zone = z
		}
	}
	var event string
	if test {
		event = t("server.mail.system_alert.test_event", nil)
	} else {
		vars := i18n.Vars{}
		for k, v := range details {
			vars[k] = v
		}
		event = t(eventlog.MessageKey(code), vars)
	}
	greeting := t("server.mail.system_alert.greeting", nil)
	if r.Name != "" {
		greeting = t("server.mail.greeting", i18n.Vars{"name": r.Name})
	}
	c := brandmail.Content{Lang: lang, RTL: lang == "ar", Greeting: greeting,
		Paragraphs: []string{t("server.mail.system_alert.lead", nil), event},
		Facts:      []brandmail.Fact{{Label: t("server.mail.fact_time", nil), Value: at.In(zone).Format("2006-01-02 15:04") + " (" + zone.String() + ")"}},
		Footer:     []string{t("server.mail.system_alert.footer", nil), t("server.mail.footer_auto", nil)},
	}
	if test {
		c.Paragraphs = []string{t("server.mail.system_alert.test_lead", nil)}
	}
	if n.PublicURL != nil && n.PublicURL() != "" {
		c.Button, c.URL = t("server.mail.system_alert.action", nil), strings.TrimSuffix(n.PublicURL(), "/")+"/admin/settings/logs?log=events"
	}
	subject := t("server.mail.system_alert.subject", i18n.Vars{"event": event})
	c.Heading, c.Preheader = t("server.mail.system_alert.heading", nil), event
	text, html, err := brandmail.Render(c)
	if err != nil {
		return pbxmail.Mail{}, fmt.Errorf("render the alert: %w", err)
	}
	return pbxmail.Mail{Kind: MailKind, AccountID: r.AccountID, To: r.Address, Lang: lang, Subject: subject, Text: text, HTML: html}, nil
}

// Run mails new events every 30 seconds until ctx ends.
func (n *Notifier) Run(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		if _, err := n.RunOnce(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("alerts", "WARN: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
