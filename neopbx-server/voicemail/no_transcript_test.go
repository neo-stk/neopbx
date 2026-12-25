package voicemail

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// A message of a call that may be the emergency service calling back, or
// of a help line, gets no transcript, and its mail does not wait for one
// (#2843). Neither does one whose number could not be checked. A copy in another mailbox keeps that.
func TestAMessageOfACallBackOrAHelpLineGetsNoTranscript(t *testing.T) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	const did, unread = "+493023125002", "the countries cannot be read"
	for _, tc := range []struct {
		name, number string
		emergency    time.Duration
		never        bool
	}{
		{"an ordinary caller", "03023125017", 0, false},
		{"within the hour after an emergency call", "03023125017", 10 * time.Minute, true},
		{"longer after an emergency call", "03023125017", 2 * time.Hour, false},
		{"a help line", "116123", 0, true},
		{unread, "03023125017", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			routing := &engine.Routing{Plan: plan, Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true,
				Numbers: []string{did}, InboundFormat: numbering.FormatNational, InboundSource: "request_uri"}}, DIDs: map[string]engine.DID{}}
			h := newHarnessWith(t, func(c *engine.Config) {
				c.Routing = engine.StaticRouting{R: routing}
				if tc.emergency > 0 {
					_ = c.Journal.Save(t.Context(), engine.CallRecord{ID: "e1", Emergency: true, DepartmentID: "1", TrunkID: "1", CallerIDPresented: did,
						StartedAt: start.Add(-tc.emergency - time.Minute), EndedAt: start.Add(-tc.emergency)})
				}
			})
			mailer, tr := &fakeMailer{}, &fakeTranscriber{on: true}
			h.svc.SetMailer(mailer)
			h.svc.SetTranscriber(tr)
			bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
			eve, _ := h.extension("203", "Eve Example", "e1", fake.Behaviour{})
			routing.DIDs[did] = engine.DID{Number: did, TrunkID: "1", DepartmentID: "1", Destination: engine.Ref{Kind: engine.DestinationExtension, ID: idText(bob.id)}}
			if tc.name == unread {
				if _, err := h.db.Exec(h.ctx, `ALTER TABLE sites RENAME TO sites_away`); err != nil {
					t.Fatal(err)
				}
			}
			carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
			carrier.CallIn("03023125002", asterisk.Party{Number: tc.number}, nil)
			h.advance(40 * time.Second)
			carrier.HangUp()
			h.until("the message", func() bool { return len(h.messages(h.box(bob))) == 1 })
			m := h.messages(h.box(bob))[0]
			if m.NoTranscript != tc.never || (m.TranscriptStatus == TranscriptNone) != tc.never || (len(mailer.mails()) == 1) != tc.never {
				t.Fatalf("never %v, state %q, %d mails", m.NoTranscript, m.TranscriptStatus, len(mailer.mails()))
			}
			tx(t, h, func(tx txT) error {
				c, _, err := h.svc.CopyMessage(h.ctx, tx, m, toneWAV(time.Second), h.box(eve), start)
				if err != nil {
					return err
				}
				got, err := GetMessage(h.ctx, tx, c.ID)
				if got.NoTranscript != tc.never {
					t.Errorf("the copy has %v", got.NoTranscript)
				}
				return err
			})
		})
	}
}
