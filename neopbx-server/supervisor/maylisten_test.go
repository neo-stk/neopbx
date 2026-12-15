package supervisor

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
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
)

// TestMayListenFollowsDepartmentsAndQueueSupervisors checks the rule
// every listen-in start goes through: call.listen in the department of the
// party's extension, or a supervisor of a queue the call went through
// when the party is its agent; never an emergency call.
func TestMayListenFollowsDepartmentsAndQueueSupervisors(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		main, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		cs, err := calling.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		var sales int64
		inTx := func(fn func(tx *store.Tx) error) {
			t.Helper()
			if err := db.InTx(ctx, fn); err != nil {
				t.Fatal(err)
			}
		}
		inTx(func(tx *store.Tx) error {
			sales, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Sales"})
			return err
		})
		ext := func(number string, dept int64) int64 {
			t.Helper()
			var id int64
			inTx(func(tx *store.Tx) error {
				id, err = cs.CreateExtension(ctx, tx, calling.Extension{Number: number, Name: "Ext " + number, DepartmentID: dept,
					Enabled: true, OutboundCalls: calling.OutboundAll})
				return err
			})
			return id
		}
		agent, other, sup := ext("201", main), ext("202", main), ext("900", main)
		qs := queuestore.NewService(db, nil, time.UTC, nil)
		x := queuestore.Defaults()
		x.Number, x.Name, x.DepartmentID = "801", "Support", main
		x.Agents = []queuestore.Agent{{ExtensionID: agent, Skill: 1, LoggedIn: true}}
		var queue int64
		inTx(func(tx *store.Tx) error {
			if queue, err = qs.Store.Create(ctx, tx, x); err != nil {
				return err
			}
			_, err = SetSupervisors(ctx, tx, queue, main, []int64{sup})
			return err
		})
		text := func(id int64) string { return strconv.FormatInt(id, 10) }
		target := func(party int64, queues ...int64) engine.Target {
			t := engine.Target{CallID: "c1", Party: engine.Party{ExtensionID: text(party)}}
			for _, q := range queues {
				t.Queues = append(t.Queues, text(q))
			}
			return t
		}
		listenIn := func(dept int64) *access.Grants { return access.TestGrants(map[int64][]string{dept: {"call.listen"}}) }
		none := access.TestGrants(nil)
		emergency := target(agent)
		emergency.Emergency = true

		for _, c := range []struct {
			name string
			g    *access.Grants
			sup  int64
			t    engine.Target
			want error
		}{
			{"call.listen in the party's department", listenIn(main), other, target(agent), nil},
			{"call.listen in another department", listenIn(sales), other, target(agent), ErrNotAllowed},
			{"call.view is not call.listen", access.TestGrants(map[int64][]string{main: {"call.view", "call.control"}}), other, target(agent), ErrNotAllowed},
			{"an emergency call", listenIn(main), other, emergency, ErrEmergency},
			{"the queue's supervisor on its agent's queue call", none, sup, target(agent, queue), nil},
			{"the queue's supervisor on a call that skipped the queue", none, sup, target(agent), ErrNotAllowed},
			{"the queue's supervisor on someone who is no agent", none, sup, target(other, queue), ErrNotAllowed},
			{"someone else on the agent's queue call", none, other, target(agent, queue), ErrNotAllowed},
			{"a dial code of an extension without an account", nil, other, target(agent, queue), ErrNotAllowed},
			{"an unknown party", listenIn(main), other, engine.Target{Party: engine.Party{Number: "+493023125000"}}, ErrNotAllowed},
		} {
			if err := MayListen(ctx, db, c.g, c.sup, c.t); !errors.Is(err, c.want) || (c.want == nil && err != nil) {
				t.Errorf("%s: got %v, want %v", c.name, err, c.want)
			}
		}
	})
}
