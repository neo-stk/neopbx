package voicemail

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/static"
)

// realMailer makes the service queue its mails as the server does, with links
// to pbx.example.com, and returns what reads the queued ones.
func (h *harness) realMailer() (queued func() []string) {
	h.t.Helper()
	sealer, err := auth.NewSealer(strings.Repeat("s", 32))
	if err != nil {
		h.t.Fatal(err)
	}
	files, err := static.Files("")
	if err != nil {
		h.t.Fatal(err)
	}
	bundle := i18n.New(static.Sub(files, "lang"))
	if err := bundle.Load(); err != nil {
		h.t.Fatal(err)
	}
	if err := pbxmail.Store(h.ctx, h.db, signinproof.ForTest(), sealer, pbxmail.Settings{Host: "mail.example.com", Port: 587,
		Security: "starttls", FromAddress: "pbx@example.com"}, time.Now()); err != nil {
		h.t.Fatal(err)
	}
	h.svc.SetMailer(&MailSender{Mail: pbxmail.New(pbxmail.Options{Store: h.db, Sealer: sealer, Transport: &pbxmail.Sink{Dir: h.t.TempDir()}}), I18n: bundle,
		BaseURL: func(context.Context) string { return "https://pbx.example.com" }})
	return func() []string {
		h.t.Helper()
		rows, err := h.db.Query(h.ctx, `SELECT body FROM mail_queue ORDER BY id`)
		if err != nil {
			h.t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var b string
			if err := rows.Scan(&b); err != nil {
				h.t.Fatal(err)
			}
			if b, err = sealer.Open(b); err != nil {
				h.t.Fatal(err)
			}
			out = append(out, b)
		}
		return out
	}
}

// A box that deletes what it mailed keeps a message whose recording is too
// large for the mail, and the mail links to it.
func TestAMessageTooLargeForItsMailStays(t *testing.T) {
	for _, transcript := range []bool{false, true} {
		h := newHarness(t)
		queued := h.realMailer()
		h.svc.SetTranscriber(&fakeTranscriber{on: transcript})
		_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
		bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
		address, delivery := "bob@example.com", DeliveryAttachDelete
		h.patch(h.box(bob), Patch{MailAddress: &address, Delivery: &delivery})
		h.setSettings(func(s *Settings) { s.AttachMaxBytes = 1000 })
		m := h.leaveMessage(bob, a1)
		if transcript {
			if err := h.svc.FinishTranscript(h.ctx, m.ID, "Hello Bob.", TranscriptDone); err != nil {
				t.Fatal(err)
			}
		}
		if n := len(h.messages(h.box(bob))); n != 1 || !h.fileExists(m.file) {
			t.Errorf("transcript %v: %d messages in the box, the file is there: %v", transcript, n, h.fileExists(m.file))
		}
		if q := queued(); len(q) != 1 || !strings.Contains(q[0], "/phone/voicemail/manage?message="+idText(m.ID)) {
			t.Errorf("transcript %v: mails %q", transcript, q)
		}
	}
}

// A recording that cannot be read when the transcript is done holds up no
// mail, and its message stays.
func TestTheMailGoesWithoutARecordingThatCannotBeRead(t *testing.T) {
	for _, delivery := range []string{DeliveryNotify, DeliveryAttach, DeliveryAttachDelete} {
		h := newHarness(t)
		queued := h.realMailer()
		h.svc.SetTranscriber(&fakeTranscriber{on: true})
		_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
		bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
		address := "bob@example.com"
		h.patch(h.box(bob), Patch{MailAddress: &address, Delivery: &delivery})
		m := h.leaveMessage(bob, a1)
		p, err := h.svc.mediaPath(m.file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if err := h.svc.FinishTranscript(h.ctx, m.ID, "Hello Bob.", TranscriptDone); err != nil {
			t.Fatal(err)
		}
		if q := queued(); len(q) != 1 || !strings.Contains(q[0], "Hello Bob.") || strings.Contains(q[0], "audio/wav") {
			t.Errorf("%s: mails %q", delivery, q)
		}
		if n := len(h.messages(h.box(bob))); n != 1 {
			t.Errorf("%s: %d messages in the box", delivery, n)
		}
	}
}

// Without a public address the footer has no line that names it.
func TestTheMailOfAServerWithoutAnAddressNamesNone(t *testing.T) {
	h := newHarness(t)
	h.realMailer()
	ms := h.svc.mailer.(*MailSender)
	for base, want := range map[string]bool{"": false, "https://pbx.example.com": true} {
		m, err := ms.render(recipient{address: "bob@example.com"}, Box{Name: "Bob Example"}, Message{}, nil, base, false, false)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(m.Text, "Sent by NeoPBX at"); got != want {
			t.Errorf("address %q, the footer names it: %v\n%s", base, got, m.Text)
		}
	}
}
