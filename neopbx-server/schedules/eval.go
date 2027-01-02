package schedules

import (
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// State is a schedule's state at a moment, as the API answers it.
type State struct {
	State engine.HoursState `json:"state"`
	// Reason says why: "hours", "break", "holiday", "override" or
	// "closed" (outside every range).
	Reason string `json:"reason"`
	// Holiday is the holiday's name on a holiday.
	Holiday string `json:"holiday"`
	// OpenDay is the name of the open day whose hours decide, while they
	// are open and while they are not; "" on any other day.
	OpenDay string `json:"open_day"`
	// Until is when the state changes next, within eight days; nil when
	// it does not.
	Until *httpx.Time `json:"until"`
	// Next is the state from Until on; "" when Until is nil.
	Next     engine.HoursState `json:"next"`
	TimeZone string            `json:"time_zone"`
}

var rePrompt = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)

var reClock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$|^24:00$`)

// minuteOf reads "HH:MM" into minutes after midnight.
func minuteOf(s string) int {
	return int(s[0]-'0')*600 + int(s[1]-'0')*60 + int(s[3]-'0')*10 + int(s[4]-'0')
}

// checkRanges checks ranges and puts them in order: a known day, Start
// before End, no two ranges of a day overlapping.
func checkRanges(rs []Range) ([]Range, error) {
	if len(rs) > 7*12 {
		return nil, ErrRangeInvalid
	}
	out := make([]Range, len(rs))
	copy(out, rs)
	for i := range out {
		r := &out[i]
		r.Day = strings.ToLower(strings.TrimSpace(r.Day))
		if _, ok := dayOf[r.Day]; !ok || !reClock.MatchString(r.Start) || !reClock.MatchString(r.End) ||
			r.Start == "24:00" || minuteOf(r.Start) >= minuteOf(r.End) {
			return nil, ErrRangeInvalid
		}
	}
	order := map[string]int{}
	for i, d := range Days {
		order[d] = i
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Day != out[j].Day {
			return order[out[i].Day] < order[out[j].Day]
		}
		return out[i].Start < out[j].Start
	})
	for i := 1; i < len(out); i++ {
		if out[i].Day == out[i-1].Day && minuteOf(out[i].Start) < minuteOf(out[i-1].End) {
			return nil, ErrRangeInvalid
		}
	}
	return out, nil
}

// checkHolidays checks the schedule's own holidays.
func checkHolidays(hs []Holiday) ([]Holiday, error) {
	if len(hs) > 500 {
		return nil, ErrHolidayInvalid
	}
	out := make([]Holiday, len(hs))
	copy(out, hs)
	for i := range out {
		h := &out[i]
		h.Name = strings.TrimSpace(h.Name)
		if h.Name == "" || utf8.RuneCountInString(h.Name) > 100 {
			return nil, ErrHolidayInvalid
		}
		if h.Prompt != "" && !rePrompt.MatchString(h.Prompt) {
			return nil, ErrHolidayInvalid
		}
		start, err := time.Parse(dateLayout, h.Date)
		if err != nil {
			return nil, ErrHolidayInvalid
		}
		if h.EndDate != "" {
			end, err := time.Parse(dateLayout, h.EndDate)
			if err != nil || end.Before(start) || end.Sub(start) > 366*24*time.Hour {
				return nil, ErrHolidayInvalid
			}
			if h.EndDate == h.Date {
				h.EndDate = ""
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

// run is the days a holiday or an open day covers, from start to end, both
// midnight UTC of a local date.
type run struct {
	start, end time.Time
	yearly     bool
}

// runOf reads the dates of a holiday or an open day; ok is false when they
// do not read.
func runOf(date, endDate string, yearly bool) (r run, ok bool) {
	start, err := time.Parse(dateLayout, date)
	if err != nil {
		return run{}, false
	}
	r = run{start: start, end: start, yearly: yearly}
	if endDate != "" {
		if e, err := time.Parse(dateLayout, endDate); err == nil {
			r.end = e
		}
	}
	return r, true
}

// in is the run that starts in a year: a yearly one has the same months
// and days every year, however many days lie between them. In a year
// without 29 February a run that starts on it starts on 1 March, and one
// that ends on it ends on 28 February.
func (r run) in(year int) run {
	if !r.yearly {
		return r
	}
	s := time.Date(year, r.start.Month(), r.start.Day(), 0, 0, 0, 0, time.UTC)
	if r.end.Equal(r.start) {
		return run{start: s, end: s}
	}
	e := time.Date(year+r.end.Year()-r.start.Year(), r.end.Month(), r.end.Day(), 0, 0, 0, 0, time.UTC)
	if e.Month() != r.end.Month() {
		e = e.AddDate(0, 0, -1)
	}
	return run{start: s, end: e}
}

// covers reports whether a run has a day (midnight UTC of the local date).
func (r run) covers(day time.Time) bool {
	// The run of the day's year, or the one that started the year before
	// and goes on over New Year.
	for _, y := range []int{day.Year(), day.Year() - 1} {
		if d := r.in(y); !day.Before(d.start) && !day.After(d.end) {
			return true
		}
	}
	return false
}

// meets returns the first day two runs share, if there is one. Two yearly
// ones are looked at over six years, which have a leap year among them.
func (r run) meets(o run) (time.Time, bool) {
	from := max(r.start.Year(), o.start.Year())
	to := from + 5
	switch {
	case !r.yearly:
		from, to = r.start.Year()-1, r.end.Year()
	case !o.yearly:
		from, to = o.start.Year()-1, o.end.Year()
	}
	for a := from; a <= to; a++ {
		for b := from; b <= to; b++ {
			x, y := r.in(a), o.in(b)
			first, last := x.start, x.end
			if y.start.After(first) {
				first = y.start
			}
			if y.end.Before(last) {
				last = y.end
			}
			if !first.After(last) {
				return first, true
			}
		}
	}
	return time.Time{}, false
}

// onDay reports whether a holiday covers a day.
func (h Holiday) onDay(day time.Time) bool {
	r, ok := runOf(h.Date, h.EndDate, h.Yearly)
	return ok && r.covers(day)
}

// maxOpenDays is how many open days a schedule takes.
const maxOpenDays = 200

// checkOpenDays checks the open days and puts them and their hours in
// order: a name, dates as a holiday's, one stretch of hours at least and
// none that overlap, and no two open days on one date.
func checkOpenDays(ds []OpenDay) ([]OpenDay, error) {
	if len(ds) > maxOpenDays {
		return nil, ErrOpenDayInvalid
	}
	out := make([]OpenDay, len(ds))
	copy(out, ds)
	runs := make([]run, len(ds))
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	for i := range out {
		d := &out[i]
		// Name and dates follow the rules of a holiday
		h, err := checkHolidays([]Holiday{{Name: d.Name, Date: d.Date, EndDate: d.EndDate}})
		if err != nil {
			return nil, ErrOpenDayInvalid
		}
		d.Name, d.EndDate = h[0].Name, h[0].EndDate
		if len(d.Hours) == 0 || len(d.Hours) > 12 {
			return nil, ErrOpenDayInvalid
		}
		// The rules of a weekday's ranges, on any one day
		hours := make([]Range, len(d.Hours))
		for j, r := range d.Hours {
			hours[j] = Range{Day: Days[0], Start: r.Start, End: r.End}
		}
		if hours, err = checkRanges(hours); err != nil {
			return nil, ErrOpenDayInvalid
		}
		d.Hours = make([]DayRange, len(hours))
		for j, r := range hours {
			d.Hours[j] = DayRange{Start: r.Start, End: r.End}
		}
		runs[i], _ = runOf(d.Date, d.EndDate, d.Yearly)
		for j := range i {
			if day, ok := runs[j].meets(runs[i]); ok {
				return nil, &OpenDaysMeet{Name: d.Name, Other: out[j].Name, Date: day}
			}
		}
	}
	return out, nil
}

// openDayOn returns the open day on a local date, if there is one.
func (s *Schedule) openDayOn(day time.Time) (*OpenDay, bool) {
	for i := range s.OpenDays {
		d := &s.OpenDays[i]
		if r, ok := runOf(d.Date, d.EndDate, d.Yearly); ok && r.covers(day) {
			return d, true
		}
	}
	return nil, false
}

// openAt reports whether an open day is open at a minute after midnight.
func (d *OpenDay) openAt(minute int) bool {
	for _, r := range d.Hours {
		if minute >= minuteOf(r.Start) && minute < minuteOf(r.End) {
			return true
		}
	}
	return false
}

// holidayOn returns the name of the holiday on a local date, if there is
// one: the schedule's own first, then its public sets in order.
func (s *Schedule) holidayOn(day time.Time, lang string) (string, bool) {
	for _, h := range s.Holidays {
		if h.onDay(day) {
			return h.Name, true
		}
	}
	for _, id := range s.HolidaySets {
		if h, ok := setHoliday(id, day); ok {
			return NameIn(h.Name, lang), true
		}
	}
	return "", false
}

func inRanges(rs []Range, wd time.Weekday, minute int) bool {
	for _, r := range rs {
		if dayOf[r.Day] == wd && minute >= minuteOf(r.Start) && minute < minuteOf(r.End) {
			return true
		}
	}
	return false
}

// dateOf is the local date of a moment, as midnight UTC.
func dateOf(local time.Time) time.Time {
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

// dayRules is what decides on one local date: an open day, else a holiday,
// else the breaks and the weekly hours. It is read once for a date, however
// many minutes of it are asked about.
type dayRules struct {
	s         *Schedule
	day       time.Time
	open      *OpenDay
	holiday   string
	isHoliday bool
}

// on returns the rules of a local date; d are those read before, which are
// taken again while the date is the same.
func (s *Schedule) on(local time.Time, lang string, d dayRules) dayRules {
	day := dateOf(local)
	if d.s != nil && d.day.Equal(day) {
		return d
	}
	d = dayRules{s: s, day: day}
	var ok bool
	if d.open, ok = s.openDayOn(day); !ok {
		d.holiday, d.isHoliday = s.holidayOn(day, lang)
	}
	return d
}

// at returns the state of a moment of the date, and why.
func (d dayRules) at(local time.Time) (engine.HoursState, string) {
	minute := local.Hour()*60 + local.Minute()
	switch {
	case d.open != nil && d.open.openAt(minute):
		return engine.HoursOpen, "hours"
	case d.open != nil:
		return engine.HoursClosed, "closed"
	case d.isHoliday:
		return engine.HoursHoliday, "holiday"
	case inRanges(d.s.Breaks, local.Weekday(), minute):
		return engine.HoursBreak, "break"
	case inRanges(d.s.Hours, local.Weekday(), minute):
		return engine.HoursOpen, "hours"
	}
	return engine.HoursClosed, "closed"
}

// MaxOpenWalk is how far OpenBetween looks: a longer stretch counts as
// one that had open hours.
const MaxOpenWalk = 31 * 24 * time.Hour

// OpenBetween reports whether the schedule was open at some minute after
// from and before to, minute by minute. The override counts from when it
// was set and the rules before that; an override that was taken back is
// gone, so its time counts by the rules. A stretch longer than
// MaxOpenWalk counts as open.
func (s *Schedule) OpenBetween(from, to time.Time, loc *time.Location) bool {
	if !from.Before(to) {
		return false
	}
	if to.Sub(from) > MaxOpenWalk {
		return true
	}
	if loc == nil {
		loc = time.UTC
	}
	o := s.Override
	if o != nil && o.State == "" {
		o = nil
	}
	var rules dayRules
	for t := from.Truncate(time.Minute).Add(time.Minute); t.Before(to); t = t.Add(time.Minute) {
		if o != nil && !t.Before(o.SetAt.Time) && (o.Until == nil || t.Before(o.Until.Time)) {
			if o.State == engine.HoursOpen {
				return true
			}
			continue
		}
		local := t.In(loc)
		rules = s.on(local, "en", rules)
		if state, _ := rules.at(local); state == engine.HoursOpen {
			return true
		}
	}
	return false
}

// overrideAt returns the override that holds at t, if one does.
func (s *Schedule) overrideAt(t time.Time) (*Override, bool) {
	o := s.Override
	if o == nil || o.State == "" {
		return nil, false
	}
	if o.Until != nil && !t.Before(o.Until.Time) {
		return nil, false
	}
	return o, true
}

// StateAt returns the schedule's state at t in loc: an override that
// holds, else the hours of an open day alone, else a holiday, else a break,
// else the office hours, else closed. A break counts whenever its range
// holds, also outside the hours. Holiday names are in lang where the set
// has them.
func (s *Schedule) StateAt(t time.Time, loc *time.Location, lang string) State {
	if loc == nil {
		loc = time.UTC
	}
	st := State{TimeZone: loc.String()}
	if o, ok := s.overrideAt(t); ok {
		st.State, st.Reason = o.State, "override"
		if o.Until != nil {
			st.Until = httpx.TimeOf(o.Until.Time).Ptr()
			end := o.Until.Time.In(loc)
			st.Next, _ = s.on(end, lang, dayRules{}).at(end)
		}
		return st
	}
	rules := s.on(t.In(loc), lang, dayRules{})
	st.State, st.Reason = rules.at(t.In(loc))
	st.Holiday = rules.holiday
	if rules.open != nil {
		st.OpenDay = rules.open.Name
	}
	// The next change: step through the minutes of the next eight days.
	// Overrides that end later are not looked at: the plain rules hold
	// once the current state ends.
	start := t.In(loc).Truncate(time.Minute)
	for i := 1; i <= 8*24*60; i++ {
		next := start.Add(time.Duration(i) * time.Minute)
		rules = s.on(next, lang, rules)
		if state, _ := rules.at(next); state != st.State || rules.holiday != st.Holiday {
			st.Until, st.Next = httpx.TimeOf(next).Ptr(), state
			break
		}
	}
	return st
}

// HoursAt is the state alone, for the engine.
func (s *Schedule) HoursAt(t time.Time, loc *time.Location) engine.HoursState {
	if o, ok := s.overrideAt(t); ok {
		return o.State
	}
	local := t.In(loc)
	state, _ := s.on(local, "en", dayRules{}).at(local)
	return state
}

// HolidayPromptAt is what the schedule's own holiday plays at a moment, ""
// for none. A holiday set by hand (an override) has no day of its own and
// plays nothing; nor does one of a public set, which a holiday of the
// schedule's own on the same day replaces. An open day is no holiday.
func (s *Schedule) HolidayPromptAt(t time.Time, loc *time.Location) string {
	if _, ok := s.overrideAt(t); ok {
		return ""
	}
	day := dateOf(t.In(loc))
	if _, ok := s.openDayOn(day); ok {
		return ""
	}
	for _, h := range s.Holidays {
		if h.onDay(day) {
			return h.Prompt
		}
	}
	return ""
}

// Calendar lists the holidays of the schedule in a year: its own and
// those of its public sets, by date. A run of days lists each day. A date
// with an open day is no holiday and is left out.
func (s *Schedule) Calendar(year int, lang string) []Date {
	seen := map[string]bool{}
	out := []Date{}
	day := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	for day.Year() == year {
		if _, ok := s.openDayOn(day); ok {
			seen[day.Format(dateLayout)] = true
		}
		for _, h := range s.Holidays {
			if h.onDay(day) {
				k := day.Format(dateLayout)
				if !seen[k] {
					seen[k] = true
					out = append(out, Date{Date: k, Name: h.Name})
				}
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	for _, id := range s.HolidaySets {
		for _, d := range daysOf(id, year) {
			k := d.date.Format(dateLayout)
			if !seen[k] {
				seen[k] = true
				out = append(out, Date{Date: k, Name: NameIn(d.h.Name, lang), Set: id})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}
