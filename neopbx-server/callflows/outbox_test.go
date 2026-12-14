package callflows

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

func TestAFlowCannotTextBeforeItsLimitsAreReady(t *testing.T) {
	harness := newHarness(t, messagesFlow().Document)
	messages := &fakeMessages{}
	harness.rt.SetOutbox(nil)
	harness.rt.SetMessages(messages)
	harness.callIn()
	harness.advance(5 * time.Second)
	if harness.ports() != "start.next sms.failed" || len(messages.texts) != 0 {
		t.Fatalf("ports %s, sent %d texts without limits", harness.ports(), len(messages.texts))
	}
	for _, segment := range harness.record("c1").Segments {
		if segment.Kind == SegmentMessage && segment.Result == "refused" && segment.Detail == "sms:error" {
			harness.clean()
			return
		}
	}
	t.Fatal("the call record does not show the refused text")
}

// outboxFixture is a store with three flows: two in the first
// department, one in a second, and the outbox over it on a clock the test
// moves.
type outboxFixture struct {
	db             *store.DB
	box            *MessageLimits
	now            time.Time
	first, second  int64
	a, a2, b       int64
	countriesFirst []string
}

func newOutboxFixture(t *testing.T, db *store.DB) *outboxFixture {
	t.Helper()
	ctx := context.Background()
	f := &outboxFixture{db: db, now: time.Date(2027, 3, 3, 10, 0, 0, 0, time.UTC)}
	var err error
	if f.first, err = access.DefaultDepartment(ctx, db); err != nil {
		t.Fatal(err)
	}
	s, err := New(db, "0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		if f.second, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Fernhill Support", Language: "en",
			TimeZone: "Europe/Berlin"}); err != nil {
			return err
		}
		for _, x := range []struct {
			id     *int64
			number string
			dept   int64
		}{{&f.a, "700", f.first}, {&f.a2, "701", f.first}, {&f.b, "702", f.second}} {
			if *x.id, err = s.Create(ctx, tx, Flow{Number: x.number, DepartmentID: x.dept, Name: "Flow " + x.number}, NewDocument(), "owner"); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.box = &MessageLimits{DB: db, Now: func() time.Time { return f.now }, Countries: func(dept int64) []string {
		if dept == f.second {
			return []string{"44"}
		}
		return f.countriesFirst
	}}
	return f
}

func (f *outboxFixture) admit(t *testing.T, flow int64, kind, to string) string {
	t.Helper()
	dept := f.first
	if flow == f.b {
		dept = f.second
	}
	why, err := f.box.Admit(context.Background(), OutMessage{FlowID: flow, DepartmentID: dept, Kind: kind, To: to, CallID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	return why
}

// A flow texts only what its department may text (P99): a mobile number
// of the server's country, or abroad only a country the department's call
// limits name, never a premium, landline, emergency or blocked number,
// whatever the caller typed.
func TestAFlowTextsOnlyNumbersItsDepartmentMayText(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newOutboxFixture(t, db)
		ctx := context.Background()
		cs, err := calling.New(db, "0123456789abcdef0123456789abcdef")
		if err != nil {
			t.Fatal(err)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			// One blocked number of the first department, one range the
			// whole server refuses
			if _, err := cs.CreateBlockedNumber(ctx, tx, calling.BlockedNumber{DepartmentID: &f.first,
				Pattern: "+4915199999999", Direction: calling.BlockOutbound, Note: "harassment"}); err != nil {
				return err
			}
			_, err := cs.CreateRefusedRange(ctx, tx, calling.RefusedRange{Prefix: "+49176", Note: "a test range"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name, to string
			flow     int64
			want     string
		}{
			{"a German mobile", "+4915112345678", f.a, ""},
			{"a German mobile as dialled", "015112345678", f.a, ""},
			{"a premium number", "+499001234567", f.a, RefusedBarred},
			{"a premium number as dialled", "09001234567", f.a, RefusedBarred},
			{"a mass traffic number", "+491371234567", f.a, RefusedBarred},
			{"a landline", "+493023125000", f.a, RefusedBarred},
			{"a shared cost number", "+491801234567", f.a, RefusedBarred},
			{"an emergency number", "112", f.a, RefusedBarred},
			{"no number at all", "call me", f.a, RefusedBarred},
			{"a satellite number", "+88163123456", f.a, RefusedBarred},
			{"a British mobile, no country allowed", "+447700900123", f.a, RefusedBarred},
			{"a British mobile, allowed in the second department", "+447700900123", f.b, ""},
			{"a French number, not allowed in the second department", "+33612345678", f.b, RefusedBarred},
			{"a number the first department blocked", "+4915199999999", f.a, RefusedBarred},
			{"the same number in the second department", "+4915199999999", f.b, ""},
			{"a refused range of the server", "+4917612345678", f.b, RefusedBarred},
		} {
			if got := f.admit(t, tc.flow, MessageSMS, tc.to); got != tc.want {
				t.Errorf("%s (%s): %q, want %q", tc.name, tc.to, got, tc.want)
			}
		}
		// A country the first department's list names opens it
		f.countriesFirst = []string{"44"}
		if got := f.admit(t, f.a, MessageSMS, "+447700900123"); got != "" {
			t.Errorf("an allowed country: %q", got)
		}
		// A refused text is written down with its reason, the number in E.164
		var n int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM call_flow_messages WHERE refused = ? AND recipient = ?`,
			RefusedBarred, "+499001234567").Scan(&n); err != nil || n != 2 {
			t.Errorf("refused rows for the premium number: %d %v", n, err)
		}
	})
}

// The caps of the settings hold across calls: a flow sends at most its
// cap per hour, a recipient gets at most its cap per day from the
// department's flows (another department counts apart), and the counts
// start again when the hour or the day is over. Posts and events share
// one cap.
func TestAFlowsMessagesStopAtTheirCaps(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newOutboxFixture(t, db)
		ctx := context.Background()
		set, err := LoadSettings(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		if set.SMSPerFlowHour != DefaultSMSPerFlowHour || set.SMSPerRecipientDay != DefaultSMSPerRecipientDay {
			t.Fatalf("defaults %+v", set)
		}
		set.SMSPerFlowHour, set.SMSPerRecipientDay = 3, 2
		set.MailsPerFlowHour, set.MailsPerRecipientDay, set.PostsPerFlowHour = 2, 1, 3
		if err := SaveSettings(ctx, db, set, f.now); err != nil {
			t.Fatal(err)
		}
		mobile := func(i int) string { return "+491511234560" + string(rune('0'+i)) }
		// Per flow and hour
		var got []string
		for i := range 4 {
			got = append(got, f.admit(t, f.a, MessageSMS, mobile(i)))
		}
		if !slices.Equal(got, []string{"", "", "", RefusedFlowHour}) {
			t.Errorf("four texts of one flow in an hour: %q", got)
		}
		if why := f.admit(t, f.a2, MessageSMS, mobile(5)); why != "" {
			t.Errorf("another flow has its own cap per hour: %q", why)
		}
		f.now = f.now.Add(61 * time.Minute)
		if why := f.admit(t, f.a, MessageSMS, mobile(6)); why != "" {
			t.Errorf("an hour later: %q", why)
		}
		// Per recipient and day, over the department's flows: mobile(0)
		// got one text from a; one more from a2, then none
		if why := f.admit(t, f.a2, MessageSMS, mobile(0)); why != "" {
			t.Errorf("the recipient's second text: %q", why)
		}
		if why := f.admit(t, f.a2, MessageSMS, mobile(0)); why != RefusedRecipientDay {
			t.Errorf("the recipient's third text: %q", why)
		}
		if why := f.admit(t, f.b, MessageSMS, mobile(0)); why != "" {
			t.Errorf("the second department counts apart: %q", why)
		}
		f.now = f.now.Add(24 * time.Hour)
		if why := f.admit(t, f.a2, MessageSMS, mobile(0)); why != "" {
			t.Errorf("a day later: %q", why)
		}
		// Mails: the address counts in any case of letters
		if why := f.admit(t, f.a, MessageMail, "Team@Fernhill-IT.de"); why != "" {
			t.Errorf("a mail: %q", why)
		}
		if why := f.admit(t, f.a, MessageMail, "team@fernhill-it.de"); why != RefusedRecipientDay {
			t.Errorf("a second mail to the address: %q", why)
		}
		if why := f.admit(t, f.a, MessageMail, "sales@fernhill-it.de"); why != "" {
			t.Errorf("a mail to another address: %q", why)
		}
		if why := f.admit(t, f.a, MessageMail, "support@fernhill-it.de"); why != RefusedFlowHour {
			t.Errorf("a third mail in the hour: %q", why)
		}
		// Posts and events together
		got = nil
		for _, k := range []string{MessagePost, MessageEvent, MessagePost, MessageEvent} {
			got = append(got, f.admit(t, f.a, k, ""))
		}
		if !slices.Equal(got, []string{"", "", "", RefusedFlowHour}) {
			t.Errorf("posts and events: %q", got)
		}
		// Rows go after two days
		f.now = f.now.Add(49 * time.Hour)
		f.box.pruned = time.Time{}
		f.admit(t, f.a, MessagePost, "")
		var n int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM call_flow_messages`).Scan(&n); err != nil || n != 1 {
			t.Errorf("rows after two days: %d %v", n, err)
		}
	})
}

// A caller who types a premium number into a flow that texts what the
// caller typed gets no text sent there: the step takes "failed" and the
// call's record says why. A mobile number gets the text.
func TestACallerCannotMakeAFlowTextAPremiumNumber(t *testing.T) {
	doc := newFlow().variable("to", "string", "").node("start", TypeStart, StartConfig{}).
		node("number", TypeInput, InputConfig{Prompts: prompt("flow.enter_digits"), Variable: "to", MinDigits: 3, MaxDigits: 15,
			StopKey: "#", TimeoutSeconds: 5, DigitTimeoutSeconds: 3}).
		node("sms", TypeSendSMS, SendSMSConfig{To: "{{to}}", Text: "Your code is 4711"}).
		node("ok", TypeDisconnect, bye()).node("no", TypeDisconnect, DisconnectConfig{Prompts: prompt("flow.not_available")}).
		edge("start", "next", "number").edge("number", "valid", "sms").edge("number", "invalid", "no").edge("number", "timeout", "no").
		edge("sms", "sent", "ok").edge("sms", "failed", "no").Document
	for _, tc := range []struct{ typed, port, segment string }{
		{"09001234567#", "sms.failed", "sms:barred"},
		{"004477009001#", "sms.failed", "sms:barred"},
		{"015112345678#", "sms.sent", ""},
	} {
		t.Run(tc.typed, func(t *testing.T) {
			h := newHarness(t, doc)
			f := newOutboxFixture(t, storetest.Migrated(t))
			h.flows[1].Flow.ID = f.a
			h.flows[1].Flow.DepartmentID = f.first
			m := &fakeMessages{}
			h.rt.Messages, h.rt.Outbox = m, f.box
			h.callIn()
			h.advance(2 * time.Second)
			h.trunk.SendDTMF(tc.typed)
			h.settle()
			h.rt.Wait()
			h.settle()
			if !strings.Contains(h.ports(), tc.port) {
				t.Fatalf("ports %s, want %s", h.ports(), tc.port)
			}
			m.mu.Lock()
			sent := len(m.texts)
			m.mu.Unlock()
			if (tc.segment == "") != (sent == 1) {
				t.Errorf("%d texts sent", sent)
			}
			h.advance(5 * time.Second)
			var notes []string
			for _, s := range h.record("c1").Segments {
				if s.Kind == SegmentMessage {
					notes = append(notes, s.Detail)
				}
			}
			if want := slices.DeleteFunc([]string{tc.segment}, func(s string) bool { return s == "" }); !slices.Equal(notes, want) {
				t.Errorf("the record notes %q, want %q", notes, want)
			}
			h.clean()
		})
	}
}

func TestADraftCallFromOnesPhoneSendsNothing(t *testing.T) {
	doc := messagesFlow().node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Order", Body: "Ready"})
	doc.Limits.MaxMails = 5
	doc.Edges[len(doc.Edges)-1].To = "mail"
	doc.edge("mail", "sent", "sales").edge("mail", "failed", "bye")
	h := newHarness(t, doc.Document)
	m := &fakeMessages{}
	h.rt.Messages = m
	h.rt.Drafts = func(context.Context, int64) (*Running, error) { return h.flows[1], nil }
	callID, err := h.eng.MakeCall(context.Background(), engine.CallRequest{ExtensionID: "alice", Then: h.rt.Draft(1)})
	if err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.alice.Answer()
	h.settle()
	h.rt.Wait()
	h.settle()
	if h.ports() != "start.next sms.sent post.sent hook.next mail.sent" {
		t.Fatalf("ports %s", h.ports())
	}
	if len(m.texts)+len(m.posts)+len(m.events)+len(h.mailer.sent) != 0 {
		t.Errorf("a draft call sent %d texts, %d posts, %d events and %d emails", len(m.texts), len(m.posts), len(m.events), len(h.mailer.sent))
	}
	var notes []string
	marked := false
	for _, s := range h.record(callID).Segments {
		if s.Kind == SegmentMessage {
			notes = append(notes, s.Detail)
		}
		marked = marked || (s.Kind == SegmentDraft && s.Target.ID == "1")
	}
	if !slices.Equal(notes, []string{"sms:draft", "chat_post:draft", "webhook_event:draft", "mail:draft"}) {
		t.Errorf("draft message record: %q", notes)
	}
	if !marked {
		t.Error("the record does not say the call tried the draft, so the figures would count it")
	}
	h.alice.HangUp()
	h.advance(5 * time.Second)
	h.clean()
}

func TestDeletingAFlowKeepsItsRecipientTotal(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		fixture := newOutboxFixture(t, db)
		ctx := context.Background()
		settings := DefaultSettings()
		settings.MailsPerRecipientDay = 1
		if err := SaveSettings(ctx, db, settings, fixture.now); err != nil {
			t.Fatal(err)
		}
		const address = "office@fernhill.example"
		if why := fixture.admit(t, fixture.a, MessageMail, address); why != "" {
			t.Fatal(why)
		}
		if _, err := db.Exec(ctx, `DELETE FROM call_flows WHERE id = ?`, fixture.a); err != nil {
			t.Fatal(err)
		}
		if why := fixture.admit(t, fixture.a2, MessageMail, address); why != RefusedRecipientDay {
			t.Errorf("second mail after deletion: %q", why)
		}
	})
}

func TestUnreadableCapsTakeTheFailureExit(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		fixture := newOutboxFixture(t, db)
		if _, err := db.Exec(t.Context(), `ALTER TABLE server_config RENAME TO unavailable_config`); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadSettings(t.Context(), db); err == nil {
			t.Error("unreadable settings returned defaults")
		}
		doc := newFlow().node("start", TypeStart, StartConfig{}).
			node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Call", Body: "Hello"}).
			node("done", TypeDisconnect, DisconnectConfig{}).node("error", TypeDisconnect, DisconnectConfig{}).
			edge("start", "next", "mail").edge("mail", "sent", "done").edge("mail", "failed", "error")
		harness := newHarness(t, doc.Document)
		harness.rt.SetOutbox(fixture.box)
		harness.callIn()
		if harness.ports() != "start.next mail.failed" || len(harness.mailer.sent) != 0 {
			t.Errorf("ports %s, sent %d mails", harness.ports(), len(harness.mailer.sent))
		}
		harness.clean()
	})
}
