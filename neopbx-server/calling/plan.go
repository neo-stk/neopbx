package calling

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The number plan as the console shows it: a department's space of
// internal numbers with what is free in it, and the DIDs that lead to one
// destination.

// Space is a department's space of internal numbers: its number range, or
// DefaultSpaceStart to DefaultSpaceEnd when it has none, with the free
// numbers in runs.
type Space struct {
	DepartmentID int64 `json:"department_id,string"`
	// Start and End bound the space; OwnRange says they are the
	// department's number range and not the default space.
	Start    string `json:"start"`
	End      string `json:"end"`
	OwnRange bool   `json:"own_range"`
	// Taken counts the numbers of the space that something owns, in any
	// department; Free the numbers left.
	Taken int `json:"taken"`
	Free  int `json:"free"`
	// Reserved counts the numbers of the space nobody can take: the
	// country's emergency numbers.
	Reserved int `json:"reserved"`
	// Ranges are the free runs asked for, RangesTotal how many there are.
	Ranges      []FreeRange `json:"ranges"`
	RangesTotal int         `json:"ranges_total"`
}

// FreeRange is a run of free numbers, both ends included.
type FreeRange struct {
	Start string `json:"start"`
	End   string `json:"end"`
	Count int    `json:"count"`
}

// FreeSpace answers the department's space with its free runs, limit of
// them from offset on, and how many there are. A number in the space taken
// by another department counts as taken: the space is one for the whole
// server. It counts from the taken numbers and the few numbers that can
// read as an emergency number or a help line, so a space of any size
// answers at once (#373).
func FreeSpace(ctx context.Context, q store.Querier, departmentID int64, limit, offset int) (Space, error) {
	d, found, err := access.GetDepartment(ctx, q, departmentID)
	if err != nil {
		return Space{}, err
	}
	if !found {
		return Space{}, ErrDepartmentInvalid
	}
	sp := Space{DepartmentID: departmentID, Start: d.NumberRangeStart, End: d.NumberRangeEnd, Ranges: []FreeRange{}}
	sp.OwnRange = sp.Start != "" && sp.End != ""
	if !sp.OwnRange {
		sp.Start, sp.End = DefaultSpaceStart, DefaultSpaceEnd
	}
	width := len(sp.Start)
	lo, err1 := strconv.ParseInt(sp.Start, 10, 64)
	hi, err2 := strconv.ParseInt(sp.End, 10, 64)
	if err1 != nil || err2 != nil || width != len(sp.End) || width > 18 || hi < lo {
		return Space{}, ErrNumberInvalid
	}
	format := func(n int64) string { return fmt.Sprintf("%0*d", width, n) }
	// blocked are the numbers of the space that are not free, each once.
	blocked := map[int64]bool{}
	rows, err := q.Query(ctx, `SELECT number FROM numbers WHERE length(number) = ? AND number >= ? AND number <= ?`, width, sp.Start, sp.End)
	if err != nil {
		return Space{}, fmt.Errorf("numbers of the space: %w", err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return Space{}, err
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && len(s) == width && n >= lo && n <= hi && !blocked[n] {
			blocked[n] = true
			sp.Taken++
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Space{}, err
	}
	plan, err := Plan(ctx, q)
	if err != nil {
		return Space{}, err
	}
	nr, err := newNumberReader(ctx, q, plan, nil)
	if err != nil {
		return Space{}, err
	}
	// Numbers that start with 0 are one block at the start of the space.
	zeroEnd := lo - 1
	if strings.HasPrefix(sp.Start, "0") {
		// pow10(0)-1 is 0: of one digit, only 0 itself.
		zeroEnd = min(hi, pow10(width-1)-1)
	}
	reserve := func(s string) {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || len(s) != width || n < lo || n > hi || n <= zeroEnd || blocked[n] {
			return
		}
		blocked[n] = true
		sp.Reserved++
	}
	for _, s := range numbering.EmergencyCandidates(nr.plans, engine.AllOutsideLines(nr.rules), width) {
		if _, ok := nr.emergency(s); ok {
			reserve(s)
		}
	}
	for form := range plan.HelpLineForms() {
		if _, ok := plan.HelpLine(form); ok {
			reserve(form)
		}
	}
	zeroTaken := int64(0)
	for n := range blocked {
		if n <= zeroEnd {
			zeroTaken++
		}
	}
	if zeroEnd >= lo {
		// Taken numbers in the block stay taken.
		sp.Reserved += int(zeroEnd - lo + 1 - zeroTaken)
	}
	sp.Free = int(hi-lo+1) - sp.Taken - sp.Reserved
	points := make([]int64, 0, len(blocked))
	for n := range blocked {
		if n > zeroEnd {
			points = append(points, n)
		}
	}
	slices.Sort(points)
	// The free runs lie between the blocked numbers.
	next := max(lo, zeroEnd+1)
	add := func(from, to int64) {
		if from > to {
			return
		}
		if sp.RangesTotal >= offset && len(sp.Ranges) < limit {
			sp.Ranges = append(sp.Ranges, FreeRange{Start: format(from), End: format(to), Count: int(to - from + 1)})
		}
		sp.RangesTotal++
	}
	for _, n := range points {
		add(next, n-1)
		next = n + 1
	}
	add(next, hi)
	return sp, nil
}

func pow10(n int) int64 {
	p := int64(1)
	for range n {
		p *= 10
	}
	return p
}

// ListDIDsTo lists the DIDs in scope whose destination is dest, by
// number.
func ListDIDsTo(ctx context.Context, q store.Querier, scope access.Scope, dest Destination, limit, offset int) ([]DID, int, error) {
	cond, args := scope.SQL("d.department_id")
	cond += ` AND d.destination_kind = ? AND d.destination_id = ?`
	args = append(args, dest.Kind, dest.ID)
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

// AuditNumber puts number into an audit entry's details under "number",
// or, for a help line (IsHelpLine), only "help_line": true: an audit
// entry keeps a help line's number no more than the call journal does
// (decision P86).
func AuditNumber(ctx context.Context, q store.Querier, details map[string]any, number string) map[string]any {
	if details == nil {
		details = map[string]any{}
	}
	if IsHelpLine(ctx, q, number) {
		details["help_line"] = true
		return details
	}
	details["number"] = number
	return details
}

// HelpLineCall reports whether a call went to a help line: the call log
// says so, or one of the numbers is one (decision P86). What tells people
// outside the call log about a call asks this first.
func HelpLineCall(ctx context.Context, q store.Querier, callID string, numbers ...string) (bool, error) {
	for _, n := range numbers {
		if help, err := CheckHelpLine(ctx, q, n); err != nil || help {
			return help, err
		}
	}
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM calls WHERE id = ? AND help_line = 1`, callID).Scan(&n)
	return n > 0, err
}

// IsHelpLine reports whether number, in any form, is a help line of the
// server's country or of a site's own (#2477). What keeps a number
// without knowing where the phone is (an audit entry, a forwarding
// target, a fax) asks it, so a help line of any country in use counts.
func IsHelpLine(ctx context.Context, q store.Querier, number string) bool {
	help, _ := CheckHelpLine(ctx, q, number)
	return help
}

// CheckHelpLine is IsHelpLine for what must not go on when the countries
// cannot be read: that is an error, unless a plan that was read has number.
func CheckHelpLine(ctx context.Context, q store.Querier, number string) (bool, error) {
	return anyPlan(ctx, q, func(p *numbering.Plan) bool { _, help := p.HelpLine(number); return help })
}

// CheckEmergencyNumber reports whether number, in any form, is an emergency
// number of the server's country or of a site's own, with an error as
// CheckHelpLine.
func CheckEmergencyNumber(ctx context.Context, q store.Querier, number string) (bool, error) {
	return anyPlan(ctx, q, func(p *numbering.Plan) bool { _, emergency := p.Emergency(number); return emergency })
}

// anyPlan asks the number plans of the countries in use: those it could
// read, and the error when none of them says yes.
func anyPlan(ctx context.Context, q store.Querier, is func(*numbering.Plan) bool) (bool, error) {
	countries, siteErr := SiteCountries(ctx, q)
	plan, err := Plan(ctx, q)
	if err == nil && plan != nil {
		countries = append([]string{plan.Country}, countries...)
	}
	for _, c := range countries {
		if p, err := numbering.Get(c); err == nil && is(p) {
			return true, nil
		}
	}
	return false, errors.Join(siteErr, err)
}
