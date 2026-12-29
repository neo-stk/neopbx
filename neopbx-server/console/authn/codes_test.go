package authn

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// withApp is a service with an account that has an authenticator app, its
// secret and a clock.
func withApp(t *testing.T, db *store.DB) (s *Service, a Account, secret string, now *time.Time) {
	t.Helper()
	ctx := context.Background()
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	cfg, err := config.Load(func(k string) string {
		if k == "NEOPBX_DATA_DIR" {
			return t.TempDir()
		}
		return ""
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s, err = New(Options{Store: db, Config: cfg, Secret: "a-test-secret-of-length", Now: func() time.Time { return at }}); err != nil {
		t.Fatal(err)
	}
	if secret, err = auth.NewTOTPSecret(); err != nil {
		t.Fatal(err)
	}
	sealed, err := s.sealer.Seal(secret)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	err = db.InTx(ctx, func(tx *store.Tx) error {
		if id, err = CreateAccount(ctx, tx, signinproof.ForTest(), NewAccount{Username: "ben", PasswordHash: "x"}, at); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE accounts SET second_factor = 'totp', totp_secret = ? WHERE id = ?`, sealed, id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if a, _, err = GetAccount(ctx, db, id); err != nil {
		t.Fatal(err)
	}
	return s, a, secret, &at
}

func right(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	code, err := auth.TOTPCode(secret, at)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// Codes that come at the same time all count: no more than the limit are
// checked, and the lock is told of once.
func TestCodesThatComeAtOnceAllCount(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s, a, _, _ := withApp(t, db)
		told := make(chan CodesLocked, 100)
		s.SetOnCodesLocked(func(_ context.Context, l CodesLocked) { told <- l })
		var wg sync.WaitGroup
		got := make(chan error, 3*CodeFailures)
		for range 3 * CodeFailures {
			wg.Go(func() { got <- s.CheckCode(ctx, a, "000000", "192.0.2.1") })
		}
		wg.Wait()
		close(got)
		wrong, locked := 0, 0
		for err := range got {
			var l *LockedError
			switch {
			case errors.Is(err, ErrCode):
				wrong++
			case errors.As(err, &l) && l.Codes:
				locked++
			default:
				t.Errorf("a wrong code: %v", err)
			}
		}
		if wrong != CodeFailures || locked != 2*CodeFailures {
			t.Errorf("%d codes were checked and %d refused, want %d and %d", wrong, locked, CodeFailures, 2*CodeFailures)
		}
		if len(told) != 1 {
			t.Fatalf("the lock was told of %d times", len(told))
		}
		if l := <-told; l.Account.ID != a.ID || l.IP != "192.0.2.1" || !l.Until.Equal(s.now().Add(CodeLockout)) {
			t.Errorf("told of %+v", l)
		}
	})
}

// The lock lasts an hour after the last wrong code, and wrong codes that are
// spread over more than an hour do not add up. Rows a wrong clock dated ahead
// lock nobody out.
func TestTheLockOfTheCodesEnds(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s, a, secret, now := withApp(t, db)
		for i := range 2 * CodeFailures {
			if err := s.CheckCode(ctx, a, "000000", "192.0.2.1"); !errors.Is(err, ErrCode) {
				t.Fatalf("wrong code %d of a slow row: %v", i, err)
			}
			*now = now.Add(4 * time.Minute)
		}
		*now = now.Add(2 * time.Hour)
		for range CodeFailures {
			_ = s.CheckCode(ctx, a, "000000", "192.0.2.1")
			*now = now.Add(time.Minute)
		}
		var locked *LockedError
		if err := s.CheckCode(ctx, a, right(t, secret, *now), "192.0.2.1"); !errors.As(err, &locked) || locked.RetryAfter != CodeLockout-time.Minute {
			t.Fatalf("a right code after too many wrong ones: %v %+v", err, locked)
		}
		*now = now.Add(CodeLockout - time.Minute)
		if err := s.CheckCode(ctx, a, right(t, secret, *now), "192.0.2.1"); err != nil {
			t.Fatalf("a right code an hour later: %v", err)
		}
		for range CodeFailures {
			if _, err := db.Exec(ctx, `INSERT INTO sign_in_attempts (username, ip, success, at) VALUES ('ben', '', ?, ?)`, attemptWrongCode,
				store.TimeValue(now.Add(24*time.Hour))); err != nil {
				t.Fatal(err)
			}
		}
		*now = now.Add(time.Minute)
		if err := s.CheckCode(ctx, a, right(t, secret, *now), "192.0.2.1"); err != nil {
			t.Errorf("with rows from a clock that was ahead: %v", err)
		}
	})
}

// A code that cannot be counted is not checked, and does not count as wrong.
func TestACodeThatCannotBeCountedIsNotChecked(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s, a, secret, now := withApp(t, db)
		rename := func(from, to string) {
			t.Helper()
			if _, err := db.Exec(ctx, `ALTER TABLE `+from+` RENAME TO `+to); err != nil {
				t.Fatal(err)
			}
		}
		rename("sign_in_attempts", "sign_in_attempts_away")
		if err := s.CheckCode(ctx, a, right(t, secret, *now), "192.0.2.1"); err == nil || errors.Is(err, ErrCode) {
			t.Errorf("without the table: %v", err)
		}
		rename("sign_in_attempts_away", "sign_in_attempts")
		// A secret that does not open is no wrong code either
		broken := a
		broken.TOTPSecret = "v1:x"
		for range 2 * CodeFailures {
			if err := s.CheckCode(ctx, broken, "000000", "192.0.2.1"); err == nil || errors.Is(err, ErrCode) {
				t.Fatalf("with a secret that does not open: %v", err)
			}
		}
		if err := s.CheckCode(ctx, a, right(t, secret, *now), "192.0.2.1"); err != nil {
			t.Errorf("the same code afterwards: %v", err)
		}
	})
}

// Wrong codes over seven days add up too, whatever right codes come in between.
// The lock is told of once, and a new password or authenticator app starts the
// count again.
func TestSlowWrongCodesAddUpOverSevenDays(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s, a, secret, now := withApp(t, db)
		told := 0
		s.SetOnCodesLocked(func(context.Context, CodesLocked) { told++ })
		clean := housekeeping.NewAt(db, func() time.Time { return *now })
		s.Housekeeping(clean)
		// wrong enters n wrong codes, one every two hours, with a right one
		// after every fifth
		wrong := func(n int) {
			t.Helper()
			for i := range n {
				if err := s.CheckCode(ctx, a, "000000", "192.0.2.1"); !errors.Is(err, ErrCode) {
					t.Fatalf("wrong code %d: %v", i+1, err)
				}
				*now = now.Add(2 * time.Hour)
				if i%5 == 4 && i < n-1 {
					if err := s.CheckCode(ctx, a, right(t, secret, *now), "192.0.2.2"); err != nil {
						t.Fatalf("a right code after %d wrong ones: %v", i+1, err)
					}
				}
			}
			*now = now.Add(-2 * time.Hour)
			if _, err := clean.RunOnce(ctx); err != nil {
				t.Fatal(err)
			}
		}
		refused := func(what string, want bool) {
			t.Helper()
			*now = now.Add(time.Minute)
			err := s.CheckCode(ctx, a, right(t, secret, *now), "192.0.2.2")
			var locked *LockedError
			if want && (!errors.As(err, &locked) || !locked.Codes || locked.RetryAfter != CodeLockout-time.Minute) || !want && err != nil {
				t.Errorf("%s: %v %+v", what, err, locked)
			}
		}
		wrong(CodeFailuresLong - 1)
		refused("one wrong code less", false)
		*now = now.Add(time.Hour)
		wrong(1)
		refused("the last wrong code", true)
		*now = now.Add(CodeLockout)
		refused("an hour later", false)
		wrong(1)
		refused("one more", true)
		if told != 1 {
			t.Errorf("told %d times", told)
		}

		if _, err := db.Exec(ctx, `UPDATE accounts SET password_changed_at = ? WHERE id = ?`, store.TimeValue(*now), a.ID); err != nil {
			t.Fatal(err)
		}
		refused("a new password", false)
		*now = now.Add(time.Hour)
		wrong(CodeFailuresLong)
		refused("as many again", true)
		if err := s.ForgetSetupCodes(ctx, db, a.Username, true); err != nil {
			t.Fatal(err)
		}
		refused("a new app", false)
		*now = now.Add(time.Hour)
		wrong(CodeFailuresLong - 1)
		*now = now.Add(CodeWindow)
		wrong(1)
		refused("after more than seven days", false)
	})
}
