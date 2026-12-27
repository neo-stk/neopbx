package onsite

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// MailKind is the kind of the notices in the mail queue.
const MailKind = "emergency_notice"

// NoticeOf is the notice of an emergency call as the engine tells of it
// (engine.Config.EmergencyDialled).
func NoticeOf(d engine.EmergencyDial) Notice {
	device, _ := strconv.ParseInt(d.DeviceID, 10, 64)
	return Notice{CallID: d.CallID, Number: d.Number, ExtensionID: d.ExtensionID, DeviceID: device, Callback: d.CallerID, At: d.At}
}

// Teller writes and says what a notice says.
type Teller struct {
	DB   *store.DB
	I18n *i18n.Bundle
	// Language is the server's language: the people on site share one chat.
	Language func() string
	// Zone is the server's time zone.
	Zone func() *time.Location
	// Plan writes the number to call back as people here read it.
	Plan func(ctx context.Context) *numbering.Plan
	// Post writes into a group chat (chat.Service.PostNotice).
	Post func(ctx context.Context, id int64, title string, accounts []int64, text string) (int64, error)
	Mail *mail.Service
	// Ring calls an extension and runs the application on the device that
	// answers (engine.MakeCall).
	Ring func(ctx context.Context, req engine.CallRequest) (string, error)
	// Player speaks to an extension.
	Player func(ctx context.Context, extensionID string) prompts.Player

	// chats has one message at a time look for its place's chat and make it
	// when there is none, so two first ones make one.
	chats sync.Mutex
}

func (t *Teller) text(key string, vars i18n.Vars) string {
	return t.I18n.T(t.Language(), "server.emergency_notice."+key, vars)
}

// facts are the lines of a notice: when, from which phone, where, and the
// number to call back.
func (t *Teller) facts(ctx context.Context, n Notice) []brandmail.Fact {
	zone := time.UTC
	if t.Zone != nil && t.Zone() != nil {
		zone = t.Zone()
	}
	out := []brandmail.Fact{{Label: t.I18n.T(t.Language(), "server.mail.fact_time", nil), Value: n.At.In(zone).Format("2006-01-02 15:04") + " (" + zone.String() + ")"}}
	add := func(label string, parts ...string) {
		var said []string
		for _, p := range parts {
			if p != "" {
				said = append(said, p)
			}
		}
		if len(said) > 0 {
			out = append(out, brandmail.Fact{Label: label, Value: strings.Join(said, ", ")})
		}
	}
	add(t.text("phone", nil), n.Device)
	var floor, room string
	if n.Location.Floor != "" {
		floor = t.text("floor", i18n.Vars{"floor": n.Location.Floor})
	}
	if n.Location.Room != "" {
		room = t.text("room", i18n.Vars{"room": n.Location.Room})
	}
	unknown := ""
	switch {
	case n.Location.HasAddress():
	case n.Roams:
		unknown = t.text("roams", nil)
	default:
		unknown = t.text("unknown", nil)
	}
	add(t.text("place", nil), n.SiteName, floor, room, n.Location.String(), unknown)
	callback := n.Callback
	if t.Plan != nil && callback != "" {
		if p := t.Plan(ctx); p != nil {
			callback = p.Format(callback, numbering.FormatNational)
		}
	}
	add(t.text("callback", nil), callback)
	return out
}

// who is the person as people know them: "Ada Lang (201)".
func who(n Notice) string {
	switch {
	case n.Name == "":
		return n.Extension
	case n.Extension == "":
		return n.Name
	}
	return n.Name + " (" + n.Extension + ")"
}

// Message writes the notice into the chat of the place's people.
func (t *Teller) Message(ctx context.Context, people []string, n Notice) error {
	accounts, err := accountsOf(ctx, t.DB, people)
	if err != nil || len(accounts) == 0 {
		return err
	}
	t.chats.Lock()
	defer t.chats.Unlock()
	places, err := Read(ctx, t.DB)
	if err != nil {
		return err
	}
	lines := []string{t.text("lead", i18n.Vars{"who": who(n), "number": n.Number})}
	for _, f := range t.facts(ctx, n) {
		lines = append(lines, f.Label+": "+f.Value)
	}
	had := places.Of(n.Site).Chat
	chat, err := t.Post(ctx, had, t.text("title", nil), accounts, strings.Join(lines, "\n"))
	if err != nil || chat == had {
		return err
	}
	return SaveChat(ctx, t.DB, n.Site, chat)
}

// SendMail queues the notice for an address.
func (t *Teller) SendMail(ctx context.Context, address string, n Notice) error {
	lang := t.Language()
	vars := i18n.Vars{"who": who(n), "number": n.Number}
	subject, lead := t.text("subject", vars), t.text("lead", vars)
	text, html, err := brandmail.Render(brandmail.Content{Lang: lang, RTL: lang == "ar", Heading: subject, Preheader: lead,
		Paragraphs: []string{lead}, Facts: t.facts(ctx, n),
		Footer: []string{t.text("footer", nil), t.I18n.T(lang, "server.mail.footer_auto", nil)}})
	if err != nil {
		return err
	}
	if err := t.Mail.Enqueue(ctx, t.DB, mail.Mail{Kind: MailKind, To: address, Lang: lang, Subject: subject, Text: text, HTML: html}); err != nil {
		return err
	}
	t.Mail.Wake()
	return nil
}

// Call rings a person and says from which extension the call came, twice. The
// phone shows that extension. Somebody who is on an emergency call themselves
// is left alone: they get the message.
func (t *Teller) Call(ctx context.Context, extensionID string, n Notice, rang func()) error {
	said := prompts.Say("general.emergency_notice", map[string]prompts.Value{"extension": prompts.Digits(n.Extension)})
	_, err := t.Ring(ctx, engine.CallRequest{ExtensionID: extensionID, Number: n.Extension, Notice: true, Rang: rang,
		Then: t.Player(ctx, extensionID).Announce(said, said)})
	if errors.Is(err, engine.ErrInEmergencyCall) {
		return nil
	}
	return err
}

// Ways are the three ways a Teller tells people.
func (t *Teller) Ways() Ways { return Ways{Call: t.Call, Message: t.Message, Mail: t.SendMail} }
