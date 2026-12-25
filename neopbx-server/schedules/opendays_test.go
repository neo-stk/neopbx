package schedules

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

func hoursOf(pairs ...string) []DayRange {
	var out []DayRange
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, DayRange{Start: pairs[i], End: pairs[i+1]})
	}
	return out
}

// An open day decides alone (#3189): neither the weekly hours nor a break nor
// a holiday of its date counts, and only opening or closing by hand goes
// before it.
func TestAnOpenDayGoesByItsOwnHoursAlone(t *testing.T) {
	s := office()
	s.Holidays = []Holiday{{Name: "Christmas break", Date: "2026-12-24", EndDate: "2026-12-31", Yearly: true, Prompt: "announcement.7"}}
	s.HolidaySets = []string{"de"}
	s.OpenDays = []OpenDay{
		{Name: "Advent Sunday", Date: "2026-12-20", Hours: hoursOf("09:00", "11:00", "13:00", "14:00")},
		{Name: "Inventory", Date: "2026-12-28", EndDate: "2026-12-29", Hours: hoursOf("10:00", "14:00")},
		{Name: "Long evening", Date: "2026-12-16", Hours: hoursOf("10:00", "24:00")},
	}
	for _, tc := range []struct {
		when string
		want engine.HoursState
		day  string
	}{
		{"2026-12-20 08:59", engine.HoursClosed, "Advent Sunday"}, // a Sunday
		{"2026-12-20 09:00", engine.HoursOpen, "Advent Sunday"},
		{"2026-12-20 11:00", engine.HoursClosed, "Advent Sunday"},
		{"2026-12-20 13:59", engine.HoursOpen, "Advent Sunday"},
		{"2026-12-20 14:00", engine.HoursClosed, "Advent Sunday"},
		{"2026-12-27 10:00", engine.HoursHoliday, ""},
		{"2026-12-28 09:59", engine.HoursClosed, "Inventory"}, // Monday, in the holidays
		{"2026-12-28 12:10", engine.HoursOpen, "Inventory"},   // the weekly break
		{"2026-12-29 13:59", engine.HoursOpen, "Inventory"},
		{"2026-12-29 14:00", engine.HoursClosed, "Inventory"},
		{"2026-12-30 10:00", engine.HoursHoliday, ""},
		{"2026-12-16 08:30", engine.HoursClosed, "Long evening"}, // Wednesday, open by the week
		{"2026-12-16 23:59", engine.HoursOpen, "Long evening"},
		{"2026-12-17 00:00", engine.HoursClosed, ""},
		{"2026-12-17 08:30", engine.HoursOpen, ""},
	} {
		st := s.StateAt(at(tc.when), berlin, "en")
		if st.State != tc.want || st.OpenDay != tc.day || s.HoursAt(at(tc.when), berlin) != tc.want {
			t.Errorf("%s: %+v and the engine %s, want %s on %q", tc.when, st, s.HoursAt(at(tc.when), berlin), tc.want, tc.day)
		}
		if plays := s.HolidayPromptAt(at(tc.when), berlin) != ""; plays != (tc.want == engine.HoursHoliday) {
			t.Errorf("%s: the holiday's announcement plays: %v", tc.when, plays)
		}
	}
	s.Override = &Override{State: engine.HoursClosed}
	if st := s.StateAt(at("2026-12-20 09:30"), berlin, "en"); st.State != engine.HoursClosed || st.OpenDay != "" {
		t.Errorf("closed by hand on an open day: %+v", st)
	}
	s.Override = &Override{State: engine.HoursOpen}
	if got := s.HoursAt(at("2026-12-20 20:00"), berlin); got != engine.HoursOpen {
		t.Errorf("open by hand after an open day: %s", got)
	}
}

func TestTheNextChangeSeesOpenDays(t *testing.T) {
	s := office()
	s.OpenDays = []OpenDay{{Name: "Advent Sunday", Date: "2026-12-20", Hours: hoursOf("10:00", "14:00")}}
	until := httpx.TimeOf(at("2026-12-20 12:00"))
	for _, tc := range []struct {
		when, until string
		next        engine.HoursState
		override    *Override
	}{
		{"2026-12-19 13:00", "2026-12-20 10:00", engine.HoursOpen, nil}, // after the Saturday's hours
		{"2026-12-20 11:00", "2026-12-20 14:00", engine.HoursClosed, nil},
		{"2026-12-20 15:00", "2026-12-21 08:00", engine.HoursOpen, nil}, // not midnight, when the open day ends
		{"2026-12-20 08:00", "2026-12-20 12:00", engine.HoursOpen, &Override{State: engine.HoursClosed, Until: &until}},
	} {
		s.Override = tc.override
		st := s.StateAt(at(tc.when), berlin, "en")
		if st.Until == nil || !st.Until.Time.Equal(at(tc.until)) || st.Next != tc.next {
			t.Errorf("%s: until %v, then %q, want %s, then %s", tc.when, st.Until, st.Next, tc.until, tc.next)
		}
	}
	s.Override = nil
	s.Holidays = []Holiday{{Name: "Outing", Date: "2026-12-22"}}
	if st := s.StateAt(at("2026-12-21 18:00"), berlin, "en"); !st.Until.Time.Equal(at("2026-12-22 00:00")) || st.Next != engine.HoursHoliday {
		t.Errorf("the evening before a holiday: until %v, then %q", st.Until, st.Next)
	}
	never := Schedule{Name: "Never"}
	if st := never.StateAt(at("2026-12-21 18:00"), berlin, "en"); st.Until != nil || st.Next != "" {
		t.Errorf("nothing changes: %+v", st)
	}
}

// A yearly run over New Year counts at both ends of every year, and the days
// begin and end at the midnight of the department.
func TestOpenDaysAtTheChangeOfTheYearAndOfTheClock(t *testing.T) {
	s := Schedule{Name: "Shop", Holidays: []Holiday{{Name: "Break", Date: "2026-12-24", EndDate: "2027-01-06", Yearly: true}},
		OpenDays: []OpenDay{
			{Name: "Sales", Date: "2026-12-30", EndDate: "2027-01-02", Yearly: true, Hours: hoursOf("10:00", "24:00")},
			{Name: "Clock forward", Date: "2027-03-28", Hours: hoursOf("08:00", "12:00")},
			{Name: "Clock back", Date: "2027-10-31", Hours: hoursOf("00:00", "03:00")},
		}}
	utc := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, tc := range []struct {
		when string
		want engine.HoursState
	}{
		{"2026-12-29T22:59:59Z", engine.HoursHoliday}, {"2026-12-29T23:00:00Z", engine.HoursClosed},
		{"2026-12-31T22:59:59Z", engine.HoursOpen}, {"2026-12-31T23:00:00Z", engine.HoursClosed}, // midnight at New Year
		{"2027-01-01T09:00:00Z", engine.HoursOpen}, {"2027-01-02T22:59:59Z", engine.HoursOpen},
		{"2027-01-02T23:00:00Z", engine.HoursHoliday},
		{"2029-01-01T09:00:00Z", engine.HoursOpen}, {"2029-12-31T12:00:00Z", engine.HoursOpen},
		// 28 March: UTC+2 from 01:00 UTC on; 31 October: 02:00 to 03:00
		// comes twice, and both count
		{"2027-03-28T05:59:59Z", engine.HoursClosed}, {"2027-03-28T06:00:00Z", engine.HoursOpen},
		{"2027-03-28T09:59:59Z", engine.HoursOpen}, {"2027-03-28T10:00:00Z", engine.HoursClosed},
		{"2027-10-30T22:00:00Z", engine.HoursOpen}, {"2027-10-31T01:59:59Z", engine.HoursOpen},
		{"2027-10-31T02:00:00Z", engine.HoursClosed},
	} {
		if got := s.HoursAt(utc(tc.when), berlin); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.when, got, tc.want)
		}
	}
	// The holidays of a year leave the open days out, at both ends.
	var dates []string
	for _, d := range s.Calendar(2027, "en") {
		dates = append(dates, d.Date[5:])
	}
	if want := []string{"01-03", "01-04", "01-05", "01-06", "12-24", "12-25", "12-26", "12-27", "12-28", "12-29"}; !slices.Equal(dates, want) {
		t.Errorf("holidays of 2027 %v, want %v", dates, want)
	}
	if !s.OpenBetween(utc("2026-12-31T08:00:00Z"), utc("2026-12-31T09:05:00Z"), berlin) ||
		s.OpenBetween(utc("2026-12-29T00:00:00Z"), utc("2026-12-30T08:59:00Z"), berlin) {
		t.Error("OpenBetween does not go by the open days")
	}
}

func TestOpenDaysAreChecked(t *testing.T) {
	day := func(name, date, end string, yearly bool) OpenDay {
		return OpenDay{Name: name, Date: date, EndDate: end, Yearly: yearly, Hours: hoursOf("09:00", "14:00")}
	}
	for _, d := range []OpenDay{
		{Name: "No hours", Date: "2026-12-19"},
		{Name: "Backwards", Date: "2026-12-19", Hours: hoursOf("14:00", "09:00")},
		{Name: "Overlap", Date: "2026-12-19", Hours: hoursOf("09:00", "14:00", "13:00", "15:00")},
		{Name: "Bad time", Date: "2026-12-19", Hours: hoursOf("9:00", "14:00")},
		day("", "2026-12-19", "", false), day("Bad date", "19.12.2026", "", false), day("Ends before", "2026-12-19", "2026-12-18", false),
	} {
		if _, err := checkOpenDays([]OpenDay{d}); !errors.Is(err, ErrOpenDayInvalid) {
			t.Errorf("%+v: %v", d, err)
		}
	}
	got, err := checkOpenDays([]OpenDay{
		{Name: " Second ", Date: "2026-12-19", EndDate: "2026-12-19", Hours: hoursOf("13:00", "24:00", "09:00", "11:00")},
		day("First", "2026-12-12", "", false), day("Next year", "2027-12-19", "", false),
	})
	if err != nil || got[0].Name != "First" || got[1].Name != "Second" || got[1].EndDate != "" || got[1].Hours[0].Start != "09:00" {
		t.Fatalf("%+v %v", got, err)
	}
	for _, tc := range []struct {
		a, b OpenDay
		on   string // "" when both may stay
	}{
		{day("a", "2026-12-19", "", false), day("b", "2026-12-19", "", false), "2026-12-19"},
		{day("a", "2026-12-14", "2026-12-20", false), day("b", "2026-12-19", "2026-12-24", false), "2026-12-19"},
		{day("a", "2026-12-19", "", false), day("b", "2026-12-20", "", false), ""},
		{day("a", "2020-12-19", "", true), day("b", "2026-12-19", "", false), "2026-12-19"},
		{day("a", "2020-12-19", "", false), day("b", "2026-12-19", "", true), "2020-12-19"}, // yearly counts in every year
		{day("a", "2020-12-30", "2021-01-02", true), day("b", "2027-01-01", "", false), "2027-01-01"},
		{day("a", "2020-12-30", "2021-01-02", true), day("b", "2026-01-02", "2026-01-03", true), "2027-01-02"},
		{day("a", "2020-12-30", "2021-01-02", true), day("b", "2026-01-03", "", true), ""},
		{day("a", "2024-02-29", "", true), day("b", "2025-03-01", "", true), "2025-03-01"}, // 29 February is 1 March there
	} {
		_, err := checkOpenDays([]OpenDay{tc.a, tc.b})
		var meet *OpenDaysMeet
		switch {
		case tc.on == "" && err != nil:
			t.Errorf("%+v and %+v: %v", tc.a, tc.b, err)
		case tc.on != "" && (!errors.As(err, &meet) || !errors.Is(err, ErrOpenDayTwice) || meet.Date.Format(dateLayout) != tc.on || meet.Name == meet.Other):
			t.Errorf("%+v and %+v: %v %+v, want %s", tc.a, tc.b, err, meet, tc.on)
		}
	}
}
