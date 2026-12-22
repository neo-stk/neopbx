package bridges_test

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// hangUp stands in for whatever a destination would do: it ends the call
// at once, so the test sees only whether the engine sent the call there.
type hangUp struct{}

func (hangUp) Name() string { return "hang_up" }
func (hangUp) Enter(c *engine.Call) {
	c.End(engine.OutcomeNoAnswer, engine.EndedBySystem, asterisk.CauseNormal)
}
func (hangUp) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (hangUp) Timer(*engine.Call, string)                      {}
func (hangUp) Leave(*engine.Call)                              {}

// A bridge limited to department A, on the real directory: without a list
// of exposed numbers it reaches A's queue, menu and call flow, not B's,
// and not A's paging group or shared voicemail box. A second bridge of A
// that exposes those two numbers reaches them (#472). A bridge of every
// department without exposed numbers reaches both departments' queues,
// menus and flows, and neither the paging group nor the box (#2229).
func TestABridgeOfADepartmentReachesWhatItMayOnTheRealDirectory(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	calls, err := calling.New(db, "test-only-server-secret-of-some-length")
	if err != nil {
		t.Fatal(err)
	}
	flows, err := callflows.New(db, "test-only-server-secret-of-some-length")
	if err != nil {
		t.Fatal(err)
	}
	queues, menus, groups := queuestore.New(db), ivr.New(db), ringgroups.For(calls)
	a, _ := access.DefaultDepartment(ctx, db)
	var b int64
	var plain, exposing, open bridges.Bridge
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		d, _, err := access.GetDepartment(ctx, tx, a)
		if err != nil {
			return err
		}
		d.NumberRangeStart, d.NumberRangeEnd = "200", "299"
		if err := access.UpdateDepartment(ctx, tx, d); err != nil {
			return err
		}
		if b, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Sales", Language: "de", TimeZone: "Europe/Berlin",
			NumberRangeStart: "300", NumberRangeEnd: "399"}); err != nil {
			return err
		}
		for _, dept := range []struct {
			id     int64
			prefix string
		}{{a, "2"}, {b, "3"}} {
			q := queuestore.Defaults()
			q.Number, q.Name, q.DepartmentID = dept.prefix+"10", "Queue", dept.id
			if _, err := queues.Create(ctx, tx, q); err != nil {
				return fmt.Errorf("queue: %w", err)
			}
			if _, err := menus.Create(ctx, tx, ivr.Menu{Number: dept.prefix + "20", DepartmentID: dept.id, Name: "Menu"}); err != nil {
				return fmt.Errorf("menu: %w", err)
			}
			if _, err := flows.Create(ctx, tx, callflows.Flow{Number: dept.prefix + "30", DepartmentID: dept.id, Name: "Flow"}, callflows.NewDocument(), "owner"); err != nil {
				return fmt.Errorf("flow: %w", err)
			}
		}
		if _, err := groups.CreatePagingGroup(ctx, tx, ringgroups.PagingGroup{Number: "240", Name: "Warehouse", DepartmentID: a}); err != nil {
			return fmt.Errorf("paging group: %w", err)
		}
		if _, err := voicemail.CreateShared(ctx, tx, voicemail.SharedInput{Number: "250", Name: "Support", DepartmentID: a, Delivery: voicemail.DeliveryNone}, time.Now()); err != nil {
			return fmt.Errorf("voicemail box: %w", err)
		}
		bridge := func(prefix, exposed string, dept *int64) (bridges.Bridge, error) {
			id, err := bridges.Create(ctx, tx, calls, bridges.Bridge{Name: "Other office " + prefix, Mode: bridges.ModeAccept, Prefix: prefix,
				Exposed: exposed, Enabled: true, Inbound: true, Outbound: true, DepartmentID: dept}, "")
			if err != nil {
				return bridges.Bridge{}, err
			}
			return bridges.Get(ctx, tx, id)
		}
		if plain, err = bridge("8", "", &a); err != nil {
			return err
		}
		if open, err = bridge("7", "", nil); err != nil {
			return err
		}
		exposing, err = bridge("9", "240,250", &a)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	calls.Changed()

	routing := bridges.NewRouting(ctx, calls.Directory(), db)
	deadline := time.Now().Add(10 * time.Second)
	for {
		r, _ := routing.Routing(ctx)
		if _, ok := r.Trunks[exposing.TrunkID()]; ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the bridges never reached the routing")
		}
		time.Sleep(10 * time.Millisecond)
	}

	clk := clock.NewManual(time.Date(2027, 3, 3, 10, 0, 0, 0, time.UTC))
	ast := fake.New(clk, fake.Options{})
	dests := engine.NewDestinations(30 * time.Second)
	var reached []engine.Ref
	for _, kind := range []engine.DestinationKind{"queue", "ivr_menu", "call_flow", "paging_group", "voicemail"} {
		dests.Register(kind, engine.ResolverFunc(func(c *engine.Call, ref engine.Ref) (engine.Application, error) {
			reached = append(reached, ref)
			return hangUp{}, nil
		}))
	}
	journal := engine.NewMemoryJournal()
	ids := 0
	eng, err := engine.New(engine.Config{Asterisk: ast, Directory: calls.Directory(), Routing: routing, Journal: journal,
		Clock: clk, Destinations: dests, Logger: slog.New(slog.DiscardHandler),
		NewID: func() string { ids++; return "c" + strconv.Itoa(ids) }})
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { _ = eng.Run(runCtx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	settle := func() {
		t.Helper()
		sctx, scancel := context.WithTimeout(ctx, 5*time.Second)
		defer scancel()
		if err := eng.Sync(sctx); err != nil {
			t.Fatal(err)
		}
	}
	fromPlain := ast.AddPhone(astconf.TrunkEndpoint(plain.TrunkID()), asterisk.Party{}, fake.Behaviour{})
	fromExposing := ast.AddPhone(astconf.TrunkEndpoint(exposing.TrunkID()), asterisk.Party{}, fake.Behaviour{})
	fromOpen := ast.AddPhone(astconf.TrunkEndpoint(open.TrunkID()), asterisk.Party{}, fake.Behaviour{})

	for _, x := range []struct {
		from    *fake.Phone
		number  string
		reaches engine.DestinationKind
	}{
		{fromPlain, "210", "queue"},
		{fromPlain, "220", "ivr_menu"},
		{fromPlain, "230", "call_flow"},
		{fromPlain, "310", ""},
		{fromPlain, "320", ""},
		{fromPlain, "330", ""},
		{fromPlain, "240", ""},
		{fromPlain, "250", ""},
		{fromExposing, "240", "paging_group"},
		{fromExposing, "250", "voicemail"},
		{fromOpen, "210", "queue"},
		{fromOpen, "320", "ivr_menu"},
		{fromOpen, "330", "call_flow"},
		{fromOpen, "240", ""},
		{fromOpen, "250", ""},
	} {
		reached = nil
		x.from.CallIn(x.number, asterisk.Party{Number: "301"}, nil)
		settle()
		r, _ := journal.Get("c" + strconv.Itoa(ids))
		switch {
		case x.reaches == "" && (len(reached) != 0 || r.Outcome != engine.OutcomeBridgeRefused):
			t.Errorf("%s over %s reached %v (%s), want it refused", x.number, x.from.Endpoint(), reached, r.Outcome)
		case x.reaches != "" && (len(reached) != 1 || reached[0].Kind != x.reaches):
			t.Errorf("%s over %s reached %v (%s), want the %s", x.number, x.from.Endpoint(), reached, r.Outcome, x.reaches)
		}
		x.from.HangUp()
		settle()
	}
}

// Deleting a department deletes its bridges, and an outbound rule of the
// whole server that names one goes on without it: it can still be saved
// (#443).
func TestADeletedDepartmentsBridgeLeavesTheOutboundRules(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		calls, err := calling.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		var stays string
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			sales, err := access.CreateDepartment(ctx, tx, access.Department{Name: "Sales", Language: "de", TimeZone: "Europe/Berlin",
				NumberRangeStart: "300", NumberRangeEnd: "399"})
			if err != nil {
				return err
			}
			theirs := bridges.Bridge{Name: "Sales link", Mode: bridges.ModeAccept, DepartmentID: &sales}
			open := bridges.Bridge{Name: "Hamburg office", Mode: bridges.ModeAccept}
			gone, err := bridges.Create(ctx, tx, calls, theirs, "")
			if err != nil {
				return err
			}
			left, err := bridges.Create(ctx, tx, calls, open, "")
			if err != nil {
				return err
			}
			stays = bridges.TrunkID(left)
			if _, err := calls.CreateOutboundRule(ctx, tx, calling.OutboundRule{Name: "Out", TrunkIDs: []string{bridges.TrunkID(gone), stays}}); err != nil {
				return err
			}
			return access.DeleteDepartment(ctx, tx, sales)
		}); err != nil {
			t.Fatal(err)
		}
		rules, _, err := calling.ListOutboundRules(ctx, db, access.Scope{All: true}, 10, 0)
		if err != nil || len(rules) != 1 || len(rules[0].TrunkIDs) != 1 || rules[0].TrunkIDs[0] != stays {
			t.Fatalf("rules %+v, %v; want only %s", rules, err, stays)
		}
	})
}
