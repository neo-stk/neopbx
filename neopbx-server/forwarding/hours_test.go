package forwarding_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

// officeHours answers one state for every schedule it knows.
type officeHours map[string]engine.HoursState

func (o officeHours) HoursState(_ context.Context, id string, _ time.Time) (engine.HoursState, error) {
	s, ok := o[id]
	if !ok {
		return "", errors.New("no such schedule")
	}
	return s, nil
}

func TestExceptionsFollowTheOfficeHours(t *testing.T) {
	for _, tc := range []struct {
		when  string
		state engine.HoursState
		takes bool
	}{
		{forwarding.WhenOfficeHours, engine.HoursOpen, true},
		{forwarding.WhenOfficeHours, engine.HoursClosed, false},
		{forwarding.WhenOutOfOffice, engine.HoursClosed, true},
		{forwarding.WhenOutOfOffice, engine.HoursHoliday, true},
		{forwarding.WhenOutOfOffice, engine.HoursBreak, false},
		{forwarding.WhenOutOfOffice, engine.HoursOpen, false},
		{forwarding.WhenBreak, engine.HoursBreak, true},
		{forwarding.WhenBreak, engine.HoursOpen, false},
		{forwarding.WhenHoliday, engine.HoursHoliday, true},
		{forwarding.WhenHoliday, engine.HoursClosed, false},
		// The department has no office hours any more
		{forwarding.WhenOutOfOffice, "", false},
		{forwarding.WhenOfficeHours, "", false},
	} {
		h := newHarness(t, func(r *engine.Routing) {
			r.Hours = officeHours{}
			if tc.state != "" {
				r.Hours = officeHours{"7": tc.state}
			}
		})
		h.state("alice", func(st *forwarding.State) {
			st.Schedule = "7"
			st.Exceptions = []forwarding.Exception{{ID: 1, Hours: forwarding.Hours{When: tc.when}, Destination: *to("extension", "bob")}}
		})
		h.c1.Dial("201")
		h.settle()
		if h.b1.Ringing() != tc.takes || h.a1.Ringing() == tc.takes {
			t.Errorf("%s while %q: bob rings %v, alice %v", tc.when, tc.state, h.b1.Ringing(), h.a1.Ringing())
		}
		h.c1.HangUp()
		h.assertClean()
	}
}

func TestOwnTimesCanLeaveHolidaysOut(t *testing.T) {
	for state, takes := range map[engine.HoursState]bool{engine.HoursOpen: true, engine.HoursHoliday: false} {
		h := newHarness(t, func(r *engine.Routing) { r.Hours = officeHours{"7": state} })
		h.state("alice", func(st *forwarding.State) {
			st.Schedule = "7"
			st.Exceptions = []forwarding.Exception{{ID: 1, Hours: forwarding.Hours{Days: []int{1}, SkipHolidays: true}, Destination: *to("extension", "bob")}}
		})
		h.c1.Dial("201")
		h.settle()
		if h.b1.Ringing() != takes {
			t.Errorf("%s: bob rings %v", state, h.b1.Ringing())
		}
		h.c1.HangUp()
		h.assertClean()
	}
}

func TestAReboundRingsTheExtensionWhenNobodyAnswers(t *testing.T) {
	setup := func(t *testing.T, rebound bool, d forwarding.Target) *harness {
		h := newHarness(t)
		h.state("bob", func(st *forwarding.State) {
			profile(st, forwarding.Available, func(p *forwarding.Profile) { p.NoAnswerSeconds = 5 })
		})
		h.state("alice", func(st *forwarding.State) {
			st.Exceptions = []forwarding.Exception{{ID: 1, Destination: d, Rebound: rebound}}
		})
		return h
	}
	h := setup(t, true, *to("extension", "bob"))
	h.c1.Dial("201")
	h.settle()
	if !h.b1.Ringing() || h.a1.Ringing() {
		t.Fatal("the exception does not take the call")
	}
	h.advance(5 * time.Second)
	if h.b1.Ringing() || !h.a1.Ringing() {
		t.Fatalf("after 5 s: bob %v, alice %v", h.b1.Ringing(), h.a1.Ringing())
	}
	h.advance(30 * time.Second)
	if h.c1.Calls() != 0 || h.b1.Ringing() {
		t.Error("the call goes round")
	}
	h.assertClean()

	// Without it the call ends
	h = setup(t, false, *to("extension", "bob"))
	h.c1.Dial("201")
	h.advance(5 * time.Second)
	if h.a1.Ringing() || h.c1.Calls() != 0 {
		t.Error("a call without rebound comes back")
	}
	h.assertClean()

	// A target that cannot be called at all counts as not answering
	h = setup(t, true, *to(forwarding.KindMyMobile, ""))
	h.c1.Dial("201")
	h.settle()
	if !h.a1.Ringing() {
		t.Error("alice does not ring although she has no mobile number")
	}
	h.c1.HangUp()
	h.assertClean()

	// Who answered keeps the call: a transfer afterwards does not rebound
	h = setup(t, true, *to("extension", "bob"))
	h.c1.Dial("201")
	h.settle()
	h.b1.Answer()
	h.settle()
	h.b1.HangUp()
	h.settle()
	if h.a1.Ringing() {
		t.Error("alice rings after the talk with bob")
	}
	h.assertClean()
}

// The emergency service calling back reaches the person, whatever the
// office hours say.
func TestOfficeHoursKeepNobodyFromAnEmergencyCallBack(t *testing.T) {
	setup := func() *harness {
		h := newHarness(t, func(r *engine.Routing) { r.Hours = officeHours{"7": engine.HoursClosed} })
		h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
		return h
	}
	emergency := func(h *harness) {
		h.a1.Dial("112")
		h.advance(2 * time.Second)
		h.a1.HangUp()
		h.settle()
		if !h.call("c1").Emergency {
			t.Fatal("112 was no emergency call")
		}
	}
	callBack := func(h *harness) {
		h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969777"}, nil)
		h.settle()
	}
	byException := func(h *harness) {
		h.state("alice", func(st *forwarding.State) {
			st.Schedule = "7"
			st.Exceptions = []forwarding.Exception{{ID: 1, Hours: forwarding.Hours{When: forwarding.WhenOutOfOffice}, Destination: *to("extension", "bob")}}
		})
	}
	byStatus := func(h *harness) {
		h.state("alice", func(st *forwarding.State) { st.Status = forwarding.DND })
	}
	for name, set := range map[string]func(*harness){"an exception": byException, "a status": byStatus} {
		h := setup()
		set(h)
		callBack(h)
		if h.a1.Ringing() {
			t.Errorf("%s by office hours does not hold without an emergency call", name)
		}
		h.carrier.HangUp()
		h.settle()

		h = setup()
		set(h)
		emergency(h)
		callBack(h)
		if !h.a1.Ringing() || h.b1.Ringing() {
			t.Errorf("%s by office hours keeps the call-back away: alice %v, bob %v", name, h.a1.Ringing(), h.b1.Ringing())
		}
		h.carrier.HangUp()
		h.settle()
	}
}

func (f *fixture) officeHours() int64 {
	f.t.Helper()
	var id int64
	f.tx(func(tx *store.Tx) error {
		var err error
		at := store.TimeValue(f.now)
		id, err = tx.Insert(f.ctx, `INSERT INTO schedules (department_id, name, time_zone, department_hours, code, hours, breaks, holidays,
			holiday_sets, created_at, updated_at) VALUES (?, 'Office', '', 1, '', '[]', '[]', '[]', '[]', ?, ?)`, f.main, at, at)
		return err
	})
	return id
}

func TestAStatusFollowsTheOfficeHours(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		follow := forwarding.ForwardingChange{OfficeHours: &forwarding.HoursStatuses{Enabled: true, Open: forwarding.Available,
			Closed: forwarding.DND, Break: forwarding.Away}}
		save := func() error {
			return f.try(func(tx *store.Tx) error { return f.s.UpdateForwarding(f.ctx, tx, f.alice, follow) })
		}
		if err := save(); !errors.Is(err, forwarding.ErrNoOfficeHours) {
			t.Fatalf("without office hours of the department: %v", err)
		}
		id := itoa(f.officeHours())
		hours := officeHours{id: engine.HoursOpen}
		f.s.SetHours(hours)
		if err := save(); err != nil {
			t.Fatal(err)
		}
		done := map[int64]string{}
		status := func(state engine.HoursState) forwarding.Status {
			t.Helper()
			hours[id] = state
			if err := f.s.Tick(f.ctx, done); err != nil {
				t.Fatal(err)
			}
			st, err := f.s.State(f.ctx, itoa(f.alice))
			if err != nil {
				t.Fatal(err)
			}
			return st.Status
		}
		set := func(ch forwarding.StatusChange) {
			t.Helper()
			f.tx(func(tx *store.Tx) error { _, err := f.s.SetStatus(f.ctx, tx, f.alice, ch); return err })
			f.s.Changed()
		}
		for _, step := range []struct {
			state engine.HoursState
			want  forwarding.Status
		}{{engine.HoursOpen, forwarding.Available}, {engine.HoursBreak, forwarding.Away},
			{engine.HoursOpen, forwarding.Available}, {engine.HoursClosed, forwarding.DND},
			{engine.HoursHoliday, forwarding.DND}} {
			if got := status(step.state); got != step.want {
				t.Errorf("%s: %s", step.state, got)
			}
		}
		// A status the person sets holds until the hours change
		set(forwarding.StatusChange{Status: forwarding.Available, By: "api"})
		if got := status(engine.HoursHoliday); got != forwarding.Available {
			t.Errorf("a status set by hand: %s", got)
		}
		// One that ends at a time holds until then, over a change of the
		// hours; after it the hours' status comes
		set(forwarding.StatusChange{Status: forwarding.Custom1, Until: f.now.Add(time.Hour), By: "api"})
		if got := status(engine.HoursOpen); got != forwarding.Custom1 {
			t.Errorf("a temporary status: %s", got)
		}
		if got := status(engine.HoursClosed); got != forwarding.Custom1 {
			t.Errorf("a temporary status: %s", got)
		}
		f.now = f.now.Add(61 * time.Minute)
		if got := status(engine.HoursClosed); got != forwarding.DND {
			t.Errorf("after the temporary status: %s", got)
		}
	})
}

func TestAnExceptionByOfficeHoursNeedsThem(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		create := func(h forwarding.Hours) error {
			return f.try(func(tx *store.Tx) error {
				_, err := f.s.CreateException(f.ctx, tx, forwarding.Exception{ExtensionID: f.alice, Hours: h, Rebound: true,
					Destination: forwarding.Target{Kind: "extension", ID: itoa(f.bob)}})
				return err
			})
		}
		if err := create(forwarding.Hours{When: forwarding.WhenBreak}); !errors.Is(err, forwarding.ErrNoOfficeHours) {
			t.Errorf("without office hours: %v", err)
		}
		id := f.officeHours()
		for _, h := range []forwarding.Hours{{When: "sometimes"}, {When: forwarding.WhenBreak, Days: []int{1}}} {
			if err := create(h); !errors.Is(err, forwarding.ErrHoursInvalid) {
				t.Errorf("%+v: %v", h, err)
			}
		}
		if err := create(forwarding.Hours{When: forwarding.WhenBreak}); err != nil {
			t.Fatal(err)
		}
		f.s.Changed()
		st, err := f.s.State(f.ctx, itoa(f.alice))
		if err != nil {
			t.Fatal(err)
		}
		if len(st.Exceptions) != 1 || st.Exceptions[0].Hours.When != forwarding.WhenBreak || !st.Exceptions[0].Rebound || st.Schedule != itoa(id) {
			t.Errorf("state %+v", st)
		}
		// Its times are the department's, also without a status of its own
		if st.Location.String() != "Europe/Berlin" {
			t.Errorf("zone %v", st.Location)
		}
	})
}

// A client from before the office hours changes an exception without
// turning one that follows them into one that always holds.
func TestAnOldClientKeepsTheOfficeHoursOfAnException(t *testing.T) {
	yes, breaks, none := true, forwarding.WhenBreak, ""
	byHours := forwarding.Hours{When: forwarding.WhenOutOfOffice}
	for _, tc := range []struct {
		old   forwarding.Hours
		patch forwarding.HoursPatch
		when  string
		skip  bool
	}{
		{byHours, forwarding.HoursPatch{Days: []int{}}, forwarding.WhenOutOfOffice, false},
		{byHours, forwarding.HoursPatch{Days: []int{1}}, "", false},
		{byHours, forwarding.HoursPatch{When: &none}, "", false},
		{byHours, forwarding.HoursPatch{When: &breaks}, forwarding.WhenBreak, false},
		{forwarding.Hours{SkipHolidays: true}, forwarding.HoursPatch{From: "08:00", To: "12:00"}, "", true},
		{forwarding.Hours{SkipHolidays: true}, forwarding.HoursPatch{When: &breaks}, forwarding.WhenBreak, false},
		{forwarding.Hours{}, forwarding.HoursPatch{SkipHolidays: &yes}, "", true},
	} {
		if got := tc.patch.Apply(tc.old); got.When != tc.when || got.SkipHolidays != tc.skip {
			t.Errorf("%+v with %+v: %+v", tc.old, tc.patch, got)
		}
	}
}

// Bob, whom Alice's exception calls, sends the call on to Carol. When
// nobody answers there, Bob rings, and then Alice: each exception that
// rings again does.
func TestReboundsOfTwoPeopleComeBackOneAfterTheOther(t *testing.T) {
	h := newHarness(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		h.state(id, func(st *forwarding.State) {
			profile(st, forwarding.Available, func(p *forwarding.Profile) { p.NoAnswerSeconds = 5 })
			switch id {
			case "alice":
				st.Exceptions = []forwarding.Exception{{ID: 1, Destination: *to("extension", "bob"), Rebound: true}}
			case "bob":
				st.Exceptions = []forwarding.Exception{{ID: 2, Destination: *to("extension", "carol"), Rebound: true}}
			}
		})
	}
	h.d1.Dial("201")
	h.settle()
	for i, want := range [][3]bool{{false, false, true}, {false, true, false}, {true, false, false}, {}} {
		if got := [3]bool{h.a1.Ringing(), h.b1.Ringing(), h.c1.Ringing()}; got != want {
			t.Errorf("round %d: alice, bob, carol ring %v, want %v", i, got, want)
		}
		h.advance(5 * time.Second)
	}
	if h.d1.Calls() != 0 {
		t.Error("the call goes round")
	}
	h.assertClean()

	// Two who name each other end too
	h = newHarness(t)
	for id, other := range map[string]string{"alice": "bob", "bob": "alice"} {
		h.state(id, func(st *forwarding.State) {
			profile(st, forwarding.Available, func(p *forwarding.Profile) { p.NoAnswerSeconds = 5 })
			st.Exceptions = []forwarding.Exception{{ID: 1, Destination: *to("extension", other), Rebound: true}}
		})
	}
	h.d1.Dial("201")
	h.advance(time.Minute)
	if h.d1.Calls() != 0 {
		t.Error("the call between two people goes round")
	}
	h.assertClean()
}

// A call that comes back rings by the status of then: Alice went into do
// not disturb while it rang at Bob's.
func TestAReboundRingsByTheStatusOfNow(t *testing.T) {
	h := newHarness(t)
	h.state("bob", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) { p.NoAnswerSeconds = 5 })
	})
	h.state("alice", func(st *forwarding.State) {
		st.Exceptions = []forwarding.Exception{{ID: 1, Destination: *to("extension", "bob"), Rebound: true}}
	})
	h.c1.Dial("201")
	h.settle()
	h.src.SetStatus("alice", forwarding.DND)
	h.advance(5 * time.Second)
	if h.a1.Ringing() {
		t.Error("alice rings in do not disturb")
	}
	h.advance(time.Minute)
	h.assertClean()
}

// The hours close at 17:00 and Alice sets a status before the job has seen
// it: hers holds until the hours change again. Her forwarding is saved
// also after the department's office hours are gone.
func TestAStatusSetInTheMinuteTheHoursChangeHolds(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		schedule := f.officeHours()
		id := itoa(schedule)
		hours := officeHours{id: engine.HoursOpen}
		f.s.SetHours(hours)
		follow := &forwarding.HoursStatuses{Enabled: true, Open: forwarding.Available, Closed: forwarding.DND, Break: forwarding.Away}
		f.tx(func(tx *store.Tx) error {
			return f.s.UpdateForwarding(f.ctx, tx, f.alice, forwarding.ForwardingChange{OfficeHours: follow})
		})
		tick := func(want forwarding.Status, when string) {
			t.Helper()
			if err := f.s.Tick(f.ctx, map[int64]string{}); err != nil {
				t.Fatal(err)
			}
			if st, err := f.s.State(f.ctx, itoa(f.alice)); err != nil || st.Status != want {
				t.Errorf("%s: %s %v, want %s", when, st.Status, err, want)
			}
		}
		tick(forwarding.Available, "open")
		hours[id] = engine.HoursClosed
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.SetStatus(f.ctx, tx, f.alice, forwarding.StatusChange{Status: forwarding.Custom1, By: "api"})
			return err
		})
		f.s.Changed()
		tick(forwarding.Custom1, "set by hand in the minute the hours closed")
		hours[id] = engine.HoursOpen
		tick(forwarding.Available, "the next change")

		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `DELETE FROM schedules WHERE id = ?`, schedule)
			return err
		})
		if err := f.try(func(tx *store.Tx) error {
			return f.s.UpdateForwarding(f.ctx, tx, f.alice, forwarding.ForwardingChange{OfficeHours: follow})
		}); err != nil {
			t.Errorf("saving the form without office hours: %v", err)
		}
	})
}
