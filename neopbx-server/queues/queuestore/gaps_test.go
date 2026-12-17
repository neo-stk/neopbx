package queuestore

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// More engine changes than fit at once are all written, each with its
// audit entry, none dropped (#362).
func TestEveryEngineChangeReachesTheStore(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.extension("201")
		x := Defaults()
		x.Number, x.Name, x.DepartmentID = "801", "Support", f.dept
		x.Agents = []Agent{{ExtensionID: a, Skill: 1, LoggedIn: true}}
		var q int64
		f.tx(func(tx *store.Tx) error { var err error; q, err = f.s.Store.Create(f.ctx, tx, x); return err })
		const n = 1100
		for i := range n {
			in := i%2 == 1
			f.s.persist(queues.AgentChange{QueueID: strconv.FormatInt(q, 10), ExtensionID: strconv.FormatInt(a, 10),
				LoggedIn: &in, Reason: "feature_code"})
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); f.s.Run(ctx) }()
		t.Cleanup(func() { cancel(); <-done })
		count := func() int {
			var c int
			if err := db.QueryRow(f.ctx, `SELECT COUNT(*) FROM audit_log WHERE action IN ('queue.agent_logged_in', 'queue.agent_logged_out')`).Scan(&c); err != nil {
				t.Fatal(err)
			}
			return c
		}
		deadline := time.Now().Add(60 * time.Second)
		for count() < n && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if got := count(); got != n {
			t.Fatalf("%d of %d changes were written", got, n)
		}
	})
}

// The store keeps a person's own login that came after the engine's
// logout it writes later (#362); an engine change after the person's goes
// in.
func TestAPersonsLaterLoginWinsOverTheEnginesEarlierLogout(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.extension("201")
		x := Defaults()
		x.Number, x.Name, x.DepartmentID = "801", "Support", f.dept
		x.Agents = []Agent{{ExtensionID: a, Skill: 1}}
		var q int64
		f.tx(func(tx *store.Tx) error { var err error; q, err = f.s.Store.Create(f.ctx, tx, x); return err })
		t0 := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
		f.s.Store.SetClock(func() time.Time { return t0.Add(time.Minute) })
		f.tx(func(tx *store.Tx) error { _, err := f.s.Store.SetLogin(f.ctx, tx, q, a, true); return err })
		loggedIn := func() bool {
			var v int
			if err := db.QueryRow(f.ctx, `SELECT logged_in FROM queue_agents WHERE queue_id = ? AND extension_id = ?`, q, a).Scan(&v); err != nil {
				t.Fatal(err)
			}
			return v == 1
		}
		f.tx(func(tx *store.Tx) error { _, err := f.s.Store.SetLoginAt(f.ctx, tx, q, a, false, t0); return err })
		if !loggedIn() {
			t.Fatal("the engine's earlier logout undid the person's later login")
		}
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.Store.SetLoginAt(f.ctx, tx, q, a, false, t0.Add(2*time.Minute))
			return err
		})
		if loggedIn() {
			t.Fatal("an engine logout after the person's login was not written")
		}
	})
}
