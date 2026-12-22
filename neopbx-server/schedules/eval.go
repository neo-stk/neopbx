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
	// Until is when the state changes next, within eight days; nil when
	// it does not.
	Until    *httpx.Time `json:"until"`
	TimeZone string      `json:"time_zone"`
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

// onDay reports whether a holiday covers a day (midnight UTC of the
// local date).
func (h Holiday) onDay(day time.Time) bool {
	start, err := time.Parse(dateLayout, h.Date)
	if err != nil {
		return false
	}
	end := start
	if h.EndDate != "" {
		if e, err := time.Parse(dateLayout, h.EndDate); err == nil {
			end = e
		}
	}
	if !h.Yearly {
		return !day.Before(start) && !day.After(end)
	}
	// A yearly run of days: the same months and days in the day's year,
	// or the one that started the year before and runs over New Year.
	for _, y := range []int{day.Year(), day.Year() - 1} {
		s := time.Date(y, start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
		e := s.Add(end.Sub(start))
		if !day.Before(s) && !day.After(e) {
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

// plain returns the state by the rules alone, without the override.
func (s *Schedule) plain(local time.Time, lang string) (engine.HoursState, string, string) {
	if name, ok := s.holidayOn(dateOf(local), lang); ok {
		return engine.HoursHoliday, "holiday", name
	}
	state, reason := s.ranged(local)
	return state, reason, ""
}

// ranged returns the state of a moment of a day that is no holiday.
func (s *Schedule) ranged(local time.Time) (engine.HoursState, string) {
	minute := local.Hour()*60 + local.Minute()
	if inRanges(s.Breaks, local.Weekday(), minute) {
		return engine.HoursBreak, "break"
	}
	if inRanges(s.Hours, local.Weekday(), minute) {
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
	var day time.Time
	holiday := false
	for t := from.Truncate(time.Minute).Add(time.Minute); t.Before(to); t = t.Add(time.Minute) {
		if o != nil && !t.Before(o.SetAt.Time) && (o.Until == nil || t.Before(o.Until.Time)) {
			if o.State == engine.HoursOpen {
				return true
			}
			continue
		}
		local := t.In(loc)
		if d := dateOf(local); !d.Equal(day) {
			day = d
			_, holiday = s.holidayOn(d, "en")
		}
		if holiday {
			continue
		}
		if state, _ := s.ranged(local); state == engine.HoursOpen {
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
// holds, else a holiday, else a break, else the office hours, else
// closed. A break counts whenever its range holds, also outside the
// hours. Holiday names are in lang where the set has them.
func (s *Schedule) StateAt(t time.Time, loc *time.Location, lang string) State {
	if loc == nil {
		loc = time.UTC
	}
	st := State{TimeZone: loc.String()}
	if o, ok := s.overrideAt(t); ok {
		st.State, st.Reason = o.State, "override"
		if o.Until != nil {
			st.Until = httpx.TimeOf(o.Until.Time).Ptr()
		}
		return st
	}
	st.State, st.Reason, st.Holiday = s.plain(t.In(loc), lang)
	// The next change: step through the minutes of the next eight days.
	// Overrides that end later are not looked at: the plain rules hold
	// once the current state ends.
	start := t.In(loc).Truncate(time.Minute)
	for i := 1; i <= 8*24*60; i++ {
		next := start.Add(time.Duration(i) * time.Minute)
		if state, reason, name := s.plain(next, lang); state != st.State || reason != st.Reason || name != st.Holiday {
			st.Until = httpx.TimeOf(next).Ptr()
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
	state, _, _ := s.plain(t.In(loc), "en")
	return state
}

// HolidayPromptAt is what the schedule's own holiday plays at a moment, ""
// for none. A holiday set by hand (an override) has no day of its own and
// plays nothing; nor does one of a public set, which a holiday of the
// schedule's own on the same day replaces.
func (s *Schedule) HolidayPromptAt(t time.Time, loc *time.Location) string {
	if _, ok := s.overrideAt(t); ok {
		return ""
	}
	day := dateOf(t.In(loc))
	for _, h := range s.Holidays {
		if h.onDay(day) {
			return h.Prompt
		}
	}
	return ""
}

// Calendar lists the holidays of the schedule in a year: its own and
// those of its public sets, by date. A run of days lists each day.
func (s *Schedule) Calendar(year int, lang string) []Date {
	seen := map[string]bool{}
	out := []Date{}
	day := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	for day.Year() == year {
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
