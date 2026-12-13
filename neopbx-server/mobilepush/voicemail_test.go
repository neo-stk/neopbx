package mobilepush

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestPersonalVoicemailAlertUsesTheAccountWithoutAnExtension(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		now := store.TimeValue(time.Now())
		account, err := db.Insert(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('ben', ?, ?)`, now, now)
		if err != nil {
			t.Fatal(err)
		}
		box, err := db.Insert(ctx, `INSERT INTO voicemail_boxes (kind, department_id, account_id, created_at, updated_at) VALUES ('extension', 1, ?, ?, ?)`, account, now, now)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := voicemailAccounts(ctx, db, box); err != nil || !slices.Equal(got, []int64{account}) {
			t.Fatalf("alert recipients %v, want account %d: %v", got, account, err)
		}
	})
}
