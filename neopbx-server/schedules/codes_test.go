package schedules_test

import (
	"context"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"log/slog"
	"strconv"
	"strings"
	"sync/atomic"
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
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

// TestFeatureCodesSwitchOfficeHoursForThoseWhoMay dials *52*<code> and
// *53*<code> from the phones of a receptionist and of a plain user, on
// the real directory over SQLite and the fake Asterisk.
func TestFeatureCodesSwitchOfficeHoursForThoseWhoMay(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	calls, err := calling.New(db, "test-only-server-secret-of-some-length")
	if err != nil {
		t.Fatal(err)
	}
	dept, _ := access.DefaultDepartment(ctx, db)
	now := store.TimeValue(time.Now())
	phone := func(tx *store.Tx, username, role, number string) string {
		acc, err := tx.Insert(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES (?, ?, ?)`, username, now, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := access.SetMembership(ctx, tx, signinproof.ForTest(), acc, dept, role); err != nil {
			t.Fatal(err)
		}
		ext, err := calls.CreateExtension(ctx, tx, calling.Extension{Number: number, DepartmentID: dept, AccountID: &acc, Name: username, Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		dev, _, err := calls.CreateDevice(ctx, tx, calling.Device{ExtensionID: ext, Name: "Desk", Kind: calling.DeviceDeskPhone, Transport: "udp", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		return strconv.FormatInt(dev, 10)
	}
	var reception, user string
	var sched int64
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		reception = phone(tx, "e2e_receptionist", "receptionist", "201")
		user = phone(tx, "e2e_user", "user", "202")
		sched, err = calls.Schedules().Create(ctx, tx, schedules.Schedule{Name: "Office", DepartmentID: dept, Code: "7",
			Hours: []schedules.Range{{Day: "wednesday", Start: "00:00", End: "24:00"}}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	calls.Changed()

	clk := clock.NewManual(time.Date(2027, 3, 3, 10, 0, 0, 0, time.UTC))
	ast := fake.New(clk, fake.Options{})
	dests := engine.NewDestinations(30 * time.Second)
	dests.Register(schedules.KindOverride, &schedules.OverrideResolver{DB: db, Store: calls.Schedules(), Changed: calls.Changed})
	journal := engine.NewMemoryJournal()
	ids := 0
	eng, err := engine.New(engine.Config{Asterisk: ast, Directory: calls.Directory(), Routing: calls.Directory(), Journal: journal,
		Clock: clk, Destinations: dests, Logger: slog.New(slog.DiscardHandler),
		NewID: func() string { ids++; return fmt.Sprintf("c%d", ids) }})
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
	rec := ast.AddPhone("dev-"+reception, asterisk.Party{Number: "201"}, fake.Behaviour{})
	usr := ast.AddPhone("dev-"+user, asterisk.Party{Number: "202"}, fake.Behaviour{})
	state := func() engine.HoursState {
		t.Helper()
		st, err := calls.Schedules().HoursState(ctx, strconv.FormatInt(sched, 10), clk.Now())
		if err != nil {
			t.Fatal(err)
		}
		return st
	}

	// A plain user may not close the office.
	ended := func(id string) func() bool {
		return func() bool { r, _ := journal.Get(id); return !r.EndedAt.IsZero() }
	}
	usr.Dial("*52*7")
	waitUntil(t, settle, ended("c1"))
	if state() != engine.HoursOpen {
		t.Fatal("a user closed the office")
	}
	if r, _ := journal.Get("c1"); r.Outcome != engine.OutcomeFailed || r.Segments[0].Result != "refused" {
		t.Fatalf("user: %s %+v", r.Outcome, r.Segments)
	}
	// The receptionist may.
	rec.Dial("*52*7")
	waitUntil(t, settle, ended("c2"))
	if state() != engine.HoursClosed {
		t.Fatal("the receptionist's code did not close the office")
	}
	x, _ := schedules.Get(ctx, db, sched)
	if x.Override == nil || x.Override.SetBy != "extension 201" {
		t.Fatalf("override %+v", x.Override)
	}
	var n int
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'schedule.override_set'`).Scan(&n)
	if n != 1 {
		t.Fatalf("%d audit entries", n)
	}
	// While the database does not take the change, another call goes on, and
	// the code answers only once it is saved (#2835).
	release := make(chan struct{})
	writing := make(chan struct{}, 1)
	restore := db.SetQueryHook(func(_ context.Context, query string) {
		if strings.HasPrefix(query, "UPDATE schedules") {
			writing <- struct{}{}
			<-release
		}
	})
	rec.Dial("*53*7")
	select {
	case <-writing:
	case <-time.After(5 * time.Second):
		t.Fatal("the code writes nothing")
	}
	usr.Dial("*52*7")
	sctx, scancel := context.WithTimeout(ctx, time.Second)
	if err := eng.Sync(sctx); err != nil {
		t.Error("the engine waits for the database")
	}
	scancel()
	if r, _ := journal.Get("c3"); !r.EndedAt.IsZero() || !r.AnsweredAt.IsZero() {
		t.Errorf("the code answered before the change was saved: %+v", r)
	}
	close(release)
	restore()
	waitUntil(t, settle, ended("c3"))
	if state() != engine.HoursOpen {
		t.Fatal("*53* did not give the schedule back")
	}
	// Two codes in quick succession end in the last one, also when the first
	// takes longer to reach the database.
	release = make(chan struct{})
	reads := atomic.Int32{}
	restore = db.SetQueryHook(func(_ context.Context, query string) {
		if strings.HasPrefix(query, "SELECT account_id, number FROM extensions") && reads.Add(1) == 1 {
			writing <- struct{}{}
			<-release
		}
	})
	rec.Dial("*52*7")
	<-writing
	rec.Dial("*53*7")
	settle()
	time.Sleep(100 * time.Millisecond)
	close(release)
	waitUntil(t, settle, func() bool { return ended("c5")() && ended("c6")() })
	restore()
	if state() != engine.HoursOpen {
		t.Error("the code dialled first won")
	}
	if r, _ := journal.Get("c3"); r.Outcome != engine.OutcomeAnswered || r.Segments[0].Result != "resume" {
		t.Fatalf("resume: %s %+v", r.Outcome, r.Segments)
	}
}

// waitUntil settles the engine until cond holds: the codes save beside its
// step.
func waitUntil(t *testing.T, settle func(), cond func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		settle()
		if cond() {
			return
		}
		if time.Now().After(end) {
			t.Fatal("it did not happen within 10 seconds")
		}
	}
}

// The office hours codes act only for the extension whose own phone
// dialled them (P147a): a plain user calls the receptionist, who may
// switch the hours, and transfers the receptionist blind to *52*7. The
// office stays open, and the transferred call ends refused.
func TestAnOfficeHoursCodeReachedByAHandOverChangesNothing(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	calls, err := calling.New(db, "test-only-server-secret-of-some-length")
	if err != nil {
		t.Fatal(err)
	}
	dept, _ := access.DefaultDepartment(ctx, db)
	now := store.TimeValue(time.Now())
	phone := func(tx *store.Tx, username, role, number string) string {
		acc, err := tx.Insert(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES (?, ?, ?)`, username, now, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := access.SetMembership(ctx, tx, signinproof.ForTest(), acc, dept, role); err != nil {
			t.Fatal(err)
		}
		ext, err := calls.CreateExtension(ctx, tx, calling.Extension{Number: number, DepartmentID: dept, AccountID: &acc, Name: username, Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		dev, _, err := calls.CreateDevice(ctx, tx, calling.Device{ExtensionID: ext, Name: "Desk", Kind: calling.DeviceDeskPhone, Transport: "udp", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		return strconv.FormatInt(dev, 10)
	}
	var reception, user string
	var sched int64
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		reception = phone(tx, "e2e_receptionist", "receptionist", "201")
		user = phone(tx, "e2e_user", "user", "202")
		sched, err = calls.Schedules().Create(ctx, tx, schedules.Schedule{Name: "Office", DepartmentID: dept, Code: "7",
			Hours: []schedules.Range{{Day: "wednesday", Start: "00:00", End: "24:00"}}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	calls.Changed()

	clk := clock.NewManual(time.Date(2027, 3, 3, 10, 0, 0, 0, time.UTC))
	ast := fake.New(clk, fake.Options{})
	dests := engine.NewDestinations(30 * time.Second)
	dests.Register(schedules.KindOverride, &schedules.OverrideResolver{DB: db, Store: calls.Schedules(), Changed: calls.Changed})
	journal := engine.NewMemoryJournal()
	ids := 0
	eng, err := engine.New(engine.Config{Asterisk: ast, Directory: calls.Directory(), Routing: calls.Directory(), Journal: journal,
		Clock: clk, Destinations: dests, Logger: slog.New(slog.DiscardHandler),
		Announcements: engine.AnnouncementsFunc(func(c *engine.Call, prompt string) []string { return []string{"sound:" + prompt} }),
		NewID:         func() string { ids++; return fmt.Sprintf("c%d", ids) }})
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
	rec := ast.AddPhone("dev-"+reception, asterisk.Party{Number: "201"}, fake.Behaviour{})
	usr := ast.AddPhone("dev-"+user, asterisk.Party{Number: "202"}, fake.Behaviour{})
	state := func() engine.HoursState {
		t.Helper()
		st, err := calls.Schedules().HoursState(ctx, strconv.FormatInt(sched, 10), clk.Now())
		if err != nil {
			t.Fatal(err)
		}
		return st
	}

	var userExt string
	if err := db.QueryRow(ctx, `SELECT extension_id FROM devices WHERE id = ?`, user).Scan(&userExt); err != nil {
		t.Fatal(err)
	}
	usr.Dial("201")
	settle()
	if !rec.Answer() {
		t.Fatal("the receptionist's phone did not ring")
	}
	settle()
	if err := eng.Transfer(ctx, "c1", userExt, "*52*7"); err != nil {
		t.Fatalf("transfer: %v", err)
	}
	settle()
	if st := state(); st != engine.HoursOpen {
		t.Errorf("office hours %s after the transfer to *52*7, want open", st)
	}
	if x, _ := schedules.Get(ctx, db, sched); x.Override != nil {
		t.Errorf("override %+v after the transfer", x.Override)
	}
	r, _ := journal.Get("c1")
	refused := false
	for _, seg := range r.Segments {
		refused = refused || (seg.Kind == schedules.SegmentOverride && seg.Result == "refused")
	}
	if !refused {
		t.Errorf("the transferred call's segments %+v", r.Segments)
	}
	if !strings.Contains(strings.Join(ast.Actions(), "\n"), "sound:"+engine.PromptNotFromThisCall) {
		t.Errorf("the receptionist did not hear that this is not possible from this call: %v", ast.Actions())
	}

	// The receptionist calls the plain user, who diverts the ringing call
	// to the code: the office stays open too.
	rec.Dial("202")
	settle()
	if err := eng.Divert(ctx, "c2", "*52*7", userExt); err != nil {
		t.Fatalf("divert: %v", err)
	}
	settle()
	if st := state(); st != engine.HoursOpen {
		t.Errorf("office hours %s after the divert to *52*7, want open", st)
	}
	if x, _ := schedules.Get(ctx, db, sched); x.Override != nil {
		t.Errorf("override %+v after the divert", x.Override)
	}
}
