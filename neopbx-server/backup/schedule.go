package backup

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"time"
)

// The schedule's frequencies.
const (
	Hourly = "hourly"
	Daily  = "daily"
	Weekly = "weekly"
)

// Schedule says when the server makes backups by itself and what it does
// with them. Its passphrase is kept apart, sealed.
type Schedule struct {
	Enabled   bool   `json:"enabled"`
	Frequency string `json:"frequency"`
	// Time is "HH:MM" in the server's time zone; an hourly schedule uses
	// only the minutes.
	Time string `json:"time"`
	// Weekday is 0 (Sunday) to 6, for a weekly schedule.
	Weekday int `json:"weekday"`
	// KeepCount keeps the newest scheduled backups (0: any number);
	// KeepDays removes scheduled backups older than that (0: any age).
	// Both apply, here and on each target.
	KeepCount int      `json:"keep_count"`
	KeepDays  int      `json:"keep_days"`
	LeaveOut  []string `json:"leave_out"`
	TargetIDs []int64  `json:"target_ids"`
}

// DefaultSchedule is the schedule of a new install: off, daily at 02:30,
// seven backups kept for at most 30 days.
func DefaultSchedule() Schedule {
	return Schedule{Frequency: Daily, Time: "02:30", Weekday: 1, KeepCount: 7, KeepDays: 30, LeaveOut: []string{}, TargetIDs: []int64{}}
}

var timePattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):([0-5][0-9])$`)

// ErrSchedule is the error of a schedule that does not check; the text
// after the colon names the field.
var ErrSchedule = errors.New("the schedule does not check")

// Check reads the schedule's fields.
func (s *Schedule) Check() error {
	switch s.Frequency {
	case Hourly, Daily, Weekly:
	default:
		return fmt.Errorf("%w: frequency", ErrSchedule)
	}
	if !timePattern.MatchString(s.Time) {
		return fmt.Errorf("%w: time", ErrSchedule)
	}
	if s.Weekday < 0 || s.Weekday > 6 {
		return fmt.Errorf("%w: weekday", ErrSchedule)
	}
	if s.KeepCount < 0 || s.KeepCount > 1000 {
		return fmt.Errorf("%w: keep_count", ErrSchedule)
	}
	if s.KeepDays < 0 || s.KeepDays > 3650 {
		return fmt.Errorf("%w: keep_days", ErrSchedule)
	}
	if s.KeepCount == 0 && s.KeepDays == 0 {
		return fmt.Errorf("%w: keep_count", ErrSchedule)
	}
	if s.LeaveOut == nil {
		s.LeaveOut = []string{}
	}
	if s.TargetIDs == nil {
		s.TargetIDs = []int64{}
	}
	sort.Strings(s.LeaveOut)
	return nil
}

// Reach is how far back the backups the schedule keeps go: as many as it
// keeps, one every hour, day or week, and none older than its days.
func (s Schedule) Reach() time.Duration {
	const day = 24 * time.Hour
	every := map[string]time.Duration{Hourly: time.Hour, Daily: day, Weekly: 7 * day}[s.Frequency]
	count, days := time.Duration(s.KeepCount)*every, time.Duration(s.KeepDays)*day
	if s.KeepCount == 0 || s.KeepDays > 0 && days < count {
		return days
	}
	return count
}

// Next is the first run of the schedule after t, in loc.
func (s Schedule) Next(t time.Time, loc *time.Location) time.Time {
	m := timePattern.FindStringSubmatch(s.Time)
	hour, minute := 2, 30
	if m != nil {
		hour, _ = strconv.Atoi(m[1])
		minute, _ = strconv.Atoi(m[2])
	}
	local := t.In(loc)
	switch s.Frequency {
	case Hourly:
		next := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), minute, 0, 0, loc)
		for !next.After(t) {
			next = next.Add(time.Hour)
		}
		return next
	case Weekly:
		next := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
		for !next.After(t) || int(next.Weekday()) != s.Weekday {
			next = time.Date(next.Year(), next.Month(), next.Day()+1, hour, minute, 0, 0, loc)
		}
		return next
	default:
		next := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
		for !next.After(t) {
			next = time.Date(next.Year(), next.Month(), next.Day()+1, hour, minute, 0, 0, loc)
		}
		return next
	}
}

// expiredNames picks the scheduled backups among file names that the
// retention rules remove; the time in each name orders them.
func expiredNames(names []string, keepCount int, keepAge time.Duration, now time.Time) []string {
	type entry struct {
		name string
		at   time.Time
	}
	var list []entry
	for _, n := range names {
		id := n
		if len(n) > 4 && n[len(n)-4:] == ".tar" {
			id = n[:len(n)-4]
		}
		m := idPattern.FindStringSubmatch(id)
		if m == nil || m[1] != KindScheduled {
			continue
		}
		at, err := time.Parse("20060102-150405", id[7:22])
		if err != nil {
			continue
		}
		list = append(list, entry{n, at})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].at.After(list[j].at) })
	var out []string
	for i, e := range list {
		if (keepCount > 0 && i >= keepCount) || (keepAge > 0 && now.Sub(e.at) > keepAge) {
			out = append(out, e.name)
		}
	}
	return out
}
