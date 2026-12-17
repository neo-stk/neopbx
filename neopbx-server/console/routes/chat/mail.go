package chat

import (
	"context"
	"crypto/subtle"
	"net/http"
	netmail "net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/humanize"
)

func validAddress(s string) bool {
	a, err := netmail.ParseAddress(s)
	return err == nil && a.Address == s && len(s) <= 254
}

func equalToken(a, b string) bool {
	return b != "" && len(a) == len(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func rtl(code string) bool {
	for _, l := range i18n.Languages {
		if l.Code == code {
			return l.RTL
		}
	}
	return false
}

// MaxTranscriptLines is the most lines a transcript mail shows in its
// HTML part; the text part holds every line.
const MaxTranscriptLines = 400

// mailTranscript queues the conversation's transcript to an address, in
// the language of the request.
func (h *handlers) mailTranscript(r *http.Request, v chat.Viewer, id int64, to string) error {
	ctx := r.Context()
	t, err := h.s.Transcript(ctx, v, id)
	if err != nil {
		return err
	}
	text := t.Text(h.labels(r))
	lang := kit.Lang(r)
	vars := kit.Vars{"title": t.Conversation.Title, "name": v.Name}
	subject := kit.T(r, "server.chat.transcript.subject", vars)
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) > MaxTranscriptLines {
		lines = append(lines[:MaxTranscriptLines], kit.T(r, "server.chat.transcript.cut", nil))
	}
	c := brandmail.Content{Lang: lang, RTL: rtl(lang), Heading: subject, Preheader: kit.T(r, "server.chat.transcript.lead", vars),
		Paragraphs: append([]string{kit.T(r, "server.chat.transcript.lead", vars)}, lines...),
		Footer:     []string{kit.T(r, "server.chat.transcript.footer", nil)}}
	_, html, err := brandmail.Render(c)
	if err != nil {
		return err
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		return h.d.Mail.Enqueue(ctx, tx, pbxmail.Mail{Kind: "chat_transcript", AccountID: v.AccountID, To: to, Lang: lang,
			Subject: subject, Text: kit.T(r, "server.chat.transcript.lead", vars) + "\n\n" + text, HTML: html})
	})
	if err != nil {
		return err
	}
	h.d.Mail.Wake()
	return h.s.AuditExport(ctx, authn.Actor(r), t.Conversation, "mailed", chat.FormatText, to)
}

// digestMailer queues the chat's mails, digests and supervisor notices, in
// each account's language.
type digestMailer struct{ d *kit.Deps }

func (m *digestMailer) Ready(ctx context.Context, q store.Querier) bool {
	if m.d.Mail == nil {
		return false
	}
	_, ready, err := m.d.Mail.Ready(ctx, q)
	return err == nil && ready
}

func (m *digestMailer) Wake() {
	if m.d.Mail != nil {
		m.d.Mail.Wake()
	}
}

func (m *digestMailer) QueueDigest(ctx context.Context, tx *store.Tx, a chat.DigestAccount, items []chat.DigestItem) error {
	lang := m.language(a.Language)
	t := func(key string, vars i18n.Vars) string { return m.d.I18n.T(lang, key, vars) }
	total := 0
	var facts []brandmail.Fact
	for _, it := range items {
		total += it.Unread
		facts = append(facts, brandmail.Fact{Label: it.Title, Value: m.d.I18n.Plural(lang, "server.chat.digest.item", int64(it.Unread),
			i18n.Vars{"count": strconv.Itoa(it.Unread), "name": it.LastAuthor})})
	}
	subject := m.d.I18n.Plural(lang, "server.chat.digest.subject", int64(total), i18n.Vars{"count": strconv.Itoa(total)})
	c := brandmail.Content{Lang: lang, RTL: rtl(lang), Heading: subject, Preheader: t("server.chat.digest.lead", nil),
		Greeting: t("server.mail.greeting", i18n.Vars{"name": a.Name}), Paragraphs: []string{t("server.chat.digest.lead", nil)},
		Facts: facts, Note: []string{t("server.chat.digest.why", nil)}}
	if m.d.Config != nil && m.d.Config.PublicURL != "" {
		c.Button, c.URL, c.LinkHint = t("server.chat.digest.open", nil), strings.TrimRight(m.d.Config.PublicURL, "/")+"/phone/chat", t("server.mail.link_hint", nil)
	}
	text, html, err := brandmail.Render(c)
	if err != nil {
		return err
	}
	return m.d.Mail.Enqueue(ctx, tx, pbxmail.Mail{Kind: "chat_digest", AccountID: a.ID, To: a.Email, Lang: lang, Subject: subject, Text: text, HTML: html})
}

func (m *digestMailer) language(code string) string {
	if code == "" || m.d.I18n == nil || !m.d.I18n.Has(code) {
		return m.d.DefaultLanguage()
	}
	return code
}

// QueueWaitNotice queues the mail that tells a supervisor an SMS
// conversation waits (#516): the number it came in on, the sender's number
// masked, the destination and how long it waits, never a message's text.
// The button opens the conversation, which the supervisor reads under their
// own permissions.
func (m *digestMailer) QueueWaitNotice(ctx context.Context, tx *store.Tx, a chat.NoticeAccount, n chat.WaitNotice) error {
	lang := m.language(a.Language)
	t := func(key string, vars i18n.Vars) string { return m.d.I18n.T(lang, key, vars) }
	h := humanize.ForAccount(humanize.Account{Language: lang, TimeZone: a.TimeZone, Formats: a.Formats, Clock: a.Clock})
	destination := n.Destination
	if destination == "" {
		destination = t("server.mail.chat_waiting.no_destination", nil)
	}
	vars := i18n.Vars{"number": n.Number, "sender": n.Sender, "destination": destination, "waited": h.Duration(n.Waited.Truncate(time.Minute))}
	subject := t("server.mail.chat_waiting.subject", vars)
	lead := t("server.mail.chat_waiting.lead", vars)
	c := brandmail.Content{Lang: lang, RTL: rtl(lang), Heading: subject, Preheader: lead,
		Greeting: t("server.mail.greeting", i18n.Vars{"name": a.Name}), Paragraphs: []string{lead},
		Facts: []brandmail.Fact{
			{Label: t("server.mail.chat_waiting.fact_from", nil), Value: n.Sender},
			{Label: t("server.mail.chat_waiting.fact_number", nil), Value: n.Number},
			{Label: t("server.mail.chat_waiting.fact_destination", nil), Value: destination},
			{Label: t("server.mail.chat_waiting.fact_since", nil), Value: h.DateTimeZone(n.Since)},
		},
		Note: []string{t("server.mail.chat_waiting.why", nil)}}
	if m.d.Config != nil && m.d.Config.PublicURL != "" {
		c.Button, c.LinkHint = t("server.mail.chat_waiting.action", nil), t("server.mail.link_hint", nil)
		c.URL = strings.TrimRight(m.d.Config.PublicURL, "/") + "/phone/chat/manage?c=" + url.QueryEscape(n.ConversationID)
	}
	text, html, err := brandmail.Render(c)
	if err != nil {
		return err
	}
	return m.d.Mail.Enqueue(ctx, tx, pbxmail.Mail{Kind: "chat_waiting", AccountID: a.ID, To: a.Email, Lang: lang, Subject: subject, Text: text, HTML: html})
}
