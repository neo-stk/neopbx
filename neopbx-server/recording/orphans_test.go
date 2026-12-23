package recording

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// recordedWithoutRow records a call of Ada and Ben for five seconds while
// the database takes no entries, and hangs up; its audio is with Asterisk.
func recordedWithoutRow(t *testing.T) (h *harness, accept func()) {
	t.Helper()
	h = newEngineHarness(t, []Rule{serverRule(ModeAlways)}, nil)
	a := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	b := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{})
	accept = h.rejectRows()
	a.Dial("202")
	h.settle()
	b.Answer()
	h.advance(5 * time.Second)
	a.HangUp()
	h.advance(time.Second)
	if n := h.stored(); n == 0 {
		t.Fatal("no audio with Asterisk")
	}
	return h, accept
}

func (h *harness) stored() int {
	h.t.Helper()
	names, err := h.ast.StoredRecordings(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	return len(names)
}

// journalled writes the call into the store's journal, as calling.Journal
// does, with the segment that names its recording.
func (h *harness) journalled(id string) {
	h.t.Helper()
	rec := h.firstCall()
	at := store.TimeValue(rec.StartedAt)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO calls (id, department_id, direction, from_number, from_extension_id, to_number, to_extension_id, started_at)
			VALUES ('c1', 10, 'internal', '201', '1', '202', '2', ?)`, []any{at}},
		{`INSERT INTO call_legs (call_id, position, channel_id, role, extension_id, started_at) VALUES ('c1', 0, 'x', 'caller', '1', ?)`, []any{at}},
		{`INSERT INTO call_legs (call_id, position, channel_id, role, extension_id, started_at, answered_at) VALUES ('c1', 1, 'y', 'callee', '2', ?, ?)`, []any{at, at}},
		{`INSERT INTO call_legs (call_id, position, channel_id, role, extension_id, started_at) VALUES ('c1', 2, 'z', 'callee', '3', ?)`, []any{at}},
		{`INSERT INTO call_segments (call_id, position, kind, started_at, recording_id) VALUES ('c1', 0, 'recording', ?, ?)`, []any{at, id}},
	} {
		if _, err := h.db.Exec(h.t.Context(), q.sql, q.args...); err != nil {
			h.t.Fatal(err)
		}
	}
}

func (h *harness) firstCall() engine.CallRecord {
	h.t.Helper()
	all := h.journal.All()
	if len(all) != 1 {
		h.t.Fatalf("%d calls", len(all))
	}
	return all[0]
}

func (h *harness) span() string {
	h.t.Helper()
	for _, s := range h.firstCall().Segments {
		if s.RecordingID != "" {
			return s.RecordingID
		}
	}
	h.t.Fatal("the call names no recording")
	return ""
}

// The entry of a recording that was not written before the server stopped is
// made again from the call, with who talked (#2836).
func TestARecordingWithoutAnEntryIsFoundAfterARestart(t *testing.T) {
	h, accept := recordedWithoutRow(t)
	id := h.span()
	h.journalled(id)
	accept()
	h.asteriskForgets()
	next := h.newService()
	if !next.recover(t.Context()) {
		t.Fatal("not done")
	}
	h.svc = next
	rows := h.recordings()
	if len(rows) != 1 {
		t.Fatalf("rows %+v", rows)
	}
	r := rows[0]
	if r.ID != id || r.CallID != "c1" || r.State != StateReady || r.Reason != ReasonRecovered || r.From.Number != "201" || r.To.Number != "202" || r.DurationMS < 4000 {
		t.Errorf("row %+v", r)
	}
	// The retention applies to it as to any other
	if r.KeepUntil == nil {
		t.Error("nothing ever deletes it")
	}
	var parties int
	if err := h.db.QueryRow(t.Context(), `SELECT COUNT(*) FROM recording_parties WHERE recording_id = ? AND extension_id IN (1, 2)`, id).Scan(&parties); err != nil || parties != 2 {
		t.Errorf("%d parties, %v; want the two who talked", parties, err)
	}
	if n, err := WithoutCall(t.Context(), h.db); n != 0 || err != nil {
		t.Errorf("%d without a call, %v", n, err)
	}
	if n := h.stored(); n != 0 || len(h.wavFiles()) != 1 {
		t.Errorf("%d with Asterisk, files %v", n, h.wavFiles())
	}
	// Once more finds nothing new
	if !next.recover(t.Context()) || len(h.recordings()) != 1 {
		t.Error("the second look made another")
	}
}

// One found again from a call to a help line or an emergency call keeps that
// it gets no transcript, also once the journal has forgotten the call.
func TestAFoundRecordingKeepsThatItGetsNoTranscript(t *testing.T) {
	for _, column := range []string{"help_line", "emergency"} {
		h, accept := recordedWithoutRow(t)
		id := h.span()
		h.journalled(id)
		accept()
		h.asteriskForgets()
		if _, err := h.db.Exec(t.Context(), `UPDATE calls SET `+column+` = 1`); err != nil {
			t.Fatal(err)
		}
		if !h.newService().recover(t.Context()) {
			t.Fatal("not done")
		}
		if never, _ := h.marks(id); never != 1 {
			t.Errorf("%s: the recording may get a transcript", column)
		}
	}
}

// The same holds for one from an outside caller within the hour after an
// emergency call, who may be the emergency service calling back.
func TestAFoundRecordingOfACallBackGetsNoTranscript(t *testing.T) {
	for _, tc := range []struct {
		direction string
		since     time.Duration
		never     int
	}{{"inbound", 10 * time.Minute, 1}, {"inbound", 2 * time.Hour, 0}, {"internal", 10 * time.Minute, 0}} {
		h, accept := recordedWithoutRow(t)
		id := h.span()
		h.journalled(id)
		accept()
		h.asteriskForgets()
		at := h.firstCall().StartedAt.Add(-tc.since)
		if _, err := h.db.Exec(t.Context(), `UPDATE calls SET direction = ?`, tc.direction); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.Exec(t.Context(), `INSERT INTO calls (id, department_id, direction, emergency, started_at, ended_at) VALUES ('e1', 1, 'emergency', 1, ?, ?)`,
			store.TimeValue(at.Add(-time.Minute)), store.TimeValue(at)); err != nil {
			t.Fatal(err)
		}
		if !h.newService().recover(t.Context()) {
			t.Fatal("not done")
		}
		if never, _ := h.marks(id); never != tc.never {
			t.Errorf("%s, %v after an emergency call: no_transcript %d, want %d", tc.direction, tc.since, never, tc.never)
		}
	}
}

// Audio nobody can name a call for is listed too, so it can be heard and
// deleted, and Home counts it.
func TestARecordingWithoutItsCallIsListed(t *testing.T) {
	h, accept := recordedWithoutRow(t)
	accept()
	h.asteriskForgets()
	next := h.newService()
	if !next.recover(t.Context()) {
		t.Fatal("not done")
	}
	h.svc = next
	rows := h.recordings()
	if len(rows) != 1 || rows[0].State != StateReady || rows[0].CallID != "" || !rows[0].StartedAt.Equal(h.clk.Now()) {
		t.Fatalf("rows %+v", rows)
	}
	if n, err := WithoutCall(t.Context(), h.db); n != 1 || err != nil {
		t.Errorf("%d without a call, %v", n, err)
	}
}

// While Asterisk still runs, its entry is the one the database did not take:
// with the rule that started it, who talked, and its end (#2897).
func TestARecordingWithoutAnEntryGetsTheOneItHad(t *testing.T) {
	h, accept := recordedWithoutRow(t)
	id := h.span()
	accept()
	next := h.newService()
	if !next.recover(t.Context()) {
		t.Fatal("not done")
	}
	h.svc = next
	rows := h.recordings()
	if len(rows) != 1 || rows[0].ID != id || rows[0].Reason != ReasonRule || rows[0].CallID != "c1" || rows[0].From.Number != "201" ||
		len(rows[0].ExtensionIDs) != 2 || rows[0].State != StateReady || rows[0].EndedAt == nil {
		t.Fatalf("rows %+v", rows)
	}
	if v, _ := h.ast.GlobalVariable(t.Context(), spanPrefix+id); v != "" {
		t.Errorf("Asterisk still keeps %s", v)
	}
}

// A recording somebody deleted does not come back at the next start, whether
// Asterisk could drop its audio then or not.
func TestADeletedRecordingIsNotFoundAgain(t *testing.T) {
	for name, reachable := range map[string]bool{"Asterisk answers": true, "Asterisk is away": false} {
		t.Run(name, func(t *testing.T) {
			h, accept := recordedWithoutRow(t)
			accept()
			h.svc.saveWaiting()
			row := h.recordings()[0]
			// Its file could not be made, so the audio stays with Asterisk
			if _, err := h.db.Exec(t.Context(), `UPDATE recordings SET state = ?, error = 'file_failed' WHERE id = ?`, StateFailed, row.ID); err != nil {
				t.Fatal(err)
			}
			if !reachable {
				h.svc.SetPort(nil)
			}
			run := h.svc.NewRemoval()
			run.Deleted = func(tx *store.Tx, row Row, _ *Copy) error {
				return auditlog.Write(t.Context(), tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "recording.deleted", TargetType: "recording", TargetID: row.ID})
			}
			if err := run.Remove(t.Context(), row); err != nil {
				t.Fatal(err)
			}
			if n := h.stored(); reachable && n != 0 {
				t.Errorf("%d tracks stay with Asterisk", n)
			}
			next := h.newService()
			next.recover(t.Context())
			if rows := h.recordings(); len(rows) != 0 || h.stored() != 0 {
				t.Errorf("it is back: %+v, %d tracks", rows, h.stored())
			}
		})
	}
}

// A found recording ends where the journal says it was stopped, however long
// Asterisk went on writing.
func TestAFoundRecordingKeepsItsCut(t *testing.T) {
	h, accept := recordedWithoutRow(t)
	id := h.span()
	h.journalled(id)
	if _, err := h.db.Exec(t.Context(), `UPDATE call_segments SET ended_at = ?, result = 'parties_changed' WHERE recording_id = ?`,
		store.TimeValue(h.firstCall().StartedAt.Add(2*time.Second)), id); err != nil {
		t.Fatal(err)
	}
	accept()
	h.asteriskForgets()
	if !h.newService().recover(t.Context()) {
		t.Fatal("not done")
	}
	if rows := h.recordings(); len(rows) != 1 || rows[0].State != StateReady || rows[0].DurationMS != 2000 {
		t.Errorf("rows %+v; want the two seconds before the stop", rows)
	}
}

// One this server waits for itself, and one Asterisk still writes, are left
// alone.
func TestARunningRecordingIsNotFound(t *testing.T) {
	h, accept := recordedWithoutRow(t)
	if h.svc.recover(t.Context()); len(h.recordings()) != 0 {
		t.Fatal("made an entry for a recording that still waits in memory")
	}
	accept()
	h.svc.Sync(t.Context())
	if rows := h.recordings(); len(rows) != 1 || rows[0].Reason != ReasonRule {
		t.Errorf("rows %+v", rows)
	}
}

// A server that stops writes the entries that wait first.
func TestAServerThatStopsWritesTheWaitingEntries(t *testing.T) {
	h, accept := recordedWithoutRow(t)
	accept()
	h.svc.saveWaiting()
	rows := h.recordings()
	if len(rows) != 1 || rows[0].Reason != ReasonRule || rows[0].CallID != "c1" || rows[0].EndedAt == nil {
		t.Fatalf("rows %+v", rows)
	}
	next := h.newService()
	next.recover(t.Context())
	if rows := h.recordings(); len(rows) != 1 || rows[0].State != StateReady || rows[0].Reason != ReasonRule {
		t.Errorf("after the next start: %+v", rows)
	}
}

// A call that goes on over the restart gets its entry when the next server
// takes it over.
func TestARecordingThatGoesOnGetsItsEntry(t *testing.T) {
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, nil)
	a := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	b := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{})
	accept := h.rejectRows()
	a.Dial("202")
	h.settle()
	b.Answer()
	h.advance(5 * time.Second)
	accept()
	h.restart()
	h.advance(5 * time.Second)
	a.HangUp()
	h.advance(5 * time.Second)
	rows := h.recordings()
	if len(rows) != 1 || rows[0].State != StateReady || rows[0].Reason != ReasonRule || rows[0].From.Number != "201" || rows[0].DurationMS < 9000 {
		t.Fatalf("rows %+v", rows)
	}
	h.assertClean()
}
