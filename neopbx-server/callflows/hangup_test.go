package callflows

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// A message the caller ends by hanging up is kept (#1021): the flow takes
// "if something was recorded" and runs the steps that need no caller, the
// mail here, and stops where it would talk to the caller again. A hang-up
// in the first second keeps nothing.
func TestAHangUpDuringARecordingKeepsTheMessage(t *testing.T) {
	d := newFlow().variable("message", "string", "").node("start", TypeStart, StartConfig{}).
		node("rec", TypeRecord, RecordConfig{Prompts: prompt("flow.record_after_tone"), Variable: "message", MaxSeconds: 60,
			SilenceSeconds: 5, Beep: true, StopKey: "#"}).
		node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Message", Body: "Recording {{message}}"}).
		node("bye", TypeDisconnect, bye()).node("empty", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "rec").edge("rec", "recorded", "mail").edge("rec", "empty", "empty").
		edge("mail", "sent", "bye").edge("mail", "failed", "bye").Document
	for _, tc := range []struct {
		name  string
		talk  time.Duration
		mails []string
		path  string
	}{
		{"six seconds", 6 * time.Second, []string{"office@fernhill.example|Message|Recording callflows/1-c1-1"}, "start,rec,mail"},
		{"half a second", 500 * time.Millisecond, nil, "start,rec"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, d)
			h.callIn()
			h.advance(4 * time.Second)
			// The beep is the catalogue's, not Asterisk's own
			if got := h.plays(); !slices.Equal(got, []string{"1700+1800"}) {
				t.Fatalf("plays %v", got)
			}
			var rec string
			for _, a := range h.ast.Actions() {
				if strings.HasPrefix(a, "record ") {
					rec = a
				}
			}
			if rec == "" || strings.Contains(rec, "beep") {
				t.Fatalf("the recording %q", rec)
			}
			h.advance(tc.talk)
			h.trunk.HangUp()
			h.settle()
			h.rt.Wait()
			h.mailer.mu.Lock()
			mails := slices.Clone(h.mailer.sent)
			h.mailer.mu.Unlock()
			if !slices.Equal(mails, tc.mails) {
				t.Errorf("mails %q", mails)
			}
			if seg := h.flowSegment(h.record("c1")); seg.Result != "left" || seg.Detail != tc.path {
				t.Errorf("segment %s %q", seg.Result, seg.Detail)
			}
			// The steps after the hang-up are in the saved record too
			want := []string{"start:start=next", "record:rec=left"}
			if tc.mails != nil {
				want = []string{"start:start=next", "record:rec=recorded", "email:mail=sent"}
			}
			if got := steps(h.record("c1")); !slices.Equal(got, want) {
				t.Errorf("steps %q, want %q", got, want)
			}
			h.clean()
		})
	}
}

// After a hang-up during a recording the flow stops where it would need
// the caller: it sends nobody on, places no call, and a limit or an error
// does not send the gone caller to the fallback.
func TestAFlowAfterAHangUpReachesNobody(t *testing.T) {
	recFlow := func() *flow {
		return newFlow().variable("message", "string", "").variable("n", "number", "0").node("start", TypeStart, StartConfig{}).
			node("rec", TypeRecord, RecordConfig{Prompts: prompt("flow.record_after_tone"), Variable: "message", MaxSeconds: 60,
				SilenceSeconds: 5, Beep: true, StopKey: "#"}).
			node("empty", TypeDisconnect, DisconnectConfig{}).
			edge("start", "next", "rec").edge("rec", "empty", "empty")
	}
	for _, tc := range []struct {
		name   string
		flow   func() *flow
		loop   bool
		result string
		path   string
	}{
		{"transfer", func() *flow {
			return recFlow().node("to", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).edge("rec", "recorded", "to")
		}, false, "left", "start,rec"},
		{"call now", func() *flow {
			return recFlow().node("call", TypeMakeCall, MakeCallConfig{ExtensionID: "alice", Number: "202", When: "now"}).
				node("bye", TypeDisconnect, bye()).edge("rec", "recorded", "call").edge("call", "next", "bye")
		}, false, "left", "start,rec"},
		{"callback", func() *flow {
			return recFlow().node("call", TypeMakeCall, MakeCallConfig{ExtensionID: "alice", Number: "202", When: "after_call"}).
				node("bye", TypeDisconnect, bye()).edge("rec", "recorded", "call").edge("call", "next", "bye")
		}, false, "left", "start,rec"},
		{"error", func() *flow {
			return recFlow().node("div", TypeSet, SetConfig{Assignments: []Assignment{{Variable: "n", Value: "10 / n"}}}).
				node("bye", TypeDisconnect, bye()).edge("rec", "recorded", "div").edge("div", "next", "bye")
		}, false, ResultError, "start,rec,div"},
		{"loop", func() *flow {
			return recFlow().node("inc", TypeSet, SetConfig{Assignments: []Assignment{{Variable: "n", Value: "n + 1"}}}).
				node("bye", TypeDisconnect, bye()).edge("rec", "recorded", "inc").edge("inc", "next", "bye")
		}, true, ResultLimit, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.flow()
			f.Fallback = toBob()
			h := newHarness(t, f.Document)
			if tc.loop {
				h.flows[1].Program.Nodes["inc"].Next["next"] = "inc"
			}
			h.callIn()
			h.advance(10 * time.Second)
			h.trunk.HangUp()
			h.settle()
			h.rt.Wait()
			h.advance(5 * time.Second)
			for _, a := range h.ast.Actions() {
				if strings.HasPrefix(a, "originate ") {
					t.Errorf("a call after the hang-up: %s", a)
				}
			}
			seg := h.flowSegment(h.record("c1"))
			if seg.Result != tc.result || (tc.path != "" && seg.Detail != tc.path) {
				t.Errorf("segment %s %q", seg.Result, seg.Detail)
			}
			h.clean()
		})
	}
}

// After a hang-up during a recording the flow runs on through every step
// that needs no caller, each once (#1056): the mail, the request after it
// and the mail after that all go, and the call log has the whole path.
// "Record, look up the caller, mail" sends its mail with the name found.
func TestAHangUpRunsTheFlowOnThroughEveryStepWithoutTheCaller(t *testing.T) {
	rec := RecordConfig{Prompts: prompt("flow.record_after_tone"), Variable: "message", MaxSeconds: 60,
		SilenceSeconds: 5, Beep: true, StopKey: "#"}
	t.Run("mail, request, mail", func(t *testing.T) {
		d := newFlow().variable("message", "string", "").variable("status", "number", "0").node("start", TypeStart, StartConfig{}).
			node("rec", TypeRecord, rec).
			node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Message", Body: "{{message}}"}).
			node("ask", TypeHTTP, HTTPConfig{Method: "GET", URL: "https://crm.example/ping", Status: "status"}).
			node("again", TypeEmail, EmailConfig{To: "crm@fernhill.example", Subject: "Ticket {{status}}", Body: "{{message}}"}).
			node("bye", TypeDisconnect, bye()).node("empty", TypeDisconnect, DisconnectConfig{}).
			edge("start", "next", "rec").edge("rec", "recorded", "mail").edge("rec", "empty", "empty").
			edge("mail", "sent", "ask").edge("mail", "failed", "ask").edge("ask", "ok", "again").edge("ask", "error", "again").
			edge("again", "sent", "bye").edge("again", "failed", "bye").Document
		h := newHarness(t, d)
		h.requests.answers["https://crm.example/ping"] = Response{Status: 204}
		h.callIn()
		h.advance(10 * time.Second)
		h.trunk.HangUp()
		h.settle()
		h.rt.Wait()
		h.settle()
		h.rt.Wait()
		h.advance(5 * time.Second)
		h.mailer.mu.Lock()
		mails := append([]string(nil), h.mailer.sent...)
		h.mailer.mu.Unlock()
		if len(mails) != 2 || len(h.requests.all()) != 1 || !strings.Contains(mails[1], "Ticket 204") {
			t.Errorf("mails %q, %d requests", mails, len(h.requests.all()))
		}
		if seg := h.flowSegment(h.record("c1")); seg.Result != "left" || seg.Detail != "start,rec,mail,ask,again" {
			t.Errorf("segment %s %q", seg.Result, seg.Detail)
		}
		h.clean()
	})
	t.Run("look up, mail", func(t *testing.T) {
		d := newFlow().variable("message", "string", "").variable("who", "string", "").node("start", TypeStart, StartConfig{}).
			node("rec", TypeRecord, rec).
			node("find", TypeLookup, LookupConfig{Provider: "phonebook", Number: "caller.number", NameVariable: "who"}).
			node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Message from {{who}}", Body: "{{message}}"}).
			node("bye", TypeDisconnect, bye()).node("empty", TypeDisconnect, DisconnectConfig{}).
			edge("start", "next", "rec").edge("rec", "recorded", "find").edge("rec", "empty", "empty").
			edge("find", "found", "mail").edge("find", "not_found", "mail").
			edge("mail", "sent", "bye").edge("mail", "failed", "bye").Document
		h := newHarness(t, d)
		h.callIn()
		h.advance(10 * time.Second)
		h.trunk.HangUp()
		h.settle()
		h.rt.Wait()
		h.settle()
		h.rt.Wait()
		h.advance(5 * time.Second)
		h.mailer.mu.Lock()
		mails := append([]string(nil), h.mailer.sent...)
		h.mailer.mu.Unlock()
		if len(mails) != 1 || !strings.Contains(mails[0], "Message from Ben Schulz") {
			t.Errorf("mails %q", mails)
		}
		if seg := h.flowSegment(h.record("c1")); seg.Result != "left" || seg.Detail != "start,rec,find,mail" {
			t.Errorf("segment %s %q", seg.Result, seg.Detail)
		}
		h.clean()
	})
}

// A recording the caller said nothing into is no message: silence until
// the limit, or three silent seconds and a hang-up, take "if nothing was
// recorded", send no mail and delete the file. A short "hello" in the
// silence is kept.
func TestASilentRecordingIsNoMessage(t *testing.T) {
	d := newFlow().variable("message", "string", "").node("start", TypeStart, StartConfig{}).
		node("rec", TypeRecord, RecordConfig{Prompts: prompt("flow.record_after_tone"), Variable: "message", MaxSeconds: 6,
			SilenceSeconds: 5, Beep: true, StopKey: "#"}).
		node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Message", Body: "Recording {{message}}"}).
		node("bye", TypeDisconnect, bye()).node("empty", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "rec").edge("rec", "recorded", "mail").edge("rec", "empty", "empty").
		edge("mail", "sent", "bye").edge("mail", "failed", "bye").Document
	const name = "callflows/1-c1-1"
	for _, tc := range []struct {
		name    string
		speak   time.Duration // before the caller goes quiet
		hangUp  time.Duration // after the recording starts; 0 waits for the limit
		mails   int
		path    string
		deleted bool
	}{
		{"silence to the limit", 0, 0, 0, "start,rec,empty", true},
		{"three silent seconds, then a hang-up", 0, 3 * time.Second, 0, "start,rec", true},
		{"a short hello, then a hang-up", 700 * time.Millisecond, 2 * time.Second, 1, "start,rec,mail", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, d)
			h.callIn()
			h.advance(4 * time.Second)
			h.advance(tc.speak)
			if err := h.ast.MuteRecording(t.Context(), name); err != nil {
				t.Fatal(err)
			}
			if tc.hangUp > 0 {
				h.advance(tc.hangUp - tc.speak)
				h.trunk.HangUp()
				h.settle()
			} else {
				h.advance(8 * time.Second)
			}
			h.rt.Wait()
			h.settle()
			h.mailer.mu.Lock()
			mails := len(h.mailer.sent)
			h.mailer.mu.Unlock()
			if mails != tc.mails {
				t.Errorf("%d mails", mails)
			}
			if seg := h.flowSegment(h.record("c1")); seg.Detail != tc.path {
				t.Errorf("segment %s %q", seg.Result, seg.Detail)
			}
			deleted := slices.Contains(h.ast.Actions(), "delete-stored-recording "+name)
			if deleted != tc.deleted {
				t.Errorf("deleted %v, actions %q", deleted, h.ast.Actions())
			}
			h.clean()
		})
	}
}

// The stop waits for a flow's work that is still out, and not for ever.
func TestTheStopWaitsForAFlowsWorkAWhile(t *testing.T) {
	r := &Runtime{}
	if !r.WaitAtMost(time.Second) {
		t.Fatal("nothing out, and the wait timed out")
	}
	r.pending.Add(1)
	go func() {
		time.Sleep(50 * time.Millisecond)
		r.pending.Done()
	}()
	if !r.WaitAtMost(5 * time.Second) {
		t.Error("the work came back, and the wait timed out")
	}
	r.pending.Add(1)
	defer r.pending.Done()
	if r.WaitAtMost(50 * time.Millisecond) {
		t.Error("the work is still out, and the wait said it came back")
	}
}

// cutFirst hands out the first stored recording cut off, as Asterisk does
// while it still closes the file of a recording stopped by a hang-up.
type cutFirst struct {
	*fake.Fake
	mu    sync.Mutex
	reads int
}

func (c *cutFirst) StoredRecording(ctx context.Context, name string, w io.Writer) error {
	c.mu.Lock()
	c.reads++
	first := c.reads == 1
	c.mu.Unlock()
	if !first {
		return c.Fake.StoredRecording(ctx, name, w)
	}
	var buf bytes.Buffer
	if err := c.Fake.StoredRecording(ctx, name, &buf); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes()[:40])
	return err
}

// A silent message ended by a hang-up is no message also when the file
// does not read at once: the flow reads it again instead of keeping it
// unchecked.
func TestASilentRecordingIsCheckedWhenItsFileComesLate(t *testing.T) {
	d := newFlow().variable("message", "string", "").node("start", TypeStart, StartConfig{}).
		node("rec", TypeRecord, RecordConfig{Prompts: prompt("flow.record_after_tone"), Variable: "message", MaxSeconds: 60,
			SilenceSeconds: 5, Beep: true, StopKey: "#"}).
		node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Message", Body: "Recording {{message}}"}).
		node("bye", TypeDisconnect, bye()).node("empty", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "rec").edge("rec", "recorded", "mail").edge("rec", "empty", "empty").
		edge("mail", "sent", "bye").edge("mail", "failed", "bye").Document
	h := newHarness(t, d)
	cut := &cutFirst{Fake: h.ast}
	h.rt.SetRecordings(cut)
	h.callIn()
	h.advance(4 * time.Second)
	if err := h.ast.MuteRecording(t.Context(), "callflows/1-c1-1"); err != nil {
		t.Fatal(err)
	}
	h.advance(3 * time.Second)
	h.trunk.HangUp()
	h.settle()
	h.rt.Wait()
	h.settle()
	h.mailer.mu.Lock()
	mails := len(h.mailer.sent)
	h.mailer.mu.Unlock()
	if mails != 0 || cut.reads < 2 {
		t.Errorf("%d mails after %d reads", mails, cut.reads)
	}
	if !slices.Contains(h.ast.Actions(), "delete-stored-recording callflows/1-c1-1") {
		t.Errorf("the silent recording stayed: %q", h.ast.Actions())
	}
	h.clean()
}
