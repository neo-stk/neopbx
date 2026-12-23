package access

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Department is a row of departments.
type Department struct {
	ID               int64  `json:"id,string"`
	Name             string `json:"name"`
	IsDefault        bool   `json:"is_default"`
	Language         string `json:"language"`
	TimeZone         string `json:"time_zone"`
	Published        bool   `json:"published"`
	NumberRangeStart string `json:"number_range_start"`
	NumberRangeEnd   string `json:"number_range_end"`
	// HideNumber hides the number on the outside calls of its extensions
	// that take the department's default (#1873).
	HideNumber bool `json:"hide_number"`
	// VideoCalls lets its people make video calls with each other in the
	// web caller ("Video calls between colleagues", #396). Nil, on a new
	// department, means on; every department read from the store has it.
	VideoCalls *bool `json:"video_calls"`
	// PromptSetID is the prompt set its calls speak with; "" takes the
	// default set, in multi-company mode the sound packs (#231).
	PromptSetID string     `json:"prompt_set_id"`
	Members     int        `json:"members"`
	CreatedAt   httpx.Time `json:"created_at"`
	UpdatedAt   httpx.Time `json:"updated_at"`
}

// VideoCallsOn says whether the department's people may make video calls
// with each other: on unless switched off.
func (d Department) VideoCallsOn() bool { return d.VideoCalls == nil || *d.VideoCalls }

// The refusals of the department functions.
var (
	ErrDepartmentName      = errors.New("access: a department needs a name of 1 to 80 characters")
	ErrDepartmentNameTaken = errors.New("access: another department has this name")
	ErrDefaultDepartment   = errors.New("access: the default department cannot be deleted")
	ErrDepartmentNotEmpty  = errors.New("access: the department still has members")
	ErrDepartmentHasFaxes  = errors.New("access: the department's own fax box still holds faxes")
	ErrDepartmentInUse     = errors.New("access: the department still owns extensions, numbers or other parts")
	ErrNumberRange         = errors.New("access: a number range is two numbers of the same length, the first not above the second")
	ErrRangesOverlap       = errors.New("access: the number range overlaps another department's")
	ErrOneDepartment       = errors.New("access: in multi-company mode an account belongs to one department")
	ErrManyMemberships     = errors.New("access: some accounts belong to more than one department")
)

// MultiCompanyKey is the server_config key of multi-company mode, "1" for
// on.
const MultiCompanyKey = "accounts.multi_company"

// MultiCompany reports whether multi-company mode is on.
func MultiCompany(ctx context.Context, q store.Querier) (bool, error) {
	var v string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, MultiCompanyKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read multi-company mode: %w", err)
	}
	return v == "1", nil
}

// MultiCompanyRefusal is why SetMultiCompany does not switch the mode on:
// ErrManyMemberships with the usernames of the accounts in more than one
// department, or ErrRangesOverlap with each pair of departments whose
// number ranges overlap ("Sales 100-199 / Support 150-249").
type MultiCompanyRefusal struct {
	Err   error
	Names []string
}

func (e *MultiCompanyRefusal) Error() string {
	return e.Err.Error() + ": " + strings.Join(e.Names, ", ")
}

func (e *MultiCompanyRefusal) Unwrap() error { return e.Err }

// SetMultiCompany switches multi-company mode. Switching it on is refused
// (MultiCompanyRefusal) while an account belongs to more than one
// department or two departments' number ranges overlap.
func SetMultiCompany(ctx context.Context, tx *store.Tx, on bool) error {
	value := "0"
	if on {
		value = "1"
		rows, err := tx.Query(ctx, `SELECT a.username FROM accounts a WHERE a.id IN
			(SELECT account_id FROM memberships GROUP BY account_id HAVING COUNT(*) > 1) ORDER BY lower(a.username), a.id`)
		if err != nil {
			return err
		}
		var many []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return err
			}
			many = append(many, name)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(many) > 0 {
			return &MultiCompanyRefusal{Err: ErrManyMemberships, Names: many}
		}
		all, err := listAll(ctx, tx)
		if err != nil {
			return err
		}
		var pairs []string
		for i, a := range all {
			for _, b := range all[i+1:] {
				if rangesOverlap(a, b) {
					pairs = append(pairs, numberRange(a)+" / "+numberRange(b))
				}
			}
		}
		if len(pairs) > 0 {
			return &MultiCompanyRefusal{Err: ErrRangesOverlap, Names: pairs}
		}
		if err := forgetOthersPromptSets(ctx, tx); err != nil {
			return err
		}
	}
	err := store.PutConfig(ctx, tx, MultiCompanyKey, value, time.Now())
	return err
}

// numberRange names a department with its number range.
func numberRange(d Department) string {
	return d.Name + " " + d.NumberRangeStart + "-" + d.NumberRangeEnd
}

const departmentColumns = `d.id, d.name, d.is_default, d.language, d.time_zone, d.published,
	d.number_range_start, d.number_range_end, d.hide_number, d.video_calls, COALESCE(d.prompt_set_id, 0),
	(SELECT COUNT(*) FROM memberships m WHERE m.department_id = d.id), d.created_at, d.updated_at`

func scanDepartment(s interface{ Scan(...any) error }) (Department, error) {
	var d Department
	var def, pub, hide, video int
	var set int64
	err := s.Scan(&d.ID, &d.Name, &def, &d.Language, &d.TimeZone, &pub, &d.NumberRangeStart, &d.NumberRangeEnd,
		&hide, &video, &set, &d.Members, &d.CreatedAt, &d.UpdatedAt)
	on := video == 1
	d.IsDefault, d.Published, d.HideNumber, d.VideoCalls = def == 1, pub == 1, hide == 1, &on
	d.PromptSetID = PromptSetText(set)
	return d, err
}

// ListDepartments lists the departments in scope by name, with the total.
func ListDepartments(ctx context.Context, q store.Querier, scope Scope, limit, offset int) ([]Department, int, error) {
	cond, args := scope.SQL("d.id")
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM departments d WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count departments: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+departmentColumns+` FROM departments d WHERE `+cond+
		` ORDER BY lower(d.name), d.id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list departments: %w", err)
	}
	defer rows.Close()
	out := []Department{}
	for rows.Next() {
		d, err := scanDepartment(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

func listAll(ctx context.Context, q store.Querier) ([]Department, error) {
	list, _, err := ListDepartments(ctx, q, Scope{All: true}, 1_000_000, 0)
	return list, err
}

// GetDepartment reads one department; ok is false when there is none.
func GetDepartment(ctx context.Context, q store.Querier, id int64) (Department, bool, error) {
	return getDepartment(ctx, q, id, "")
}

func GetDepartmentForUpdate(ctx context.Context, tx *store.Tx, id int64) (Department, bool, error) {
	return getDepartment(ctx, tx, id, tx.Pick("", " FOR UPDATE OF d"))
}

func getDepartment(ctx context.Context, q store.Querier, id int64, lock string) (Department, bool, error) {
	d, err := scanDepartment(q.QueryRow(ctx, `SELECT `+departmentColumns+` FROM departments d WHERE d.id = ?`+lock, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Department{}, false, nil
	}
	if err != nil {
		return Department{}, false, fmt.Errorf("read department %d: %w", id, err)
	}
	return d, true, nil
}

// DefaultDepartment is the id of the default department.
func DefaultDepartment(ctx context.Context, q store.Querier) (int64, error) {
	var id int64
	if err := q.QueryRow(ctx, `SELECT id FROM departments WHERE is_default = 1`).Scan(&id); err != nil {
		return 0, fmt.Errorf("read the default department: %w", err)
	}
	return id, nil
}

// PublishedDepartments lists the departments published to everyone.
func PublishedDepartments(ctx context.Context, q store.Querier) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT id FROM departments WHERE published = 1 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

var digits = regexp.MustCompile(`^[0-9]{1,15}$`)

// checkDepartment checks the fields of a department to be saved, and in
// multi-company mode that its number range overlaps no other's.
func checkDepartment(ctx context.Context, tx *store.Tx, d Department) error {
	name := strings.TrimSpace(d.Name)
	if name == "" || len([]rune(name)) > 80 {
		return ErrDepartmentName
	}
	var taken int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM departments WHERE lower(name) = lower(?) AND id <> ?`, name, d.ID).Scan(&taken); err != nil {
		return err
	}
	if taken > 0 {
		return ErrDepartmentNameTaken
	}
	if _, err := CheckPromptSet(ctx, tx, d.PromptSetID, d.ID); err != nil {
		return err
	}
	if d.NumberRangeStart != "" || d.NumberRangeEnd != "" {
		if !digits.MatchString(d.NumberRangeStart) || !digits.MatchString(d.NumberRangeEnd) ||
			len(d.NumberRangeStart) != len(d.NumberRangeEnd) || d.NumberRangeStart > d.NumberRangeEnd {
			return ErrNumberRange
		}
		multi, err := MultiCompany(ctx, tx)
		if err != nil {
			return err
		}
		if multi {
			all, err := listAll(ctx, tx)
			if err != nil {
				return err
			}
			for _, other := range all {
				if other.ID != d.ID && rangesOverlap(d, other) {
					return ErrRangesOverlap
				}
			}
		}
	}
	return nil
}

// rangesOverlap reports whether two departments' number ranges share a
// number. Ranges of different lengths never do.
func rangesOverlap(a, b Department) bool {
	if a.NumberRangeStart == "" || b.NumberRangeStart == "" || len(a.NumberRangeStart) != len(b.NumberRangeStart) {
		return false
	}
	return a.NumberRangeStart <= b.NumberRangeEnd && b.NumberRangeStart <= a.NumberRangeEnd
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// CreateDepartment adds a department and returns its id.
func CreateDepartment(ctx context.Context, tx *store.Tx, d Department) (int64, error) {
	d.ID = 0
	if err := checkDepartment(ctx, tx, d); err != nil {
		return 0, err
	}
	now := store.TimeValue(time.Now())
	return tx.Insert(ctx, `INSERT INTO departments (name, is_default, language, time_zone, published,
		number_range_start, number_range_end, hide_number, video_calls, prompt_set_id, created_at, updated_at) VALUES (?, 0, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		strings.TrimSpace(d.Name), d.Language, d.TimeZone, boolInt(d.Published), d.NumberRangeStart, d.NumberRangeEnd,
		boolInt(d.HideNumber), boolInt(d.VideoCallsOn()), PromptSetValue(d.PromptSetID), now, now)
}

// UpdateDepartment saves a department's fields.
func UpdateDepartment(ctx context.Context, tx *store.Tx, d Department) error {
	if err := checkDepartment(ctx, tx, d); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE departments SET name = ?, language = ?, time_zone = ?, published = ?,
		number_range_start = ?, number_range_end = ?, hide_number = ?, video_calls = ?, prompt_set_id = ?, updated_at = ? WHERE id = ?`,
		strings.TrimSpace(d.Name), d.Language, d.TimeZone, boolInt(d.Published), d.NumberRangeStart, d.NumberRangeEnd,
		boolInt(d.HideNumber), boolInt(d.VideoCallsOn()), PromptSetValue(d.PromptSetID), store.TimeValue(time.Now()), d.ID)
	return err
}

var departmentCleanups struct {
	sync.Mutex
	fns []func(ctx context.Context, tx *store.Tx, department int64) error
}

// RegisterDepartmentCleanup adds a function DeleteDepartment runs in its
// transaction before the department goes, for what a part made for the
// department itself (its automatic fax box). A package calls it from
// init.
func RegisterDepartmentCleanup(fn func(ctx context.Context, tx *store.Tx, department int64) error) {
	departmentCleanups.Lock()
	defer departmentCleanups.Unlock()
	departmentCleanups.fns = append(departmentCleanups.fns, fn)
}

// DeleteDepartment removes an empty department that is not the default,
// with what the parts made for it (RegisterDepartmentCleanup).
func DeleteDepartment(ctx context.Context, tx *store.Tx, id int64) error {
	d, ok, err := GetDepartment(ctx, tx, id)
	if err != nil || !ok {
		return err
	}
	if d.IsDefault {
		return ErrDefaultDepartment
	}
	if d.Members > 0 {
		return ErrDepartmentNotEmpty
	}
	departmentCleanups.Lock()
	fns := slices.Clone(departmentCleanups.fns)
	departmentCleanups.Unlock()
	for _, fn := range fns {
		if err := fn(ctx, tx, id); err != nil {
			return err
		}
	}
	// What the department still owns keeps it: the delete would fail on
	// the foreign key (#366)
	for _, table := range departmentParts {
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM `+table+` WHERE department_id = ?`, id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrDepartmentInUse
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM departments WHERE id = ?`, id)
	return err
}

// departmentParts are the tables whose rows keep their department: each
// row must move to another department or go before the department can be
// deleted. Memberships are counted apart; a test keeps the list equal to
// the schema's foreign keys without ON DELETE.
var departmentParts = []string{
	"announcements", "call_flows", "chat_sms_numbers", "conference_rooms", "dids", "discord_channels", "extensions", "fax_boxes",
	"faxes", "inbound_rules", "ivr_menus", "numbers", "paging_groups", "park_slots", "queues", "report_schedules",
	"ring_groups", "route_points", "schedules", "voicemail_boxes",
}

// Member is an account's membership as the department's member list
// shows it.
type Member struct {
	AccountID   int64      `json:"user_id,string"`
	Username    string     `json:"username"`
	DisplayName string     `json:"display_name"`
	Role        string     `json:"role"`
	Since       httpx.Time `json:"created_at"`
}

// Members lists a department's members by username, with the total.
func Members(ctx context.Context, q store.Querier, department int64, limit, offset int) ([]Member, int, error) {
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM memberships WHERE department_id = ?`, department).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT a.id, a.username, a.first_name, a.last_name, m.role, m.created_at
		FROM memberships m JOIN accounts a ON a.id = m.account_id
		WHERE m.department_id = ? ORDER BY a.username LIMIT ? OFFSET ?`, department, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		var m Member
		var first, last string
		if err := rows.Scan(&m.AccountID, &m.Username, &first, &last, &m.Role, &m.Since); err != nil {
			return nil, 0, err
		}
		m.DisplayName = DisplayName(first, last, m.Username)
		out = append(out, m)
	}
	return out, total, rows.Err()
}

// DisplayName is the first and last name, else the username.
func DisplayName(first, last, username string) string {
	if n := strings.TrimSpace(strings.TrimSpace(first) + " " + strings.TrimSpace(last)); n != "" {
		return n
	}
	return username
}

// MembershipRole is the account's role in the department, "" for none.
func MembershipRole(ctx context.Context, q store.Querier, account, department int64) (string, error) {
	var role string
	err := q.QueryRow(ctx, `SELECT role FROM memberships WHERE account_id = ? AND department_id = ?`, account, department).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return role, err
}

// SetMembership puts the account into the department with the role, or
// changes its role there. In multi-company mode an account with a
// membership elsewhere is refused (ErrOneDepartment). The caller checked
// that the role exists and is a department role.
//
// The memberships of an account with a system role decide its panel caps
// with them: their change needs proof (decision P151d).
func SetMembership(ctx context.Context, tx *store.Tx, proof signinproof.Proof, account, department int64, role string) error {
	if err := ProvedFor(ctx, tx, proof, account); err != nil {
		return err
	}
	multi, err := MultiCompany(ctx, tx)
	if err != nil {
		return err
	}
	if multi {
		var elsewhere int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM memberships WHERE account_id = ? AND department_id <> ?`, account, department).Scan(&elsewhere); err != nil {
			return err
		}
		if elsewhere > 0 {
			return ErrOneDepartment
		}
	}
	if err := LockRole(ctx, tx, role); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (account_id, department_id) DO UPDATE SET role = excluded.role`,
		account, department, role, store.TimeValue(time.Now()))
	return err
}

// RemoveMembership takes the account out of the department.
func RemoveMembership(ctx context.Context, tx *store.Tx, proof signinproof.Proof, account, department int64) error {
	if err := ProvedFor(ctx, tx, proof, account); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM memberships WHERE account_id = ? AND department_id = ?`, account, department)
	return err
}
