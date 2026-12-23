package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Every writer of server_config refuses a sign-in setting's key without a
// proof, whoever calls it and through whatever wrapper (decision P151d):
// the check is in the writer, not in the route. Other keys write as before.
func TestASignInSettingsKeyIsWrittenOnlyWithAProof(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := time.Now()
		for _, key := range []string{"mail.smtp", "mailtemplates.de", "server.public_url"} {
			writes := map[string]func() error{
				"PutConfig":    func() error { return store.PutConfig(ctx, db, key, "{}", now) },
				"AddConfig":    func() error { return store.AddConfig(ctx, db, key, "{}", now) },
				"SwapConfig":   func() error { _, err := store.SwapConfig(ctx, db, key, "", "{}", now); return err },
				"DropConfig":   func() error { return store.DropConfig(ctx, db, key) },
				"DropConfigIf": func() error { _, err := store.DropConfigIf(ctx, db, key, "{}"); return err },
				"LockConfig":   func() error { return db.InTx(ctx, func(tx *store.Tx) error { return store.LockConfig(ctx, tx, key) }) },
				"SetConfig":    func() error { return db.SetConfig(ctx, key, "{}") },
				"DeleteConfig": func() error { return db.DeleteConfig(ctx, key) },
				"PutConfigProved without a proof": func() error {
					return store.PutConfigProved(ctx, db, signinproof.Proof{}, key, "{}", now)
				},
			}
			for name, write := range writes {
				if err := write(); !errors.Is(err, signinproof.ErrNoProof) {
					t.Errorf("%s of %s without a proof: %v", name, key, err)
				}
			}
			if _, ok, err := db.GetConfig(ctx, key); err != nil || ok {
				t.Fatalf("%s was written without a proof (%v)", key, err)
			}
			if err := store.PutConfigProved(ctx, db, signinproof.ForTest(), key, "{}", now); err != nil {
				t.Errorf("%s with a proof: %v", key, err)
			}
			if err := store.DropConfigProved(ctx, db, signinproof.ForTest(), key); err != nil {
				t.Errorf("%s removed with a proof: %v", key, err)
			}
		}
		if err := store.PutConfig(ctx, db, "voicemail.settings", "{}", now); err != nil {
			t.Errorf("another key: %v", err)
		}
	})
}
