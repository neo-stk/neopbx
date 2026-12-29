package failover

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
)

func init() { backup.UseTestCost() }

const passphrase = "fernhill standby passphrase"

// server is one NeoPBX install on disk with an open SQLite store.
type server struct {
	t   *testing.T
	cfg *config.Config
	db  *store.DB
}

func newServer(t *testing.T, name string) *server {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	vars := map[string]string{"NEOPBX_DATA_DIR": filepath.Join(dir, "data"), "NEOPBX_ASTERISK_CONFIG_DIR": filepath.Join(dir, "etc")}
	cfg, err := config.Load(func(k string) string { return vars[k] }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.LoadSecret(); err != nil {
		t.Fatal(err)
	}
	storetest.CopyMigrated(t, cfg.DatabasePath)
	s := &server{t: t, cfg: cfg}
	s.open()
	return s
}

func (s *server) open() {
	s.t.Helper()
	db, err := store.Open(context.Background(), s.cfg.Database, s.cfg.DatabasePath)
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := db.Migrate(context.Background()); err != nil {
		s.t.Fatal(err)
	}
	s.db = db
	s.t.Cleanup(func() { _ = db.Close() })
}

func (s *server) env() backup.Env {
	return backup.Env{Config: s.cfg, Store: s.db, Version: "1.2.3"}
}

// backupTo makes a scheduled backup of the server into the target folder.
func (s *server) backupTo(dir, pass string) *backup.Info {
	s.t.Helper()
	info, err := backup.Create(context.Background(), s.env(), backup.CreateOptions{Kind: backup.KindScheduled, Passphrase: pass, Dir: dir})
	if err != nil {
		s.t.Fatal(err)
	}
	return info
}

func (s *server) config(key string) string {
	v, _, _ := s.db.GetConfig(context.Background(), key)
	return v
}

func standby(t *testing.T, b *server, activeURL, targetDir string, pass *string, restarts *atomic.Int32, set func(*Settings)) *Service {
	t.Helper()
	ctx := context.Background()
	st := Settings{Role: RoleStandby, ActiveURL: activeURL, TargetID: 1, SyncMinutes: 15, ProbeSeconds: 30, FailuresToTakeOver: 3, AutoTakeOver: true}
	if set != nil {
		set(&st)
	}
	if err := st.Check(); err != nil {
		t.Fatal(err)
	}
	if err := Save(ctx, b.db, st, time.Now()); err != nil {
		t.Fatal(err)
	}
	return New(ctx, Options{Config: b.cfg, DB: b.db, Version: "1.2.3",
		Target: func(context.Context, int64) (target.Settings, error) {
			return target.Settings{Kind: target.KindFolder, Path: targetDir}, nil
		},
		Passphrase: func(context.Context) (string, error) { return *pass, nil },
		Restart:    func() { restarts.Add(1) }})
}

func codes(t *testing.T, db *store.DB) []string {
	t.Helper()
	list, _, err := eventlog.List(context.Background(), db, eventlog.Filter{Source: eventlog.SourceFailover}, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i := len(list) - 1; i >= 0; i-- {
		out = append(out, list[i].Code)
	}
	return out
}

// Two servers: the active one backs up to a shared folder and answers its
// health check; the standby takes each new backup, checks it, and takes
// over by itself once the active server stops answering. After the restart
// the standby holds the active server's data.
func TestAStandbyTakesOverWhenTheActiveServerStops(t *testing.T) {
	ctx := context.Background()
	shared := t.TempDir()
	a := newServer(t, "active")
	b := newServer(t, "standby")
	if err := a.db.SetConfig(ctx, "fernhill.marker", "made on the active server"); err != nil {
		t.Fatal(err)
	}
	var up atomic.Bool
	up.Store(true)
	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" || !up.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"status":"ok"}}`))
	}))
	defer health.Close()
	hookLog := filepath.Join(t.TempDir(), "hook.log")
	hook := filepath.Join(t.TempDir(), "move-address.sh")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho \"$1 $2\" > "+hookLog+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, health.URL, shared, &pass, &restarts, func(s *Settings) { s.Hook = hook })

	// Nothing on the target yet
	if err := svc.Sync(ctx); !errors.Is(err, ErrNoneFound) {
		t.Fatalf("empty target: %v", err)
	}
	first := a.backupTo(shared, passphrase)
	// A backup the standby made of itself on the same target is never taken
	b.backupTo(shared, passphrase)
	if err := svc.Sync(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if st := svc.State(); st.BackupID != first.Manifest.ID || st.SyncError != "" {
		t.Fatalf("after the sync: %+v", st)
	}
	if _, err := backup.Get(b.cfg.BackupDir, first.Manifest.ID); err != nil {
		t.Fatalf("the checked backup is not kept: %v", err)
	}
	// A newer backup replaces it
	time.Sleep(1100 * time.Millisecond) // backup ids carry the second
	second := a.backupTo(shared, passphrase)
	if err := svc.Sync(ctx); err != nil || svc.State().BackupID != second.Manifest.ID {
		t.Fatalf("second sync: %v, %+v", err, svc.State())
	}
	if _, err := backup.Get(b.cfg.BackupDir, first.Manifest.ID); err == nil {
		t.Fatal("the older backup stayed")
	}

	svc.Probe(ctx)
	if st := svc.State(); st.Active != ActiveUp || restarts.Load() != 0 {
		t.Fatalf("while the active answers: %+v", st)
	}
	up.Store(false)
	svc.Probe(ctx)
	svc.Probe(ctx)
	if restarts.Load() != 0 {
		t.Fatal("took over before the third failed check")
	}
	svc.Probe(ctx)
	if restarts.Load() != 1 {
		t.Fatalf("no takeover after three failed checks: %+v", svc.State())
	}
	if got, _ := os.ReadFile(hookLog); strings.TrimSpace(string(got)) != "take-over "+second.Manifest.ID {
		t.Fatalf("the hook ran with %q", got)
	}
	if got := strings.Join(codes(t, b.db), ","); got != "failover.sync_failed,failover.active_down,failover.took_over" {
		t.Fatalf("events %s", got)
	}

	// The restart: the swap runs before the store opens
	_ = b.db.Close()
	res, err := backup.Apply(ctx, backup.Env{Config: b.cfg, Version: "1.2.3"})
	if err != nil || res == nil {
		t.Fatalf("apply: %v %+v", err, res)
	}
	// The takeover goes through the restart with the restore, for its
	// audit entry in the restored database (#644)
	if res.TakeOver == nil || res.TakeOver.Why != "automatic" {
		t.Errorf("the restore does not carry the takeover: %+v", res.TakeOver)
	}
	b.open()
	if got := b.config("fernhill.marker"); got != "made on the active server" {
		t.Fatalf("the standby does not hold the active server's data: %q", got)
	}
	set, err := Read(ctx, b.db)
	if err != nil || set.Role != RoleActive {
		t.Fatalf("after the takeover the server is %+v, %v", set, err)
	}
}

func TestAStandbyWithoutTheAutomaticRuleOnlyReports(t *testing.T) {
	ctx := context.Background()
	shared := t.TempDir()
	a := newServer(t, "active")
	b := newServer(t, "standby")
	a.backupTo(shared, passphrase)
	pass := "the wrong passphrase"
	var restarts atomic.Int32
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer down.Close()
	svc := standby(t, b, down.URL, shared, &pass, &restarts, func(s *Settings) { s.AutoTakeOver = false; s.FailuresToTakeOver = 2 })
	if err := svc.Sync(ctx); err == nil || svc.State().SyncError == "" {
		t.Fatal("a backup with another passphrase was taken")
	}
	for range 4 {
		svc.Probe(ctx)
	}
	if restarts.Load() != 0 || svc.State().Active != ActiveDown {
		t.Fatalf("without the rule: restarts %d, %+v", restarts.Load(), svc.State())
	}
	if err := svc.TakeOver(ctx, "manual", auditlog.Actor{}); !errors.Is(err, ErrNoBackup) {
		t.Fatalf("a takeover without a checked backup: %v", err)
	}
	pass = passphrase
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.TakeOver(ctx, "manual", auditlog.Actor{ID: 7, Name: "olivia", Via: auditlog.ViaSession}); err != nil || restarts.Load() != 1 {
		t.Fatalf("manual takeover: %v, restarts %d", err, restarts.Load())
	}
	p, err := backup.Pending(b.cfg.DataDir)
	if err != nil || p == nil {
		t.Fatalf("no restore waits for the restart: %v", err)
	}
	if n := p.TakeOver; n == nil || n.Why != "manual" || n.ActorName != "olivia" {
		t.Errorf("the restore does not carry who took over: %+v", n)
	}
}

// A standby keeps the newest backup it checked when the target has an older
// one under a newer name.
func TestAStandbyTakesOnlyABackupUnderItsOwnName(t *testing.T) {
	ctx := context.Background()
	shared := t.TempDir()
	a := newServer(t, "active")
	b := newServer(t, "standby")
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, "http://127.0.0.1:9", shared, &pass, &restarts, nil)
	older := a.backupTo(t.TempDir(), passphrase)
	time.Sleep(1100 * time.Millisecond) // backup ids carry the second
	newest := a.backupTo(shared, passphrase)
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(older.Path)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(shared, "neopbx-20991231-235959-scheduled-000000.tar")
	if err := os.WriteFile(name, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := svc.Sync(ctx); !errors.Is(err, backup.ErrCorrupt) {
		t.Errorf("an older backup under a newer name: %v", err)
	}
	if st := svc.State(); st.BackupID != newest.Manifest.ID || st.SyncError == "" {
		t.Errorf("after the sync: %+v", st)
	}
	if _, err := backup.Get(b.cfg.BackupDir, newest.Manifest.ID); err != nil {
		t.Errorf("the checked backup is gone: %v", err)
	}
	// The next one is taken again once that file is away
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	next := a.backupTo(shared, passphrase)
	if err := svc.Sync(ctx); err != nil || svc.State().BackupID != next.Manifest.ID {
		t.Errorf("the next backup: %v, %+v", err, svc.State())
	}
}

// plain makes a backup without a passphrase and a signature for the tests
// out of another one, in the folder.
func plain(t *testing.T, path, pass, dir string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m, err := backup.ReadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(bytes.NewReader(raw))
	for range 2 { // the manifest, then the payload
		if _, err := tr.Next(); err != nil {
			t.Fatal(err)
		}
	}
	id, err := age.NewScryptIdentity(pass)
	if err != nil {
		t.Fatal(err)
	}
	open, err := age.Decrypt(tr, id)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := io.ReadAll(open)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	m.Encrypted, m.Signature = false, ""
	m.Payload.File, m.Payload.SizeBytes, m.Payload.SHA256 = "payload.tar.gz", int64(len(payload)), hex.EncodeToString(sum[:])
	manifest, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	tw := tar.NewWriter(&out)
	for _, f := range []struct {
		name string
		data []byte
	}{{"manifest.json", manifest}, {m.Payload.File, payload}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o600, Size: int64(len(f.data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(f.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(dir, backup.FileName(m.ID))
	if err := os.WriteFile(to, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return to
}

// at is backupTo by a clock of its own.
func (s *server) at(now time.Time, dir, pass string) *backup.Info {
	s.t.Helper()
	env := s.env()
	env.Now = func() time.Time { return now }
	info, err := backup.Create(context.Background(), env, backup.CreateOptions{Kind: backup.KindScheduled, Passphrase: pass, Dir: dir})
	if err != nil {
		s.t.Fatal(err)
	}
	return info
}

// A standby takes the newest backup that is its active server's. Newer files
// that nothing shows to be are left out, and the sync names them.
func TestAStandbyTakesOnlyBackupsOfItsActiveServer(t *testing.T) {
	ctx := t.Context()
	shared := t.TempDir()
	a, b, c := newServer(t, "active"), newServer(t, "standby"), newServer(t, "another")
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, "http://127.0.0.1:9", shared, &pass, &restarts, nil)
	now := time.Now()
	first := a.at(now.Add(-2*time.Hour), shared, passphrase)
	const theirs = "another server's passphrase"
	soon := plain(t, c.at(now.Add(-time.Hour), t.TempDir(), theirs).Path, theirs, shared)
	plain(t, c.at(now.AddDate(50, 0, 0), t.TempDir(), theirs).Path, theirs, shared)
	c.at(now.AddDate(40, 0, 0), shared, theirs)
	c.at(now.AddDate(30, 0, 0), shared, "")

	if err := svc.Sync(ctx); !errors.Is(err, errUnvouched) {
		t.Errorf("the sync: %v", err)
	}
	if st := svc.State(); st.BackupID != first.Manifest.ID || !strings.Contains(st.SyncError, "passphrase") {
		t.Errorf("after the sync: %+v", st)
	}
	next := a.at(now, shared, passphrase)
	if err := svc.Sync(ctx); !errors.Is(err, errUnvouched) || svc.State().BackupID != next.Manifest.ID {
		t.Errorf("the next backup: %v, %+v", err, svc.State())
	}
	if list, _ := filepath.Glob(filepath.Join(b.cfg.BackupDir, "*.tar")); len(list) != 1 {
		t.Errorf("the standby keeps %v", list)
	}
	// Neither does a restore take it
	if _, err := backup.Stage(ctx, b.env(), soon, backup.StageOptions{}); !errors.Is(err, backup.ErrCorrupt) {
		t.Errorf("a restore of it: %v", err)
	}
}

// A stored backup nothing vouches for does not count: a takeover stops before
// the hook, the event log says that there is none, also while an error is shown
// already, and the sync takes the next one of the active server. The file
// stays for an admin to look at.
func TestAStandbyLetsGoOfABackupNothingVouchesFor(t *testing.T) {
	ctx := t.Context()
	shared := t.TempDir()
	a, b, c := newServer(t, "active"), newServer(t, "standby"), newServer(t, "another")
	pass := passphrase
	var restarts atomic.Int32
	now := time.Now()
	stored := plain(t, c.at(now.AddDate(50, 0, 0), t.TempDir(), "another server's passphrase").Path, "another server's passphrase", t.TempDir())
	f, err := os.Open(stored)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := backup.Import(b.cfg.BackupDir, f, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(t.TempDir(), "ran")
	hook := filepath.Join(t.TempDir(), "move-address.sh")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ntouch "+ran+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	svc := standby(t, b, "http://127.0.0.1:9", shared, &pass, &restarts, func(s *Settings) { s.Hook = hook })
	st, err := svc.Current(ctx) // with the source it is from
	if err != nil {
		t.Fatal(err)
	}
	st.BackupID, st.BackupCreatedAt, st.SyncError = info.Manifest.ID, info.Manifest.CreatedAt, "the target did not answer"
	raw, _ := json.Marshal(st)
	if err := b.db.SetConfig(ctx, StateKey, string(raw)); err != nil {
		t.Fatal(err)
	}
	svc = New(ctx, svc.o)
	if err := svc.TakeOver(ctx, "automatic", auditlog.Actor{}); !errors.Is(err, ErrNoBackup) || restarts.Load() != 0 {
		t.Errorf("a takeover: %v, restarts %d", err, restarts.Load())
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Errorf("the hook ran: %v", err)
	}
	for range 2 {
		if err := svc.Sync(ctx); !errors.Is(err, ErrNoneFound) || svc.State().BackupID != "" {
			t.Errorf("a sync without another one: %v, %+v", err, svc.State())
		}
	}
	if got := codes(t, b.db); !slices.Equal(got, []string{eventlog.CodeFailoverSyncFailed}) {
		t.Errorf("events %v, want one", got)
	}
	own := a.at(now, shared, passphrase)
	if err := svc.Sync(ctx); err != nil || svc.State().BackupID != own.Manifest.ID || svc.State().Dropped != "" {
		t.Errorf("the sync: %v, %+v", err, svc.State())
	}
	if _, err := backup.Get(b.cfg.BackupDir, info.Manifest.ID); err != nil {
		t.Errorf("the old file is gone: %v", err)
	}
	if err := svc.TakeOver(ctx, "manual", auditlog.Actor{}); err != nil || restarts.Load() != 1 {
		t.Errorf("a takeover with it: %v, restarts %d", err, restarts.Load())
	}
}

// A newer file of another kind of database is left out like any other file the
// standby cannot use, and the sync names it.
func TestAStandbyLeavesOutABackupOfAnotherKindOfDatabase(t *testing.T) {
	ctx := t.Context()
	shared := t.TempDir()
	a, b := newServer(t, "active"), newServer(t, "standby")
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, "http://127.0.0.1:9", shared, &pass, &restarts, nil)
	now := time.Now()
	good := a.at(now.Add(-time.Hour), shared, passphrase)
	other := a.at(now, shared, passphrase)
	rewriteManifest(t, other.Path, func(m *backup.Manifest) {
		m.Database.Dialect, m.Database.File = "postgres", "database/neopbx.sql"
	})
	if err := svc.Sync(ctx); !errors.Is(err, backup.ErrDialect) || !strings.Contains(err.Error(), backup.FileName(other.Manifest.ID)) {
		t.Errorf("the sync: %v", err)
	}
	if st := svc.State(); st.BackupID != good.Manifest.ID {
		t.Errorf("after the sync: %+v", st)
	}
}

// rewriteManifest changes the manifest of a backup file and leaves the rest.
func rewriteManifest(t *testing.T, path string, edit func(*backup.Manifest)) {
	t.Helper()
	m, err := backup.ReadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	edit(m)
	manifest, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(bytes.NewReader(raw))
	var out bytes.Buffer
	tw := tar.NewWriter(&out)
	for first := true; ; first = false {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if first {
			data = manifest
			h.Size = int64(len(data))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A stored backup whose file is gone from the backup folder is fetched again.
// While the target has none either, the state and the event log say so.
func TestAStandbyFetchesAStoredBackupAgainWhenItsFileIsGone(t *testing.T) {
	ctx := t.Context()
	shared := t.TempDir()
	a, b := newServer(t, "active"), newServer(t, "standby")
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, "http://127.0.0.1:9", shared, &pass, &restarts, nil)
	first := a.backupTo(shared, passphrase)
	gone := func() {
		t.Helper()
		if err := backup.Delete(b.cfg.BackupDir, first.Manifest.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	gone()
	if err := svc.Sync(ctx); err != nil || svc.State().BackupID != first.Manifest.ID || svc.State().Dropped != "" {
		t.Errorf("the sync after the file went: %v, %+v", err, svc.State())
	}
	if _, err := backup.Get(b.cfg.BackupDir, first.Manifest.ID); err != nil {
		t.Errorf("the file is not back: %v", err)
	}

	gone()
	if err := os.Remove(first.Path); err != nil {
		t.Fatal(err)
	}
	if err := svc.Sync(ctx); !errors.Is(err, ErrNoneFound) {
		t.Errorf("the target has none either: %v", err)
	}
	if st := svc.State(); st.BackupID != "" || !strings.Contains(st.Dropped, "is no longer in the backup folder") {
		t.Errorf("without the file anywhere: %+v", st)
	}
	if got := codes(t, b.db); !slices.Equal(got, []string{eventlog.CodeFailoverSyncFailed}) {
		t.Errorf("events %v, want one", got)
	}
}

// Backups without a passphrase go on working on a standby that has the
// active server's secret from a restore: their signature says whose they are.
// Without the signature the sync says what to do.
func TestAStandbyWithTheActiveServersSecretTakesSignedBackups(t *testing.T) {
	ctx := t.Context()
	shared := t.TempDir()
	a, b := newServer(t, "active"), newServer(t, "standby")
	secret, err := a.cfg.LoadSecret()
	if err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(b.cfg.DataDir, backup.KeptSecretsDir)
	if err := os.MkdirAll(kept, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept, backup.Fingerprint(secret)), []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pass := ""
	var restarts atomic.Int32
	svc := standby(t, b, "http://127.0.0.1:9", shared, &pass, &restarts, nil)
	now := time.Now()
	signed := a.at(now.Add(-time.Hour), shared, "")
	if err := svc.Sync(ctx); err != nil || svc.State().BackupID != signed.Manifest.ID {
		t.Fatalf("a signed backup: %v, %+v", err, svc.State())
	}
	plain(t, a.at(now, t.TempDir(), passphrase).Path, passphrase, shared)
	if err := svc.Sync(ctx); !errors.Is(err, errUnvouched) || svc.State().BackupID != signed.Manifest.ID {
		t.Errorf("one without a signature: %v, %+v", err, svc.State())
	}
	if err := svc.TakeOver(ctx, "manual", auditlog.Actor{}); err != nil || restarts.Load() != 1 {
		t.Errorf("a takeover: %v, restarts %d", err, restarts.Load())
	}
}

func TestTheSettingsOfAStandbyCheck(t *testing.T) {
	good := Settings{Role: RoleStandby, ActiveURL: "https://pbx.fernhill-it.example", TargetID: 1, SyncMinutes: 15, ProbeSeconds: 30, FailuresToTakeOver: 6}
	if err := good.Check(); err != nil {
		t.Fatal(err)
	}
	for field, edit := range map[string]func(*Settings){
		"role":                  func(s *Settings) { s.Role = "primary" },
		"active_url":            func(s *Settings) { s.ActiveURL = "pbx.fernhill-it.example" },
		"target_id":             func(s *Settings) { s.TargetID = 0 },
		"sync_minutes":          func(s *Settings) { s.SyncMinutes = 1 },
		"probe_seconds":         func(s *Settings) { s.ProbeSeconds = 1 },
		"failures_to_take_over": func(s *Settings) { s.FailuresToTakeOver = 1 },
		"hook":                  func(s *Settings) { s.Hook = "move.sh" },
	} {
		s := good
		edit(&s)
		var bad *ErrSettings
		if err := s.Check(); !errors.As(err, &bad) || bad.Field != field {
			t.Errorf("%s: %v", field, err)
		}
	}
	if !IsStandby(map[string]string{SettingsKey: `{"role":"standby","active_url":"https://a.example","target_id":"1","sync_minutes":15,"probe_seconds":30,"failures_to_take_over":6}`}) {
		t.Error("IsStandby missed a standby")
	}
	if IsStandby(map[string]string{}) || IsStandby(map[string]string{SettingsKey: `{"role":"standby"}`}) {
		t.Error("IsStandby took settings that do not check")
	}
}

// The standby's download ends at the largest backup the server takes, also
// when the target never stops sending, and leaves nothing behind.
func TestTheStandbysDownloadEndsAtItsLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.part")
	endless := &endlessTarget{}
	if err := download(t.Context(), endless, "x", path, 1<<20); err == nil || !strings.Contains(err.Error(), "NEOPBX_BACKUP_UPLOAD_MAX_BYTES") {
		t.Errorf("an endless file: %v", err)
	}
	if endless.sent > 1<<20 {
		t.Errorf("took %d bytes", endless.sent)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the part that came stays: %v", err)
	}
	if err := download(t.Context(), &endlessTarget{end: 1 << 20}, "x", path, 1<<20); err != nil {
		t.Errorf("a file of the largest size: %v", err)
	}
}

// A backup the target says is over the limit is not fetched at all, or a
// standby would load it again at every sync.
func TestTheStandbyDoesNotFetchABackupOverItsLimit(t *testing.T) {
	ctx := t.Context()
	shared := t.TempDir()
	a, b := newServer(t, "active"), newServer(t, "standby")
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, "http://127.0.0.1:1", shared, &pass, &restarts, func(*Settings) {})
	big := a.backupTo(shared, passphrase)
	// Reading it would be another error
	if err := os.Chmod(big.Path, 0); err != nil {
		t.Fatal(err)
	}
	b.cfg.BackupUploadMaxBytes = 1
	if err := svc.Sync(ctx); err == nil || !strings.Contains(svc.State().SyncError, "NEOPBX_BACKUP_UPLOAD_MAX_BYTES") {
		t.Errorf("a backup over the limit: %v, %+v", err, svc.State())
	}
}

// endlessTarget sends end bytes, or for ever.
type endlessTarget struct {
	target.Target
	end, sent int
}

func (e *endlessTarget) Get(_ context.Context, _ string, w io.Writer) error {
	block := make([]byte, 32<<10)
	for e.end == 0 || e.sent < e.end {
		n, err := w.Write(block)
		e.sent += n
		if err != nil {
			return err
		}
	}
	return nil
}

// moved is a standby that took a backup of its first active server and whose
// settings can name another one, with a target of its own.
type moved struct {
	*Service
	a, b     *server
	pass     string
	restarts atomic.Int32
	folders  map[int64]string
	first    *backup.Info
	during   func()
}

func newMoved(t *testing.T, url string, set func(*Settings)) *moved {
	t.Helper()
	m := &moved{a: newServer(t, "active"), b: newServer(t, "standby"), pass: passphrase, folders: map[int64]string{1: t.TempDir(), 2: t.TempDir()}}
	m.first = m.a.backupTo(m.folders[1], passphrase)
	m.Service = standby(t, m.b, url, "", &m.pass, &m.restarts, set)
	m.o.Target = func(_ context.Context, id int64) (target.Settings, error) {
		return target.Settings{Kind: target.KindFolder, Path: m.folders[id]}, nil
	}
	m.o.Passphrase = func(context.Context) (string, error) {
		if m.during != nil {
			m.during()
		}
		return m.pass, nil
	}
	if err := m.Sync(t.Context()); err != nil || m.State().BackupID != m.first.Manifest.ID {
		t.Fatalf("the first source: %+v, %v", m.State(), err)
	}
	return m
}

func (m *moved) change(t *testing.T, edit func(*Settings)) error {
	t.Helper()
	set, err := Read(t.Context(), m.b.db)
	if err != nil {
		t.Fatal(err)
	}
	edit(&set)
	return m.Change(t.Context(), set, func(*store.Tx) error { return nil })
}

// A standby whose source changes, by its address, its target or where that
// target is, does not take over with what it took from the one before, also
// after a restart. It takes the new one's backup, which replaces the old.
func TestAStandbyWithAnotherSourceNeedsItsBackup(t *testing.T) {
	for name, move := range map[string]func(*testing.T, *moved){
		"address": func(t *testing.T, m *moved) {
			_ = os.Rename(m.first.Path, filepath.Join(t.TempDir(), "away"))
			if err := m.change(t, func(s *Settings) { s.ActiveURL = "https://next.example" }); err != nil {
				t.Fatal(err)
			}
		},
		"target": func(t *testing.T, m *moved) {
			if err := m.change(t, func(s *Settings) { s.TargetID = 2 }); err != nil {
				t.Fatal(err)
			}
		},
		"the target's place": func(_ *testing.T, m *moved) { m.folders[1] = m.folders[2] },
		"role": func(t *testing.T, m *moved) {
			_ = os.Rename(m.first.Path, filepath.Join(t.TempDir(), "away"))
			for _, role := range []string{RoleActive, RoleStandby} {
				if err := m.change(t, func(s *Settings) { s.Role = role }); err != nil {
					t.Fatal(err)
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			m := newMoved(t, "https://first.example", nil)
			move(t, m)
			for _, s := range []*Service{New(ctx, m.o), m.Service, New(ctx, m.o)} {
				if err := s.TakeOver(ctx, "manual", auditlog.Actor{}); !errors.Is(err, ErrNoBackup) {
					t.Fatalf("a takeover with the backup of the source before: %v", err)
				}
			}
			if err := m.Sync(ctx); !errors.Is(err, ErrNoneFound) || m.State().BackupID != "" {
				t.Fatalf("a new source without a backup: %+v, %v", m.State(), err)
			}
			time.Sleep(1100 * time.Millisecond) // backup ids carry the second
			set, _ := Read(ctx, m.b.db)
			next := m.a.backupTo(m.folders[set.TargetID], passphrase)
			if err := m.Sync(ctx); err != nil || m.State().BackupID != next.Manifest.ID {
				t.Fatalf("the new source: %+v, %v", m.State(), err)
			}
			if _, err := backup.Get(m.b.cfg.BackupDir, m.first.Manifest.ID); err == nil {
				t.Error("the backup of the source before stays for good")
			}
			if err := m.TakeOver(ctx, "manual", auditlog.Actor{}); err != nil || m.restarts.Load() != 1 {
				t.Errorf("the takeover: %v", err)
			}
			if p, err := backup.Pending(m.b.cfg.DataDir); err != nil || p == nil || p.Backup.ID != next.Manifest.ID {
				t.Errorf("the restore that waits: %+v, %v", p, err)
			}
		})
	}
}

// Failed checks of the active server before do not count for the new one.
func TestFailedChecksOfAnotherSourceDoNotCount(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer down.Close()
	m := newMoved(t, down.URL, nil)
	m.Probe(t.Context())
	m.Probe(t.Context())
	if err := m.change(t, func(s *Settings) { s.ActiveURL = down.URL + "/next" }); err != nil {
		t.Fatal(err)
	}
	if err := m.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	m.Probe(t.Context())
	m.Probe(t.Context())
	if st := m.State(); st.Failures != 2 || st.Active == ActiveDown || m.restarts.Load() != 0 {
		t.Errorf("after two failed checks of the new one: %+v", st)
	}
	m.Probe(t.Context())
	if m.restarts.Load() != 1 {
		t.Error("no takeover after three")
	}
}

// The settings can be changed while a sync runs. What it brings from the
// source before is not taken, and it goes on with the new one.
func TestASourceChangedDuringASync(t *testing.T) {
	m := newMoved(t, "https://first.example", nil)
	time.Sleep(1100 * time.Millisecond) // backup ids carry the second
	next := m.a.backupTo(m.folders[2], passphrase)
	time.Sleep(1100 * time.Millisecond)
	late := m.a.backupTo(m.folders[1], passphrase)
	m.during = func() {
		m.during = nil
		if err := m.change(t, func(s *Settings) { s.TargetID = 2 }); err != nil {
			t.Errorf("a change during a sync: %v", err)
		}
	}
	if err := m.Sync(t.Context()); err != nil || m.State().BackupID != next.Manifest.ID {
		t.Fatalf("after the sync: %+v, %v", m.State(), err)
	}
	for _, old := range []*backup.Info{m.first, late} {
		if _, err := backup.Get(m.b.cfg.BackupDir, old.Manifest.ID); err == nil {
			t.Errorf("%s of the source before stays", old.Manifest.ID)
		}
	}
}

// A takeover ends with the source it began with: the settings stay as they
// are while it runs.
func TestTheSourceStaysDuringATakeover(t *testing.T) {
	m := newMoved(t, "https://first.example", nil)
	m.during = func() {
		if err := m.change(t, func(s *Settings) { s.TargetID = 2 }); !errors.Is(err, ErrBusy) {
			t.Errorf("a change during a takeover: %v", err)
		}
	}
	if err := m.TakeOver(t.Context(), "manual", auditlog.Actor{}); err != nil {
		t.Fatal(err)
	}
	if p, _ := backup.Pending(m.b.cfg.DataDir); p == nil || p.Backup.ID != m.first.Manifest.ID {
		t.Errorf("the restore that waits: %+v", p)
	}
}

// The state of release 1.3.0 does not say where its backup is from. It counts
// after an update unless the settings or the target were saved since.
func TestTheStateOfRelease130CountsForTheSourceItIsFrom(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		at := time.Now().UTC().Truncate(time.Millisecond)
		if _, err := db.Exec(ctx, `INSERT INTO backup_targets (id, name, kind, settings, created_at, updated_at) VALUES (1, 'Shared', 'folder', '{}', ?, ?)`,
			store.TimeValue(at), store.TimeValue(at)); err != nil {
			t.Fatal(err)
		}
		set := Settings{Role: RoleStandby, ActiveURL: "https://first.example", TargetID: 1, SyncMinutes: 15, ProbeSeconds: 30, FailuresToTakeOver: 3}
		kept := func(what string, saved, changed time.Duration, want string) {
			t.Helper()
			if err := Save(ctx, db, set, at.Add(saved)); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(ctx, `UPDATE backup_targets SET updated_at = ? WHERE id = 1`, store.TimeValue(at.Add(changed))); err != nil {
				t.Fatal(err)
			}
			raw := `{"backup_id":"neopbx-20261201-010000-scheduled-0a1b2c","synced_at":"` + at.Add(time.Hour).Format(time.RFC3339Nano) + `","active":"up"}`
			if err := setConfig(ctx, db, StateKey, raw, at); err != nil {
				t.Fatal(err)
			}
			o := Options{DB: db, Target: func(context.Context, int64) (target.Settings, error) {
				return target.Settings{Kind: target.KindFolder, Path: "/srv/shared"}, nil
			}}
			// The second look reads what the first one kept
			for range 2 {
				if st, err := New(ctx, o).Current(ctx); err != nil || st.BackupID != want || st.Source == "" {
					t.Errorf("%s: %+v, %v", what, st, err)
				}
			}
		}
		id := "neopbx-20261201-010000-scheduled-0a1b2c"
		kept("nothing saved since", 0, 0, id)
		kept("the settings saved since", 2*time.Hour, 0, "")
		kept("the target saved since", 0, 2*time.Hour, "")
	})
}

// A health check that began on the source before says nothing about the new
// one, whose failures start at none.
func TestAHealthCheckOfTheSourceBeforeDoesNotCount(t *testing.T) {
	var during func()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if during != nil {
			during()
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer down.Close()
	m := newMoved(t, down.URL, nil)
	m.Probe(t.Context())
	during = func() {
		during = nil
		if err := m.change(t, func(s *Settings) { s.TargetID = 2 }); err != nil {
			t.Errorf("a change during a check: %v", err)
		}
	}
	m.Probe(t.Context())
	if st := m.State(); st.Failures != 0 || st.Active != ActiveUnknown || !st.ProbedAt.IsZero() {
		t.Errorf("after the check that began before the change: %+v", st)
	}
	m.Probe(t.Context())
	if st := m.State(); st.Failures != 1 {
		t.Errorf("after the first check of the new source: %+v", st)
	}
}

// The settings name another source and the one from before again, before the
// service looks or while it syncs. The state was dropped, so it syncs at once
// and not at the next interval.
func TestASourceChangedAndChangedBackIsSyncedAtOnce(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer up.Close()
	thereAndBack := func(t *testing.T, m *moved) {
		t.Helper()
		for _, id := range []int64{2, 1} {
			if err := m.change(t, func(s *Settings) { s.TargetID = id }); err != nil {
				t.Errorf("the change to target %d: %v", id, err)
			}
		}
		if st := m.State(); st.BackupID != "" {
			t.Errorf("the backup from before the change still counts: %+v", st)
		}
	}
	t.Run("between two looks", func(t *testing.T) {
		m := newMoved(t, up.URL, nil)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { m.Run(ctx); close(done) }()
		defer func() { cancel(); <-done }()
		wait := func(what string, there func(State) bool) {
			t.Helper()
			for range 300 {
				if there(m.State()) {
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatalf("%s: %+v", what, m.State())
		}
		// The first look synced and probed, the next one is 5 seconds away
		wait("the first look", func(st State) bool { return st.Active == ActiveUp })
		thereAndBack(t, m)
		wait("after the change", func(st State) bool { return st.BackupID == m.first.Manifest.ID })
	})
	t.Run("during a sync that finds nothing newer", func(t *testing.T) {
		m := newMoved(t, up.URL, nil)
		read, looks := m.o.Target, 0
		m.o.Target = func(ctx context.Context, id int64) (target.Settings, error) {
			// The sync reads the settings first, then opens the target
			if looks++; looks == 2 {
				thereAndBack(t, m)
			}
			return read(ctx, id)
		}
		if err := m.Sync(t.Context()); err != nil || m.State().BackupID != m.first.Manifest.ID {
			t.Errorf("after the sync: %+v, %v", m.State(), err)
		}
		if _, err := backup.Get(m.b.cfg.BackupDir, m.first.Manifest.ID); err != nil {
			t.Errorf("its file: %v", err)
		}
	})
}

// A takeover needs the checked backup on this server, not the target: one
// whose row does not read holds it up only when something was saved since.
func TestATakeoverWithATargetThatDoesNotRead(t *testing.T) {
	m := newMoved(t, "https://first.example", nil)
	at := store.TimeValue(time.Now().Add(-time.Hour))
	if _, err := m.b.db.Exec(t.Context(), `INSERT INTO backup_targets (id, name, kind, settings, created_at, updated_at) VALUES (1, 'Shared', 'folder', '{', ?, ?)`, at, at); err != nil {
		t.Fatal(err)
	}
	broken := errors.New("target 1: unexpected end of JSON input")
	m.o.Target = func(context.Context, int64) (target.Settings, error) { return target.Settings{}, broken }
	saved := func(when time.Time) {
		t.Helper()
		if _, err := m.b.db.Exec(t.Context(), `UPDATE backup_targets SET updated_at = ? WHERE id = 1`, store.TimeValue(when)); err != nil {
			t.Fatal(err)
		}
	}
	saved(time.Now().Add(time.Hour))
	if err := m.TakeOver(t.Context(), "manual", auditlog.Actor{}); !errors.Is(err, broken) {
		t.Errorf("the target was saved since: %v", err)
	}
	saved(time.Now().Add(-time.Hour))
	if err := m.TakeOver(t.Context(), "manual", auditlog.Actor{}); err != nil || m.restarts.Load() != 1 {
		t.Errorf("nothing was saved since: %v", err)
	}
}

// An automatic takeover that fails says why, once for each reason: it
// is tried again, and the hook can print something else each time.
func TestAnAutomaticTakeoverThatFailsSaysWhy(t *testing.T) {
	ctx := t.Context()
	shared := t.TempDir()
	a, b := newServer(t, "active"), newServer(t, "standby")
	down := httptest.NewServer(http.NotFoundHandler())
	defer down.Close()
	hook := filepath.Join(t.TempDir(), "move-address.sh")
	says := func(text string, status int) {
		if err := os.WriteFile(hook, fmt.Appendf(nil, "#!/bin/sh\necho %s\nexit %d\n", text, status), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	says("the address did not move", 1)
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, down.URL, shared, &pass, &restarts, func(s *Settings) { s.Hook, s.FailuresToTakeOver = hook, 2 })
	a.backupTo(shared, passphrase)
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	svc.o.Now = func() time.Time { return now }
	for i := range 4 {
		now = now.Add(10 * time.Minute)
		svc.Probe(ctx)
		says(fmt.Sprintf("no answer after %d ms", 130000+i), 1)
	}
	says("the provider refused", 2)
	now = now.Add(10 * time.Minute)
	svc.Probe(ctx)
	if got := strings.Join(codes(t, b.db), ","); got != "failover.active_down,failover.takeover_failed,failover.takeover_failed" || restarts.Load() != 0 {
		t.Fatalf("events %s, %d restarts", got, restarts.Load())
	}
	list, _, err := eventlog.List(ctx, b.db, eventlog.Filter{Source: eventlog.SourceFailover}, 1, 0)
	if err != nil || !strings.Contains(list[0].Details["error"], "the provider refused") {
		t.Errorf("the event says %v, %v", list, err)
	}
}
