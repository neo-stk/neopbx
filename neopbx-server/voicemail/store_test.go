package voicemail

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// TestBoxesAreMadeInTheOrderOfTheExtensions: the boxes EnsureBoxes makes
// get their ids in the order of the extensions' ids, on both databases,
// also after the extensions were changed (PostgreSQL then reads the
// changed rows last). The sample data and the contract goldens rely on it.
func TestBoxesAreMadeInTheOrderOfTheExtensions(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := store.TimeValue(start)
		var ids []int64
		for i := 0; i < 6; i++ {
			id, err := db.Insert(ctx, `INSERT INTO extensions (number, department_id, name, created_at, updated_at) VALUES (?, 1, ?, ?, ?)`,
				fmt.Sprintf("2%02d", i), fmt.Sprintf("Person %d", i), now, now)
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		// Change the first extensions, so their rows move to the end of the
		// table in PostgreSQL.
		for _, id := range ids[:3] {
			if _, err := db.Exec(ctx, `UPDATE extensions SET name = name || ' changed' WHERE id = ?`, id); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := EnsureBoxes(ctx, db, "notify", start); err != nil {
			t.Fatal(err)
		}
		rows, err := db.Query(ctx, `SELECT extension_id FROM voicemail_boxes ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var got []int64
		for rows.Next() {
			var ext int64
			if err := rows.Scan(&ext); err != nil {
				t.Fatal(err)
			}
			got = append(got, ext)
		}
		if fmt.Sprint(got) != fmt.Sprint(ids) {
			t.Fatalf("boxes in the order of extensions %v, want %v", got, ids)
		}
	})
}

// TestWrongPINsAtTheSameTimeAllCount: wrong PINs entered in several calls
// at once each count, so parallel calls get no more tries than the limit.
func TestWrongPINsAtTheSameTimeAllCount(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := store.TimeValue(start)
		ext, err := db.Insert(ctx, `INSERT INTO extensions (number, department_id, name, created_at, updated_at) VALUES ('200', 1, 'Clara', ?, ?)`, now, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := EnsureBoxes(ctx, db, "notify", start); err != nil {
			t.Fatal(err)
		}
		b, err := BoxOfExtension(ctx, db, ext)
		if err != nil {
			t.Fatal(err)
		}
		const max = 8
		locks := make(chan bool, max)
		var wg sync.WaitGroup
		for i := 0; i < max; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				locked, err := pinFailed(ctx, db, b.ID, max, 15*time.Minute, start)
				if err != nil {
					t.Error(err)
				}
				locks <- locked
			}()
		}
		wg.Wait()
		close(locks)
		n := 0
		for l := range locks {
			if l {
				n++
			}
		}
		st, err := readPIN(ctx, db, b.ID)
		if err != nil {
			t.Fatal(err)
		}
		if n != 1 || st.locked.IsZero() {
			t.Fatalf("%d wrong PINs at once locked the box %d times (locked until %v), want once", max, n, st.locked)
		}
	})
}
