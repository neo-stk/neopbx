package conferences

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// A scheduled room calls a list of people when it opens
// (docs/conferences.md). The calls are those of the person who set them
// up: whoever last changed the list or the opening time. When that person
// no longer may change the room, lost their account or their extension, the
// list is not called.

// CallListEntry is a person a scheduled room calls: an extension, or a
// number.
type CallListEntry struct {
	ExtensionID string `json:"extension_id"`
	Number      string `json:"number"`
	// Name is what the room shows for a number.
	Name string `json:"name"`
	Role string `json:"role"`
}

// Settings are the limits of the conference rooms of the whole server.
type Settings struct {
	// MaxParticipants limits every room, whatever its own size says.
	MaxParticipants int `json:"max_participants"`
	// MaxScheduledCalls is how many people schedules may call in 24 hours;
	// in multi-company mode per company. 0 lets no schedule call anyone.
	MaxScheduledCalls int `json:"max_scheduled_calls_per_day"`
}

// The keys of the settings, and their defaults and limits.
const (
	KeyMaxParticipants   = "conference.max_participants"
	KeyMaxScheduledCalls = "conference.max_scheduled_calls_per_day"

	DefaultMaxScheduledCalls = 100
	MaxScheduledCallsLimit   = 10000
	// MaxCallList is how many people one room calls.
	MaxCallList = 50
	// callOutGrace is how late a list is still called, after a restart
	// that spanned the opening time.
	callOutGrace = 10 * time.Minute
	// callOutEvery is how often the job looks for rooms that open.
	callOutEvery = 5 * time.Second
)

// The refusals of the call list and the settings.
var (
	ErrCallListInvalid  = problem(400, "conference_call_list_invalid")
	ErrCallListNumber   = problem(400, "conference_number_not_callable")
	ErrCallListStart    = problem(400, "conference_call_list_start")
	ErrCallOutExtension = problem(409, "conference_call_extension")
	// ErrPlanAsAnother: an admin who is signed in as somebody plans no calls
	// that go out for that person.
	ErrPlanAsAnother     = problem(403, "not_while_impersonating")
	ErrSettingsInvalid   = problem(400, "conference_settings_invalid")
	ErrSizeLimited       = problem(400, "conference_size_limited")
	ErrNumberNotCallable = ErrCallListNumber
	ErrNumberRefused     = problem(409, "conference_number_refused")
	ErrCallLimited       = problem(409, "conference_call_limited")
	ErrNotOpen           = problem(409, "conference_not_open")
)

func init() {
	Refusals = append(Refusals, ErrCallListInvalid, ErrCallListNumber, ErrCallListStart, ErrCallOutExtension, ErrSettingsInvalid,
		ErrSizeLimited, ErrNumberRefused, ErrCallLimited, ErrNotOpen)
}

// GetSettings reads the settings.
func GetSettings(ctx context.Context, q store.Querier) (Settings, error) {
	s := Settings{MaxParticipants: MaxParticipantsLimit, MaxScheduledCalls: DefaultMaxScheduledCalls}
	for key, dst := range map[string]*int{KeyMaxParticipants: &s.MaxParticipants, KeyMaxScheduledCalls: &s.MaxScheduledCalls} {
		var v string
		err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, key).Scan(&v)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return s, err
		}
		if n, err := strconv.Atoi(v); err == nil {
			*dst = n
		}
	}
	return s, nil
}

// SaveSettings checks and stores the settings.
func (s *Store) SaveSettings(ctx context.Context, tx *store.Tx, x Settings) error {
	if x.MaxParticipants < 2 || x.MaxParticipants > MaxParticipantsLimit || x.MaxScheduledCalls < 0 || x.MaxScheduledCalls > MaxScheduledCallsLimit {
		return ErrSettingsInvalid
	}
	if err := s.calls.SetConfig(ctx, tx, KeyMaxParticipants, strconv.Itoa(x.MaxParticipants)); err != nil {
		return err
	}
	return s.calls.SetConfig(ctx, tx, KeyMaxScheduledCalls, strconv.Itoa(x.MaxScheduledCalls))
}

// numberShape reports whether a number looks like one a person dials.
func numberShape(n string) bool {
	return n != "" && len(n) <= 40 && strings.Trim(n, "+0123456789 /().-") == "" && strings.ContainsAny(n, "0123456789")
}

// CheckNumber refuses a number no room calls: an emergency number or a
// help line, also behind an outside line of the department.
func CheckNumber(ctx context.Context, q store.Querier, number string, dept int64) error {
	if !numberShape(number) {
		return ErrCallListInvalid
	}
	emergency, err := calling.EmergencyNumberFor(ctx, q, number, dept)
	if err != nil {
		return err
	}
	if emergency {
		return ErrCallListNumber
	}
	help, err := calling.HelpLineFor(ctx, q, number, dept)
	if err != nil {
		return err
	}
	if help {
		return ErrCallListNumber
	}
	return nil
}

// checkListNumber is CheckNumber for a number of a room's list: as people
// of the room's department dial it, and as the person whose rights it goes
// out with does.
func checkListNumber(ctx context.Context, q store.Querier, x Room, number string, dept int64) error {
	if err := CheckNumber(ctx, q, number, dept); err != nil {
		return err
	}
	id, ok := parseID(x.CallOutExtensionID)
	if !ok {
		return nil
	}
	ext, err := calling.GetExtension(ctx, q, id)
	if errors.Is(err, calling.ErrExtensionNotFound) || err == nil && ext.DepartmentID == dept {
		return nil
	}
	if err != nil {
		return err
	}
	return CheckNumber(ctx, q, number, ext.DepartmentID)
}

func checkCallList(ctx context.Context, q store.Querier, x Room, dept int64, multi bool) error {
	if len(x.CallList) == 0 {
		return nil
	}
	if x.OpensAt == nil {
		return ErrCallListStart
	}
	if len(x.CallList) > MaxCallList {
		return ErrCallListInvalid
	}
	seen := map[string]bool{}
	for i := range x.CallList {
		e := &x.CallList[i]
		if (e.ExtensionID == "") == (e.Number == "") || len([]rune(e.Name)) > 100 || seen[e.ExtensionID+"|"+e.Number] ||
			e.Role != string(engine.ConferenceParticipant) && e.Role != string(engine.ConferenceModerator) {
			return ErrCallListInvalid
		}
		seen[e.ExtensionID+"|"+e.Number] = true
		if e.Number != "" {
			if err := checkListNumber(ctx, q, x, e.Number, dept); err != nil {
				return err
			}
			continue
		}
		id, ok := parseID(e.ExtensionID)
		if !ok {
			return ErrCallListInvalid
		}
		ext, err := calling.GetExtension(ctx, q, id)
		if errors.Is(err, calling.ErrExtensionNotFound) || err == nil && multi && ext.DepartmentID != dept {
			return ErrCallListInvalid
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// callLists fills the rooms' call lists.
func callLists(ctx context.Context, q store.Querier, index map[string]*Room) error {
	rows, err := q.Query(ctx, `SELECT room_id, extension_id, number, name, role FROM conference_call_list ORDER BY room_id, position, id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var room int64
		var ext sql.NullInt64
		var e CallListEntry
		if err := rows.Scan(&room, &ext, &e.Number, &e.Name, &e.Role); err != nil {
			return err
		}
		if ext.Valid {
			e.ExtensionID = idText(ext.Int64)
		}
		if r := index[idText(room)]; r != nil {
			r.CallList = append(r.CallList, e)
		}
	}
	return rows.Err()
}

func saveCallList(ctx context.Context, tx *store.Tx, room int64, list []CallListEntry) error {
	if _, err := tx.Exec(ctx, `DELETE FROM conference_call_list WHERE room_id = ?`, room); err != nil {
		return err
	}
	for i, e := range list {
		if _, err := tx.Exec(ctx, `INSERT INTO conference_call_list (room_id, position, extension_id, number, name, role) VALUES (?, ?, ?, ?, ?, ?)`,
			room, i, nullable(e.ExtensionID), e.Number, e.Name, e.Role); err != nil {
			return err
		}
	}
	return nil
}

func nullable(id string) any {
	if n, ok := parseID(id); ok {
		return n
	}
	return nil
}

// Planner is who changes a room: the account and its extension, "" for a
// person without one.
type Planner struct {
	AccountID   int64
	ExtensionID string
	// SignedInAs is an admin who is signed in as the person.
	SignedInAs bool
}

// Plan makes by responsible for the room's calls when a change touches who
// is called or when. The numbers of a list go out with their extension's
// rights, so they need one.
func Plan(before, x *Room, by Planner) error {
	if len(x.CallList) == 0 {
		x.callOutAccount, x.CallOutExtensionID = 0, ""
		return nil
	}
	if before != nil && sameList(before.CallList, x.CallList) && sameTime(before.OpensAt, x.OpensAt) {
		return nil
	}
	if by.SignedInAs {
		return ErrPlanAsAnother
	}
	for _, e := range x.CallList {
		if e.Number != "" && by.ExtensionID == "" {
			return ErrCallOutExtension
		}
	}
	x.callOutAccount, x.CallOutExtensionID = by.AccountID, by.ExtensionID
	return nil
}

func sameList(a, b []CallListEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameTime(a, b *httpx.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Time.Equal(b.Time)
}

// Caller calls people into a room: the engine.
type Caller interface {
	ConferenceCallIn(ctx context.Context, roomID string, req engine.ConferenceCall) (string, error)
}

// callOutActor is the audit actor of a schedule's calls.
var callOutActor = auditlog.Actor{Via: auditlog.ViaSystem, Name: "conference schedule"}

// RunCallOuts calls the lists of the rooms that open until ctx ends.
// callers returns the engine, nil while the server runs without Asterisk.
func (s *Store) RunCallOuts(ctx context.Context, callers func() Caller) {
	t := time.NewTicker(callOutEvery)
	defer t.Stop()
	for {
		if c := callers(); c != nil {
			if err := s.CallOut(ctx, c, s.now()); err != nil && ctx.Err() == nil {
				logging.Logf("conferences", "WARN: calling the people of a scheduled conference: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// CallOut calls the lists of the rooms whose opening time has come and was
// not handled yet.
func (s *Store) CallOut(ctx context.Context, c Caller, now time.Time) error {
	snap, err := s.cache.Fresh(ctx)
	if err != nil {
		return err
	}
	for _, x := range snap.rooms {
		if len(x.CallList) == 0 || x.OpensAt == nil || now.Before(x.OpensAt.Time) || sameTime(x.calledOutFor, x.OpensAt) {
			continue
		}
		if err := s.callOutRoom(ctx, c, x.ID, now); err != nil {
			return fmt.Errorf("room %s: %w", x.ID, err)
		}
	}
	return nil
}

// callOutRoom decides about one opening in a transaction, which marks it
// handled, and then places the calls: a server that stops in between calls
// nobody twice.
func (s *Store) callOutRoom(ctx context.Context, c Caller, roomID string, now time.Time) error {
	id, _ := parseID(roomID)
	var x Room
	var list []CallListEntry
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if x, err = Get(ctx, tx, id); err != nil {
			return err
		}
		list = nil
		if x.OpensAt == nil || now.Before(x.OpensAt.Time) || sameTime(x.calledOutFor, x.OpensAt) || len(x.CallList) == 0 {
			return nil
		}
		res, err := tx.Exec(ctx, `UPDATE conference_rooms SET called_out_for = ? WHERE id = ? AND (called_out_for IS NULL OR called_out_for <> ?)`,
			store.TimeValue(x.OpensAt.Time), id, store.TimeValue(x.OpensAt.Time))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		dept, _ := parseID(x.DepartmentID)
		entry := auditlog.Entry{TargetType: "conference_room", TargetID: x.ID, DepartmentID: dept,
			Details: map[string]any{"room": x.Number, "people": len(x.CallList), "account_id": idText(x.callOutAccount)}}
		problem := func(why string) error {
			_, err := tx.Exec(ctx, `UPDATE conference_rooms SET call_out_problem = ? WHERE id = ?`, why, id)
			return err
		}
		if why, err := s.mayCallOut(ctx, tx, x, now); err != nil {
			return err
		} else if why != "" {
			if err := problem(why); err != nil {
				return err
			}
			entry.Action, entry.Details["reason"] = "conference.call_out_refused", why
			return auditlog.Write(ctx, tx, callOutActor, entry)
		}
		// The rules and the countries may have changed since the list was
		// saved: an emergency number or a help line is never called, and
		// nothing says it was on the list
		callable := make([]CallListEntry, 0, len(x.CallList))
		for _, e := range x.CallList {
			if e.Number != "" {
				err := checkListNumber(ctx, tx, x, e.Number, dept)
				if errors.Is(err, ErrCallListNumber) {
					continue
				}
				if err != nil {
					return err
				}
			}
			callable = append(callable, e)
		}
		left, err := callsLeft(ctx, tx, dept, now)
		if err != nil {
			return err
		}
		list = callable[:min(left, len(callable))]
		why := ""
		if len(list) < len(callable) {
			why = "limit"
			entry.Details["reason"] = why
		}
		if err := problem(why); err != nil {
			return err
		}
		entry.Action = "conference.called_out"
		if err := auditPeople(ctx, tx, entry.Details, list); err != nil {
			return err
		}
		if _, err := tx.Insert(ctx, `INSERT INTO conference_call_outs (room_id, department_id, called_at, calls) VALUES (?, ?, ?, ?)`,
			id, dept, store.TimeValue(now), len(list)); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, callOutActor, entry)
	})
	if err != nil {
		return err
	}
	s.Invalidate()
	for _, e := range list {
		_, err := c.ConferenceCallIn(ctx, x.ID, engine.ConferenceCall{ExtensionID: e.ExtensionID, Number: e.Number,
			AsExtensionID: x.CallOutExtensionID, Name: e.Name, Role: engine.ConferenceRole(e.Role), Scheduled: true})
		if errors.Is(err, engine.ErrStopped) || ctx.Err() != nil {
			return err
		}
		if err != nil {
			// The room shows who was not called and why
			logging.Logf("conferences", "room %s did not call someone of its list: %v", x.Number, err)
		}
	}
	return nil
}

// auditPeople names who a schedule calls in an audit entry's details.
func auditPeople(ctx context.Context, q store.Querier, details map[string]any, list []CallListEntry) error {
	numbers, extensions := []string{}, []string{}
	for _, e := range list {
		if e.Number != "" {
			numbers = append(numbers, e.Number)
			continue
		}
		id, _ := parseID(e.ExtensionID)
		ext, err := calling.GetExtension(ctx, q, id)
		if err != nil {
			return err
		}
		extensions = append(extensions, ext.Number)
	}
	details["called"], details["called_numbers"], details["called_extensions"] = len(list), numbers, extensions
	return nil
}

// mayCallOut says why a room's list is not called at its opening, "" when
// it is: the opening is long past, or the person who set it up may no
// longer change the room, has no account any more, or lost the extension
// the numbers go out with.
func (s *Store) mayCallOut(ctx context.Context, q store.Querier, x Room, now time.Time) (string, error) {
	if now.Sub(x.OpensAt.Time) > callOutGrace || x.ClosesAt != nil && !now.Before(x.ClosesAt.Time) {
		return "too_late", nil
	}
	if x.callOutAccount == 0 {
		return "account", nil
	}
	g, err := access.Load(ctx, q, x.callOutAccount)
	if err != nil {
		return "", err
	}
	dept, _ := parseID(x.DepartmentID)
	if g == nil || !g.HasIn("conference.edit", dept) {
		return "permission", nil
	}
	for _, e := range x.CallList {
		if e.Number == "" {
			continue
		}
		id, ok := parseID(x.CallOutExtensionID)
		if !ok {
			return "extension", nil
		}
		ext, err := calling.GetExtension(ctx, q, id)
		if err != nil && !errors.Is(err, calling.ErrExtensionNotFound) {
			return "", err
		}
		if err != nil || !ext.Enabled || ext.AccountID == nil || *ext.AccountID != x.callOutAccount {
			return "extension", nil
		}
		// A company's calls never go out with another company's lines
		if multi, err := access.MultiCompany(ctx, q); err != nil {
			return "", err
		} else if multi && ext.DepartmentID != dept {
			return "extension", nil
		}
		break
	}
	return "", nil
}

// callsLeft is how many people schedules may still call in the 24 hours
// that end now: on the whole server, in multi-company mode in the company.
func callsLeft(ctx context.Context, q store.Querier, dept int64, now time.Time) (int, error) {
	set, err := GetSettings(ctx, q)
	if err != nil {
		return 0, err
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return 0, err
	}
	since := now.Add(-24 * time.Hour)
	query, args := `SELECT COALESCE(SUM(calls), 0) FROM conference_call_outs WHERE called_at > ?`, []any{store.TimeValue(since)}
	if multi {
		query, args = query+` AND department_id = ?`, append(args, dept)
	}
	var used int
	if err := q.QueryRow(ctx, query, args...).Scan(&used); err != nil {
		return 0, err
	}
	return max(0, set.MaxScheduledCalls-used), nil
}
