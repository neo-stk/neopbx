package webhooks

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// #498: recording.ready reaches the webhooks of the recording's department
// and of the whole server, and no other department's. It names the
// recording and its call, holds nothing of the audio, and for a call to a
// help line no outside number (P86).
func TestARecordingReadyReachesTheWebhooksOfItsDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		r := newRig(t, db)
		owns, other, all := newReceiver(t), newReceiver(t), newReceiver(t)
		var second int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			second, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Sales"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		r.create("Main", owns.URL, []string{TypeRecordingReady}, 1)
		r.create("Sales", other.URL, []string{TypeRecordingReady}, second)
		r.create("All", all.URL, []string{TypeRecordingReady}, 0)
		at := store.TimeValue(r.now)
		add := func(id, call string, help int) {
			if _, err := db.Exec(ctx, `INSERT INTO recordings (id, call_id, department_id, direction, from_number, from_name,
				from_extension_id, to_number, to_name, reason, started_at, ended_at, duration_ms, state, file, sha256, created_at)
				VALUES (?, ?, 1, 'outbound', '301', 'Ben Schulz', '6', '+493023125017', 'Jana Weber', 'rule', ?, ?, 4000, 'ready',
				'recordings/2026/12/secret-place.wav', 'c0ffee', ?)`, id, call, at, at, at); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(ctx, `INSERT INTO calls (id, department_id, direction, started_at, help_line) VALUES (?, 1, 'outbound', ?, ?)`,
				call, at, help); err != nil {
				t.Fatal(err)
			}
		}
		add("aaaaaaaaaaaaaaaa", "c1", 0)
		add("bbbbbbbbbbbbbbbb", "c2", 1)

		bus := events.NewBus()
		run, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); r.s.Bridge(run, bus, BridgeOptions{AuditEvery: time.Hour}) }()
		t.Cleanup(func() { cancel(); <-done })
		time.Sleep(50 * time.Millisecond)
		// One that is gone by now sends nothing
		for _, id := range []string{"cccccccccccccccc", "aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb"} {
			bus.Publish(events.Event{Type: recording.EventReady, Data: map[string]string{"recording_id": id}})
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && (len(owns.requests()) < 2 || len(all.requests()) < 2) {
			r.step()
			time.Sleep(20 * time.Millisecond)
		}
		if a, b, c := len(owns.requests()), len(all.requests()), len(other.requests()); a != 2 || b != 2 || c != 0 {
			t.Fatalf("the department's webhook got %d, the server's %d, another department's %d; want 2, 2, 0", a, b, c)
		}
		got := map[string]RecordingReady{}
		for _, req := range owns.requests() {
			for _, no := range []string{"secret-place", "c0ffee", "/api/", "http"} {
				if strings.Contains(string(req.body[strings.Index(string(req.body), `"data"`):strings.Index(string(req.body), `"server"`)]), no) {
					t.Errorf("the event holds %q: %s", no, req.body)
				}
			}
			var p Payload
			var d RecordingReady
			if err := json.Unmarshal(req.body, &p); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(p.Event.Data, &d); err != nil || p.Event.DepartmentID != "1" {
				t.Fatalf("%s: %v", req.body, err)
			}
			got[d.RecordingID] = d
		}
		if d := got["aaaaaaaaaaaaaaaa"]; d.CallID != "c1" || d.HelpLine || d.From.ExtensionID != "6" || d.To.Number != "+493023125017" || d.DurationMS != 4000 {
			t.Errorf("the recording's event is %+v", d)
		}
		if d := got["bbbbbbbbbbbbbbbb"]; !d.HelpLine || d.To.Number != "" || d.To.Name != "" || d.From.Number != "301" {
			t.Errorf("the event of a call to a help line is %+v", d)
		}
	})
}
