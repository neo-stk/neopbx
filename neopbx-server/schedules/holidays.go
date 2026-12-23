package schedules

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Public holiday sets are data: one JSON file per country or region in
// holidays/, with the rules of each day and the sources they were taken
// from. A region's file includes its country's. Adding a country is a new
// file; nothing in the code knows a country.

//go:embed holidays/*.json
var holidayFiles embed.FS

// Rule says on which day a holiday falls in a year. Exactly one way is
// set:
//
//   - Month and Day: a fixed date (1 May);
//   - Easter: days from Easter Sunday, Gregorian (-2 is Good Friday);
//   - Month, Weekday and Nth: the nth weekday of the month, -1 the last
//     (the fourth Thursday of November). FirstIf makes it the first of the
//     month in a year in which that falls on this weekday (Ireland's
//     February holiday: the first Monday, but 1 February on a Friday);
//   - Month, Day, Weekday and Before: the last such weekday before that
//     date (the Wednesday before 23 November).
//
// From and Until limit the years the rule holds (0 for no limit).
// Observed moves a day on a weekend: "nearest_weekday" (Saturday to
// Friday, Sunday to Monday), "next_weekday" (to the next weekday that is
// no other holiday of the set) or "sunday_before" (Sunday to Saturday).
type Rule struct {
	Month    int    `json:"month,omitempty"`
	Day      int    `json:"day,omitempty"`
	Easter   *int   `json:"easter,omitempty"`
	Weekday  string `json:"weekday,omitempty"`
	Nth      int    `json:"nth,omitempty"`
	FirstIf  string `json:"first_if,omitempty"`
	Before   bool   `json:"before,omitempty"`
	From     int    `json:"from,omitempty"`
	Until    int    `json:"until,omitempty"`
	Observed string `json:"observed,omitempty"`
}

// SetHoliday is one holiday of a set.
type SetHoliday struct {
	Key  string            `json:"key"`
	Name map[string]string `json:"name"`
	Rule Rule              `json:"rule"`
}

// Set is a public holiday set.
type Set struct {
	ID       string            `json:"id"`
	Country  string            `json:"country"`
	Region   string            `json:"region,omitempty"`
	Name     map[string]string `json:"name"`
	Include  []string          `json:"include,omitempty"`
	Sources  []string          `json:"sources"`
	Holidays []SetHoliday      `json:"holidays"`
}

// Date is a holiday on a day.
type Date struct {
	Date string `json:"date"`
	Name string `json:"name"`
	// Set is the public holiday set it comes from; "" for one of the
	// schedule's own.
	Set string `json:"set"`
}

var (
	setsOnce sync.Once
	sets     map[string]*Set
	setsErr  error
	reSetID  = regexp.MustCompile(`^[a-z]{2}(-[a-z0-9]{1,3})?$`)
)

// loadSets reads the embedded sets once and checks them.
func loadSets() (map[string]*Set, error) {
	setsOnce.Do(func() {
		sets, setsErr = readSets(holidayFiles)
	})
	return sets, setsErr
}

func readSets(fsys fs.FS) (map[string]*Set, error) {
	out := map[string]*Set{}
	files, err := fs.Glob(fsys, "holidays/*.json")
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		raw, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, err
		}
		var s Set
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if want := strings.TrimSuffix(strings.TrimPrefix(f, "holidays/"), ".json"); s.ID != want || !reSetID.MatchString(s.ID) {
			return nil, fmt.Errorf("%s: id %q must be the file's name", f, s.ID)
		}
		if s.Name["en"] == "" || len(s.Sources) == 0 {
			return nil, fmt.Errorf("%s: an English name and a source are required", f)
		}
		for _, h := range s.Holidays {
			if h.Key == "" || h.Name["en"] == "" {
				return nil, fmt.Errorf("%s: holiday %q needs a key and an English name", f, h.Key)
			}
			if err := h.Rule.check(); err != nil {
				return nil, fmt.Errorf("%s: holiday %s: %w", f, h.Key, err)
			}
		}
		out[s.ID] = &s
	}
	for id, s := range out {
		for _, inc := range s.Include {
			if _, ok := out[inc]; !ok || inc == id {
				return nil, fmt.Errorf("set %s includes %q, which is not a set", id, inc)
			}
		}
	}
	return out, nil
}

func (r Rule) check() error {
	ways := 0
	if r.Easter != nil {
		ways++
	}
	if r.Weekday != "" {
		if _, ok := dayOf[r.Weekday]; !ok {
			return fmt.Errorf("weekday %q", r.Weekday)
		}
		if r.Month < 1 || r.Month > 12 || (r.Before && (r.Day < 1 || r.Day > 31)) || (!r.Before && (r.Nth == 0 || r.Nth < -1 || r.Nth > 5)) {
			return fmt.Errorf("a weekday rule needs a month and nth, or a month, a day and before")
		}
		ways++
	} else if r.Month != 0 || r.Day != 0 {
		if r.Month < 1 || r.Month > 12 || r.Day < 1 || r.Day > 31 {
			return fmt.Errorf("month %d day %d", r.Month, r.Day)
		}
		ways++
	}
	if _, ok := dayOf[r.FirstIf]; r.FirstIf != "" && (!ok || r.Nth == 0) {
		return fmt.Errorf("first_if needs a weekday, and the nth weekday it stands in for")
	}
	if ways != 1 {
		return fmt.Errorf("exactly one way of finding the day is needed")
	}
	switch r.Observed {
	case "", "nearest_weekday", "next_weekday", "sunday_before":
	default:
		return fmt.Errorf("observed %q", r.Observed)
	}
	return nil
}

// Sets lists the public holiday sets by id.
func Sets() []*Set {
	m, err := loadSets()
	if err != nil {
		return nil
	}
	out := make([]*Set, 0, len(m))
	for _, s := range m {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// GetSet returns a public holiday set.
func GetSet(id string) (*Set, bool) {
	m, err := loadSets()
	if err != nil {
		return nil, false
	}
	s, ok := m[id]
	return s, ok
}

// NameIn returns a name in a language, else in English.
func NameIn(names map[string]string, lang string) string {
	if i := strings.IndexAny(lang, "-_"); i > 0 {
		lang = lang[:i]
	}
	if n := names[strings.ToLower(lang)]; n != "" {
		return n
	}
	return names["en"]
}

// easter returns Easter Sunday of a Gregorian year (the anonymous
// Gregorian algorithm).
func easter(year int) time.Time {
	a := year % 19
	b, c := year/100, year%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := (h+l-7*m+114)%31 + 1
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

// day returns the day a rule gives in a year, before any observed move;
// ok is false when the rule does not hold that year.
func (r Rule) day(year int) (time.Time, bool) {
	if (r.From != 0 && year < r.From) || (r.Until != 0 && year > r.Until) {
		return time.Time{}, false
	}
	switch {
	case r.Easter != nil:
		return easter(year).AddDate(0, 0, *r.Easter), true
	case r.Weekday != "" && r.Before:
		d := time.Date(year, time.Month(r.Month), r.Day, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
		for d.Weekday() != dayOf[r.Weekday] {
			d = d.AddDate(0, 0, -1)
		}
		return d, true
	case r.Weekday != "":
		if first := time.Date(year, time.Month(r.Month), 1, 0, 0, 0, 0, time.UTC); r.FirstIf != "" && first.Weekday() == dayOf[r.FirstIf] {
			return first, true
		}
		want := dayOf[r.Weekday]
		if r.Nth == -1 {
			d := time.Date(year, time.Month(r.Month)+1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
			for d.Weekday() != want {
				d = d.AddDate(0, 0, -1)
			}
			return d, true
		}
		d := time.Date(year, time.Month(r.Month), 1, 0, 0, 0, 0, time.UTC)
		for d.Weekday() != want {
			d = d.AddDate(0, 0, 1)
		}
		d = d.AddDate(0, 0, 7*(r.Nth-1))
		if int(d.Month()) != r.Month {
			return time.Time{}, false
		}
		return d, true
	}
	d := time.Date(year, time.Month(r.Month), r.Day, 0, 0, 0, 0, time.UTC)
	if int(d.Month()) != r.Month {
		return time.Time{}, false
	}
	return d, true
}

type yearKey struct {
	set  string
	year int
}

var (
	yearsMu sync.Mutex
	years   = map[yearKey][]setDay{}
)

// setDay is a holiday of a set on a day.
type setDay struct {
	date time.Time
	h    *SetHoliday
	set  string
}

// daysOf returns the holidays of a set in a year with its includes,
// sorted by date. Two holidays on one day count once. A day that moves
// into another year counts there: New Year's Day 2022 on a Saturday is
// observed on 31 December 2021.
func daysOf(id string, year int) []setDay {
	yearsMu.Lock()
	defer yearsMu.Unlock()
	k := yearKey{id, year}
	if d, ok := years[k]; ok {
		return d
	}
	m, err := loadSets()
	if err != nil {
		return nil
	}
	s, ok := m[id]
	if !ok {
		return nil
	}
	var all []setDay
	for y := year - 1; y <= year+1; y++ {
		for _, d := range observedDays(m, s, y) {
			if d.date.Year() == year {
				all = append(all, d)
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].date.Before(all[j].date) })
	out := all[:0:0]
	for _, d := range all {
		if len(out) > 0 && out[len(out)-1].date.Equal(d.date) {
			continue
		}
		out = append(out, d)
	}
	years[k] = out
	return out
}

// observedDays returns the holidays the rules of a set give in a year,
// moved as their rules say; a moved day may lie in the next or the year
// before.
func observedDays(m map[string]*Set, s *Set, year int) []setDay {
	var all []setDay
	var add func(s *Set)
	seen := map[string]bool{}
	add = func(s *Set) {
		if seen[s.ID] {
			return
		}
		seen[s.ID] = true
		for _, inc := range s.Include {
			add(m[inc])
		}
		for i := range s.Holidays {
			h := &s.Holidays[i]
			if d, ok := h.Rule.day(year); ok {
				all = append(all, setDay{date: d, h: h, set: s.ID})
			}
		}
	}
	add(s)
	sort.SliceStable(all, func(i, j int) bool { return all[i].date.Before(all[j].date) })
	// Days on a weekend move as their rule says, to a day no other
	// holiday of the set takes.
	taken := map[time.Time]bool{}
	for _, d := range all {
		taken[d.date] = true
	}
	for i := range all {
		d := &all[i]
		wd := d.date.Weekday()
		switch d.h.Rule.Observed {
		case "nearest_weekday":
			if wd == time.Saturday {
				d.date = d.date.AddDate(0, 0, -1)
			} else if wd == time.Sunday {
				d.date = d.date.AddDate(0, 0, 1)
			}
		case "sunday_before":
			if wd == time.Sunday {
				d.date = d.date.AddDate(0, 0, -1)
			}
		case "next_weekday":
			if wd == time.Saturday || wd == time.Sunday {
				n := d.date
				for n.Weekday() == time.Saturday || n.Weekday() == time.Sunday || taken[n] {
					n = n.AddDate(0, 0, 1)
				}
				taken[n] = true
				d.date = n
			}
		}
	}
	return all
}

// SetDates lists the holidays of a set in a year, named in a language.
func SetDates(id string, year int, lang string) ([]Date, error) {
	if _, ok := GetSet(id); !ok {
		return nil, ErrSetNotFound
	}
	out := []Date{}
	for _, d := range daysOf(id, year) {
		out = append(out, Date{Date: d.date.Format(dateLayout), Name: NameIn(d.h.Name, lang), Set: id})
	}
	return out, nil
}

// setHoliday returns the holiday of a set on a day, if there is one.
func setHoliday(id string, day time.Time) (*SetHoliday, bool) {
	for _, d := range daysOf(id, day.Year()) {
		if d.date.Equal(day) {
			return d.h, true
		}
	}
	return nil, false
}

const dateLayout = "2006-01-02"
