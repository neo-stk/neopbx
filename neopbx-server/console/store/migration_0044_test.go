package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/console/store/storetest"
)

// Migration 0044_app_routes must run cleanly on an existing database at 0043
// that already holds active queue breaks and chat messages (including
// pre-existing duplicate non-empty client_id retries), preserve every stored
// message and break row, and enforce the new unique and foreign-key rules on
// both SQLite and PostgreSQL.
func TestMigration0044UpgradesExistingDataOnBothDialects(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		var idx44 int = -1
		for i, m := range all {
			if m.Version == 44 && m.Name == "app_routes" {
				idx44 = i
				break
			}
		}
		if idx44 < 0 {
			t.Fatalf("0044_app_routes not found in %s migrations", db.Dialect())
		}

		// Bring database to 0043 (right before 0044_app_routes).
		if _, err := db.MigrateWith(ctx, all[:idx44]); err != nil {
			t.Fatalf("migrate to 0043 on %s: %v", db.Dialect(), err)
		}

		now := store.TimeValue(time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC))
		var deptA, deptB, aliceID, bobID, aliceExt, conv1, conv2, dupFirst, dupSecond, blank1, blank2 int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			deptA, err = tx.Insert(ctx,
				`INSERT INTO departments (name, published, created_at, updated_at) VALUES (?, 1, ?, ?)`,
				"Support", now, now)
			if err != nil {
				return err
			}
			deptB, err = tx.Insert(ctx,
				`INSERT INTO departments (name, published, created_at, updated_at) VALUES (?, 1, ?, ?)`,
				"Sales", now, now)
			if err != nil {
				return err
			}
			aliceID, err = tx.Insert(ctx,
				`INSERT INTO accounts (username, password_hash, first_name, last_name, email, status, system_role, created_at, updated_at)
				VALUES (?, 'x', 'Alice', 'Meier', 'alice@fernhill.example', 'active', '', ?, ?)`,
				"alice", now, now)
			if err != nil {
				return err
			}
			bobID, err = tx.Insert(ctx,
				`INSERT INTO accounts (username, password_hash, first_name, last_name, email, status, system_role, created_at, updated_at)
				VALUES (?, 'x', 'Bob', 'Richter', 'bob@fernhill.example', 'active', '', ?, ?)`,
				"bob", now, now)
			if err != nil {
				return err
			}
			aliceExt, err = tx.Insert(ctx,
				`INSERT INTO extensions (number, name, department_id, account_id, enabled, created_at, updated_at)
				VALUES ('201', 'Alice Meier', ?, ?, 1, ?, ?)`,
				deptA, aliceID, now, now)
			if err != nil {
				return err
			}
			// Pre-existing active queue break before 0044 added reason and reason_id columns.
			if _, err := tx.Exec(ctx,
				`INSERT INTO queue_breaks (extension_id, started_at) VALUES (?, ?)`,
				aliceExt, now); err != nil {
				return err
			}

			conv1, err = tx.Insert(ctx,
				`INSERT INTO chat_conversations (kind, created_at, updated_at) VALUES ('direct', ?, ?)`,
				now, now)
			if err != nil {
				return err
			}
			conv2, err = tx.Insert(ctx,
				`INSERT INTO chat_conversations (kind, created_at, updated_at) VALUES ('direct', ?, ?)`,
				now, now)
			if err != nil {
				return err
			}

			// Pre-existing duplicate client_id retry by the same author in the same conversation.
			dupFirst, err = tx.Insert(ctx,
				`INSERT INTO chat_messages (conversation_id, author_kind, author_id, author_name, body, client_id, created_at)
				VALUES (?, 'account', ?, 'Alice', 'first send', 'retry-1', ?)`,
				conv1, aliceID, now)
			if err != nil {
				return err
			}
			dupSecond, err = tx.Insert(ctx,
				`INSERT INTO chat_messages (conversation_id, author_kind, author_id, author_name, body, client_id, created_at)
				VALUES (?, 'account', ?, 'Alice', 'duplicate retry before 0044', 'retry-1', ?)`,
				conv1, aliceID, now)
			if err != nil {
				return err
			}
			// Same client_id by another author and in another conversation must stay intact.
			if _, err := tx.Insert(ctx,
				`INSERT INTO chat_messages (conversation_id, author_kind, author_id, author_name, body, client_id, created_at)
				VALUES (?, 'account', ?, 'Bob', 'bob same client_id', 'retry-1', ?)`,
				conv1, bobID, now); err != nil {
				return err
			}
			if _, err := tx.Insert(ctx,
				`INSERT INTO chat_messages (conversation_id, author_kind, author_id, author_name, body, client_id, created_at)
				VALUES (?, 'account', ?, 'Alice', 'alice other conv', 'retry-1', ?)`,
				conv2, aliceID, now); err != nil {
				return err
			}
			// Multiple empty client_id messages must also coexist.
			blank1, err = tx.Insert(ctx,
				`INSERT INTO chat_messages (conversation_id, author_kind, author_id, author_name, body, client_id, created_at)
				VALUES (?, 'account', ?, 'Alice', 'no client id 1', '', ?)`,
				conv1, aliceID, now)
			if err != nil {
				return err
			}
			blank2, err = tx.Insert(ctx,
				`INSERT INTO chat_messages (conversation_id, author_kind, author_id, author_name, body, client_id, created_at)
				VALUES (?, 'account', ?, 'Alice', 'no client id 2', '', ?)`,
				conv1, aliceID, now)
			return err
		}); err != nil {
			t.Fatalf("seed pre-0044 data on %s: %v", db.Dialect(), err)
		}

		// Now apply 0044_app_routes (and any subsequent migrations).
		res, err := db.MigrateWith(ctx, all[:idx44+1])
		if err != nil {
			t.Fatalf("apply 0044_app_routes on %s with existing data: %v", db.Dialect(), err)
		}
		if len(res.Applied) != 1 || res.Applied[0].Version != 44 {
			t.Fatalf("unexpected applied result: %+v", res)
		}

		// All 6 chat messages must still exist; dupFirst kept 'retry-1', dupSecond cleared client_id to ''.
		var msgCount int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM chat_messages`).Scan(&msgCount); err != nil || msgCount != 6 {
			t.Fatalf("chat_messages count after 0044 = %d (%v), want 6", msgCount, err)
		}
		var cid1, cid2 string
		if err := db.QueryRow(ctx, `SELECT client_id FROM chat_messages WHERE id = ?`, dupFirst).Scan(&cid1); err != nil || cid1 != "retry-1" {
			t.Fatalf("earliest message client_id = %q (%v), want retry-1", cid1, err)
		}
		if err := db.QueryRow(ctx, `SELECT client_id FROM chat_messages WHERE id = ?`, dupSecond).Scan(&cid2); err != nil || cid2 != "" {
			t.Fatalf("duplicate retry client_id = %q (%v), want empty", cid2, err)
		}
		if blank1 == 0 || blank2 == 0 {
			t.Fatal("expected blank client_id rows")
		}

		// Unique index chat_messages_client_id now blocks duplicate (conversation_id, author_id, client_id)
		// while allowing empty client_id, other authors, and other conversations.
		err = db.InTx(ctx, func(tx *store.Tx) error {
			_, err := tx.Insert(ctx,
				`INSERT INTO chat_messages (conversation_id, author_kind, author_id, author_name, body, client_id, created_at)
				VALUES (?, 'account', ?, 'Alice', 'must fail', 'retry-1', ?)`,
				conv1, aliceID, now)
			return err
		})
		if err == nil {
			t.Fatalf("%s allowed duplicate (conversation_id, author_id, client_id) after 0044", db.Dialect())
		}

		// Pre-existing queue_breaks row survived with default reason='' and reason_id=NULL,
		// and ON DELETE SET NULL preserves the active break when a configured reason is deleted.
		var breakReason string
		var breakReasonID *int64
		if err := db.QueryRow(ctx, `SELECT reason, reason_id FROM queue_breaks WHERE extension_id = ?`, aliceExt).Scan(&breakReason, &breakReasonID); err != nil {
			t.Fatalf("read migrated queue_breaks row: %v", err)
		}
		if breakReason != "" || breakReasonID != nil {
			t.Fatalf("migrated queue_breaks defaults: reason=%q reason_id=%v", breakReason, breakReasonID)
		}

		var reasonA, reasonB int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			reasonA, err = tx.Insert(ctx,
				`INSERT INTO queue_break_reasons (department_id, name, position, created_at, updated_at) VALUES (?, 'Lunch', 1, ?, ?)`,
				deptA, now, now)
			if err != nil {
				return err
			}
			reasonB, err = tx.Insert(ctx,
				`INSERT INTO queue_break_reasons (department_id, name, position, created_at, updated_at) VALUES (?, 'Training', 1, ?, ?)`,
				deptB, now, now)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE queue_breaks SET reason = 'Lunch', reason_id = ? WHERE extension_id = ?`, reasonA, aliceExt)
			return err
		}); err != nil {
			t.Fatalf("link break reason: %v", err)
		}
		if _, err := db.Exec(ctx, `DELETE FROM queue_break_reasons WHERE id = ?`, reasonA); err != nil {
			t.Fatalf("delete break reason: %v", err)
		}
		if err := db.QueryRow(ctx, `SELECT reason, reason_id FROM queue_breaks WHERE extension_id = ?`, aliceExt).Scan(&breakReason, &breakReasonID); err != nil {
			t.Fatal(err)
		}
		if breakReason != "Lunch" || breakReasonID != nil {
			t.Fatalf("after deleting break reason: reason=%q reason_id=%v", breakReason, breakReasonID)
		}
		// Deleting deptB cascades queue_break_reasons of deptB.
		if _, err := db.Exec(ctx, `DELETE FROM departments WHERE id = ?`, deptB); err != nil {
			t.Fatalf("delete deptB: %v", err)
		}
		var leftB int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM queue_break_reasons WHERE id = ?`, reasonB).Scan(&leftB); err != nil || leftB != 0 {
			t.Fatalf("deptB break reason survived cascade delete: %d (%v)", leftB, err)
		}

		// missed_calls_seen and account_favourites enforce uniqueness and cascade on account delete.
		if _, err := db.Exec(ctx, `INSERT INTO missed_calls_seen (account_id, seen_at, updated_at) VALUES (?, ?, ?)`, bobID, now, now); err != nil {
			t.Fatalf("insert missed_calls_seen: %v", err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO account_favourites (account_id, position, extension_id, label) VALUES (?, 1, ?, 'Alice')`, bobID, aliceExt); err != nil {
			t.Fatalf("insert account_favourites: %v", err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO account_favourites (account_id, position, extension_id, label) VALUES (?, 2, ?, 'Dup ext')`, bobID, aliceExt); err == nil {
			t.Fatalf("%s allowed duplicate (account_id, extension_id) in account_favourites", db.Dialect())
		}
		if _, err := db.Exec(ctx, `DELETE FROM accounts WHERE id = ?`, bobID); err != nil {
			t.Fatalf("delete bob account: %v", err)
		}
		var seenLeft, favLeft int
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM missed_calls_seen WHERE account_id = ?`, bobID).Scan(&seenLeft)
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM account_favourites WHERE account_id = ?`, bobID).Scan(&favLeft)
		if seenLeft != 0 || favLeft != 0 {
			t.Fatalf("cascade delete on accounts left missed_calls_seen=%d account_favourites=%d", seenLeft, favLeft)
		}
	})
}
