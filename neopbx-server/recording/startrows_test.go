package recording

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// What the database says of the recordings a former server left, on both
// databases: one read before the calls are taken over, and the answer to many
// questions at once.
func TestWhatTheDatabaseSaysAtAStart(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		s, err := New(Options{Store: db, MediaDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO conference_rooms (id, department_id, number, name, created_at, updated_at)
			VALUES (1, (SELECT MIN(id) FROM departments), '800', 'Weekly call', ?, ?)`, store.TimeValue(start), store.TimeValue(start)); err != nil {
			t.Fatal(err)
		}
		at := s.o.Now()
		const runs, stopped, room, never, deleted = "00000000000000a1", "00000000000000a2", "00000000000000a3", "00000000000000a4", "00000000000000a5"
		for _, m := range []started{
			{ID: runs, CallID: "c1", Direction: DirectionInternal, Reason: ReasonRule, At: at, Tracks: []string{"npr-" + runs + "-m"}},
			{ID: stopped, CallID: "c2", Direction: DirectionInternal, Reason: ReasonRule, At: at},
			{ID: room, RoomID: "1", Direction: DirectionInternal, Reason: ReasonRule, At: at},
		} {
			if err := s.insertRow(ctx, m); err != nil {
				t.Fatal(err)
			}
		}
		for _, e := range []ended{{ID: stopped, At: at, LimitMS: 2000}, {ID: room, At: at, LimitMS: 3000, Cut: Cut{Reason: CutHalted, From: at}}} {
			if ok, err := writeEnd(ctx, db, e); !ok || err != nil {
				t.Fatal(ok, err)
			}
		}
		if err := auditlog.Write(ctx, db, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "recording.deleted", TargetType: "recording", TargetID: deleted}); err != nil {
			t.Fatal(err)
		}
		if err := s.Preload(ctx); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			id, call, room string
			unsaved        bool
			want           verdict
		}{
			{id: runs, call: "c1", want: spanRuns}, {id: runs, call: "c9", want: spanForeign}, {id: stopped, call: "c2", want: spanOver},
			{id: room, room: "1", want: spanOver}, {id: never, call: "c4", unsaved: true, want: spanAsked}, {id: "no id", call: "c1", want: spanForeign},
		} {
			got, row := s.verdictOf(c.id, c.call, c.room, c.unsaved, nil)
			if got != c.want || c.id == room && row.cut.Reason != CutHalted {
				t.Errorf("%s of %s%s: %v %+v, want %v", c.id, c.call, c.room, got, row, c.want)
			}
		}
		if left := s.atStart.Load().byCall["c1"]; len(left) != 1 || left[0].ID != runs || len(left[0].Tracks) != 1 {
			t.Errorf("the recordings of c1 that run: %+v", left)
		}
		out, err := s.lookAll(ctx, []look{{span: runs, call: "c1", runs: true}, {span: stopped, call: "c2", runs: true}, {span: room, room: "1"},
			{span: never, call: "c4", unsaved: true}, {span: deleted, call: "c5", unsaved: true}, {journal: never, call: "c6"}, {journal: deleted, call: "c7"}})
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range []bool{true, false, false, true, false, false, false} {
			if out[i].runs != want {
				t.Errorf("answer %d says that it goes on: %v, want %v", i, out[i].runs, want)
			}
		}
		if len(out[0].running) != 1 || len(out[1].running) != 0 || out[1].row.limitMS != 2000 || out[2].row.cut.Reason != CutHalted || !out[5].never || out[6].never {
			t.Errorf("answers %+v", out)
		}
	})
}
