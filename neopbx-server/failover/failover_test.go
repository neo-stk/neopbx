package failover

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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
