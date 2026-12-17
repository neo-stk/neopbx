package widget

import (
	"context"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// TestWaitingChatsAreCountedAlongTheOpenWebIndex (#1070): the public config,
// the challenge and every new chat count a widget's waiting chats. The
// count must start from the open web conversations through their index,
// not read every conversation the server keeps.
func TestWaitingChatsAreCountedAlongTheOpenWebIndex(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		one := strings.Replace(strings.Replace(waitingQuery, "?", "7", 1), "?", "0", 1)
		for name, q := range map[string]string{"one widget": one, "every widget": waitingByWidgetQuery} {
			text := strings.Join(queryPlan(ctx, t, db, q), "\n")
			if !strings.Contains(text, "chat_conversations_open_web") {
				t.Errorf("%s: the plan does not read along chat_conversations_open_web:\n%s", name, text)
			}
		}
	})
}

func queryPlan(ctx context.Context, t *testing.T, db *store.DB, q string) []string {
	t.Helper()
	var out []string
	if db.IsPostgres() {
		// A small table makes any plan cheap; without a sequential scan the
		// plan shows whether the index serves the query.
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
				out = append(out, line)
			}
			return rows.Err()
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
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
		out = append(out, line)
	}
	return out
}
