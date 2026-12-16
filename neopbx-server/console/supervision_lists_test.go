package console

import (
	"context"
	"fmt"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A big system has more than one page of queues, ring groups and park
// slots: the live board and the queue monitor list every one of them
// instead of stopping at the first 500 (#874).
func TestTheLiveBoardListsEveryQueueRingGroupAndParkSlot(t *testing.T) {
	const n = 501
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := parseInt64(t, defaultDepartment(t, owner))
		at := store.TimeValue(s.clock.Now())
		err := db.InTx(context.Background(), func(tx *store.Tx) error {
			for i := 1; i <= n; i++ {
				if _, err := tx.Exec(context.Background(), `INSERT INTO queues (number, department_id, name, strategy, created_at, updated_at)
					VALUES (?, ?, ?, 'ring_all', ?, ?)`, fmt.Sprintf("%d", 70000+i), dept, fmt.Sprintf("Queue %d", i), at, at); err != nil {
					return err
				}
				if _, err := tx.Exec(context.Background(), `INSERT INTO ring_groups (number, department_id, name, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?)`, fmt.Sprintf("%d", 71000+i), dept, fmt.Sprintf("Group %d", i), at, at); err != nil {
					return err
				}
				if _, err := tx.Exec(context.Background(), `INSERT INTO park_slots (number, department_id, name, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?)`, fmt.Sprintf("%d", 72000+i), dept, fmt.Sprintf("Slot %d", i), at, at); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		board := owner.do("GET", "/api/supervisor/live", nil).want(t, 200, "board").data()
		for _, list := range []string{"queues", "ring_groups", "park_slots"} {
			if got := len(board[list].([]any)); got < n {
				t.Errorf("the board lists %d %s, want all %d", got, list, n)
			}
		}
		if got := len(owner.do("GET", "/api/supervisor/queues", nil).want(t, 200, "queue monitor").data()["items"].([]any)); got < n {
			t.Errorf("the queue monitor lists %d queues, want all %d", got, n)
		}
	})
}
