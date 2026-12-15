package callflows

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
)

// A queue that a published flow only checks with a queue status step is
// held like a transfer target (#1648): it is not deleted, and in
// multi-company mode neither it nor the flow moves to another company.
// Once the published version lets go, the delete and both moves go
// through.
func TestAQueueAPublishedFlowChecksIsHeld(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		if _, err := db.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		s, err := New(db, testSecret)
		if err != nil {
			t.Fatal(err)
		}
		qs := queuestore.New(db)
		in := func(fn func(tx *store.Tx) error) error { return db.InTx(ctx, fn) }
		main, _ := access.DefaultDepartment(ctx, db)
		var sales, queue, flow int64
		if err := in(func(tx *store.Tx) error {
			d, _, _ := access.GetDepartment(ctx, tx, main)
			d.NumberRangeStart, d.NumberRangeEnd = "600", "699"
			if err := access.UpdateDepartment(ctx, tx, d); err != nil {
				return err
			}
			if sales, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Sales", NumberRangeStart: "700", NumberRangeEnd: "799"}); err != nil {
				return err
			}
			x := queuestore.Defaults()
			x.Number, x.Name, x.DepartmentID = "610", "Support", main
			if queue, err = qs.Create(ctx, tx, x); err != nil {
				return err
			}
			flow, err = s.Create(ctx, tx, Flow{Number: "600", DepartmentID: main, Name: "Router"}, NewDocument(), "owner")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		checks := newFlow().node("start", TypeStart, StartConfig{}).
			node("check", TypeQueueStatus, QueueStatusConfig{QueueID: strconv.FormatInt(queue, 10)}).
			node("bye", TypeDisconnect, bye()).
			edge("start", "next", "check").edge("check", "available", "bye").edge("check", "busy", "bye").
			edge("check", "nobody", "bye").edge("check", "error", "bye").Document
		publish := func(d Document) {
			t.Helper()
			if err := in(func(tx *store.Tx) error { _, err := s.Publish(ctx, tx, flow, d, "", "owner"); return err }); err != nil {
				t.Fatal(err)
			}
		}
		// try runs a change and rolls it back, so each one starts from the
		// same records
		try := func(fn func(tx *store.Tx) error) error {
			err := in(func(tx *store.Tx) error {
				if err := fn(tx); err != nil {
					return err
				}
				return errors.New("rollback")
			})
			if err != nil && err.Error() == "rollback" {
				return nil
			}
			return err
		}
		deleteQueue := func() error { return try(func(tx *store.Tx) error { return qs.Delete(ctx, tx, queue) }) }
		moveQueue := func() error {
			return try(func(tx *store.Tx) error {
				x, err := queuestore.Get(ctx, tx, queue)
				if err != nil {
					return err
				}
				x.Number, x.DepartmentID = "710", sales
				return qs.Update(ctx, tx, x)
			})
		}
		moveFlow := func() error {
			return try(func(tx *store.Tx) error {
				f, err := Get(ctx, tx, flow)
				if err != nil {
					return err
				}
				f.Number, f.DepartmentID = "700", sales
				return s.Update(ctx, tx, f)
			})
		}

		publish(checks)
		want(t, deleteQueue(), calling.ErrDestinationInUse)
		if err := in(func(tx *store.Tx) error { return access.SetMultiCompany(ctx, tx, true) }); err != nil {
			t.Fatal(err)
		}
		want(t, moveQueue(), calling.ErrUsedByAnotherCompany)
		want(t, moveFlow(), calling.ErrUsedByAnotherCompany)

		// A draft that checks the queue does not hold it
		publish(NewDocument())
		if err := in(func(tx *store.Tx) error { _, err := s.SaveDraft(ctx, tx, flow, checks, "owner"); return err }); err != nil {
			t.Fatal(err)
		}
		for name, fn := range map[string]func() error{"delete the queue": deleteQueue, "move the queue": moveQueue, "move the flow": moveFlow} {
			if err := fn(); err != nil {
				t.Errorf("%s after the published version let go: %v", name, err)
			}
		}
	})
}
