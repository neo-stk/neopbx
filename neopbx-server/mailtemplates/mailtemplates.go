// Package mailtemplates lets admins change the texts of the mails the
// server sends, per mail and language (docs/system.md). Every mail is
// written from the keys server.mail.* of the language files and laid out by
// console/brandmail; this package keeps changed texts for those keys and
// hands them to the language bundle, which then uses them in place of the
// file's text for that language. The layout stays one for every mail.
//
// A template is a group of keys: server.mail.<template>.* for one mail,
// "common" for the keys directly under server.mail (greeting, footers, the
// labels of facts) that every mail shares. A changed text may use only the
// {variables} its default text uses, so a mail never shows a placeholder
// that nothing fills.
//
// The mails of signing in (password reset, invitation, confirmation,
// security notices, and the texts every mail shares) carry no link of their
// own (decision P148a): the server puts in the one link such a mail has,
// to its own address. A text with a web or mail address, a host name or a
// link is refused at save, whoever saves it, and a text saved before is not
// used.
package mailtemplates

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Prefix is the part of every key a template holds.
const Prefix = "server.mail."

// Common is the template of the keys every mail shares.
const Common = "common"

// MaxText is the longest text an admin may set, in characters.
const MaxText = 2000

// configKey is the server_config row of a language's changed texts.
func configKey(lang string) string { return "mailtemplates." + lang }

var placeholder = regexp.MustCompile(`\{([a-z_]+)\}`)

// notSignIn are the templates whose mails have nothing to do with signing
// in. Every other template, those added later included, is a sign-in
// mail's.
var notSignIn = []string{"backup_failed", "fax_failed", "fax_forwarded", "fax_mail_refused", "fax_received", "fax_sent",
	"live_chat", "recording_storage", "system_alert", "test", "voicemail", "voicemail_quota"}

// SignIn reports whether the template's texts go into the mails of
// signing in (decision P148a); "common" does, as every mail uses it.
func SignIn(name string) bool { return !slices.Contains(notSignIn, name) }

// templateOf is the template a key belongs to.
func templateOf(key string) string {
	rest, _ := strings.CutPrefix(key, Prefix)
	if group, _, ok := strings.Cut(rest, "."); ok {
		return group
	}
	return Common
}

// link finds what a mail program shows as a link: a scheme with //, the
// schemes that open a program without one, www., an address with @, a
// host name (labels with a top-level name of two letters or more) and an
// IP address.
var link = regexp.MustCompile(`(?i)[a-z][a-z0-9+.\-]*://|\b(?:mailto|tel|sms|sip|sips|callto|xmpp|javascript|data|file|ftp):|\bwww\.|[\p{L}\p{N}._%+\-]@[\p{L}\p{N}\-]|[\p{L}\p{N}\-]+\.[\p{L}\p{N}\-]*\p{L}[\p{L}\-]*\p{L}|\b\d{1,3}(?:\.\d{1,3}){3}\b|\[[0-9a-f:]*:[0-9a-f:]*\]`)

// HasLink reports whether a text carries a link of its own. The server's
// {placeholders} are not links. Invisible format characters (a zero-width
// space, a soft hyphen) are dropped first, and a full-width or ideographic
// dot between Latin letters or digits reads as ".", as browsers take it, so
// "elsewhere\u200b.example" counts as the address it shows.
func HasLink(text string) bool {
	return link.MatchString(placeholder.ReplaceAllString(plain(text), " "))
}

// plain drops invisible format characters and maps look-alike dots inside
// a Latin word to ".". A sentence's ideographic full stop stays.
func plain(text string) string {
	rs := make([]rune, 0, len(text))
	for _, r := range text {
		if !unicode.Is(unicode.Cf, r) {
			rs = append(rs, r)
		}
	}
	latin := func(r rune) bool { return r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-') }
	for i, r := range rs {
		if (r == '\uFF0E' || r == '\u3002' || r == '\uFF61') && i > 0 && i < len(rs)-1 && latin(rs[i-1]) && latin(rs[i+1]) {
			rs[i] = '.'
		}
	}
	return string(rs)
}

// Variables are the {names} a text uses, sorted, each once.
func Variables(text string) []string {
	var out []string
	for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	sort.Strings(out)
	return out
}

// Template is a mail with its keys.
type Template struct {
	Name string
	Keys []string
}

// Templates lists the templates of the bundle's English file, sorted, with
// "common" first.
func Templates(b *i18n.Bundle) []Template {
	by := map[string][]string{}
	for _, key := range b.Keys(i18n.Fallback) {
		rest, ok := strings.CutPrefix(key, Prefix)
		if !ok || i18n.PluralForm(key) {
			continue
		}
		name := Common
		if group, _, ok := strings.Cut(rest, "."); ok {
			name = group
		}
		by[name] = append(by[name], key)
	}
	out := make([]Template, 0, len(by))
	for name, keys := range by {
		sort.Strings(keys)
		out = append(out, Template{Name: name, Keys: keys})
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Name == Common) != (out[j].Name == Common) {
			return out[i].Name == Common
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Find is the template of a name.
func Find(b *i18n.Bundle, name string) (Template, bool) {
	for _, t := range Templates(b) {
		if t.Name == name {
			return t, true
		}
	}
	return Template{}, false
}

// Changed reads the changed texts of a language. A sign-in mail's text
// with a link, saved before the rule, is left out: the mail uses its
// default, and the next save drops it.
func Changed(ctx context.Context, db *store.DB, lang string) (map[string]string, error) {
	out := map[string]string{}
	raw, ok, err := db.GetConfig(ctx, configKey(lang))
	if err != nil || !ok {
		return out, err
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return map[string]string{}, nil
	}
	for key, text := range out {
		if SignIn(templateOf(key)) && HasLink(text) {
			delete(out, key)
		}
	}
	return out, nil
}

// Load hands every language's changed texts to the bundle.
func Load(ctx context.Context, db *store.DB, b *i18n.Bundle) error {
	for _, l := range b.Loaded() {
		changed, err := Changed(ctx, db, l.Code)
		if err != nil {
			return err
		}
		b.SetOverrides(l.Code, changed)
	}
	return nil
}

// ErrText names a key whose text does not check, and why: "unknown",
// "too_long", "variables", "link".
type ErrText struct {
	Key, Reason string
	// Allowed are the variables the key may use (Reason "variables").
	Allowed []string
}

func (e *ErrText) Error() string { return "mailtemplates: " + e.Key + ": " + e.Reason }

// ErrLanguage is the error of a language the server does not have.
var ErrLanguage = errors.New("mailtemplates: unknown language")

// Default is the text of a key in a language's file, the English one when
// that file lacks it.
func Default(b *i18n.Bundle, lang, key string) string {
	if text, ok := b.FileText(lang, key); ok {
		return text
	}
	text, _ := b.FileText(i18n.Fallback, key)
	return text
}

// Check reads texts for a template's keys: each key must be the
// template's, at most MaxText characters, use only the variables of its
// default text, and in a sign-in mail carry no link. An empty text means
// "back to the default".
func Check(b *i18n.Bundle, t Template, lang string, texts map[string]string) error {
	if !b.Has(lang) {
		return ErrLanguage
	}
	for key, text := range texts {
		if !slices.Contains(t.Keys, key) {
			return &ErrText{Key: key, Reason: "unknown"}
		}
		if utf8.RuneCountInString(text) > MaxText || strings.ContainsRune(text, 0) {
			return &ErrText{Key: key, Reason: "too_long"}
		}
		if SignIn(t.Name) && HasLink(text) {
			return &ErrText{Key: key, Reason: "link"}
		}
		allowed := Variables(Default(b, lang, key))
		for _, en := range Variables(Default(b, i18n.Fallback, key)) {
			if !slices.Contains(allowed, en) {
				allowed = append(allowed, en)
			}
		}
		sort.Strings(allowed)
		for _, v := range Variables(text) {
			if !slices.Contains(allowed, v) {
				return &ErrText{Key: key, Reason: "variables", Allowed: allowed}
			}
		}
	}
	return nil
}

// Save changes a template's texts in one language on q: a text replaces
// the key's, an empty one takes the change back. It answers the language's
// changed texts after the save; the caller hands them to the bundle after
// the commit.
func Save(ctx context.Context, q store.Querier, current map[string]string, texts map[string]string, lang string, now time.Time) (map[string]string, error) {
	next := map[string]string{}
	for k, v := range current {
		next[k] = v
	}
	for k, v := range texts {
		if strings.TrimSpace(v) == "" {
			delete(next, k)
			continue
		}
		next[k] = v
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return nil, err
	}
	_, err = q.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		configKey(lang), string(raw), store.TimeValue(now))
	return next, err
}

// sample are the values of the variables in a preview: the invented sample
// company Fernhill IT, numbers from the range for made-up numbers.
var sample = map[string]string{
	"name": "Mia", "username": "mia.weber", "caller": "+49 30 23125101", "box": "Sales", "length": "0:42",
	"from": "+49 30 23125102", "to": "+49 30 23125103", "reason": "busy", "time": "2026-12-06 09:30",
	"url": "https://pbx.fernhill-it.example", "count": "3", "source": "SIP", "attempts": "12",
	"percent": "82", "used_mib": "820", "quota_mib": "1000", "event": "The trunk Fernhill SIP is down.",
	"host": "pbx.fernhill-it.example", "version": "1.2.0", "address": "203.0.113.7",
	"email": "mia.weber@fernhill-it.example", "provider": "Fernhill Login", "admin": "Olivia Berg", "subject": "Order 4711",
	"setting": "directory connection",
}

// Sample is a variable's value in a preview.
func Sample(name string) string {
	if v, ok := sample[name]; ok {
		return v
	}
	return name
}

// Preview is a template laid out with sample values.
type Preview struct {
	Subject, Text, HTML string
}

// Render lays a template out as the mails do: its subject as the heading,
// the greeting, its other texts as paragraphs, an action as the button,
// and the footer. texts are changes that are not saved yet; the rest comes
// from the bundle, saved changes included.
func Render(b *i18n.Bundle, t Template, lang string, texts map[string]string) (Preview, error) {
	text := func(key string) string {
		if v, ok := texts[key]; ok && strings.TrimSpace(v) != "" {
			return v
		}
		return b.T(lang, key, nil)
	}
	fill := func(s string) string {
		return placeholder.ReplaceAllStringFunc(s, func(m string) string { return Sample(m[1 : len(m)-1]) })
	}
	c := brandmail.Content{Lang: lang, RTL: lang == "ar",
		Greeting: fill(text(Prefix + "greeting")),
		Footer:   []string{fill(text(Prefix + "footer_auto"))}}
	subject := ""
	for _, key := range t.Keys {
		leaf := key[strings.LastIndex(key, ".")+1:]
		v := fill(text(key))
		switch {
		case t.Name == Common:
			c.Paragraphs = append(c.Paragraphs, v)
		case strings.HasPrefix(leaf, "subject"):
			if subject == "" {
				subject = v
			}
		case leaf == "action":
			c.Button, c.URL = v, Sample("url")
		case strings.HasPrefix(leaf, "fact"):
			c.Facts = append(c.Facts, brandmail.Fact{Label: v, Value: Sample(leaf)})
		case leaf == "greeting":
			c.Greeting = v
		default:
			c.Paragraphs = append(c.Paragraphs, v)
		}
	}
	if subject == "" {
		subject = t.Name
	}
	c.Heading, c.Preheader = subject, subject
	plain, html, err := brandmail.Render(c)
	if err != nil {
		return Preview{}, err
	}
	return Preview{Subject: subject, Text: plain, HTML: html}, nil
}
