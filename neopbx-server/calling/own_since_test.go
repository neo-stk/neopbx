package calling

import (
	"slices"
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
		bens, err := OwnOf(f.ctx, db, ben)
		if err != nil {
			t.Fatal(err)
		}
		none := access.Scope{}
		items, _, err := ListCalls(f.ctx, db, none, CallFilter{Own: bens}, 50, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 || items[0].ID != "after" {
			t.Fatalf("own calls %v", ids(items))
		}
		if _, found, err := GetVisibleCall(f.ctx, db, "before", none, none, bens); err != nil || found {
			t.Fatalf("the previous person's call is the new person's: %v %v", found, err)
		}
		if _, found, err := GetVisibleCall(f.ctx, db, "after", none, none, bens); err != nil || !found {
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
		acc := CallNameAccess{OwnExtensionID: xid, Own: bens}
		c, found, err := GetVisibleCall(f.ctx, db, "before", access.Scope{All: true}, none, bens)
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
		recorded, _, err := ListCalls(f.ctx, db, access.Scope{All: true}, CallFilter{Own: bens, Recorded: true}, 50, 0)
		if err != nil || len(recorded) != 0 {
			t.Errorf("recorded calls %v %v", ids(recorded), err)
		}
	})
}

// A finished call is of the person who had the extension when it joined the
// call (#2777), as the running call was: one that came to the extension
// after it changed hands is the new person's, also when it began before,
// and one that was on it stays with the person before.
func TestAFinishedCallIsOfWhoHadTheExtensionWhenItJoined(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		ada, ben := f.account("ada", f.main), f.account("ben", f.main)
		xid := f.extension("201", f.main)
		give := func(account *int64) {
			x, err := GetExtension(f.ctx, db, xid)
			if err != nil {
				t.Fatal(err)
			}
			x.AccountID = account
			f.tx(func(tx *store.Tx) error { _, err := f.s.UpdateExtension(f.ctx, tx, x); return err })
		}
		now := time.Now().UTC().Truncate(time.Millisecond)
		f.s.now = func() time.Time { return now.Add(-24 * time.Hour) }
		give(&ada)
		f.s.now = func() time.Time { return now }
		give(&ben)
		own := idText(xid)
		save := func(id string, joined ...time.Duration) {
			t.Helper()
			rec := engine.CallRecord{ID: id, Direction: engine.DirectionInbound, StartedAt: now.Add(-time.Minute), EndedAt: now.Add(time.Hour),
				Outcome: engine.OutcomeNoAnswer, EndedBy: engine.EndedByCaller, From: engine.Party{Number: "+493023125011"}, To: engine.Party{ExtensionID: own, Extension: "201"}}
			for _, at := range joined {
				rec.Legs = append(rec.Legs, engine.LegRecord{Role: engine.RoleCallee, ExtensionID: own, StartedAt: now.Add(at), EndedAt: rec.EndedAt})
			}
			f.tx(func(tx *store.Tx) error { return WriteCalls(f.ctx, tx, []engine.CallRecord{rec}) })
		}
		save("spans", -30*time.Second)
		save("came-later", 30*time.Second)
		save("both", -30*time.Second, 30*time.Second)
		save("never-rang")
		// It rang at the change: whoever answered after it talked there, and
		// a call the person before placed stays theirs whenever it was answered
		f.tx(func(tx *store.Tx) error {
			placed := engine.CallRecord{ID: "placed", Direction: engine.DirectionOutbound, StartedAt: now.Add(-10 * time.Second), EndedAt: now.Add(time.Hour),
				AnsweredAt: now.Add(10 * time.Second), Outcome: engine.OutcomeAnswered, EndedBy: engine.EndedByCaller,
				From: engine.Party{ExtensionID: own, Extension: "201"}, To: engine.Party{Number: "+493023125011"},
				Legs: []engine.LegRecord{{Role: engine.RoleCaller, ExtensionID: own, StartedAt: now.Add(-10 * time.Second), AnsweredAt: now.Add(10 * time.Second)}}}
			answered := placed
			answered.ID, answered.Direction = "answered", engine.DirectionInbound
			answered.From, answered.To, answered.AnsweredBy = placed.To, placed.From, &engine.Party{ExtensionID: own, Extension: "201"}
			answered.Legs = []engine.LegRecord{{Role: engine.RoleCallee, ExtensionID: own, StartedAt: now.Add(-10 * time.Second), AnsweredAt: now.Add(10 * time.Second)}}
			return WriteCalls(f.ctx, tx, []engine.CallRecord{placed, answered})
		})
		for who, want := range map[int64][]string{ada: {"both", "never-rang", "placed", "spans"}, ben: {"answered", "both", "came-later"}} {
			mine, err := OwnOf(f.ctx, db, who)
			if err != nil {
				t.Fatal(err)
			}
			list, _, err := ListCalls(f.ctx, db, access.Scope{}, CallFilter{Own: mine}, 50, 0)
			if err != nil {
				t.Fatal(err)
			}
			got := ids(list)
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("account %d has the calls %v, want %v", who, got, want)
			}
			for _, c := range list {
				if c.OwnExtensionID != own {
					t.Errorf("%s was theirs with %q, want %s", c.ID, c.OwnExtensionID, own)
				}
			}
			for _, at := range []time.Duration{-30 * time.Second, 30 * time.Second} {
				holder, err := f.s.Directory().Holder(f.ctx, own, now.Add(at))
				if err != nil || holder != map[bool]int64{true: ada, false: ben}[at < 0] {
					t.Errorf("the holder at %v is %d (%v)", at, holder, err)
				}
			}
		}
		missed, err := CountUnseenMissedCalls(f.ctx, db, ben, own)
		if err != nil || missed.Unseen != 2 {
			t.Errorf("Ben's missed calls %+v %v, want the two that rang for him", missed, err)
		}
		x, err := f.s.Directory().Extension(f.ctx, own)
		if err != nil || !x.HandedAt.Equal(now) {
			t.Errorf("handed over at %v (%v), want %v", x.HandedAt, err, now)
		}
		// The engine knows the person by every extension they have and had
		aid := f.extension("202", f.main)
		a, err := GetExtension(f.ctx, db, aid)
		if err != nil {
			t.Fatal(err)
		}
		a.AccountID = &ada
		f.tx(func(tx *store.Tx) error { _, err := f.s.UpdateExtension(f.ctx, tx, a); return err })
		f.s.Changed()
		x, err = f.s.Directory().Extension(f.ctx, idText(aid))
		if err != nil || !x.Person.Had(own, now.Add(-time.Second)) || x.Person.Had(own, now.Add(time.Second)) || !x.Person.Had(idText(aid), now.Add(time.Second)) {
			t.Errorf("Ada by her extensions: %+v (%v)", x.Person, err)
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
