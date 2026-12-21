package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/recording/storage"
)

// plainTranscripts adds n encrypted recordings whose transcripts are
// still plain, as an older release left them.
func plainTranscripts(t *testing.T, in *install, n int) {
	t.Helper()
	const now = "2026-12-05T08:00:00.000Z"
	// One transaction: a commit per row took most of the slowest test's time
	err := in.env.Store.InTx(t.Context(), func(tx *store.Tx) error {
		for i := range n {
			if _, err := tx.Exec(t.Context(), `INSERT INTO recordings
				(id, call_id, reason, started_at, created_at, state, encrypted, transcript)
				VALUES (?, 'call', 'rule', ?, ?, 'ready', 1, 'invoice requested')`, fmt.Sprintf("rec-%05d", i), now, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// stallTranscripts makes every write of a recording's transcript change
// nothing, as when something else keeps writing them; the returned
// function takes that back.
func stallTranscripts(t *testing.T, in *install) func() {
	t.Helper()
	ctx := t.Context()
	db := in.env.Store
	stmts := []string{`CREATE TRIGGER stall_transcripts BEFORE UPDATE OF transcript ON recordings BEGIN SELECT RAISE(IGNORE); END`}
	undo := []string{`DROP TRIGGER stall_transcripts`}
	if db.IsPostgres() {
		stmts = []string{
			`CREATE FUNCTION stall_transcripts() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$`,
			`CREATE TRIGGER stall_transcripts BEFORE UPDATE OF transcript ON recordings FOR EACH ROW EXECUTE FUNCTION stall_transcripts()`,
		}
		undo = []string{`DROP TRIGGER stall_transcripts ON recordings`, `DROP FUNCTION stall_transcripts()`}
	}
	for _, q := range stmts {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	return func() {
		for _, q := range undo {
			if _, err := db.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// finished waits for the service's operation to end.
func finished(t *testing.T, s *Service) *Operation {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if running, last, _ := s.Status(); running == nil && last != nil {
			return last
		}
	}
	t.Fatal("the backup did not end")
	return nil
}

// A backup waits for the conversion of recording transcripts and copies
// the database only after it. When a batch never advances, the conversion
// stops after a few tries, the backup fails saying why and copies nothing,
// and the checkpoint stays; once nothing blocks it any more, the next
// backup converts the rest and says how far it got (#1656).
func TestABackupStopsWhenTheTranscriptConversionMakesNoProgress(t *testing.T) {
	eachDialect(t, func(t *testing.T, dialect string) {
		ctx := context.Background()
		in := newInstall(t, dialect)
		plainTranscripts(t, in, 3)
		release := stallTranscripts(t, in)
		s := newService(t, in, clock.Real(), &notes{})

		if _, err := s.StartBackup(ctx, BackupRequest{Name: "stalled"}, auditlog.Actor{}); err != nil {
			t.Fatal(err)
		}
		op := finished(t, s)
		if op.State != "failed" || op.ErrorCode != "backup_speech_stalled" || op.BackupID != "" {
			t.Fatalf("a stalled conversion: state %s, code %s, backup %q, %s", op.State, op.ErrorCode, op.BackupID, op.Error)
		}
		if op.Speech == nil || op.Speech.Total != 3 || op.Speech.Done != 0 {
			t.Errorf("the stalled backup's progress: %+v", op.Speech)
		}
		if list, _ := List(in.cfg().BackupDir); len(list) != 0 {
			t.Errorf("the database was copied before the conversion finished: %d backups", len(list))
		}
		if p, _ := storage.ReadProgress(ctx, in.env.Store); p != "" {
			t.Errorf("the checkpoint moved without a converted batch: %q", p)
		}

		release()
		if _, err := s.StartBackup(ctx, BackupRequest{Name: "later"}, auditlog.Actor{}); err != nil {
			t.Fatal(err)
		}
		op = finished(t, s)
		if op.State != "succeeded" || op.BackupID == "" {
			t.Fatalf("the backup after the stall: state %s, %s", op.State, op.Error)
		}
		if op.Speech == nil || op.Speech.Done != 3 || op.Speech.Total != 3 || op.Step == "speech" {
			t.Errorf("the backup's progress: %+v, step %q", op.Speech, op.Step)
		}
		if p, _ := storage.ReadProgress(ctx, in.env.Store); p != "done" {
			t.Errorf("the checkpoint after the conversion: %q", p)
		}
	})
}

// A backup stopped while it waits for the conversion copies nothing and
// keeps the checkpoint (#1656).
func TestABackupStoppedWhileTheTranscriptsAreConvertedCopiesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	in := newInstall(t, "sqlite")
	plainTranscripts(t, in, 3)
	var seen []storage.Converted
	_, err := Create(ctx, in.env, CreateOptions{Kind: KindManual, Speech: func(c storage.Converted) {
		seen = append(seen, c)
		cancel()
	}})
	if !errors.Is(err, ErrSpeechFailed) || !errors.Is(err, context.Canceled) {
		t.Fatalf("a stopped backup: %v", err)
	}
	if len(seen) != 1 || seen[0] != (storage.Converted{Done: 0, Total: 3}) {
		t.Errorf("the progress before the stop: %+v", seen)
	}
	if list, _ := List(in.cfg().BackupDir); len(list) != 0 {
		t.Errorf("a stopped backup copied the database: %d backups", len(list))
	}
	if p, _ := storage.ReadProgress(t.Context(), in.env.Store); p != "" {
		t.Errorf("the checkpoint moved: %q", p)
	}
}

// The safety backup a restore makes of an install with accounts waits for
// the conversion too: when it stalls, the restore stops before anything
// is swapped, saying why (#1656).
func TestARestoreStopsWhenItsSafetyBackupCannotConvertTheTranscripts(t *testing.T) {
	ctx := context.Background()
	a := newInstall(t, "sqlite")
	info, err := Create(ctx, a.env, CreateOptions{Kind: KindManual, Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	b := newInstall(t, "sqlite")
	const now = "2026-12-05T08:00:00.000Z"
	if _, err := b.env.Store.Exec(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('nora', ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	plainTranscripts(t, b, 2)
	stallTranscripts(t, b)
	if err := os.MkdirAll(b.cfg().BackupDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(info.Path, filepath.Join(b.cfg().BackupDir, filepath.Base(info.Path)), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newService(t, b, clock.Real(), &notes{})
	if _, err := s.StartRestore(ctx, RestoreRequest{ID: info.Manifest.ID, Passphrase: testPassphrase}, auditlog.Actor{}); err != nil {
		t.Fatal(err)
	}
	op := finished(t, s)
	if op.State != "failed" || op.ErrorCode != "backup_speech_stalled" || op.SafetyBackupID != "" {
		t.Fatalf("the restore: state %s, code %s, safety %q, %s", op.State, op.ErrorCode, op.SafetyBackupID, op.Error)
	}
	if op.Speech == nil || op.Speech.Total != 2 {
		t.Errorf("the safety backup's progress: %+v", op.Speech)
	}
	if p, _ := Pending(b.cfg().DataDir); p != nil {
		t.Errorf("a restore was prepared although its safety backup failed: %+v", p)
	}
}

// The server's own conversion and a backup's run at once: the one that
// loses a race for a batch goes on from where the other got, and neither
// takes that for a stall (#1656).
func TestConversionsRunningAtOnceAllFinish(t *testing.T) {
	eachDialect(t, func(t *testing.T, dialect string) {
		ctx := t.Context()
		in := newInstall(t, dialect)
		plainTranscripts(t, in, 3000)
		key, err := storage.NewSpeechKey(installSecret(in.env))
		if err != nil {
			t.Fatal(err)
		}
		errs := make(chan error, 4)
		last := make([]storage.Converted, 4)
		for i := range 4 {
			go func() {
				errs <- key.ProtectExistingReporting(ctx, in.env.Store, slog.Default(), func(c storage.Converted) { last[i] = c })
			}()
		}
		for range 4 {
			if err := <-errs; err != nil {
				t.Errorf("a conversion next to others: %v", err)
			}
		}
		// Each conversion counts from the checkpoint it found, so one that
		// starts after another sealed a batch has less to do. The first to
		// count did so before any batch was sealed.
		most := 0
		for i, c := range last {
			if c.Done != c.Total || c.Total > 3000 || c.Total%250 != 0 {
				t.Errorf("conversion %d ended at %+v", i, c)
			}
			most = max(most, c.Total)
		}
		if most != 3000 {
			t.Errorf("no conversion counted all 3000 transcripts: %+v", last)
		}
		var plain int
		if err := in.env.Store.QueryRow(ctx, `SELECT COUNT(*) FROM recordings WHERE transcript = 'invoice requested'`).Scan(&plain); err != nil || plain != 0 {
			t.Errorf("%d transcripts left plain: %v", plain, err)
		}
	})
}
