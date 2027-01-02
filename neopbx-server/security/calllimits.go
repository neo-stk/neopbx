package security

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Limits are the limits of outside calls against toll fraud. The
// server's apply to every extension; a department may set its own, and
// a value it leaves out takes the server's.
//
//   - AllowedCountries are the country calling codes ("49", "43") an
//     extension may call; empty allows every country. Numbers of the
//     server's own country are always allowed.
//   - MaxOutboundCalls is how many outside calls one extension may have
//     at once; 0 is no limit.
//   - MaxCallSeconds is how long an answered outside call may last; 0 is
//     no limit.
//   - MaxInternalCallSeconds is how long an answered call that is no
//     outside call may last: internal calls and calls that came in from a
//     trunk; 0 is no limit, the default.
//   - The daily minutes are how many minutes of answered outside calls
//     one extension may have per day (in the server's time zone) to
//     national, mobile and international numbers; 0 is no limit. They
//     stand in for a spending limit, which needs prices NeoPBX does not
//     know.
type Limits struct {
	AllowedCountries          []string `json:"allowed_countries"`
	MaxOutboundCalls          int      `json:"max_outbound_calls"`
	MaxCallSeconds            int      `json:"max_call_seconds"`
	MaxInternalCallSeconds    int      `json:"max_internal_call_seconds"`
	DailyNationalMinutes      int      `json:"daily_national_minutes"`
	DailyMobileMinutes        int      `json:"daily_mobile_minutes"`
	DailyInternationalMinutes int      `json:"daily_international_minutes"`
}

// DefaultLimits are the limits of a new server: every country, three
// outside calls at once per extension, three hours per call, no daily
// minutes.
func DefaultLimits() Limits {
	return Limits{AllowedCountries: []string{}, MaxOutboundCalls: 3, MaxCallSeconds: 3 * 3600}
}

// DepartmentLimits are a department's own limits; nil takes the
// server's value.
type DepartmentLimits struct {
	DepartmentID              string    `json:"department_id"`
	AllowedCountries          *[]string `json:"allowed_countries"`
	MaxOutboundCalls          *int      `json:"max_outbound_calls"`
	MaxCallSeconds            *int      `json:"max_call_seconds"`
	MaxInternalCallSeconds    *int      `json:"max_internal_call_seconds"`
	DailyNationalMinutes      *int      `json:"daily_national_minutes"`
	DailyMobileMinutes        *int      `json:"daily_mobile_minutes"`
	DailyInternationalMinutes *int      `json:"daily_international_minutes"`
}

// The kinds of outside number for the daily minutes.
const (
	ClassNational      = "national"
	ClassMobile        = "mobile"
	ClassInternational = "international"
)

// Ranges of the limits.
const (
	MaxOutboundCallsLimit = 1000
	MaxCallSecondsLimit   = 7 * 86400
	MaxDailyMinutes       = 1440 * 10
)

// ErrLimits is a limit out of its range or an unknown country code.
type ErrLimits struct{ Name string }

func (e *ErrLimits) Error() string { return "security: limit out of range: " + e.Name }

func checkCountries(list []string) error {
	seen := map[string]bool{}
	for _, c := range list {
		if _, ok := CountryCodes[c]; !ok || seen[c] {
			return &ErrLimits{Name: "allowed_countries"}
		}
		seen[c] = true
	}
	return nil
}

func checkInt(v int, max int, name string) error {
	if v < 0 || v > max {
		return &ErrLimits{Name: name}
	}
	return nil
}

// Check refuses values out of range.
func (l Limits) Check() error {
	if err := checkCountries(l.AllowedCountries); err != nil {
		return err
	}
	for _, c := range []struct {
		v    int
		max  int
		name string
	}{
		{l.MaxOutboundCalls, MaxOutboundCallsLimit, "max_outbound_calls"},
		{l.MaxCallSeconds, MaxCallSecondsLimit, "max_call_seconds"},
		{l.MaxInternalCallSeconds, MaxCallSecondsLimit, "max_internal_call_seconds"},
		{l.DailyNationalMinutes, MaxDailyMinutes, "daily_national_minutes"},
		{l.DailyMobileMinutes, MaxDailyMinutes, "daily_mobile_minutes"},
		{l.DailyInternationalMinutes, MaxDailyMinutes, "daily_international_minutes"},
	} {
		if err := checkInt(c.v, c.max, c.name); err != nil {
			return err
		}
	}
	return nil
}

// Check refuses values out of range.
func (d DepartmentLimits) Check() error {
	if d.AllowedCountries != nil {
		if err := checkCountries(*d.AllowedCountries); err != nil {
			return err
		}
	}
	for _, c := range []struct {
		v    *int
		max  int
		name string
	}{
		{d.MaxOutboundCalls, MaxOutboundCallsLimit, "max_outbound_calls"},
		{d.MaxCallSeconds, MaxCallSecondsLimit, "max_call_seconds"},
		{d.MaxInternalCallSeconds, MaxCallSecondsLimit, "max_internal_call_seconds"},
		{d.DailyNationalMinutes, MaxDailyMinutes, "daily_national_minutes"},
		{d.DailyMobileMinutes, MaxDailyMinutes, "daily_mobile_minutes"},
		{d.DailyInternationalMinutes, MaxDailyMinutes, "daily_international_minutes"},
	} {
		if c.v != nil {
			if err := checkInt(*c.v, c.max, c.name); err != nil {
				return err
			}
		}
	}
	return nil
}

// Merge is the server's limits with the department's own values on top.
func (l Limits) Merge(d DepartmentLimits) Limits {
	out := l
	if d.AllowedCountries != nil {
		out.AllowedCountries = *d.AllowedCountries
	}
	pick := func(dst *int, v *int) {
		if v != nil {
			*dst = *v
		}
	}
	pick(&out.MaxOutboundCalls, d.MaxOutboundCalls)
	pick(&out.MaxCallSeconds, d.MaxCallSeconds)
	pick(&out.MaxInternalCallSeconds, d.MaxInternalCallSeconds)
	pick(&out.DailyNationalMinutes, d.DailyNationalMinutes)
	pick(&out.DailyMobileMinutes, d.DailyMobileMinutes)
	pick(&out.DailyInternationalMinutes, d.DailyInternationalMinutes)
	return out
}

// daily returns the daily minutes of a class.
func (l Limits) daily(class string) int {
	switch class {
	case ClassNational:
		return l.DailyNationalMinutes
	case ClassMobile:
		return l.DailyMobileMinutes
	}
	return l.DailyInternationalMinutes
}

// The server_config key of the server's limits (one JSON object).
const keyLimits = "calllimits.server"

// CallLimits is the engine's CallGuard over the limits in the store. It
// answers from a reading in memory that Refresh renews; the minutes of
// the day come from the call journal.
type CallLimits struct {
	db  *store.DB
	now func() time.Time
	// Zone is the server's time zone, which says when a day starts.
	Zone func() *time.Location

	// Bus gets EventOutsideLimited; nil is fine.
	Bus *events.Bus

	snap atomic.Pointer[limitsSnapshot]
	mu   sync.Mutex
	// nobodyAt is when the last EventOutsideLimited went out, in Unix time.
	nobodyAt atomic.Int64

	// ended are the calls that ended and that the reading's journal does
	// not hold yet, by call. endedMu is held while a reading replaces the
	// last one, so a call is never counted twice or not at all (#2582).
	endedMu sync.Mutex
	ended   map[string]endedOutside
}

type endedOutside struct {
	key  string
	call engine.LiveOutside
}

type limitsSnapshot struct {
	server Limits
	depts  map[string]DepartmentLimits
	plan   *numbering.Plan
	// used are the milliseconds of answered outside calls today per
	// extension and class.
	used map[string]map[string]int64
	day  string
}

// NewCallLimits makes the guard. Call Refresh before it answers from the
// store; until then it allows every call.
func NewCallLimits(db *store.DB, now func() time.Time, zone func() *time.Location) *CallLimits {
	if now == nil {
		now = time.Now
	}
	c := &CallLimits{db: db, now: now, Zone: zone, ended: map[string]endedOutside{}}
	c.snap.Store(&limitsSnapshot{server: Limits{AllowedCountries: []string{}}, depts: map[string]DepartmentLimits{}, used: map[string]map[string]int64{}})
	return c
}

var _ engine.CallGuard = (*CallLimits)(nil)

// Class says whether an E.164 number is national, mobile or
// international for the plan's country.
func Class(plan *numbering.Plan, e164 string) string {
	switch {
	case e164 == "":
		// A call to a help line keeps no number (decision P86): help
		// lines are free, so no daily minutes count it.
		return ""
	case plan == nil || !plan.Domestic(e164):
		return ClassInternational
	case plan.Mobile(e164):
		return ClassMobile
	}
	return ClassNational
}

func (c *CallLimits) limitsOf(s *limitsSnapshot, departmentID string) Limits {
	if d, ok := s.depts[departmentID]; ok {
		return s.server.Merge(d)
	}
	return s.server
}

// CountryAllowed implements engine.CallGuard.
func (c *CallLimits) CountryAllowed(u engine.Extension, e164 string) bool {
	s := c.snap.Load()
	return c.limitsOf(s, u.DepartmentID).CountryAllowed(s.plan, e164)
}

// CountryNamed reports whether the allowed countries that hold for u name the
// country of an outside number. An empty list, which allows every country,
// names none.
func (c *CallLimits) CountryNamed(u engine.Extension, e164 string) bool {
	code := CountryCodeOf(e164)
	return code != "" && slices.Contains(c.AllowedCountries(u.DepartmentID), code)
}

func (l Limits) CountryAllowed(plan *numbering.Plan, e164 string) bool {
	if plan != nil && plan.Domestic(e164) {
		return true
	}
	allowed := l.AllowedCountries
	if len(allowed) == 0 {
		return true
	}
	code := CountryCodeOf(e164)
	for _, a := range allowed {
		if a == code {
			return true
		}
	}
	return false
}

// AllowedCountries lists the country codes a department's list names
// (its own or the server's); empty when it names none, which for calls
// allows every country.
func (c *CallLimits) AllowedCountries(departmentID string) []string {
	return c.limitsOf(c.snap.Load(), departmentID).AllowedCountries
}

// Admit implements engine.CallGuard.
// The minutes of the day are the journal's calls that ended, those that
// ended since the journal was read (#2582), and the talk so far of the
// live calls of the same class that started today (#407).
func (c *CallLimits) Admit(u engine.Extension, e164 string, live []engine.LiveOutside) string {
	s, ended := c.reading(u.ID)
	l := c.limitsOf(s, u.DepartmentID)
	own := engine.CallerLimits{}
	if u.Limits != nil {
		own = *u.Limits
	}
	if own.Calls > 0 {
		l.MaxOutboundCalls = own.Calls
	}
	if l.MaxOutboundCalls > 0 && len(live) >= l.MaxOutboundCalls {
		if u.ID == engine.OutsideNobody {
			c.nobodyLimited(l.MaxOutboundCalls)
		}
		return engine.GuardTooManyCalls
	}
	class := Class(s.plan, e164)
	max := l.daily(class)
	if max <= 0 && own.DailyMinutes <= 0 {
		return ""
	}
	today := c.dayOf(c.now())
	// used is the talk of this kind of number, all of every kind
	var used, all int64
	if s.day == today {
		used = s.used[u.ID][class]
		for _, n := range s.used[u.ID] {
			all += n
		}
	}
	for _, o := range append(ended, live...) {
		if kind := Class(s.plan, o.Number); o.Talk > 0 && c.dayOf(o.StartedAt) == today && kind != "" {
			all += o.Talk.Milliseconds()
			if kind == class {
				used += o.Talk.Milliseconds()
			}
		}
	}
	if max > 0 && used >= int64(max)*60000 || own.DailyMinutes > 0 && all >= int64(own.DailyMinutes)*60000 {
		return engine.GuardDailyMinutes
	}
	return ""
}

// outsideLimitedEvery is how long EventOutsideLimited stays quiet after one.
const outsideLimitedEvery = 24 * time.Hour

// nobodyLimited says that the server's calls at once refused an outside call
// without a department: the first time, and then once a day at most.
func (c *CallLimits) nobodyLimited(limit int) {
	now, last := c.now().Unix(), c.nobodyAt.Load()
	if last != 0 && now-last < int64(outsideLimitedEvery/time.Second) || !c.nobodyAt.CompareAndSwap(last, now) {
		return
	}
	c.Bus.Publish(events.Event{Type: EventOutsideLimited, Data: map[string]string{"limit": strconv.Itoa(limit)}})
}

// PeakWithoutDepartment is the most outside calls without a department that
// were up at once since a time, from the journal, and the server's limit of
// calls at once; 0 is no limit. A call counts from its first line's leg to its
// last one's end. Calls over a bridge and emergency calls don't count.
func PeakWithoutDepartment(ctx context.Context, q store.Querier, since time.Time) (peak, limit int, err error) {
	l, err := ServerLimits(ctx, q)
	if err != nil {
		return 0, 0, err
	}
	rows, err := q.Query(ctx, `SELECT MIN(l.started_at), MAX(l.ended_at) FROM calls c JOIN call_legs l ON l.call_id = c.id
		WHERE c.started_at >= ? AND c.department_id = 0 AND c.from_extension_id = '' AND c.emergency = 0
			AND l.role <> 'caller' AND l.trunk_id <> '' AND l.trunk_id NOT LIKE 'b%' AND l.ended_at IS NOT NULL
		GROUP BY c.id`, store.TimeValue(since))
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	type change struct {
		at time.Time
		by int
	}
	var changes []change
	for rows.Next() {
		var from, to httpx.Time
		if err := rows.Scan(&from, &to); err != nil {
			return 0, 0, err
		}
		changes = append(changes, change{from.Time, 1}, change{to.Time, -1})
	}
	// At the same moment the end goes first: a call that takes over from
	// another is no second one
	slices.SortFunc(changes, func(a, b change) int { return cmp.Or(a.at.Compare(b.at), a.by-b.by) })
	up := 0
	for _, x := range changes {
		up += x.by
		peak = max(peak, up)
	}
	return peak, l.MaxOutboundCalls, rows.Err()
}

// OutsideEnded implements engine.CallGuard.
func (c *CallLimits) OutsideEnded(callID, key string, call engine.LiveOutside) {
	c.endedMu.Lock()
	defer c.endedMu.Unlock()
	c.ended[callID] = endedOutside{key: key, call: call}
}

// reading is the last reading with the calls of key that ended since.
func (c *CallLimits) reading(key string) (*limitsSnapshot, []engine.LiveOutside) {
	c.endedMu.Lock()
	defer c.endedMu.Unlock()
	var ended []engine.LiveOutside
	for _, e := range c.ended {
		if e.key == key {
			ended = append(ended, e.call)
		}
	}
	return c.snap.Load(), ended
}

// MaxDuration implements engine.CallGuard.
func (c *CallLimits) MaxDuration(u engine.Extension) time.Duration {
	return time.Duration(c.limitsOf(c.snap.Load(), u.DepartmentID).MaxCallSeconds) * time.Second
}

// MaxInternalDuration implements engine.CallGuard.
func (c *CallLimits) MaxInternalDuration(u engine.Extension) time.Duration {
	return time.Duration(c.limitsOf(c.snap.Load(), u.DepartmentID).MaxInternalCallSeconds) * time.Second
}

func (c *CallLimits) zone() *time.Location {
	if c.Zone != nil {
		if z := c.Zone(); z != nil {
			return z
		}
	}
	return time.UTC
}

func (c *CallLimits) dayOf(t time.Time) string { return t.In(c.zone()).Format("2006-01-02") }

// Server reads the server's limits from the store.
func ServerLimits(ctx context.Context, q store.Querier) (Limits, error) {
	l := DefaultLimits()
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, keyLimits).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	if json.Unmarshal([]byte(raw), &l) != nil || l.Check() != nil {
		return DefaultLimits(), nil
	}
	if l.AllowedCountries == nil {
		l.AllowedCountries = []string{}
	}
	return l, nil
}

// SaveServerLimits stores the server's limits in a transaction.
func SaveServerLimits(ctx context.Context, tx *store.Tx, now time.Time, l Limits) error {
	if err := l.Check(); err != nil {
		return err
	}
	if l.AllowedCountries == nil {
		l.AllowedCountries = []string{}
	}
	sort.Strings(l.AllowedCountries)
	b, _ := json.Marshal(l)
	err := store.PutConfig(ctx, tx, keyLimits, string(b), now)
	return err
}

func nullInt(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int64)
	return &n
}

func intArg(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

// ListDepartmentLimits reads the departments that set limits of their
// own. With ids, only those departments.
func ListDepartmentLimits(ctx context.Context, q store.Querier) ([]DepartmentLimits, error) {
	rows, err := q.Query(ctx, `SELECT department_id, allowed_countries, max_outbound_calls, max_call_seconds, max_internal_call_seconds,
		daily_national_minutes, daily_mobile_minutes, daily_international_minutes FROM department_call_limits ORDER BY department_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DepartmentLimits{}
	for rows.Next() {
		var id int64
		var countries sql.NullString
		var calls, secs, internal, nat, mob, intl sql.NullInt64
		if err := rows.Scan(&id, &countries, &calls, &secs, &internal, &nat, &mob, &intl); err != nil {
			return nil, err
		}
		d := DepartmentLimits{DepartmentID: strconv.FormatInt(id, 10), MaxOutboundCalls: nullInt(calls), MaxCallSeconds: nullInt(secs),
			MaxInternalCallSeconds: nullInt(internal),
			DailyNationalMinutes:   nullInt(nat), DailyMobileMinutes: nullInt(mob), DailyInternationalMinutes: nullInt(intl)}
		if countries.Valid {
			list := []string{}
			if s := strings.TrimSpace(countries.String); s != "" {
				list = strings.Split(s, ",")
			}
			d.AllowedCountries = &list
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetDepartmentLimits reads one department's own limits; a department
// without a row has every value nil.
func GetDepartmentLimits(ctx context.Context, q store.Querier, departmentID int64) (DepartmentLimits, error) {
	list, err := ListDepartmentLimits(ctx, q)
	if err != nil {
		return DepartmentLimits{}, err
	}
	id := strconv.FormatInt(departmentID, 10)
	for _, d := range list {
		if d.DepartmentID == id {
			return d, nil
		}
	}
	return DepartmentLimits{DepartmentID: id}, nil
}

// SaveDepartmentLimits replaces a department's own limits. A department
// whose values are all nil loses its row.
func SaveDepartmentLimits(ctx context.Context, tx *store.Tx, now time.Time, departmentID int64, d DepartmentLimits) error {
	if err := d.Check(); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM department_call_limits WHERE department_id = ?`, departmentID); err != nil {
		return err
	}
	if d.AllowedCountries == nil && d.MaxOutboundCalls == nil && d.MaxCallSeconds == nil && d.MaxInternalCallSeconds == nil && d.DailyNationalMinutes == nil &&
		d.DailyMobileMinutes == nil && d.DailyInternationalMinutes == nil {
		return nil
	}
	var countries any
	if d.AllowedCountries != nil {
		list := append([]string(nil), *d.AllowedCountries...)
		sort.Strings(list)
		countries = strings.Join(list, ",")
	}
	_, err := tx.Exec(ctx, `INSERT INTO department_call_limits (department_id, allowed_countries, max_outbound_calls, max_call_seconds,
		max_internal_call_seconds, daily_national_minutes, daily_mobile_minutes, daily_international_minutes, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		departmentID, countries, intArg(d.MaxOutboundCalls), intArg(d.MaxCallSeconds), intArg(d.MaxInternalCallSeconds), intArg(d.DailyNationalMinutes),
		intArg(d.DailyMobileMinutes), intArg(d.DailyInternationalMinutes), store.TimeValue(now))
	return err
}

// Refresh reads the limits, the server's country and today's minutes
// again.
func (c *CallLimits) Refresh(ctx context.Context) error {
	if c.db == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	server, err := ServerLimits(ctx, c.db)
	if err != nil {
		return err
	}
	depts, err := ListDepartmentLimits(ctx, c.db)
	if err != nil {
		return err
	}
	country := "DE"
	if v, ok, err := c.db.GetConfig(ctx, "calling.country"); err != nil {
		return err
	} else if ok && v != "" {
		country = v
	}
	plan, _ := numbering.Get(country)
	now := c.now()
	day := c.dayOf(now)
	y, m, d := now.In(c.zone()).Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, c.zone())
	used := map[string]map[string]int64{}
	// Every call that went out counts for whom it went out for: the
	// extension that dialled, transferred or forwarded it, or the
	// department of a DID or rule that points outside (#461). The talk
	// with the emergency service counts toward no daily minutes. A number
	// added or merged into a call counts by its leg (#2669).
	read := map[string]bool{}
	sum := func(query string, id func(call string, position int) string) error {
		rows, err := c.db.Query(ctx, query, store.TimeValue(start))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var call, ext, number string
			var position int
			var ms int64
			if err := rows.Scan(&call, &position, &ext, &number, &ms); err != nil {
				return err
			}
			read[id(call, position)] = true
			if used[ext] == nil {
				used[ext] = map[string]int64{}
			}
			used[ext][Class(plan, number)] += ms
		}
		return rows.Err()
	}
	if err := sum(`SELECT id, 0, outside_for, outside_number, talk_ms - emergency_ms FROM calls
		WHERE outside_for <> '' AND talk_ms > emergency_ms AND started_at >= ?`,
		func(call string, _ int) string { return call }); err != nil {
		return err
	}
	if err := sum(`SELECT call_id, position, outside_for, outside_number, outside_ms FROM call_legs
		WHERE outside_for <> '' AND outside_ms > 0 AND started_at >= ?`, engine.OutsideLegID); err != nil {
		return err
	}
	s := &limitsSnapshot{server: server, depts: map[string]DepartmentLimits{}, plan: plan, used: used, day: day}
	for _, dl := range depts {
		s.depts[dl.DepartmentID] = dl
	}
	c.endedMu.Lock()
	defer c.endedMu.Unlock()
	for id, e := range c.ended {
		if read[id] || c.dayOf(e.call.StartedAt) != day {
			delete(c.ended, id)
		}
	}
	c.snap.Store(s)
	return nil
}

// Used returns the minutes an extension spent today per class with calls
// that ended.
func (c *CallLimits) Used(extensionID string) map[string]int64 {
	s, ended := c.reading(extensionID)
	today := c.dayOf(c.now())
	ms := map[string]int64{}
	if s.day == today {
		for k, v := range s.used[extensionID] {
			ms[k] = v
		}
	}
	for _, o := range ended {
		if c.dayOf(o.StartedAt) == today {
			ms[Class(s.plan, o.Number)] += o.Talk.Milliseconds()
		}
	}
	out := map[string]int64{ClassNational: 0, ClassMobile: 0, ClassInternational: 0}
	for k, v := range ms {
		out[k] = v / 60000
	}
	return out
}

// Run refreshes the reading every 30 seconds until ctx ends.
func (c *CallLimits) Run(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		_ = c.Refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
