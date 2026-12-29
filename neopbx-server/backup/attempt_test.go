package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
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
	if _, err := Prepare(ctx, in.env, s, "", Request{}); err != nil {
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

// A restore that writes another server's secret keeps the one it
// replaces: the safety backup without keys made before it, and the
// server's other backups without keys, restore later without asking for
// a secret nobody has any more (#265).
func TestTheSecretARestoreReplacesOpensTheSafetyBackup(t *testing.T) {
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	fromA, err := Create(ctx, a.env, CreateOptions{Kind: KindManual})
	if err != nil {
		t.Fatal(err)
	}
	b := newInstall(t, "sqlite")
	secretB := b.read("data/secret")
	b.setConfig("timezone", "Europe/Berlin")
	safety, err := Create(ctx, b.env, CreateOptions{Kind: KindSafety, Name: fromA.Manifest.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.restore(fromA.Path, StageOptions{Secret: a.read("data/secret")}); err != nil {
		t.Fatal(err)
	}
	if b.read("data/secret") == secretB {
		t.Fatal("the restore kept the install's secret")
	}
	info, err := os.Stat(filepath.Join(b.cfg().DataDir, KeptSecretsDir, Fingerprint(strings.TrimSpace(secretB))))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the replaced secret is not kept as a private file: %v", err)
	}
	if _, err := b.restore(safety.Path, StageOptions{}); err != nil {
		t.Fatalf("the safety backup without a secret given: %v", err)
	}
	if b.read("data/secret") != secretB || b.config("timezone") != "Europe/Berlin" {
		t.Errorf("after the safety backup: secret back %v, timezone %q", b.read("data/secret") == secretB, b.config("timezone"))
	}
}

// A restore whose plan cannot be written is reported as failed, and no later
// start runs it. One that is written says from the start who asked for it.
func TestARestoreReportedAsFailedNeverRuns(t *testing.T) {
	in := newInstall(t, "sqlite")
	in.setConfig("timezone", "Europe/Berlin")
	info, err := Create(t.Context(), in.env, CreateOptions{Kind: KindManual})
	if err != nil {
		t.Fatal(err)
	}
	s := newService(t, in, clock.NewManual(time.Now()), &notes{})
	in.setConfig("timezone", "UTC")
	restore := func(room int) error {
		failpoint = func(step string) error {
			if step == "write prepared plan" {
				if room--; room < 0 {
					return errors.New("disk full")
				}
			}
			return nil
		}
		defer func() { failpoint = nil }()
		op := &Operation{actor: auditlog.Actor{Name: "olivia", ID: 7}, TargetName: "offsite", Unsigned: true}
		return s.runRestore(t.Context(), op, info, RestoreRequest{})
	}
	for room := range 2 {
		err := restore(room)
		p, readErr := Pending(in.cfg().DataDir)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err != nil {
			if p != nil {
				t.Errorf("room for %d writes: the restore failed (%v) and its plan waits for the next start: %+v", room, err, p)
			}
			if left := leftovers(t, in.dir); len(left) > 0 {
				t.Errorf("room for %d writes: copies left: %v", room, left)
			}
			continue
		}
		if p == nil || p.RequestedBy != "olivia" || p.RequestedByID != 7 || p.FromTarget != "offsite" || !p.Unsigned {
			t.Errorf("room for %d writes: the plan does not say who asked: %+v", room, p)
		}
	}
	if p, _ := Pending(in.cfg().DataDir); p == nil {
		t.Error("one write is not enough for a restore")
	}
}

// Release 1.3.0 wrote the plan first and who asked for it second. A plan with
// both runs; one without the second belongs to a restore that was reported as
// failed, and the start with this version drops it.
func TestAPlanOfRelease130RunsOnlyWithItsRequest(t *testing.T) {
	eachDialect(t, func(t *testing.T, dialect string) {
		path := backupWithCustomFiles(t, dialect)
		b := newInstall(t, dialect)
		b.setConfig("timezone", "UTC")
		start := func(by string) (*Result, error) {
			prepared(t, b, path)
			p, err := Pending(b.cfg().DataDir)
			if err != nil || p == nil {
				t.Fatal(p, err)
			}
			p.Revision, p.RequestedBy = 0, by
			if err := writePlan(b.cfg().DataDir, p); err != nil {
				t.Fatal(err)
			}
			res, err := Apply(t.Context(), b.env)
			b.open()
			return res, err
		}
		if res, err := start(""); res != nil || !errors.Is(err, ErrInterrupted) || b.config("timezone") != "UTC" {
			t.Errorf("without the request: %+v, %v, timezone %q", res, err, b.config("timezone"))
		}
		if left := leftovers(t, b.dir); len(left) > 0 {
			t.Errorf("copies left: %v", left)
		}
		if res, err := start("olivia"); err != nil || res == nil || res.RequestedBy != "olivia" || b.config("timezone") != "Europe/Berlin" {
			t.Errorf("with the request: %+v, %v, timezone %q", res, err, b.config("timezone"))
		}
	})
}

// A local command says at once how its restore ended. When the swap cannot
// even begin, the next start does not run it.
func TestALocalRestoreThatCannotBeginNeverRuns(t *testing.T) {
	path := backupWithCustomFiles(t, "sqlite")
	b := newInstall(t, "sqlite")
	b.setConfig("timezone", "UTC")
	prepared(t, b, path)
	full := errors.New("disk full")
	failpoint = func(step string) error {
		if step == "write swapping plan" {
			return full
		}
		return nil
	}
	_, err := ApplyNow(t.Context(), b.env)
	failpoint = nil
	if !errors.Is(err, full) {
		t.Fatalf("the command: %v", err)
	}
	if a := LastAttempt(b.cfg().DataDir); a == nil || a.Outcome != "rolled_back" || a.Code != "restore_failed" {
		t.Errorf("how it ended: %+v", a)
	}
	if res, err := Apply(t.Context(), b.env); res != nil || err != nil {
		t.Errorf("the next start: %+v, %v", res, err)
	}
	b.open()
	if b.config("timezone") != "UTC" {
		t.Errorf("timezone %q", b.config("timezone"))
	}
	if left := leftovers(t, b.dir); len(left) > 0 {
		t.Errorf("copies left: %v", left)
	}

	// One that is stopped in its swap keeps the plan, which puts it back
	prepared(t, b, path)
	crashAt(t, b, "swap asterisk_custom")
	if err := Cancel(b.cfg().DataDir); !errors.Is(err, ErrPending) {
		t.Errorf("a restore in its swap can be dropped: %v", err)
	}
}
