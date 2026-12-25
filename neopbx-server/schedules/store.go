package schedules

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/announcements"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// Store reads and writes schedules. Writes take the route's transaction,
// so the audit entry goes in with the change; after the commit the route
// calls Invalidate (through calling.Store.Changed), and the engine's
// next question reads the table again.
type Store struct {
	db  *store.DB
	now func() time.Time

	// cache is every schedule with its zone, read again in the
	// background after each change (Run), so the engine never waits for
	// the database (#383).
	cache *refresh.Cache[map[int64]cached]
}

// cached is a schedule with the zone it is read in.
type cached struct {
	s   Schedule
	loc *time.Location
}

var _ engine.HoursSource = (*Store)(nil)

// New returns the store of the schedules.
func New(db *store.DB) *Store {
	s := &Store{db: db, now: time.Now}
	s.cache = refresh.New("schedules", s.load)
	return s
}

// Invalidate says the schedules changed: Run reads them again in the
// background, or without Run the next question does.
func (s *Store) Invalidate() { s.cache.Invalidate() }

// Run keeps the engine's reading of the schedules current until ctx ends;
// the server runs it as a job.
func (s *Store) Run(ctx context.Context) { s.cache.Run(ctx) }

// Behind is since when the engine's reading lacks a change, and why.
func (s *Store) Behind() (since time.Time, err error) { return s.cache.Behind() }

// Reads counts the readings of the table, for tests.
func (s *Store) Reads() int64 { return s.cache.Reads() }

const columns = `s.id, s.department_id, s.name, s.time_zone, s.department_hours, s.code, s.hours, s.breaks, s.holidays,
	s.holiday_sets, s.open_days, s.override_state, s.override_until, s.override_by, s.override_at, s.created_at, s.updated_at`

func scan(row interface{ Scan(...any) error }) (Schedule, error) {
	var x Schedule
	var dh int
	var hours, breaks, holidays, sets, openDays, oState, oBy string
	var oUntil, oAt httpx.Time
	err := row.Scan(&x.ID, &x.DepartmentID, &x.Name, &x.TimeZone, &dh, &x.Code, &hours, &breaks, &holidays, &sets,
		&openDays, &oState, &oUntil, &oBy, &oAt, &x.CreatedAt, &x.UpdatedAt)
	if err != nil {
		return x, err
	}
	x.DepartmentHours = dh == 1
	x.Hours, x.Breaks, x.Holidays, x.HolidaySets = []Range{}, []Range{}, []Holiday{}, []string{}
	x.OpenDays = []OpenDay{}
	for _, f := range []struct {
		raw string
		to  any
	}{{hours, &x.Hours}, {breaks, &x.Breaks}, {holidays, &x.Holidays}, {sets, &x.HolidaySets}, {openDays, &x.OpenDays}} {
		if err := json.Unmarshal([]byte(f.raw), f.to); err != nil {
			return x, fmt.Errorf("schedule %d: %w", x.ID, err)
		}
	}
	if oState != "" {
		x.Override = &Override{State: engine.HoursState(oState), SetAt: oAt, SetBy: oBy}
		if !oUntil.IsZero() {
			x.Override.Until = oUntil.Ptr()
		}
	}
	return x, nil
}

func count(ctx context.Context, q store.Querier, query string, args ...any) (int, error) {
	var n int
	err := q.QueryRow(ctx, query, args...).Scan(&n)
	return n, err
}

// List lists the schedules in scope by name, with the total.
func List(ctx context.Context, q store.Querier, scope access.Scope, department int64, limit, offset int) ([]Schedule, int, error) {
	cond, args := scope.SQL("s.department_id")
	if department != 0 {
		cond += ` AND s.department_id = ?`
		args = append(args, department)
	}
	total, err := count(ctx, q, `SELECT COUNT(*) FROM schedules s WHERE `+cond, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("count schedules: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM schedules s WHERE `+cond+` ORDER BY lower(s.name), s.id LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list schedules: %w", err)
	}
	defer rows.Close()
	out := []Schedule{}
	for rows.Next() {
		x, err := scan(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, x)
	}
	return out, total, rows.Err()
}

// Get reads one schedule.
func Get(ctx context.Context, q store.Querier, id int64) (Schedule, error) {
	x, err := scan(q.QueryRow(ctx, `SELECT `+columns+` FROM schedules s WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	return x, err
}

// GetText reads a schedule by an id in text, as other tables keep it.
func GetText(ctx context.Context, q store.Querier, id string) (Schedule, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 {
		return Schedule{}, ErrNotFound
	}
	return Get(ctx, q, n)
}

// ByCode finds the schedule with a feature code.
func ByCode(ctx context.Context, q store.Querier, code string) (Schedule, error) {
	if code == "" {
		return Schedule{}, ErrNotFound
	}
	x, err := scan(q.QueryRow(ctx, `SELECT `+columns+` FROM schedules s WHERE s.code = ?`, code))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	return x, err
}

var reCode = regexp.MustCompile(`^[0-9]{1,4}$`)

// check checks a schedule before it is saved and puts its lists in
// order.
func check(ctx context.Context, q store.Querier, x *Schedule) error {
	x.Name = strings.TrimSpace(x.Name)
	if x.Name == "" || utf8.RuneCountInString(x.Name) > 80 || strings.ContainsAny(x.Name, "\"<>\\;") ||
		strings.IndexFunc(x.Name, unicode.IsControl) >= 0 {
		return ErrNameInvalid
	}
	if _, ok, err := access.GetDepartment(ctx, q, x.DepartmentID); err != nil {
		return err
	} else if !ok {
		return ErrDepartment
	}
	x.TimeZone = strings.TrimSpace(x.TimeZone)
	if x.TimeZone != "" {
		if _, err := time.LoadLocation(x.TimeZone); err != nil || x.TimeZone == "Local" {
			return ErrTimeZoneInvalid
		}
	}
	if x.Code != "" {
		if !reCode.MatchString(x.Code) {
			return ErrCodeInvalid
		}
		n, err := count(ctx, q, `SELECT COUNT(*) FROM schedules WHERE code = ? AND id <> ?`, x.Code, x.ID)
		if err != nil {
			return err
		}
		if n > 0 {
			return ErrCodeTaken
		}
	}
	var err error
	if x.Hours, err = checkRanges(x.Hours); err != nil {
		return err
	}
	if x.Breaks, err = checkRanges(x.Breaks); err != nil {
		return err
	}
	if x.Holidays, err = checkHolidays(x.Holidays); err != nil {
		return err
	}
	if x.OpenDays, err = checkOpenDays(x.OpenDays); err != nil {
		return err
	}
	for _, h := range x.Holidays {
		if err := announcements.Check(ctx, q, x.DepartmentID, h.Prompt); errors.Is(err, announcements.ErrInvalid) {
			return ErrAnnouncementInvalid
		} else if err != nil {
			return err
		}
	}
	sets := []string{}
	for _, id := range x.HolidaySets {
		if _, ok := GetSet(id); !ok {
			return ErrSetUnknown
		}
		if !slices.Contains(sets, id) {
			sets = append(sets, id)
		}
	}
	if len(sets) > 10 {
		return ErrSetUnknown
	}
	x.HolidaySets = sets
	return nil
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Create adds a schedule.
func (s *Store) Create(ctx context.Context, tx *store.Tx, x Schedule) (int64, error) {
	if err := check(ctx, tx, &x); err != nil {
		return 0, err
	}
	now := store.TimeValue(s.now())
	id, err := tx.Insert(ctx, `INSERT INTO schedules (department_id, name, time_zone, department_hours, code, hours, breaks,
		holidays, holiday_sets, open_days, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		x.DepartmentID, x.Name, x.TimeZone, boolInt(x.DepartmentHours), x.Code, jsonText(x.Hours), jsonText(x.Breaks),
		jsonText(x.Holidays), jsonText(x.HolidaySets), jsonText(x.OpenDays), now, now)
	if err != nil {
		return 0, err
	}
	return id, s.oneDepartmentHours(ctx, tx, id, x)
}

// oneDepartmentHours keeps one schedule per department as its hours.
func (s *Store) oneDepartmentHours(ctx context.Context, tx *store.Tx, id int64, x Schedule) error {
	if !x.DepartmentHours {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE schedules SET department_hours = 0 WHERE department_id = ? AND id <> ?`, x.DepartmentID, id)
	return err
}

// Update saves a schedule's settings; the override stays.
func (s *Store) Update(ctx context.Context, tx *store.Tx, x Schedule) error {
	if err := check(ctx, tx, &x); err != nil {
		return err
	}
	if err := checkMove(ctx, tx, x.ID, x.DepartmentID); err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `UPDATE schedules SET department_id = ?, name = ?, time_zone = ?, department_hours = ?, code = ?,
		hours = ?, breaks = ?, holidays = ?, holiday_sets = ?, open_days = ?, updated_at = ? WHERE id = ?`,
		x.DepartmentID, x.Name, x.TimeZone, boolInt(x.DepartmentHours), x.Code, jsonText(x.Hours), jsonText(x.Breaks),
		jsonText(x.Holidays), jsonText(x.HolidaySets), jsonText(x.OpenDays), store.TimeValue(s.now()), x.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return s.oneDepartmentHours(ctx, tx, x.ID, x)
}

// checkMove refuses, in multi-company mode, to move a schedule to the
// department dept while a DID, an inbound rule, an IVR menu, a live chat
// widget, a queue, a ring group or an SMS number of another department
// follows it: that company's calls and chats would follow hours,
// overrides and feature codes another company controls.
func checkMove(ctx context.Context, tx *store.Tx, id, dept int64) error {
	var old int64
	if err := tx.QueryRow(ctx, `SELECT department_id FROM schedules WHERE id = ?`, id).Scan(&old); err != nil || old == dept {
		return nil
	}
	multi, err := access.MultiCompany(ctx, tx)
	if err != nil || !multi {
		return err
	}
	text := strconv.FormatInt(id, 10)
	for _, q := range []string{
		`SELECT COUNT(*) FROM dids WHERE schedule_id = ? AND department_id <> ?`,
		`SELECT COUNT(*) FROM inbound_rules r JOIN dids d ON d.id = r.did_id WHERE r.schedule_id = ? AND d.department_id <> ?`,
		`SELECT COUNT(*) FROM ivr_menus WHERE schedule_id = ? AND department_id <> ?`,
		`SELECT COUNT(*) FROM chat_widgets WHERE schedule_id = ? AND department_id <> ?`,
		`SELECT COUNT(*) FROM queues WHERE schedule_id = ? AND department_id <> ?`,
		`SELECT COUNT(*) FROM ring_groups WHERE schedule_id = ? AND department_id <> ?`,
		`SELECT COUNT(*) FROM chat_sms_numbers WHERE schedule_id = ? AND department_id <> ?`,
	} {
		var n int
		if err := tx.QueryRow(ctx, q, text, dept).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrUsedElsewhere
		}
	}
	return nil
}

// Uses lists what sends calls or chats by a schedule.
func Uses(ctx context.Context, q store.Querier, id int64) ([]Use, error) {
	text := strconv.FormatInt(id, 10)
	out := []Use{}
	for _, u := range []struct{ kind, query string }{
		{UseDID, `SELECT id, CASE WHEN name = '' THEN number ELSE name END FROM dids WHERE schedule_id = ? ORDER BY number`},
		{UseInboundRule, `SELECT id, CASE WHEN name = '' THEN caller_pattern ELSE name END FROM inbound_rules WHERE schedule_id = ? ORDER BY did_id, position`},
		{UseIVRMenu, `SELECT id, name FROM ivr_menus WHERE schedule_id = ? ORDER BY number`},
		{UseLiveChatWidget, `SELECT id, name FROM chat_widgets WHERE schedule_id = ? ORDER BY name, id`},
		{UseQueue, `SELECT id, name FROM queues WHERE schedule_id = ? ORDER BY number`},
		{UseRingGroup, `SELECT id, name FROM ring_groups WHERE schedule_id = ? ORDER BY number`},
		{UseSMSNumber, `SELECT n.id, d.number FROM chat_sms_numbers n JOIN dids d ON d.id = n.did_id WHERE n.schedule_id = ? ORDER BY d.number`},
	} {
		rows, err := q.Query(ctx, u.query, text)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var rid int64
			var name string
			if err := rows.Scan(&rid, &name); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, Use{Kind: u.kind, ID: strconv.FormatInt(rid, 10), Name: name})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Delete removes a schedule nothing uses.
func (s *Store) Delete(ctx context.Context, tx *store.Tx, id int64) error {
	uses, err := Uses(ctx, tx, id)
	if err != nil {
		return err
	}
	if len(uses) > 0 {
		return ErrInUse
	}
	res, err := tx.Exec(ctx, `DELETE FROM schedules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// The states an override may set.
var overrideStates = []engine.HoursState{engine.HoursOpen, engine.HoursClosed, engine.HoursBreak, engine.HoursHoliday}

// SetOverride opens or closes a schedule by hand until a moment (nil:
// until it is taken back). by names who did it.
func (s *Store) SetOverride(ctx context.Context, tx *store.Tx, id int64, state engine.HoursState, until *time.Time, by string) error {
	if !slices.Contains(overrideStates, state) {
		return ErrOverrideInvalid
	}
	now := s.now()
	var u any
	if until != nil {
		if !until.After(now) || until.Sub(now) > 366*24*time.Hour {
			return ErrOverrideInvalid
		}
		u = store.TimeValue(*until)
	}
	res, err := tx.Exec(ctx, `UPDATE schedules SET override_state = ?, override_until = ?, override_by = ?, override_at = ?,
		updated_at = ? WHERE id = ?`, string(state), u, by, store.TimeValue(now), store.TimeValue(now), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ClearOverride makes a schedule follow its rules again.
func (s *Store) ClearOverride(ctx context.Context, tx *store.Tx, id int64) error {
	now := store.TimeValue(s.now())
	res, err := tx.Exec(ctx, `UPDATE schedules SET override_state = '', override_until = NULL, override_by = '',
		override_at = NULL, updated_at = ? WHERE id = ?`, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Location is the zone a schedule is read in: its own, else its
// department's, else the server's.
func Location(ctx context.Context, q store.Querier, x Schedule) *time.Location {
	return locationIn(x, departmentZone(ctx, q, x.DepartmentID))
}

// locationIn is Location with the department's zone given.
func locationIn(x Schedule, departmentZone string) *time.Location {
	for _, name := range []string{x.TimeZone, departmentZone} {
		if name == "" {
			continue
		}
		if loc, err := time.LoadLocation(name); err == nil {
			return loc
		}
	}
	return serverzone.Location()
}

func departmentZone(ctx context.Context, q store.Querier, id int64) string {
	d, ok, err := access.GetDepartment(ctx, q, id)
	if err != nil || !ok {
		return ""
	}
	return d.TimeZone
}

// HoursState answers the engine: the state of a schedule at a moment,
// from memory after the first question since a change.
func (s *Store) HoursState(ctx context.Context, id string, at time.Time) (engine.HoursState, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return "", ErrNotFound
	}
	all, err := s.cache.Get(ctx)
	if err != nil {
		return "", err
	}
	c, ok := all[n]
	if !ok {
		return "", ErrNotFound
	}
	return c.s.HoursAt(at, c.loc), nil
}

// HolidayPrompt answers what a schedule's holiday plays at a moment
// (Schedule.HolidayPromptAt), from memory as HoursState; "" for nothing.
func (s *Store) HolidayPrompt(ctx context.Context, id string, at time.Time) string {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return ""
	}
	all, err := s.cache.Get(ctx)
	if err != nil {
		return ""
	}
	c, ok := all[n]
	if !ok {
		return ""
	}
	return c.s.HolidayPromptAt(at, c.loc)
}

func init() {
	announcements.RegisterUse(func(ctx context.Context, q store.Querier, add func(string, announcements.Use)) error {
		all, _, err := List(ctx, q, access.Scope{All: true}, 0, 1_000_000, 0)
		for _, x := range all {
			for _, h := range x.Holidays {
				add(h.Prompt, announcements.Use{Kind: "schedule", ID: strconv.FormatInt(x.ID, 10), Name: x.Name, DepartmentID: x.DepartmentID})
			}
		}
		return err
	})
}

// OpenBetween answers whether a schedule was open at some minute between
// two moments (Schedule.OpenBetween), from memory as HoursState.
func (s *Store) OpenBetween(ctx context.Context, id string, from, to time.Time) (bool, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return false, ErrNotFound
	}
	all, err := s.cache.Get(ctx)
	if err != nil {
		return false, err
	}
	c, ok := all[n]
	if !ok {
		return false, ErrNotFound
	}
	return c.s.OpenBetween(from, to, c.loc), nil
}

// load reads every schedule and the departments' time zones, the zones
// in one query.
func (s *Store) load(ctx context.Context) (map[int64]cached, error) {
	list, _, err := List(ctx, s.db, access.Scope{All: true}, 0, 1000000, 0)
	if err != nil {
		return nil, err
	}
	depts, _, err := access.ListDepartments(ctx, s.db, access.Scope{All: true}, 1000000, 0)
	if err != nil {
		return nil, err
	}
	zones := make(map[int64]string, len(depts))
	for _, d := range depts {
		zones[d.ID] = d.TimeZone
	}
	m := make(map[int64]cached, len(list))
	for _, x := range list {
		m[x.ID] = cached{s: x, loc: locationIn(x, zones[x.DepartmentID])}
	}
	return m, nil
}
