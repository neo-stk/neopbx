package calling

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A person's own calls by extension are those since they got it: after the
// extension goes to someone else, the calls of the previous person are not
// the new person's own, in the list, one by one or as missed calls.
func TestOwnCallsStartWhenThePersonGotTheExtension(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		ada, ben := f.account("ada", f.main), f.account("ben", f.main)
		xid := f.extension("201", f.main)
		x, err := GetExtension(f.ctx, db, xid)
		if err != nil {
			t.Fatal(err)
		}
		x.AccountID = &ada
		f.tx(func(tx *store.Tx) error { _, err := f.s.UpdateExtension(f.ctx, tx, x); return err })

		now := time.Now().UTC()
		f.s.now = func() time.Time { return now }
		own := idText(xid)
		call := func(id string, at time.Time) {
			t.Helper()
			j := NewJournal(db)
			rec := engine.CallRecord{ID: id, Direction: engine.DirectionInbound, StartedAt: at, EndedAt: at.Add(time.Minute),
				Outcome: engine.OutcomeNoAnswer, EndedBy: engine.EndedByCaller,
				From: engine.Party{Number: "+493023125011"}, To: engine.Party{ExtensionID: own, Extension: "201"}}
			if err := j.Save(f.ctx, rec); err != nil {
				t.Fatal(err)
			}
			if err := j.Flush(f.ctx); err != nil {
				t.Fatal(err)
			}
		}
		call("before", now.Add(-time.Hour))
		x, _ = GetExtension(f.ctx, db, xid)
		x.AccountID = &ben
		f.tx(func(tx *store.Tx) error { _, err := f.s.UpdateExtension(f.ctx, tx, x); return err })
		call("after", now.Add(time.Minute))

		x, _ = GetExtension(f.ctx, db, xid)
		if x.AccountSince == nil || !x.AccountSince.Equal(now.Truncate(time.Millisecond)) {
			t.Fatalf("account since %v, want %v", x.AccountSince, now)
		}
		none := access.Scope{}
		items, _, err := ListCalls(f.ctx, db, none, CallFilter{Own: own, OwnSince: x.AccountSince}, 50, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 || items[0].ID != "after" {
			t.Fatalf("own calls %v", ids(items))
		}
		if _, found, err := GetVisibleCall(f.ctx, db, "before", none, none, own, x.AccountSince); err != nil || found {
			t.Fatalf("the previous person's call is the new person's: %v %v", found, err)
		}
		if _, found, err := GetVisibleCall(f.ctx, db, "after", none, none, own, x.AccountSince); err != nil || !found {
			t.Fatalf("the new person's own call: %v %v", found, err)
		}
		missed, err := CountUnseenMissedCalls(f.ctx, db, ben, own)
		if err != nil || missed.Unseen != 1 {
			t.Fatalf("missed %+v %v, want only the new person's", missed, err)
		}

		// A recording of the earlier call is not the new person's either,
		// also for one who may see the call itself (call.view): no flag,
		// no recording id, not under "recorded".
		f.tx(func(tx *store.Tx) error {
			at := store.TimeValue(now.Add(-time.Hour))
			if _, err := tx.Exec(f.ctx, `INSERT INTO recordings (id, call_id, reason, started_at, state, transcript_state, created_at)
				VALUES ('rec-before', 'before', 'always', ?, 'ready', 'done', ?)`, at, at); err != nil {
				return err
			}
			_, err := tx.Exec(f.ctx, `INSERT INTO recording_parties (recording_id, extension_id) VALUES ('rec-before', ?)`, xid)
			return err
		})
		acc := CallNameAccess{OwnExtensionID: xid, OwnSince: x.AccountSince}
		c, found, err := GetVisibleCall(f.ctx, db, "before", access.Scope{All: true}, none, own, x.AccountSince)
		if err != nil || !found {
			t.Fatalf("the call through call.view: %v %v", found, err)
		}
		list := []Call{c}
		if err := ResolveCallListMeta(f.ctx, db, list, acc); err != nil {
			t.Fatal(err)
		}
		if list[0].HasRecording || list[0].HasTranscript {
			t.Errorf("the previous person's recording shows: recording %v, transcript %v", list[0].HasRecording, list[0].HasTranscript)
		}
		recorded, _, err := ListCalls(f.ctx, db, access.Scope{All: true}, CallFilter{Own: own, OwnSince: x.AccountSince, Recorded: true}, 50, 0)
		if err != nil || len(recorded) != 0 {
			t.Errorf("recorded calls %v %v", ids(recorded), err)
		}
	})
}

func ids(calls []Call) []string {
	var out []string
	for _, c := range calls {
		out = append(out, c.ID)
	}
	return out
}
