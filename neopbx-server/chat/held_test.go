package chat

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// An agent holds a conversation with someone outside while they may take
// one in its department: without that they neither read nor answer it, hear
// nothing of it, and it waits again for the others. With the permission
// back they read what they closed.
func TestAnAgentHoldsAConversationOnlyWithThePermissionInItsDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		w.inbound("+493023125841", "Is my order ready?")
		id := mustID(w.only(w.viewer(w.ben), "waiting")[0].ID)
		must(w.s.Take(w.ctx, w.viewer(w.ben), act, id))
		w.inbound("+493023125842", "Do you deliver?")
		done := mustID(w.only(w.viewer(w.ben), "waiting")[0].ID)
		must(w.s.Take(w.ctx, w.viewer(w.ben), act, done))
		must(w.s.Close(w.ctx, w.viewer(w.ben), act, done))
		if n := must(w.s.ReleaseHeld(w.ctx)); n != 0 {
			t.Errorf("%d conversations of a working agent wait again", n)
		}

		// Ben moves to Support
		w.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(w.ctx, `UPDATE memberships SET department_id = ? WHERE account_id = ?`, w.support, w.ben)
			return err
		})
		bv := w.viewer(w.ben)
		for _, c := range []int64{id, done} {
			_, err := w.s.Get(w.ctx, bv, c)
			wantErr(t, "ben opens it", err, ErrNotFound)
			_, err = w.s.Messages(w.ctx, bv, c, 0, 0, 50)
			wantErr(t, "ben reads it", err, ErrNotFound)
			_, err = w.s.Send(w.ctx, bv, act, c, SendInput{Body: "Hello"})
			wantErr(t, "ben answers", err, ErrNotFound)
			_, err = w.s.Reopen(w.ctx, bv, act, c)
			wantErr(t, "ben opens it again", err, ErrNotFound)
		}
		if mine, closed := w.only(bv, "mine"), w.only(bv, "closed"); len(mine)+len(closed) != 0 {
			t.Errorf("ben lists %v and %v", ids(mine), ids(closed))
		}
		if u := must(w.s.UnreadOf(w.ctx, bv)); u.Messages != 0 {
			t.Errorf("ben counts %d unread messages", u.Messages)
		}

		sub := w.bus.SubscribeBuffered(live.BusType, 64)
		defer w.bus.Unsubscribe(sub)
		w.note.take()
		w.inbound("+493023125841", "Order 4711")
		if got := w.note.take(); slices.Contains(got, w.ben) {
			t.Errorf("a message is pushed to %v", got)
		}
		for deadline, seen := time.After(5*time.Second), false; !seen; {
			select {
			case ev := <-sub.Ch:
				m := ev.Payload.(*live.Message)
				seen = m.Type == live.TypeChatMessage
				if slices.Contains(m.Audience.Accounts, w.ben) {
					t.Errorf("ben gets %s", m.Type)
				}
			case <-deadline:
				t.Fatal("no live event of the message")
			}
		}

		// The upkeep lets the open one wait for the ring group again
		if n := must(w.s.ReleaseHeld(w.ctx)); n != 1 {
			t.Fatalf("%d conversations wait again, want 1", n)
		}
		if got := w.note.take(); len(got) != 0 {
			t.Errorf("a push goes to %v although carl can take it", got)
		}
		got := must(w.s.Get(w.ctx, w.viewer(w.carl), id))
		if got.State != StateWaiting || got.Assignee != nil || !got.Can.Take {
			t.Errorf("carl's view %+v", got)
		}
		page := must(w.s.Messages(w.ctx, w.viewer(w.carl), id, 0, 0, 50))
		if l := page.Items[len(page.Items)-1].System; l == nil || l.Code != "transferred_to_destination" || l.Vars["name"] != "NeoPBX" || l.Vars["to"] != "600 Support line" {
			t.Errorf("the line that says so: %+v", l)
		}
		if n := must(w.s.ReleaseHeld(w.ctx)); n != 0 {
			t.Errorf("a second run lets %d wait again", n)
		}
		if c := must(w.s.Get(w.ctx, w.viewer(w.mia), done)); c.State != StateClosed || c.Assignee == nil {
			t.Errorf("the closed one changed: %+v", c)
		}

		w.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(w.ctx, `UPDATE memberships SET department_id = ? WHERE account_id = ?`, w.main, w.ben)
			return err
		})
		must(w.s.Get(w.ctx, w.viewer(w.ben), done))
	})
}

// A conversation that waits at the extension of the agent it leaves can be
// offered to nobody: the department's supervisors get the push, once.
func TestTheSupervisorsHearOfAConversationNobodyCanTake(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		must(w.s.UpdateSMSNumber(w.ctx, w.viewer(w.mia), act, w.number, SMSNumberInput{
			Destination: calling.DestPatch{Set: true, Value: &calling.Destination{Kind: calling.KindExtension, ID: idText(w.benExt)}}}))
		w.inbound("+493023125844", "Is my order ready?")
		w.inbound("+493023125845", "Do you deliver?")
		id := mustID(w.only(w.viewer(w.ben), "mine")[0].ID)
		w.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(w.ctx, `UPDATE memberships SET department_id = ? WHERE account_id = ?`, w.support, w.ben)
			return err
		})
		w.note.take()
		reads := 0
		defer db.SetQueryHook(func(_ context.Context, query string) {
			if strings.HasPrefix(query, "SELECT id FROM accounts WHERE status = 'active'") {
				reads++
			}
		})()
		// One push for each of the two, then none
		for _, want := range [][]int64{{w.mia, w.mia}, nil} {
			must(w.s.ReleaseHeld(w.ctx))
			if got := w.note.take(); !slices.Equal(got, want) {
				t.Errorf("the push goes to %v, want %v", got, want)
			}
		}
		if reads != 1 {
			t.Errorf("the supervisors were read %d times, want once for the department", reads)
		}
		if c := must(w.s.Get(w.ctx, w.viewer(w.mia), id)); c.State != StateWaiting || !c.Can.Take {
			t.Errorf("mia's view %+v", c)
		}
	})
}

// A supervisor may take one with chat.edit alone and holds it as long.
func TestASupervisorHoldsAConversationWithChatEditAlone(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		w.tx(func(tx *store.Tx) error {
			return access.CreateCustomRole(w.ctx, tx, "chat_lead", "Chat lead", "", "manager", []string{"chat.edit"})
		})
		lea := w.account("lea", w.main, "chat_lead")
		w.inbound("+493023125843", "Is my order ready?")
		id := mustID(w.only(w.viewer(lea), "waiting")[0].ID)
		must(w.s.Take(w.ctx, w.viewer(lea), act, id))
		if n := must(w.s.ReleaseHeld(w.ctx)); n != 0 {
			t.Errorf("%d conversations wait again", n)
		}
		if mine := w.only(w.viewer(lea), "mine"); len(mine) != 1 {
			t.Errorf("lea lists %v", ids(mine))
		}
		w.note.take()
		w.inbound("+493023125843", "Order 4711")
		if got := w.note.take(); !slices.Equal(got, []int64{lea}) {
			t.Errorf("the message is pushed to %v, want lea", got)
		}
	})
}

// A change of who may do what lets the conversations go at once, not with the
// next look of the upkeep a minute later.
func TestAConversationWaitsAgainAsSoonAsItsAgentMayNotHoldIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newSMSWorld(t, db)
		w.inbound("+493023125841", "Is my order ready?")
		id := mustID(w.only(w.viewer(w.ben), "waiting")[0].ID)
		must(w.s.Take(w.ctx, w.viewer(w.ben), act, id))
		ctx, stop := context.WithCancel(w.ctx)
		done := make(chan struct{})
		go func() { defer close(done); w.s.RunUpkeep(ctx, nil) }()
		defer func() { stop(); <-done }()
		eventually(t, "the upkeep listens", func() bool { return w.bus.Count() > 0 })
		w.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(w.ctx, `UPDATE memberships SET department_id = ? WHERE account_id = ?`, w.support, w.ben)
			return err
		})
		w.bus.AccessChanged()
		eventually(t, "the conversation waits again", func() bool {
			return must(w.s.Get(w.ctx, w.viewer(w.mia), id)).State == StateWaiting
		})
	})
}
