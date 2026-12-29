package forwarding

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// The refusals of this package, as calling.Problem values: an HTTP status
// and a code with the text api_errors.<code> in every language file.
var (
	ErrStatusInvalid   = &calling.Problem{Status: http.StatusBadRequest, Code: "status_invalid"}
	ErrMessageInvalid  = &calling.Problem{Status: http.StatusBadRequest, Code: "status_message_invalid"}
	ErrUntilInvalid    = &calling.Problem{Status: http.StatusBadRequest, Code: "status_until_invalid"}
	ErrTargetInvalid   = &calling.Problem{Status: http.StatusBadRequest, Code: "forward_target_invalid"}
	ErrTargetEmergency = &calling.Problem{Status: http.StatusBadRequest, Code: "forward_target_emergency"}
	ErrTargetHelpLine  = &calling.Problem{Status: http.StatusBadRequest, Code: "forward_target_help_line"}
	ErrProfileInvalid  = &calling.Problem{Status: http.StatusBadRequest, Code: "status_profile_invalid"}
	ErrHoursInvalid    = &calling.Problem{Status: http.StatusBadRequest, Code: "hours_invalid"}
	// ErrNoOfficeHours: the extension's department has no office hours of
	// its own to follow (#322)
	ErrNoOfficeHours      = &calling.Problem{Status: http.StatusBadRequest, Code: "department_hours_missing"}
	ErrExceptionNotFound  = &calling.Problem{Status: http.StatusNotFound, Code: "forward_exception_not_found"}
	ErrScheduleNotFound   = &calling.Problem{Status: http.StatusNotFound, Code: "status_schedule_not_found"}
	ErrFeatureCodeInvalid = &calling.Problem{Status: http.StatusBadRequest, Code: "feature_code_invalid"}
	ErrFeatureCodeTaken   = &calling.Problem{Status: http.StatusConflict, Code: "feature_code_taken"}
	ErrFeatureCodeMissing = &calling.Problem{Status: http.StatusNotFound, Code: "feature_code_not_found"}
	ErrNoExtension        = &calling.Problem{Status: http.StatusNotFound, Code: "no_extension"}
)

func init() {
	// A rule or exception that forwards to a destination goes with it: it
	// forwards nowhere then (the status rule) or no longer exists (the
	// exception).
	calling.RegisterDestinationColumns(calling.DestinationColumns{Table: "status_forwards", KindColumn: "target_kind",
		IDColumn: "target_id", OnRelease: calling.ReleaseDelete, Department: calling.ExtensionDepartment("status_forwards"),
		Owner: calling.KindExtension, OwnerID: "extension_id"})
	calling.RegisterDestinationColumns(calling.DestinationColumns{Table: "forward_exceptions", KindColumn: "target_kind",
		IDColumn: "target_id", OnRelease: calling.ReleaseDelete, Department: calling.ExtensionDepartment("forward_exceptions"),
		Owner: calling.KindExtension, OwnerID: "extension_id"})
}

// Refusals lists every refusal above, so a test can check each has its
// text.
var Refusals = []*calling.Problem{
	ErrStatusInvalid, ErrMessageInvalid, ErrUntilInvalid, ErrTargetInvalid, ErrProfileInvalid, ErrHoursInvalid,
	ErrExceptionNotFound, ErrScheduleNotFound, ErrFeatureCodeInvalid, ErrFeatureCodeTaken, ErrFeatureCodeMissing,
	ErrNoExtension, ErrNoOfficeHours, ErrForwardCase, ErrForwardNumber, ErrTargetBarred, ErrPhoneOutsideInvalid, ErrPhoneOutsidePerson,
}

// The settings keys of the system-wide names of the two custom statuses.
const (
	KeyCustom1Name = "forwarding.custom_1_name"
	KeyCustom2Name = "forwarding.custom_2_name"
)

// EventStatusChanged is the bus event of a status change. Data:
// extension_id, department_id, status, message, until (RFC 3339 or "")
// and by ("api", "dial_code", "voicemail_menu", "schedule" or "expiry").
const EventStatusChanged events.Type = "extension_status_changed"

// MaxMessage is the longest status message, in characters.
const MaxMessage = 120

// MaxExceptions is how many exceptions one extension may have.
const MaxExceptions = 50

// MaxScheduleEntries is how many schedule entries one extension may have.
const MaxScheduleEntries = 50

// Store reads and writes the tables of statuses and forwarding. It is the
// engine's Source and DialCodeSource: it keeps every extension's state and
// the feature codes in memory and reads them again after a write
// (Changed).
type Store struct {
	db  *store.DB
	bus *events.Bus
	now func() time.Time

	// cache is read again in the background after each change
	// (KeepCurrent), so the engine never waits for the database.
	cache *refresh.Cache[snapshot]

	mu sync.Mutex
	// byCode are the statuses people set by phone: they win over a reading
	// from before their write (#369)
	byCode map[string]heldStatus
	holds  uint64 // counts them
	// afterTickRead and beforeCodeWrite are test hooks: after Tick read
	// the ended statuses, before a dial code's status is written.
	afterTickRead, beforeCodeWrite func()

	onChange []func()

	// scheduleOff stops the status schedule (NEOPBX_STATUS_SCHEDULE=off);
	// temporary statuses still end.
	scheduleOff bool
	// hours answers the state of the departments' office hours.
	hours engine.HoursSource
}

// snapshot is what the engine needs.
type snapshot struct {
	states map[string]State
	codes  []engine.FeatureCode
}

// heldStatus is a status somebody set by phone. hold tells one from another,
// since is the change that has it in the store, 0 while it is not committed.
type heldStatus struct {
	status      Status
	hold, since uint64
}

var (
	_ Source                = (*Store)(nil)
	_ engine.DialCodeSource = (*Store)(nil)
)

// New returns the store. bus gets EventStatusChanged; nil drops it.
func New(db *store.DB, bus *events.Bus) *Store {
	s := &Store{db: db, bus: bus, now: time.Now, byCode: map[string]heldStatus{}}
	s.cache = refresh.New("forwarding", s.read)
	return s
}

// SetSchedule turns the status schedule on or off (NEOPBX_STATUS_SCHEDULE).
// Off, Run applies no schedule entry; temporary statuses still end.
func (s *Store) SetSchedule(on bool) {
	s.mu.Lock()
	s.scheduleOff = !on
	s.mu.Unlock()
}

// SetHours gives the store the office hours statuses follow
// (HoursStatuses); without them no status follows any.
func (s *Store) SetHours(h engine.HoursSource) {
	s.mu.Lock()
	s.hours = h
	s.mu.Unlock()
}

// SetClock replaces the store's clock, for tests.
func (s *Store) SetClock(now func() time.Time) { s.now = now }

// OnChange adds a function Changed runs.
func (s *Store) OnChange(fn func()) { s.onChange = append(s.onChange, fn) }

// KeepCurrent keeps the engine's reading current until ctx ends; the server
// runs it as a job. Without it the next question after a change reads.
func (s *Store) KeepCurrent(ctx context.Context) { s.cache.Run(ctx) }

// Behind is since when the engine's reading lacks a change, and why.
func (s *Store) Behind() (since time.Time, err error) { return s.cache.Behind() }

// Changed says that a write was committed: the statuses and codes are read
// again.
func (s *Store) Changed() {
	s.cache.Invalidate()
	for _, fn := range s.onChange {
		fn()
	}
}

func (s *Store) read(ctx context.Context) (snapshot, error) {
	var snap snapshot
	err := s.db.InSnapshot(ctx, func(tx *store.Tx) error {
		var err error
		if snap.states, err = readStates(ctx, tx); err != nil {
			return err
		}
		snap.codes, err = readCodes(ctx, tx)
		return err
	})
	return snap, err
}

// State returns an extension's state for the engine, from memory.
func (s *Store) State(ctx context.Context, extensionID string) (State, error) {
	snap, has, err := s.cache.Read(ctx)
	if err != nil {
		return State{}, err
	}
	st, ok := snap.states[extensionID]
	if !ok {
		st = DefaultState(extensionID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if held, ok := s.byCode[extensionID]; ok {
		if held.since != 0 && held.since <= has {
			delete(s.byCode, extensionID)
		} else {
			st.Status, st.Until, st.RevertTo = held.status, time.Time{}, ""
		}
	}
	return st, nil
}

// FreshState is State for what runs outside the engine: it includes every
// change before it, unless the database does not answer.
func (s *Store) FreshState(ctx context.Context, extensionID string) (State, error) {
	if _, err := s.cache.FreshOrLast(ctx, 5*time.Second); err != nil {
		return State{}, err
	}
	return s.State(ctx, extensionID)
}

// FeatureCodes returns the codes that are on, from memory.
func (s *Store) FeatureCodes(ctx context.Context) ([]engine.FeatureCode, error) {
	snap, err := s.cache.Get(ctx)
	return snap.codes, err
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// zone returns the zone of a department's name, else the server's.
func zone(name string) *time.Location {
	if name != "" {
		if loc, err := time.LoadLocation(name); err == nil {
			return loc
		}
	}
	return serverzone.Location()
}

// readStates reads every saved state.
func readStates(ctx context.Context, q store.Querier) (map[string]State, error) {
	out := map[string]State{}
	rows, err := q.Query(ctx, `SELECT s.extension_id, s.status, s.until_at, s.revert_to, s.mobile_number, s.mobile_confirm, d.time_zone
		FROM extension_status s JOIN extensions e ON e.id = s.extension_id JOIN departments d ON d.id = e.department_id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var st State
		var until httpx.Time
		var status, revert, tz string
		var confirm int
		if err := rows.Scan(&id, &status, &until, &revert, &st.MobileNumber, &confirm, &tz); err != nil {
			rows.Close()
			return nil, err
		}
		st.ExtensionID, st.Status, st.Until, st.RevertTo = idText(id), Status(status), until.Time, Status(revert)
		st.MobileConfirm, st.Location = confirm != 0, zone(tz)
		out[st.ExtensionID] = st
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	get := func(id int64) State {
		k := idText(id)
		st, ok := out[k]
		if !ok {
			st = DefaultState(k)
		}
		return st
	}
	profiles, err := readProfiles(ctx, q, 0)
	if err != nil {
		return nil, err
	}
	for id, ps := range profiles {
		st := get(id)
		st.Profiles = map[Status]Profile{}
		for _, p := range ps {
			st.Profiles[p.Status] = p
		}
		out[st.ExtensionID] = st
	}
	if err := readForwards(ctx, q, get, func(st State) { out[st.ExtensionID] = st }); err != nil {
		return nil, err
	}
	exc, err := readExceptions(ctx, q, 0)
	if err != nil {
		return nil, err
	}
	for _, x := range exc {
		st := get(x.ExtensionID)
		st.Exceptions = append(st.Exceptions, x)
		out[st.ExtensionID] = st
	}
	if len(exc) == 0 {
		return out, nil
	}
	// The zone and the office hours the exceptions are read in, also of an
	// extension that never had a status of its own
	rows, err = q.Query(ctx, `SELECT e.id, d.time_zone, COALESCE(s.id, 0) FROM extensions e JOIN departments d ON d.id = e.department_id
		LEFT JOIN schedules s ON s.department_id = d.id AND s.department_hours = 1
		WHERE e.id IN (SELECT extension_id FROM forward_exceptions)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, schedule int64
		var tz string
		if err := rows.Scan(&id, &tz, &schedule); err != nil {
			return nil, err
		}
		st := get(id)
		st.Location = zone(tz)
		if schedule != 0 {
			st.Schedule = idText(schedule)
		}
		out[st.ExtensionID] = st
	}
	return out, rows.Err()
}

// departmentHours is the id of the office hours of an extension's
// department, 0 when it has none.
func departmentHours(ctx context.Context, q store.Querier, extensionID int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT s.id FROM schedules s JOIN extensions e ON e.department_id = s.department_id
		WHERE e.id = ? AND s.department_hours = 1`, extensionID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// readProfiles reads the saved profiles with their rules, of one
// extension or (0) of all.
func readProfiles(ctx context.Context, q store.Querier, extensionID int64) (map[int64][]Profile, error) {
	where, args := "", []any{}
	if extensionID != 0 {
		where, args = " WHERE extension_id = ?", []any{extensionID}
	}
	rows, err := q.Query(ctx, `SELECT extension_id, status, no_answer_seconds, ring_devices, ring_mobile, accept_multiple_calls, push,
		ignore_ring_group_calls, queues FROM status_profiles`+where, args...)
	if err != nil {
		return nil, err
	}
	byExt := map[int64]map[Status]*Profile{}
	for rows.Next() {
		var id int64
		var p Profile
		var status string
		var ring, mobile, multi, push, ignore int
		if err := rows.Scan(&id, &status, &p.NoAnswerSeconds, &ring, &mobile, &multi, &push, &ignore, &p.Queues); err != nil {
			rows.Close()
			return nil, err
		}
		p.Status = Status(status)
		p.RingDevices, p.RingMobile, p.AcceptMultipleCalls, p.Push, p.IgnoreRingGroupCalls = ring != 0, mobile != 0, multi != 0, push != 0, ignore != 0
		if byExt[id] == nil {
			byExt[id] = map[Status]*Profile{}
		}
		byExt[id][p.Status] = &p
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.Query(ctx, `SELECT extension_id, status, condition, caller, target_kind, target_id FROM status_forwards`+where, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var status, cond, caller string
		var t Target
		if err := rows.Scan(&id, &status, &cond, &caller, &t.Kind, &t.ID); err != nil {
			rows.Close()
			return nil, err
		}
		if byExt[id] == nil {
			byExt[id] = map[Status]*Profile{}
		}
		p := byExt[id][Status(status)]
		if p == nil {
			d := DefaultProfile(Status(status))
			p = &d
			byExt[id][Status(status)] = p
		}
		rule := p.Forward.For(Condition(cond))
		tt := t
		if Caller(caller) == External {
			rule.External = &tt
		} else {
			rule.Internal = &tt
		}
		p.Forward.set(Condition(cond), rule)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[int64][]Profile{}
	for id, m := range byExt {
		for _, st := range Statuses {
			if p := m[st]; p != nil {
				out[id] = append(out[id], *p)
			}
		}
	}
	return out, nil
}

const exceptionColumns = `id, extension_id, position, name, caller_pattern, did, days, from_time, to_time, hours_when, skip_holidays, rebound, target_kind, target_id, created_at, updated_at`

func scanException(s interface{ Scan(...any) error }) (Exception, error) {
	var x Exception
	var days string
	var skip, rebound int
	err := s.Scan(&x.ID, &x.ExtensionID, &x.Position, &x.Name, &x.CallerPattern, &x.DID, &days, &x.Hours.From, &x.Hours.To,
		&x.Hours.When, &skip, &rebound, &x.Destination.Kind, &x.Destination.ID, &x.CreatedAt, &x.UpdatedAt)
	x.Hours.Days, x.Hours.SkipHolidays, x.Rebound = parseDays(days), skip != 0, rebound != 0
	return x, err
}

// readExceptions reads the exceptions of one extension or (0) of all, in
// order.
func readExceptions(ctx context.Context, q store.Querier, extensionID int64) ([]Exception, error) {
	where, args := "", []any{}
	if extensionID != 0 {
		where, args = " WHERE extension_id = ?", []any{extensionID}
	}
	rows, err := q.Query(ctx, `SELECT `+exceptionColumns+` FROM forward_exceptions`+where+` ORDER BY extension_id, position, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Exception{}
	for rows.Next() {
		x, err := scanException(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func parseDays(s string) []int {
	out := []int{}
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(p); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func formatDays(days []int) string {
	parts := make([]string, len(days))
	for i, d := range days {
		parts[i] = strconv.Itoa(d)
	}
	return strings.Join(parts, ",")
}

// readCodes reads the feature codes that are on.
func readCodes(ctx context.Context, q store.Querier) ([]engine.FeatureCode, error) {
	rows, err := q.Query(ctx, `SELECT feature, code FROM feature_codes WHERE enabled = 1 ORDER BY code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []engine.FeatureCode
	for rows.Next() {
		var c engine.FeatureCode
		if err := rows.Scan(&c.Feature, &c.Code); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// StatusInfo is an extension's status as the API answers it.
type StatusInfo struct {
	ExtensionID  int64       `json:"extension_id,string"`
	Number       string      `json:"number"`
	Name         string      `json:"name"`
	DepartmentID int64       `json:"department_id,string"`
	Status       Status      `json:"status"`
	Message      string      `json:"message"`
	Until        *httpx.Time `json:"until"`
	RevertTo     string      `json:"revert_to"`
	// OnCall is set while the extension is on a call: people see it as
	// busy, whatever its status.
	OnCall    bool        `json:"on_call"`
	Names     Names       `json:"names"`
	ChangedAt *httpx.Time `json:"changed_at"`
}

// Names are the names of the two custom statuses: the extension's own,
// else the server's, else "" (the console's default words).
type Names struct {
	Custom1 string `json:"custom_1"`
	Custom2 string `json:"custom_2"`
}

func config(ctx context.Context, q store.Querier, key string) (string, error) {
	var v string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// ServerNames returns the server's names of the custom statuses.
func ServerNames(ctx context.Context, q store.Querier) (Names, error) {
	a, err := config(ctx, q, KeyCustom1Name)
	if err != nil {
		return Names{}, err
	}
	b, err := config(ctx, q, KeyCustom2Name)
	return Names{Custom1: a, Custom2: b}, err
}

// SetServerNames saves the server's names of the custom statuses.
func SetServerNames(ctx context.Context, tx *store.Tx, n Names, now time.Time) error {
	if err := checkStatusName(n.Custom1); err != nil {
		return err
	}
	if err := checkStatusName(n.Custom2); err != nil {
		return err
	}
	for k, v := range map[string]string{KeyCustom1Name: n.Custom1, KeyCustom2Name: n.Custom2} {
		if err := store.PutConfig(ctx, tx, k, v, now); err != nil {
			return err
		}
	}
	return nil
}

func checkStatusName(n string) error {
	if n != strings.TrimSpace(n) || utf8.RuneCountInString(n) > 40 || !utf8.ValidString(n) ||
		strings.ContainsFunc(n, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return ErrProfileInvalid
	}
	return nil
}

func checkMessage(m string) error {
	if utf8.RuneCountInString(m) > MaxMessage || !utf8.ValidString(m) ||
		strings.ContainsFunc(m, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return ErrMessageInvalid
	}
	return nil
}

// statusColumns reads the status of extensions joined as e with their
// saved row as s (which may be missing).
const statusColumns = `e.id, e.number, e.name, e.department_id, COALESCE(s.status, 'available'), COALESCE(s.message, ''),
	s.until_at, COALESCE(s.revert_to, ''), COALESCE(s.custom_1_name, ''), COALESCE(s.custom_2_name, ''), s.changed_at`

func scanStatus(sc interface{ Scan(...any) error }, server Names, now time.Time) (StatusInfo, error) {
	var x StatusInfo
	var status string
	var until, changed httpx.Time
	err := sc.Scan(&x.ExtensionID, &x.Number, &x.Name, &x.DepartmentID, &status, &x.Message, &until, &x.RevertTo,
		&x.Names.Custom1, &x.Names.Custom2, &changed)
	x.Status = Status(status)
	if !until.IsZero() {
		if !now.Before(until.Time) && Status(x.RevertTo).Valid() {
			// The temporary status ended; the job writes it back soon.
			x.Status, x.Message, x.RevertTo = Status(x.RevertTo), "", ""
		} else {
			x.Until = &until
		}
	}
	if x.Until == nil {
		x.RevertTo = ""
	}
	x.ChangedAt = changed.Ptr()
	if x.Names.Custom1 == "" {
		x.Names.Custom1 = server.Custom1
	}
	if x.Names.Custom2 == "" {
		x.Names.Custom2 = server.Custom2
	}
	return x, err
}

// GetStatus reads the status of one extension.
func (s *Store) GetStatus(ctx context.Context, q store.Querier, extensionID int64) (StatusInfo, error) {
	server, err := ServerNames(ctx, q)
	if err != nil {
		return StatusInfo{}, err
	}
	x, err := scanStatus(q.QueryRow(ctx, `SELECT `+statusColumns+` FROM extensions e
		LEFT JOIN extension_status s ON s.extension_id = e.id WHERE e.id = ?`, extensionID), server, s.now())
	if errors.Is(err, sql.ErrNoRows) {
		return x, calling.ErrExtensionNotFound
	}
	return x, err
}

// ListStatuses lists the statuses of the extensions in scope, by number,
// of one status when status is not "".
func (s *Store) ListStatuses(ctx context.Context, q store.Querier, scope access.Scope, status Status, limit, offset int) ([]StatusInfo, int, error) {
	server, err := ServerNames(ctx, q)
	if err != nil {
		return nil, 0, err
	}
	cond, args := scope.SQL("e.department_id")
	if status != "" {
		// The status each item shows (scanStatus): a temporary one that
		// ended shows the status it reverts to, also before the job
		// writes it (#369)
		valid := make([]string, len(Statuses))
		args = append(args, store.TimeValue(s.now()))
		for i, st := range Statuses {
			valid[i] = "?"
			args = append(args, string(st))
		}
		cond += ` AND (CASE WHEN s.until_at IS NOT NULL AND s.until_at <= ? AND s.revert_to IN (` + strings.Join(valid, ", ") + `)
			THEN s.revert_to ELSE COALESCE(s.status, 'available') END) = ?`
		args = append(args, string(status))
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM extensions e LEFT JOIN extension_status s ON s.extension_id = e.id WHERE `+cond,
		args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+statusColumns+` FROM extensions e LEFT JOIN extension_status s ON s.extension_id = e.id
		WHERE `+cond+` ORDER BY e.number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []StatusInfo{}
	now := s.now()
	for rows.Next() {
		x, err := scanStatus(rows, server, now)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, x)
	}
	return out, total, rows.Err()
}

// StatusChange is a change of an extension's status. Until ends a
// temporary status, after which the extension has RevertTo (the status it
// had before when empty).
type StatusChange struct {
	Status   Status
	Message  string
	Until    time.Time
	RevertTo Status
	// By says what made the change: "api", "dial_code", "voicemail_menu",
	// "schedule" or
	// "expiry". It goes into the bus event.
	By string
}

// ByOfficeHours is StatusChange.By of a status the office hours set.
const ByOfficeHours = "office_hours"

// ensureRow makes the extension's status row if it has none.
func ensureRow(ctx context.Context, tx *store.Tx, extensionID int64, now time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO extension_status (extension_id, changed_at, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (extension_id) DO NOTHING`, extensionID, store.TimeValue(now), store.TimeValue(now))
	return err
}

// SetStatus changes an extension's status in the route's transaction and
// returns the status it had. Call Published after the commit.
func (s *Store) SetStatus(ctx context.Context, tx *store.Tx, extensionID int64, ch StatusChange) (StatusInfo, error) {
	now := s.now()
	if !ch.Status.Valid() {
		return StatusInfo{}, ErrStatusInvalid
	}
	if err := checkMessage(ch.Message); err != nil {
		return StatusInfo{}, err
	}
	before, err := s.GetStatus(ctx, tx, extensionID)
	if err != nil {
		return before, err
	}
	var until any
	revert := ""
	if !ch.Until.IsZero() {
		if !ch.Until.After(now) || ch.Until.After(now.AddDate(1, 0, 0)) {
			return before, ErrUntilInvalid
		}
		r := ch.RevertTo
		if r == "" {
			r = before.Status
		}
		if !r.Valid() {
			return before, ErrStatusInvalid
		}
		until, revert = store.TimeValue(ch.Until), string(r)
	} else if ch.RevertTo != "" {
		return before, ErrUntilInvalid
	}
	if err := ensureRow(ctx, tx, extensionID, now); err != nil {
		return before, err
	}
	_, err = tx.Exec(ctx, `UPDATE extension_status SET status = ?, message = ?, until_at = ?, revert_to = ?, changed_at = ?, updated_at = ?
		WHERE extension_id = ?`, string(ch.Status), ch.Message, until, revert, store.TimeValue(now), store.TimeValue(now), extensionID)
	if err != nil || until != nil || slices.Contains(automatic, ch.By) {
		return before, err
	}
	return before, s.holdOverHours(ctx, tx, extensionID, now)
}

// automatic are the values of StatusChange.By nobody chose at that moment.
var automatic = []string{ByOfficeHours, "expiry", "schedule"}

// holdOverHours keeps a status somebody set until the office hours next
// change: the state of now counts as applied, also when the hours changed
// a moment ago and the job has not seen it yet.
func (s *Store) holdOverHours(ctx context.Context, tx *store.Tx, extensionID int64, now time.Time) error {
	s.mu.Lock()
	source := s.hours
	s.mu.Unlock()
	if source == nil {
		return nil
	}
	id, err := departmentHours(ctx, tx, extensionID)
	if err != nil || id == 0 {
		return err
	}
	state, err := source.HoursState(ctx, idText(id), now)
	if err != nil {
		return nil // the job asks again
	}
	_, err = tx.Exec(ctx, `UPDATE extension_status SET hours_applied = ? WHERE extension_id = ? AND hours_follow = 1`, string(state), extensionID)
	return err
}

// Publish sends the bus event of a status change, after the commit.
func (s *Store) Publish(info StatusInfo, by string) {
	until := ""
	if info.Until != nil {
		until = httpx.ISOTime(info.Until.Time)
	}
	s.bus.Publish(events.Event{Type: EventStatusChanged, Data: map[string]string{
		"extension_id": idText(info.ExtensionID), "extension": info.Number, "department_id": idText(info.DepartmentID),
		"status": string(info.Status), "message": info.Message, "until": until, "by": by,
	}})
}

// Forwarding is the forwarding settings of an extension: its mobile, the
// names of its custom statuses and what each status does.
type Forwarding struct {
	ExtensionID   int64     `json:"extension_id,string"`
	MobileNumber  string    `json:"mobile_number"`
	MobileConfirm bool      `json:"mobile_confirm"`
	Custom1Name   string    `json:"custom_1_name"`
	Custom2Name   string    `json:"custom_2_name"`
	Profiles      []Profile `json:"profiles"`
	// OfficeHours are the statuses the department's office hours set;
	// HasOfficeHours says whether it has office hours of its own.
	OfficeHours    HoursStatuses `json:"office_hours"`
	HasOfficeHours bool          `json:"has_office_hours"`
	// Forwards are the person's call forwards, changed one by one
	// (SetForward) and not part of the settings' version.
	Forwards CallForwards `json:"forwards"`
	// ForwardedCaller is what a call that goes on outside shows, the
	// extension's own setting (calling.Extension.ForwardedCaller).
	ForwardedCaller string `json:"forwarded_caller"`
	// PhoneOutside is whether the phone of an extension without a person may
	// forward outside by dial code (server, on or off), and PhoneOutsideServer
	// the server's setting; both are left out for an extension with a person.
	PhoneOutside       string `json:"phone_forwards_outside,omitempty"`
	PhoneOutsideServer *bool  `json:"phones_forward_outside,omitempty"`
	// UpdatedAt is the settings' version for If-Match: when they were
	// last saved, the extension's creation before the first save (#890).
	UpdatedAt httpx.Time `json:"updated_at"`
}

// GetForwarding reads the forwarding settings of an extension, with a
// profile for every status.
func GetForwarding(ctx context.Context, q store.Querier, extensionID int64) (Forwarding, error) {
	f := Forwarding{ExtensionID: extensionID, OfficeHours: HoursStatuses{Open: Available, Closed: DND, Break: Away}}
	x, err := calling.GetExtension(ctx, q, extensionID)
	if err != nil {
		return f, err
	}
	f.ForwardedCaller = x.ForwardedCaller
	if x.AccountID == nil {
		if f.PhoneOutside, _, err = phoneChoice(ctx, q, extensionID, ""); err != nil {
			return f, err
		}
		allowed, err := PhonesOutside(ctx, q)
		if err != nil {
			return f, err
		}
		f.PhoneOutsideServer = &allowed
	}
	err = q.QueryRow(ctx, `SELECT mobile_number, mobile_confirm, custom_1_name, custom_2_name, hours_follow, hours_open, hours_closed,
		hours_break, forwarding_updated_at FROM extension_status WHERE extension_id = ?`, extensionID).Scan(&f.MobileNumber,
		&f.MobileConfirm, &f.Custom1Name, &f.Custom2Name, &f.OfficeHours.Enabled, &f.OfficeHours.Open, &f.OfficeHours.Closed,
		&f.OfficeHours.Break, &f.UpdatedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return f, err
	}
	if f.UpdatedAt.IsZero() {
		f.UpdatedAt = x.CreatedAt
	}
	hours, err := departmentHours(ctx, q, extensionID)
	if err != nil {
		return f, err
	}
	f.HasOfficeHours = hours != 0
	if f.Forwards, err = getForwards(ctx, q, extensionID); err != nil {
		return f, err
	}
	saved, err := readProfiles(ctx, q, extensionID)
	if err != nil {
		return f, err
	}
	byStatus := map[Status]Profile{}
	for _, p := range saved[extensionID] {
		byStatus[p.Status] = p
	}
	for _, st := range Statuses {
		p, ok := byStatus[st]
		if !ok {
			p = DefaultProfile(st)
		}
		f.Profiles = append(f.Profiles, p)
	}
	return f, nil
}

// ForwardingChange is a change of the forwarding settings; nil fields stay
// as they are. Profiles replace the profiles of their statuses.
type ForwardingChange struct {
	MobileNumber  *string
	MobileConfirm *bool
	Custom1Name   *string
	Custom2Name   *string
	Profiles      []Profile
	OfficeHours   *HoursStatuses
	// ForwardedCaller is the extension's calling.Extension.ForwardedCaller.
	ForwardedCaller *string
	// PhoneOutside is Forwarding.PhoneOutside. EndPhoneForwards goes with it.
	PhoneOutside *string
}

// UpdateForwarding saves a change of an extension's forwarding settings.
func (s *Store) UpdateForwarding(ctx context.Context, tx *store.Tx, extensionID int64, ch ForwardingChange) error {
	now := s.now()
	x, err := calling.GetExtension(ctx, tx, extensionID)
	if err != nil {
		return err
	}
	if ch.MobileNumber != nil {
		n, err := normalNumber(ctx, tx, *ch.MobileNumber)
		if err != nil {
			return refusedNumber(err, calling.ErrPhoneNumberInvalid)
		}
		ch.MobileNumber = &n
	}
	for _, n := range []*string{ch.Custom1Name, ch.Custom2Name} {
		if n != nil {
			if err := checkStatusName(*n); err != nil {
				return err
			}
		}
	}
	if ch.ForwardedCaller != nil {
		if err := calling.SetForwardedCaller(ctx, tx, extensionID, *ch.ForwardedCaller); err != nil {
			return err
		}
	}
	if ch.PhoneOutside != nil {
		if err := setPhoneOutside(ctx, tx, extensionID, *ch.PhoneOutside); err != nil {
			return err
		}
	}
	seen := map[Status]bool{}
	for i := range ch.Profiles {
		p := &ch.Profiles[i]
		if !p.Status.Valid() || seen[p.Status] || p.NoAnswerSeconds < 0 || p.NoAnswerSeconds > 600 ||
			(p.NoAnswerSeconds > 0 && p.NoAnswerSeconds < 5) || !slices.Contains(QueueModes, p.Queues) {
			return ErrProfileInvalid
		}
		seen[p.Status] = true
		for _, cond := range Conditions {
			rule := p.Forward.For(cond)
			for _, t := range []*Target{rule.Internal, rule.External} {
				if err := checkTarget(ctx, tx, x, t); err != nil {
					return err
				}
			}
		}
	}
	if h := ch.OfficeHours; h != nil {
		if !h.Open.Valid() || !h.Closed.Valid() || !h.Break.Valid() {
			return ErrStatusInvalid
		}
		if h.Enabled {
			// One that follows them already is saved with the rest of the
			// form, also after the department's office hours are gone
			before, err := GetForwarding(ctx, tx, extensionID)
			if err != nil {
				return err
			}
			if !before.HasOfficeHours && !before.OfficeHours.Enabled {
				return ErrNoOfficeHours
			}
		}
	}
	if err := ensureRow(ctx, tx, extensionID, now); err != nil {
		return err
	}
	if h := ch.OfficeHours; h != nil {
		// The job applies the state of now again after a change
		if _, err := tx.Exec(ctx, `UPDATE extension_status SET hours_applied = '' WHERE extension_id = ? AND
			(hours_follow <> ? OR hours_open <> ? OR hours_closed <> ? OR hours_break <> ?)`,
			extensionID, boolInt(h.Enabled), string(h.Open), string(h.Closed), string(h.Break)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE extension_status SET hours_follow = ?, hours_open = ?, hours_closed = ?, hours_break = ?
			WHERE extension_id = ?`, boolInt(h.Enabled), string(h.Open), string(h.Closed), string(h.Break), extensionID); err != nil {
			return err
		}
	}
	set := func(col string, v any) error {
		_, err := tx.Exec(ctx, `UPDATE extension_status SET `+col+` = ?, updated_at = ? WHERE extension_id = ?`, v, store.TimeValue(now), extensionID)
		return err
	}
	for col, v := range map[string]any{
		"mobile_number": ch.MobileNumber, "custom_1_name": ch.Custom1Name, "custom_2_name": ch.Custom2Name,
	} {
		if p, ok := v.(*string); ok && p != nil {
			if err := set(col, *p); err != nil {
				return err
			}
		}
	}
	if ch.MobileConfirm != nil {
		if err := set("mobile_confirm", boolInt(*ch.MobileConfirm)); err != nil {
			return err
		}
	}
	// The settings' new version (#890)
	if err := set("forwarding_updated_at", store.TimeValue(now)); err != nil {
		return err
	}
	for _, p := range ch.Profiles {
		if _, err := tx.Exec(ctx, `DELETE FROM status_profiles WHERE extension_id = ? AND status = ?`, extensionID, string(p.Status)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM status_forwards WHERE extension_id = ? AND status = ?`, extensionID, string(p.Status)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO status_profiles (extension_id, status, no_answer_seconds, ring_devices, ring_mobile,
			accept_multiple_calls, push, ignore_ring_group_calls, queues, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			extensionID, string(p.Status), p.NoAnswerSeconds, boolInt(p.RingDevices), boolInt(p.RingMobile),
			boolInt(p.AcceptMultipleCalls), boolInt(p.Push), boolInt(p.IgnoreRingGroupCalls), p.Queues, store.TimeValue(now)); err != nil {
			return err
		}
		for _, cond := range Conditions {
			rule := p.Forward.For(cond)
			for caller, t := range map[Caller]*Target{Internal: rule.Internal, External: rule.External} {
				if t == nil {
					continue
				}
				if _, err := tx.Exec(ctx, `INSERT INTO status_forwards (extension_id, status, condition, caller, target_kind, target_id)
					VALUES (?, ?, ?, ?, ?, ?)`, extensionID, string(p.Status), string(cond), string(caller), t.Kind, t.ID); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// refusedNumber says why normalNumber refused a number: an emergency
// number or a help line by name (#1402), anything else as other.
func refusedNumber(err, other error) error {
	if errors.Is(err, ErrTargetEmergency) || errors.Is(err, ErrTargetHelpLine) {
		return err
	}
	return other
}

// normalNumber turns an outside number as people type it into E.164; ""
// stays "". An emergency number or a help line is refused with
// ErrTargetEmergency or ErrTargetHelpLine.
func normalNumber(ctx context.Context, q store.Querier, n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" {
		return "", nil
	}
	plan, err := calling.Plan(ctx, q)
	if err != nil {
		return "", err
	}
	area, err := config(ctx, q, calling.KeyAreaCode)
	if err != nil {
		return "", err
	}
	// A short emergency number ("112") is no E.164 number: it is named
	// before the conversion would refuse it as just invalid.
	dialled := strings.Map(func(r rune) rune {
		if r == '+' || r == '*' || r == '#' || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, n)
	if _, ok := plan.Emergency(dialled); ok {
		return "", ErrTargetEmergency
	}
	e, err := plan.Dialled(n, area)
	if err != nil {
		return "", err
	}
	if _, ok := plan.Emergency(plan.Format(e, numbering.FormatNational)); ok || numbering.EmergencyAbroad(e) {
		return "", ErrTargetEmergency
	}
	if calling.IsHelpLine(ctx, q, e) {
		// A forwarding rule keeps its number where the console shows it;
		// a help line's number, also one of a site's own country, is kept
		// nowhere (decision P86, #2477).
		return "", ErrTargetHelpLine
	}
	return e, nil
}

// checkTarget checks a forwarding target of extension x and fills its id
// where the kind fixes it: my_mobile names x, an external number becomes
// E.164, busy has no id.
func checkTarget(ctx context.Context, q store.Querier, x calling.Extension, t *Target) error {
	if t == nil {
		return nil
	}
	switch t.Kind {
	case KindBusy:
		t.ID = ""
		return nil
	case KindMyMobile:
		t.ID = idText(x.ID)
		return nil
	case KindExternal:
		n, err := normalNumber(ctx, q, t.ID)
		if err != nil || n == "" {
			return refusedNumber(err, ErrTargetInvalid)
		}
		t.ID = n
		return nil
	}
	if !slices.Contains(calling.DestinationKinds(), t.Kind) {
		return ErrTargetInvalid
	}
	dest := calling.Destination{Kind: t.Kind, ID: t.ID}
	dept, err := calling.DestinationDepartment(ctx, q, dest)
	if err != nil {
		return ErrTargetInvalid
	}
	if t.Kind == calling.KindExtension && t.ID == idText(x.ID) {
		return ErrTargetInvalid
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return err
	}
	if multi && dept != x.DepartmentID {
		return ErrTargetInvalid
	}
	return nil
}

// TargetKinds lists the kinds a forwarding target may have.
func TargetKinds() []string {
	out := calling.DestinationKinds()
	out = append(out, KindExternal, KindMyMobile, KindBusy)
	sort.Strings(out)
	return slices.Compact(out)
}

// Exceptions.

// ListExceptions lists an extension's exceptions in order.
func ListExceptions(ctx context.Context, q store.Querier, extensionID int64) ([]Exception, error) {
	return readExceptions(ctx, q, extensionID)
}

// GetException reads one exception of an extension.
func GetException(ctx context.Context, q store.Querier, extensionID, id int64) (Exception, error) {
	x, err := scanException(q.QueryRow(ctx, `SELECT `+exceptionColumns+` FROM forward_exceptions WHERE id = ? AND extension_id = ?`, id, extensionID))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrExceptionNotFound
	}
	return x, err
}

func checkHours(h *Hours) error {
	sort.Ints(h.Days)
	h.Days = slices.Compact(h.Days)
	for _, d := range h.Days {
		if d < 1 || d > 7 {
			return ErrHoursInvalid
		}
	}
	if (h.From == "") != (h.To == "") {
		return ErrHoursInvalid
	}
	if h.From != "" {
		f, ok1 := ParseClock(h.From)
		t, ok2 := ParseClock(h.To)
		if !ok1 || !ok2 || f == t {
			return ErrHoursInvalid
		}
		h.From, h.To = FormatClock(f), FormatClock(t)
	}
	if h.Days == nil {
		h.Days = []int{}
	}
	if !slices.Contains(HoursWhen, h.When) || (h.When != "" && (len(h.Days) > 0 || h.From != "" || h.SkipHolidays)) {
		return ErrHoursInvalid
	}
	return nil
}

func (s *Store) checkException(ctx context.Context, q store.Querier, ext calling.Extension, x *Exception) error {
	x.Name = strings.TrimSpace(x.Name)
	if utf8.RuneCountInString(x.Name) > 80 || strings.ContainsFunc(x.Name, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return calling.ErrNameInvalid
	}
	if x.CallerPattern != "" && !numbering.ValidPattern(x.CallerPattern) {
		return calling.ErrPatternInvalid
	}
	if x.DID != "" && !numbering.ValidE164(x.DID) {
		return calling.ErrPhoneNumberInvalid
	}
	if err := checkHours(&x.Hours); err != nil {
		return err
	}
	if x.Hours.When != "" || x.Hours.SkipHolidays {
		if id, err := departmentHours(ctx, q, ext.ID); err != nil {
			return err
		} else if id == 0 {
			return ErrNoOfficeHours
		}
	}
	if x.Destination.Kind == KindBusy {
		return ErrTargetInvalid
	}
	return checkTarget(ctx, q, ext, &x.Destination)
}

// CreateException adds an exception at the end of the list.
func (s *Store) CreateException(ctx context.Context, tx *store.Tx, x Exception) (int64, error) {
	ext, err := calling.GetExtension(ctx, tx, x.ExtensionID)
	if err != nil {
		return 0, err
	}
	if err := s.checkException(ctx, tx, ext, &x); err != nil {
		return 0, err
	}
	var n, maxPos int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*), COALESCE(MAX(position), 0) FROM forward_exceptions WHERE extension_id = ?`,
		x.ExtensionID).Scan(&n, &maxPos); err != nil {
		return 0, err
	}
	if n >= MaxExceptions {
		return 0, &calling.Problem{Status: http.StatusConflict, Code: "too_many_exceptions"}
	}
	now := store.TimeValue(s.now())
	return tx.Insert(ctx, `INSERT INTO forward_exceptions (extension_id, position, name, caller_pattern, did, days, from_time, to_time,
		hours_when, skip_holidays, rebound, target_kind, target_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		x.ExtensionID, maxPos+1, x.Name, x.CallerPattern, x.DID, formatDays(x.Hours.Days), x.Hours.From, x.Hours.To,
		x.Hours.When, boolInt(x.Hours.SkipHolidays), boolInt(x.Rebound), x.Destination.Kind, x.Destination.ID, now, now)
}

// UpdateException saves a changed exception.
func (s *Store) UpdateException(ctx context.Context, tx *store.Tx, x Exception) error {
	ext, err := calling.GetExtension(ctx, tx, x.ExtensionID)
	if err != nil {
		return err
	}
	if err := s.checkException(ctx, tx, ext, &x); err != nil {
		return err
	}
	if x.Position < 1 {
		return ErrProfileInvalid
	}
	_, err = tx.Exec(ctx, `UPDATE forward_exceptions SET position = ?, name = ?, caller_pattern = ?, did = ?, days = ?, from_time = ?,
		to_time = ?, hours_when = ?, skip_holidays = ?, rebound = ?, target_kind = ?, target_id = ?, updated_at = ? WHERE id = ? AND extension_id = ?`,
		x.Position, x.Name, x.CallerPattern, x.DID, formatDays(x.Hours.Days), x.Hours.From, x.Hours.To,
		x.Hours.When, boolInt(x.Hours.SkipHolidays), boolInt(x.Rebound), x.Destination.Kind,
		x.Destination.ID, store.TimeValue(s.now()), x.ID, x.ExtensionID)
	return err
}

// DeleteException removes an exception.
func DeleteException(ctx context.Context, tx *store.Tx, extensionID, id int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM forward_exceptions WHERE id = ? AND extension_id = ?`, id, extensionID)
	return err
}

// The schedule.

// ListSchedule lists an extension's schedule entries by time.
func ListSchedule(ctx context.Context, q store.Querier, extensionID int64) ([]ScheduleEntry, error) {
	where, args := "", []any{}
	if extensionID != 0 {
		where, args = " WHERE extension_id = ?", []any{extensionID}
	}
	rows, err := q.Query(ctx, `SELECT id, extension_id, days, at_time, status, created_at FROM status_schedule`+where+
		` ORDER BY extension_id, at_time, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduleEntry{}
	for rows.Next() {
		var e ScheduleEntry
		var days, status string
		if err := rows.Scan(&e.ID, &e.ExtensionID, &days, &e.Time, &status, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Days, e.Status = parseDays(days), Status(status)
		out = append(out, e)
	}
	return out, rows.Err()
}

// GetScheduleEntry reads one entry of an extension.
func GetScheduleEntry(ctx context.Context, q store.Querier, extensionID, id int64) (ScheduleEntry, error) {
	list, err := ListSchedule(ctx, q, extensionID)
	if err != nil {
		return ScheduleEntry{}, err
	}
	for _, e := range list {
		if e.ID == id {
			return e, nil
		}
	}
	return ScheduleEntry{}, ErrScheduleNotFound
}

// CreateScheduleEntry adds a schedule entry.
func (s *Store) CreateScheduleEntry(ctx context.Context, tx *store.Tx, e ScheduleEntry) (int64, error) {
	if _, err := calling.GetExtension(ctx, tx, e.ExtensionID); err != nil {
		return 0, err
	}
	if !e.Status.Valid() {
		return 0, ErrStatusInvalid
	}
	h := Hours{Days: e.Days}
	at, ok := ParseClock(e.Time)
	if !ok {
		return 0, ErrHoursInvalid
	}
	if err := checkHours(&h); err != nil {
		return 0, err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM status_schedule WHERE extension_id = ?`, e.ExtensionID).Scan(&n); err != nil {
		return 0, err
	}
	if n >= MaxScheduleEntries {
		return 0, &calling.Problem{Status: http.StatusConflict, Code: "too_many_schedule_entries"}
	}
	return tx.Insert(ctx, `INSERT INTO status_schedule (extension_id, days, at_time, status, created_at) VALUES (?, ?, ?, ?, ?)`,
		e.ExtensionID, formatDays(h.Days), FormatClock(at), string(e.Status), store.TimeValue(s.now()))
}

// DeleteScheduleEntry removes a schedule entry.
func DeleteScheduleEntry(ctx context.Context, tx *store.Tx, extensionID, id int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM status_schedule WHERE id = ? AND extension_id = ?`, id, extensionID)
	return err
}

// Feature codes.

// FeatureCodeRow is a row of the feature code table.
type FeatureCodeRow struct {
	ID        int64      `json:"id,string"`
	Feature   string     `json:"feature"`
	Code      string     `json:"code"`
	Enabled   bool       `json:"enabled"`
	UpdatedAt httpx.Time `json:"updated_at"`
	// EmergencyClash says the code clashes with the server's emergency
	// numbers (numbering.Plan.CodeClash): saved before the check or under
	// another country. It never runs as itself; emergency wins.
	EmergencyClash bool `json:"emergency_clash"`
	// Overlaps names the feature of another code that this one starts or
	// that starts this one (startsWrongly), "" for none: saved before the one check
	// covered intercom and office hours (#395). The engine keeps telling
	// them apart as before; a change to either code must end it.
	Overlaps string `json:"overlaps"`
}

// overlaps fills Overlaps of every row.
func overlaps(rows []FeatureCodeRow) {
	for i := range rows {
		for j := range rows {
			if i != j && (startsWrongly(rows[i], rows[j]) || startsWrongly(rows[j], rows[i])) {
				rows[i].Overlaps = rows[j].Feature
				break
			}
		}
	}
}

// startsWrongly reports whether the code of a starts the one of b and the engine
// could not tell them apart by what was dialled. It takes a code that is dialled
// whole first (engine.DialCodes.Lookup), so *21 may stand beside *21* as long as
// *21 takes no digits after it.
func startsWrongly(a, b FeatureCodeRow) bool {
	return strings.HasPrefix(b.Code, a.Code) && (a.Code == b.Code || calling.FeatureTakesDigits(a.Feature))
}

var reCode = regexp.MustCompile(`^[*#][0-9*#]{1,7}$`)

// ListFeatureCodes lists the feature code table by code.
func ListFeatureCodes(ctx context.Context, q store.Querier) ([]FeatureCodeRow, error) {
	rows, err := q.Query(ctx, `SELECT id, feature, code, enabled, updated_at FROM feature_codes ORDER BY code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FeatureCodeRow{}
	for rows.Next() {
		var c FeatureCodeRow
		var on int
		if err := rows.Scan(&c.ID, &c.Feature, &c.Code, &on, &c.UpdatedAt); err != nil {
			return nil, err
		}
		c.Enabled = on != 0
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	plan, err := calling.Plan(ctx, q)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].EmergencyClash = plan.CodeClash(out[i].Code, calling.FeatureTakesDigits(out[i].Feature))
	}
	overlaps(out)
	return out, nil
}

// StatusCodes are the dial codes that set each status, by the status. The
// one of do not disturb switches it off again when it is on already
// (FeatureDNDToggle), unless that code is off. A code that is off, or that
// an emergency number takes, is left out.
func StatusCodes(ctx context.Context, q store.Querier) (map[string]string, error) {
	rows, err := ListFeatureCodes(ctx, q)
	if err != nil {
		return nil, err
	}
	codes := map[string]string{}
	for _, c := range rows {
		if c.Enabled && !c.EmergencyClash {
			codes[c.Feature] = c.Code
		}
	}
	out := map[string]string{}
	for feature, st := range featureStatus {
		if code := codes[feature]; code != "" {
			out[string(st)] = code
		}
	}
	if code := codes[FeatureDNDToggle]; code != "" {
		out[string(DND)] = code
	}
	return out, nil
}

// DNDCodes are the dial codes that turn do not disturb on and off, both ""
// unless both can be dialled. Off is the code of the available status.
func DNDCodes(ctx context.Context, q store.Querier) (on, off string, err error) {
	rows, err := ListFeatureCodes(ctx, q)
	if err != nil {
		return "", "", err
	}
	for _, c := range rows {
		if !c.Enabled || c.EmergencyClash {
			continue
		}
		switch c.Feature {
		case FeatureDND:
			on = c.Code
		case FeatureAvailable:
			off = c.Code
		}
	}
	if on == "" || off == "" {
		return "", "", nil
	}
	return on, off, nil
}

// GetFeatureCode reads one row.
func GetFeatureCode(ctx context.Context, q store.Querier, id int64) (FeatureCodeRow, error) {
	all, err := ListFeatureCodes(ctx, q)
	if err != nil {
		return FeatureCodeRow{}, err
	}
	for _, c := range all {
		if c.ID == id {
			return c, nil
		}
	}
	return FeatureCodeRow{}, ErrFeatureCodeMissing
}

// UpdateFeatureCode changes a code or switches it on or off. A code
// starts with * or # and has 2 to 8 characters; no two features share one,
// a code that takes digits after it starts no other (*3 would hide *30),
// and none is an emergency number of the server's country or starts with
// its prefix that hides the caller's number. A code that stays as it was
// may still overlap another (FeatureCodeRow.Overlaps): switching it on or
// off is not refused for that.
func (s *Store) UpdateFeatureCode(ctx context.Context, tx *store.Tx, c FeatureCodeRow) error {
	return updateFeatureCode(ctx, tx, c, s.now())
}

// FeatureCodeOf returns the code of a feature in the table and whether it
// is on; found is false when the table has no row for it.
func FeatureCodeOf(ctx context.Context, q store.Querier, feature string) (code string, on, found bool, err error) {
	var enabled int
	err = q.QueryRow(ctx, `SELECT code, enabled FROM feature_codes WHERE feature = ?`, feature).Scan(&code, &enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, false, nil
	}
	return code, enabled != 0, err == nil, err
}

// SetFeatureCodeOf sets the code of a feature another part keeps in the
// table (parking, hot desking) under the rules of UpdateFeatureCode; ""
// switches the feature off and keeps its code.
func SetFeatureCodeOf(ctx context.Context, tx *store.Tx, feature, code string, now time.Time) error {
	c := FeatureCodeRow{Feature: feature, Code: code, Enabled: code != ""}
	var enabled int
	err := tx.QueryRow(ctx, `SELECT id, code, enabled FROM feature_codes WHERE feature = ?`, feature).Scan(&c.ID, &c.Code, &enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrFeatureCodeMissing
	}
	if err != nil {
		return err
	}
	if code != "" {
		c.Code = code
	}
	return updateFeatureCode(ctx, tx, c, now)
}

func updateFeatureCode(ctx context.Context, tx *store.Tx, c FeatureCodeRow, now time.Time) error {
	if !reCode.MatchString(c.Code) {
		return ErrFeatureCodeInvalid
	}
	// Checked under the lock a rule's save takes (P153).
	if err := calling.LockNumbering(ctx, tx); err != nil {
		return err
	}
	all, err := ListFeatureCodes(ctx, tx)
	if err != nil {
		return err
	}
	changed := true
	for _, o := range all {
		if o.ID == c.ID {
			changed = o.Code != c.Code
		}
	}
	for _, o := range all {
		if o.ID == c.ID {
			continue
		}
		if o.Code == c.Code {
			return ErrFeatureCodeTaken
		}
		if changed && (startsWrongly(o, c) || startsWrongly(c, o)) {
			return ErrFeatureCodeInvalid
		}
	}
	// The engine takes an emergency number in any of its forms before any
	// dial code (#1235), and a number after a code that hides or shows the
	// caller's number never runs one: such a code would never run, and
	// dialling it, or it with the digits it takes, would call the
	// emergency services.
	plan, err := calling.Plan(ctx, tx)
	if err != nil {
		return err
	}
	if plan.CodeClash(c.Code, calling.FeatureTakesDigits(c.Feature)) {
		return ErrFeatureCodeInvalid
	}
	// A code that reads as an emergency number, also behind an outside
	// line of a rule, would never run (P153).
	if emergency, err := calling.DialCodeIsEmergency(ctx, tx, c.Code); err != nil || emergency {
		if err != nil {
			return err
		}
		return ErrFeatureCodeInvalid
	}
	_, err = tx.Exec(ctx, `UPDATE feature_codes SET code = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		c.Code, boolInt(c.Enabled), store.TimeValue(now), c.ID)
	return err
}

// ExtensionOfAccount returns the id of an account's extension.
func ExtensionOfAccount(ctx context.Context, q store.Querier, accountID int64) (calling.Extension, error) {
	x, found, err := calling.ExtensionOfAccount(ctx, q, accountID)
	if err != nil {
		return x, err
	}
	if !found {
		return x, ErrNoExtension
	}
	return x, nil
}
