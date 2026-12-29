// Package auditlog keeps the audit log: one row for every change of state,
// who made it, through what, from where, and on what.
//
// A route writes its entry with Write, in the same transaction as the
// change when there is one. The action is a literal string at the call,
// "<area>.<what>" in the past tense ("account.created",
// "session.ended"), so a scan of the code finds every action the server
// writes. Details are a small JSON object; Redact takes secrets out of it
// before it is stored, and no route puts a password, token or code into
// it in the first place.
package auditlog

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Via says how a change reached the server.
const (
	ViaSession = "session"
	ViaApp     = "app"
	ViaToken   = "token"
	ViaLocal   = "local"
	ViaSystem  = "system"
)

// Actor is who made a change.
type Actor struct {
	// ID is the account, 0 for none (a failed sign-in, the server itself).
	ID   int64
	Name string
	// ImpersonatorID is the admin behind "sign in as", 0 for none.
	ImpersonatorID   int64
	ImpersonatorName string
	Via              string
	IP               string
}

// Entry is one change.
type Entry struct {
	// Action is a literal string at the call: "account.created".
	Action     string
	TargetType string
	TargetID   string
	// DepartmentID is the department the change happened in, 0 for a
	// change outside any. Department managers read the entries of their
	// departments.
	DepartmentID int64
	Details      map[string]any
}

// secretWords mark a detail whose value is never stored.
var secretWords = []string{"password", "secret", "token", "code", "hash", "key", "otp", "cookie", "authorization"}

// Redact replaces the values of details whose name says they hold a
// secret with "[redacted]", in nested objects too. Codecs are audio
// formats, no codes, and everybody dials a dial_code.
func Redact(details map[string]any) map[string]any {
	if details == nil {
		return nil
	}
	out := make(map[string]any, len(details))
	for k, v := range details {
		lower := strings.ToLower(k)
		secret := false
		for _, w := range secretWords {
			if lower != "codecs" && lower != "dial_code" && strings.Contains(lower, w) {
				secret = true
				break
			}
		}
		switch {
		case secret:
			out[k] = "[redacted]"
		default:
			if m, ok := v.(map[string]any); ok {
				out[k] = Redact(m)
			} else {
				out[k] = v
			}
		}
	}
	return out
}

// Write stores an entry.
func Write(ctx context.Context, q store.Querier, a Actor, e Entry) error {
	details := "{}"
	if len(e.Details) > 0 {
		b, err := json.Marshal(Redact(e.Details))
		if err != nil {
			return fmt.Errorf("audit details: %w", err)
		}
		details = string(b)
	}
	var actor, imp, dept any
	if a.ID != 0 {
		actor = a.ID
	}
	if a.ImpersonatorID != 0 {
		imp = a.ImpersonatorID
	}
	if e.DepartmentID != 0 {
		dept = e.DepartmentID
	}
	via := a.Via
	if via == "" {
		via = ViaSystem
	}
	_, err := q.Exec(ctx, `INSERT INTO audit_log (at, actor_id, actor_name, impersonator_id, impersonator_name, via, ip, action,
		target_type, target_id, department_id, details) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		store.TimeValue(time.Now()), actor, a.Name, imp, a.ImpersonatorName, via, a.IP, e.Action,
		e.TargetType, e.TargetID, dept, details)
	if err != nil {
		return fmt.Errorf("write the audit entry %s: %w", e.Action, err)
	}
	return nil
}

// WriteForAccount stores an entry about an account once for each
// department the account belongs to, so the managers of each see it; an
// account without a department gets one entry for the whole server. A
// deletion writes it before the memberships go.
func WriteForAccount(ctx context.Context, q store.Querier, a Actor, account int64, e Entry) error {
	rows, err := q.Query(ctx, `SELECT department_id FROM memberships WHERE account_id = ? ORDER BY department_id`, account)
	if err != nil {
		return err
	}
	var departments []int64
	for rows.Next() {
		var department int64
		if err := rows.Scan(&department); err != nil {
			rows.Close()
			return err
		}
		departments = append(departments, department)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	return WriteForDepartments(ctx, q, a, departments, e)
}

// WriteForDepartments stores an entry once for each of the departments, or
// one for the whole server when there is none.
func WriteForDepartments(ctx context.Context, q store.Querier, a Actor, departments []int64, e Entry) error {
	if len(departments) == 0 {
		departments = []int64{0}
	}
	for _, department := range departments {
		e.DepartmentID = department
		if err := Write(ctx, q, a, e); err != nil {
			return err
		}
	}
	return nil
}

// Row is an entry as the API lists it.
type Row struct {
	ID               string         `json:"id"`
	At               httpx.Time     `json:"at"`
	ActorID          *string        `json:"actor_id"`
	ActorName        string         `json:"actor_name"`
	ImpersonatorID   *string        `json:"impersonator_id"`
	ImpersonatorName string         `json:"impersonator_name"`
	Via              string         `json:"via"`
	IP               string         `json:"ip"`
	Action           string         `json:"action"`
	TargetType       string         `json:"target_type"`
	TargetID         string         `json:"target_id"`
	DepartmentID     *string        `json:"department_id"`
	Details          map[string]any `json:"details"`
}

// Filter narrows a listing. Empty fields do not filter.
type Filter struct {
	// Action matches the action, or every action under it with a
	// trailing dot ("account.").
	Action     string
	ActorID    int64
	TargetType string
	TargetID   string
	From, To   time.Time
	// Departments is the scope: the condition and arguments of
	// access.Scope.SQL on the department column, which also lets entries
	// without a department through only for a scope of all.
	ScopeSQL  string
	ScopeArgs []any
}

// List lists entries, newest first, with the total.
func List(ctx context.Context, q store.Querier, f Filter, limit, offset int) ([]Row, int, error) {
	conds := []string{}
	args := []any{}
	if f.ScopeSQL != "" {
		conds = append(conds, f.ScopeSQL)
		args = append(args, f.ScopeArgs...)
	}
	if f.Action != "" {
		if strings.HasSuffix(f.Action, ".") {
			conds = append(conds, `action LIKE ? ESCAPE '\'`)
			args = append(args, store.EscapeLike(f.Action)+"%")
		} else {
			conds = append(conds, `action = ?`)
			args = append(args, f.Action)
		}
	}
	if f.ActorID != 0 {
		conds = append(conds, `actor_id = ?`)
		args = append(args, f.ActorID)
	}
	if f.TargetType != "" {
		conds = append(conds, `target_type = ?`)
		args = append(args, f.TargetType)
	}
	if f.TargetID != "" {
		conds = append(conds, `target_id = ?`)
		args = append(args, f.TargetID)
	}
	if !f.From.IsZero() {
		conds = append(conds, `at >= ?`)
		args = append(args, store.TimeValue(f.From))
	}
	if !f.To.IsZero() {
		conds = append(conds, `at < ?`)
		args = append(args, store.TimeValue(f.To))
	}
	where := "1=1"
	if len(conds) > 0 {
		where = strings.Join(conds, " AND ")
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count audit entries: %w", err)
	}
	out, err := read(ctx, q, where+` ORDER BY at DESC, id DESC LIMIT ? OFFSET ?`, append(args, limit, offset))
	return out, total, err
}

const (
	// refusedSignIn is the action of a sign-in that did not work.
	refusedSignIn = "auth.sign_in_failed"
	// sessionEnded is the end of one session; ended by an administrator, its
	// details name the account.
	sessionEnded = "session.ended"
	// accountUpdated is a change of a person's details by an administrator.
	accountUpdated = "account.updated"
)

// OfAccount lists the newest entries about one account: the actions own
// of the account itself, the actions target anybody took on it, a new
// address and the end of a single session by an administrator, and the
// sign-ins refused under its username since the account was made. An
// entry WriteForAccount stored once for each department counts once.
func OfAccount(ctx context.Context, q store.Querier, account int64, username string, since time.Time, own, target []string, limit int) ([]Row, error) {
	ownIn, ownArgs := store.In(own)
	targetIn, targetArgs := store.In(target)
	name, err := json.Marshal(username)
	if err != nil {
		return nil, err
	}
	id := fmt.Sprint(account)
	args := append([]any{account}, ownArgs...)
	args = append(args, id)
	args = append(args, targetArgs...)
	args = append(args, id, accountUpdated, `%"email_changed":true%`)
	args = append(args, sessionEnded, store.TimeValue(since), `%"account_id":"`+id+`"%`)
	args = append(args, refusedSignIn, store.TimeValue(since), `%"username":`+store.EscapeLike(string(name))+`%`)
	where := `(actor_id = ? AND action IN ` + ownIn + `) OR (target_type = 'account' AND target_id = ? AND action IN ` + targetIn + `)
		OR (target_type = 'account' AND target_id = ? AND action = ? AND details LIKE ?)
		OR (action = ? AND at >= ? AND details LIKE ?)
		OR (action = ? AND at >= ? AND details LIKE ? ESCAPE '\') ORDER BY at DESC, id DESC LIMIT ?`
	// The copies of one entry fill the rows of an account in many
	// departments, so read more until there are enough entries or no more rows
	for n := 4 * limit; ; n *= 4 {
		rows, err := read(ctx, q, where, append(args, n))
		if err != nil {
			return nil, err
		}
		if out := foldCopies(rows, limit, id); len(out) == limit || len(rows) < n {
			return out, nil
		}
	}
}

// foldCopies are the newest limit entries of rows about the account id, the
// copies WriteForAccount stored of one counted once.
func foldCopies(rows []Row, limit int, id string) []Row {
	out := []Row{}
	for _, r := range rows {
		if of, ok := r.Details["account_id"]; ok && r.Action == sessionEnded && of != id {
			// Somebody else's session, which this account ended
			continue
		}
		if n := len(out); n > 0 && r.Action == out[n-1].Action && r.TargetID == out[n-1].TargetID && (r.TargetType == "account" || r.Action == sessionEnded) &&
			r.DepartmentID != nil && out[n-1].DepartmentID != nil && *r.DepartmentID != *out[n-1].DepartmentID &&
			out[n-1].At.Sub(r.At.Time) < time.Second {
			// Compared with the copy before it, so three departments count once
			out[n-1].DepartmentID, out[n-1].At = r.DepartmentID, r.At
			continue
		}
		if len(out) == limit {
			break
		}
		out = append(out, r)
	}
	return out
}

// read reads the entries a condition picks.
func read(ctx context.Context, q store.Querier, where string, args []any) ([]Row, error) {
	rows, err := q.Query(ctx, `SELECT id, at, actor_id, actor_name, impersonator_id, impersonator_name, via, ip, action,
		target_type, target_id, department_id, details FROM audit_log WHERE `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("list audit entries: %w", err)
	}
	defer rows.Close()
	out := []Row{}
	for rows.Next() {
		var r Row
		var id int64
		var actor, imp, dept *int64
		var details string
		if err := rows.Scan(&id, &r.At, &actor, &r.ActorName, &imp, &r.ImpersonatorName, &r.Via, &r.IP, &r.Action,
			&r.TargetType, &r.TargetID, &dept, &details); err != nil {
			return nil, err
		}
		r.ID = fmt.Sprint(id)
		r.ActorID, r.ImpersonatorID, r.DepartmentID = idText(actor), idText(imp), idText(dept)
		r.Details = map[string]any{}
		_ = json.Unmarshal([]byte(details), &r.Details)
		out = append(out, r)
	}
	return out, rows.Err()
}

func idText(id *int64) *string {
	if id == nil {
		return nil
	}
	s := fmt.Sprint(*id)
	return &s
}

// RetentionDays is how long entries are kept by default.
const RetentionDays = 365

// directoryNames are the details that name entries of the directory: DNs
// everywhere, and the directory's entry ids in its own entries.
var directoryNames = []string{"dn", "previous_dn", "account_dn", "sign_in_dn"}

var directoryIDs = []string{"entry_id", "entry_id_now", "previous_entry_id", "account_entry_id", "sign_in_entry_id"}

// ForViewer is the row as a viewer sees it: in full when their audit
// permission reaches every department, else as ForDepartment. The audit
// list, the audit report and its export all go by it (decision P151a).
func ForViewer(r Row, all bool) Row {
	if all {
		return r
	}
	return r.ForDepartment()
}

// AddressSQL is the audit row's address column as a viewer may see it, for
// a query: the column itself when their audit permission reaches every
// department, else an empty text, as ForDepartment leaves the address out.
func AddressSQL(col string, all bool) string {
	if all {
		return col
	}
	return "''"
}

// ForDepartment is the row as someone sees it whose audit permission
// reaches only some departments, such as a department's manager: who did
// what to whom, when and with which stated reason, but not the address
// the change came from and no names or ids of directory entries, which
// may be another department's people (decision P151).
func (r Row) ForDepartment() Row {
	r.IP = ""
	if len(r.Details) == 0 {
		return r
	}
	directory := strings.Contains(r.Action, "directory_entry")
	out := make(map[string]any, len(r.Details))
	for k, v := range r.Details {
		if slices.Contains(directoryNames, k) || (directory && slices.Contains(directoryIDs, k)) {
			continue
		}
		out[k] = v
	}
	r.Details = out
	return r
}
