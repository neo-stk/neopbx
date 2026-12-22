package calling

import (
	"context"
	"fmt"
	"maps"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// DIDFilter narrows ListDIDsBy. Empty fields do not narrow.
type DIDFilter struct {
	TrunkID      int64
	DepartmentID int64
	// Search matches the digits of the number or the name.
	Search string
}

// ListDIDsBy lists the DIDs in scope by number, narrowed by the filter.
func ListDIDsBy(ctx context.Context, q store.Querier, scope access.Scope, f DIDFilter, limit, offset int) ([]DID, int, error) {
	cond, args := scope.SQL("d.department_id")
	if f.TrunkID != 0 {
		cond += ` AND d.trunk_id = ?`
		args = append(args, f.TrunkID)
	}
	if f.DepartmentID != 0 {
		cond += ` AND d.department_id = ?`
		args = append(args, f.DepartmentID)
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		digits := ""
		// The digits of a name are no number
		if !strings.ContainsFunc(s, unicode.IsLetter) {
			digits = strings.Map(func(r rune) rune {
				if r >= '0' && r <= '9' {
					return r
				}
				return -1
			}, s)
		}
		like := "%" + store.EscapeLike(strings.ToLower(s)) + "%"
		if digits != "" {
			cond += ` AND (d.number LIKE ? ESCAPE '\' OR lower(d.name) LIKE ? ESCAPE '\')`
			args = append(args, "%"+store.EscapeLike(digits)+"%", like)
		} else {
			cond += ` AND lower(d.name) LIKE ? ESCAPE '\'`
			args = append(args, like)
		}
	}
	total, err := count(ctx, q, `SELECT COUNT(*) FROM dids d WHERE `+cond, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("count dids: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+didColumns+` FROM dids d WHERE `+cond+` ORDER BY d.number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list dids: %w", err)
	}
	defer rows.Close()
	out := []DID{}
	for rows.Next() {
		d, err := scanDID(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

// MaxDIDRange is how many numbers one range adds: as many as a provider
// hands out in one block.
const MaxDIDRange = 1000

// DIDRange lists the numbers from first to last, both E.164 with the same
// number of digits. It refuses a range that runs backwards or holds more
// than MaxDIDRange numbers.
func DIDRange(first, last string) ([]string, error) {
	if !numbering.ValidE164(first) || !numbering.ValidE164(last) {
		return nil, ErrPhoneNumberInvalid
	}
	if len(first) != len(last) {
		return nil, ErrDIDRangeInvalid
	}
	lo, ok1 := new(big.Int).SetString(first[1:], 10)
	hi, ok2 := new(big.Int).SetString(last[1:], 10)
	if !ok1 || !ok2 || hi.Cmp(lo) < 0 {
		return nil, ErrDIDRangeInvalid
	}
	if new(big.Int).Sub(hi, lo).Cmp(big.NewInt(MaxDIDRange-1)) > 0 {
		return nil, ErrDIDRangeInvalid
	}
	width := len(first) - 1
	var out []string
	for v := new(big.Int).Set(lo); v.Cmp(hi) <= 0; v.Add(v, big.NewInt(1)) {
		out = append(out, "+"+fmt.Sprintf("%0*s", width, v.String()))
	}
	return out, nil
}

// checkOverlap refuses numbers a trunk has already or that are given twice,
// all of them in one answer (#2668).
func checkOverlap(ctx context.Context, q store.Querier, numbers []string) error {
	seen, clash := map[string]bool{}, map[string]bool{}
	for _, n := range numbers {
		if seen[n] {
			clash[n] = true
		}
		seen[n] = true
	}
	in, args := store.In(numbers)
	rows, err := q.Query(ctx, `SELECT number FROM dids WHERE number IN `+in, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return err
		}
		clash[n] = true
	}
	if err := rows.Err(); err != nil || len(clash) == 0 {
		return err
	}
	return &Problem{Status: http.StatusConflict, Code: "did_taken", Text: "dids_taken",
		Vars: map[string]string{"numbers": numberList(slices.Sorted(maps.Keys(clash)))}}
}

// numberList names sorted numbers, a run of them by its first and last, and
// at most ten runs.
func numberList(numbers []string) string {
	next := func(a, b string) bool {
		x, errA := strconv.ParseInt(a[1:], 10, 64)
		y, errB := strconv.ParseInt(b[1:], 10, 64)
		return errA == nil && errB == nil && len(a) == len(b) && y == x+1
	}
	var runs []string
	for i := 0; i < len(numbers); {
		j := i
		for j+1 < len(numbers) && next(numbers[j], numbers[j+1]) {
			j++
		}
		if len(runs) == 10 {
			runs = append(runs, "...")
			break
		}
		run := numbers[i]
		if j > i {
			run += " - " + numbers[j]
		}
		runs = append(runs, run)
		i = j + 1
	}
	return strings.Join(runs, ", ")
}

// CreateDIDs adds one DID per number with the other fields of base, all
// or none: numbers taken or given twice are refused together, and else the
// first number that cannot be added refuses the lot.
func (s *Store) CreateDIDs(ctx context.Context, tx *store.Tx, numbers []string, base DID) ([]int64, error) {
	for _, n := range numbers {
		if !numbering.ValidE164(n) {
			return nil, ErrPhoneNumberInvalid
		}
	}
	if len(numbers) > 1 {
		if err := checkOverlap(ctx, tx, numbers); err != nil {
			return nil, err
		}
	}
	ids := make([]int64, 0, len(numbers))
	made := make([]DID, 0, len(numbers))
	for _, n := range numbers {
		d := base
		d.Number = n
		id, err := s.insertDID(ctx, tx, d)
		if err != nil {
			return nil, err
		}
		d.ID = id
		ids = append(ids, id)
		made = append(made, d)
	}
	if len(made) == 0 {
		return ids, nil
	}
	return ids, s.didsCreated(ctx, tx, made)
}
