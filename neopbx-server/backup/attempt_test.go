package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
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

// A restore that waited for the restart and that the start rolled back is
// reported once the server runs again: the last operation failed with the
// attempt's code, the audit log names who asked for it, and the owners
// hear of it. A second start reports it no more (#264).
func TestARestoreTheStartRolledBackIsReportedOnce(t *testing.T) {
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	info, err := Create(ctx, a.env, CreateOptions{Kind: KindManual, Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	b := newInstall(t, "sqlite")
	if err := os.MkdirAll(b.cfg().BackupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(info.Path, filepath.Join(b.cfg().BackupDir, filepath.Base(info.Path))); err != nil {
		t.Fatal(err)
	}
	mc := clock.NewManual(time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC))
	s := newService(t, b, mc, &notes{})
	asked := auditlog.Actor{ID: 7, Name: "olivia", Via: auditlog.ViaSession}
	op, err := s.StartRestore(ctx, RestoreRequest{ID: info.Manifest.ID, Passphrase: testPassphrase}, asked)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		if running, _, _ := s.Status(); running == nil {
			break
		}
		if i == 600 {
			t.Fatal("the restore did not get ready")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, last, _ := s.Status(); last == nil || last.State != "restarting" {
		t.Fatalf("before the restart: %+v", last)
	}

	// The start swaps it in, fails and rolls back
	b.close()
	failpoint = func(step string) error {
		if step == "swap asterisk_custom" {
			return errors.New("disk full")
		}
		return nil
	}
	_, err = Apply(ctx, b.env)
	failpoint = nil
	if err == nil {
		t.Fatal("the restore went through")
	}
	b.open()

	n := &notes{}
	started := newService(t, b, mc, n)
	started.Start(ctx)
	_, last, _ := started.Status()
	if last == nil || last.ID != op.ID || last.State != "failed" || last.ErrorCode != "restore_failed" || last.BackupID != info.Manifest.ID {
		t.Errorf("the last operation after the start: %+v", last)
	}
	entries := func() []auditlog.Row {
		rows, _, err := auditlog.List(ctx, b.env.Store, auditlog.Filter{Action: "backup.restore_failed"}, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if rows := entries(); len(rows) != 1 || rows[0].ActorName != "olivia" {
		t.Errorf("audit entries: %+v", rows)
	}
	if len(n.ops) != 1 || n.ops[0].ErrorCode != "restore_failed" {
		t.Errorf("notifications: %+v", n.ops)
	}

	again := &notes{}
	newService(t, b, mc, again).Start(ctx)
	if rows := entries(); len(rows) != 1 || len(again.ops) != 0 {
		t.Errorf("a second start reported it again: %d entries, %d notifications", len(rows), len(again.ops))
	}
}
