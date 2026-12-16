package queuestore

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

// A change of status applies the status's queues mode to the agent's
// queue logins (#321): away and do not disturb (log_out by default) take
// the agent out of the queues they are in, a status that keeps brings them
// back to exactly those, and a login or logout by hand in between wins.
func TestAStatusLogsTheAgentOutAndBackIntoTheirQueues(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		bus := events.NewBus()
		f := newFixture(t, db)
		f.s = NewService(db, bus, time.UTC, nil)
		a := f.extension("201")
		queue := func(number string, in bool) int64 {
			x := Defaults()
			x.Number, x.Name, x.DepartmentID = number, "Queue "+number, f.dept
			x.Agents = []Agent{{ExtensionID: a, Skill: 1, LoggedIn: in}}
			var id int64
			f.tx(func(tx *store.Tx) error { var err error; id, err = f.s.Store.Create(f.ctx, tx, x); return err })
			return id
		}
		q1, q2 := queue("801", true), queue("802", false)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); f.s.Run(ctx) }()
		t.Cleanup(func() { cancel(); <-done })
		time.Sleep(50 * time.Millisecond)

		loggedIn := func(q int64) bool {
			var v int
			if err := db.QueryRow(f.ctx, `SELECT logged_in FROM queue_agents WHERE queue_id = ? AND extension_id = ?`, q, a).Scan(&v); err != nil {
				t.Fatal(err)
			}
			return v == 1
		}
		status := func(st string, want1, want2 bool) {
			t.Helper()
			bus.Publish(events.Event{Type: forwarding.EventStatusChanged, Data: map[string]string{
				"extension_id": idText(a), "status": st, "by": "schedule"}})
			deadline := time.Now().Add(5 * time.Second)
			for loggedIn(q1) != want1 || loggedIn(q2) != want2 {
				if time.Now().After(deadline) {
					t.Fatalf("after %s: queue 1 logged in %v, queue 2 %v; want %v and %v", st, loggedIn(q1), loggedIn(q2), want1, want2)
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		status("away", false, false)     // out of queue 1; queue 2 was out already
		status("available", true, false) // back into queue 1 only
		status("dnd", false, false)
		// A logout by hand while out by status: the next status leaves it out
		f.tx(func(tx *store.Tx) error { _, err := f.s.Store.SetLogin(f.ctx, tx, q1, a, false); return err })
		status("available", false, false)
		// A login by hand, then away and back: the status brings it back
		f.tx(func(tx *store.Tx) error { _, err := f.s.Store.SetLogin(f.ctx, tx, q1, a, true); return err })
		status("away", false, false)
		status("available", true, false)
	})
}

// log_in logs the agent in to every queue they are an agent of.
func TestALogInStatusLogsIntoEveryQueue(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.extension("201")
		for _, n := range []string{"801", "802"} {
			x := Defaults()
			x.Number, x.Name, x.DepartmentID = n, "Queue "+n, f.dept
			x.Agents = []Agent{{ExtensionID: a, Skill: 1}}
			f.tx(func(tx *store.Tx) error { _, err := f.s.Store.Create(f.ctx, tx, x); return err })
		}
		var in []int64
		f.tx(func(tx *store.Tx) error {
			var err error
			in, _, err = f.s.Store.ApplyStatus(f.ctx, tx, a, forwarding.QueuesLogIn)
			return err
		})
		if len(in) != 2 {
			t.Fatalf("logged in to %v, want both queues", in)
		}
	})
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }
