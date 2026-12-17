package backup

import (
	"context"
	"testing"
	"time"
)

// What a restore of a backup takes out of the database is counted from the
// backup's moment: the rollback's question names it (review 90 of #2290).
func TestChangesSinceCountsWhatCameAfterTheMoment(t *testing.T) {
	t.Parallel()
	eachDialect(t, func(t *testing.T, dialect string) {
		ctx := context.Background()
		in := newInstall(t, dialect)
		for i, at := range []string{"2026-12-05T08:00:00.000Z", "2026-12-05T10:00:00.000Z", "2026-12-05T11:00:00.000Z"} {
			if _, err := in.env.Store.Exec(ctx, `INSERT INTO calls (id, department_id, direction, started_at) VALUES (?, 1, 'inbound', ?)`,
				[]string{"c1", "c2", "c3"}[i], at); err != nil {
				t.Fatal(err)
			}
			if _, err := in.env.Store.Exec(ctx, `INSERT INTO recordings (id, call_id, reason, started_at, created_at, state)
				VALUES (?, 'call', 'rule', ?, ?, 'ready')`, []string{"r1", "r2", "r3"}[i], at, at); err != nil {
				t.Fatal(err)
			}
		}
		got, err := ChangesSince(ctx, in.env.Store, time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]int{"calls": 2, "voicemails": 0, "faxes": 0, "recordings": 2, "chat_messages": 0}
		if len(got) != len(want) {
			t.Fatalf("changes: %+v", got)
		}
		for _, c := range got {
			if want[c.Key] != c.Count {
				t.Errorf("%s: %d, want %d", c.Key, c.Count, want[c.Key])
			}
		}
	})
}
