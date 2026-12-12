package fax

import (
	"context"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// TestALinesLastCallsAreReadAlongTheIndex (#1347): the fax page reads the
// last calls of every number and line with detection; the query must find
// them by the line and in order without walking the call history or
// sorting it.
func TestALinesLastCallsAreReadAlongTheIndex(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		if _, err := db.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		q := strings.Replace(lastCallsQuery, "?", "'7'", 1)
		q = strings.Replace(q, "?", "20", 1)
		var plan []string
		if db.IsPostgres() {
			// A small table makes any plan cheap; without a sequential
			// scan the plan shows whether the index serves the query.
			err := db.InTx(ctx, func(tx *store.Tx) error {
				if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
					return err
				}
				rows, err := tx.Query(ctx, `EXPLAIN `+q)
				if err != nil {
					return err
				}
				defer rows.Close()
				for rows.Next() {
					var line string
					if err := rows.Scan(&line); err != nil {
						return err
					}
					plan = append(plan, line)
				}
				return rows.Err()
			})
			if err != nil {
				t.Fatal(err)
			}
		} else {
			rows, err := db.Query(ctx, `EXPLAIN QUERY PLAN `+q)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			for rows.Next() {
				var id, parent, unused int
				var line string
				if err := rows.Scan(&id, &parent, &unused, &line); err != nil {
					t.Fatal(err)
				}
				plan = append(plan, line)
			}
		}
		text := strings.Join(plan, "\n")
		if !strings.Contains(text, "calls_trunk") || strings.Contains(text, "TEMP B-TREE") || strings.Contains(text, "Sort") {
			t.Fatalf("the plan does not read along calls_trunk:\n%s", text)
		}
		t.Logf("plan:\n%s", text)
	})
}
