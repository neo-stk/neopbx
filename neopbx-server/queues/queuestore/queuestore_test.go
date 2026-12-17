package queuestore

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	consolemedia "github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

type fixture struct {
	t    *testing.T
	db   *store.DB
	ctx  context.Context
	s    *Service
	dept int64
}

func newFixture(t *testing.T, db *store.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	dept, err := access.DefaultDepartment(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, db: db, ctx: ctx, s: NewService(db, nil, time.UTC, nil), dept: dept}
}

func (f *fixture) tx(fn func(tx *store.Tx) error) {
	f.t.Helper()
	if err := f.db.InTx(f.ctx, fn); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) extension(number string) int64 {
	f.t.Helper()
	cs, err := calling.New(f.db, "test-only-server-secret-of-some-length")
	if err != nil {
		f.t.Fatal(err)
	}
	var id int64
	f.tx(func(tx *store.Tx) error {
		id, err = cs.CreateExtension(f.ctx, tx, calling.Extension{Number: number, Name: "Ext " + number, DepartmentID: f.dept,
			Enabled: true, OutboundCalls: calling.OutboundAll})
		return err
	})
	return id
}

func TestSnapshotGivesTheEngineEverySetting(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a, b := f.extension("201"), f.extension("202")
		x := Defaults()
		x.Number, x.Name, x.DepartmentID = "801", "Support", f.dept
		x.Strategy, x.WrapUpSeconds, x.SLASeconds, x.Priority = string(queues.SkillsRoundRobin), 15, 20, 3
		x.ComfortPrompts, x.PriorityCallers = []string{"queue.still_busy"}, []string{"+4930*"}
		x.Agents = []Agent{{ExtensionID: b, Skill: 2, LoggedIn: true}, {ExtensionID: a, Skill: 1}}
		x.TimeoutDestination = &calling.Destination{Kind: "extension", ID: strconv.FormatInt(a, 10)}
		var id int64
		f.tx(func(tx *store.Tx) error {
			var err error
			id, err = f.s.Store.Create(f.ctx, tx, x)
			if err != nil {
				return err
			}
			_, err = f.s.Store.SetBreak(f.ctx, tx, a, true)
			return err
		})
		// The number space names the queue's number by the queue.
		numbers, _, err := calling.ListNumbers(f.ctx, db, access.Scope{All: true}, calling.NumberFilter{}, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		named := false
		for _, n := range numbers {
			named = named || n.Number == "801" && n.Name == "Support"
		}
		if !named {
			t.Errorf("the number space does not name the queue's number: %+v", numbers)
		}
		snap, err := f.s.Store.Snapshot(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Queues) != 1 || !snap.Breaks[strconv.FormatInt(a, 10)] {
			t.Fatalf("snapshot %+v", snap)
		}
		q := snap.Queues[0]
		if q.ID != strconv.FormatInt(id, 10) || q.Strategy != queues.SkillsRoundRobin || q.WrapUp != 15*time.Second ||
			q.SLA != 20*time.Second || q.Priority != 3 || q.Ring != 20*time.Second || q.StatsReset != queues.ResetDaily ||
			q.Timeout.Kind != "extension" || q.Comfort[0] != "queue.still_busy" || q.PriorityCallers[0] != "+4930*" {
			t.Fatalf("queue %+v", q)
		}
		if len(q.Agents) != 2 || q.Agents[0].ExtensionID != strconv.FormatInt(b, 10) || q.Agents[0].Skill != 2 ||
			!q.Agents[0].LoggedIn || q.Agents[1].LoggedIn {
			t.Fatalf("agents %+v", q.Agents)
		}
		if err := q.Validate(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestTheEnginesLogoutIsStoredWithAnAuditEntry(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		a := f.extension("201")
		var ids []int64
		for _, n := range []string{"801", "802"} {
			x := Defaults()
			x.Number, x.Name, x.DepartmentID = n, "Queue "+n, f.dept
			x.Agents = []Agent{{ExtensionID: a, Skill: 1, LoggedIn: true}}
			f.tx(func(tx *store.Tx) error {
				id, err := f.s.Store.Create(f.ctx, tx, x)
				ids = append(ids, id)
				return err
			})
		}
		out := false
		f.s.write(f.ctx, queues.AgentChange{QueueID: strconv.FormatInt(ids[0], 10), ExtensionID: strconv.FormatInt(a, 10),
			LoggedIn: &out, Reason: "missed_calls"})
		q1, _ := Get(f.ctx, db, ids[0])
		q2, _ := Get(f.ctx, db, ids[1])
		if q1.Agents[0].LoggedIn || !q2.Agents[0].LoggedIn {
			t.Fatalf("logged in: %v %v", q1.Agents[0].LoggedIn, q2.Agents[0].LoggedIn)
		}
		var action, details string
		if err := db.QueryRow(f.ctx, `SELECT action, details FROM audit_log ORDER BY id DESC LIMIT 1`).Scan(&action, &details); err != nil {
			t.Fatal(err)
		}
		if action != "queue.agent_logged_out" || details == "" {
			t.Fatalf("audit %s %s", action, details)
		}
		// A feature code logs into every queue.
		in := true
		f.s.write(f.ctx, queues.AgentChange{ExtensionID: strconv.FormatInt(a, 10), LoggedIn: &in, Reason: "feature_code"})
		q1, _ = Get(f.ctx, db, ids[0])
		if !q1.Agents[0].LoggedIn {
			t.Fatal("not logged in again")
		}
		// A call flow's step: the entry names the extension, the call and
		// the flow (P147).
		f.s.write(f.ctx, queues.AgentChange{QueueID: strconv.FormatInt(ids[1], 10), ExtensionID: strconv.FormatInt(a, 10),
			LoggedIn: &out, Reason: "call_flow", CallID: "c42", FlowID: "7"})
		var actor string
		if err := db.QueryRow(f.ctx, `SELECT actor_name, details FROM audit_log ORDER BY id DESC LIMIT 1`).Scan(&actor, &details); err != nil {
			t.Fatal(err)
		}
		if actor != "201 Ext 201" || !strings.Contains(details, `"call_id":"c42"`) || !strings.Contains(details, `"call_flow_id":"7"`) {
			t.Errorf("the entry does not name the extension, the call and the flow: %q %s", actor, details)
		}
		select {
		case <-f.s.wake:
		default:
			t.Fatal("a stored change did not ask for a reload")
		}
	})
}

func TestMusicOnHoldKeepsTheClassAQueuePlays(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		classes := music.New(db, consolemedia.New(t.TempDir(), nil, nil))
		f.tx(func(tx *store.Tx) error { return classes.CreateClass(f.ctx, tx, "queue-music", music.SortAlpha) })
		x := Defaults()
		x.Number, x.Name, x.DepartmentID, x.MusicClass = "801", "Support line", f.dept, "queue-music"
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.Store.Create(f.ctx, tx, x)
			return err
		})
		c, _, err := classes.Class(f.ctx, "queue-music")
		if err != nil {
			t.Fatal(err)
		}
		if len(c.InUse) != 1 || c.InUse[0] != "queue:Support line" {
			t.Errorf("in use %q, want the queue", c.InUse)
		}
		err = db.InTx(f.ctx, func(tx *store.Tx) error {
			_, err := classes.DeleteClass(f.ctx, tx, "queue-music")
			return err
		})
		if !errors.Is(err, music.ErrInUse) {
			t.Errorf("deleting a class a queue plays: %v, want in use", err)
		}
	})
}

// A queue keeps its chat settings (#523), 3 and off by default, and
// refuses a chat limit outside 0 to 100.
func TestAQueueKeepsItsChatSettings(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		x := Defaults()
		x.Number, x.Name, x.DepartmentID = "801", "Support", f.dept
		if x.ChatLimit != 3 || x.ChatDuringCalls {
			t.Fatalf("the defaults %d %v", x.ChatLimit, x.ChatDuringCalls)
		}
		var id int64
		f.tx(func(tx *store.Tx) error {
			var err error
			id, err = f.s.Store.Create(f.ctx, tx, x)
			return err
		})
		got, err := Get(f.ctx, db, id)
		if err != nil || got.ChatLimit != 3 || got.ChatDuringCalls {
			t.Fatalf("a new queue %d %v %v", got.ChatLimit, got.ChatDuringCalls, err)
		}
		got.ChatLimit, got.ChatDuringCalls = 0, true
		f.tx(func(tx *store.Tx) error { return f.s.Store.Update(f.ctx, tx, got) })
		if again, err := Get(f.ctx, db, id); err != nil || again.ChatLimit != 0 || !again.ChatDuringCalls {
			t.Fatalf("after the change %d %v %v", again.ChatLimit, again.ChatDuringCalls, err)
		}
		for _, n := range []int{-1, 101} {
			got.ChatLimit = n
			err := db.InTx(f.ctx, func(tx *store.Tx) error { return f.s.Store.Update(f.ctx, tx, got) })
			if !errors.Is(err, ErrChatLimitInvalid) {
				t.Errorf("a chat limit of %d: %v", n, err)
			}
		}
	})
}
