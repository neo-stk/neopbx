package calling

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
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
	Reserved int         `json:"reserved"`
	Ranges   []FreeRange `json:"ranges"`
}

// FreeRange is a run of free numbers, both ends included.
type FreeRange struct {
	Start string `json:"start"`
	End   string `json:"end"`
	Count int    `json:"count"`
}

// maxSpace is the largest space FreeSpace walks through number by
// number: a range of eight digits holds a hundred million numbers.
const maxSpace = 1_000_000

// FreeSpace answers the department's space with its free runs. A number
// in the space taken by another department counts as taken: the space is
// one for the whole server.
func FreeSpace(ctx context.Context, q store.Querier, departmentID int64) (Space, error) {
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
	lo, err1 := strconv.Atoi(sp.Start)
	hi, err2 := strconv.Atoi(sp.End)
	if err1 != nil || err2 != nil || len(sp.Start) != len(sp.End) || hi < lo || hi-lo >= maxSpace {
		return Space{}, ErrNumberInvalid
	}
	rows, err := q.Query(ctx, `SELECT number FROM numbers WHERE length(number) = ? AND number >= ? AND number <= ?`, len(sp.Start), sp.Start, sp.End)
	if err != nil {
		return Space{}, fmt.Errorf("numbers of the space: %w", err)
	}
	taken := map[string]bool{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return Space{}, err
		}
		taken[s] = true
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
	var run *FreeRange
	for i := lo; i <= hi; i++ {
		s := fmt.Sprintf("%0*d", len(sp.Start), i)
		_, emergency := nr.emergency(s)
		_, help := plan.HelpLine(s)
		switch {
		case taken[s]:
			sp.Taken++
		case emergency || help || strings.HasPrefix(s, "0"):
			sp.Reserved++
		default:
			sp.Free++
			// run is set only while the number before was free too.
			if run != nil {
				run.End = s
				run.Count++
				continue
			}
			sp.Ranges = append(sp.Ranges, FreeRange{Start: s, End: s, Count: 1})
			run = &sp.Ranges[len(sp.Ranges)-1]
			continue
		}
		run = nil
	}
	return sp, nil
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

// IsHelpLine reports whether number, in any form, is a help line of the
// server's country or of a site's own (#2477). What keeps a number
// without knowing where the phone is (an audit entry, a forwarding
// target, a fax) asks it, so a help line of any country in use counts.
func IsHelpLine(ctx context.Context, q store.Querier, number string) bool {
	countries, _ := SiteCountries(ctx, q)
	if plan, err := Plan(ctx, q); err == nil && plan != nil {
		countries = append([]string{plan.Country}, countries...)
	}
	for _, c := range countries {
		if p, err := numbering.Get(c); err == nil {
			if _, help := p.HelpLine(number); help {
				return true
			}
		}
	}
	return false
}
