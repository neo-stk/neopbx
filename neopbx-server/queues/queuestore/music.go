package queuestore

import (
	"context"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/music"
)

// A queue's music class counts as a use of the class, so music on hold
// does not delete a class a queue plays.
func init() {
	music.RegisterUse(func(ctx context.Context, q store.Querier, class string) ([]string, error) {
		rows, err := q.Query(ctx, `SELECT name FROM queues WHERE music_class = ? ORDER BY lower(name), id`, class)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return nil, err
			}
			out = append(out, "queue:"+name)
		}
		return out, rows.Err()
	})
}
