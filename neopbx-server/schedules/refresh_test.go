package schedules

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// With Run going the schedules are read again in the background after a
// change, before any call asks: the engine's question then answers from
// memory (#383).
func TestOfficeHoursAreReadAgainInTheBackground(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	dept, err := access.DefaultDepartment(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	s := New(db)
	now := at("2027-03-03 09:00")
	x := office()
	x.DepartmentID, x.TimeZone = dept, "Europe/Berlin"
	var id int64
	if err := db.InTx(ctx, func(tx *store.Tx) error { id, err = s.Create(ctx, tx, x); return err }); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); s.Run(rctx) }()
	t.Cleanup(func() { cancel(); <-done })
	wait := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	wait("the first reading", func() bool { return s.Reads() >= 1 })
	if state, err := s.HoursState(ctx, idText(id), now); err != nil || state != engine.HoursOpen {
		t.Fatalf("open: %s %v", state, err)
	}
	reads := s.Reads()
	until := now.Add(time.Hour)
	if err := db.InTx(ctx, func(tx *store.Tx) error { return s.SetOverride(ctx, tx, id, engine.HoursClosed, &until, "e2e_owner") }); err != nil {
		t.Fatal(err)
	}
	s.Invalidate()
	// Read again without anybody asking.
	wait("the reading after the change", func() bool { return s.Reads() > reads })
	if state, _ := s.HoursState(ctx, idText(id), now); state != engine.HoursClosed {
		t.Fatalf("after the override: %s", state)
	}
}
