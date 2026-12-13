package store_test

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

func TestPersonalBoxSurvivesUpgradeAndExtensionDeletion(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:66]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(f0)
		insert := func(query string, args ...any) int64 {
			t.Helper()
			id, err := db.Insert(ctx, query, args...)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		account := insert(`INSERT INTO accounts (username, email, created_at, updated_at) VALUES ('ben', 'ben@example.org', ?, ?)`, now, now)
		ext := insert(`INSERT INTO extensions (number, department_id, account_id, name, created_at, updated_at) VALUES ('201', 1, ?, 'Ben', ?, ?)`, account, now, now)
		box := insert(`INSERT INTO voicemail_boxes (kind, department_id, extension_id, created_at, updated_at) VALUES ('extension', 1, ?, ?, ?)`, ext, now, now)
		insert(`INSERT INTO voicemail_messages (box_id, received_at, duration_ms, size_bytes, file) VALUES (?, ?, 1000, 100, 'before.wav')`, box, now)
		if _, err := db.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		before, err := voicemail.BoxOfExtension(ctx, db, ext)
		if err != nil || before.ID != box || before.TotalMessages != 1 {
			t.Fatalf("after upgrade: %+v, %v", before, err)
		}
		if _, err := db.Exec(ctx, `DELETE FROM extensions WHERE id = ?`, ext); err != nil {
			t.Fatal(err)
		}
		newExt := insert(`INSERT INTO extensions (number, department_id, account_id, name, created_at, updated_at) VALUES ('202', 1, ?, 'Ben', ?, ?)`, account, now, now)
		if _, err := voicemail.EnsureBoxes(ctx, db, voicemail.DeliveryNotify, f0); err != nil {
			t.Fatal(err)
		}
		if got, err := voicemail.BoxOfExtension(ctx, db, newExt); err != nil || got.ID != box || got.TotalMessages != 1 {
			t.Fatalf("reconnected box: %+v, %v", got, err)
		}
	})
}
