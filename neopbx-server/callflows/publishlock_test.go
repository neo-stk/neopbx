package callflows

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
)

// A publish checks what the flow names and saves it in one transaction,
// and a delete of a destination waits for it, on SQLite and PostgreSQL
// (#1763): a queue deleted while a flow that checks it is being
// published is refused once the flow is published, and a publish that
// starts while the queue is being deleted finds it gone.
func TestPublishAndDeleteWaitForEachOther(t *testing.T) {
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
		main, _ := access.DefaultDepartment(ctx, db)
		var queue, flow int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			d, _, _ := access.GetDepartment(ctx, tx, main)
			d.NumberRangeStart, d.NumberRangeEnd = "600", "699"
			if err := access.UpdateDepartment(ctx, tx, d); err != nil {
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
		id := strconv.FormatInt(queue, 10)
		checks := newFlow().node("start", TypeStart, StartConfig{}).
			node("check", TypeQueueStatus, QueueStatusConfig{QueueID: id}).
			node("bye", TypeDisconnect, bye()).
			edge("start", "next", "check").edge("check", "available", "bye").edge("check", "busy", "bye").
			edge("check", "nobody", "bye").edge("check", "error", "bye").Document
		// queueThere is the publish's check of the queue, in its
		// transaction after the lock.
		queueThere := func(ctx context.Context, tx *store.Tx) (bool, error) {
			if err := LockPublishing(ctx, tx); err != nil {
				return false, err
			}
			env, err := ScopedEnv(ctx, tx, flow, main)
			if err != nil {
				return false, err
			}
			return env.Queue(id), nil
		}
		deleteQueue := func() error { return db.InTx(ctx, func(tx *store.Tx) error { return qs.Delete(ctx, tx, queue) }) }

		// The publish first: the delete waits for it and is refused.
		deleted := make(chan error, 1)
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			there, err := queueThere(ctx, tx)
			if err != nil || !there {
				t.Fatalf("the queue before the publish: %v %v", there, err)
			}
			go func() { deleted <- deleteQueue() }()
			select {
			case err := <-deleted:
				t.Errorf("the delete did not wait for the publish: %v", err)
			case <-time.After(300 * time.Millisecond):
			}
			_, err = s.Publish(ctx, tx, flow, checks, "", "owner")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := <-wait(deleted); !errors.Is(err, calling.ErrDestinationInUse) {
			t.Fatalf("a delete of the queue a flow was publishing with: %v, want it refused", err)
		}

		// Let go of the queue, then the delete first: the publish waits
		// for it and finds the queue gone.
		if err := db.InTx(ctx, func(tx *store.Tx) error { _, err := s.Publish(ctx, tx, flow, NewDocument(), "", "owner"); return err }); err != nil {
			t.Fatal(err)
		}
		hold, started := make(chan struct{}), make(chan struct{})
		go func() {
			deleted <- db.InTx(ctx, func(tx *store.Tx) error {
				if err := qs.Delete(ctx, tx, queue); err != nil {
					return err
				}
				close(started)
				<-hold
				return nil
			})
		}()
		select {
		case <-started:
		case err := <-deleted:
			t.Fatalf("the delete: %v", err)
		}
		checked := make(chan bool, 1)
		go func() {
			_ = db.InTx(ctx, func(tx *store.Tx) error {
				there, err := queueThere(ctx, tx)
				if err != nil {
					return err
				}
				checked <- there
				return nil
			})
		}()
		select {
		case there := <-checked:
			t.Errorf("the publish did not wait for the delete (queue there: %v)", there)
		case <-time.After(300 * time.Millisecond):
		}
		close(hold)
		if err := <-wait(deleted); err != nil {
			t.Fatalf("the delete: %v", err)
		}
		if there := <-waitBool(checked); there {
			t.Error("the publish found the deleted queue")
		}
	})
}

func wait(c chan error) chan error {
	out := make(chan error, 1)
	go func() {
		select {
		case err := <-c:
			out <- err
		case <-time.After(10 * time.Second):
			out <- errors.New("timed out")
		}
	}()
	return out
}

func waitBool(c chan bool) chan bool {
	out := make(chan bool, 1)
	go func() {
		select {
		case v := <-c:
			out <- v
		case <-time.After(10 * time.Second):
			out <- true
		}
	}()
	return out
}
