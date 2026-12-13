package voicemail

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestPhoneMenuRejectsAnOutdatedBox(t *testing.T) {
	harness := newHarness(t)
	ext, phone := harness.extension("201", "Sales", "sales", fake.Behaviour{})
	box := harness.box(ext)
	harness.putMessage(box, "+493023125017", start, false)
	harness.svc.refreshing.Lock()
	defer harness.svc.refreshing.Unlock()
	if _, err := harness.db.Exec(harness.ctx, `UPDATE voicemail_boxes SET extension_id = NULL WHERE id = ?`, box.ID); err != nil {
		t.Fatal(err)
	}
	phone.Dial("*97")
	harness.sync()
	if harness.played("voicemail/main_menu") || harness.played("voicemail/new_messages-one") || !harness.played("general/goodbye") {
		t.Fatalf("phone opened an outdated box: %v", harness.ast.Actions())
	}
}

func TestDetachedBoxKeepsItsMailAndMessages(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		if _, err := db.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(start)
		account, err := db.Insert(ctx, `INSERT INTO accounts (username, email, created_at, updated_at) VALUES ('ben', 'ben@example.org', ?, ?)`, now, now)
		if err != nil {
			t.Fatal(err)
		}
		ext, err := db.Insert(ctx, `INSERT INTO extensions (number, department_id, account_id, name, created_at, updated_at) VALUES ('201', 1, ?, 'Ben', ?, ?)`, account, now, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := EnsureBoxes(ctx, db, DeliveryNotify, start); err != nil {
			t.Fatal(err)
		}
		before, err := BoxOfExtension(ctx, db, ext)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `DELETE FROM extensions WHERE id = ?`, ext); err != nil {
			t.Fatal(err)
		}
		if ids, err := orphanBoxes(ctx, db); err != nil || len(ids) != 0 {
			t.Errorf("housekeeping would delete boxes %v: %v", ids, err)
		}
		if list, err := recipients(ctx, db, before); err != nil || len(list) != 1 || list[0].accountID != account {
			t.Errorf("mail recipients after deletion: %v, %v", list, err)
		}
		shared, err := db.Insert(ctx, `INSERT INTO voicemail_boxes (kind, department_id, operator_kind, operator_id, created_at, updated_at)
			VALUES ('shared', 1, 'voicemail', ?, ?, ?)`, idText(before.ID), now, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return lifecycle.Delete(ctx, tx, account) }); err != nil {
			t.Fatal(err)
		}
		if _, err := GetBox(ctx, db, before.ID); err != ErrBoxNotFound {
			t.Fatalf("deleted account's box: %v", err)
		}
		if got, err := GetBox(ctx, db, shared); err != nil || got.Operator.ID != "" {
			t.Fatalf("shared box points at deleted account's box: %+v, %v", got.Operator, err)
		}
	})
}
