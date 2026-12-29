package presence

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

const testSecret = "test-only-server-secret-of-some-length"

// office is Fernhill IT (main) with Support and Sales. Ben (200) and Ada
// (201) are in main, Ben with an account; Mira (300) in Support with an
// account; 400 in Sales without one. Every extension but 201 has a desk
// phone.
type office struct {
	t                    *testing.T
	ctx                  context.Context
	db                   *store.DB
	calls                *calling.Store
	main, support, sales int64
	ben, ada, mira, x400 int64
	benAcct, miraAcct    int64
	dev                  map[int64]int64 // extension -> device
}

func newOffice(t *testing.T, db *store.DB) *office {
	t.Helper()
	o := &office{t: t, ctx: context.Background(), db: db, dev: map[int64]int64{}}
	var err error
	if o.calls, err = calling.New(db, testSecret); err != nil {
		t.Fatal(err)
	}
	if o.main, err = access.DefaultDepartment(o.ctx, db); err != nil {
		t.Fatal(err)
	}
	o.tx(func(tx *store.Tx) error {
		if o.support, err = access.CreateDepartment(o.ctx, tx, access.Department{Name: "Support", NumberRangeStart: "300", NumberRangeEnd: "399"}); err != nil {
			return err
		}
		o.sales, err = access.CreateDepartment(o.ctx, tx, access.Department{Name: "Sales", NumberRangeStart: "400", NumberRangeEnd: "499"})
		return err
	})
	o.benAcct = o.account("ben", o.main, "user")
	o.miraAcct = o.account("mira", o.support, "user")
	o.ben = o.extension("200", o.main, &o.benAcct, true)
	o.ada = o.extension("201", o.main, nil, false)
	o.mira = o.extension("300", o.support, &o.miraAcct, true)
	o.x400 = o.extension("400", o.sales, nil, true)
	return o
}

func (o *office) tx(fn func(tx *store.Tx) error) {
	o.t.Helper()
	if err := o.db.InTx(o.ctx, fn); err != nil {
		o.t.Fatal(err)
	}
}

func (o *office) account(name string, dept int64, role string) int64 {
	o.t.Helper()
	var id int64
	o.tx(func(tx *store.Tx) error {
		now := store.TimeValue(time.Now())
		var err error
		if id, err = tx.Insert(o.ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES (?, ?, ?)`, name, now, now); err != nil {
			return err
		}
		_, err = tx.Exec(o.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, ?, ?)`, id, dept, role, now)
		return err
	})
	return id
}

func (o *office) extension(number string, dept int64, account *int64, device bool) int64 {
	o.t.Helper()
	var id int64
	o.tx(func(tx *store.Tx) error {
		var err error
		if id, err = o.calls.CreateExtension(o.ctx, tx, calling.Extension{Number: number, DepartmentID: dept, AccountID: account, Name: "Ext " + number, Enabled: true}); err != nil {
			return err
		}
		if device {
			d, _, err := o.calls.CreateDevice(o.ctx, tx, calling.Device{ExtensionID: id, Name: "Desk " + number, Kind: calling.DeviceDeskPhone, Transport: "udp", Enabled: true})
			o.dev[id] = d
			return err
		}
		return nil
	})
	return id
}

func (o *office) world() *World {
	o.t.Helper()
	w, err := Load(o.ctx, o.db)
	if err != nil {
		o.t.Fatal(err)
	}
	return w
}

func (o *office) setRules(r Rules) error {
	return o.db.InTx(o.ctx, func(tx *store.Tx) error { return SetRules(o.ctx, tx, r, time.Now()) })
}

func (o *office) publish(dept int64) {
	o.tx(func(tx *store.Tx) error {
		_, err := tx.Exec(o.ctx, `UPDATE departments SET published = 1 WHERE id = ?`, dept)
		return err
	})
}

func ids(s Seen) []int64 { return s.IDs }

func TestAnExtensionSeesItsDepartmentThePublishedAndTheSharedOnes(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		if got := ids(o.world().SeenFrom(o.ben)); !slices.Equal(got, []int64{o.main}) {
			t.Fatalf("ben sees %v, want only main %d", got, o.main)
		}
		if got := ids(o.world().SeenFrom(o.x400)); !slices.Equal(got, []int64{o.sales}) {
			t.Fatalf("400 sees %v, want only sales", got)
		}
		o.publish(o.sales)
		if err := o.setRules(Rules{DepartmentID: o.support, Pickup: PickupDepartment, SharedWith: IDs{o.main}}); err != nil {
			t.Fatal(err)
		}
		w := o.world()
		if got := ids(w.SeenFrom(o.ben)); !slices.Equal(got, []int64{o.main, o.support, o.sales}) {
			t.Errorf("ben sees %v after the share and the publish", got)
		}
		if got := ids(w.SeenFrom(o.ada)); !slices.Equal(got, []int64{o.main, o.support, o.sales}) {
			t.Errorf("ada (no account) sees %v", got)
		}
		if got := ids(w.SeenFrom(o.mira)); !slices.Equal(got, []int64{o.support, o.sales}) {
			t.Errorf("mira sees %v; the share goes one way", got)
		}
	})
}

// Nobody, a session that must enrol a second factor first and a scoped
// token without presence.view see no extension, also of a published
// department; a token with presence.view sees what its person sees.
func TestOnlyWhoeverMaySeePresenceSeesAPublishedDepartment(t *testing.T) {
	db := storetest.Migrated(t)
	o := newOffice(t, db)
	o.publish(o.sales)
	w := o.world()
	grants := func(change func(g *access.Grants)) *access.Grants {
		g, err := access.Load(o.ctx, db, o.benAcct)
		if err != nil {
			t.Fatal(err)
		}
		change(g)
		return g
	}
	for name, g := range map[string]*access.Grants{
		"nobody":              nil,
		"a restricted one":    grants(func(g *access.Grants) { g.Restricted = true }),
		"a token for calls":   grants(func(g *access.Grants) { g.Restrict([]string{"call.view"}, false) }),
		"a token for nothing": grants(func(g *access.Grants) { g.Restrict([]string{}, true) }),
	} {
		if got := w.SeenBy(g); got.All || len(got.IDs) != 0 || w.Sight().Sees(g, o.sales) {
			t.Errorf("%s sees %+v", name, got)
		}
	}
	for name, g := range map[string]*access.Grants{
		"ben":                  grants(func(*access.Grants) {}),
		"a token for presence": grants(func(g *access.Grants) { g.Restrict([]string{"presence.view"}, true) }),
	} {
		if got := ids(w.SeenBy(g)); !slices.Equal(got, []int64{o.main, o.sales}) || !w.Sight().Sees(g, o.sales) {
			t.Errorf("%s sees %v", name, got)
		}
	}
	// A token that manages phones knows whom a key may point at
	phones := grants(func(g *access.Grants) { g.Restrict([]string{"device.view"}, false) })
	if got := ids(w.DirectoryOf(phones)); !slices.Equal(got, []int64{o.main, o.sales}) || len(w.SeenBy(phones).IDs) != 0 {
		t.Errorf("a token for phones knows %v and sees %v", got, w.SeenBy(phones))
	}
}

func TestMultiCompanyModeKeepsEveryCompanyToItself(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		if err := o.setRules(Rules{DepartmentID: o.support, Pickup: PickupDepartment, SharedWith: IDs{o.main}}); err != nil {
			t.Fatal(err)
		}
		o.publish(o.sales)
		o.tx(func(tx *store.Tx) error { return access.SetMultiCompany(o.ctx, tx, true) })
		w := o.world()
		if got := ids(w.SeenFrom(o.ben)); !slices.Equal(got, []int64{o.main}) {
			t.Errorf("in multi-company mode ben sees %v, want only main", got)
		}
		if w.MayPickUp(o.mira, o.ben) {
			t.Error("a phone of another company may pick up")
		}
		err := o.setRules(Rules{DepartmentID: o.sales, Pickup: PickupDepartment, SharedWith: IDs{o.main}})
		if !errors.Is(err, ErrShareCompanies) {
			t.Errorf("a share in multi-company mode: %v", err)
		}
	})
}

func TestPickupFollowsTheDepartmentsRuleAndCallControl(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		w := o.world()
		if !w.MayPickUp(o.ada, o.ben) || w.MayPickUp(o.mira, o.ben) {
			t.Fatal("by default a colleague of the department may pick up, nobody else")
		}
		if err := o.setRules(Rules{DepartmentID: o.main, Pickup: PickupPermission}); err != nil {
			t.Fatal(err)
		}
		if o.world().MayPickUp(o.ada, o.ben) {
			t.Error("with the rule permission a colleague without call.control picked up")
		}
		// A call ringing at one's own extension is always one's own to
		// take: the web caller picks it up after a push opened it.
		if !o.world().MayPickUp(o.ben, o.ben) {
			t.Error("Ben may not pick up a call ringing at his own extension")
		}
		// Mira becomes manager in main, which brings call.control there.
		o.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(o.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'manager', ?)`,
				o.miraAcct, o.main, store.TimeValue(time.Now()))
			return err
		})
		if !o.world().MayPickUp(o.mira, o.ben) {
			t.Error("a manager of main may not pick up there")
		}
		if err := o.setRules(Rules{DepartmentID: o.main, Pickup: "everyone"}); !errors.Is(err, ErrPickupInvalid) {
			t.Errorf("an unknown rule: %v", err)
		}
	})
}

func (o *office) model() pbx.Model {
	o.t.Helper()
	return o.modelWith(nil)
}

// modelWith is model with who is logged in at a shared phone.
func (o *office) modelWith(loggedIn func(context.Context, string) string) pbx.Model {
	o.t.Helper()
	cfg := astconf.Defaults()
	cfg.System.ARIPassword = "test-only-ari-password"
	cfg.Modules = pbx.Modules()
	m := pbx.Model{Asterisk: cfg}
	if err := o.calls.Part().Fill(o.ctx, &m); err != nil {
		o.t.Fatal(err)
	}
	s := New(Options{DB: o.db, Mailboxes: mailboxes{o.ben: true}, LoggedIn: loggedIn})
	if err := s.Part().Fill(o.ctx, &m); err != nil {
		o.t.Fatal(err)
	}
	return m
}

type mailboxes map[int64]bool

func (m mailboxes) Mailboxes(context.Context) (map[int64]bool, error) { return m, nil }

func TestThePartGivesEveryDeviceTheScopeOfItsPerson(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		m := o.model()
		files, err := astconf.Render(m.Asterisk)
		if err != nil {
			t.Fatalf("render: %v", err)
		}
		dialplan := string(files[astconf.FileExtensions])
		devices := string(files[astconf.FilePJSIPDevices])
		main, support := strconv.FormatInt(o.main, 10), strconv.FormatInt(o.support, 10)
		for _, want := range []string{
			"[neopbx-hints-d" + main + "]\nexten => 200,hint,PJSIP/dev-" + strconv.FormatInt(o.dev[o.ben], 10) + "&Stasis:ext-200,CustomPresence:200\nexten => 201,hint,Stasis:ext-201,CustomPresence:201\n",
			"[neopbx-hints-d" + support + "]\nexten => 300,hint,",
		} {
			if !strings.Contains(dialplan, want) {
				t.Errorf("extensions.conf lacks %q:\n%s", want, dialplan)
			}
		}
		scope := func(dev int64) astconf.SubscribeScope {
			for _, d := range m.Asterisk.Devices {
				if d.ID == strconv.FormatInt(dev, 10) {
					for _, s := range m.Asterisk.SubscribeScopes {
						if s.ID == d.SubscribeScope {
							return s
						}
					}
				}
			}
			t.Fatalf("device %d has no scope", dev)
			return astconf.SubscribeScope{}
		}
		if s := scope(o.dev[o.ben]); !slices.Equal(s.Departments, []string{main}) {
			t.Errorf("ben's phone subscribes in %v", s.Departments)
		}
		if s := scope(o.dev[o.mira]); !slices.Equal(s.Departments, []string{support}) {
			t.Errorf("mira's phone subscribes in %v", s.Departments)
		}
		if !strings.Contains(devices, "mailboxes = 200@neopbx") || strings.Contains(devices, "mailboxes = 300@neopbx") {
			t.Errorf("the message lamps are wrong:\n%s", devices)
		}
	})
}

// A shared phone subscribes and lamps as whoever is logged in at it, also
// when that person has no device of their own; the scope of the phone's
// own extension does not stay with it (#454).
func TestASharedPhoneSubscribesAsItsPerson(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		shared := strconv.FormatInt(o.dev[o.mira], 10)
		phone := func(person int64) (departments []string, mailbox string) {
			m := o.modelWith(func(_ context.Context, dev string) string {
				if person != 0 && dev == shared {
					return strconv.FormatInt(person, 10)
				}
				return ""
			})
			for _, d := range m.Asterisk.Devices {
				for _, s := range m.Asterisk.SubscribeScopes {
					if d.ID == shared && s.ID == d.SubscribeScope {
						return s.Departments, d.Mailbox
					}
				}
			}
			t.Fatal("the shared phone has no scope")
			return nil, ""
		}
		main, support, sales := strconv.FormatInt(o.main, 10), strconv.FormatInt(o.support, 10), strconv.FormatInt(o.sales, 10)
		for _, tc := range []struct {
			person  int64
			scope   string
			mailbox string
		}{{0, support, ""}, {o.ben, main, Mailbox("200")}, {o.ada, main, ""}, {o.x400, sales, ""}} {
			if deps, box := phone(tc.person); !slices.Equal(deps, []string{tc.scope}) || box != tc.mailbox {
				t.Errorf("with %d logged in the phone sees %v and lamps %q, want %s and %q", tc.person, deps, box, tc.scope, tc.mailbox)
			}
		}
	})
}

// link stands in for the link to Asterisk.
type link struct {
	port    *fake.Fake
	online  map[string]bool
	changed int
	unknown bool
}

func (l *link) Port() asterisk.Port            { return l.port }
func (l *link) OnlineDevices() map[string]bool { return l.online }
func (l *link) Changed()                       { l.changed++ }
func (l *link) DevicesKnown() bool             { return !l.unknown }

type statuses map[int64]Status

func (s statuses) Statuses(context.Context) (map[int64]Status, error) { return s, nil }

func TestTheServicePushesDoNotDisturbAndAwayToAsterisk(t *testing.T) {
	db := storetest.Migrated(t)
	o := newOffice(t, db)
	bus := events.NewBus()
	sub := bus.Subscribe(live.BusType)
	defer bus.Unsubscribe(sub)
	st := statuses{o.ben: {State: StatusDND}, o.mira: {State: "lunch", Message: "Back at one"}}
	s := New(Options{DB: db, Bus: bus, Statuses: st})
	l := &link{port: fake.New(clock.NewManual(time.Now()), fake.Options{}), online: map[string]bool{"dev-" + strconv.FormatInt(o.dev[o.ben], 10): true}}
	s.Attach(l)
	s.step(o.ctx)
	if got := l.port.DeviceState("ext-200"); got != asterisk.DeviceBusy {
		t.Errorf("200 in do not disturb has the state %q, want BUSY", got)
	}
	if got := l.port.DeviceState("ext-300"); got != asterisk.DeviceUnavailable {
		t.Errorf("300 has the state %q, want UNAVAILABLE", got)
	}
	if p, _ := l.port.Presence("200"); p.State != asterisk.PresenceDND {
		t.Errorf("200 presence %+v", p)
	}
	if p, _ := l.port.Presence("300"); p.State != asterisk.PresenceAway || p.Subtype != "lunch" || p.Message != "Back at one" {
		t.Errorf("300 presence %+v", p)
	}
	if p, _ := l.port.Presence("201"); p.State != asterisk.PresenceAvailable {
		t.Errorf("201 presence %+v", p)
	}

	// Another status with the same message and the same state in Asterisk
	st[o.mira] = Status{State: "meeting", Message: "Back at one"}
	s.StatusChanged()
	s.step(o.ctx)
	if p, _ := l.port.Presence("300"); p.Subtype != "meeting" {
		t.Errorf("300 presence after the change %+v", p)
	}
	_ = presenceEvents(t, sub)

	// Ben's DND ends: the state follows, and the bus says so.
	delete(st, o.ben)
	s.StatusChanged()
	s.step(o.ctx)
	if got := l.port.DeviceState("ext-200"); got != asterisk.DeviceUnavailable {
		t.Errorf("after do not disturb 200 has the state %q", got)
	}
	if ev := presenceEvents(t, sub); len(ev) != 1 || ev[0].Extension != "200" || ev[0].Status != StatusAvailable || ev[0].State != live.PresenceIdle {
		t.Errorf("events %+v", ev)
	}
}

// Right after a connect the link does not know yet who is registered: nobody
// goes offline for that moment (#3064).
func TestNobodyGoesOfflineWhileTheRegistrationsAreRead(t *testing.T) {
	db := storetest.Migrated(t)
	o := newOffice(t, db)
	bus := events.NewBus()
	sub := bus.Subscribe(live.BusType)
	defer bus.Unsubscribe(sub)
	s := New(Options{DB: db, Bus: bus})
	online := map[string]bool{"dev-" + strconv.FormatInt(o.dev[o.ben], 10): true}
	l := &link{port: fake.New(clock.NewManual(time.Now()), fake.Options{}), online: online}
	s.Attach(l)
	s.step(o.ctx)

	l.online, l.unknown = nil, true
	s.Observe(asterisk.ConnectionRestored{})
	s.step(o.ctx)
	l.online, l.unknown = online, false
	s.Observe(asterisk.ContactsListed{})
	s.step(o.ctx)
	if ev := presenceEvents(t, sub); len(ev) != 0 {
		t.Errorf("events %+v", ev)
	}
}

func TestEntriesFollowTheCallsAndTheRegistrations(t *testing.T) {
	db := storetest.Migrated(t)
	o := newOffice(t, db)
	w := o.world()
	dev := func(x int64) string { return strconv.FormatInt(o.dev[x], 10) }
	ext := func(x int64) string { return strconv.FormatInt(x, 10) }
	online := map[int64]int{o.ben: 1, o.mira: 1, o.x400: 1}
	calls := []engine.CallSnapshot{
		// 400 calls Ben, Ben's phone rings.
		{ID: "c1", State: engine.CallRinging, From: engine.Party{ExtensionID: ext(o.x400)}, Ringing: []string{dev(o.ben)}, RingingForIDs: []string{ext(o.ben)}},
		// Mira talks to someone outside and holds the call.
		{ID: "c2", State: engine.CallTalking, From: engine.Party{ExtensionID: ext(o.mira)}, AnsweredBy: &engine.Party{TrunkID: "1"},
			Parties: []engine.Party{{ExtensionID: ext(o.mira)}, {TrunkID: "1"}}, Held: true, HeldBy: &engine.Party{ExtensionID: ext(o.mira), DeviceID: dev(o.mira)}},
	}
	got := map[string]Entry{}
	for _, e := range entries(w, nil, calls, online, nil) {
		got[e.Number] = e
	}
	check := func(number, line string, ringing bool) {
		t.Helper()
		if e := got[number]; e.Line != line || e.Ringing != ringing {
			t.Errorf("%s: line %q ringing %v, want %q %v", number, e.Line, e.Ringing, line, ringing)
		}
	}
	check("200", LineRinging, true)
	check("400", LineCalling, false)
	check("300", LineOnHold, false)
	check("201", LineOffline, false)
	calls[0].State, calls[0].Ringing, calls[0].RingingForIDs, calls[0].AnsweredBy = engine.CallTalking, nil, nil, &engine.Party{ExtensionID: ext(o.ben)}
	calls[0].Parties = []engine.Party{calls[0].From, *calls[0].AnsweredBy}
	calls[1].Held, calls[1].HeldBy = false, nil
	got = map[string]Entry{}
	for _, e := range entries(w, nil, calls, online, nil) {
		got[e.Number] = e
	}
	check("200", LineInCall, false)
	check("400", LineInCall, false)
	check("300", LineInCall, false)

	// Ben hands the call on to 201, whose phone rings: Ben is off it, 400
	// stays on the line (decision P144).
	calls[0].State, calls[0].Parties, calls[0].OnCallIDs, calls[0].RingingForIDs = engine.CallRinging, nil, []string{ext(o.x400)}, []string{ext(o.ada)}
	got = map[string]Entry{}
	for _, e := range entries(w, nil, calls, online, nil) {
		got[e.Number] = e
	}
	check("200", LineIdle, false)
	check("201", LineRinging, true)
	check("400", LineCalling, false)
	if got["201"].Calls != 1 || got["200"].Calls != 0 || got["400"].Calls != 1 {
		t.Errorf("calls: 201 %d, 200 %d, 400 %d", got["201"].Calls, got["200"].Calls, got["400"].Calls)
	}

	// A fax Mira sends is a call of her extension, dialling and then
	// sending, but no phone of hers is in it: her line stays idle (#1523)
	fax := []engine.CallSnapshot{{ID: "c3", State: engine.CallRouting, Direction: engine.DirectionOutbound,
		From: engine.Party{ExtensionID: ext(o.mira)}, To: engine.Party{Number: "+493023125950"}, Fax: &engine.FaxCall{BoxID: "1", Direction: engine.FaxOut}}}
	for _, state := range []engine.CallState{engine.CallRouting, engine.CallTalking} {
		fax[0].State = state
		if state == engine.CallTalking {
			fax[0].AnsweredBy = &engine.Party{TrunkID: "1"}
		}
		got = map[string]Entry{}
		for _, e := range entries(w, nil, fax, online, nil) {
			got[e.Number] = e
		}
		check("300", LineIdle, false)
	}
}

// Asterisk keeps the states the server set in its database. Those of a
// deleted, renumbered or switched off extension go, also when that happened
// while the server was down; states of other parts and of extensions that
// are there stay. A number given out again gets its state anew (#298).
func TestTheStatesOfAGoneExtensionLeaveAsterisk(t *testing.T) {
	db := storetest.Migrated(t)
	o := newOffice(t, db)
	port := fake.New(clock.NewManual(time.Now()), fake.Options{})
	names := func() string {
		t.Helper()
		list, err := port.DeviceStates(o.ctx)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(list, " ")
	}
	exec := func(query string, args ...any) {
		t.Helper()
		o.tx(func(tx *store.Tx) error { _, err := tx.Exec(o.ctx, query, args...); return err })
	}
	// 801 is a parking slot, whose lamp the engine sets under the same kind
	// of name; a call waits there.
	exec(`INSERT INTO park_slots (department_id, number, name, created_at, updated_at) VALUES (?, '801', 'Parking 1', ?, ?)`,
		o.main, store.TimeValue(time.Now()), store.TimeValue(time.Now()))
	for _, name := range []string{"ext-299", "ext-801", "queuelogin-7-1"} {
		if err := port.SetDeviceState(o.ctx, name, asterisk.DeviceBusy); err != nil {
			t.Fatal(err)
		}
	}
	if err := port.SetPresence(o.ctx, "299", asterisk.Presence{State: asterisk.PresenceDND}); err != nil {
		t.Fatal(err)
	}
	s := New(Options{DB: db})
	s.Attach(&link{port: port})
	s.step(o.ctx)
	if got := names(); got != "ext-200 ext-201 ext-300 ext-400 ext-801 queuelogin-7-1" {
		t.Errorf("after the start the states are %s", got)
	}
	if _, ok := port.Presence("299"); ok {
		t.Error("the presence of 299 stayed")
	}
	exec(`UPDATE extensions SET number = '205' WHERE id = ?`, o.ada)
	exec(`UPDATE extensions SET enabled = 0 WHERE id = ?`, o.x400)
	s.Invalidate()
	s.step(o.ctx)
	if got := names(); got != "ext-200 ext-205 ext-300 ext-801 queuelogin-7-1" {
		t.Errorf("after a renumbering and a switch off the states are %s", got)
	}
	if _, ok := port.Presence("201"); ok {
		t.Error("the presence of 201 stayed")
	}
	exec(`UPDATE extensions SET enabled = 1 WHERE id = ?`, o.x400)
	s.Invalidate()
	s.step(o.ctx)
	if port.DeviceState("ext-400") != asterisk.DeviceUnavailable {
		t.Error("400 is on again without its state")
	}
}

// presenceEvents takes the extension.presence messages published so far.
func presenceEvents(t *testing.T, sub *events.Subscriber) []live.Presence {
	t.Helper()
	var out []live.Presence
	for {
		select {
		case ev := <-sub.Ch:
			if m := ev.Payload.(*live.Message); m.Type == live.TypePresence {
				out = append(out, *m.Extension)
			}
		default:
			return out
		}
	}
}

// The live events say what the API and the lamps say, because the service
// makes all three: a phone that holds, a status, a shared phone someone
// logs in at, a new connection to Asterisk during a call, and an extension
// that is switched off (#429).
func TestTheLiveEventsComeFromTheServicesOneReckoning(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		bus := events.NewBus()
		sub := bus.SubscribeBuffered(live.BusType, 100)
		defer bus.Unsubscribe(sub)
		text := func(id int64) string { return strconv.FormatInt(id, 10) }
		st, loggedIn := statuses{}, map[string]string{}
		s := New(Options{DB: db, Bus: bus, Statuses: st, LoggedIn: func(_ context.Context, dev string) string { return loggedIn[dev] }})
		l := &link{port: fake.New(clock.NewManual(time.Now()), fake.Options{}),
			online: map[string]bool{"dev-" + text(o.dev[o.ben]): true, "dev-" + text(o.dev[o.mira]): true, "dev-" + text(o.dev[o.x400]): true}}
		s.Attach(l)
		s.step(o.ctx)
		if ev := presenceEvents(t, sub); len(ev) != 0 {
			t.Fatalf("the first reading is no change: %+v", ev)
		}
		step := func(what string, want map[string]string) {
			t.Helper()
			s.step(o.ctx)
			got := map[string]string{}
			for _, p := range presenceEvents(t, sub) {
				got[p.Extension] = p.State + " " + p.Status
			}
			if !maps.Equal(got, want) {
				t.Errorf("%s: events %v, want %v", what, got, want)
			}
			all, err := s.Entries(o.ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range all {
				if w, ok := want[e.Number]; ok && e.Live().State+" "+e.Status != w {
					t.Errorf("%s: the API says %s is %s %s, the event %s", what, e.Number, e.Live().State, e.Status, w)
				}
				if got := s.LiveState(text(e.ExtensionID)); got != e.Live().State {
					t.Errorf("%s: a call flow reads %s as %s, the API %s", what, e.Number, got, e.Live().State)
				}
			}
		}
		// Mira talks to Ben, and her phone holds the call: she holds, he hears music.
		call := engine.CallSnapshot{ID: "c1", State: engine.CallTalking, From: engine.Party{ExtensionID: text(o.mira)}, AnsweredBy: &engine.Party{ExtensionID: text(o.ben)}}
		call.Parties = []engine.Party{call.From, *call.AnsweredBy}
		s.Publish(engine.LiveEvent{Type: engine.LiveCallAnswered, Call: &call})
		step("answered", map[string]string{"200": "on_call available", "300": "on_call available"})
		held := call
		held.Held, held.HeldBy = true, &engine.Party{ExtensionID: text(o.mira)}
		s.Publish(engine.LiveEvent{Type: engine.LiveCallHeld, Call: &held})
		step("held", map[string]string{"300": "on_hold available"})
		// The connection to Asterisk comes back and the call goes on.
		s.Observe(asterisk.ConnectionRestored{})
		step("reconnected", map[string]string{})
		st[o.mira] = Status{State: StatusAway, Message: "Lunch"}
		s.StatusChanged()
		step("a status", map[string]string{"300": "on_hold away"})
		ended := held
		ended.State = engine.CallEnded
		s.Publish(engine.LiveEvent{Type: engine.LiveCallEnded, Call: &ended})
		step("ended", map[string]string{"200": "idle available", "300": "idle away"})
		// Ada logs in at 400's phone.
		loggedIn[text(o.dev[o.x400])] = text(o.ada)
		step("a login at a shared phone", map[string]string{"201": "idle available", "400": "offline available"})
		o.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(o.ctx, `UPDATE extensions SET enabled = 0 WHERE id = ?`, o.ben)
			return err
		})
		s.Invalidate()
		step("switched off", map[string]string{"200": "offline available"})
	})
}

func TestSetMessagesSetsTheMailboxOfTheExtension(t *testing.T) {
	db := storetest.Migrated(t)
	o := newOffice(t, db)
	s := New(Options{DB: db})
	if err := s.SetMessages(o.ctx, o.ben, 2, 1); err != nil {
		t.Fatalf("without Asterisk: %v", err)
	}
	l := &link{port: fake.New(clock.NewManual(time.Now()), fake.Options{})}
	s.Attach(l)
	if err := s.SetMessages(o.ctx, o.ben, 2, 1); err != nil {
		t.Fatal(err)
	}
	if m, ok := l.port.Mailbox("200@neopbx"); !ok || m.New != 2 || m.Old != 1 {
		t.Errorf("mailbox %+v %v", m, ok)
	}
	if err := s.SetMessages(o.ctx, 99999, 1, 0); !errors.Is(err, ErrNoExtension) {
		t.Errorf("an unknown extension: %v", err)
	}
}

func TestARoleChangeThatChangesTheScopesTellsTheLink(t *testing.T) {
	db := storetest.Migrated(t)
	o := newOffice(t, db)
	s := New(Options{DB: db})
	l := &link{port: fake.New(clock.NewManual(time.Now()), fake.Options{})}
	s.Attach(l)
	s.refresh(o.ctx)
	s.refresh(o.ctx)
	if l.changed != 0 {
		t.Fatalf("the link was told %d times without a change", l.changed)
	}
	o.publish(o.sales)
	s.refresh(o.ctx)
	if l.changed != 1 {
		t.Errorf("the link was told %d times after a publish", l.changed)
	}
}

// The engine's pickup rule answers from fresh data: right after a change
// of extensions (Invalidate) it reads the store again instead of refusing
// everyone, and a role that lost call.control picks up nothing from that
// moment, not after the next refresh (#352). Departments of one company
// and two companies in multi-company mode.
// A group pickup asks the rule for every extension that rings at once,
// and the picker's grants are read once for all of them (#1053).
func TestAGroupPickupReadsThePickersGrantsOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		svc := New(Options{DB: db, Refresh: time.Hour})
		loads := 0
		svc.grantsLoader = func(ctx context.Context, account int64) (*access.Grants, error) {
			loads++
			return access.Load(ctx, db, account)
		}
		ext := func(id int64) engine.Extension { return engine.Extension{ID: strconv.FormatInt(id, 10)} }
		var targets []engine.Extension
		for i := range 5 {
			targets = append(targets, ext(o.extension(strconv.Itoa(210+i), o.main, nil, true)))
		}
		got := svc.MayPickUpAll(o.ctx, ext(o.mira), targets)
		if len(got) != 5 {
			t.Fatalf("answers for %d of 5 extensions: %v", len(got), got)
		}
		for id, ok := range got {
			if ok {
				t.Errorf("mira of sales may pick up %s in main", id)
			}
		}
		if loads != 1 {
			t.Errorf("the picker's grants were read %d times for one pickup", loads)
		}
	})
}

func TestTheServicesPickupRuleIsNeverStale(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		o := newOffice(t, db)
		svc := New(Options{DB: db, Refresh: time.Hour})
		ext := func(id int64) engine.Extension { return engine.Extension{ID: strconv.FormatInt(id, 10)} }
		may := func(picker, target int64) bool { return svc.MayPickUp(o.ctx, ext(picker), ext(target)) }
		if _, err := svc.FreshWorld(o.ctx); err != nil {
			t.Fatal(err)
		}
		if !may(o.ada, o.ben) || may(o.mira, o.ben) {
			t.Fatal("the default rule: ada picks up ben, mira does not")
		}

		// A new extension in main right after Invalidate.
		cleo := o.extension("202", o.main, nil, true)
		svc.Invalidate()
		if !may(cleo, o.ben) || !may(o.ada, o.ben) {
			t.Error("pickups are refused after Invalidate until the next step")
		}

		// Mira becomes manager in main, then loses it: the rule follows at once.
		if err := o.setRules(Rules{DepartmentID: o.main, Pickup: PickupPermission}); err != nil {
			t.Fatal(err)
		}
		svc.Invalidate()
		o.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(o.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'manager', ?)`,
				o.miraAcct, o.main, store.TimeValue(time.Now()))
			return err
		})
		if !may(o.mira, o.ben) {
			t.Fatal("a manager of main may not pick up there")
		}
		o.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(o.ctx, `DELETE FROM memberships WHERE account_id = ? AND department_id = ?`, o.miraAcct, o.main)
			return err
		})
		if may(o.mira, o.ben) {
			t.Error("mira still picks up in main after losing call.control")
		}

		// Two companies: Support never picks up main, also on a stale world.
		if err := o.setRules(Rules{DepartmentID: o.main, Pickup: PickupDepartment}); err != nil {
			t.Fatal(err)
		}
		o.tx(func(tx *store.Tx) error { return access.SetMultiCompany(o.ctx, tx, true) })
		svc.Invalidate()
		if may(o.mira, o.ben) || !may(o.ada, o.ben) {
			t.Error("in multi-company mode the pickup crosses companies or main refuses its own")
		}
	})
}

// A reading of the store that a change overtook does not replace the one
// made after the change, whichever of the two ends last.
func TestAnOvertakenReadingDoesNotReplaceANewerOne(t *testing.T) {
	db := storetest.Migrated(t)
	o := newOffice(t, db)
	s := New(Options{DB: db})
	o.publish(o.sales)
	before := s.changes
	old, err := Load(o.ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	o.tx(func(tx *store.Tx) error {
		_, err := tx.Exec(o.ctx, `UPDATE departments SET published = 0 WHERE id = ?`, o.sales)
		return err
	})
	s.Invalidate()
	if _, err := s.FreshWorld(o.ctx); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.keepLocked(old, before)
	s.mu.Unlock()
	w, err := s.World(o.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Published) != 0 {
		t.Errorf("the reading from before the change is back: published %v", w.Published)
	}
}

// slowPort is an Asterisk that answers no request for a device state until
// the test ends.
type slowPort struct {
	*fake.Fake
	asked chan struct{}
}

func (p slowPort) SetDeviceState(ctx context.Context, _ string, _ asterisk.DeviceState) error {
	select {
	case p.asked <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return ctx.Err()
}

type slowLink struct {
	link
	port slowPort
}

func (l *slowLink) Port() asterisk.Port { return l.port }

// While Asterisk takes the states slowly, the live events and what a call
// flow reads follow the calls all the same.
func TestTheLiveEventsDoNotWaitForAsterisk(t *testing.T) {
	db := storetest.Migrated(t)
	o := newOffice(t, db)
	bus := events.NewBus()
	sub := bus.SubscribeBuffered(live.BusType, 100)
	defer bus.Unsubscribe(sub)
	s := New(Options{DB: db, Bus: bus})
	l := &slowLink{port: slowPort{Fake: fake.New(clock.NewManual(time.Now()), fake.Options{}), asked: make(chan struct{}, 1)}}
	s.Attach(l)
	ctx, cancel := context.WithCancel(o.ctx)
	done := make(chan struct{})
	go func() { defer close(done); _ = s.Run(ctx) }()
	defer func() { cancel(); <-done }()
	<-l.port.asked
	ben := strconv.FormatInt(o.ben, 10)
	s.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, Call: &engine.CallSnapshot{ID: "c1", State: engine.CallRinging, RingingForIDs: []string{ben}}})
	select {
	case ev := <-sub.Ch:
		if p := ev.Payload.(*live.Message).Extension; p == nil || p.ID != ben || !p.Ringing {
			t.Errorf("event %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no extension.presence while Asterisk does not answer")
	}
	if got := s.LiveState(ben); got != live.PresenceRinging {
		t.Errorf("a call flow reads %s", got)
	}
}
