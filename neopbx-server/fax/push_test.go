package fax

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

type pushed struct {
	accounts []int64
	fax      int64
}

type pushLog struct {
	mu   sync.Mutex
	list []pushed
}

func (l *pushLog) fn(accounts []int64, fax int64, _ time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.list = append(l.list, pushed{append([]int64(nil), accounts...), fax})
}

func (l *pushLog) of(fax int64) [][]int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out [][]int64
	for _, p := range l.list {
		if p.fax == fax {
			out = append(out, p.accounts)
		}
	}
	return out
}

// A fax a person sent wakes their phone when it went out and when it
// failed, and nobody's when they stopped it themselves.
func TestTheEndOfASentFaxWakesItsSender(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		log, browsers := &pushLog{}, &pushLog{}
		f.s.SetPush(log.fn)
		f.s.SetReceivedPush(browsers.fn)
		jana, b := f.sender()
		snd := &fakeSender{}
		f.s.Attach(snd)

		sent, err := f.submit(jana, b, "030 23125-950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		f.s.RunOnce(f.ctx)
		if got := log.of(sent.ID); len(got) != 0 {
			t.Fatalf("a fax that only started woke %v", got)
		}
		snd.reqs[0].Done(engine.FaxResult{CallID: "c1", Success: true, Status: "SUCCESS", Pages: 1, RateBPS: 14400, Outcome: engine.OutcomeAnswered})
		f.s.RunOnce(f.ctx)
		if got := log.of(sent.ID); len(got) != 1 || !slices.Equal(got[0], []int64{jana}) {
			t.Fatalf("a fax that went out woke %v, want the sender %d", got, jana)
		}

		failed, err := f.submit(jana, b, "030 23125-951", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		f.s.RunOnce(f.ctx)
		snd.reqs[1].Done(engine.FaxResult{CallID: "c2", Status: "FAILED", Error: "Timed out waiting for initial communication", Outcome: engine.OutcomeAnswered})
		f.s.RunOnce(f.ctx)
		if got, _ := GetFax(f.ctx, db, failed.ID); got.Status != StatusFailed {
			t.Fatalf("status %s, want failed", got.Status)
		}
		if got := log.of(failed.ID); len(got) != 1 || !slices.Equal(got[0], []int64{jana}) {
			t.Fatalf("a fax that failed woke %v, want the sender", got)
		}

		stopped, err := f.submit(jana, b, "030 23125-952", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Cancel(f.ctx, stopped, func(*store.Tx) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if got := log.of(stopped.ID); len(got) != 0 {
			t.Fatalf("a fax the sender stopped woke %v", got)
		}
		// The browsers hear of faxes that arrive only
		for _, id := range []int64{sent.ID, failed.ID, stopped.ID} {
			if got := browsers.of(id); len(got) != 0 {
				t.Fatalf("a sent fax %d told browsers %v", id, got)
			}
		}
	})
}

// A fax that arrives wakes the people who read its box, and nobody else.
func TestAReceivedFaxWakesTheReadersOfItsBox(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		log, browsers := &pushLog{}, &pushLog{}
		f.s.SetPush(log.fn)
		f.s.SetReceivedPush(browsers.fn)
		jana, b := f.sender()
		ole := f.account("ole", "ole@fernhill.example", f.main)
		sven := f.account("sven", "sven@fernhill.example", f.sales)
		office := f.box(Box{DepartmentID: f.main, Name: "Office", Kind: KindShared, Number: "888", MemberIDs: []string{idText(ole)}})
		if _, err := f.submit(jana, b, "888", pngUpload(t), false); err != nil {
			t.Fatal(err)
		}
		in, _, _ := ListFaxes(f.ctx, db, FaxFilter{Scope: access.Scope{All: true}, BoxID: office.ID}, 10, 0)
		if len(in) != 1 {
			t.Fatalf("the office box holds %d faxes", len(in))
		}
		got := log.of(in[0].ID)
		if len(got) != 1 || !slices.Equal(got[0], []int64{ole}) || slices.Contains(got[0], sven) {
			t.Fatalf("the fax that arrived woke %v, want the box's reader %d only", got, ole)
		}
		// Their browsers hear of it too, the same people
		if got := browsers.of(in[0].ID); len(got) != 1 || !slices.Equal(got[0], []int64{ole}) {
			t.Fatalf("the fax that arrived told browsers %v, want the box's reader %d only", got, ole)
		}
	})
}

// A fax in a person's own box wakes that person only: a front desk with
// fax.view in the department reads no colleague's own box (decision P107)
// and gets no notice of it.
func TestAFaxInAPersonsOwnBoxWakesOnlyThatPerson(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		log := &pushLog{}
		f.s.SetPush(log.fn)
		jana, b := f.sender()
		rita := f.account("rita", "rita@fernhill.example", f.main)
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE memberships SET role = 'receptionist' WHERE account_id = ?`, rita)
			return err
		})
		got, err := GetFax(f.ctx, db, f.receivedFax(b))
		if err != nil {
			t.Fatal(err)
		}
		f.s.notify(f.ctx, got, EventReceived)
		if woke := log.of(got.ID); len(woke) != 1 || !slices.Equal(woke[0], []int64{jana}) {
			t.Fatalf("a fax in Jana's own box woke %v, want Jana %d only (not the front desk %d)", woke, jana, rita)
		}
	})
}
