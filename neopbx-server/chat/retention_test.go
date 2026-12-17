package chat

import (
	"errors"
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

var errDown = errors.New("the target does not answer")

// retain runs the chat's retention as the housekeeping job does, on the
// world's clock, with the files of deleted messages swept after it.
func (w *archiveWorld) retain(days int) {
	w.t.Helper()
	w.tx(func(tx *store.Tx) error {
		st, err := ReadSettings(w.ctx, tx)
		if err != nil {
			return err
		}
		st.RetentionDays = days
		return WriteSettings(w.ctx, tx, st, w.clock.now())
	})
	hk := housekeeping.NewAt(w.db, w.clock.now)
	hk.Add(w.s.RetentionRule())
	if _, err := hk.RunOnce(w.ctx); err != nil {
		w.t.Fatalf("retention: %v", err)
	}
	if _, err := w.s.SweepFiles(w.ctx); err != nil {
		w.t.Fatal(err)
	}
}

// left lists the bodies of the messages the server still holds.
func (w *archiveWorld) left() []string {
	w.t.Helper()
	rows, err := w.db.Query(w.ctx, `SELECT body FROM chat_messages WHERE body <> '' ORDER BY id`)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var b string
		if err := rows.Scan(&b); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, b)
	}
	return out
}

func (w *archiveWorld) files() int {
	w.t.Helper()
	var n int
	if err := w.db.QueryRow(w.ctx, `SELECT COUNT(*) FROM chat_files`).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// Retention waits for the archive (#519): a message past retention that
// the archive takes and has not written stays until it has; team chats
// while their switch is off and messages from before the archive's start
// go on time. With the archive off, everything goes on time again, the
// days not written are counted first, and files go with their messages.
func TestRetentionWaitsForTheArchive(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		ada := w.account("ada", w.main, "user")
		av := w.viewer(ada)
		c := must2v(w.s.Create(w.ctx, av, act, CreateInput{Kind: KindDirect, AccountID: idText(w.ben)}))
		w.at(12, 5, 9, 0)
		w.inbound("493023125831", "before the start")
		w.at(12, 6, 8, 0)
		w.setArchive("7", false)
		w.at(12, 6, 9, 0)
		w.inbound("493023125831", "waits for the archive")
		must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{Body: "team chat, switch off"}))
		w.targetErr = errDown
		w.at(12, 12, 9, 0)
		if _, err := w.s.RunArchive(w.ctx); err == nil {
			t.Fatal("the archive ran against a target that is down")
		}
		if n := must(w.s.NotArchivedDays(w.ctx)); n != 1 {
			t.Errorf("%d days not archived, want 1 (the 6th)", n)
		}
		w.retain(3)
		if got := w.left(); !slices.Equal(got, []string{"waits for the archive"}) {
			t.Errorf("retention with the archive behind left %v, want only the message it waits for", got)
		}
		// The archive writes the day: retention deletes it.
		w.targetErr = nil
		w.run()
		if n := must(w.s.NotArchivedDays(w.ctx)); n != 0 {
			t.Errorf("%d days not archived after the archive caught up", n)
		}
		w.retain(3)
		if got := w.left(); len(got) != 0 {
			t.Errorf("retention after the archive wrote the day left %v", got)
		}

		// The team switch on: team messages from then on wait too, and a
		// file waits with its message.
		w.at(12, 12, 8, 0)
		w.setArchive("7", true)
		w.at(12, 12, 9, 0)
		w.inbound("493023125831", "the 12th")
		f := must(w.s.Upload(w.ctx, av, act, "menu.png", pngOf(t, 4, 3)))
		must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{Body: "team chat, switch on", FileIDs: []string{f.ID}}))
		w.at(12, 14, 9, 0)
		w.inbound("493023125831", "the 14th")
		w.targetErr = errDown
		w.at(12, 20, 9, 0)
		if n := must(w.s.NotArchivedDays(w.ctx)); n != 2 {
			t.Errorf("%d days not archived, want 2 (the 12th and the 14th hold messages)", n)
		}
		w.retain(3)
		if got := w.left(); !slices.Equal(got, []string{"the 12th", "team chat, switch on", "the 14th"}) || w.files() != 1 {
			t.Errorf("retention with the archive behind left %v and %d files", got, w.files())
		}
		// Switched off, retention deletes on time again.
		w.setArchive("", true)
		if n := must(w.s.NotArchivedDays(w.ctx)); n != 0 {
			t.Errorf("%d days not archived with the archive off", n)
		}
		w.retain(3)
		if got := w.left(); len(got) != 0 || w.files() != 0 {
			t.Errorf("retention with the archive off left %v and %d files", got, w.files())
		}
	})
}

// ReadArchiveLag: the archive is late once a run failed with yesterday
// due, or two hours after yesterday's time without a run, and says how
// many days are not written.
func TestTheArchiveIsLateAfterOneFailedDay(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newArchiveWorld(t, db)
		zone := w.s.o.Archive.Zone()
		lag := func() ArchiveLag { return must(ReadArchiveLag(w.ctx, db, w.clock.now(), zone)) }
		w.at(12, 6, 9, 0)
		if l := lag(); l.Late || l.Days != 0 {
			t.Errorf("the archive off: %+v", l)
		}
		w.setArchive("7", false)
		w.inbound("493023125831", "one")
		if l := lag(); l.Late || l.Days != 0 {
			t.Errorf("just switched on: %+v", l)
		}
		// Past midnight in the server's zone the 6th is due, but the job
		// has two hours.
		w.at(12, 6, 23, 30)
		if l := lag(); l.Late || l.Days != 1 {
			t.Errorf("before the run: %+v", l)
		}
		w.at(12, 7, 1, 10)
		if l := lag(); !l.Late || l.Days != 1 || l.Status.Failed {
			t.Errorf("two hours late without a run: %+v", l)
		}
		w.at(12, 6, 23, 30)
		w.targetErr = errDown
		if _, err := w.s.RunArchive(w.ctx); err == nil {
			t.Fatal("the archive ran against a target that is down")
		}
		if l := lag(); !l.Late || l.Days != 1 || !l.Status.Failed || l.Status.ArchivedThrough != "2026-12-05" {
			t.Errorf("after a failed run: %+v", l)
		}
		w.at(12, 9, 9, 0)
		if l := lag(); !l.Late || l.Days != 3 {
			t.Errorf("three days on: %+v", l)
		}
		w.targetErr = nil
		w.run()
		if l := lag(); l.Late || l.Days != 0 {
			t.Errorf("caught up: %+v", l)
		}
	})
}
