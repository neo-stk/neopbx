package backup

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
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

// OverdueAfter is how long after a backup the schedule is overdue with the
// next one: its interval and some time to make it.
func (s Schedule) OverdueAfter() time.Duration {
	switch s.Frequency {
	case Hourly:
		return 2 * time.Hour
	case Weekly:
		return 8 * 24 * time.Hour
	}
	return 26 * time.Hour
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

// expiredOn names the scheduled backups on the target that the retention rules
// remove. Several servers may copy to one target, so only this server's own
// count and go (#2915): their manifest names its secret and is signed with it.
// One from before backups were signed, and one the other server of a takeover
// made with the same secret, goes once enough of this server's are newer, but
// pushes none out. What is another server's or does not read stays.
func (s *Service) expiredOn(ctx context.Context, tg target.Target, keepCount int, keepAge time.Duration) ([]string, error) {
	objs, err := tg.List(ctx)
	if err != nil {
		return nil, err
	}
	scheduled := objs[:0]
	var names []string
	for _, o := range objs {
		if _, ok := scheduledAt(o.Name); ok {
			scheduled, names = append(scheduled, o), append(names, o.Name)
		}
	}
	now := s.clock.Now()
	if len(expiredNames(names, nil, keepCount, keepAge, now)) == 0 {
		return nil, nil // also when all of them are this server's
	}
	own := Fingerprint(installSecret(s.env))
	unsigned := map[string]bool{}
	names = names[:0]
	for i, b := range s.remoteHeads(ctx, tg, scheduled) {
		if b == nil || own == "" || b.Manifest.SecretFingerprint != own {
			continue
		}
		names = append(names, scheduled[i].Name)
		// The other server of a takeover has the same secret: its backups
		// push none of this one's out
		unsigned[scheduled[i].Name] = !b.checked || !MadeHere(s.env, b.Manifest)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return expiredNames(names, unsigned, keepCount, keepAge, now), nil
}

// scheduledAt is when the scheduled backup with this file name was made.
func scheduledAt(name string) (time.Time, bool) {
	id := strings.TrimSuffix(name, ".tar")
	m := idPattern.FindStringSubmatch(id)
	if m == nil || m[1] != KindScheduled {
		return time.Time{}, false
	}
	at, err := time.Parse("20060102-150405", id[7:22])
	return at, err == nil
}

// expiredNames picks the scheduled backups among file names that the
// retention rules remove; the time in each name orders them. Those unsigned
// names, or that another server made, do not count as kept.
func expiredNames(names []string, unsigned map[string]bool, keepCount int, keepAge time.Duration, now time.Time) []string {
	type entry struct {
		name string
		at   time.Time
	}
	var list []entry
	for _, n := range names {
		if at, ok := scheduledAt(n); ok {
			list = append(list, entry{n, at})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].at.After(list[j].at) })
	var out []string
	newer := 0
	for _, e := range list {
		if (keepCount > 0 && newer >= keepCount) || (keepAge > 0 && now.Sub(e.at) > keepAge) {
			out = append(out, e.name)
		}
		if !unsigned[e.name] {
			newer++
		}
	}
	return out
}
