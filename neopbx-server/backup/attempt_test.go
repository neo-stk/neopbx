package backup

import (
	"context"
	"errors"
	"testing"
)

// A restore that went through, then one that fails while the server
// starts: the latest attempt says the second did not go through and why,
// while the last result still names the first (#1645).
func TestTheLatestRestoreAttemptIsKeptAfterASuccess(t *testing.T) {
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	info, err := Create(ctx, a.env, CreateOptions{Kind: KindManual, Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	b := newInstall(t, "sqlite")
	if got := LastAttempt(b.cfg().DataDir); got != nil {
		t.Fatalf("a new install has an attempt: %+v", got)
	}
	prepared(t, b, info.Path)
	first, err := Apply(ctx, b.env)
	if err != nil {
		t.Fatal(err)
	}
	if got := LastAttempt(b.cfg().DataDir); got == nil || got.Outcome != "restored" || got.Code != "" || got.BackupID != info.Manifest.ID {
		t.Fatalf("after the restore: %+v", got)
	}
	b.open()

	prepared(t, b, info.Path)
	failpoint = func(step string) error {
		if step == "swap asterisk_custom" {
			return errors.New("disk full")
		}
		return nil
	}
	_, err = Apply(ctx, b.env)
	failpoint = nil
	if err == nil {
		t.Fatal("the second restore went through")
	}
	got := LastAttempt(b.cfg().DataDir)
	if got == nil || got.Outcome != "rolled_back" || got.Code != "restore_failed" || got.BackupID != info.Manifest.ID || got.At.Before(first.RestoredAt) {
		t.Errorf("after the failed restore: %+v", got)
	}
	if res := LastResult(b.cfg().DataDir); res == nil || !res.RestoredAt.Equal(first.RestoredAt) {
		t.Errorf("the last result is not the first restore: %+v", res)
	}

	// An interrupted one is rolled back at the next start
	b.open()
	prepared(t, b, info.Path)
	func() {
		failpoint = func(step string) error {
			if step == "swap asterisk_custom" {
				panic("crash")
			}
			return nil
		}
		defer func() { failpoint = nil; _ = recover() }()
		_, _ = Apply(ctx, b.env)
	}()
	if _, err := Apply(ctx, b.env); !errors.Is(err, ErrInterrupted) {
		t.Fatalf("the start after the crash: %v", err)
	}
	if got := LastAttempt(b.cfg().DataDir); got == nil || got.Outcome != "rolled_back" || got.Code != "restore_interrupted" {
		t.Errorf("after the interrupted restore: %+v", got)
	}
}

// prepared stages and prepares a backup on in and closes its database, as
// a start does before it swaps.
func prepared(t *testing.T, in *install, path string) {
	t.Helper()
	ctx := context.Background()
	s, err := Stage(ctx, in.env, path, StageOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(ctx, in.env, s, ""); err != nil {
		t.Fatal(err)
	}
	in.close()
}
