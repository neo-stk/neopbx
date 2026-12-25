package schedules

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

var berlin = func() *time.Location {
	l, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}
	return l
}()

// office is Monday to Friday 08:00 to 17:00 with a break at noon, and
// Saturday morning.
func office() Schedule {
	var hours, breaks []Range
	for _, d := range Days[:5] {
		hours = append(hours, Range{Day: d, Start: "08:00", End: "17:00"})
		breaks = append(breaks, Range{Day: d, Start: "12:00", End: "12:30"})
	}
	hours = append(hours, Range{Day: "saturday", Start: "09:00", End: "12:00"})
	return Schedule{Name: "Office", Hours: hours, Breaks: breaks}
}

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, berlin)
	if err != nil {
		panic(err)
	}
	return t
}

func TestStateFollowsHoursBreaksAndTheTimeZone(t *testing.T) {
	s := office()
	for _, tc := range []struct {
		when string
		want engine.HoursState
	}{
		{"2027-03-03 07:59", engine.HoursClosed}, // Wednesday
		{"2027-03-03 08:00", engine.HoursOpen},
		{"2027-03-03 12:10", engine.HoursBreak},
		{"2027-03-03 12:30", engine.HoursOpen},
		{"2027-03-03 17:00", engine.HoursClosed},
		{"2027-03-06 11:59", engine.HoursOpen}, // Saturday
		{"2027-03-06 12:00", engine.HoursClosed},
		{"2027-03-07 10:00", engine.HoursClosed}, // Sunday
	} {
		if got := s.StateAt(at(tc.when), berlin, "en"); got.State != tc.want {
			t.Errorf("%s: %s, want %s", tc.when, got.State, tc.want)
		}
	}
	// 07:30 UTC is 08:30 in Berlin in winter: open there, closed in UTC.
	utc := time.Date(2027, 3, 3, 7, 30, 0, 0, time.UTC)
	if s.HoursAt(utc, berlin) != engine.HoursOpen || s.HoursAt(utc, time.UTC) != engine.HoursClosed {
		t.Errorf("the zone is not applied: berlin %s, utc %s", s.HoursAt(utc, berlin), s.HoursAt(utc, time.UTC))
	}
}

func TestStateSaysWhenItChangesNext(t *testing.T) {
	s := office()
	st := s.StateAt(at("2027-03-03 11:00"), berlin, "en")
	if st.Until == nil || !st.Until.Time.Equal(at("2027-03-03 12:00")) {
		t.Fatalf("until %v", st.Until)
	}
	// Friday evening: closed until Saturday 09:00.
	st = s.StateAt(at("2027-03-05 18:00"), berlin, "en")
	if st.State != engine.HoursClosed || st.Until == nil || !st.Until.Time.Equal(at("2027-03-06 09:00")) {
		t.Fatalf("friday evening %+v", st)
	}
}

func TestHolidaysOfTheScheduleAndOfPublicSetsClose(t *testing.T) {
	s := office()
	s.Holidays = []Holiday{
		{Name: "Company outing", Date: "2027-06-09"},
		{Name: "Christmas break", Date: "2026-12-24", EndDate: "2027-01-01", Yearly: true},
	}
	s.HolidaySets = []string{"de-be"}
	for _, tc := range []struct {
		when, name string
	}{
		{"2027-06-09 10:00", "Company outing"},
		{"2027-12-28 10:00", "Christmas break"}, // yearly, the next year
		{"2028-01-01 10:00", "Christmas break"}, // over New Year
		{"2027-03-08 10:00", "International Women's Day"},
		{"2027-03-26 10:00", "Good Friday"}, // Easter 2027 is 28 March
		{"2027-05-06 10:00", "Ascension Day"},
	} {
		got := s.StateAt(at(tc.when), berlin, "en")
		if got.State != engine.HoursHoliday || got.Holiday != tc.name {
			t.Errorf("%s: %+v, want holiday %q", tc.when, got, tc.name)
		}
	}
	if got := s.StateAt(at("2027-06-10 10:00"), berlin, "de"); got.State != engine.HoursOpen {
		t.Errorf("the day after the outing: %+v", got)
	}
	if got := s.StateAt(at("2027-03-08 10:00"), berlin, "de"); got.Holiday != "Internationaler Frauentag" {
		t.Errorf("German name: %q", got.Holiday)
	}
}

func TestPublicHolidaySetsFollowTheirRules(t *testing.T) {
	has := func(set string, year int, date, name string) {
		t.Helper()
		days, err := SetDates(set, year, "en")
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range days {
			if d.Date == date {
				if d.Name != name {
					t.Errorf("%s %s is %q, want %q", set, date, d.Name, name)
				}
				return
			}
		}
		t.Errorf("%s has no holiday on %s: %v", set, date, days)
	}
	hasNot := func(set string, year int, date string) {
		t.Helper()
		days, _ := SetDates(set, year, "en")
		for _, d := range days {
			if d.Date == date {
				t.Errorf("%s has %s on %s", set, d.Name, date)
			}
		}
	}
	has("de", 2026, "2026-04-03", "Good Friday") // Easter 2026: 5 April
	has("de", 2026, "2026-05-25", "Whit Monday")
	has("de-by", 2026, "2026-06-04", "Corpus Christi")
	hasNot("de-be", 2026, "2026-06-04")
	has("de-sn", 2026, "2026-11-18", "Day of Repentance and Prayer") // the Wednesday before 23 November
	has("de-sn", 2027, "2027-11-17", "Day of Repentance and Prayer")
	has("de-ni", 2018, "2018-10-31", "Reformation Day")
	hasNot("de-ni", 2016, "2016-10-31")
	has("de-ni", 2017, "2017-10-31", "Reformation Day (500th anniversary)")
	has("de-th", 2026, "2026-09-20", "World Children's Day")
	has("us", 2026, "2026-11-26", "Thanksgiving Day")  // the fourth Thursday
	has("us", 2026, "2026-07-03", "Independence Day")  // 4 July is a Saturday
	has("us", 2026, "2026-05-25", "Memorial Day")      // the last Monday of May
	has("gb-eaw", 2027, "2027-12-27", "Christmas Day") // 25 December 2027 is a Saturday
	has("gb-eaw", 2027, "2027-12-28", "Boxing Day")    // and 26 a Sunday
	has("gb-eaw", 2022, "2022-12-27", "Christmas Day") // 25 a Sunday, 26 is Boxing Day
	has("nl", 2025, "2025-04-26", "King's Day")        // 27 April 2025 is a Sunday
	has("ie", 2027, "2027-02-01", "St. Brigid's Day")  // the first Monday of February
	has("ie", 2030, "2030-02-01", "St. Brigid's Day")  // 1 February is a Friday
	hasNot("ie", 2030, "2030-02-04")
	hasNot("ie", 2022, "2022-02-07")
	has("dk", 2023, "2023-05-05", "Great Prayer Day") // abolished from 2024
	hasNot("dk", 2024, "2024-04-26")
	has("pl", 2025, "2025-12-24", "Christmas Eve")
	hasNot("pl", 2024, "2024-12-24")
	// 1 January 2022 is a Saturday: the day off is 31 December 2021, in
	// the year it falls in, and the office is closed then.
	has("us", 2021, "2021-12-31", "New Year's Day")
	hasNot("us", 2022, "2021-12-31")
	us := Schedule{HolidaySets: []string{"us"}, Hours: []Range{{Day: "friday", Start: "00:00", End: "24:00"}}}
	if st := us.HoursAt(time.Date(2021, 12, 31, 12, 0, 0, 0, time.UTC), time.UTC); st != engine.HoursHoliday {
		t.Errorf("31 December 2021 in the United States: %s", st)
	}
	if _, err := SetDates("xx", 2026, "en"); !errors.Is(err, ErrSetNotFound) {
		t.Errorf("unknown set: %v", err)
	}
}

func TestEverySetHasASourceAndEveryGermanStateIsThere(t *testing.T) {
	m, err := loadSets()
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range []string{"bw", "by", "be", "bb", "hb", "hh", "he", "mv", "ni", "nw", "rp", "sl", "sn", "st", "sh", "th"} {
		s, ok := m["de-"+st]
		if !ok {
			t.Errorf("no set for the German state %s", st)
			continue
		}
		if !slices.Contains(s.Include, "de") || len(s.Sources) == 0 {
			t.Errorf("de-%s: includes %v, sources %v", st, s.Include, s.Sources)
		}
		// Every state keeps the national days.
		days, _ := SetDates("de-"+st, 2026, "de")
		if len(days) < 9 {
			t.Errorf("de-%s has %d holidays in 2026", st, len(days))
		}
	}
}

// Every country a server can be in has a nationwide set, which new office
// hours start with (#2672).
func TestEveryCountryAServerCanBeInHasPublicHolidays(t *testing.T) {
	for _, country := range numbering.Countries() {
		s, ok := GetSet(strings.ToLower(country))
		if !ok || s.Country != country || s.Region != "" {
			t.Errorf("%s has no nationwide holiday set", country)
			continue
		}
		if days, _ := SetDates(s.ID, 2026, "en"); len(days) < 6 {
			t.Errorf("%s has %d holidays in 2026", country, len(days))
		}
	}
}

// The days of the sets as the official lists print them, movable feasts and
// moved days included.
func TestHolidaySetsMatchTheOfficialLists(t *testing.T) {
	for _, tc := range []struct {
		set  string
		year int
		want string
	}{
		// emploi.belgique.be
		{"be", 2027, "01-01 03-29 05-01 05-06 05-17 07-21 08-15 11-01 11-11 12-25"},
		// zákon č. 245/2000 Sb.
		{"cz", 2027, "01-01 03-26 03-29 05-01 05-08 07-05 07-06 09-28 10-28 11-17 12-24 12-25 12-26"},
		// Finansministeriet, CIR1H nr 9594 af 18/06/2026
		{"dk", 2027, "01-01 03-25 03-26 03-28 03-29 05-06 05-16 05-17 12-25 12-26"},
		// BOE-A-2025-21667, the days with a star in every column, and
		// 1 November and 6 December, which are Sundays in 2026
		{"es", 2026, "01-01 01-06 04-03 05-01 08-15 10-12 11-01 12-06 12-08 12-25"},
		// Organisation of Working Time Act 1997
		{"ie", 2026, "01-01 02-02 03-17 04-06 05-04 06-01 08-03 10-26 12-25 12-26"},
		// Arbeitsgesetz LR 822.10, Art. 18
		{"li", 2026, "01-01 01-06 04-06 05-01 05-14 05-25 06-04 08-15 09-08 11-01 12-08 12-25 12-26"},
		// Dz.U. 2025 poz. 296
		{"pl", 2026, "01-01 01-06 04-05 04-06 05-01 05-03 05-24 06-04 08-15 11-01 11-11 12-24 12-25 12-26"},
		// gov.uk/bank-holidays.json, without the one-off holidays
		{"gb-sct", 2023, "01-02 01-03 04-07 05-01 05-29 08-07 11-30 12-25 12-26"},
		{"gb-sct", 2026, "01-01 01-02 04-03 05-04 05-25 08-03 11-30 12-25 12-28"},
		{"gb-sct", 2028, "01-03 01-04 04-14 05-01 05-29 08-07 11-30 12-25 12-26"},
		{"gb-nir", 2026, "01-01 03-17 04-03 04-06 05-04 05-25 07-13 08-31 12-25 12-28"},
		{"gb-nir", 2027, "01-01 03-17 03-26 03-29 05-03 05-31 07-12 08-30 12-27 12-28"},
		{"gb-eaw", 2027, "01-01 03-26 03-29 05-03 05-31 08-30 12-27 12-28"},
		// what every part of the kingdom keeps
		{"gb", 2026, "01-01 04-03 05-04 05-25 12-25 12-28"},
	} {
		days, err := SetDates(tc.set, tc.year, "en")
		if err != nil {
			t.Error(err)
			continue
		}
		var got []string
		for _, d := range days {
			got = append(got, d.Date[5:])
		}
		if s := strings.Join(got, " "); s != tc.want {
			t.Errorf("%s %d:\n got %s\nwant %s", tc.set, tc.year, s, tc.want)
		}
	}
}

func TestAnOverrideHoldsUntilItEnds(t *testing.T) {
	s := office()
	until := httpx.TimeOf(at("2027-03-03 10:00"))
	s.Override = &Override{State: engine.HoursClosed, Until: &until}
	if got := s.StateAt(at("2027-03-03 09:00"), berlin, "en"); got.State != engine.HoursClosed || got.Reason != "override" ||
		got.Until == nil || !got.Until.Time.Equal(until.Time) {
		t.Fatalf("during the override: %+v", got)
	}
	if got := s.HoursAt(at("2027-03-03 10:00"), berlin); got != engine.HoursOpen {
		t.Fatalf("after the override: %s", got)
	}
	s.Override = &Override{State: engine.HoursOpen}
	if got := s.HoursAt(at("2027-03-07 03:00"), berlin); got != engine.HoursOpen {
		t.Fatalf("open by hand on a Sunday night: %s", got)
	}
}

// OpenBetween sees an open minute between two moments by the rules and the
// override: a break, a holiday and the night are not open, and an override
// counts only from when it was set (an SMS number's auto reply, #517).
func TestOpenBetweenFindsAnOpenMinute(t *testing.T) {
	s := office()
	s.Holidays = []Holiday{{Name: "Company outing", Date: "2027-03-04"}}
	for _, tc := range []struct {
		from, to string
		want     bool
	}{
		{"2027-03-02 18:00", "2027-03-03 07:59", false}, // the night
		{"2027-03-02 18:00", "2027-03-03 08:01", true},  // Wednesday's first minute
		{"2027-03-03 12:00", "2027-03-03 12:30", false}, // the break
		{"2027-03-03 17:30", "2027-03-05 07:00", false}, // over the outing
		{"2027-03-05 17:30", "2027-03-06 09:05", true},  // Saturday morning
		{"2027-03-06 12:00", "2027-03-08 07:00", false}, // the weekend
		{"2027-03-03 09:00", "2027-03-03 08:00", false}, // backwards
	} {
		if got := s.OpenBetween(at(tc.from), at(tc.to), berlin); got != tc.want {
			t.Errorf("%s to %s: %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
	// Hours that are never open count as open after MaxOpenWalk.
	never, from := Schedule{Name: "Never"}, at("2027-03-06 12:00")
	if never.OpenBetween(from, from.Add(MaxOpenWalk), berlin) || !never.OpenBetween(from, from.Add(MaxOpenWalk+time.Minute), berlin) {
		t.Error("MaxOpenWalk does not hold")
	}
	// Closed by hand over Wednesday's hours, set on Tuesday evening.
	set := httpx.TimeOf(at("2027-03-02 19:00"))
	s.Override = &Override{State: engine.HoursClosed, SetAt: set}
	if s.OpenBetween(at("2027-03-02 18:00"), at("2027-03-03 18:00"), berlin) {
		t.Error("open while closed by hand")
	}
	// Set on Wednesday at noon: the morning counts by the rules.
	s.Override.SetAt = httpx.TimeOf(at("2027-03-03 12:00"))
	if !s.OpenBetween(at("2027-03-02 18:00"), at("2027-03-03 18:00"), berlin) {
		t.Error("the morning before the override is not open")
	}
	// Open by hand on Sunday night, until 03:30.
	until := httpx.TimeOf(at("2027-03-07 03:30"))
	s.Override = &Override{State: engine.HoursOpen, SetAt: httpx.TimeOf(at("2027-03-07 03:00")), Until: &until}
	if !s.OpenBetween(at("2027-03-07 02:00"), at("2027-03-07 04:00"), berlin) ||
		s.OpenBetween(at("2027-03-07 03:30"), at("2027-03-07 06:00"), berlin) {
		t.Error("the open override is not seen in its time alone")
	}
}

func TestRangesAndHolidaysAreChecked(t *testing.T) {
	for _, rs := range [][]Range{
		{{Day: "someday", Start: "08:00", End: "09:00"}},
		{{Day: "monday", Start: "09:00", End: "08:00"}},
		{{Day: "monday", Start: "8:00", End: "09:00"}},
		{{Day: "monday", Start: "24:00", End: "24:00"}},
		{{Day: "monday", Start: "08:00", End: "12:00"}, {Day: "monday", Start: "11:00", End: "13:00"}},
	} {
		if _, err := checkRanges(rs); !errors.Is(err, ErrRangeInvalid) {
			t.Errorf("%v: %v", rs, err)
		}
	}
	got, err := checkRanges([]Range{{Day: "Tuesday", Start: "13:00", End: "24:00"}, {Day: "monday", Start: "08:00", End: "12:00"}})
	if err != nil || got[0].Day != "monday" || got[1].Day != "tuesday" {
		t.Fatalf("%v %v", got, err)
	}
	for _, hs := range [][]Holiday{
		{{Name: "", Date: "2027-01-01"}},
		{{Name: "x", Date: "2027-13-01"}},
		{{Name: "x", Date: "2027-02-01", EndDate: "2027-01-01"}},
	} {
		if _, err := checkHolidays(hs); !errors.Is(err, ErrHolidayInvalid) {
			t.Errorf("%v: %v", hs, err)
		}
	}
}

// The store, on SQLite and on PostgreSQL when the test has one.

func TestTheStoreKeepsSchedulesAndAnswersTheEngine(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		dept, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		s := New(db)
		now := at("2027-03-03 09:00")
		s.now = func() time.Time { return now }
		x := office()
		x.DepartmentID, x.TimeZone, x.Code, x.DepartmentHours = dept, "Europe/Berlin", "1", true
		x.HolidaySets = []string{"de-by", "de-by"}
		x.OpenDays = []OpenDay{{Name: "Advent Sunday", Date: "2026-12-20", Hours: hoursOf("10:00", "14:00")}}
		var id int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			id, err = s.Create(ctx, tx, x)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		got, err := Get(ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != "Office" || len(got.Hours) != 6 || len(got.Breaks) != 5 || len(got.HolidaySets) != 1 || !got.DepartmentHours {
			t.Fatalf("read back %+v", got)
		}
		state, err := s.HoursState(ctx, idText(id), now)
		if err != nil || state != engine.HoursOpen {
			t.Fatalf("engine: %s %v", state, err)
		}
		if state, err = s.HoursState(ctx, idText(id), at("2026-12-20 10:00")); err != nil || state != engine.HoursOpen {
			t.Fatalf("engine on the open day: %s %v", state, err)
		}
		got.OpenDays[0].Hours[0].End = "12:00"
		if err := db.InTx(ctx, func(tx *store.Tx) error { return s.Update(ctx, tx, got) }); err != nil {
			t.Fatal(err)
		}
		s.Invalidate()
		if state, _ = s.HoursState(ctx, idText(id), at("2026-12-20 12:00")); state != engine.HoursClosed {
			t.Fatalf("engine after the open day changed: %s", state)
		}
		// A second schedule with the same code is refused; one that
		// takes the department's hours takes them from the first.
		y := office()
		y.DepartmentID, y.Name, y.Code = dept, "Support", "1"
		if err := db.InTx(ctx, func(tx *store.Tx) error { _, err := s.Create(ctx, tx, y); return err }); !errors.Is(err, ErrCodeTaken) {
			t.Fatalf("same code: %v", err)
		}
		y.Code, y.DepartmentHours = "2", true
		if err := db.InTx(ctx, func(tx *store.Tx) error { _, err := s.Create(ctx, tx, y); return err }); err != nil {
			t.Fatal(err)
		}
		if got, _ := Get(ctx, db, id); got.DepartmentHours {
			t.Fatal("two schedules are the department's hours")
		}
		// Closed by hand: the engine sees it after the change.
		until := now.Add(time.Hour)
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			return s.SetOverride(ctx, tx, id, engine.HoursClosed, &until, "e2e_owner")
		}); err != nil {
			t.Fatal(err)
		}
		if state, _ := s.HoursState(ctx, idText(id), now); state != engine.HoursOpen {
			t.Fatalf("the cache was read again before Invalidate: %s", state)
		}
		s.Invalidate()
		if state, _ := s.HoursState(ctx, idText(id), now); state != engine.HoursClosed {
			t.Fatalf("closed by hand: %s", state)
		}
		if state, _ := s.HoursState(ctx, idText(id), until); state != engine.HoursOpen {
			t.Fatalf("after the override ended: %s", state)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			return s.SetOverride(ctx, tx, id, "lunch", nil, "e2e_owner")
		}); !errors.Is(err, ErrOverrideInvalid) {
			t.Fatalf("a state that is none: %v", err)
		}
		// A DID that uses it keeps it from being deleted.
		if _, err := db.Exec(ctx, `INSERT INTO trunks (name, created_at, updated_at) VALUES ('T', ?, ?)`,
			store.TimeValue(now), store.TimeValue(now)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO dids (number, trunk_id, department_id, name, schedule_id, created_at, updated_at)
			VALUES ('+493023125100', (SELECT MAX(id) FROM trunks), ?, 'Main line', ?, ?, ?)`, dept, idText(id), store.TimeValue(now), store.TimeValue(now)); err != nil {
			t.Fatal(err)
		}
		uses, err := Uses(ctx, db, id)
		if err != nil || len(uses) != 1 || uses[0].Kind != UseDID || uses[0].Name != "Main line" {
			t.Fatalf("uses %+v %v", uses, err)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return s.Delete(ctx, tx, id) }); !errors.Is(err, ErrInUse) {
			t.Fatalf("delete in use: %v", err)
		}
	})
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

// The clock on the wall decides on the days it changes, in the zone of the
// department and not of the server, and a holiday starts at its midnight.
func TestHoursAndHolidaysGoByTheWallClockOfTheDepartment(t *testing.T) {
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	s := Schedule{Name: "Always", Holidays: []Holiday{{Name: "Outing", Date: "2027-06-09", Prompt: "announcement.7"}}}
	for _, d := range Days {
		s.Hours = append(s.Hours, Range{Day: d, Start: "08:00", End: "17:00"})
	}
	utc := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, tc := range []struct {
		when string
		loc  *time.Location
		want engine.HoursState
	}{
		// 28 March 2027: Berlin goes from UTC+1 to UTC+2 at 01:00 UTC
		{"2027-03-28T05:59:59Z", berlin, engine.HoursClosed}, {"2027-03-28T06:00:00Z", berlin, engine.HoursOpen},
		{"2027-03-28T14:59:59Z", berlin, engine.HoursOpen}, {"2027-03-28T15:00:00Z", berlin, engine.HoursClosed},
		// 31 October 2027: back to UTC+1
		{"2027-10-31T06:59:59Z", berlin, engine.HoursClosed}, {"2027-10-31T07:00:00Z", berlin, engine.HoursOpen},
		{"2027-10-31T16:00:00Z", berlin, engine.HoursClosed},
		// 9 June starts at 22:00 UTC the day before in Berlin, at 04:00
		// UTC in New York
		{"2027-06-08T21:59:59Z", berlin, engine.HoursClosed}, {"2027-06-08T22:00:00Z", berlin, engine.HoursHoliday},
		{"2027-06-09T21:59:59Z", berlin, engine.HoursHoliday}, {"2027-06-09T22:00:00Z", berlin, engine.HoursClosed},
		{"2027-06-09T03:59:59Z", newYork, engine.HoursClosed}, {"2027-06-09T04:00:00Z", newYork, engine.HoursHoliday},
	} {
		at := utc(tc.when)
		if got := s.HoursAt(at, tc.loc); got != tc.want {
			t.Errorf("%s in %s: %s, want %s", tc.when, tc.loc, got, tc.want)
		}
		if got := s.HolidayPromptAt(at, tc.loc) != ""; got != (tc.want == engine.HoursHoliday) {
			t.Errorf("%s in %s: the holiday's announcement plays: %v", tc.when, tc.loc, got)
		}
	}
}
