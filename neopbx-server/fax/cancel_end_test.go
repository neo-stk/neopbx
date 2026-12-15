package fax

import (
	"context"
	"sync"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// sentAnywaySender ends a fax as sent when a person cancels it: its last
// page was out just as the cancel came.
type sentAnywaySender struct {
	fakeSender
	f       *fixture
	workers sync.WaitGroup
}

func (s *sentAnywaySender) CancelFax(ctx context.Context, callID string) error {
	req := s.reqs[len(s.reqs)-1]
	s.workers.Go(func() {
		req.Done(engine.FaxResult{CallID: callID, Status: "SUCCESS", Success: true, Pages: 1, Outcome: engine.OutcomeAnswered})
		s.f.s.RunOnce(s.f.ctx)
	})
	return nil
}

// A cancel that comes as the fax's last page goes out leaves no
// fax.cancelled entry for a fax that ended sent: the person's entry is
// written with the fax's end, and only when it ends cancelled (#1557).
func TestACancelAsTheFaxEndsSentWritesNoCancelledEntry(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		x, err := f.submit(jana, b, "03023125950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		snd := &sentAnywaySender{f: f}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		running, _ := GetFax(f.ctx, db, x.ID)
		if running.Status != StatusSending {
			t.Fatalf("not started: %s", running.Status)
		}
		audited := 0
		got, err := f.s.Cancel(f.ctx, running, func(tx *store.Tx) error { audited++; return nil })
		snd.workers.Wait()
		if err != nil || got.Status != StatusSent {
			t.Fatalf("the cancel answered %s %v", got.Status, err)
		}
		if audited != 0 {
			t.Errorf("%d fax.cancelled entries for a fax that was sent", audited)
		}
		var sent int
		if err := db.QueryRow(f.ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'fax.sent' AND target_id = ?`, idText(x.ID)).Scan(&sent); err != nil || sent != 1 {
			t.Errorf("fax.sent entries: %d %v", sent, err)
		}
	})
}
