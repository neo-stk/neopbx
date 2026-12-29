package phonebook

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Viewer is who reads or changes the books: an account with its grants.
type Viewer struct {
	AccountID    int64
	Grants       *access.Grants
	Published    []int64
	MultiCompany bool
}

// ViewerOf reads what decides an account's view of the company book.
func ViewerOf(ctx context.Context, q store.Querier, accountID int64, g *access.Grants) (Viewer, error) {
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return Viewer{}, err
	}
	published, err := access.PublishedDepartments(ctx, q)
	if err != nil {
		return Viewer{}, err
	}
	return Viewer{AccountID: accountID, Grants: g, Published: published, MultiCompany: multi}, nil
}

// CompanyScope is the departments whose company entries the viewer sees:
// those phonebook.view reaches, and outside multi-company mode the
// published ones too when the viewer holds phonebook.view at all.
func (v Viewer) CompanyScope() access.Scope {
	s := v.Grants.Scope("phonebook.view")
	if s.All || s.None() || v.MultiCompany {
		return s
	}
	seen := map[int64]bool{}
	for _, id := range s.IDs {
		seen[id] = true
	}
	for _, id := range v.Published {
		if !seen[id] {
			seen[id] = true
			s.IDs = append(s.IDs, id)
		}
	}
	return s
}

// OwnBook reports whether the request reaches the account's personal book: a
// scoped API token when its permissions name one of the phonebook.
func (v Viewer) OwnBook() bool {
	return v.Grants.ActsForSelfWith("phonebook.view") || v.Grants.ActsForSelfWith("phonebook.edit")
}

// MayEdit reports whether the viewer may change an entry.
func (v Viewer) MayEdit(e Entry) bool {
	if e.Scope == ScopePersonal {
		return v.OwnBook() && e.accountID != nil && *e.accountID == v.AccountID
	}
	return e.DepartmentID != nil && v.Grants.HasIn("phonebook.edit", *e.DepartmentID)
}

// visible is the SQL condition of the entries the viewer sees in scope
// ("" for both books).
func (v Viewer) visible(scope string) (string, []any) {
	personal, own := `(p.scope = 'personal' AND p.account_id = ?)`, []any{v.AccountID}
	if !v.OwnBook() {
		personal, own = `(1=0)`, nil
	}
	cond, args := v.CompanyScope().SQL("p.department_id")
	company := `(p.scope = 'company' AND ` + cond + `)`
	switch scope {
	case ScopePersonal:
		return personal, own
	case ScopeCompany:
		return company, args
	}
	return `(` + personal + ` OR ` + company + `)`, append(own, args...)
}

// Filter narrows a list.
type Filter struct {
	// Scope is personal, company or "" for both.
	Scope string
	// Search matches the names, the company, the mail address and the
	// digits of the numbers.
	Search string
	// DepartmentID keeps the company entries of one department.
	DepartmentID int64
}

const entryColumns = `p.id, p.scope, p.account_id, p.department_id, p.first_name, p.last_name, p.company, p.email, p.created_at, p.updated_at`

func scanEntry(s interface{ Scan(...any) error }) (Entry, error) {
	var e Entry
	var account, department sql.NullInt64
	err := s.Scan(&e.ID, &e.Scope, &account, &department, &e.FirstName, &e.LastName, &e.Company, &e.Email, &e.CreatedAt, &e.UpdatedAt)
	if account.Valid {
		id := account.Int64
		e.accountID = &id
	}
	if department.Valid {
		id := department.Int64
		e.DepartmentID = &id
	}
	e.DisplayName = e.Name()
	return e, err
}

// SearchDigits turns what a person types into the digits to look for in
// E.164 numbers: "030 2312" looks for "302312", "0049 30" for "4930". Text
// with letters is a name or an address, whose digits are no number: "" then.
func SearchDigits(s string) string {
	if strings.ContainsFunc(s, unicode.IsLetter) {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	switch {
	case strings.HasPrefix(d, "00"):
		d = d[2:]
	case strings.HasPrefix(d, "0"):
		d = d[1:]
	}
	return d
}

// List lists the entries the viewer sees, by name.
func List(ctx context.Context, q store.Querier, v Viewer, f Filter, limit, offset int) ([]Entry, int, error) {
	if f.Scope != "" && f.Scope != ScopePersonal && f.Scope != ScopeCompany {
		return nil, 0, ErrScopeInvalid
	}
	st, err := ReadSettings(ctx, q)
	if err != nil {
		return nil, 0, fmt.Errorf("read the phonebook settings: %w", err)
	}
	cond, args := v.visible(f.Scope)
	if f.DepartmentID != 0 {
		cond += ` AND p.department_id = ?`
		args = append(args, f.DepartmentID)
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		like := "%" + store.EscapeLike(strings.ToLower(s)) + "%"
		match := store.LowerFor("p.first_name || ' ' || p.last_name", s) + ` LIKE ? ESCAPE '\' OR ` + store.LowerFor("p.company", s) + ` LIKE ? ESCAPE '\' OR ` + store.LowerFor("p.email", s) + ` LIKE ? ESCAPE '\'`
		args = append(args, like, like, like)
		if d := SearchDigits(s); len(d) >= 2 {
			match += ` OR EXISTS (SELECT 1 FROM phonebook_numbers n WHERE n.entry_id = p.id AND n.number LIKE ?)`
			args = append(args, "%"+d+"%")
		}
		cond += ` AND (` + match + `)`
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM phonebook_entries p WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count phonebook: %w", err)
	}
	out, err := entriesOf(ctx, q, cond, args, st, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	for i := range out {
		out[i].CanEdit = v.MayEdit(out[i])
	}
	return out, total, nil
}

// OfDepartment lists the company entries of one department by name, for a
// phone that has no person of its own.
func OfDepartment(ctx context.Context, q store.Querier, department int64, limit int) ([]Entry, error) {
	st, err := ReadSettings(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("read the phonebook settings: %w", err)
	}
	return entriesOf(ctx, q, `p.scope = 'company' AND p.department_id = ?`, []any{department}, st, limit, 0)
}

// entriesOf reads the entries under cond with their numbers.
func entriesOf(ctx context.Context, q store.Querier, cond string, args []any, st Settings, limit, offset int) ([]Entry, error) {
	rows, err := q.Query(ctx, `SELECT `+entryColumns+` FROM phonebook_entries p WHERE `+cond+
		` ORDER BY `+st.orderBy()+` LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, fmt.Errorf("list phonebook: %w", err)
	}
	out := []Entry{}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, loadNumbers(ctx, q, out)
}

// numbersAtOnce is how many entries' numbers one statement reads.
const numbersAtOnce = 1000

// loadNumbers fills the numbers of the entries.
func loadNumbers(ctx context.Context, q store.Querier, entries []Entry) error {
	if len(entries) == 0 {
		return nil
	}
	// A book may hold more entries than a statement takes values
	for len(entries) > numbersAtOnce {
		if err := loadNumbers(ctx, q, entries[:numbersAtOnce]); err != nil {
			return err
		}
		entries = entries[numbersAtOnce:]
	}
	at := map[int64]int{}
	ids := make([]int64, len(entries))
	for i, e := range entries {
		at[e.ID] = i
		ids[i] = e.ID
		entries[i].Numbers = []Number{}
	}
	in, args := store.In(ids)
	rows, err := q.Query(ctx, `SELECT entry_id, kind, number FROM phonebook_numbers WHERE entry_id IN `+in, args...)
	if err != nil {
		return fmt.Errorf("read numbers: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n Number
		if err := rows.Scan(&id, &n.Kind, &n.Number); err != nil {
			return err
		}
		i := at[id]
		entries[i].Numbers = append(entries[i].Numbers, n)
	}
	for i := range entries {
		sortNumbers(entries[i].Numbers)
	}
	return rows.Err()
}

// Get reads an entry the viewer sees, else ErrNotFound.
func Get(ctx context.Context, q store.Querier, v Viewer, id int64) (Entry, error) {
	cond, args := v.visible("")
	e, err := scanEntry(q.QueryRow(ctx, `SELECT `+entryColumns+` FROM phonebook_entries p WHERE p.id = ? AND `+cond,
		append([]any{id}, args...)...))
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	if err != nil {
		return e, err
	}
	list := []Entry{e}
	if err := loadNumbers(ctx, q, list); err != nil {
		return e, err
	}
	e = list[0]
	e.CanEdit = v.MayEdit(e)
	return e, nil
}

// Owner is the book a new entry goes into; Place makes one.
type Owner struct {
	scope      string
	account    *int64
	department *int64
}

// Place says which book a new entry goes into: the viewer's own for
// personal, a department's for company. A company entry needs
// phonebook.edit there; without a department named, the one department
// the permission reaches, or the default department for a system role.
func Place(ctx context.Context, q store.Querier, v Viewer, scope string, department int64) (Owner, error) {
	switch scope {
	case ScopePersonal:
		if !v.OwnBook() {
			return Owner{}, errForbidden
		}
		id := v.AccountID
		return Owner{scope: ScopePersonal, account: &id}, nil
	case ScopeCompany:
	default:
		return Owner{}, ErrScopeInvalid
	}
	s := v.Grants.Scope("phonebook.edit")
	if department == 0 {
		switch {
		case s.All:
			id, err := access.DefaultDepartment(ctx, q)
			if err != nil {
				return Owner{}, err
			}
			department = id
		case len(s.IDs) == 1:
			department = s.IDs[0]
		case s.None():
			return Owner{}, errForbidden
		default:
			return Owner{}, ErrDepartmentMissing
		}
	}
	if !v.Grants.HasIn("phonebook.edit", department) {
		return Owner{}, errForbidden
	}
	return Owner{scope: ScopeCompany, department: &department}, nil
}

// ErrForbidden: the viewer may not write that book or entry.
var ErrForbidden = &Problem{Status: 403, Code: "permission_denied"}

var errForbidden = ErrForbidden

// IsForbidden reports the refusal of a book the viewer may not write.
func IsForbidden(err error) bool { return errors.Is(err, errForbidden) }

// PersonalOwner is an account's own book, for tools that write it
// directly (devseed).
func PersonalOwner(account int64) Owner { return Owner{scope: ScopePersonal, account: &account} }

// CompanyOwner is a department's company book, for tools that write it
// directly (devseed).
func CompanyOwner(department int64) Owner { return Owner{scope: ScopeCompany, department: &department} }

// Department is the department of a company book, nil for a personal one.
func (o Owner) Department() *int64 { return o.department }

// Duplicate reports whether the book of o already has an entry with one
// of e's numbers.
func duplicate(ctx context.Context, q store.Querier, o Owner, e Entry, except int64) (bool, error) {
	for _, n := range e.Numbers {
		var cond string
		args := []any{n.Number, except}
		if o.scope == ScopePersonal {
			cond, args = `p.scope = 'personal' AND p.account_id = ?`, append(args, *o.account)
		} else {
			cond, args = `p.scope = 'company' AND p.department_id = ?`, append(args, *o.department)
		}
		var one int
		err := q.QueryRow(ctx, `SELECT 1 FROM phonebook_numbers n JOIN phonebook_entries p ON p.id = n.entry_id
			WHERE n.number = ? AND p.id <> ? AND `+cond+` LIMIT 1`, args...).Scan(&one)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}
	}
	return false, nil
}

// Create adds a checked entry to the book of o. An entry with a number
// the book already has is refused with ErrDuplicate.
func Create(ctx context.Context, tx *store.Tx, o Owner, e Entry, now time.Time) (int64, error) {
	if dup, err := duplicate(ctx, tx, o, e, 0); err != nil {
		return 0, err
	} else if dup {
		return 0, ErrDuplicate
	}
	id, err := tx.Insert(ctx, `INSERT INTO phonebook_entries (scope, account_id, department_id, first_name, last_name, company, email,
		created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.scope, o.account, o.department, e.FirstName, e.LastName, e.Company, e.Email, store.TimeValue(now), store.TimeValue(now))
	if err != nil {
		return 0, err
	}
	return id, setNumbers(ctx, tx, id, e.Numbers)
}

func setNumbers(ctx context.Context, tx *store.Tx, id int64, ns []Number) error {
	if _, err := tx.Exec(ctx, `DELETE FROM phonebook_numbers WHERE entry_id = ?`, id); err != nil {
		return err
	}
	for _, n := range ns {
		if _, err := tx.Exec(ctx, `INSERT INTO phonebook_numbers (entry_id, kind, number) VALUES (?, ?, ?)`, id, n.Kind, n.Number); err != nil {
			return err
		}
	}
	return nil
}

// Update saves the checked fields of an entry the viewer may change.
func Update(ctx context.Context, tx *store.Tx, old Entry, e Entry, now time.Time) error {
	o := Owner{scope: old.Scope, account: old.accountID, department: old.DepartmentID}
	if dup, err := duplicate(ctx, tx, o, e, old.ID); err != nil {
		return err
	} else if dup {
		return ErrDuplicate
	}
	if _, err := tx.Exec(ctx, `UPDATE phonebook_entries SET first_name = ?, last_name = ?, company = ?, email = ?, updated_at = ? WHERE id = ?`,
		e.FirstName, e.LastName, e.Company, e.Email, store.TimeValue(now), old.ID); err != nil {
		return err
	}
	return setNumbers(ctx, tx, old.ID, e.Numbers)
}

// Delete removes an entry with its numbers.
func Delete(ctx context.Context, tx *store.Tx, id int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM phonebook_numbers WHERE entry_id = ?`, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM phonebook_entries WHERE id = ?`, id)
	return err
}

// Match is what a number's lookup found.
type Match struct {
	Entry Entry
	Kind  string
	// LastDigits: no entry has the whole number, this one's number ends in
	// the same digits (Settings.MatchDigits).
	LastDigits bool
}

// Lookup finds the entry with an E.164 number that the viewer sees: the
// personal book first, then the company book; the oldest entry wins. When
// no book has the whole number, the last digits decide the same way
// (Settings.MatchDigits).
func Lookup(ctx context.Context, q store.Querier, v Viewer, e164 string) (Match, bool, error) {
	digits, err := lastDigits(ctx, q, e164)
	if err != nil {
		return Match{}, false, err
	}
	tries := []string{""}
	if digits != "" {
		tries = append(tries, digits)
	}
	for _, by := range tries {
		for _, scope := range []string{ScopePersonal, ScopeCompany} {
			cond, args := v.visible(scope)
			id, kind, found, err := find(ctx, q, e164, by, cond, args)
			if err != nil {
				return Match{}, false, err
			}
			if !found {
				continue
			}
			e, err := Get(ctx, q, v, id)
			if err != nil {
				return Match{}, false, err
			}
			return Match{Entry: e, Kind: kind, LastDigits: by != ""}, true, nil
		}
	}
	return Match{}, false, nil
}

// lastDigits are the last digits of e164 the settings compare numbers by,
// "" when only the whole number counts or e164 has no more digits than
// that.
func lastDigits(ctx context.Context, q store.Querier, e164 string) (string, error) {
	st, err := ReadSettings(ctx, q)
	if err != nil {
		return "", fmt.Errorf("read the phonebook settings: %w", err)
	}
	d := strings.TrimPrefix(e164, "+")
	if st.MatchDigits == 0 || len(d) <= st.MatchDigits || strings.Trim(d, "0123456789") != "" {
		return "", nil
	}
	return d[len(d)-st.MatchDigits:], nil
}

// find returns the oldest entry under cond with the number e164, or with
// digits set the one whose number ends in them. Different numbers that end
// in the same digits name nobody: any of them would be a guess.
func find(ctx context.Context, q store.Querier, e164, digits, cond string, args []any) (id int64, kind string, found bool, err error) {
	match, arg := `n.number = ?`, e164
	if digits != "" {
		match, arg = `n.number LIKE ?`, "%"+digits
	}
	from := ` FROM phonebook_numbers n JOIN phonebook_entries p ON p.id = n.entry_id WHERE ` + match + ` AND ` + cond
	args = append([]any{arg}, args...)
	if digits != "" {
		var numbers int
		if err := q.QueryRow(ctx, `SELECT COUNT(DISTINCT n.number)`+from, args...).Scan(&numbers); err != nil || numbers != 1 {
			return 0, "", false, err
		}
	}
	err = q.QueryRow(ctx, `SELECT p.id, n.kind`+from+` ORDER BY p.id LIMIT 1`, args...).Scan(&id, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, nil
	}
	return id, kind, err == nil, err
}

// Names gives the names the books the viewer sees have for E.164 numbers:
// the personal book first, then the company book; the oldest entry wins. Only
// a whole number counts.
func Names(ctx context.Context, q store.Querier, v Viewer, numbers []string) (map[string]string, error) {
	names := map[string]string{}
	if len(numbers) == 0 {
		return names, nil
	}
	args := make([]any, len(numbers))
	for i, n := range numbers {
		args[i] = n
	}
	cond, seen := v.visible("")
	rows, err := q.Query(ctx, `SELECT n.number, p.first_name, p.last_name, p.company FROM phonebook_numbers n JOIN phonebook_entries p ON p.id = n.entry_id
		WHERE n.number IN (?`+strings.Repeat(",?", len(numbers)-1)+`) AND `+cond+` ORDER BY CASE p.scope WHEN 'personal' THEN 0 ELSE 1 END, p.id`, append(args, seen...)...)
	if err != nil {
		return nil, fmt.Errorf("read the names of numbers: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var number string
		var e Entry
		if err := rows.Scan(&number, &e.FirstName, &e.LastName, &e.Company); err != nil {
			return nil, err
		}
		if names[number] == "" {
			names[number] = e.Name()
		}
	}
	return names, rows.Err()
}

// Book lists every entry of one book the viewer sees, for an export.
func Book(ctx context.Context, q store.Querier, v Viewer, scope string, department int64) ([]Entry, error) {
	cond, args := v.visible(scope)
	if department != 0 {
		cond += ` AND p.department_id = ?`
		args = append(args, department)
	}
	rows, err := q.Query(ctx, `SELECT `+entryColumns+` FROM phonebook_entries p WHERE `+cond+` ORDER BY p.id`, args...)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, loadNumbers(ctx, q, out)
}

// CompanyLookup finds the company entry of a department with an E.164
// number, for the name of a call (package lookup): the oldest entry wins.
// It sees no personal book, because a call belongs to a department, not
// to a person.
func CompanyLookup(ctx context.Context, q store.Querier, department int64, e164 string) (Match, bool, error) {
	const cond = `p.scope = 'company' AND p.department_id = ?`
	var digits string
	id, kind, found, err := find(ctx, q, e164, "", cond, []any{department})
	if err == nil && !found {
		if digits, err = lastDigits(ctx, q, e164); err == nil && digits != "" {
			id, kind, found, err = find(ctx, q, e164, digits, cond, []any{department})
		}
	}
	if err != nil || !found {
		return Match{}, false, err
	}
	e, err := scanEntry(q.QueryRow(ctx, `SELECT `+entryColumns+` FROM phonebook_entries p WHERE p.id = ?`, id))
	if err != nil {
		return Match{}, false, err
	}
	return Match{Entry: e, Kind: kind, LastDigits: digits != ""}, true, nil
}
