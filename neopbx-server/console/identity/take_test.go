package identity

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/oidc"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Only a provider whose userinfo endpoint answered says that a person has no
// picture: some send the claim there and not in the ID token (#1147).
func TestNoPictureNeedsTheUserinfoAnswer(t *testing.T) {
	claims := map[string]any{"preferred_username": "mira"}
	for _, userinfo := range []bool{false, true} {
		p, err := personOf(Provider{ClaimUsername: "preferred_username"}, oidc.Identity{Subject: "1", Claims: claims, Userinfo: userinfo})
		if err != nil || p.NoPicture != userinfo {
			t.Errorf("userinfo answered %v: NoPicture %v, %v", userinfo, p.NoPicture, err)
		}
	}
}

// Two callbacks with one state that both read the sign-in before either
// removed it: only the one whose removal took the row goes on.
func TestTwoCallbacksWithOneStateTakeItOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
		sealer, err := auth.NewSealer("a-test-secret-of-length")
		if err != nil {
			t.Fatal(err)
		}
		s := &Service{db: db, sealer: sealer, now: func() time.Time { return now }, clients: map[int64]cachedClient{}}
		var provider int64
		err = db.InTx(ctx, func(tx *store.Tx) error {
			return tx.QueryRow(ctx, `INSERT INTO oidc_providers (name, issuer_url, client_id, created_at, updated_at)
				VALUES ('Fernhill Login', 'https://login.fernhill.test', 'neopbx', ?, ?) RETURNING id`,
				store.TimeValue(now), store.TimeValue(now)).Scan(&provider)
		})
		if err != nil {
			t.Fatal(err)
		}
		const state = "the-state-of-one-sign-in"
		if _, err := db.Exec(ctx, `INSERT INTO oidc_sign_ins (state_hash, provider_id, nonce, purpose, redirect_uri, created_at, expires_at)
			VALUES (?, ?, 'n', ?, 'https://pbx.fernhill.test/api/auth/oidc/callback', ?, ?)`,
			auth.HashToken(state), provider, PurposeSignIn, store.TimeValue(now), store.TimeValue(now.Add(SignInLifetime))); err != nil {
			t.Fatal(err)
		}
		// Each callback waits after its read until both have read
		var read sync.WaitGroup
		read.Add(2)
		s.taking = func() {
			read.Done()
			read.Wait()
		}
		errs := make([]error, 2)
		var done sync.WaitGroup
		for i := range errs {
			done.Add(1)
			go func() {
				defer done.Done()
				_, errs[i] = s.take(ctx, state)
			}()
		}
		done.Wait()
		won := 0
		for _, err := range errs {
			switch {
			case err == nil:
				won++
			case !errors.Is(err, ErrSignInEnded):
				t.Fatalf("take: %v", err)
			}
		}
		if won != 1 {
			t.Fatalf("%d of two racing callbacks took the sign-in", won)
		}
	})
}
