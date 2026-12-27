package store

import (
	"context"
	"strings"
)

// NameTaken reports whether a row of table other than except has the name in
// any letter case. SQLite's lower() folds ASCII only, so the other letters
// (Ä and ä) are compared here. A row that keeps the name it has is never
// refused: an older version let two such names in. where narrows the rows
// ("department_id = ?"), "" for all of the table.
func NameTaken(ctx context.Context, q Querier, table, name string, except int64, where string, args ...any) (bool, error) {
	if where == "" {
		where = "1=1"
	}
	rows, err := q.Query(ctx, `SELECT id, name, CASE WHEN lower(name) = lower(?) THEN 1 ELSE 0 END FROM `+table+` WHERE `+where,
		append([]any{name}, args...)...)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	taken, kept := false, false
	for rows.Next() {
		var id int64
		var other string
		var same int
		if err := rows.Scan(&id, &other, &same); err != nil {
			return false, err
		}
		if id == except {
			kept = other == name
		} else if same == 1 || strings.ToLower(other) == strings.ToLower(name) {
			taken = true
		}
	}
	return taken && !kept, rows.Err()
}
