package callflows

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// recorded is a harness whose flows hand messages to a recording service on
// a store, as on the server.
type recorded struct {
	*harness
	db    *store.DB
	svc   *recording.Service
	media string
}

func newRecorded(t *testing.T, db *store.DB, d Document, change func(*recording.Settings), rules ...recording.RuleRow) *recorded {
	t.Helper()
	ctx := context.Background()
	h := &recorded{harness: newHarness(t, d), db: db, media: t.TempDir()}
	set := recording.DefaultSettings()
	set.MinFreeBytes = 0
	if change != nil {
		change(&set)
	}
	if err := recording.SaveSettings(ctx, db, set, h.clk.Now()); err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		r.Enabled = true
		if _, err := recording.CreateRule(ctx, db, r, h.clk.Now()); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := recording.New(recording.Options{Store: db, MediaDir: h.media, Secret: strings.Repeat("s", 40), Now: h.clk.Now,
		Notice: func(key, _ string) ([]string, error) { return []string{"sound:/t/" + key}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	svc.SetPort(h.ast)
	if err := svc.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	h.svc = svc
	run, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); svc.Run(run) }()
	t.Cleanup(func() { h.rt.Wait(); stop(); <-done })
	h.rt.Recorder = svc
	h.flows[1].Flow.Name = "After hours"
	return h
}

// kept lists the recordings; it waits for the service's queue first.
func (h *recorded) kept() []recording.Row {
	h.t.Helper()
	h.settle()
	rows, _, err := recording.List(context.Background(), h.db, recording.Filter{Scope: "1=1", Limit: 10})
	if err != nil {
		h.t.Fatal(err)
	}
	return rows
}

func (h *recorded) mails() []string {
	h.mailer.mu.Lock()
	defer h.mailer.mu.Unlock()
	return slices.Clone(h.mailer.sent)
}

// events lists the event log's codes of lost messages, once the service got
// to one more at the end of its queue.
func (h *recorded) events() (out []string) {
	h.t.Helper()
	h.settle()
	h.svc.MessageLost(recording.LostMessage{CallID: "mark", Why: recording.MessageNotKept, At: h.clk.Now()})
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		list, _, err := eventlog.List(context.Background(), h.db, eventlog.Filter{Codes: eventlog.MessageLostCodes}, 10, 0)
		if err != nil {
			h.t.Fatal(err)
		}
		out = nil
		marked := false
		for _, e := range list {
			if e.Details["call_id"] == "mark" {
				marked = true
				continue
			}
			if e.Details["flow"] != "After hours" || e.Details["call_id"] != "c1" {
				h.t.Errorf("the event's details %v", e.Details)
			}
			out = append(out, e.Code)
		}
		if marked {
			return out
		}
		if time.Now().After(deadline) {
			h.t.Fatal("the service does not get to its queue")
		}
	}
}

// withNotKept is messageFlow whose record step has its own way on for a
// message that was not kept.
func withNotKept() Document {
	d := messageFlow("message")
	c, _ := json.Marshal(DisconnectConfig{Prompts: []Item{{Prompt: "flow.not_available"}, {Prompt: "ivr.welcome"}}})
	d.Nodes = append(d.Nodes, Node{ID: "sorry", Type: TypeDisconnect, Config: c})
	d.Edges = append(d.Edges, Edge{From: "rec", Port: "not_kept", To: "sorry"})
	return d
}

func messageFlow(rec string) Document {
	return newFlow().variable("message", "string", "").node("start", TypeStart, StartConfig{}).
		node("rec", TypeRecord, RecordConfig{Prompts: prompt("flow.record_after_tone"), Variable: "message", MaxSeconds: 60,
			SilenceSeconds: 5, StopKey: "#"}).
		node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Message", Body: "From {{caller.number}}", Recording: rec}).
		node("again", TypePlay, PlayConfig{Prompts: []Item{{Recording: "message"}}}).
		node("bye", TypeDisconnect, bye()).
		node("empty", TypeDisconnect, DisconnectConfig{Prompts: []Item{{Prompt: "flow.recorded"}, {Prompt: "general.goodbye"}}}).
		edge("start", "next", "rec").edge("rec", "recorded", "mail").edge("rec", "empty", "empty").
		edge("mail", "sent", "again").edge("mail", "failed", "again").edge("again", "next", "bye").Document
}

// A message a caller leaves is a recording of the recording part (#546): it
// belongs to the flow's department, has its retention and encryption, the
// step's segment names it, the caller can hear it again while the call goes
// on, and Asterisk's copy goes when the call ends. The mail step hands it to
// the mail queue (#545).
func TestAMessageBecomesARecording(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		h := newRecorded(t, db, messageFlow("message"), func(s *recording.Settings) { s.Encrypt, s.RetentionDays, s.MessageRetentionDays = true, 0, 14 })
		h.callIn()
		h.advance(3 * time.Second)
		h.advance(6 * time.Second)
		h.trunk.SendDTMF("#")
		h.advance(time.Second)
		rows := h.kept()
		if len(rows) != 1 {
			t.Fatalf("%d recordings", len(rows))
		}
		r := rows[0]
		if r.State != recording.StateReady || r.Reason != recording.ReasonFlowMessage || r.DepartmentID != "1" || r.CallID != "c1" ||
			r.From.Number != "+493023125017" || r.To.Name != "After hours" || r.To.Number != "700" || !r.Encrypted {
			t.Errorf("the recording %+v", r)
		}
		if r.KeepUntil == nil || r.KeepUntil.Sub(r.StartedAt.Time) != 14*24*time.Hour {
			t.Errorf("kept until %v, started %v", r.KeepUntil, r.StartedAt)
		}
		track := "callflows/1-" + r.ID
		if got := h.plays(); !slices.Contains(got, "recording:"+track) {
			t.Errorf("the caller did not hear the message again: %v", got)
		}
		if h.ast.Did("delete-stored-recording " + track) {
			t.Error("Asterisk's copy is gone while the call goes on")
		}
		if got := h.mails(); !slices.Equal(got, []string{"office@fernhill.example|Message|From +493023125017|" + r.ID}) {
			t.Errorf("mails %q", got)
		}
		f, _, err := h.svc.Open(context.Background(), r)
		if err != nil {
			t.Fatal(err)
		}
		wav, _ := io.ReadAll(f)
		f.Close()
		if len(wav) < 6*16000 {
			t.Errorf("the file holds %d bytes", len(wav))
		}
		if _, err := os.Stat(filepath.Join(h.media, r.File)); err != nil {
			t.Error(err)
		}
		h.trunk.HangUp()
		h.settle()
		h.kept()
		// Asterisk is asked beside the loop
		for end := time.Now().Add(20 * time.Second); !h.ast.Did("delete-stored-recording " + track); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Error("Asterisk's copy stays after the call")
				break
			}
		}
		named := false
		for _, s := range h.record("c1").Segments {
			named = named || s.Kind == SegmentNode && s.Detail == "record:rec" && s.Result == "recorded" && s.RecordingID == r.ID
		}
		if !named {
			t.Errorf("no step names the recording: %+v", h.record("c1").Segments)
		}
		h.clean()
	})
}

// A recording rule's own days win over the messages' setting (#2827).
func TestARulesDaysHoldForAMessage(t *testing.T) {
	h := newRecorded(t, storetest.Migrated(t), messageFlow("message"), nil, recording.RuleRow{Name: "All", AppliesTo: recording.AppliesServer,
		Direction: recording.DirectionAll, Mode: recording.ModeNever, RetentionDays: 60})
	h.callIn()
	h.advance(9 * time.Second)
	h.trunk.HangUp()
	h.settle()
	rows := h.kept()
	if len(rows) != 1 || rows[0].KeepUntil == nil || rows[0].KeepUntil.Sub(rows[0].StartedAt.Time).Round(24*time.Hour) != 60*24*time.Hour {
		t.Errorf("%+v", rows)
	}
}

// The recording rules hold for a message (#546): a notice they ask for
// plays first, and a caller who objects to it is not recorded; nor is one
// who gave no yes to a flow's question on the same call, nor anyone while
// the storage is full. No mail carries a recording then.
func TestTheRecordingRulesHoldForAMessage(t *testing.T) {
	notice := recording.RuleRow{Name: "All", AppliesTo: recording.AppliesServer, Direction: recording.DirectionAll,
		Mode: recording.ModeOnDemand, Announcement: recording.AnnounceNoticeKey, ObjectionKey: "5"}
	for _, tc := range []struct {
		name   string
		doc    Document
		change func(*recording.Settings)
		rules  []recording.RuleRow
		act    func(h *recorded)
		first  string
		kept   int
		why    string
		event  string
	}{
		{name: "heard the notice", doc: messageFlow("message"), rules: []recording.RuleRow{notice}, act: func(h *recorded) {},
			first: "recording.notice_key", kept: 1},
		{name: "objected", doc: messageFlow("message"), rules: []recording.RuleRow{notice}, act: func(h *recorded) { h.trunk.SendDTMF("5") },
			first: "recording.notice_key", why: "objected"},
		{name: "another key", doc: messageFlow("message"), rules: []recording.RuleRow{notice}, act: func(h *recorded) { h.trunk.SendDTMF("4") },
			first: "recording.notice_key", kept: 1},
		{name: "no yes to the flow's question", doc: askedFlow(), act: func(h *recorded) { h.advance(20 * time.Second) },
			first: "2100", why: "objected"},
		{name: "storage full", doc: messageFlow("message"), change: func(s *recording.Settings) { s.QuotaBytes = 1 },
			act: func(h *recorded) {}, why: recording.MessageStorageFull, event: eventlog.CodeMessageNoRoom},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := storetest.Migrated(t)
			if tc.why == recording.MessageStorageFull {
				if _, err := db.Exec(context.Background(), `INSERT INTO recordings (id, call_id, reason, started_at, state, size_bytes, created_at)
					VALUES ('aaaaaaaaaaaaaaaa', 'old', 'rule', '2027-01-01T00:00:00.000Z', 'failed', 100, '2027-01-01T00:00:00.000Z')`); err != nil {
					t.Fatal(err)
				}
			}
			h := newRecorded(t, db, tc.doc, tc.change, tc.rules...)
			withAsk := map[string]float64{"recording.ask_key": 2100, "recording.objected": 2200, "flow.recorded": 2400}
			for k, v := range tones {
				withAsk[k] = v
			}
			h.rt.Speaker = ToneSpeaker{Dir: "/t", Tones: withAsk}
			h.svc.CheckStorage(context.Background())
			h.callIn()
			if tc.first != "" {
				if got := h.plays(); len(got) != 1 || got[0] != tc.first {
					t.Fatalf("first plays %v", got)
				}
			}
			tc.act(h)
			h.advance(12 * time.Second)
			h.trunk.HangUp()
			h.settle()
			kept := 0
			for _, r := range h.kept() {
				if r.Reason == recording.ReasonFlowMessage {
					kept++
				}
			}
			// A caller whose message was not kept hears that, and nobody
			// tells them it was
			said := strings.Join(h.plays(), " ")
			sorry := map[string]string{"": "", "objected": "2200", recording.MessageStorageFull: "1400"}[tc.why]
			if sorry != "" && !strings.Contains(said, sorry) || tc.kept == 0 && strings.Contains(said, "2400") {
				t.Errorf("the caller heard %q", said)
			}
			if kept != tc.kept {
				t.Errorf("%d messages kept, want %d", kept, tc.kept)
			}
			why := ""
			for _, s := range h.record("c1").Segments {
				if s.Kind == "recording" {
					why = s.Result
				}
			}
			if why != tc.why {
				t.Errorf("the call says %q, want %q", why, tc.why)
			}
			// The administrators hear of what failed, not of who objected
			if got := strings.Join(h.events(), " "); got != tc.event {
				t.Errorf("events %q, want %q", got, tc.event)
			}
			for _, m := range h.mails() {
				if tc.kept == 0 && strings.Count(m, "|") > 2 {
					t.Errorf("a mail with a recording: %q", m)
				}
			}
			h.clean()
		})
	}
}

// A notice that breaks off was not heard: the step records nothing and says
// so, as with a notice that cannot play at all.
func TestANoticeThatFailsRecordsNothing(t *testing.T) {
	h := newRecorded(t, storetest.Migrated(t), messageFlow("message"), nil, recording.RuleRow{Name: "All", AppliesTo: recording.AppliesServer,
		Direction: recording.DirectionAll, Mode: recording.ModeOnDemand, Announcement: recording.AnnounceNotice})
	h.callIn()
	if got := h.plays(); !slices.Equal(got, []string{"recording.notice"}) {
		t.Fatalf("plays %v", got)
	}
	if err := h.eng.WithCall(context.Background(), "c1", func(c *engine.Call) error {
		a := c.App().(*app)
		a.Event(c, c.Caller(), asterisk.PlaybackFinished{Playback: asterisk.Playback{ID: a.playback, State: asterisk.PlaybackFailed}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(12 * time.Second)
	h.trunk.HangUp()
	if rows := h.kept(); len(rows) != 0 {
		t.Errorf("%d messages kept", len(rows))
	}
	if !slices.ContainsFunc(h.record("c1").Segments, func(s engine.Segment) bool {
		return s.Kind == segmentRecording && s.Result == recording.MessageNoNotice
	}) {
		t.Errorf("the call does not say why: %+v", h.record("c1").Segments)
	}
	if got := h.events(); !slices.Equal(got, []string{eventlog.CodeMessageNoNotice}) {
		t.Errorf("events %q", got)
	}
}

// Asterisk ends the notice as failed too when the caller hangs up while it
// plays: nothing is lost then.
func TestHangingUpInTheNoticeLosesNoMessage(t *testing.T) {
	h := newRecorded(t, storetest.Migrated(t), messageFlow("message"), nil, recording.RuleRow{Name: "All", AppliesTo: recording.AppliesServer,
		Direction: recording.DirectionAll, Mode: recording.ModeOnDemand, Announcement: recording.AnnounceNotice})
	h.callIn()
	if err := h.eng.WithCall(context.Background(), "c1", func(c *engine.Call) error {
		a := c.App().(*app)
		a.Event(c, c.Caller(), asterisk.PlaybackFinished{Playback: asterisk.Playback{ID: a.playback, State: asterisk.PlaybackFailed}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.trunk.HangUp()
	if got := h.events(); len(got) != 0 {
		t.Errorf("events %q", got)
	}
}

// A message that could not be recorded takes the step's own output where the
// flow connects it (#2828), and the flow speaks: here for a full storage, and
// for a caller who objected, who hears only that they are not recorded.
func TestAMessageThatIsNotKeptTakesItsOwnOutput(t *testing.T) {
	notice := recording.RuleRow{Name: "All", AppliesTo: recording.AppliesServer, Direction: recording.DirectionAll,
		Mode: recording.ModeOnDemand, Announcement: recording.AnnounceNoticeKey, ObjectionKey: "5"}
	for _, tc := range []struct {
		name  string
		rules []recording.RuleRow
		quota int64
		key   string
		said  []string
	}{
		{name: "storage full", quota: 1, said: []string{"1400+1000"}},
		{name: "objected", rules: []recording.RuleRow{notice}, key: "5", said: []string{"recording.notice_key", "2200", "1000"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := storetest.Migrated(t)
			if tc.quota > 0 {
				if _, err := db.Exec(context.Background(), `INSERT INTO recordings (id, call_id, reason, started_at, state, size_bytes, created_at)
					VALUES ('aaaaaaaaaaaaaaaa', 'old', 'rule', '2027-01-01T00:00:00.000Z', 'failed', 100, '2027-01-01T00:00:00.000Z')`); err != nil {
					t.Fatal(err)
				}
			}
			h := newRecorded(t, db, withNotKept(), func(s *recording.Settings) { s.QuotaBytes = tc.quota }, tc.rules...)
			withSorry := maps.Clone(tones)
			withSorry["recording.objected"] = 2200
			h.rt.Speaker = ToneSpeaker{Dir: "/t", Tones: withSorry}
			h.svc.CheckStorage(context.Background())
			h.callIn()
			if tc.key != "" {
				h.trunk.SendDTMF(tc.key)
			}
			h.advance(12 * time.Second)
			if got := h.plays(); !slices.Equal(got, tc.said) {
				t.Errorf("the caller heard %q, want %q", got, tc.said)
			}
			if got := steps(h.record("c1")); !slices.Contains(got, "record:rec=not_kept") {
				t.Errorf("steps %q", got)
			}
			h.clean()
		})
	}
}

// busyRecorder is a recording part that is busy until free is closed.
type busyRecorder struct {
	Recorder
	free chan struct{}
}

func (b busyRecorder) KeepMessage(ctx context.Context, m recording.Message) error {
	select {
	case <-b.free:
	case <-ctx.Done():
	}
	return b.Recorder.KeepMessage(ctx, m)
}

// A caller does not wait for a recording part that is busy (#2830): the flow
// goes on, the message is saved beside the call, and the mail goes out with
// it once it is.
func TestACallerDoesNotWaitForABusyRecorder(t *testing.T) {
	defer func(d time.Duration) { keepWait = d }(keepWait)
	keepWait = 10 * time.Millisecond
	h := newRecorded(t, storetest.Migrated(t), messageFlow("message"), nil)
	busy := busyRecorder{h.svc, make(chan struct{})}
	h.rt.Recorder = busy
	h.callIn()
	h.advance(9 * time.Second)
	h.trunk.SendDTMF("#")
	began := time.Now()
	for !strings.Contains(strings.Join(h.plays(), " "), "recording:") {
		if time.Since(began) > 10*time.Second {
			t.Fatalf("the caller waits; they heard %q", h.plays())
		}
		if err := h.eng.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := h.mails(); len(got) != 0 {
		t.Errorf("mails before the message is saved: %q", got)
	}
	close(busy.free)
	h.rt.Wait()
	rows := h.kept()
	if len(rows) != 1 || rows[0].State != recording.StateReady {
		t.Fatalf("%+v", rows)
	}
	if got := h.mails(); len(got) != 1 || !strings.HasSuffix(got[0], "|"+rows[0].ID) {
		t.Errorf("mails %q", got)
	}
	h.trunk.HangUp()
	h.settle()
	if got := h.message(); got != messageKept {
		t.Errorf("the call says %q", got)
	}
}

// message is what the call's record says of its message.
func (h *recorded) message() (why string) {
	for _, s := range h.record("c1").Segments {
		if s.Kind == segmentRecording {
			why = s.Result
		}
	}
	return why
}

// A message that is still being saved when the caller hangs up is saved all
// the same, and the record of the ended call says in the end what became of
// it (#2830).
func TestTheCallsRecordSaysWhatBecameOfAPendingMessage(t *testing.T) {
	defer func(d time.Duration) { keepWait = d }(keepWait)
	keepWait = 10 * time.Millisecond
	for _, lost := range []bool{false, true} {
		h := newRecorded(t, storetest.Migrated(t), messageFlow("message"), nil)
		busy := busyRecorder{h.svc, make(chan struct{})}
		h.rt.Recorder = busy
		h.callIn()
		h.advance(9 * time.Second)
		h.trunk.SendDTMF("#")
		for began := time.Now(); !strings.Contains(strings.Join(h.plays(), " "), "recording:"); time.Sleep(5 * time.Millisecond) {
			if time.Since(began) > 10*time.Second {
				t.Fatalf("the caller waits; they heard %q", h.plays())
			}
			if err := h.eng.Sync(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		h.trunk.HangUp()
		// Not settle, which waits for the message
		for began := time.Now(); h.record("c1").EndedAt.IsZero() && time.Since(began) < 10*time.Second; time.Sleep(5 * time.Millisecond) {
			if err := h.eng.Sync(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		if got := h.message(); got != messagePending {
			t.Errorf("while it is saved the call says %q", got)
		}
		want := messageKept
		if lost {
			want = recording.MessageNotKept
			// Neither the folder of the recordings nor the one they wait in
			// while that is away takes a file
			for _, dir := range []string{h.svc.Dir(), filepath.Join(filepath.Dir(h.svc.Dir()), recording.WaitingDir)} {
				if err := os.WriteFile(dir, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		close(busy.free)
		h.settle()
		if got := h.message(); got != want {
			t.Errorf("in the end the call says %q, want %q", got, want)
		}
	}
}

// slowRecorder is a recording part that has not saved a message in time.
type slowRecorder struct{ Recorder }

func (slowRecorder) KeepMessage(context.Context, recording.Message) error {
	return recording.ErrMessagePending
}

// A message that is not saved yet when the wait for it ends may be kept or
// not: the caller hears neither, the call's record says so, and the flow
// goes on as with a message, so the mail still names who called.
func TestAMessageNotSavedYetIsCalledNeitherKeptNorLost(t *testing.T) {
	d := messageFlow("message")
	for i, n := range d.Nodes {
		if n.ID == "bye" {
			d.Nodes[i].Config, _ = json.Marshal(DisconnectConfig{Prompts: []Item{{Prompt: "flow.recorded"}, {Prompt: "general.goodbye"}}})
		}
	}
	h := newRecorded(t, storetest.Migrated(t), d, nil)
	h.rt.Recorder = slowRecorder{h.svc}
	withThanks := maps.Clone(tones)
	withThanks["flow.recorded"] = 2400
	h.rt.Speaker = ToneSpeaker{Dir: "/t", Tones: withThanks}
	h.callIn()
	h.advance(3 * time.Second)
	h.advance(6 * time.Second)
	h.trunk.SendDTMF("#")
	h.advance(12 * time.Second)
	// Tone by tone: the name of a recording is random and can hold any digits
	said := strings.FieldsFunc(strings.Join(h.plays(), " "), func(r rune) bool { return r == ' ' || r == '+' })
	if slices.Contains(said, "2400") || slices.Contains(said, "1400") || len(said) == 0 || said[len(said)-1] != "1100" {
		t.Errorf("the caller heard %q", said)
	}
	if got := h.mails(); len(got) != 1 {
		t.Errorf("mails %q", got)
	}
	why := ""
	for _, s := range h.record("c1").Segments {
		if s.Kind == segmentRecording {
			why = s.Result
		}
	}
	if why != messagePending {
		t.Errorf("the call says %q", why)
	}
	h.trunk.HangUp()
	h.settle()
}

// askedFlow asks before it records, and leads to the message either way.
func askedFlow() Document {
	return newFlow().variable("message", "string", "").node("start", TypeStart, StartConfig{}).
		node("ask", TypeMenu, MenuConfig{Prompts: []Item{{Prompt: "recording.ask_key", Vars: map[string]string{"key": "'1'"}}},
			Options: []string{"1"}, TimeoutSeconds: 5, Repeats: 0, MaxInvalid: 1}).
		node("agreed", TypeRecordCall, RecordCallConfig{Record: "yes"}).edge("agreed", "next", "rec").
		node("rec", TypeRecord, RecordConfig{Prompts: prompt("flow.record_after_tone"), Variable: "message", MaxSeconds: 60, SilenceSeconds: 5}).
		node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Message", Body: "x", Recording: "message"}).
		node("bye", TypeDisconnect, bye()).
		edge("start", "next", "ask").edge("ask", "1", "agreed").edge("ask", "timeout", "rec").edge("ask", "invalid", "rec").
		edge("rec", "recorded", "mail").edge("rec", "empty", "mail").edge("mail", "sent", "bye").edge("mail", "failed", "bye").Document
}
