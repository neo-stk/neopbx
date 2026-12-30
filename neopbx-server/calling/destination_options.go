package calling

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// DestinationOption is a destination people can pick: its reference, the
// internal number it answers on, its name and its department.
type DestinationOption struct {
	Kind         string `json:"kind"`
	ID           string `json:"id"`
	Number       string `json:"number"`
	Name         string `json:"name"`
	DepartmentID int64  `json:"department_id,string"`
}

// DestinationQuery narrows ListDestinations. Empty fields do not narrow.
type DestinationQuery struct {
	// Kinds keeps these destination kinds.
	Kinds []string
	// Search matches the number or the name, case-insensitively.
	Search string
	// DepartmentID keeps one department's destinations.
	DepartmentID int64
	// Refs keeps these references only, so a page can name the
	// destinations its records point at.
	Refs []Destination
	// Also adds destinations the scope alone does not reach.
	Also []Reach
}

// Reach is what a person sees of one kind besides the scope: the departments of
// a scope of its own, and single destinations.
type Reach struct {
	Kind  string
	Scope access.Scope
	IDs   []int64
}

// ListDestinations lists the destinations a scope sees, by number. It
// reads the number space: every registered kind reserves its internal
// numbers there (docs/calling.md), so a kind a later feature adds shows
// up here without code of its own. A kind whose records can go without a
// number adds those with RegisterUnnumberedDestinations. The name is the owner's, from the
// table a kind registers with RegisterNumberNames.
func ListDestinations(ctx context.Context, q store.Querier, scope access.Scope, f DestinationQuery, limit, offset int) ([]DestinationOption, int, error) {
	cond, args := scope.SQL("n.department_id")
	for _, r := range f.Also {
		if r.Scope.None() && len(r.IDs) == 0 {
			continue
		}
		reached, more := r.Scope.SQL("n.department_id")
		cond += ` OR (n.kind = ? AND (` + reached
		args = append(append(args, r.Kind), more...)
		if len(r.IDs) > 0 {
			single, ids := access.Scope{IDs: r.IDs}.SQL("n.owner_id")
			cond += ` OR ` + single
			args = append(args, ids...)
		}
		cond += `))`
	}
	cond = `(` + cond + `)`
	kinds := DestinationKinds()
	if len(f.Kinds) > 0 {
		kinds = slices.DeleteFunc(slices.Clone(kinds), func(k string) bool { return !slices.Contains(f.Kinds, k) })
		if len(kinds) == 0 {
			return []DestinationOption{}, 0, nil
		}
	}
	cond += ` AND n.kind IN (` + strings.TrimSuffix(strings.Repeat("?,", len(kinds)), ",") + `)`
	for _, k := range kinds {
		args = append(args, k)
	}
	if f.DepartmentID != 0 {
		cond += ` AND n.department_id = ?`
		args = append(args, f.DepartmentID)
	}
	if f.Search != "" {
		like := "%" + store.EscapeLike(strings.ToLower(f.Search)) + "%"
		cond += ` AND (n.number LIKE ? ESCAPE '\' OR ` + store.LowerFor(numberNameSQL(), f.Search) + ` LIKE ? ESCAPE '\')`
		args = append(args, like, like)
	}
	if f.Refs != nil {
		if len(f.Refs) == 0 {
			return []DestinationOption{}, 0, nil
		}
		var parts []string
		for _, ref := range f.Refs {
			id, ok := parseID(ref.ID)
			if !ok {
				continue
			}
			parts = append(parts, `(n.kind = ? AND n.owner_id = ?)`)
			args = append(args, ref.Kind, id)
		}
		if len(parts) == 0 {
			return []DestinationOption{}, 0, nil
		}
		cond += ` AND (` + strings.Join(parts, " OR ") + `)`
	}
	from := ` FROM (` + destinationsSQL() + `) n ` + destinationJoins + ` WHERE ` + cond
	total, err := count(ctx, q, `SELECT COUNT(*)`+from, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("count destinations: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT n.kind, n.owner_id, n.number, `+numberNameSQL()+`, n.department_id`+from+
		` ORDER BY length(n.number), n.number, n.kind, n.owner_id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list destinations: %w", err)
	}
	defer rows.Close()
	out := []DestinationOption{}
	for rows.Next() {
		var o DestinationOption
		var owner int64
		if err := rows.Scan(&o.Kind, &owner, &o.Number, &o.Name, &o.DepartmentID); err != nil {
			return nil, 0, err
		}
		o.ID = idText(owner)
		out = append(out, o)
	}
	return out, total, rows.Err()
}

// destinationJoins gives an extension's number its row; numberNameSQL
// names the owner of every kind, with the tables later features register
// (RegisterNumberNames).
const destinationJoins = `LEFT JOIN extensions e ON n.kind = 'extension' AND e.id = n.owner_id`
