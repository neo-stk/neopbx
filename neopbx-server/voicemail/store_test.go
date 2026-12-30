package voicemail

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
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

// TestWrongPINsAtTheSameTimeAllCount: PINs entered in more calls at once
// than there are tries: exactly the limit is compared, the others find none
// left, and the box is locked once.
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
		const max, callers = 8, 24
		locks := make(chan bool, callers)
		var compared atomic.Int32
		var wg sync.WaitGroup
		for i := 0; i < callers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				free, err := takeTry(ctx, db, b.ID, max, start)
				if err != nil {
					t.Error(err)
				}
				if free {
					compared.Add(1)
				}
				locked, err := lockSpent(ctx, db, b.ID, max, 15*time.Minute, start)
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
		if compared.Load() != max || n != 1 || st.locked.IsZero() {
			t.Fatalf("of %d PINs at once %d were compared, want %d; the box was locked %d times (until %v), want once", callers, compared.Load(), max, n, st.locked)
		}
	})
}

// TestANewExtensionsBoxDoesNotWaitForOtherBoxes (#895): Add a person makes
// the box of its new extension while the voicemail part, in a transaction
// of its own, makes the box of an extension another admin added a moment
// before. On PostgreSQL both run side by side: the person's box is made
// without waiting for the other transaction, and each extension ends with
// one box. SQLite has one writer, so the two never overlap there.
func TestANewExtensionsBoxDoesNotWaitForOtherBoxes(t *testing.T) {
	db := storetest.PostgresMigrated(t)
	ctx := context.Background()
	now := store.TimeValue(start)
	other, err := db.Insert(ctx, `INSERT INTO extensions (number, department_id, name, created_at, updated_at) VALUES ('300', 1, 'Desk', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	held, release := make(chan struct{}), make(chan struct{})
	service := make(chan error, 1)
	go func() {
		service <- db.InTx(ctx, func(tx *store.Tx) error {
			if _, err := EnsureBoxes(ctx, tx, "notify", start); err != nil {
				return err
			}
			close(held)
			<-release
			return nil
		})
	}()
	select {
	case <-held:
	case err := <-service:
		t.Fatalf("the voicemail part's transaction: %v", err)
	}

	var ext, box int64
	person := make(chan error, 1)
	go func() {
		person <- db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			ext, err = tx.Insert(ctx, `INSERT INTO extensions (number, department_id, name, created_at, updated_at) VALUES ('301', 1, 'Lena', ?, ?)`, now, now)
			if err != nil {
				return err
			}
			box, err = EnsureBox(ctx, tx, ext, "notify", start)
			return err
		})
	}()
	select {
	case err := <-person:
		close(release)
		if err != nil {
			t.Fatalf("the new person's box: %v", err)
		}
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatalf("the new person's box waited for the other transaction: %v", <-person)
	}
	if err := <-service; err != nil {
		t.Fatal(err)
	}
	if box == 0 {
		t.Fatal("no box id")
	}
	for _, id := range []int64{other, ext} {
		var n int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM voicemail_boxes WHERE extension_id = ?`, id).Scan(&n); err != nil || n != 1 {
			t.Fatalf("extension %d has %d boxes: %v", id, n, err)
		}
	}
}

// TestMailboxesAreDestinationsToPick: the box of an extension, which has
// no number of its own, and a shared box without one are in the list the
// pickers read, once each, and a box nobody can reach is not (#427).
func TestMailboxesAreDestinationsToPick(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := store.TimeValue(start)
		insert := func(q string, args ...any) int64 {
			t.Helper()
			id, err := db.Insert(ctx, q, args...)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		ext := insert(`INSERT INTO extensions (number, department_id, name, created_at, updated_at) VALUES ('200', 1, 'Clara', ?, ?)`, now, now)
		const box = `INSERT INTO voicemail_boxes (kind, department_id, name, extension_id, delivery, created_at, updated_at) VALUES (?, 1, ?, ?, 'notify', ?, ?)`
		own := insert(box, "extension", "", ext, now, now)
		insert(box, "extension", "", nil, now, now)
		quiet := insert(box, "shared", "Sales box", nil, now, now)
		numbered := insert(box, "shared", "Support box", nil, now, now)
		if _, err := db.Exec(ctx, `INSERT INTO numbers (number, kind, owner_id, department_id, created_at) VALUES ('790', 'voicemail', ?, 1, ?)`, numbered, now); err != nil {
			t.Fatal(err)
		}
		got, total, err := calling.ListDestinations(ctx, db, access.Scope{All: true}, calling.DestinationQuery{Kinds: []string{KindVoicemail}}, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := []calling.DestinationOption{
			{Kind: KindVoicemail, ID: idText(quiet), Name: "Sales box", DepartmentID: 1},
			{Kind: KindVoicemail, ID: idText(own), Number: "200", Name: "Clara", DepartmentID: 1},
			{Kind: KindVoicemail, ID: idText(numbered), Number: "790", Name: "Support box", DepartmentID: 1},
		}
		if total != len(want) || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("mailboxes to pick %+v (%d), want %+v", got, total, want)
		}
	})
}
