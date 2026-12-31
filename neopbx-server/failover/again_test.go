package failover

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
)

// After a takeover the old active server becomes the standby of the new one
// with the data folder it has: it takes the new one's backups, although both
// have the same secret, and leaves its own.
func TestTheOldActiveServerBecomesTheStandby(t *testing.T) {
	ctx := t.Context()
	shared := t.TempDir()
	a, b := newServer(t, "first"), newServer(t, "second")
	pass := passphrase
	var restarts atomic.Int32
	now := time.Now()
	a.at(now.Add(-3*time.Hour), shared, passphrase)
	svc := standby(t, b, "http://127.0.0.1:9", shared, &pass, &restarts, nil)
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.TakeOver(ctx, "manual", auditlog.Actor{}); err != nil {
		t.Fatal(err)
	}
	_ = b.db.Close()
	if _, err := backup.Apply(ctx, backup.Env{Config: b.cfg, Version: "1.2.3"}); err != nil {
		t.Fatal(err)
	}
	b.open()

	theirs := b.at(now.Add(-2*time.Hour), shared, passphrase)
	own := a.at(now.Add(-time.Hour), shared, passphrase)
	if theirs.Manifest.SecretFingerprint != own.Manifest.SecretFingerprint {
		t.Fatal("the two servers do not share a secret")
	}
	back := standby(t, a, "http://127.0.0.1:9", shared, &pass, &restarts, nil)
	if err := back.Sync(ctx); err != nil || back.State().BackupID != theirs.Manifest.ID {
		t.Errorf("the sync: %v, %+v, want %s", err, back.State(), theirs.Manifest.ID)
	}
}

// A standby runs without Asterisk, and a takeover brings the files people
// added to Asterisk's configuration all the same (#3383).
func TestATakeoverBringsAsterisksCustomFiles(t *testing.T) {
	ctx := t.Context()
	shared := t.TempDir()
	a, b := newServer(t, "active"), newServer(t, "standby")
	b.cfg.Asterisk, b.cfg.AsteriskWaits = false, true
	file := func(s *server, name string) string { return filepath.Join(s.cfg.AsteriskConfigDir, "custom", name) }
	for s, name := range map[*server]string{a: "pjsip.conf", b: "old.conf"} {
		if err := os.MkdirAll(filepath.Dir(file(s, name)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file(s, name), []byte("; "+name), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	a.backupTo(shared, passphrase)
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, "http://127.0.0.1:9", shared, &pass, &restarts, nil)
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.TakeOver(ctx, "manual", auditlog.Actor{}); err != nil {
		t.Fatal(err)
	}
	_ = b.db.Close()
	if _, err := backup.Apply(ctx, backup.Env{Config: b.cfg, Version: "1.2.3"}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(file(b, "pjsip.conf")); err != nil || string(got) != "; pjsip.conf" {
		t.Errorf("the active server's file: %q, %v", got, err)
	}
	if _, err := os.Stat(file(b, "old.conf")); err == nil {
		t.Error("the standby's own file is still there")
	}
}

// One sync reads the start of so many files and no more, and says so when none
// of them is the active server's.
func TestASyncReadsTheStartOfALimitedNumberOfFiles(t *testing.T) {
	ctx := t.Context()
	shared := t.TempDir()
	a, b := newServer(t, "active"), newServer(t, "standby")
	now := time.Now()
	good := a.at(now.Add(-24*time.Hour), shared, passphrase)
	// The standby's own ones are left out without an error
	raw, err := os.ReadFile(b.at(now, t.TempDir(), "").Path)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for i := range maxRead {
		at := now.Add(-time.Duration(i) * time.Minute).UTC()
		name := filepath.Join(shared, "neopbx-"+at.Format("20060102-150405")+"-scheduled-00aa00.tar")
		if err := os.WriteFile(name, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		rewriteManifest(t, name, func(m *backup.Manifest) {
			m.ID, m.CreatedAt, m.Signature = filepath.Base(name[:len(name)-len(".tar")]), at, ""
		})
		names = append(names, name)
	}
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, "http://127.0.0.1:9", shared, &pass, &restarts, nil)
	if err := svc.Sync(ctx); !errors.Is(err, ErrNoneFound) || err.Error() == ErrNoneFound.Error() {
		t.Errorf("behind %d files: %v", maxRead, err)
	}
	if err := os.Remove(names[0]); err != nil {
		t.Fatal(err)
	}
	if err := svc.Sync(ctx); err != nil || svc.State().BackupID != good.Manifest.ID {
		t.Errorf("behind one file less: %v, %+v", err, svc.State())
	}
}

// A sync that leaves a file out says whether the standby has a checked backup
// all the same.
func TestASyncThatLeavesAFileOutSaysWhetherThereIsABackup(t *testing.T) {
	ctx := t.Context()
	shared := t.TempDir()
	a, b := newServer(t, "active"), newServer(t, "standby")
	health := httptest.NewServer(http.NotFoundHandler())
	defer health.Close()
	now := time.Now()
	bad := a.at(now, shared, "another passphrase")
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, health.URL, shared, &pass, &restarts, nil)
	var left *LeftOutError
	if err := svc.Sync(ctx); !errors.Is(err, backup.ErrPassphrase) || errors.As(err, &left) {
		t.Errorf("without a backup: %v", err)
	}
	good := a.at(now.Add(-time.Hour), shared, passphrase)
	for _, when := range []string{"an older one is taken", "it has one"} {
		if err := svc.Sync(ctx); !errors.Is(err, backup.ErrPassphrase) || !errors.As(err, &left) || svc.State().BackupID != good.Manifest.ID {
			t.Errorf("%s: %v, %+v", when, err, svc.State())
		}
	}
	if err := os.Remove(bad.Path); err != nil {
		t.Fatal(err)
	}
	if err := svc.Sync(ctx); err != nil || svc.State().SyncError != "" {
		t.Errorf("without the file: %v, %q", err, svc.State().SyncError)
	}
}

// A standby whose active server sends nothing new says so once the next
// scheduled backup is overdue. It keeps the one it has, and a new one ends it.
func TestAStandbySaysThatTheNextBackupIsMissing(t *testing.T) {
	ctx := t.Context()
	shared := t.TempDir()
	a, b := newServer(t, "active"), newServer(t, "standby")
	begun := time.Now().Truncate(time.Second)
	scheduled := func(at time.Time, every time.Duration) *backup.Info {
		t.Helper()
		env := a.env()
		env.Now = func() time.Time { return at }
		info, err := backup.Create(ctx, env, backup.CreateOptions{Kind: backup.KindScheduled, Passphrase: passphrase, Dir: shared, OverdueAfter: every})
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	first := scheduled(begun, 26*time.Hour)
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, "http://127.0.0.1:9", shared, &pass, &restarts, nil)
	now := begun
	svc.o.Now = func() time.Time { return now }
	sync := func(what string, after time.Duration, want *backup.Info, late bool) {
		t.Helper()
		now = begun.Add(after)
		err := svc.Sync(ctx)
		var left *LeftOutError
		if st := svc.State(); st.BackupID != want.Manifest.ID || (err != nil) != late || late && !errors.As(err, &left) || (st.SyncError != "") != late {
			t.Errorf("%s: %v, %+v", what, err, st)
		}
	}
	sync("the first one", time.Minute, first, false)
	sync("while the next one is on its way", 26*time.Hour+30*time.Minute, first, false)
	sync("once it is missing", 28*time.Hour, first, true)
	// One made by hand after the schedule was turned off ends it
	byHand := a.at(begun.Add(28*time.Hour), shared, passphrase)
	sync("with one made by hand", 29*time.Hour, byHand, false)
	sync("without a schedule", 100*time.Hour, byHand, false)
	if got := codes(t, b.db); len(got) != 1 || got[0] != "failover.sync_failed" {
		t.Errorf("events %v", got)
	}
	next := scheduled(begun.Add(100*time.Hour), 26*time.Hour)
	sync("the next one", 101*time.Hour, next, false)
	if got, want := svc.State().DueBy, dueBy(next.Manifest.OverdueAt, next.SizeBytes); !got.Equal(want) {
		t.Errorf("due by %v, want %v", got, want)
	}
	// It is still there after a restart
	svc = New(ctx, svc.o)
	sync("days later", 150*time.Hour, next, true)
	if msg := svc.State().SyncError; !strings.Contains(msg, "changed or turned off") {
		t.Errorf("the error does not name a changed schedule: %q", msg)
	}
}

// A large backup has the time a slow line needs for it.
func TestALargeBackupHasLongerToArrive(t *testing.T) {
	at := time.Date(2026, 12, 30, 4, 0, 0, 0, time.UTC)
	for size, want := range map[int64]time.Duration{0: time.Hour, 36 << 30: time.Hour + 36864*time.Second} {
		if got := dueBy(at, size).Sub(at); got != want {
			t.Errorf("%d bytes: %v, want %v", size, got, want)
		}
	}
	if got := dueBy(time.Time{}, 36<<30); !got.IsZero() {
		t.Errorf("without a schedule: %v", got)
	}
}
