package hotdesk

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

const testSecret = "test-only-server-secret-of-some-length"

// fixture: the shared phone "desk" of extension 290 (Hot desk), alice
// (201) with a web caller, bob (202) without devices.
type fixture struct {
	t                         *testing.T
	db                        *store.DB
	calls                     *calling.Store
	s                         *Store
	ctx                       context.Context
	main                      int64
	home, alice, bob          int64
	desk, desk2, aliceWeb     int64
	deskID, desk2ID, aliceDev string
}

func newFixture(t *testing.T, db *store.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	calls, err := calling.New(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, db: db, calls: calls, s: For(calls), ctx: ctx}
	if err := f.s.UseSecret(testSecret); err != nil {
		t.Fatal(err)
	}
	if f.main, err = access.DefaultDepartment(ctx, db); err != nil {
		t.Fatal(err)
	}
	f.home = f.extension("290", "Hot desk")
	f.alice = f.extension("201", "Alice Example")
	f.bob = f.extension("202", "Bob Example")
	f.desk = f.device(f.home, "Desk by the window", "desk_phone")
	f.desk2 = f.device(f.home, "Desk by the door", "desk_phone")
	f.aliceWeb = f.device(f.alice, "Web caller", "web")
	f.deskID, f.desk2ID, f.aliceDev = idText(f.desk), idText(f.desk2), idText(f.aliceWeb)
	return f
}

func (f *fixture) tx(fn func(tx *store.Tx) error) {
	f.t.Helper()
	if err := f.try(fn); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) try(fn func(tx *store.Tx) error) error {
	err := f.db.InTx(f.ctx, fn)
	f.calls.Changed()
	return err
}

func (f *fixture) extension(number, name string) int64 {
	var id int64
	f.tx(func(tx *store.Tx) error {
		var err error
		id, err = f.calls.CreateExtension(f.ctx, tx, calling.Extension{Number: number, DepartmentID: f.main, Name: name, Enabled: true})
		return err
	})
	return id
}

func (f *fixture) device(ext int64, name, kind string) int64 {
	var id int64
	f.tx(func(tx *store.Tx) error {
		var err error
		id, _, err = f.calls.CreateDevice(f.ctx, tx, calling.Device{ExtensionID: ext, Name: name, Kind: kind, Enabled: true})
		return err
	})
	return id
}

func (f *fixture) share(dev int64, logout string) {
	f.tx(func(tx *store.Tx) error { _, err := f.s.Enable(f.ctx, tx, dev, logout, ""); return err })
}

func (f *fixture) allow(ext int64, pin string) {
	yes := true
	f.tx(func(tx *store.Tx) error { return f.s.SaveUser(f.ctx, tx, ext, &yes, &pin) })
}

func TestOnlyDeskPhonesAreSharedAndALoginNeedsThePermission(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		if err := f.try(func(tx *store.Tx) error { _, err := f.s.Enable(f.ctx, tx, f.aliceWeb, "", ""); return err }); !errors.Is(err, ErrDeviceKindRefused) {
			t.Fatalf("a web caller was shared: %v", err)
		}
		if err := f.try(func(tx *store.Tx) error { _, err := f.s.Enable(f.ctx, tx, f.desk, "25:00", ""); return err }); !errors.Is(err, ErrLogoutTimeInvalid) {
			t.Fatalf("a logout time of 25:00: %v", err)
		}
		f.share(f.desk, "18:00")
		f.share(f.desk2, "")
		err := f.try(func(tx *store.Tx) error { _, err := f.s.Login(f.ctx, tx, f.desk, f.alice); return err })
		if !errors.Is(err, ErrNotAllowed) {
			t.Fatalf("a login without the permission: %v", err)
		}
		f.allow(f.alice, "4711")
		f.tx(func(tx *store.Tx) error { _, err := f.s.Login(f.ctx, tx, f.desk, f.alice); return err })
		var moved int64
		f.tx(func(tx *store.Tx) error {
			var err error
			moved, err = f.s.Login(f.ctx, tx, f.desk2, f.alice)
			return err
		})
		if moved != f.desk {
			t.Fatalf("moved %d, want the first desk", moved)
		}
		list, total, err := ListDevices(f.ctx, db, access.Scope{All: true}, 10, 0)
		if err != nil || total != 2 {
			t.Fatalf("list %v %v", total, err)
		}
		if list[0].ExtensionID != nil || list[1].ExtensionID == nil || *list[1].ExtensionID != idText(f.alice) || list[1].Extension != "201" {
			t.Fatalf("devices %+v / %+v", list[0], list[1])
		}
		if list[0].LogoutTime != "18:00" || list[0].HomeExtension != "290" {
			t.Errorf("first desk %+v", list[0])
		}
		u, _ := GetUser(f.ctx, db, f.alice)
		if !u.Allowed || !u.HasPIN {
			t.Errorf("user %+v", u)
		}
		var ext int64
		f.tx(func(tx *store.Tx) error { var err error; ext, err = f.s.Logout(f.ctx, tx, f.desk2); return err })
		if ext != f.alice {
			t.Errorf("logged out %d", ext)
		}
		bad := "1111"
		if err := f.try(func(tx *store.Tx) error { return f.s.SaveUser(f.ctx, tx, f.bob, nil, &bad) }); !errors.Is(err, ErrPINSimple) {
			t.Errorf("a simple PIN: %v", err)
		}
	})
}

func TestALoggedInPhoneRingsAndCallsForItsPersonInTheEngineAndInAsterisk(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	f.share(f.desk, "")
	f.allow(f.alice, "4711")
	f.tx(func(tx *store.Tx) error { _, err := f.s.Login(f.ctx, tx, f.desk, f.alice); return err })
	dir := f.s.Directory(f.calls.Directory())
	dev, err := dir.DeviceByResource(f.ctx, "dev-"+f.deskID)
	if err != nil || dev.ExtensionID != idText(f.alice) {
		t.Fatalf("the desk is %+v %v", dev, err)
	}
	ids := func(ext int64) []string {
		list, err := dir.Devices(f.ctx, idText(ext))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range list {
			out = append(out, d.ID)
		}
		return out
	}
	if got := ids(f.alice); !slices.Contains(got, f.deskID) || !slices.Contains(got, f.aliceDev) {
		t.Errorf("alice's devices %v", got)
	}
	if got := ids(f.home); slices.Contains(got, f.deskID) {
		t.Errorf("the home extension still has the desk: %v", got)
	}

	var m pbx.Model
	m.Asterisk.System.UDP.Enabled, m.Asterisk.System.WebSocket = true, true
	if err := f.calls.Part().Fill(f.ctx, &m); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Part().Fill(f.ctx, &m); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range m.Asterisk.Devices {
		if d.ID == f.deskID {
			found = true
			if d.Extension != "201" || d.DisplayName != "Alice Example" {
				t.Errorf("the desk's endpoint is %+v", d)
			}
		}
	}
	if !found {
		t.Fatalf("the desk is not in Asterisk's configuration: %+v", m.Asterisk.Devices)
	}
	for _, h := range m.Asterisk.Hints {
		has := slices.Contains(h.DeviceIDs, f.deskID)
		if h.Extension == "201" && !has || h.Extension == "290" && has {
			t.Errorf("hint %s follows %v", h.Extension, h.DeviceIDs)
		}
	}
}

// engineWorld runs the engine on the fake with hot desking's directory and
// code.
type engineWorld struct {
	*fixture
	clk   *clock.Manual
	ast   *fake.Fake
	eng   *engine.Engine
	phone *fake.Phone
	said  []string
}

func newEngineWorld(t *testing.T) *engineWorld {
	f := newFixture(t, storetest.Migrated(t))
	w := &engineWorld{fixture: f, clk: clock.NewManual(time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC))}
	w.ast = fake.New(w.clk, fake.Options{})
	dests := engine.NewDestinations(30 * time.Second)
	f.s.Register(dests, func(c *engine.Call, items ...engine.Say) ([]string, error) {
		for _, it := range items {
			w.said = append(w.said, it.Key)
		}
		return nil, nil
	})
	eng, err := engine.New(engine.Config{Asterisk: w.ast, Directory: f.s.Directory(f.calls.Directory()), Journal: engine.NewMemoryJournal(),
		Clock: w.clk, Destinations: dests, Logger: slog.New(slog.DiscardHandler),
		Announcements: engine.AnnouncementsFunc(func(c *engine.Call, prompt string) []string { return []string{"sound:" + prompt} })})
	if err != nil {
		t.Fatal(err)
	}
	w.eng = eng
	ctx, cancel := context.WithCancel(context.Background())
	go eng.Run(ctx)
	t.Cleanup(func() { cancel(); Wait() })
	f.share(f.desk, "")
	f.allow(f.alice, "8264")
	w.phone = w.ast.AddPhone("dev-"+f.deskID, asterisk.Party{Number: "290"}, fake.Behaviour{})
	return w
}

func (w *engineWorld) settle() {
	w.t.Helper()
	for i := 0; i < 3; i++ {
		if err := w.eng.Sync(context.Background()); err != nil {
			w.t.Fatal(err)
		}
		Wait()
	}
}

func TestAPhoneLogsInWithTheCodeAndThePINAndOutWithTheCodeAlone(t *testing.T) {
	w := newEngineWorld(t)
	bus := events.NewBus()
	sub := bus.SubscribeBuffered(live.BusType, 10)
	w.s.UseBus(bus)
	w.phone.Dial("*77*201")
	w.settle()
	w.phone.SendDTMF("8264#")
	w.settle()
	if got := w.s.LoggedIn(w.ctx, w.deskID); got != idText(w.alice) {
		t.Fatalf("logged in %q, want alice", got)
	}
	d, err := GetDevice(w.ctx, w.db, w.fixture.desk)
	if err != nil || d.ExtensionID == nil || *d.ExtensionID != idText(w.alice) {
		t.Fatalf("the store says %+v %v", d, err)
	}
	if !slices.Contains(w.said, "phone.hotdesk_in") {
		t.Errorf("said %v", w.said)
	}
	// The console's sockets learn of it: device.view in the phone's
	// department, and alice herself.
	select {
	case ev := <-sub.Ch:
		m := ev.Payload.(*live.Message)
		if m.Type != live.TypeHotDesk || m.HotDesk == nil || m.HotDesk.DeviceID != w.deskID || m.HotDesk.ExtensionID != idText(w.alice) ||
			m.HotDesk.By != "phone" || m.Audience.Permission != "device.view" || !slices.Equal(m.Audience.Extensions, []string{idText(w.alice)}) {
			t.Errorf("live message %+v %+v", m, m.HotDesk)
		}
	default:
		t.Error("no live message after the login")
	}
	// A call to alice rings the shared phone now, with alice's number as
	// what bob called.
	bobDev := w.device(w.bob, "Bob's phone", "desk_phone")
	bob := w.ast.AddPhone("dev-"+idText(bobDev), asterisk.Party{Number: "202"}, fake.Behaviour{})
	w.calls.Changed()
	bob.Dial("201")
	w.settle()
	if !w.phone.Ringing() {
		t.Fatal("the shared phone does not ring for alice")
	}
	bob.HangUp()
	w.settle()
	w.phone.Dial("*77*")
	w.settle()
	if got := w.s.LoggedIn(w.ctx, w.deskID); got != "" {
		t.Fatalf("still logged in: %q", got)
	}
	var actions []string
	rows, err := w.db.Query(w.ctx, `SELECT action, details FROM audit_log ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var a, d string
		_ = rows.Scan(&a, &d)
		actions = append(actions, a)
		if strings.Contains(d, "8264") {
			t.Errorf("the PIN is in the audit log: %s %s", a, d)
		}
	}
	rows.Close()
	if !slices.Contains(actions, "hotdesk.logged_in") || !slices.Contains(actions, "hotdesk.logged_out") {
		t.Errorf("audit %v", actions)
	}
}

func TestWrongPINsLockTheExtensionOut(t *testing.T) {
	w := newEngineWorld(t)
	for call := 0; call < 2; call++ {
		w.phone.Dial("*77*201")
		w.settle()
		for i := 0; i < 3 && w.phone.Calls() > 0; i++ {
			w.phone.SendDTMF("0000#")
			w.settle()
		}
	}
	u, _ := GetUser(w.ctx, w.db, w.alice)
	if u.LockedUntil == nil {
		t.Fatal("five wrong PINs did not lock alice out")
	}
	w.phone.Dial("*77*201")
	w.settle()
	w.phone.SendDTMF("8264#")
	w.settle()
	if got := w.s.LoggedIn(w.ctx, w.deskID); got != "" {
		t.Fatal("a locked out extension logged in with the right PIN")
	}
	// A new PIN ends the lockout.
	w.allow(w.alice, "5931")
	w.phone.Dial("*77*201")
	w.settle()
	w.phone.SendDTMF("5931#")
	w.settle()
	if got := w.s.LoggedIn(w.ctx, w.deskID); got != idText(w.alice) {
		t.Fatal("the new PIN did not let alice in")
	}
}

// Once a lockout is over there are as many tries as before the first one.
func TestAfterALockoutTheTriesStartAgain(t *testing.T) {
	w := newEngineWorld(t)
	for {
		w.phone.Dial("*77*201")
		w.settle()
		if w.phone.Calls() == 0 {
			break
		}
		for w.phone.Calls() > 0 {
			w.phone.SendDTMF("0000#")
			w.settle()
		}
	}
	later := time.Now().Add(LockoutTime + time.Minute)
	w.s.now = func() time.Time { return later }
	w.phone.Dial("*77*201")
	w.settle()
	for _, pin := range []string{"0000#", "8264#"} {
		w.phone.SendDTMF(pin)
		w.settle()
	}
	if got := w.s.LoggedIn(w.ctx, w.deskID); got != idText(w.alice) {
		t.Fatal("one wrong PIN after the lockout locked alice out again")
	}
}

func TestAnExtensionWithoutThePermissionCannotLogIn(t *testing.T) {
	w := newEngineWorld(t)
	no := false
	w.tx(func(tx *store.Tx) error { return w.s.SaveUser(w.ctx, tx, w.alice, &no, nil) })
	w.phone.Dial("*77*201")
	w.settle()
	if w.phone.Calls() != 0 || !slices.Contains(w.said, "phone.hotdesk_refused") {
		t.Fatalf("the phone was not refused: said %v", w.said)
	}
}

func TestTheLogoutTimeLogsThePhoneOutOnceADay(t *testing.T) {
	loc := time.UTC
	login := time.Date(2026, 12, 7, 9, 0, 0, 0, loc)
	cases := []struct {
		now  time.Time
		want bool
	}{
		{time.Date(2026, 12, 7, 17, 59, 0, 0, loc), false},
		{time.Date(2026, 12, 7, 18, 0, 0, 0, loc), true},
		{time.Date(2026, 12, 8, 8, 0, 0, 0, loc), true},
	}
	for _, c := range cases {
		if got := due("18:00", login, c.now, loc); got != c.want {
			t.Errorf("at %v: %v, want %v", c.now, got, c.want)
		}
	}
	if due("18:00", time.Date(2026, 12, 7, 19, 0, 0, 0, loc), time.Date(2026, 12, 7, 20, 0, 0, 0, loc), loc) {
		t.Error("a login after today's logout time was logged out the same evening")
	}

	f := newFixture(t, storetest.Migrated(t))
	f.share(f.desk, "18:00")
	f.allow(f.alice, "4711")
	f.tx(func(tx *store.Tx) error { _, err := f.s.Login(f.ctx, tx, f.desk, f.alice); return err })
	n, err := f.s.AutoLogout(f.ctx, time.Now().Add(48*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("logged out %d %v", n, err)
	}
	if d, _ := GetDevice(f.ctx, f.db, f.desk); d.ExtensionID != nil {
		t.Error("the phone is still logged in")
	}
}

// A phone whose logout fails keeps no other phone logged in, and the phone
// system hears of those that were logged out.
func TestTheAutomaticLogoutGoesOnAfterAPhoneItFailsFor(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.share(f.desk, "18:00")
		f.share(f.desk2, "18:00")
		f.allow(f.alice, "4711")
		f.allow(f.bob, "4712")
		f.tx(func(tx *store.Tx) error { _, err := f.s.Login(f.ctx, tx, f.desk, f.alice); return err })
		f.tx(func(tx *store.Tx) error { _, err := f.s.Login(f.ctx, tx, f.desk2, f.bob); return err })
		changes := 0
		f.calls.OnChange(func() { changes++ })
		exec := func(q string) {
			t.Helper()
			if _, err := db.Exec(f.ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		if db.Dialect() == store.Postgres {
			exec(`CREATE FUNCTION refuse_change() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'write refused'; END; $$`)
		}
		refused, other := f.deskID, f.desk2ID
		for range 2 {
			exec(`CREATE TRIGGER refuse_change BEFORE UPDATE ON hotdesk_devices FOR EACH ROW WHEN (OLD.device_id = ` + refused + `) ` +
				db.Pick(`BEGIN SELECT RAISE(ABORT, 'write refused'); END`, `EXECUTE FUNCTION refuse_change()`))
			changes = 0
			n, err := f.s.AutoLogout(f.ctx, time.Now().Add(48*time.Hour))
			if err == nil || !strings.Contains(err.Error(), "shared phone "+refused) || n != 1 || changes != 1 {
				t.Errorf("logged out %d with %d changes told, %v", n, changes, err)
			}
			if got := f.s.LoggedIn(f.ctx, other); got != "" {
				t.Errorf("phone %s is still logged in as %s", other, got)
			}
			exec(`DROP TRIGGER refuse_change` + db.Pick("", " ON hotdesk_devices"))
			// The same with the other phone, whichever comes first
			f.tx(func(tx *store.Tx) error { _, err := f.s.Login(f.ctx, tx, mustID(other), f.bob); return err })
			refused, other = other, refused
			f.tx(func(tx *store.Tx) error { _, err := f.s.Login(f.ctx, tx, mustID(other), f.alice); return err })
		}
	})
}

// The dial code is a row of the feature code table: a code that would hide
// another there is refused, "" switches it off, and the engine's directory
// follows the table.
func TestTheDialCodeFollowsTheFeatureCodeTable(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	if code, err := GetCode(f.ctx, f.db); err != nil || code != DefaultCode {
		t.Fatalf("default %q %v", code, err)
	}
	for code, want := range map[string]error{"77": ErrCodeInvalid, "*3": forwarding.ErrFeatureCodeInvalid, "*20*": forwarding.ErrFeatureCodeTaken} {
		if err := f.try(func(tx *store.Tx) error { return f.s.SaveCode(f.ctx, tx, code) }); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", code, err, want)
		}
	}
	f.tx(func(tx *store.Tx) error { return f.s.SaveCode(f.ctx, tx, "*66*") })
	f.calls.Changed()
	dir := f.s.Directory(engine.NewMemoryDirectory())
	if d, err := dir.ResolveNumber(f.ctx, "*66*201"); err != nil || d.Kind != KindCode {
		t.Errorf("*66*201 resolves to %+v %v", d, err)
	}
	if _, err := dir.ResolveNumber(f.ctx, "*77*201"); err == nil {
		t.Error("the old code still logs in")
	}
	f.tx(func(tx *store.Tx) error { return f.s.SaveCode(f.ctx, tx, "") })
	if code, _ := GetCode(f.ctx, f.db); code != "" {
		t.Errorf("off: %q", code)
	}
	if code, on, _, _ := forwarding.FeatureCodeOf(f.ctx, f.db, Feature); code != "*66*" || on {
		t.Errorf("the table keeps %q on=%v", code, on)
	}
}

// The log-in code acts only on a phone's own call (P147a): Bob calls
// Alice and transfers her, on her phone, to the code. The transfer is
// taken, Alice hears that this is not possible from this call, and no
// phone logs anybody in.
func TestALogInCodeReachedByATransferLogsNobodyIn(t *testing.T) {
	w := newEngineWorld(t)
	aliceDev := w.device(w.alice, "Alice's phone", "desk_phone")
	bobDev := w.device(w.bob, "Bob's phone", "desk_phone")
	alice := w.ast.AddPhone("dev-"+idText(aliceDev), asterisk.Party{Number: "201"}, fake.Behaviour{})
	bob := w.ast.AddPhone("dev-"+idText(bobDev), asterisk.Party{Number: "202"}, fake.Behaviour{})
	w.calls.Changed()
	alice.Dial("202")
	w.settle()
	if !bob.Answer() {
		t.Fatal("Bob's phone did not ring")
	}
	w.settle()
	calls, err := w.eng.Calls(w.ctx)
	if err != nil || len(calls) != 1 {
		t.Fatalf("calls %v %v", calls, err)
	}
	if err := w.eng.Transfer(w.ctx, calls[0].ID, idText(w.bob), "*77*201"); err != nil {
		t.Fatalf("transfer: %v", err)
	}
	w.settle()
	if !strings.Contains(strings.Join(w.ast.Actions(), "\n"), "sound:"+engine.PromptNotFromThisCall) {
		t.Errorf("Alice did not hear that this is not possible from this call: %v", w.ast.Actions())
	}
	for _, dev := range []string{w.deskID, idText(aliceDev), idText(bobDev)} {
		if got := w.s.LoggedIn(w.ctx, dev); got != "" {
			t.Errorf("device %s: %q logged in", dev, got)
		}
	}
}

// A divert of a ringing call to the log-in code, to its number or straight
// to its destination, is handed on before the code resolves (P147a): the
// divert is taken, Alice hears that this is not possible from this call,
// and no phone logs anybody in.
func TestALogInCodeReachedByADivertLogsNobodyIn(t *testing.T) {
	for _, way := range []string{"number", "destination"} {
		t.Run(way, func(t *testing.T) {
			w := newEngineWorld(t)
			aliceDev := w.device(w.alice, "Alice's phone", "desk_phone")
			bobDev := w.device(w.bob, "Bob's phone", "desk_phone")
			alice := w.ast.AddPhone("dev-"+idText(aliceDev), asterisk.Party{Number: "201"}, fake.Behaviour{})
			w.ast.AddPhone("dev-"+idText(bobDev), asterisk.Party{Number: "202"}, fake.Behaviour{})
			w.calls.Changed()
			alice.Dial("202")
			w.settle()
			calls, err := w.eng.Calls(w.ctx)
			if err != nil || len(calls) != 1 {
				t.Fatalf("calls %v %v", calls, err)
			}
			if way == "number" {
				err = w.eng.Divert(w.ctx, calls[0].ID, "*77*201", idText(w.bob))
			} else {
				err = w.eng.DivertTo(w.ctx, calls[0].ID, engine.Destination{Kind: KindCode, ID: "201"}, idText(w.bob))
			}
			if err != nil {
				t.Fatalf("divert: %v", err)
			}
			w.settle()
			if !strings.Contains(strings.Join(w.ast.Actions(), "\n"), "sound:"+engine.PromptNotFromThisCall) {
				t.Errorf("Alice did not hear that this is not possible from this call: %v", w.ast.Actions())
			}
			for _, dev := range []string{w.deskID, idText(aliceDev), idText(bobDev)} {
				if got := w.s.LoggedIn(w.ctx, dev); got != "" {
					t.Errorf("device %s: %q logged in", dev, got)
				}
			}
		})
	}
}

// A disabled account is logged in at no shared phone and its PIN logs it in
// nowhere. A shared phone that is its own takes others' logins.
func TestADisabledAccountIsLoggedInAtNoSharedPhone(t *testing.T) {
	w := newEngineWorld(t)
	stamp := store.TimeValue(time.Now())
	person, err := w.db.Insert(w.ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('alice', ?, ?)`, stamp, stamp)
	if err != nil {
		t.Fatal(err)
	}
	set := func(query string, args ...any) {
		t.Helper()
		w.tx(func(tx *store.Tx) error { _, err := tx.Exec(w.ctx, query, args...); return err })
	}
	set(`UPDATE extensions SET account_id = ? WHERE id = ?`, person, w.alice)
	login := func(phone *fake.Phone, dev, number, pin string) string {
		t.Helper()
		phone.Dial("*77*" + number)
		w.settle()
		phone.SendDTMF(pin + "#")
		w.settle()
		return w.s.LoggedIn(w.ctx, dev)
	}
	if got := login(w.phone, w.deskID, "201", "8264"); got != idText(w.alice) {
		t.Fatalf("logged in %q, want alice", got)
	}
	set(`UPDATE accounts SET status = 'disabled' WHERE id = ?`, person)
	if got := w.s.LoggedIn(w.ctx, w.deskID); got != "" {
		t.Errorf("%q is still logged in", got)
	}
	if got := login(w.phone, w.deskID, "201", "8264"); got != "" {
		t.Errorf("the PIN of a disabled account logged %q in", got)
	}

	own := w.device(w.alice, "Alice's desk", "desk_phone")
	w.share(own, "")
	w.allow(w.bob, "7315")
	phone := w.ast.AddPhone("dev-"+idText(own), asterisk.Party{Number: "201"}, fake.Behaviour{})
	if dev, err := w.s.Directory(w.calls.Directory()).DeviceByResource(w.ctx, "dev-"+idText(own)); err != nil || dev.Only != KindCode {
		t.Errorf("her own shared phone may call %q %v", dev.Only, err)
	}
	if got := login(phone, idText(own), "202", "7315"); got != idText(w.bob) {
		t.Errorf("Bob is not logged in at her shared phone: %q", got)
	}
}

// After an update from 1.4.0 an account that was already disabled may still be
// named in hotdesk_devices: GetDevice and ListDevices must show nobody logged
// in, and Login must refuse a disabled account.
func TestADisabledAccountIsHiddenFromSharedPhoneQueriesAndCannotLogIn(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.share(f.desk, "")
		f.allow(f.alice, "8264")
		stamp := store.TimeValue(time.Now())
		person, err := db.Insert(f.ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('alice', ?, ?)`, stamp, stamp)
		if err != nil {
			t.Fatal(err)
		}
		f.tx(func(tx *store.Tx) error {
			if _, err := tx.Exec(f.ctx, `UPDATE extensions SET account_id = ? WHERE id = ?`, person, f.alice); err != nil {
				return err
			}
			_, err := f.s.Login(f.ctx, tx, f.desk, f.alice)
			return err
		})
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE accounts SET status = 'disabled' WHERE id = ?`, person)
			return err
		})
		got, err := GetDevice(f.ctx, db, f.desk)
		if err != nil {
			t.Fatal(err)
		}
		if got.ExtensionID != nil || got.Extension != "" || got.ExtensionName != "" || got.LoggedInAt != nil {
			t.Errorf("GetDevice still shows disabled account logged in: %+v", got)
		}
		list, _, err := ListDevices(f.ctx, db, access.Scope{All: true}, 10, 0)
		if err != nil || len(list) != 1 {
			t.Fatalf("ListDevices: %+v %v", list, err)
		}
		if list[0].ExtensionID != nil || list[0].Extension != "" || list[0].ExtensionName != "" || list[0].LoggedInAt != nil {
			t.Errorf("ListDevices still shows disabled account logged in: %+v", list[0])
		}
		if err := f.try(func(tx *store.Tx) error { _, err := f.s.Login(f.ctx, tx, f.desk, f.alice); return err }); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("Login for a disabled account: %v, want ErrNotAllowed", err)
		}
	})
}
