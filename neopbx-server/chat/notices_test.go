package chat

import (
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The people told about an emergency call share one group: each is pushed,
// also who muted it, everybody has it unread, they can answer each other, and
// who is no longer chosen loses it (#2696).
func TestANoticeOfTheServerReachesEverybodyInOneGroup(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, ben, carl := w.account("ada", w.main, "user"), w.account("ben", w.support, "user"), w.account("carl", w.main, "user")
		id := must(w.s.PostNotice(w.ctx, 0, "Emergency calls", []int64{ada, ben}, "911 dialled at 201"))
		if got := w.note.take(); !slices.Equal(slices.Sorted(slices.Values(got)), []int64{ada, ben}) {
			t.Errorf("pushed to %v", got)
		}
		if c := must(w.s.Get(w.ctx, w.viewer(ben), id)); c.UnreadCount != 1 || c.Title != "Emergency calls" {
			t.Errorf("ben has %+v", c)
		}
		must(w.s.Send(w.ctx, w.viewer(ben), act, id, SendInput{Body: "I'm going"}))
		muted := true
		must(w.s.Update(w.ctx, w.viewer(ada), act, id, UpdateInput{Muted: &muted}))
		w.note.take()

		if next := must(w.s.PostNotice(w.ctx, id, "Emergency calls", []int64{ada, carl}, "911 dialled at 202")); next != id {
			t.Errorf("a second group %d beside %d", next, id)
		}
		if got := w.note.take(); !slices.Equal(slices.Sorted(slices.Values(got)), []int64{ada, carl}) {
			t.Errorf("then pushed to %v", got)
		}
		_, err := w.s.Get(w.ctx, w.viewer(ben), id)
		wantErr(t, "the group for somebody no longer chosen", err, ErrNotFound)

		// Deleted meanwhile: the next notice makes a new one
		if _, err := db.Exec(w.ctx, `DELETE FROM chat_conversations WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		if next := must(w.s.PostNotice(w.ctx, id, "Emergency calls", []int64{ada}, "911 dialled at 203")); next == 0 {
			t.Error("no group after the first one was deleted")
		}
	})
}
