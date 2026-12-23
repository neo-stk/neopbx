package recording

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
)

// Whether a message may be recorded follows the rules for the caller and
// the department it is left in (#546): the extension of someone others may
// not record keeps their messages unrecorded, a rule's notice and
// retention apply, and another department's rule does not.
func TestTheRulesPlanAMessage(t *testing.T) {
	protect := Rule{ID: "1", Name: "Alice", Enabled: true, AppliesTo: AppliesExtension, TargetID: "1", Direction: DirectionAll,
		Mode: ModeNever, Protect: true}
	sales := Rule{ID: "2", Name: "Sales", Enabled: true, AppliesTo: AppliesDepartment, DepartmentID: "7", Direction: DirectionAll,
		Mode: ModeOnDemand, Announcement: AnnounceNoticeKey, ObjectionKey: "5", RetentionDays: 3}
	h := newHarness(t, []Rule{protect, sales})
	a := h.phone(h.ext("1", "201", "1"), "a1", fake.Behaviour{})
	b := h.phone(h.ext("2", "202", "7"), "b1", fake.Behaviour{})
	h.phone(h.ext("3", "203", "1"), "c1", fake.Behaviour{})
	plan := func(id, department string) MessagePlan {
		t.Helper()
		var p MessagePlan
		if err := h.eng.WithCall(context.Background(), id, func(c *engine.Call) error { p = h.svc.PlanMessage(c, department); return nil }); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a.Dial("203")
	h.advance(time.Second)
	if p := plan("c1", "1"); p.Refused != MessageRefused {
		t.Errorf("a protected caller: %+v", p)
	}
	a.HangUp()
	h.settle()
	b.Dial("203")
	h.advance(time.Second)
	if p := plan("c2", "1"); p.Refused != "" || p.ObjectionKey != "5" || len(p.Notice) == 0 || p.RetentionDays != 3 {
		t.Errorf("a caller of Sales: %+v", p)
	}
	b.HangUp()
	h.settle()
}

// leaveMessage puts a message into Asterisk's folder and hands it over as a
// call flow does; the answer comes on the channel.
func (h *harness) leaveMessage(ctx context.Context, id string) (track string, kept chan error) {
	h.t.Helper()
	track, kept = "callflows/1-"+id, make(chan error, 1)
	at := h.clk.Now()
	if err := h.ast.Record(ctx, asterisk.RecordRequest{Name: track, Format: "wav", Channel: h.channelOf()}); err != nil {
		h.t.Fatal(err)
	}
	h.advance(3 * time.Second)
	if err := h.ast.StopRecording(ctx, track); err != nil {
		h.t.Fatal(err)
	}
	h.settle()
	go func() {
		kept <- h.svc.KeepMessage(ctx, Message{ID: id, Track: track, CallID: "c1", At: at, End: at.Add(3 * time.Second)})
	}()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		h.svc.mu.Lock()
		n := len(h.svc.queue)
		h.svc.mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			return track, kept
		}
	}
}

// A message the database takes no row for waits for one, as every recording
// (#2803): until then there is no file, nobody hears that it is ready, and
// Asterisk's copy, the only audio, stays also when the call ends.
func TestAMessageWithoutARowWaitsForIt(t *testing.T) {
	h := newHarness(t, nil)
	bus := events.NewBus()
	h.svc.o.Bus = bus
	sub := bus.SubscribeBuffered(EventReady, 5)
	defer bus.Unsubscribe(sub)
	accept := h.rejectRows()
	track, kept := h.leaveMessage(t.Context(), "00112233445566aa")
	h.advance(5 * time.Second)
	h.svc.DropCopy(track)
	h.advance(5 * time.Second)
	if len(h.wavFiles()) != 0 || len(sub.Ch) != 0 || len(kept) != 0 || h.ast.Did("delete-stored-recording "+track) {
		t.Fatalf("without a row: files %v, %d events, answered %d, copy gone %v", h.wavFiles(), len(sub.Ch), len(kept),
			h.ast.Did("delete-stored-recording "+track))
	}
	accept()
	h.advance(5 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 || rows[0].State != StateReady || rows[0].EndedAt == nil || len(h.wavFiles()) != 1 || len(sub.Ch) != 1 {
		t.Fatalf("rows %+v, files %v, %d events", rows, h.wavFiles(), len(sub.Ch))
	}
	if err := <-kept; err != nil {
		t.Error(err)
	}
	if !h.ast.Did("delete-stored-recording " + track) {
		t.Error("Asterisk's copy stays after the call and the file")
	}
}

// Asterisk's copy of a kept message stays until the call is over, but not
// when the message was deleted before its file was made.
func TestTheCopyOfADeletedMessageGoesAtOnce(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		h := newHarness(t, nil)
		if deleted {
			if _, err := h.db.Exec(t.Context(), `CREATE TRIGGER gone AFTER INSERT ON recordings BEGIN DELETE FROM recordings; END`); err != nil {
				t.Fatal(err)
			}
		}
		track, kept := h.leaveMessage(t.Context(), "00112233445566ab")
		h.advance(time.Second)
		if err := <-kept; err != nil {
			t.Error(err)
		}
		if gone := h.ast.Did("delete-stored-recording " + track); gone != deleted {
			t.Errorf("deleted %v: Asterisk's copy gone %v", deleted, gone)
		}
		if n := len(h.wavFiles()); (n == 0) != deleted {
			t.Errorf("deleted %v: %d files", deleted, n)
		}
	}
}

// Whoever waits for a message no longer hears of it, and it is kept.
func TestAMessageIsKeptWhenNobodyWaitsForIt(t *testing.T) {
	h := newHarness(t, nil)
	accept := h.rejectRows()
	ctx, cancel := context.WithCancel(t.Context())
	track, kept := h.leaveMessage(ctx, "00112233445566ac")
	h.settle()
	cancel()
	if err := <-kept; !errors.Is(err, ErrMessagePending) {
		t.Errorf("a wait that ended: %v", err)
	}
	h.svc.DropCopy(track)
	accept()
	h.advance(5 * time.Second)
	if rows := h.recordings(); len(rows) != 1 || rows[0].State != StateReady || !h.ast.Did("delete-stored-recording "+track) {
		t.Errorf("rows %+v", rows)
	}
}

// A server that stops writes the entry of a message that still waits in its
// queue; the next one makes its file (#2836).
func TestAMessageInTheQueueOutlivesAStop(t *testing.T) {
	h := newHarness(t, nil)
	ctx, cancel := context.WithCancel(t.Context())
	h.leaveMessage(ctx, "00112233445566ad")
	h.svc.saveWaiting()
	cancel()
	if !h.newService().recover(t.Context()) {
		t.Fatal("not done")
	}
	if rows := h.recordings(); len(rows) != 1 || rows[0].State != StateReady || rows[0].Reason != ReasonFlowMessage || rows[0].EndedAt == nil {
		t.Errorf("rows %+v", rows)
	}
}

// channelOf is a channel of a call that goes on.
func (h *harness) channelOf() asterisk.ChannelID {
	h.t.Helper()
	h.phone(h.ext("10", "210", "10"), "m2", fake.Behaviour{}) // rings
	return h.phone(h.ext("9", "209", "10"), "m1", fake.Behaviour{}).Dial("210")
}

// A message whose row the database never took within the hour is lost, and so
// is one Asterisk has no audio of: the event log says so, also when it is the
// database that comes back late (#2828).
func TestALostMessageReachesTheEventLog(t *testing.T) {
	h := newEngineHarness(t, nil, nil)
	h.svc.SetTranscriber(noTranscripts{t})
	lost := func() (calls []string) {
		h.svc.Sync(t.Context())
		h.svc.Sync(t.Context())
		list, _, err := eventlog.List(t.Context(), h.db, eventlog.Filter{Codes: eventlog.MessageLostCodes}, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range list {
			calls = append(calls, e.Details["call_id"]+" "+e.Details["flow"]+" "+e.Code)
		}
		slices.Sort(calls)
		return calls
	}
	keep := func(call string) {
		id := NewMessageID()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := h.svc.KeepMessage(ctx, Message{ID: id, Track: "callflows/1-" + id, CallID: call, DepartmentID: "1", To: CallParty{Name: "After hours"},
			At: h.clk.Now(), End: h.clk.Now().Add(time.Second)}); !errors.Is(err, ErrMessagePending) {
			t.Fatal(err)
		}
	}
	keep("c1")
	if got := lost(); !slices.Equal(got, []string{"c1 After hours " + eventlog.CodeMessageLost}) {
		t.Fatalf("without audio: %q", got)
	}
	accept := h.rejectRows()
	keep("c2")
	if got := lost(); len(got) != 1 {
		t.Fatalf("while it is tried: %q", got)
	}
	h.clk.Set(h.clk.Now().Add(rowGiveUp + time.Minute))
	if _, err := h.db.Exec(t.Context(), `CREATE TRIGGER no_events BEFORE INSERT ON event_log BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	if got := lost(); len(got) != 1 {
		t.Fatalf("while the database refuses events: %q", got)
	}
	accept()
	if _, err := h.db.Exec(t.Context(), `DROP TRIGGER no_events`); err != nil {
		t.Fatal(err)
	}
	if got := lost(); len(got) != 2 {
		t.Errorf("given up: %q", got)
	}
}

// noTranscripts is a transcriber nothing may be queued with: a message that
// never gets a file leaves no transcript waiting for it.
type noTranscripts struct{ t *testing.T }

func (n noTranscripts) Queue(r Row) { n.t.Errorf("a transcript was queued for %s, %s", r.ID, r.State) }
