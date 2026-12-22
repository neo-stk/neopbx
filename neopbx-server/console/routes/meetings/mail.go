package meetings

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
)

// mailKind names invitations in the mail queue.
const mailKind = "meeting_invitation"

// invitation builds the calendar invitation of a scheduled meeting in a
// language, with links on the console address base. withPasscode puts the
// passcode into the text; the public file behind the meeting's link leaves
// it out.
func (h *handlers) invitation(ctx context.Context, base string, m *meetings.Meeting, lang string, withPasscode bool) meetings.Invitation {
	t := func(key string, vars i18n.Vars) string { return h.d.I18n.T(lang, key, vars) }
	url := h.d.ConsoleURL(base, "/meet/"+m.Link)
	lines := []string{t("server.meetings.invite.join", i18n.Vars{"url": url}), t("server.meetings.invite.number", i18n.Vars{"number": m.Number})}
	passcode := ""
	if withPasscode {
		passcode = h.svc.PasscodeOf(m)
		if passcode != "" {
			lines = append(lines, t("server.meetings.invite.passcode", i18n.Vars{"passcode": passcode}))
		}
	}
	dial := h.svc.DialInNumber(ctx)
	if dial != "" && h.svc.Settings().DialIn {
		lines = append(lines, t("server.meetings.invite.dial_in", i18n.Vars{"number": dial}))
	}
	if m.Description != "" {
		lines = append([]string{m.Description, ""}, lines...)
	}
	inv := meetings.Invitation{Meeting: m, URL: url, Passcode: passcode, DialIn: dial, Description: strings.Join(lines, "\n"),
		Sequence: m.UpdatedAt.Unix() - m.CreatedAt.Unix(), Now: h.now()}
	if m.Organiser != nil {
		inv.OrganiserName = m.Organiser.Name
		var email string
		_ = h.d.Store.QueryRow(ctx, `SELECT email FROM accounts WHERE id = ?`, m.OrganiserID()).Scan(&email)
		inv.OrganiserEmail = email
	}
	return inv
}

func writeICS(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8; method=REQUEST")
	w.Header().Set("Content-Disposition", `attachment; filename="meeting.ics"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (h *handlers) ics(w http.ResponseWriter, r *http.Request) {
	m, ok := h.meeting(w, r)
	if !ok {
		return
	}
	if m.Kind != meetings.KindScheduled {
		fail(w, r, "", meetings.ErrKindInvalid)
		return
	}
	writeICS(w, meetings.ICS(h.invitation(r.Context(), h.base(r), m, kit.Lang(r), viewer(r).MayEdit(m))))
}

func (h *handlers) meetICS(w http.ResponseWriter, r *http.Request) {
	m, err := meetings.ByLink(r.Context(), h.d.Store, r.PathValue("link"))
	if err != nil {
		fail(w, r, "", err)
		return
	}
	if m.Kind != meetings.KindScheduled {
		fail(w, r, "", meetings.ErrKindInvalid)
		return
	}
	writeICS(w, meetings.ICS(h.invitation(r.Context(), h.base(r), m, kit.Lang(r), false)))
}

type inviteInput struct {
	// Emails names the invitees to mail; empty mails every invitee.
	Emails []string `json:"emails"`
}

// Invited answers how many invitations went into the mail queue.
type Invited struct {
	Sent int `json:"sent"`
}

func (h *handlers) invite(w http.ResponseWriter, r *http.Request) {
	m, ok := h.running(w, r)
	if !ok {
		return
	}
	var in inviteInput
	if !kit.BindOptional(w, r, &in) {
		return
	}
	if m.Kind != meetings.KindScheduled {
		fail(w, r, "", meetings.ErrKindInvalid)
		return
	}
	if h.d.Mail == nil {
		fail(w, r, "", meetings.ErrMailOff)
		return
	}
	if _, ready, err := h.d.Mail.Ready(r.Context(), nil); err != nil || !ready {
		fail(w, r, "", meetings.ErrMailOff)
		return
	}
	// Links in mails use the console address an admin set, never the
	// request's Host (decision P34).
	base := h.publicURL(r)
	if base == "" {
		fail(w, r, "", meetings.ErrInvitationsNeedAddress)
		return
	}
	want := map[string]bool{}
	for _, e := range in.Emails {
		want[strings.ToLower(strings.TrimSpace(e))] = true
	}
	var to []meetings.Invitee
	for _, i := range m.Invitees {
		if len(want) == 0 || want[i.Email] {
			to = append(to, i)
		}
	}
	if len(to) == 0 {
		fail(w, r, "", meetings.ErrNoInvitees)
		return
	}
	lang := h.d.DefaultLanguage()
	var emails []string
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		for _, i := range to {
			mail, err := h.inviteMail(r, base, m, i, lang)
			if err != nil {
				return err
			}
			if err := h.d.Mail.Enqueue(r.Context(), tx, mail); err != nil {
				return err
			}
			emails = append(emails, i.Email)
		}
		if err := meetings.MarkInvited(r.Context(), tx, m.RowID(), emails, h.now()); err != nil {
			return err
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "meeting.invitations_sent", TargetType: "meeting",
			TargetID: m.ID, DepartmentID: m.Department(), Details: map[string]any{"count": len(emails)}})
	})
	if err != nil {
		fail(w, r, "send invitations", err)
		return
	}
	h.d.Mail.Wake()
	kit.OK(w, r, Invited{Sent: len(emails)})
}

// inviteMail is the invitation of one invitee: when, the link, the
// meeting number and passcode, and the calendar file, attached and by
// link.
func (h *handlers) inviteMail(r *http.Request, base string, m *meetings.Meeting, i meetings.Invitee, lang string) (pbxmail.Mail, error) {
	t := func(key string, vars i18n.Vars) string { return h.d.I18n.T(lang, key, vars) }
	zone := time.UTC
	if m.TimeZone != "" {
		if z, err := time.LoadLocation(m.TimeZone); err == nil {
			zone = z
		}
	} else if h.d.Config != nil && h.d.Config.TimeZone != nil {
		zone = h.d.Config.TimeZone
	}
	organiser := ""
	if m.Organiser != nil {
		organiser = m.Organiser.Name
	}
	url := h.d.ConsoleURL(base, "/meet/"+m.Link)
	greeting := t("server.meetings.invite.greeting_anonymous", nil)
	if i.Name != "" {
		greeting = t("server.mail.greeting", i18n.Vars{"name": i.Name})
	}
	c := brandmail.Content{Lang: lang, RTL: lang == "ar", Greeting: greeting,
		Paragraphs: []string{t("server.meetings.invite.lead", i18n.Vars{"organiser": organiser, "title": m.Title})},
		Facts: []brandmail.Fact{
			{Label: t("server.meetings.invite.when", nil), Value: m.StartsAt.In(zone).Format("2006-01-02 15:04") + " - " + m.EndsAt.In(zone).Format("15:04") + " (" + zone.String() + ")"},
			{Label: t("server.meetings.invite.meeting_number", nil), Value: m.Number},
		},
		Button: t("server.meetings.invite.action", nil), URL: url, LinkHint: t("server.meetings.invite.link_hint", nil),
		Note:   []string{t("server.meetings.invite.calendar", i18n.Vars{"url": base + "/api/meet/" + m.Link + "/invitation.ics"})},
		Footer: []string{t("server.mail.footer_auto", nil)},
	}
	if pass := h.svc.PasscodeOf(m); pass != "" {
		c.Facts = append(c.Facts, brandmail.Fact{Label: t("server.meetings.invite.passcode_label", nil), Value: pass})
	}
	if dial := h.svc.DialInNumber(r.Context()); dial != "" && h.svc.Settings().DialIn {
		c.Facts = append(c.Facts, brandmail.Fact{Label: t("server.meetings.invite.dial_in_label", nil), Value: dial})
	}
	subject := t("server.meetings.invite.subject", i18n.Vars{"title": m.Title})
	c.Heading, c.Preheader = subject, c.Paragraphs[0]
	text, html, err := brandmail.Render(c)
	if err != nil {
		return pbxmail.Mail{}, err
	}
	// The calendar file goes along, so a mail program offers to add it.
	ics := meetings.ICS(h.invitation(r.Context(), base, m, lang, true))
	return pbxmail.Mail{Kind: mailKind, To: i.Email, Lang: lang, Subject: subject, Text: text, HTML: html,
		Attachments: []pbxmail.Attachment{{Name: "meeting.ics", ContentType: "text/calendar", Data: ics}}}, nil
}
