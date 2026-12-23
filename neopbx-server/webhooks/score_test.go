package webhooks

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// oneScore is a call with one recording in a department.
type oneScore struct {
	score      int
	department int64
	waiting    bool
}

func (o *oneScore) CallScore(_ context.Context, call string, covers func(int64) bool) (int, int64, bool, error) {
	if call != "c1" || !covers(o.department) {
		return 0, 0, false, nil
	}
	if o.waiting {
		return 0, 0, true, nil
	}
	return o.score, o.department, false, nil
}

func (r *rig) sendScores(w Webhook, on bool) {
	r.t.Helper()
	err := r.db.InTx(context.Background(), func(tx *store.Tx) error {
		_, err := r.s.Update(context.Background(), tx, owner, w.id(), Input{Name: w.Name, URL: w.URL, Events: w.Events, DepartmentID: w.departmentID,
			AllowedNetworks: w.AllowedNetworks, Enabled: true, SendSentiment: on})
		return err
	})
	if err != nil {
		r.t.Fatal(err)
	}
}

func scoresIn(t *testing.T, recv *receiver) []any {
	t.Helper()
	var out []any
	for _, q := range recv.requests() {
		var p struct {
			Event struct{ Data map[string]any }
		}
		if err := json.Unmarshal(q.body, &p); err != nil {
			t.Fatal(err)
		}
		if p.Event.Data["id"] != "c1" {
			t.Fatalf("data %v", p.Event.Data)
		}
		v, there := p.Event.Data[ScoreMember]
		if !there {
			v = "absent"
		}
		out = append(out, v)
	}
	return out
}

// Only a webhook that takes the scores waits for one and gets it, once it
// is there; the others get the event at once and without it (#2844).
func TestTheScoreOfACallReachesTheWebhooksThatTakeIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r := newRig(t, db)
		ctx := t.Context()
		at := store.TimeValue(r.now)
		sales, err := db.Insert(ctx, `INSERT INTO departments (name, created_at, updated_at) VALUES ('Sales', ?, ?)`, at, at)
		if err != nil {
			t.Fatal(err)
		}
		scores := &oneScore{score: 2, department: sales, waiting: true}
		r.s.SetScores(scores)
		plain, takes, other := newReceiver(t), newReceiver(t), newReceiver(t)
		r.create("Plain", plain.URL, []string{TypeCallRecord}, 0)
		on, _ := r.create("Takes scores", takes.URL, []string{TypeCallRecord}, 0)
		// Its department is the call's, the recording is another's
		elsewhere, _ := r.create("Of the default department", other.URL, []string{TypeCallRecord}, 1)
		r.sendScores(on, true)
		r.sendScores(elsewhere, true)
		emit := func() {
			r.s.Emit(ctx, TypeCallRecord, "1", map[string]any{"id": "c1"})
			r.step()
		}
		want := func(what string, recv *receiver, n int, last any) {
			t.Helper()
			got := scoresIn(t, recv)
			if len(got) != n || n > 0 && got[n-1] != last {
				t.Fatalf("%s: %v, want %d with %v", what, got, n, last)
			}
		}
		emit()
		want("without the switch", plain, 1, "absent")
		want("of another department", other, 1, "absent")
		want("while the score is made", takes, 0, nil)
		if d := r.deliveries(on)[0]; d.Status != StatusPending || d.Attempts != 0 {
			t.Fatalf("the waiting delivery: %+v", d)
		}
		scores.waiting = false
		r.advance(11 * time.Second)
		r.step()
		want("once it is there", takes, 1, float64(2))
		want("without the switch", plain, 1, "absent")

		// Who may read calls but not recordings does not see the body of a
		// delivery with a score, and does not send it again
		clerk := access.TestGrants(map[int64][]string{1: {"call.view"}, sales: {"call.view"}})
		d := r.deliveries(on)[0]
		got, err := GetDelivery(ctx, db, clerk, on.id(), deliveryNumber(d))
		if err != nil || !got.BodyHidden || got.Request.Body != "" {
			t.Errorf("a clerk reads the score: %+v %v", got, err)
		}
		// The log outlives the recording, so it never has the score, nor the
		// signature of the body that had it
		var body, headers, answer string
		if err := db.QueryRow(ctx, `SELECT request_body, request_headers, response_body FROM webhook_deliveries WHERE id = ?`, deliveryNumber(d)).
			Scan(&body, &headers, &answer); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(body, `"id":"c1"`) || strings.Contains(body+answer, ScoreMember) || strings.Contains(headers, HeaderSignature) {
			t.Errorf("the log keeps %s, %s and %s", body, headers, answer)
		}
		if _, err := r.s.Redeliver(ctx, clerk, on.id(), deliveryNumber(d)); !errors.Is(err, ErrScoresNotAllowed) {
			t.Errorf("a clerk sends the score again: %v", err)
		}

		// No score comes: the event goes without one after ScoreWait
		scores.waiting = true
		emit()
		r.advance(ScoreWait - time.Second)
		r.step()
		want("before the wait is over", takes, 1, float64(2))
		r.advance(12 * time.Second)
		r.step()
		want("after the wait", takes, 2, "absent")

		// Switched off while the event waits: no score, though it is there
		emit()
		want("waits again", takes, 2, "absent")
		r.sendScores(on, false)
		scores.waiting = false
		r.advance(11 * time.Second)
		r.step()
		want("after the switch went off", takes, 3, "absent")
	})
}

func deliveryNumber(d Delivery) int64 {
	id, _ := ParseID(d.ID)
	return id
}
