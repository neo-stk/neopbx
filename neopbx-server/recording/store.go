package recording

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Errors of the store. The routes map each to a sentence and a code.
var (
	ErrRuleNotFound      = errors.New("recording: no such rule")
	ErrRecordingNotFound = errors.New("recording: no such recording")
	ErrRuleName          = errors.New("recording: a rule needs a name of at most 100 characters")
	ErrRuleTarget        = errors.New("recording: the rule's extension, trunk, queue or department is missing or unknown")
	ErrRuleValue         = errors.New("recording: a field of the rule is not valid")
	ErrNotReady          = errors.New("recording: the recording has no file yet")
	// ErrArchiveCopy: the recording stays, because its copy in the archive
	// could not be removed.
	ErrArchiveCopy = errors.New("recording: the copy in the archive could not be removed")
	// errCopying comes with ErrArchiveCopy when the copy being written does
	// not stop.
	errCopying = errors.New("the copy that is being written does not stop")
	// errTargetDown comes with ErrArchiveCopy when the target did not open
	// or answer.
	errTargetDown = errors.New("the archive target does not answer")
)

// RuleField is ErrRuleValue with the field's name.
type RuleField struct{ Field string }

func (e *RuleField) Error() string   { return ErrRuleValue.Error() + ": " + e.Field }
func (e *RuleField) Is(t error) bool { return t == ErrRuleValue }

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n > 0
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullID(s string) any {
	if n, ok := parseID(s); ok {
		return n
	}
	return nil
}

// RuleRow is a rule as the API answers it.
type RuleRow struct {
	ID            string     `json:"id"`
	DepartmentID  string     `json:"department_id"`
	Name          string     `json:"name"`
	Position      int        `json:"position"`
	Enabled       bool       `json:"enabled"`
	AppliesTo     string     `json:"applies_to"`
	TargetID      string     `json:"target_id"`
	Direction     string     `json:"direction"`
	Mode          string     `json:"mode"`
	Announcement  string     `json:"announcement"`
	ObjectionKey  string     `json:"objection_key"`
	AllowControl  bool       `json:"allow_control"`
	Protect       bool       `json:"protect"`
	RetentionDays int        `json:"retention_days"`
	CreatedAt     httpx.Time `json:"created_at"`
	UpdatedAt     httpx.Time `json:"updated_at"`
}

// Rule returns the engine's form of the row.
func (r RuleRow) Rule() Rule {
	return Rule{ID: r.ID, DepartmentID: r.DepartmentID, Name: r.Name, Position: r.Position, Enabled: r.Enabled,
		AppliesTo: r.AppliesTo, TargetID: r.TargetID, Direction: r.Direction, Mode: r.Mode,
		Announcement: r.Announcement, ObjectionKey: r.ObjectionKey, AllowControl: r.AllowControl,
		Protect: r.Protect, RetentionDays: r.RetentionDays}
}

const ruleColumns = `id, department_id, name, position, enabled, applies_to, extension_id, trunk_id, queue_id, direction,
	mode, announcement, objection_key, allow_control, protect, retention_days, created_at, updated_at, conference_room_id`

func scanRule(sc interface{ Scan(...any) error }) (RuleRow, error) {
	var r RuleRow
	var id int64
	var dept, ext, trunk, room sql.NullInt64
	var queue string
	var enabled, allow, protect int
	if err := sc.Scan(&id, &dept, &r.Name, &r.Position, &enabled, &r.AppliesTo, &ext, &trunk, &queue, &r.Direction,
		&r.Mode, &r.Announcement, &r.ObjectionKey, &allow, &protect, &r.RetentionDays, &r.CreatedAt, &r.UpdatedAt, &room); err != nil {
		return r, err
	}
	r.ID = idText(id)
	if dept.Valid {
		r.DepartmentID = idText(dept.Int64)
	}
	switch r.AppliesTo {
	case AppliesExtension:
		if ext.Valid {
			r.TargetID = idText(ext.Int64)
		}
	case AppliesTrunk:
		if trunk.Valid {
			r.TargetID = idText(trunk.Int64)
		}
	case AppliesQueue:
		r.TargetID = queue
	case AppliesConferenceRoom:
		if room.Valid {
			r.TargetID = idText(room.Int64)
		}
	}
	r.Enabled, r.AllowControl, r.Protect = enabled == 1, allow == 1, protect == 1
	return r, nil
}

// RuleQuery narrows the rule list: Scope is a condition on
// department_id from the caller's grants (access.Scope.SQL), which the
// server's own rules (no department) always pass.
type RuleQuery struct {
	Scope     string
	ScopeArgs []any
	AppliesTo string
	Limit     int
	Offset    int
}

// ListRules lists rules in the order they are tried, with the total.
func ListRules(ctx context.Context, q store.Querier, rq RuleQuery) ([]RuleRow, int, error) {
	where := []string{"(department_id IS NULL OR " + orTrue(rq.Scope) + ")"}
	args := append([]any{}, rq.ScopeArgs...)
	if rq.AppliesTo != "" {
		where = append(where, "applies_to = ?")
		args = append(args, rq.AppliesTo)
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM recording_rules WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if rq.Limit <= 0 {
		rq.Limit = 1000
	}
	rows, err := q.Query(ctx, `SELECT `+ruleColumns+` FROM recording_rules WHERE `+cond+`
		ORDER BY CASE applies_to WHEN 'extension' THEN 1 WHEN 'queue' THEN 2 WHEN 'trunk' THEN 3 WHEN 'department' THEN 4 WHEN 'conference_room' THEN 6 ELSE 5 END,
		position, id LIMIT ? OFFSET ?`, append(args, rq.Limit, rq.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []RuleRow{}
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func orTrue(cond string) string {
	if cond == "" {
		return "1=1"
	}
	return cond
}

// AllRules reads every rule in Sort's order, for the engine.
func AllRules(ctx context.Context, q store.Querier) ([]Rule, error) {
	rows, _, err := ListRules(ctx, q, RuleQuery{Limit: 1 << 30})
	if err != nil {
		return nil, err
	}
	out := make([]Rule, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Rule())
	}
	// An extension may have moved to another department since its rule was made
	moved, err := q.Query(ctx, `SELECT r.id, x.department_id FROM recording_rules r JOIN extensions x ON x.id = r.extension_id
		WHERE r.department_id IS NULL OR r.department_id <> x.department_id`)
	if err != nil {
		return nil, err
	}
	defer moved.Close()
	for moved.Next() {
		var id, dept int64
		if err := moved.Scan(&id, &dept); err != nil {
			return nil, err
		}
		for i := range out {
			if out[i].ID == idText(id) {
				out[i].DepartmentID = idText(dept)
			}
		}
	}
	Sort(out)
	return out, moved.Err()
}

// GetRule reads one rule.
func GetRule(ctx context.Context, q store.Querier, id string) (RuleRow, error) {
	n, ok := parseID(id)
	if !ok {
		return RuleRow{}, ErrRuleNotFound
	}
	r, err := scanRule(q.QueryRow(ctx, `SELECT `+ruleColumns+` FROM recording_rules WHERE id = ?`, n))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrRuleNotFound
	}
	return r, err
}

// CheckRule checks a rule's fields and fills what follows from them: the
// department of an extension rule is the extension's, a server or trunk
// rule has none. It reads the extension, trunk or department the rule
// names.
func CheckRule(ctx context.Context, q store.Querier, r *RuleRow) error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" || len([]rune(r.Name)) > 100 {
		return ErrRuleName
	}
	switch r.Direction {
	case "":
		r.Direction = DirectionAll
	case DirectionAll, DirectionExternal, DirectionInbound, DirectionOutbound, DirectionInternal, DirectionEmergency:
	default:
		return &RuleField{"direction"}
	}
	switch r.Mode {
	case ModeAlways, ModeOnDemand, ModeNever:
	default:
		return &RuleField{"mode"}
	}
	switch r.Announcement {
	case "":
		r.Announcement = AnnounceNone
	case AnnounceNone, AnnounceNotice, AnnounceNoticeKey:
	case AnnounceNoticeOptIn:
		// Only a queue's caller is asked to agree (#416)
		if r.AppliesTo != AppliesQueue {
			return &RuleField{"announcement"}
		}
	default:
		return &RuleField{"announcement"}
	}
	if r.ObjectionKey != "" && (len(r.ObjectionKey) != 1 || !strings.Contains("0123456789*#", r.ObjectionKey)) {
		return &RuleField{"objection_key"}
	}
	if r.RetentionDays < 0 || r.RetentionDays > 36500 {
		return &RuleField{"retention_days"}
	}
	if r.Position < 0 || r.Position > 100000 {
		return &RuleField{"position"}
	}
	if r.Protect && r.AppliesTo != AppliesExtension {
		return &RuleField{"protect"}
	}
	exists := func(query string, args ...any) (bool, error) {
		var n int
		err := q.QueryRow(ctx, query, args...).Scan(&n)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return err == nil, err
	}
	switch r.AppliesTo {
	case AppliesServer:
		r.DepartmentID, r.TargetID = "", ""
	case AppliesTrunk:
		r.DepartmentID = ""
		n, ok := parseID(r.TargetID)
		if !ok {
			return ErrRuleTarget
		}
		if found, err := exists(`SELECT 1 FROM trunks WHERE id = ?`, n); err != nil || !found {
			return firstErr(err, ErrRuleTarget)
		}
	case AppliesExtension:
		n, ok := parseID(r.TargetID)
		if !ok {
			return ErrRuleTarget
		}
		var dept int64
		err := q.QueryRow(ctx, `SELECT department_id FROM extensions WHERE id = ?`, n).Scan(&dept)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrRuleTarget
		}
		if err != nil {
			return err
		}
		r.DepartmentID = idText(dept)
	case AppliesQueue:
		// A queue rule belongs to the queue's department, so a department's
		// admin cannot reach the queues of another one.
		n, ok := parseID(r.TargetID)
		if !ok {
			return ErrRuleTarget
		}
		var dept int64
		err := q.QueryRow(ctx, `SELECT department_id FROM queues WHERE id = ?`, n).Scan(&dept)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrRuleTarget
		}
		if err != nil {
			return err
		}
		r.DepartmentID, r.TargetID = idText(dept), idText(n)
	case AppliesConferenceRoom:
		// A room's rule belongs to the room's department, as a queue's
		n, ok := parseID(r.TargetID)
		if !ok {
			return ErrRuleTarget
		}
		var dept int64
		err := q.QueryRow(ctx, `SELECT department_id FROM conference_rooms WHERE id = ?`, n).Scan(&dept)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrRuleTarget
		}
		if err != nil {
			return err
		}
		r.DepartmentID, r.TargetID = idText(dept), idText(n)
		// People reach a room from inside and outside, so its rule has no
		// direction
		if r.Direction != DirectionAll {
			return &RuleField{"direction"}
		}
	case AppliesDepartment:
		n, ok := parseID(r.DepartmentID)
		if !ok {
			return ErrRuleTarget
		}
		if found, err := exists(`SELECT 1 FROM departments WHERE id = ?`, n); err != nil || !found {
			return firstErr(err, ErrRuleTarget)
		}
		r.TargetID = ""
	default:
		return &RuleField{"applies_to"}
	}
	return nil
}

// rulesFollow gives the rules of extensions and queues the department these are
// in. A move takes the rule along; one before that, or in a restored backup, did
// not (#2898). Nobody can have chosen another one (CheckRule), and no call is
// recorded or kept in another way for it. The audit log names each.
func (s *Service) rulesFollow(ctx context.Context) error {
	return s.o.Store.InTx(ctx, func(tx *store.Tx) error {
		rows, err := tx.Query(ctx, `SELECT r.id, r.name, r.department_id, x.department_id FROM recording_rules r JOIN extensions x ON x.id = r.extension_id
			WHERE r.department_id IS NULL OR r.department_id <> x.department_id
			UNION ALL SELECT r.id, r.name, r.department_id, x.department_id FROM recording_rules r JOIN queues x ON CAST(x.id AS TEXT) = r.queue_id
			WHERE r.department_id IS NULL OR r.department_id <> x.department_id`)
		if err != nil {
			return err
		}
		type behind struct {
			id, to int64
			from   sql.NullInt64
			name   string
		}
		var list []behind
		for rows.Next() {
			var b behind
			if err := rows.Scan(&b.id, &b.name, &b.from, &b.to); err != nil {
				rows.Close()
				return err
			}
			list = append(list, b)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, b := range list {
			if _, err := tx.Exec(ctx, `UPDATE recording_rules SET department_id = ? WHERE id = ?`, b.to, b.id); err != nil {
				return err
			}
			details := map[string]any{"name": b.name, "department_id": idText(b.to), "reason": "follows_target"}
			if b.from.Valid {
				details["department_id_before"] = idText(b.from.Int64)
			}
			if err := auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "recording_rule.updated",
				TargetType: "recording_rule", TargetID: idText(b.id), DepartmentID: b.to, Details: details}); err != nil {
				return err
			}
		}
		return nil
	})
}

func firstErr(err, otherwise error) error {
	if err != nil {
		return err
	}
	return otherwise
}

func ruleArgs(r RuleRow) []any {
	var ext, trunk, room any
	queue := ""
	switch r.AppliesTo {
	case AppliesExtension:
		ext = nullID(r.TargetID)
	case AppliesTrunk:
		trunk = nullID(r.TargetID)
	case AppliesQueue:
		queue = r.TargetID
	case AppliesConferenceRoom:
		room = nullID(r.TargetID)
	}
	return []any{nullID(r.DepartmentID), r.Name, r.Position, boolInt(r.Enabled), r.AppliesTo, ext, trunk, queue,
		r.Direction, r.Mode, r.Announcement, r.ObjectionKey, boolInt(r.AllowControl), boolInt(r.Protect), r.RetentionDays, room}
}

// CreateRule saves a checked rule and returns it with its id.
func CreateRule(ctx context.Context, q store.Querier, r RuleRow, now time.Time) (RuleRow, error) {
	id, err := q.Insert(ctx, `INSERT INTO recording_rules (department_id, name, position, enabled, applies_to, extension_id,
		trunk_id, queue_id, direction, mode, announcement, objection_key, allow_control, protect, retention_days,
		conference_room_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		append(ruleArgs(r), store.TimeValue(now), store.TimeValue(now))...)
	if err != nil {
		return r, err
	}
	return GetRule(ctx, q, idText(id))
}

// UpdateRule saves a checked rule over the row with its id.
func UpdateRule(ctx context.Context, q store.Querier, r RuleRow, now time.Time) (RuleRow, error) {
	n, ok := parseID(r.ID)
	if !ok {
		return r, ErrRuleNotFound
	}
	res, err := q.Exec(ctx, `UPDATE recording_rules SET department_id = ?, name = ?, position = ?, enabled = ?, applies_to = ?,
		extension_id = ?, trunk_id = ?, queue_id = ?, direction = ?, mode = ?, announcement = ?, objection_key = ?,
		allow_control = ?, protect = ?, retention_days = ?, conference_room_id = ?, updated_at = ? WHERE id = ?`,
		append(ruleArgs(r), store.TimeValue(now), n)...)
	if err != nil {
		return r, err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return r, ErrRuleNotFound
	}
	return GetRule(ctx, q, r.ID)
}

// DeleteRule removes a rule. Recordings it made keep their rule's id
// emptied.
func DeleteRule(ctx context.Context, q store.Querier, id string) error {
	n, ok := parseID(id)
	if !ok {
		return ErrRuleNotFound
	}
	res, err := q.Exec(ctx, `DELETE FROM recording_rules WHERE id = ?`, n)
	if err != nil {
		return err
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return ErrRuleNotFound
	}
	return nil
}

// The states of a recording.
const (
	StateRecording  = "recording"
	StateProcessing = "processing"
	StateReady      = "ready"
	StateFailed     = "failed"
)

// FilterNotDeleted is the Filter's State of the recordings whose deletion
// failed, whatever their own state.
const FilterNotDeleted = "not_deleted"

// Where a recording's file is.
const (
	LocationLocal   = "local"
	LocationArchive = "archive"
	LocationBoth    = "both"
)

// Reasons a recording was made.
const (
	ReasonRule     = "rule"
	ReasonOnDemand = "on_demand"
	// ReasonFlow is a call flow that asked for the recording
	// (engine.ValueRecording).
	ReasonFlow = "call_flow"
	// ReasonRecovered is a recording whose entry was lost with a server
	// that stopped, made again from its audio (adoptOrphans): why it was
	// recorded is not known any more.
	ReasonRecovered = "recovered"
)

// Pause is a span of a recording that was paused, from the start of the
// recording.
type Pause struct {
	FromMS int64 `json:"from_ms"`
	ToMS   int64 `json:"to_ms"`
}

// Party of a recording as the API answers it.
type CallParty struct {
	Number      string `json:"number"`
	Name        string `json:"name"`
	ExtensionID string `json:"extension_id"`
}

// Row is a recording as the API answers it.
type Row struct {
	ID                   string      `json:"id"`
	CallID               string      `json:"call_id"`
	DepartmentID         string      `json:"department_id"`
	Direction            string      `json:"direction"`
	Emergency            bool        `json:"emergency"`
	From                 CallParty   `json:"from"`
	To                   CallParty   `json:"to"`
	TrunkID              string      `json:"trunk_id"`
	Reason               string      `json:"reason"`
	RuleID               string      `json:"rule_id"`
	StartedByExtensionID string      `json:"started_by_extension_id"`
	StartedAt            httpx.Time  `json:"started_at"`
	EndedAt              *httpx.Time `json:"ended_at"`
	DurationMS           int64       `json:"duration_ms"`
	PausedMS             int64       `json:"paused_ms"`
	Pauses               []Pause     `json:"pauses"`
	// MissingSides says where a recording that kept its sides apart lacks one.
	MissingSides []MissingSide `json:"missing_sides"`
	State        string        `json:"state"`
	Error        string        `json:"error"`
	Channels     int           `json:"channels"`
	Stereo       bool          `json:"stereo"`
	Encrypted    bool          `json:"encrypted"`
	SizeBytes    int64         `json:"size_bytes"`
	SHA256       string        `json:"sha256"`
	Location     string        `json:"location"`
	ArchivedAt   *httpx.Time   `json:"archived_at"`
	KeepUntil    *httpx.Time   `json:"keep_until"`
	// DeleteFailedAt is when deleting it last failed, nil while nothing did.
	// It stays until its copy and its file can go; the server tries again
	// every hour.
	DeleteFailedAt  *httpx.Time `json:"delete_failed_at"`
	TranscriptState string      `json:"transcript_state"`
	ExtensionIDs    []string    `json:"extension_ids"`
	// ConferenceRoomID is the conference room a recording of a room holds,
	// "" for a recording of a call and for a room that was deleted.
	ConferenceRoomID string `json:"conference_room_id"`
	// Cut says where and why the file of a room ends early, nil for one
	// that holds all that was recorded.
	Cut *CutView `json:"cut"`

	// Not answered: where the file is and what Asterisk made it of.
	File            string   `json:"-"`
	Tracks          []string `json:"-"`
	ArchiveTargetID string   `json:"-"`
	ArchiveName     string   `json:"-"`

	// ConsentNumbers are the numbers of the callers whose yes in a call
	// flow covers the recording (reason call_flow); left out for any
	// other (#1770).
	ConsentNumbers []string `json:"consent_numbers,omitempty"`
}

const rowColumns = `r.id, r.call_id, r.department_id, r.direction, r.emergency, r.from_number, r.from_name, r.from_extension_id,
	r.to_number, r.to_name, r.to_extension_id, r.trunk_id, r.reason, r.rule_id, r.started_by_extension_id, r.started_at,
	r.ended_at, r.duration_ms, r.paused_ms, r.pauses, r.state, r.error, r.channels, r.stereo, r.encrypted, r.size_bytes,
	r.sha256, r.location, r.archived_at, r.keep_until, r.transcript_state, r.file, r.tracks, r.archive_target_id, r.archive_name,
	r.consent_numbers, r.conference_room_id, r.delete_failed_at, r.cut_reason, r.cut_from, r.cut_to`

// Why the file of a conference room ends early.
const (
	// CutNoticeMissed: someone who had not heard the notice may have been
	// heard after it, so the rest was cut.
	CutNoticeMissed = "notice_missed"
	// CutHalted: people came back without having heard the notice too often, so
	// the recording ended.
	CutHalted = "halted"
	// CutLeftOut: somebody who did so more than once is not in it. It is no cut:
	// the others are in it to its end.
	CutLeftOut = "left_out"
	// andLeftOut ends the reason in the row of a file that ends early and also
	// lacks somebody (Cut.LeftOut).
	andLeftOut = "+" + CutLeftOut
)

// Cut is where and why the file of a room ends early: at From. To is the end
// of what was cut, zero when nothing was or nobody saw it. LeftOut says that
// somebody is not in it, whatever the reason.
type Cut struct {
	Reason   string
	From, To time.Time
	LeftOut  bool
}

// stored is the reason as the row has it, cutOfRow the cut of a row.
func (c Cut) stored() string {
	if c.LeftOut && c.Reason != "" && c.Reason != CutLeftOut {
		return c.Reason + andLeftOut
	}
	return c.Reason
}

func cutOfRow(reason string, from, to time.Time) Cut {
	reason, both := strings.CutSuffix(reason, andLeftOut)
	return Cut{Reason: reason, From: from, To: to, LeftOut: both || reason == CutLeftOut}
}

// CutView is a Cut as the API answers it.
type CutView struct {
	Reason  string      `json:"reason"`
	From    httpx.Time  `json:"from"`
	To      *httpx.Time `json:"to"`
	LeftOut bool        `json:"left_out"`
}

// CutViewOf is a cut for the API, nil for none.
func CutViewOf(c Cut) *CutView {
	if c.Reason == "" {
		return nil
	}
	return &CutView{Reason: c.Reason, From: httpx.TimeOf(c.From), To: optTime(httpx.TimeOf(c.To)), LeftOut: c.LeftOut || c.Reason == CutLeftOut}
}

func optTimeValue(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return store.TimeValue(t)
}

func scanRow(sc interface{ Scan(...any) error }) (Row, error) {
	var r Row
	var dept, rule, target, room sql.NullInt64
	var emergency, stereo, encrypted int
	var ended, archived, keep, deleteFailed, cutFrom, cutTo httpx.Time
	var cutReason string
	var pauses, tracks, consent string
	if err := sc.Scan(&r.ID, &r.CallID, &dept, &r.Direction, &emergency, &r.From.Number, &r.From.Name, &r.From.ExtensionID,
		&r.To.Number, &r.To.Name, &r.To.ExtensionID, &r.TrunkID, &r.Reason, &rule, &r.StartedByExtensionID, &r.StartedAt,
		&ended, &r.DurationMS, &r.PausedMS, &pauses, &r.State, &r.Error, &r.Channels, &stereo, &encrypted, &r.SizeBytes,
		&r.SHA256, &r.Location, &archived, &keep, &r.TranscriptState, &r.File, &tracks, &target, &r.ArchiveName, &consent, &room,
		&deleteFailed, &cutReason, &cutFrom, &cutTo); err != nil {
		return r, err
	}
	_ = json.Unmarshal([]byte(consent), &r.ConsentNumbers)
	if dept.Valid {
		r.DepartmentID = idText(dept.Int64)
	}
	if rule.Valid {
		r.RuleID = idText(rule.Int64)
	}
	if room.Valid {
		r.ConferenceRoomID = idText(room.Int64)
	}
	if target.Valid {
		r.ArchiveTargetID = idText(target.Int64)
	}
	r.Emergency, r.Stereo, r.Encrypted = emergency == 1, stereo == 1, encrypted == 1
	r.EndedAt, r.ArchivedAt, r.KeepUntil = optTime(ended), optTime(archived), optTime(keep)
	r.DeleteFailedAt = optTime(deleteFailed)
	r.Cut = CutViewOf(cutOfRow(cutReason, cutFrom.Time, cutTo.Time))
	r.Pauses, r.MissingSides = stretchesOf(pauses)
	_ = json.Unmarshal([]byte(tracks), &r.Tracks)
	r.ExtensionIDs = []string{}
	return r, nil
}

func optTime(t httpx.Time) *httpx.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// Filter narrows the recordings list.
type Filter struct {
	// Scope is the condition of the caller's grants on r.department_id;
	// Own adds the recordings the caller took part in with an extension
	// they have or had, whatever the scope.
	Scope       string
	ScopeArgs   []any
	Own         calling.Own
	ExtensionID string
	Direction   string
	State       string
	Number      string
	CallID      string
	From, To    time.Time
	// Also is one more condition on r, the scope of a delete.
	Also     string
	AlsoArgs []any
	// FailedLast lists the ones whose deletion failed behind the others,
	// the one tried longest ago first: who deletes a long list in parts
	// tries each once before one of them again.
	FailedLast bool
	Limit      int
	Offset     int
}

// IsOwn reports whether a recording is the person's own.
func IsOwn(ctx context.Context, q store.Querier, id string, own calling.Own) (bool, error) {
	if own.None() {
		return false, nil
	}
	cond, args := own.RecordingSQL()
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM recordings r WHERE r.id = ? AND `+cond, append([]any{id}, args...)...).Scan(&n)
	return n > 0, err
}

func (f Filter) where() (string, []any) {
	scope := f.Scope
	if scope == "" {
		scope = "1=0"
	}
	args := append([]any{}, f.ScopeArgs...)
	mine, mineArgs := f.Own.RecordingSQL()
	vis := "(" + scope + " OR " + mine + ")"
	args = append(args, mineArgs...)
	where := []string{vis}
	if n, ok := parseID(f.ExtensionID); ok {
		where = append(where, "EXISTS (SELECT 1 FROM recording_parties p2 WHERE p2.recording_id = r.id AND p2.extension_id = ?)")
		args = append(args, n)
	}
	if f.Direction != "" {
		where = append(where, "r.direction = ?")
		args = append(args, f.Direction)
	}
	if f.State == FilterNotDeleted {
		where = append(where, "r.delete_failed_at IS NOT NULL")
	} else if f.State != "" {
		where = append(where, "r.state = ?")
		args = append(args, f.State)
	}
	if f.CallID != "" {
		where = append(where, "r.call_id = ?")
		args = append(args, f.CallID)
	}
	if f.Number != "" {
		like := "%" + store.EscapeLike(strings.ToLower(f.Number)) + "%"
		var match []string
		for _, column := range []string{"r.from_number", "r.to_number", "r.from_name", "r.to_name"} {
			match = append(match, store.LowerFor(column, f.Number)+` LIKE ? ESCAPE '\'`)
			args = append(args, like)
		}
		where = append(where, "("+strings.Join(match, " OR ")+")")
	}
	if !f.From.IsZero() {
		where = append(where, "r.started_at >= ?")
		args = append(args, store.TimeValue(f.From))
	}
	if !f.To.IsZero() {
		where = append(where, "r.started_at < ?")
		args = append(args, store.TimeValue(f.To))
	}
	if f.Also != "" {
		where = append(where, f.Also)
		args = append(args, f.AlsoArgs...)
	}
	return strings.Join(where, " AND "), args
}

func (f Filter) order() string {
	order := "r.started_at DESC, r.id"
	if f.FailedLast {
		order = "CASE WHEN r.delete_failed_at IS NULL THEN 0 ELSE 1 END, r.delete_failed_at, " + order
	}
	return " ORDER BY " + order
}

// MatchingIDs names every recording a filter matches, in the list's order.
func MatchingIDs(ctx context.Context, q store.Querier, f Filter) ([]string, error) {
	cond, args := f.where()
	rows, err := q.Query(ctx, `SELECT r.id FROM recordings r WHERE `+cond+f.order(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// List reads a page of recordings, newest first, with the total.
func List(ctx context.Context, q store.Querier, f Filter) ([]Row, int, error) {
	cond, args := f.where()
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM recordings r WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	rows, err := q.Query(ctx, `SELECT `+rowColumns+` FROM recordings r WHERE `+cond+f.order()+`
		LIMIT ? OFFSET ?`, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	out := []Row{}
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if err := fillParties(ctx, q, out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func fillParties(ctx context.Context, q store.Querier, list []Row) error {
	if len(list) == 0 {
		return nil
	}
	idx := map[string]int{}
	marks := make([]string, len(list))
	args := make([]any, len(list))
	for i, r := range list {
		idx[r.ID] = i
		marks[i] = "?"
		args[i] = r.ID
	}
	rows, err := q.Query(ctx, `SELECT recording_id, extension_id FROM recording_parties WHERE recording_id IN (`+
		strings.Join(marks, ",")+`) ORDER BY recording_id, extension_id`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var rid string
		var ext int64
		if err := rows.Scan(&rid, &ext); err != nil {
			return err
		}
		if i, ok := idx[rid]; ok {
			list[i].ExtensionIDs = append(list[i].ExtensionIDs, idText(ext))
		}
	}
	return rows.Err()
}

// Get reads one recording with its parties.
func Get(ctx context.Context, q store.Querier, id string) (Row, error) {
	r, err := scanRow(q.QueryRow(ctx, `SELECT `+rowColumns+` FROM recordings r WHERE r.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrRecordingNotFound
	}
	if err != nil {
		return r, err
	}
	list := []Row{r}
	if err := fillParties(ctx, q, list); err != nil {
		return r, err
	}
	return list[0], nil
}

// insert writes the row of a recording that started. One that is there
// already, from a write that came too late, stays as it is. The row says from
// the start until when it is kept: a server that stops before the file is made
// finishes it from the row (recover).
func insert(ctx context.Context, q store.Querier, m started, keep, now time.Time) error {
	tracks, _ := json.Marshal(m.Tracks)
	consent := []byte("[]")
	if len(m.ConsentNumbers) > 0 {
		consent, _ = json.Marshal(m.ConsentNumbers)
	}
	queues := []byte("[]")
	if len(m.QueueIDs) > 0 {
		queues, _ = json.Marshal(m.QueueIDs)
	}
	var rule any
	if n, ok := parseID(m.RuleID); ok {
		rule = n
	}
	var account any
	if m.AccountID > 0 {
		account = m.AccountID
	}
	leftOut, leftFrom := "", any(nil)
	if m.LeftOut {
		leftOut, leftFrom = CutLeftOut, store.TimeValue(m.At)
	}
	if _, err := q.Exec(ctx, `INSERT INTO recordings (id, call_id, department_id, direction, emergency, from_number, from_name,
		from_extension_id, to_number, to_name, to_extension_id, trunk_id, reason, rule_id, started_by_extension_id,
		started_by_account_id, started_at, state, tracks, channels, stereo, encrypted, created_at, consent_numbers, conference_room_id,
		queue_ids, no_transcript, keep_until, limit_ms, cut_reason, cut_from)
		VALUES (?, ?, (SELECT id FROM departments WHERE id = ?), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
		(SELECT id FROM recording_rules WHERE id = ?), ?, (SELECT id FROM accounts WHERE id = ?), ?, ?, ?, ?, ?, ?, ?, ?,
		(SELECT id FROM conference_rooms WHERE id = ?), ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO NOTHING`,
		m.ID, m.CallID, nullID(m.DepartmentID), m.Direction, boolInt(m.Emergency), m.From.Number, m.From.Name, m.From.ExtensionID,
		m.To.Number, m.To.Name, m.To.ExtensionID, m.TrunkID, m.Reason, rule, m.StartedBy, account, store.TimeValue(m.At),
		StateRecording, string(tracks), len(m.Tracks), boolInt(m.Stereo), 0, store.TimeValue(now), string(consent), nullID(m.RoomID),
		string(queues), boolInt(m.NoTranscript), orNull(keep), m.LimitMS, leftOut, leftFrom); err != nil {
		return fmt.Errorf("recording %s: %w", m.ID, err)
	}
	for _, ext := range m.Extensions {
		if n, ok := parseID(ext); ok {
			if _, err := q.Exec(ctx, `INSERT INTO recording_parties (recording_id, extension_id) VALUES (?, ?)
				ON CONFLICT (recording_id, extension_id) DO NOTHING`, m.ID, n); err != nil {
				return err
			}
		}
	}
	return nil
}

// Delete removes a recording's row as it was read; false when the row is
// gone or was archived since.
func Delete(ctx context.Context, q store.Querier, row Row) (bool, error) {
	res, err := q.Exec(ctx, `DELETE FROM recordings WHERE id = ? AND location = ? AND archive_name = ?`, row.ID, row.Location, row.ArchiveName)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Usage is what the recordings on the server take.
func Usage(ctx context.Context, q store.Querier) (count int, bytes int64, err error) {
	err = q.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(size_bytes), 0) FROM recordings WHERE location <> ?`, LocationArchive).
		Scan(&count, &bytes)
	return count, bytes, err
}
