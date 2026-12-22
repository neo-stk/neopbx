package reports_test

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/reports"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
)

// The correctness suite plays a scripted morning of calls through the
// call engine on the fake Asterisk with a manual clock: internal calls,
// calls from a trunk to an extension and to a queue, calls to a ring
// group, outbound and emergency calls. It writes the journal the engine
// made into each database and holds every report against numbers worked
// out by hand from the script below.
//
// Monday 2026-12-07, UTC (Berlin is an hour ahead):
//
//	09:00:00 C1  Alice 201 calls Bob 202; Bob answers after 5 s, they talk 60 s.
//	09:02:00 C2  Alice calls Carol 203; nobody answers in 30 s.
//	09:03:00 C3  Bob calls Alice and hangs up after 8 s.
//	09:04:00 C4  +49 40 call DID ...001 (Alice); she answers after 4 s, 120 s talk.
//	09:07:00 C5  a caller on DID ...002 (queue 700): Bob rings 15 s, then Dave
//	             answers after 3 s (wait 18 s), 90 s talk, 10 s wrap-up.
//	09:10:00 C6  queue caller: Bob rings 15 s, Dave 10 s, the caller hangs up (25 s).
//	09:11:00 C7  queue caller: nobody answers until the 60 s maximum wait.
//	09:13:00 C8  Bob calls ring group 600 (Carol, Alice); Carol answers after 6 s, 30 s talk.
//	09:14:00 C9  Bob calls 600; nobody answers in 20 s.
//	09:15:00 C10 Dave calls 600 and hangs up after 7 s.
//	09:16:00 C11 Alice calls 030 23125999; answered after 1 s, 61 s talk.
//	09:18:00 C12 Bob calls 0044 20 7946 0123; answered after 1 s, 30 s talk.
//	09:19:00 C13 Carol calls 112; answered after 1 s, 10 s talk.
//	09:20:00 the report runs.
//
// Alice, Bob and Dave are in Support (department 2), Carol in Sales (3).
// The queue (Support) has Bob and Dave as agents in that order (hunt),
// SLA 20 s; the ring group (Sales) rings everyone at once for 20 s.

var day = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

type played struct {
	records   []engine.CallRecord
	summaries []queues.LiveSummary
	end       time.Time
}

var scenario struct {
	once sync.Once
	p    played
	err  error
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

// numbers resolves the queue and ring group numbers.
type numbers struct {
	*engine.MemoryDirectory
	refs map[string]engine.Ref
}

func (d *numbers) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if ref, ok := d.refs[number]; ok {
		return engine.Destination{Kind: ref.Kind, ID: ref.ID, Number: number}, nil
	}
	return d.MemoryDirectory.ResolveNumber(ctx, number)
}

// play runs the script once.
func play(t *testing.T) played {
	scenario.once.Do(func() { scenario.p, scenario.err = runScript(t) })
	if scenario.err != nil {
		t.Fatal(scenario.err)
	}
	return scenario.p
}

func runScript(t *testing.T) (played, error) {
	var out played
	clk := clock.NewManual(day)
	ast := fake.New(clk, fake.Options{})
	dir := &numbers{MemoryDirectory: engine.NewMemoryDirectory(), refs: map[string]engine.Ref{
		"600": {Kind: ringgroups.KindRingGroup, ID: "1"},
	}}
	journal := engine.NewMemoryJournal()
	var mu sync.Mutex
	logger := slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelWarn}))
	qm := queues.New(queues.Options{
		Rand:   rand.New(rand.NewPCG(1, 2)),
		Logger: logger,
		Publish: func(s queues.LiveSummary) {
			mu.Lock()
			out.summaries = append(out.summaries, s)
			mu.Unlock()
		},
	})
	src := &ringgroups.MemorySource{Ring: map[string]ringgroups.RingGroup{"1": {
		ID: 1, DepartmentID: 3, Number: "600", Name: "Sales line", Strategy: ringgroups.StrategyRingAll, RingSeconds: 20,
		Members: []ringgroups.Member{{ExtensionID: 3, Number: "203", DepartmentID: 3}, {ExtensionID: 1, Number: "201", DepartmentID: 2}},
	}}, Paging: map[string]ringgroups.PagingGroup{}}
	rt := &ringgroups.Runtime{Source: src}
	dests := engine.NewDestinations(30 * time.Second)
	qm.Register(dests)
	rt.Register(dests)
	plan, err := numbering.Get("DE")
	if err != nil {
		return out, err
	}
	routing := &engine.Routing{
		Plan: plan,
		Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true, Outbound: true,
			MainNumber: "+493023125000", Numbers: []string{"+493023125000", "+493023125001", "+493023125002"}, Domain: "carrier.example",
			NetworkHeader: "pai", CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164,
			InboundFormat: numbering.FormatNational, InboundSource: "request_uri"}},
		DIDs: map[string]engine.DID{
			"+493023125001": {Number: "+493023125001", TrunkID: "1", DepartmentID: "2", Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "1"}},
			"+493023125002": {Number: "+493023125002", TrunkID: "1", DepartmentID: "2", Destination: engine.Ref{Kind: queues.Kind, ID: "1"}},
		},
		Outbound:  []engine.OutboundRule{{ID: "1", TrunkIDs: []string{"1"}}},
		Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
	}
	ids := 0
	eng, err := engine.New(engine.Config{
		Asterisk:     ast,
		Directory:    qm.Directory(rt.Directory(dir)),
		Journal:      journal,
		Clock:        clk,
		Destinations: dests,
		Routing:      engine.StaticRouting{R: routing},
		Logger:       logger,
		RingTimeout:  30 * time.Second,
		NewID: func() string {
			ids++
			return fmt.Sprintf("c%d", ids)
		},
	})
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = eng.Run(ctx) }()
	defer func() { cancel(); <-done }()
	if err := qm.Attach(context.Background(), eng); err != nil {
		return out, err
	}
	settle := func() {
		sctx, scancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer scancel()
		_ = eng.Sync(sctx)
	}
	until := func(at time.Time) {
		for {
			settle()
			next, ok := clk.Next()
			if !ok || next.After(at) {
				break
			}
			clk.Set(next)
		}
		clk.Set(at)
		settle()
	}
	at := func(s string) time.Time {
		d, err := time.ParseDuration(s)
		if err != nil {
			panic(err)
		}
		return day.Add(d)
	}
	phone := func(id, number, name, dept string) *fake.Phone {
		dir.AddExtension(engine.Extension{ID: id, Number: number, Name: name, DepartmentID: dept})
		dir.AddDevice(engine.Device{ID: "d" + id, ExtensionID: id})
		return ast.AddPhone(engine.EndpointPrefix+"d"+id, asterisk.Party{Name: name, Number: number}, fake.Behaviour{})
	}
	alice := phone("1", "201", "Alice", "2")
	bob := phone("2", "202", "Bob", "2")
	carol := phone("3", "203", "Carol", "3")
	dave := phone("4", "204", "Dave", "2")
	carrier := ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	q := queues.Queue{ID: "1", Number: "700", Name: "Support queue", DepartmentID: "2", Strategy: queues.Hunt,
		Ring: 15 * time.Second, MaxWait: 60 * time.Second, WrapUp: 10 * time.Second, SLA: 20 * time.Second, StatsReset: queues.ResetNever,
		Agents: []queues.Agent{{ExtensionID: "2", Skill: 1, LoggedIn: true}, {ExtensionID: "4", Skill: 1, LoggedIn: true}}}
	if err := q.Validate(); err != nil {
		return out, err
	}
	if err := qm.Load(context.Background(), queues.Snapshot{Queues: []queues.Queue{q}, Breaks: map[string]bool{}}); err != nil {
		return out, err
	}
	settle()
	check := func(ok bool, what string) error {
		if !ok {
			return fmt.Errorf("script: %s at %s", what, clk.Now().Format("15:04:05"))
		}
		return nil
	}
	steps := []func() error{
		// C1
		func() error { alice.Dial("202"); until(at("5s")); return check(bob.Answer(), "Bob answers C1") },
		func() error { until(at("65s")); return check(alice.HangUp(), "Alice ends C1") },
		// C2
		func() error {
			until(at("2m"))
			alice.Dial("203")
			until(at("2m31s"))
			return check(alice.Calls() == 0, "C2 ended")
		},
		// C3
		func() error {
			until(at("3m"))
			bob.Dial("201")
			until(at("3m8s"))
			return check(bob.HangUp(), "Bob cancels C3")
		},
		// C4
		func() error {
			until(at("4m"))
			carrier.CallIn("03023125001", asterisk.Party{Number: "03023125123", Name: "Karla Weber"}, nil)
			until(at("4m4s"))
			return check(alice.Answer(), "Alice answers C4")
		},
		func() error { until(at("6m4s")); return check(carrier.HangUp(), "the caller ends C4") },
		// C5
		func() error {
			until(at("7m"))
			carrier.CallIn("03023125002", asterisk.Party{Number: "03023125124"}, nil)
			settle()
			if err := check(bob.Ringing(), "Bob rings for C5"); err != nil {
				return err
			}
			until(at("7m15s"))
			if err := check(dave.Ringing(), "Dave rings for C5"); err != nil {
				return err
			}
			until(at("7m18s"))
			return check(dave.Answer(), "Dave answers C5")
		},
		func() error { until(at("8m48s")); return check(carrier.HangUp(), "the caller ends C5") },
		// C6
		func() error {
			until(at("10m"))
			carrier.CallIn("03023125002", asterisk.Party{Number: "03023125125"}, nil)
			until(at("10m15s"))
			if err := check(dave.Ringing(), "Dave rings for C6"); err != nil {
				return err
			}
			until(at("10m25s"))
			return check(carrier.HangUp(), "the caller gives up C6")
		},
		// C7
		func() error {
			until(at("11m"))
			carrier.CallIn("03023125002", asterisk.Party{Number: "03023125126"}, nil)
			// After the maximum wait the caller hears why the queue lets
			// them go (#1484), then the call ends.
			until(at("12m30s"))
			return check(carrier.Calls() == 0, "C7 timed out")
		},
		// C8
		func() error {
			until(at("13m"))
			bob.Dial("600")
			settle()
			if err := check(carol.Ringing() && alice.Ringing(), "the ring group rings for C8"); err != nil {
				return err
			}
			until(at("13m6s"))
			return check(carol.Answer(), "Carol answers C8")
		},
		func() error { until(at("13m36s")); return check(bob.HangUp(), "Bob ends C8") },
		// C9
		func() error {
			until(at("14m"))
			bob.Dial("600")
			until(at("14m21s"))
			return check(bob.Calls() == 0, "C9 ended")
		},
		// C10
		func() error {
			until(at("15m"))
			dave.Dial("600")
			until(at("15m7s"))
			return check(dave.HangUp(), "Dave cancels C10")
		},
		// C11
		func() error {
			until(at("16m"))
			alice.Dial("03023125999")
			until(at("17m2s"))
			return check(alice.HangUp(), "Alice ends C11")
		},
		// C12
		func() error {
			until(at("18m"))
			bob.Dial("00442079460123")
			until(at("18m31s"))
			return check(bob.HangUp(), "Bob ends C12")
		},
		// C13
		func() error {
			until(at("19m"))
			carol.Dial("112")
			until(at("19m11s"))
			return check(carol.HangUp(), "Carol ends C13")
		},
		func() error { until(at("20m")); return nil },
	}
	for _, s := range steps {
		if err := s(); err != nil {
			return out, err
		}
	}
	out.records = journal.All()
	out.end = clk.Now()
	mu.Lock()
	defer mu.Unlock()
	return out, nil
}

// seed writes the departments, extensions, trunk, DIDs, queue and ring
// group of the script into db, and the journal and agent states.
func seed(t *testing.T, db *store.DB, p played) {
	t.Helper()
	ctx := context.Background()
	now := store.TimeValue(day.Add(-time.Hour))
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO departments (id, name, created_at, updated_at) VALUES (2, 'Support', ?, ?), (3, 'Sales', ?, ?)`, now, now, now, now)
	for _, e := range []struct {
		id         int
		number     string
		name       string
		department int
	}{{1, "201", "Alice", 2}, {2, "202", "Bob", 2}, {3, "203", "Carol", 3}, {4, "204", "Dave", 2}} {
		exec(`INSERT INTO extensions (id, number, department_id, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			e.id, e.number, e.department, e.name, now, now)
	}
	exec(`INSERT INTO trunks (id, name, created_at, updated_at) VALUES (1, 'Carrier', ?, ?)`, now, now)
	exec(`INSERT INTO dids (id, number, trunk_id, department_id, name, destination_kind, destination_id, created_at, updated_at)
		VALUES (1, '+493023125001', 1, 2, 'Alice direct', 'extension', '1', ?, ?), (2, '+493023125002', 1, 2, 'Hotline', 'queue', '1', ?, ?)`,
		now, now, now, now)
	exec(`INSERT INTO queues (id, number, department_id, name, strategy, sla_seconds, created_at, updated_at)
		VALUES (1, '700', 2, 'Support queue', 'hunt', 20, ?, ?)`, now, now)
	exec(`INSERT INTO queue_agents (queue_id, extension_id, position, skill, logged_in) VALUES (1, 2, 0, 1, 1), (1, 4, 1, 1, 1)`)
	exec(`INSERT INTO ring_groups (id, department_id, number, name, created_at, updated_at) VALUES (1, 3, '600', 'Sales line', ?, ?)`, now, now)
	if db.IsPostgres() {
		for _, table := range []string{"departments", "extensions", "trunks", "dids", "queues", "ring_groups"} {
			exec(`SELECT setval(pg_get_serial_sequence('` + table + `', 'id'), (SELECT MAX(id) FROM ` + table + `))`)
		}
	}
	if err := db.InTx(ctx, func(tx *store.Tx) error { return calling.WriteCalls(ctx, tx, p.records) }); err != nil {
		t.Fatal(err)
	}
	tr := reports.NewStateTracker(db)
	for _, s := range p.summaries {
		if err := tr.Observe(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
}

// report runs a report on day in Berlin time.
func report(t *testing.T, db *store.DB, id string, scope access.Scope, now time.Time, extra ...string) *reports.Result {
	t.Helper()
	def, ok := reports.Get(id)
	if !ok {
		t.Fatalf("no report %s", id)
	}
	vals := map[string]string{"from": "2026-12-07", "to": "2026-12-07", "time_zone": "Europe/Berlin"}
	for i := 0; i+1 < len(extra); i += 2 {
		vals[extra[i]] = extra[i+1]
	}
	p, err := reports.Parse(def, func(k string) string { return vals[k] }, now, time.UTC)
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	res, err := reports.Run(context.Background(), db, def, p, scope, 1000, 0, now)
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return res
}

// expect holds rows of a report against wanted values: the key column's
// value picks the row, and each wanted column must match.
type expect struct {
	key  string
	rows map[string]map[string]any
}

func check(t *testing.T, res *reports.Result, e expect) {
	t.Helper()
	found := map[string]reports.Row{}
	for _, r := range res.Rows {
		found[fmt.Sprint(r[e.key])] = r
	}
	for k, want := range e.rows {
		row, ok := found[k]
		if !ok {
			t.Errorf("%s: no row %s=%s in %v", res.Def.ID, e.key, k, res.Rows)
			continue
		}
		for col, v := range want {
			if !same(row[col], v) {
				t.Errorf("%s %s=%s: %s is %v, want %v", res.Def.ID, e.key, k, col, row[col], v)
			}
		}
	}
}

func checkTotals(t *testing.T, res *reports.Result, want map[string]any) {
	t.Helper()
	for col, v := range want {
		if !same(res.Totals[col], v) {
			t.Errorf("%s totals: %s is %v, want %v", res.Def.ID, col, res.Totals[col], v)
		}
	}
}

func same(got, want any) bool {
	switch w := want.(type) {
	case int:
		g, ok := got.(int64)
		return ok && g == int64(w)
	case float64:
		g, ok := got.(float64)
		return ok && g == w
	case nil:
		return got == nil
	}
	return fmt.Sprint(got) == fmt.Sprint(want)
}

var all = access.Scope{All: true}

func TestReportsMatchTheScriptedMorning(t *testing.T) {
	p := play(t)
	if len(p.records) != 13 {
		for _, r := range p.records {
			t.Logf("%s %s %s->%s %s", r.ID, r.Direction, r.From.Number, r.To.Number, r.Outcome)
		}
		t.Fatalf("the script made %d calls, want 13", len(p.records))
	}
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		seed(t, db, p)
		now := p.end
		run := func(t *testing.T, id string, extra ...string) *reports.Result {
			return report(t, db, id, all, now, extra...)
		}

		t.Run("calls by direction", func(t *testing.T) {
			res := run(t, "calls_by_direction")
			check(t, res, expect{"direction", map[string]map[string]any{
				"internal":  {"calls": 6, "answered": 2, "missed": 2, "abandoned": 2, "failed": 0, "answered_percent": 33.3, "ring_ms_avg": 5500, "talk_ms": 90000, "talk_ms_avg": 45000, "talk_ms_max": 60000},
				"inbound":   {"calls": 4, "answered": 2, "missed": 1, "abandoned": 1, "ring_ms_avg": 11000, "talk_ms": 210000, "talk_ms_max": 120000},
				"outbound":  {"calls": 2, "answered": 2, "ring_ms_avg": 1000, "talk_ms": 91000, "talk_ms_avg": 45500},
				"emergency": {"calls": 1, "answered": 1, "talk_ms": 10000},
			}})
			checkTotals(t, res, map[string]any{"calls": 13, "answered": 7, "missed": 3, "abandoned": 3, "failed": 0, "talk_ms": 401000, "answered_percent": 53.8, "talk_ms_max": 120000})
		})

		t.Run("calls by extension", func(t *testing.T) {
			check(t, run(t, "calls_by_extension"), expect{"extension", map[string]map[string]any{
				"201": {"received": 2, "answered": 1, "missed": 1, "made": 3, "made_answered": 2, "talk_ms": 241000, "ring_ms_avg": 4000},
				"202": {"received": 1, "answered": 1, "missed": 0, "made": 4, "made_answered": 2, "talk_ms": 120000, "ring_ms_avg": 5000},
				"203": {"received": 2, "answered": 1, "missed": 1, "made": 1, "made_answered": 1, "talk_ms": 40000, "ring_ms_avg": 6000},
				"204": {"received": 1, "answered": 1, "made": 1, "made_answered": 0, "talk_ms": 90000, "ring_ms_avg": 18000},
			}})
		})

		t.Run("calls by department", func(t *testing.T) {
			check(t, run(t, "calls_by_department"), expect{"department", map[string]map[string]any{
				"Support": {"calls": 12, "inbound": 4, "internal": 6, "outbound": 2, "emergency": 0},
				"Sales":   {"calls": 1, "emergency": 1},
			}})
		})

		t.Run("hours, weekdays and periods in the reader's time zone", func(t *testing.T) {
			res := run(t, "calls_by_hour")
			if len(res.Rows) != 24 {
				t.Fatalf("%d hours", len(res.Rows))
			}
			check(t, res, expect{"hour", map[string]map[string]any{"10": {"calls": 13}, "9": {"calls": 0}, "11": {"calls": 0}}})
			res = run(t, "calls_by_weekday")
			check(t, res, expect{"weekday", map[string]map[string]any{"1": {"calls": 13, "answered": 7}, "7": {"calls": 0}}})
			check(t, run(t, "calls_by_period"), expect{"period", map[string]map[string]any{"2026-12-07": {"calls": 13, "inbound": 4}}})
			check(t, run(t, "calls_by_period", "group_by", "week"), expect{"period", map[string]map[string]any{"2026-W50": {"calls": 13}}})
			check(t, run(t, "calls_by_period", "group_by", "month"), expect{"period", map[string]map[string]any{"2026-12": {"calls": 13}}})
			res = run(t, "calls_by_period", "group_by", "hour")
			check(t, res, expect{"period", map[string]map[string]any{"2026-12-07 10:00": {"calls": 13}, "2026-12-07 09:00": {"calls": 0}}})
			// In UTC the same calls are at nine.
			check(t, run(t, "calls_by_hour", "time_zone", "UTC"), expect{"hour", map[string]map[string]any{"9": {"calls": 13}, "10": {"calls": 0}}})
		})

		t.Run("ring and talk times", func(t *testing.T) {
			check(t, run(t, "ring_and_talk_times"), expect{"direction", map[string]map[string]any{
				"internal": {"answered": 2, "ring_ms_avg": 5500, "ring_ms_max": 6000, "talk_ms_avg": 45000, "talk_ms_max": 60000},
				"inbound":  {"answered": 2, "ring_ms_avg": 11000, "ring_ms_max": 18000},
			}})
		})

		t.Run("abandoned calls", func(t *testing.T) {
			res := run(t, "abandoned_calls")
			if res.Total != 3 {
				t.Fatalf("%d abandoned calls: %v", res.Total, res.Rows)
			}
			check(t, res, expect{"call_id", map[string]map[string]any{"c3": {"wait_ms": 8000}, "c6": {"wait_ms": 25000}, "c10": {"wait_ms": 7000}}})
			checkTotals(t, res, map[string]any{"wait_ms": 25000})
		})

		t.Run("user activity", func(t *testing.T) {
			check(t, run(t, "user_activity"), expect{"extension", map[string]map[string]any{
				"201": {"period": "2026-12-07", "received": 2, "answered": 1, "unanswered": 1, "made": 3, "talk_ms": 241000},
				"204": {"received": 1, "answered": 1, "made": 1},
			}})
			// Over several days the calls stay on their day.
			check(t, run(t, "user_activity", "from", "2026-12-05", "to", "2026-12-09"), expect{"extension", map[string]map[string]any{
				"201": {"period": "2026-12-07", "received": 2, "made": 3},
			}})
		})

		t.Run("trunks and numbers", func(t *testing.T) {
			res := run(t, "calls_by_trunk")
			check(t, res, expect{"trunk", map[string]map[string]any{
				"Carrier": {"inbound": 4, "inbound_answered": 2, "outbound": 2, "outbound_answered": 2, "emergency": 1, "calls": 7, "talk_ms": 311000, "billed_minutes": 8},
			}})
			check(t, run(t, "calls_by_did"), expect{"did", map[string]map[string]any{
				"+493023125001": {"did_name": "Alice direct", "calls": 1, "answered": 1, "ring_ms_avg": 4000, "talk_ms": 120000},
				"+493023125002": {"did_name": "Hotline", "calls": 3, "answered": 1, "missed": 1, "abandoned": 1, "ring_ms_avg": 18000, "talk_ms": 90000},
			}})
			check(t, run(t, "outbound_by_rule"), expect{"trunk", map[string]map[string]any{
				"Carrier": {"calls": 2, "answered": 2, "unanswered": 0, "talk_ms": 91000, "billed_minutes": 3},
			}})
			check(t, run(t, "call_minutes_by_destination"), expect{"class", map[string]map[string]any{
				"national":      {"calls": 1, "answered": 1, "talk_ms": 61000, "billed_minutes": 2},
				"international": {"calls": 1, "talk_ms": 30000, "billed_minutes": 1},
				"emergency":     {"calls": 1, "talk_ms": 10000, "billed_minutes": 1},
			}})
			check(t, run(t, "call_minutes_by_destination", "group_by", "extension"), expect{"extension", map[string]map[string]any{
				"201": {"class": "national", "billed_minutes": 2}, "202": {"class": "international"}, "203": {"class": "emergency"},
			}})
			check(t, run(t, "trunk_usage"), expect{"trunk", map[string]map[string]any{
				"Carrier": {"calls": 7, "inbound": 4, "outbound": 3, "peak_calls": 1, "call_limit": 0, "peak_percent": nil},
			}})
			res = run(t, "concurrent_calls")
			check(t, res, expect{"period", map[string]map[string]any{"2026-12-07 10:00": {"calls": 13, "peak_calls": 1}, "2026-12-07 11:00": {"calls": 0, "peak_calls": 0}}})
		})

		t.Run("queues", func(t *testing.T) {
			check(t, run(t, "queue_performance"), expect{"queue", map[string]map[string]any{
				"700": {"received": 3, "handled": 1, "not_handled": 2, "handled_percent": 33.3, "abandoned": 1, "timed_out": 1, "turned_away": 0, "no_agents": 0},
			}})
			check(t, run(t, "queue_details"), expect{"queue", map[string]map[string]any{
				"700": {"calls": 3, "answered": 1, "abandoned": 1, "serviced_percent": 33.3, "wait_ms_avg": 18000, "wait_ms_max": 60000, "talk_ms": 90000, "talk_ms_avg": 90000},
			}})
			check(t, run(t, "queue_team"), expect{"queue", map[string]map[string]any{
				"700": {"agents": 2, "logged_in": 2, "agents_answering": 1, "answered": 1, "answered_per_agent": 1, "talk_ms": 90000},
			}})
			check(t, run(t, "queue_answered_by_wait"), expect{"queue", map[string]map[string]any{
				"700": {"answered": 1, "wait_0_10": 0, "wait_10_20": 1, "wait_20_30": 0},
			}})
			check(t, run(t, "queue_sla"), expect{"queue", map[string]map[string]any{
				"700": {"sla_seconds": 20, "calls": 3, "short_abandoned": 0, "counted": 3, "answered_in_sla": 1, "answered_after_sla": 0, "unanswered": 2, "missed_sla": 2, "sla_percent": 33.3},
			}})
			check(t, run(t, "queue_sla", "short_abandon_seconds", "30"), expect{"queue", map[string]map[string]any{
				"700": {"short_abandoned": 1, "counted": 2, "sla_percent": 50.0},
			}})
			check(t, run(t, "queue_sla", "sla_seconds", "15"), expect{"queue", map[string]map[string]any{
				"700": {"sla_seconds": 15, "answered_in_sla": 0, "answered_after_sla": 1},
			}})
			res := run(t, "queue_sla_breaches")
			if res.Total != 2 {
				t.Errorf("%d SLA breaches: %v", res.Total, res.Rows)
			}
			check(t, res, expect{"call_id", map[string]map[string]any{"c6": {"wait_ms": 25000, "outcome": "abandoned"}, "c7": {"wait_ms": 60000, "outcome": "timeout"}}})
			res = run(t, "queue_abandoned")
			if res.Total != 1 {
				t.Errorf("%d abandoned queue calls: %v", res.Total, res.Rows)
			}
			check(t, res, expect{"call_id", map[string]map[string]any{"c6": {"wait_ms": 25000, "agents_polled": 2, "from_number": "+493023125125"}}})
		})

		t.Run("agents", func(t *testing.T) {
			check(t, run(t, "agent_performance"), expect{"extension", map[string]map[string]any{
				"202": {"offered": 3, "answered": 0, "missed": 3, "talk_ms": 0},
				"204": {"offered": 3, "answered": 1, "missed": 2, "answered_percent": 33.3, "talk_ms": 90000},
			}})
			// Calls outside the queue count as busy (#541). Bob: C1 5 s ringing and
			// 60 s talk, C3 8 s, C8 6 + 30 s, C9 20 s, C12 1 + 30 s = 160 s. Dave:
			// C5 90 s and his own C10 7 s = 97 s.
			check(t, run(t, "agent_states"), expect{"extension", map[string]map[string]any{
				"202": {"ringing_ms": 60000, "busy_ms": 160000, "wrap_up_ms": 0, "available_ms": 980000, "logged_in_ms": 1200000},
				"204": {"ringing_ms": 41000, "busy_ms": 97000, "wrap_up_ms": 10000, "available_ms": 1052000, "logged_in_ms": 1200000},
			}})
		})

		t.Run("ring groups", func(t *testing.T) {
			check(t, run(t, "ring_groups"), expect{"ring_group", map[string]map[string]any{
				"600": {"calls": 3, "answered": 1, "abandoned": 1, "not_answered": 1, "answered_percent": 33.3, "wait_ms_avg": 6000, "talk_ms": 30000},
			}})
			check(t, run(t, "ring_group_members"), expect{"extension", map[string]map[string]any{
				"203": {"rung": 3, "answered": 1, "missed": 2, "skipped": 0},
				"201": {"rung": 3, "answered": 0, "missed": 3},
			}})
		})

		t.Run("number routing", func(t *testing.T) {
			check(t, run(t, "did_routing"), expect{"did", map[string]map[string]any{
				"+493023125001": {"destination_kind": "extension", "destination": "201 Alice", "trunk": "Carrier"},
				"+493023125002": {"destination_kind": "queue", "destination": "700 Support queue"},
			}})
		})
	})
}
