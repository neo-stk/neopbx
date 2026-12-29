package forwarding_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

type fixture struct {
	t     *testing.T
	ctx   context.Context
	db    *store.DB
	s     *forwarding.Store
	bus   *events.Bus
	now   time.Time
	main  int64
	alice int64
	bob   int64
}

func newFixture(t *testing.T, db *store.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	f := &fixture{t: t, ctx: ctx, db: db, bus: events.NewBus(), now: start}
	f.s = forwarding.New(db, f.bus)
	f.s.SetClock(func() time.Time { return f.now })
	var err error
	if f.main, err = access.DefaultDepartment(ctx, db); err != nil {
		t.Fatal(err)
	}
	cs, err := calling.New(db, "test-only-server-secret-of-some-length")
	if err != nil {
		t.Fatal(err)
	}
	f.tx(func(tx *store.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE departments SET time_zone = 'Europe/Berlin' WHERE id = ?`, f.main); err != nil {
			return err
		}
		if f.alice, err = cs.CreateExtension(ctx, tx, calling.Extension{Number: "201", DepartmentID: f.main, Name: "Alice", Enabled: true}); err != nil {
			return err
		}
		f.bob, err = cs.CreateExtension(ctx, tx, calling.Extension{Number: "202", DepartmentID: f.main, Name: "Bob", Enabled: true})
		return err
	})
	return f
}

func (f *fixture) tx(fn func(tx *store.Tx) error) {
	f.t.Helper()
	if err := f.db.InTx(f.ctx, fn); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) try(fn func(tx *store.Tx) error) error { return f.db.InTx(f.ctx, fn) }

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestStatusesAreSavedAndTemporaryOnesRevert(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		sub := f.bus.Subscribe(forwarding.EventStatusChanged)
		defer f.bus.Unsubscribe(sub)
		info, err := f.s.GetStatus(f.ctx, db, f.alice)
		if err != nil || info.Status != forwarding.Available || info.ChangedAt != nil {
			t.Fatalf("default %+v %v", info, err)
		}
		// Lunch for an hour, then back to available.
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.SetStatus(f.ctx, tx, f.alice, forwarding.StatusChange{Status: forwarding.Custom1, Message: "Back at 12", Until: f.now.Add(time.Hour)})
			return err
		})
		f.s.Changed()
		info, _ = f.s.GetStatus(f.ctx, db, f.alice)
		if info.Status != forwarding.Custom1 || info.Message != "Back at 12" || info.Until == nil || info.RevertTo != "available" {
			t.Fatalf("temporary %+v", info)
		}
		st, _ := f.s.State(f.ctx, itoa(f.alice))
		if st.Current(f.now) != forwarding.Custom1 || st.Current(f.now.Add(time.Hour)) != forwarding.Available {
			t.Fatalf("engine state %+v", st)
		}
		// The job reverts it once the hour is over.
		f.now = f.now.Add(time.Hour)
		if err := f.s.Tick(f.ctx, map[int64]string{}); err != nil {
			t.Fatal(err)
		}
		info, _ = f.s.GetStatus(f.ctx, db, f.alice)
		if info.Status != forwarding.Available || info.Until != nil || info.Message != "" {
			t.Fatalf("after the end %+v", info)
		}
		select {
		case ev := <-sub.Ch:
			if ev.Data["status"] != "available" || ev.Data["by"] != "expiry" || ev.Data["extension_id"] != itoa(f.alice) {
				t.Fatalf("event %+v", ev)
			}
		default:
			t.Fatal("no event for the revert")
		}
		var n int
		if err := db.QueryRow(f.ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'extension.status_changed'`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("audit entries %d %v", n, err)
		}
		// Refusals.
		for _, ch := range []forwarding.StatusChange{
			{Status: "lunch"},
			{Status: forwarding.Away, Until: f.now.Add(-time.Minute)},
			{Status: forwarding.Away, RevertTo: forwarding.DND},
			{Status: forwarding.Away, Message: "line\nbreak"},
		} {
			err := f.try(func(tx *store.Tx) error { _, err := f.s.SetStatus(f.ctx, tx, f.alice, ch); return err })
			if _, ok := calling.AsProblem(err); !ok {
				t.Errorf("%+v: %v", ch, err)
			}
		}
	})
}

func TestScheduleChangesTheStatusInTheDepartmentsZone(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.CreateScheduleEntry(f.ctx, tx, forwarding.ScheduleEntry{ExtensionID: f.alice, Days: []int{1, 2, 3, 4, 5}, Time: "12:00", Status: forwarding.Custom1})
			return err
		})
		done := map[int64]string{}
		// Monday 10:59 UTC is 11:59 in Berlin: nothing yet.
		f.now = start.Add(59 * time.Minute)
		_ = f.s.Tick(f.ctx, done)
		if info, _ := f.s.GetStatus(f.ctx, db, f.alice); info.Status != forwarding.Available {
			t.Fatalf("too early: %s", info.Status)
		}
		f.now = start.Add(time.Hour)
		_ = f.s.Tick(f.ctx, done)
		if info, _ := f.s.GetStatus(f.ctx, db, f.alice); info.Status != forwarding.Custom1 {
			t.Fatalf("at 12:00 Berlin: %s", info.Status)
		}
		// A change by hand in the same minute stays.
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.SetStatus(f.ctx, tx, f.alice, forwarding.StatusChange{Status: forwarding.Available})
			return err
		})
		f.now = f.now.Add(20 * time.Second)
		_ = f.s.Tick(f.ctx, done)
		if info, _ := f.s.GetStatus(f.ctx, db, f.alice); info.Status != forwarding.Available {
			t.Fatalf("the entry ran twice in one minute: %s", info.Status)
		}
		// Saturday is not one of its days.
		f.now = start.AddDate(0, 0, 5).Add(time.Hour)
		_ = f.s.Tick(f.ctx, done)
		if info, _ := f.s.GetStatus(f.ctx, db, f.alice); info.Status != forwarding.Available {
			t.Fatalf("on Saturday: %s", info.Status)
		}
	})
}

// A time with a sign reads as a time: it is kept as the clock shows it, and
// an entry an older version kept as it was sent runs too.
func TestAScheduleTimeWithASignRuns(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.now = start.Add(-2 * time.Hour) // Monday 09:00 in Berlin
		var id int64
		f.tx(func(tx *store.Tx) (err error) {
			id, err = f.s.CreateScheduleEntry(f.ctx, tx, forwarding.ScheduleEntry{ExtensionID: f.alice, Time: "+9:00", Status: forwarding.Custom1})
			return err
		})
		if e, err := forwarding.ListSchedule(f.ctx, db, f.alice); err != nil || len(e) != 1 || e[0].Time != "09:00" {
			t.Fatalf("saved as %+v %v", e, err)
		}
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE status_schedule SET at_time = '+9:00' WHERE id = ?`, id)
			return err
		})
		if err := f.s.Tick(f.ctx, map[int64]string{}); err != nil {
			t.Fatal(err)
		}
		if info, _ := f.s.GetStatus(f.ctx, db, f.alice); info.Status != forwarding.Custom1 {
			t.Errorf("at 09:00 the status is %s", info.Status)
		}
	})
}

func TestScheduleOffChangesNoStatusButTemporaryStatusesStillEnd(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.s.SetSchedule(false)
		f.tx(func(tx *store.Tx) error {
			if _, err := f.s.CreateScheduleEntry(f.ctx, tx, forwarding.ScheduleEntry{ExtensionID: f.alice, Days: []int{1, 2, 3, 4, 5}, Time: "12:00", Status: forwarding.Custom1}); err != nil {
				return err
			}
			_, err := f.s.SetStatus(f.ctx, tx, f.bob, forwarding.StatusChange{Status: forwarding.Away, Until: start.Add(30 * time.Minute)})
			return err
		})
		done := map[int64]string{}
		// Monday 12:00 in Berlin, the entry's minute; bob's Away ended
		f.now = start.Add(time.Hour)
		if err := f.s.Tick(f.ctx, done); err != nil {
			t.Fatal(err)
		}
		if info, _ := f.s.GetStatus(f.ctx, db, f.alice); info.Status != forwarding.Available {
			t.Fatalf("the schedule ran while off: %s", info.Status)
		}
		if info, _ := f.s.GetStatus(f.ctx, db, f.bob); info.Status != forwarding.Available {
			t.Fatalf("a temporary status did not end: %s", info.Status)
		}
		// On again, the next minute it names runs
		f.s.SetSchedule(true)
		f.now = start.AddDate(0, 0, 1).Add(time.Hour)
		_ = f.s.Tick(f.ctx, done)
		if info, _ := f.s.GetStatus(f.ctx, db, f.alice); info.Status != forwarding.Custom1 {
			t.Fatalf("on again at 12:00 Berlin: %s", info.Status)
		}
	})
}

func TestForwardingSettingsRoundTrip(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		fw, err := forwarding.GetForwarding(f.ctx, db, f.alice)
		if err != nil || len(fw.Profiles) != 5 || fw.Profiles[2].Status != forwarding.DND || fw.Profiles[2].RingDevices {
			t.Fatalf("defaults %+v %v", fw, err)
		}
		p := forwarding.DefaultProfile(forwarding.Available)
		p.NoAnswerSeconds, p.RingMobile = 15, true
		p.Forward.NoAnswer.Internal = &forwarding.Target{Kind: "extension", ID: itoa(f.bob)}
		p.Forward.NoAnswer.External = &forwarding.Target{Kind: forwarding.KindExternal, ID: "040 66969123"}
		p.Forward.Busy.External = &forwarding.Target{Kind: forwarding.KindMyMobile, ID: "999"}
		p.Forward.Unregistered.Internal = &forwarding.Target{Kind: forwarding.KindBusy, ID: "x"}
		mobile, yes := "030 23125090", true
		f.tx(func(tx *store.Tx) error {
			return f.s.UpdateForwarding(f.ctx, tx, f.alice, forwarding.ForwardingChange{MobileNumber: &mobile, MobileConfirm: &yes, Profiles: []forwarding.Profile{p}})
		})
		fw, _ = forwarding.GetForwarding(f.ctx, db, f.alice)
		got := fw.Profiles[0]
		if fw.MobileNumber != "+493023125090" || !fw.MobileConfirm || got.NoAnswerSeconds != 15 || !got.RingMobile ||
			got.Forward.NoAnswer.Internal.ID != itoa(f.bob) || got.Forward.NoAnswer.External.ID != "+494066969123" ||
			got.Forward.Busy.External.ID != itoa(f.alice) || got.Forward.Unregistered.Internal.Kind != "busy" ||
			got.Forward.Unregistered.Internal.ID != "" || got.Forward.Busy.Internal != nil {
			t.Fatalf("saved %+v", fw)
		}
		// The engine's state has the same.
		f.s.Changed()
		st, _ := f.s.State(f.ctx, itoa(f.alice))
		if st.MobileNumber != "+493023125090" || !st.MobileConfirm || st.Profile(forwarding.Available).Forward.NoAnswer.External.ID != "+494066969123" ||
			st.Location == nil || st.Location.String() != "Europe/Berlin" {
			t.Fatalf("state %+v", st)
		}
		bad := []forwarding.Target{
			{Kind: "extension", ID: itoa(f.alice)}, // itself
			{Kind: "extension", ID: "999999"},
			{Kind: forwarding.KindExternal, ID: "112"},
			{Kind: forwarding.KindExternal, ID: "nonsense"},
			{Kind: "queue", ID: "1"},
		}
		for _, target := range bad {
			p := forwarding.DefaultProfile(forwarding.Away)
			tt := target
			p.Forward.NoAnswer.Internal = &tt
			err := f.try(func(tx *store.Tx) error {
				return f.s.UpdateForwarding(f.ctx, tx, f.alice, forwarding.ForwardingChange{Profiles: []forwarding.Profile{p}})
			})
			want := forwarding.ErrTargetInvalid
			if target.ID == "112" {
				// The refusal names an emergency number (#1402)
				want = forwarding.ErrTargetEmergency
			}
			if !errors.Is(err, want) {
				t.Errorf("%+v: %v", target, err)
			}
		}
		emergency := "112"
		if err := f.try(func(tx *store.Tx) error {
			return f.s.UpdateForwarding(f.ctx, tx, f.alice, forwarding.ForwardingChange{MobileNumber: &emergency})
		}); !errors.Is(err, forwarding.ErrTargetEmergency) {
			t.Errorf("an emergency number as mobile: %v", err)
		}
		// A help line of the server's country or of a site's own is kept
		// nowhere, also not as a forwarding target (#2477)
		if _, err := db.Exec(f.ctx, `INSERT INTO sites (name, country, created_at, updated_at) VALUES ('Lyon', 'FR', ?, ?)`, "2026-12-21T00:00:00Z", "2026-12-21T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
		for _, n := range []string{"116123", "+33 3919", "0033 800 23 13 13"} {
			if err := f.try(func(tx *store.Tx) error {
				return f.s.UpdateForwarding(f.ctx, tx, f.alice, forwarding.ForwardingChange{MobileNumber: &n})
			}); !errors.Is(err, forwarding.ErrTargetHelpLine) {
				t.Errorf("help line %s as mobile: %v", n, err)
			}
		}
	})
}

func TestExceptionsAreKeptInOrder(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		var first, second int64
		f.tx(func(tx *store.Tx) error {
			var err error
			first, err = f.s.CreateException(f.ctx, tx, forwarding.Exception{ExtensionID: f.alice, Name: "Hamburg",
				CallerPattern: "+4940*", Hours: forwarding.Hours{Days: []int{5, 1, 1}, From: "09:00", To: "17:00"},
				Destination: forwarding.Target{Kind: "extension", ID: itoa(f.bob)}})
			if err != nil {
				return err
			}
			second, err = f.s.CreateException(f.ctx, tx, forwarding.Exception{ExtensionID: f.alice, CallerPattern: "anonymous",
				Destination: forwarding.Target{Kind: forwarding.KindMyMobile}})
			return err
		})
		list, _ := forwarding.ListExceptions(f.ctx, db, f.alice)
		if len(list) != 2 || list[0].ID != first || list[1].ID != second || len(list[0].Hours.Days) != 2 || list[1].Destination.ID != itoa(f.alice) {
			t.Fatalf("list %+v", list)
		}
		x := list[1]
		x.Position = 0
		if err := f.try(func(tx *store.Tx) error { return f.s.UpdateException(f.ctx, tx, x) }); err == nil {
			t.Error("position 0 was taken")
		}
		for _, h := range []forwarding.Hours{{From: "09:00"}, {From: "25:00", To: "10:00"}, {Days: []int{8}}, {From: "09:00", To: "09:00"}} {
			err := f.try(func(tx *store.Tx) error {
				_, err := f.s.CreateException(f.ctx, tx, forwarding.Exception{ExtensionID: f.alice, Hours: h, Destination: forwarding.Target{Kind: forwarding.KindMyMobile}})
				return err
			})
			if !errors.Is(err, forwarding.ErrHoursInvalid) {
				t.Errorf("%+v: %v", h, err)
			}
		}
		// The exception of another extension is not found through Alice.
		if _, err := forwarding.GetException(f.ctx, db, f.bob, first); !errors.Is(err, forwarding.ErrExceptionNotFound) {
			t.Errorf("through Bob: %v", err)
		}
		f.tx(func(tx *store.Tx) error { return forwarding.DeleteException(f.ctx, tx, f.alice, first) })
		if list, _ := forwarding.ListExceptions(f.ctx, db, f.alice); len(list) != 1 {
			t.Fatalf("after delete %+v", list)
		}
	})
}

func TestFeatureCodesAreDataAndStayUnique(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		codes, err := f.s.FeatureCodes(f.ctx)
		// The status codes, call pickup's (presence.md), parking's and hot
		// desking's (parking.md, hot-desking.md), voicemail's (voicemail.md),
		// listen-in's (supervisor.md), office hours', intercom's, the take
		// code's (own-devices.md) and the call forwards', by code. A fresh installation has no code that starts another (#395).
		if err != nil || len(codes) != 26 || codes[5].Code != "*20*" || codes[5].Feature != engine.FeaturePickup ||
			codes[7].Code != "*30" || codes[7].Feature != forwarding.FeatureAvailable {
			t.Fatalf("codes %+v %v", codes, err)
		}
		rows, _ := forwarding.ListFeatureCodes(f.ctx, db)
		for _, r := range rows {
			if r.Overlaps != "" {
				t.Errorf("%s %s overlaps %s on a fresh installation", r.Feature, r.Code, r.Overlaps)
			}
		}
		row := rows[9] // *32, do not disturb
		for code, want := range map[string]error{"*31": forwarding.ErrFeatureCodeTaken, "30": forwarding.ErrFeatureCodeInvalid,
			"*20*1": forwarding.ErrFeatureCodeInvalid, // behind pickup's *20*, which takes digits
			"*20*":  forwarding.ErrFeatureCodeTaken} {
			r := row
			r.Code = code
			if err := f.try(func(tx *store.Tx) error { return f.s.UpdateFeatureCode(f.ctx, tx, r) }); !errors.Is(err, want) {
				t.Errorf("%s: %v", code, err)
			}
		}
		row.Code, row.Enabled = "*78", false
		f.tx(func(tx *store.Tx) error { return f.s.UpdateFeatureCode(f.ctx, tx, row) })
		f.s.Changed()
		codes, _ = f.s.FeatureCodes(f.ctx)
		for _, c := range codes {
			if c.Feature == forwarding.FeatureDND {
				t.Fatalf("a code that is off is offered: %+v", codes)
			}
		}
	})
}

// A feature code is never an emergency number in any form, nor a number
// after a code that hides or shows the caller's number (#1233): the engine
// takes those first, so the code would never run and dialling it would
// call the emergency services or a number (#1235). The emergency numbers are the test plan's
// country's (Germany: 110, 112).
func TestAFeatureCodeIsNeverAnEmergencyNumber(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		rows, _ := forwarding.ListFeatureCodes(f.ctx, db)
		byFeature := map[string]forwarding.FeatureCodeRow{}
		for _, r := range rows {
			byFeature[r.Feature] = r
			if r.EmergencyClash {
				t.Errorf("the default %s clashes", r.Code)
			}
		}
		away, pickup := byFeature["status.away"], byFeature["pickup"]
		if away.Code != "*31" || pickup.Code != "*20*" {
			t.Fatalf("away %+v, pickup %+v", away, pickup)
		}
		for _, c := range []struct {
			row  forwarding.FeatureCodeRow
			code string
			want error
		}{
			// Another feature's code is taken first, also when it would
			// clash for a code that takes digits.
			{pickup, "*31", forwarding.ErrFeatureCodeTaken},
			{away, "*31#112", forwarding.ErrFeatureCodeInvalid},
			{away, "*31#110", forwarding.ErrFeatureCodeInvalid},
			{away, "#31#112", forwarding.ErrFeatureCodeInvalid},
			{away, "#31#5", forwarding.ErrFeatureCodeInvalid},
			{away, "*31#5", forwarding.ErrFeatureCodeInvalid},
			{away, "#31#", forwarding.ErrFeatureCodeInvalid},
			{away, "*31#", forwarding.ErrFeatureCodeInvalid},
			{away, "*39#5", nil},
			// Pick-up takes an extension after it: #3 and 1#112 would be
			// an emergency call. A status code takes nothing after it.
			{pickup, "#3", forwarding.ErrFeatureCodeInvalid},
			{pickup, "#31", forwarding.ErrFeatureCodeInvalid},
			{pickup, "*31#1", forwarding.ErrFeatureCodeInvalid},
			{pickup, "*22*", nil},
			// The start of the code that hides the number, whatever the
			// code takes: a digit map cannot tell #31 from the start of
			// #31#.
			{away, "#3", forwarding.ErrFeatureCodeInvalid},
			{away, "#31", forwarding.ErrFeatureCodeInvalid},
			{away, "#30", nil},
		} {
			r := c.row
			r.Code = c.code
			if err := f.try(func(tx *store.Tx) error { return f.s.UpdateFeatureCode(f.ctx, tx, r) }); !errors.Is(err, c.want) {
				t.Errorf("%s %s: %v, want %v", r.Feature, c.code, err, c.want)
			}
		}
	})
}

// A code saved before the check, which clashes with an emergency number,
// is listed with the clash; it never runs as itself.
func TestASavedClashIsListed(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE feature_codes SET code = '*31#5' WHERE feature = 'status.away'`)
			return err
		})
		rows, err := forwarding.ListFeatureCodes(f.ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		var away forwarding.FeatureCodeRow
		for _, r := range rows {
			if r.Feature == "status.away" {
				away = r
			} else if r.EmergencyClash {
				t.Errorf("%s %s clashes", r.Feature, r.Code)
			}
		}
		if !away.EmergencyClash {
			t.Fatalf("away %+v", away)
		}
		one, err := forwarding.GetFeatureCode(f.ctx, db, away.ID)
		if err != nil || !one.EmergencyClash {
			t.Fatalf("one %+v %v", one, err)
		}
	})
}

// A rule or an exception that forwards to an extension goes when the
// extension is deleted, so no forward points at nothing.
func TestDeletingAnExtensionRemovesTheForwardsToIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		p := forwarding.DefaultProfile(forwarding.Available)
		p.Forward.NoAnswer.Internal = &forwarding.Target{Kind: "extension", ID: itoa(f.bob)}
		p.Forward.Busy.Internal = &forwarding.Target{Kind: forwarding.KindBusy}
		f.tx(func(tx *store.Tx) error {
			if err := f.s.UpdateForwarding(f.ctx, tx, f.alice, forwarding.ForwardingChange{Profiles: []forwarding.Profile{p}}); err != nil {
				return err
			}
			_, err := f.s.CreateException(f.ctx, tx, forwarding.Exception{ExtensionID: f.alice, Destination: forwarding.Target{Kind: "extension", ID: itoa(f.bob)}})
			return err
		})
		cs, err := calling.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		f.tx(func(tx *store.Tx) error { _, err := cs.DeleteExtension(f.ctx, tx, f.bob); return err })
		fw, _ := forwarding.GetForwarding(f.ctx, db, f.alice)
		if fw.Profiles[0].Forward.NoAnswer.Internal != nil || fw.Profiles[0].Forward.Busy.Internal == nil {
			t.Fatalf("rules after the delete %+v", fw.Profiles[0].Forward)
		}
		if list, _ := forwarding.ListExceptions(f.ctx, db, f.alice); len(list) != 0 {
			t.Fatalf("exceptions after the delete %+v", list)
		}
	})
}

// In multi-company mode a rule or an exception may not send calls to
// another company's extension; in single-company mode it may.
func TestForwardsStayInTheirCompany(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		var other int64
		f.tx(func(tx *store.Tx) error {
			d, _, err := access.GetDepartment(f.ctx, tx, f.main)
			if err != nil {
				return err
			}
			d.NumberRangeStart, d.NumberRangeEnd = "200", "299"
			if err := access.UpdateDepartment(f.ctx, tx, d); err != nil {
				return err
			}
			sales, err := access.CreateDepartment(f.ctx, tx, access.Department{Name: "Sales", NumberRangeStart: "300", NumberRangeEnd: "399"})
			if err != nil {
				return err
			}
			cs, err := calling.New(db, "test-only-server-secret-of-some-length")
			if err != nil {
				return err
			}
			other, err = cs.CreateExtension(f.ctx, tx, calling.Extension{Number: "301", DepartmentID: sales, Name: "Sven", Enabled: true})
			return err
		})
		rule := func() error {
			p := forwarding.DefaultProfile(forwarding.Available)
			p.Forward.NoAnswer.Internal = &forwarding.Target{Kind: "extension", ID: itoa(other)}
			return f.try(func(tx *store.Tx) error {
				return f.s.UpdateForwarding(f.ctx, tx, f.alice, forwarding.ForwardingChange{Profiles: []forwarding.Profile{p}})
			})
		}
		exception := func() error {
			return f.try(func(tx *store.Tx) error {
				_, err := f.s.CreateException(f.ctx, tx, forwarding.Exception{ExtensionID: f.alice,
					Destination: forwarding.Target{Kind: "extension", ID: itoa(other)}})
				return err
			})
		}
		if err := rule(); err != nil {
			t.Fatalf("single-company rule to another department: %v", err)
		}
		f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, true) })
		if err := rule(); !errors.Is(err, forwarding.ErrTargetInvalid) {
			t.Errorf("multi-company rule to another company: %v", err)
		}
		if err := exception(); !errors.Is(err, forwarding.ErrTargetInvalid) {
			t.Errorf("multi-company exception to another company: %v", err)
		}
	})
}

// A dial code that reads as an emergency number behind the outside line of
// a rule is refused (P153): with a rule that takes *7 off, *7112 would
// call 112 and never run; *7200 is saved.
func TestAFeatureCodeIsNeverAnEmergencyNumberBehindAnOutsideLine(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		now := store.TimeValue(time.Now())
		if _, err := db.Exec(f.ctx, `INSERT INTO outbound_rules (department_id, position, name, prefix, min_length, max_length, extensions,
			strip_digits, prepend, trunk_ids, created_at, updated_at) VALUES (NULL, 0, 'Star line', '*7', 0, 0, '', 2, '', '[]', ?, ?)`, now, now); err != nil {
			t.Fatal(err)
		}
		rows, _ := forwarding.ListFeatureCodes(f.ctx, db)
		var away forwarding.FeatureCodeRow
		for _, r := range rows {
			if r.Feature == "status.away" {
				away = r
			}
		}
		for code, want := range map[string]error{"*7112": forwarding.ErrFeatureCodeInvalid, "*7200": nil} {
			r := away
			r.Code = code
			if err := f.try(func(tx *store.Tx) error { return f.s.UpdateFeatureCode(f.ctx, tx, r) }); !errors.Is(err, want) {
				t.Errorf("%s: %v, want %v", code, err, want)
			}
		}
	})
}

// A status someone sets after the job read the ended temporary status
// stays: the job reverts only while the temporary status is still the one
// that ended (#369).
func TestAStatusSetWhileTheJobRevertsStays(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.SetStatus(f.ctx, tx, f.alice, forwarding.StatusChange{Status: forwarding.Custom1, Until: f.now.Add(time.Hour)})
			return err
		})
		f.now = f.now.Add(time.Hour)
		f.s.SetTestHooks(func() {
			// Alice sets do not disturb between the job's read and its write
			f.tx(func(tx *store.Tx) error {
				_, err := f.s.SetStatus(f.ctx, tx, f.alice, forwarding.StatusChange{Status: forwarding.DND})
				return err
			})
		}, nil)
		if err := f.s.Tick(f.ctx, map[int64]string{}); err != nil {
			t.Fatal(err)
		}
		if info, _ := f.s.GetStatus(f.ctx, db, f.alice); info.Status != forwarding.DND {
			t.Fatalf("the job overwrote the status set meanwhile: %+v", info)
		}
	})
}

// A dial code's status holds in the engine's cache from the moment it is
// dialled, also when the cache is read again before the write commits
// (#369).
func TestADialCodesStatusHoldsBeforeItsWriteCommits(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		if _, err := f.s.State(f.ctx, itoa(f.alice)); err != nil {
			t.Fatal(err)
		}
		release := make(chan struct{})
		f.s.SetTestHooks(nil, func() { <-release })
		f.s.SetStatusByCode(itoa(f.alice), forwarding.DND, "*32")
		// Something else changed: the cache is read again before the
		// dial code's write commits
		f.s.Changed()
		written := make(chan struct{}, 1)
		f.s.OnChange(func() {
			select {
			case written <- struct{}{}:
			default:
			}
		})
		st, err := f.s.State(f.ctx, itoa(f.alice))
		close(release)
		if err != nil || st.Current(f.now) != forwarding.DND {
			t.Fatalf("before the write the engine sees %+v %v", st.Status, err)
		}
		select {
		case <-written:
		case <-time.After(10 * time.Second):
			t.Fatal("the dial code's status was not written")
		}
		if info, _ := f.s.GetStatus(f.ctx, db, f.alice); info.Status != forwarding.DND {
			t.Fatalf("after the write %+v", info)
		}
		st, _ = f.s.State(f.ctx, itoa(f.alice))
		if st.Current(f.now) != forwarding.DND {
			t.Errorf("after the write the engine sees %s", st.Status)
		}
	})
}

// The status filter goes by the status each item shows: a temporary
// status that ended shows the one it reverts to, also before the job
// wrote it (#369).
func TestTheStatusFilterGoesByTheShownStatus(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.SetStatus(f.ctx, tx, f.alice, forwarding.StatusChange{Status: forwarding.Away, Until: f.now.Add(time.Hour)})
			return err
		})
		f.now = f.now.Add(2 * time.Hour)
		list := func(st forwarding.Status) []string {
			items, _, err := f.s.ListStatuses(f.ctx, db, access.Scope{All: true}, st, 50, 0)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, x := range items {
				out = append(out, x.Number+"="+string(x.Status))
			}
			return out
		}
		if got := list(forwarding.Away); len(got) != 0 {
			t.Errorf("away lists %v, though the temporary status ended", got)
		}
		if got := list(forwarding.Available); len(got) != 2 {
			t.Errorf("available lists %v, want alice and bob", got)
		}
	})
}

// An installation from before #395 keeps intercom's *9, which starts the
// voicemail menu's *97 (migration 0104): the dial code page names the
// overlap, switching either code off is not refused for it, and a new code
// that would start another is.
func TestAnOverlapFromBeforeShowsAndANewOneIsRefused(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		if _, err := db.Exec(f.ctx, `UPDATE feature_codes SET code = '*9' WHERE feature = 'intercom'`); err != nil {
			t.Fatal(err)
		}
		rows, err := forwarding.ListFeatureCodes(f.ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		byFeature := map[string]forwarding.FeatureCodeRow{}
		for _, r := range rows {
			byFeature[r.Feature] = r
		}
		intercom, menu := byFeature["intercom"], byFeature["voicemail.menu"]
		if intercom.Overlaps != "voicemail.menu" || menu.Overlaps != "intercom" {
			t.Fatalf("intercom %+v, voicemail menu %+v", intercom, menu)
		}
		menu.Enabled = false
		if err := f.try(func(tx *store.Tx) error { return f.s.UpdateFeatureCode(f.ctx, tx, menu) }); err != nil {
			t.Fatalf("switching an overlapping code off: %v", err)
		}
		pickup := byFeature["pickup"]
		pickup.Code = "*5"
		if err := f.try(func(tx *store.Tx) error { return f.s.UpdateFeatureCode(f.ctx, tx, pickup) }); !errors.Is(err, forwarding.ErrFeatureCodeInvalid) {
			t.Fatalf("a new code that starts the office hours codes: %v", err)
		}
	})
}

// *21 switches a forward off beside *21*, which takes a number: a code may start
// another when it takes no digits itself, whichever of the two is saved last, and
// the list names no overlap. One that takes digits still may not.
func TestACodeWithoutDigitsMayStartAnother(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		set := func(feature, code string) error {
			t.Helper()
			rows, err := forwarding.ListFeatureCodes(f.ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(rows, func(r forwarding.FeatureCodeRow) bool { return r.Feature == feature })
			rows[i].Code, rows[i].Enabled = code, true
			return f.try(func(tx *store.Tx) error { return f.s.UpdateFeatureCode(f.ctx, tx, rows[i]) })
		}
		for _, c := range []struct {
			feature, code string
			want          error
		}{
			{"forward.all_off", "*21", nil},
			{"forward.all", "*21*", nil},                                                               // the longer one again
			{"forward.all", "*22", nil}, {"forward.all_off", "*22*", forwarding.ErrFeatureCodeInvalid}, // *22 takes a number
			{"forward.all_off", "*22", forwarding.ErrFeatureCodeTaken},
			{"forward.all", "*21*", nil},
		} {
			if err := set(c.feature, c.code); !errors.Is(err, c.want) {
				t.Errorf("%s %s: %v, want %v", c.feature, c.code, err, c.want)
			}
		}
		rows, err := forwarding.ListFeatureCodes(f.ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.Overlaps != "" {
				t.Errorf("%s %s overlaps %s", r.Feature, r.Code, r.Overlaps)
			}
		}
	})
}
