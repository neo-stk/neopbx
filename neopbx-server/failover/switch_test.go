package failover

import (
	"context"
	"errors"
	"fmt"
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
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
)

func init() {
	// A folder with people's files, as voicemail and recordings have
	backup.Register(backup.Item{Name: "messages_test", Group: "messages", Dir: true, Optional: true, KeepNewer: true,
		Path: func(cfg *config.Config) string { return filepath.Join(cfg.DataDir, "messages") }})
}

func (s *server) write(rel, content string) {
	s.t.Helper()
	path := filepath.Join(s.cfg.DataDir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *server) has(rel string) bool {
	_, err := os.Stat(filepath.Join(s.cfg.DataDir, rel))
	return err == nil
}

// restart is the start after a takeover or a restore.
func (s *server) restart() {
	s.t.Helper()
	_ = s.db.Close()
	if _, err := backup.Apply(context.Background(), backup.Env{Config: s.cfg, Version: "1.2.3"}); err != nil {
		s.t.Fatal(err)
	}
	s.open()
}

// Two takeovers, there and back. What was deleted on the server in between
// does not come back from the folder the first one still has, and the files a
// server made since its takeover stay when a backup from before it is restored.
func TestATakeoverBackBringsNoDeletedFiles(t *testing.T) {
	ctx := t.Context()
	shared := t.TempDir()
	a, b := newServer(t, "first"), newServer(t, "second")
	pass := passphrase
	var restarts atomic.Int32
	now := time.Now().Add(-10 * time.Hour)
	takeOver := func(to *server, want *backup.Info) {
		t.Helper()
		svc := standby(t, to, "http://127.0.0.1:9", shared, &pass, &restarts, nil)
		if err := svc.Sync(ctx); err != nil || svc.State().BackupID != want.Manifest.ID {
			t.Fatalf("the sync: %v, %+v, want %s", err, svc.State(), want.Manifest.ID)
		}
		if err := svc.TakeOver(ctx, "manual", auditlog.Actor{}); err != nil {
			t.Fatal(err)
		}
		to.restart()
	}
	a.write("messages/1/kept.wav", "kept")
	a.write("messages/1/deleted.wav", "deleted later")
	before := a.at(now, shared, passphrase)
	takeOver(b, before)
	if !b.has("messages/1/deleted.wav") {
		t.Fatal("the first takeover did not bring the files")
	}
	if err := os.Remove(filepath.Join(b.cfg.DataDir, "messages/1/deleted.wav")); err != nil {
		t.Fatal(err)
	}
	b.write("messages/1/new.wav", "since the takeover")
	takeOver(a, b.at(now.Add(time.Hour), shared, passphrase))
	if a.has("messages/1/deleted.wav") {
		t.Error("the file deleted on the other server is back")
	}
	if !a.has("messages/1/kept.wav") || !a.has("messages/1/new.wav") {
		t.Error("the other server's files are not all there")
	}

	// The second server goes back to a state from before its takeover
	staged, err := backup.Stage(ctx, b.env(), before.Path, backup.StageOptions{Passphrase: passphrase})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backup.Prepare(ctx, b.env(), staged, "", backup.Request{}); err != nil {
		t.Fatal(err)
	}
	b.restart()
	if !b.has("messages/1/new.wav") {
		t.Error("a file made since the takeover is gone")
	}
}

// What stops the restore stops the takeover before the hook moves the address.
func TestWhatStopsATakeoverStopsItBeforeTheHook(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes everywhere")
	}
	for name, stop := range map[string]func(b *server, pass *string) (fixed func()){
		"another passphrase": func(_ *server, pass *string) func() {
			*pass = "a new passphrase"
			return func() { *pass = passphrase }
		},
		"a restore that waits for the restart": func(b *server, _ *string) func() {
			own := b.backupTo(t.TempDir(), "")
			staged, err := backup.Stage(context.Background(), b.env(), own.Path, backup.StageOptions{})
			if err == nil {
				_, err = backup.Prepare(context.Background(), b.env(), staged, "", backup.Request{})
			}
			if err != nil {
				t.Fatal(err)
			}
			return func() { _ = backup.Cancel(b.cfg.DataDir) }
		},
		"Asterisk's folder takes no files": func(b *server, _ *string) func() {
			return readOnly(t, b.cfg.AsteriskConfigDir)
		},
		"the kept secrets take no files": func(b *server, _ *string) func() {
			return blocked(t, filepath.Join(b.cfg.DataDir, backup.KeptSecretsDir))
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			shared := t.TempDir()
			a, b := newServer(t, "active"), newServer(t, "standby")
			custom := filepath.Join(a.cfg.AsteriskConfigDir, "custom")
			if err := os.MkdirAll(custom, 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(custom, "a.conf"), []byte(";"), 0o600); err != nil {
				t.Fatal(err)
			}
			a.backupTo(shared, passphrase)
			hook, runs := countingHook(t, "")
			pass := passphrase
			var restarts atomic.Int32
			svc := standby(t, b, "http://127.0.0.1:9", shared, &pass, &restarts, func(s *Settings) { s.Hook = hook })
			if err := svc.Sync(ctx); err != nil {
				t.Fatal(err)
			}
			fixed := stop(b, &pass)
			if err := svc.TakeOver(ctx, "manual", auditlog.Actor{}); err == nil || runs() != 0 || restarts.Load() != 0 {
				t.Errorf("the takeover: %v, the hook ran %d times, %d restarts", err, runs(), restarts.Load())
			}
			fixed()
			if err := svc.TakeOver(ctx, "manual", auditlog.Actor{}); err != nil || runs() != 1 || restarts.Load() != 1 {
				t.Errorf("without it: %v, the hook ran %d times, %d restarts", err, runs(), restarts.Load())
			}
		})
	}
}

// readOnly takes the right to write from a folder until undo.
func readOnly(t *testing.T, dir string) (undo func()) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	undo = func() { _ = os.Chmod(dir, 0o750) }
	t.Cleanup(undo)
	return undo
}

// blocked puts a file where a folder should be, until undo.
func blocked(t *testing.T, dir string) (undo func()) {
	t.Helper()
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return func() { _ = os.Remove(dir) }
}

// countingHook is a hook script that also runs the line more, and how often it
// ran.
func countingHook(t *testing.T, more string) (path string, runs func() int) {
	t.Helper()
	log := filepath.Join(t.TempDir(), "runs")
	path = filepath.Join(t.TempDir(), "hook.sh")
	if err := os.WriteFile(path, fmt.Appendf(nil, "#!/bin/sh\necho run >> %s\n%s\n", log, more), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, func() int {
		raw, _ := os.ReadFile(log)
		return strings.Count(string(raw), "run")
	}
}

// An automatic takeover whose hook worked and whose restore then fails goes on
// with the restore alone, after a while each time, also after a restart and
// when this server is the one that answers the health check by now.
func TestAnAutomaticTakeoverRunsItsHookOnce(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes everywhere")
	}
	ctx := t.Context()
	shared := t.TempDir()
	a, b := newServer(t, "active"), newServer(t, "standby")
	custom := filepath.Join(a.cfg.AsteriskConfigDir, "custom")
	if err := os.MkdirAll(custom, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(custom, "a.conf"), []byte(";"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.backupTo(shared, passphrase)
	var up atomic.Bool
	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !up.Load() {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer health.Close()
	// The folder stops taking files after the checks
	if err := os.MkdirAll(b.cfg.AsteriskConfigDir, 0o750); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(b.cfg.AsteriskConfigDir, 0o750) })
	hook, runs := countingHook(t, "chmod 500 "+b.cfg.AsteriskConfigDir)
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, health.URL, shared, &pass, &restarts, func(s *Settings) { s.Hook, s.FailuresToTakeOver = hook, 2 })
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	clock := func() time.Time { return now }
	svc.o.Now = clock
	probe := func(what string, after time.Duration, tries, hooks int) {
		t.Helper()
		now = now.Add(after)
		svc.Probe(ctx)
		if got := svc.State().Attempts; got.Tries != tries || runs() != hooks {
			t.Errorf("%s: %d tries, the hook ran %d times, want %d and %d", what, got.Tries, runs(), tries, hooks)
		}
	}
	probe("the first failed check", 0, 0, 0)
	probe("the second one", 10*time.Second, 1, 1)
	probe("the next check", 10*time.Second, 1, 1)
	probe("a minute later", time.Minute, 2, 1)
	probe("a minute after that", time.Minute, 2, 1)
	up.Store(true)
	probe("the address answers", time.Minute, 3, 1)
	o := svc.o
	svc = New(ctx, o)
	probe("right after a restart", 10*time.Second, 3, 1)
	if err := os.Chmod(b.cfg.AsteriskConfigDir, 0o750); err != nil {
		t.Fatal(err)
	}
	probe("once the folder takes files", 5*time.Minute, 4, 1)
	// The event of the failure after the hook says what to do
	list, _, err := eventlog.List(ctx, b.db, eventlog.Filter{Source: eventlog.SourceFailover}, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	said := 0
	for _, e := range list {
		if e.Code == eventlog.CodeFailoverTakeoverFailed && strings.Contains(e.Details["error"], addressMoved) {
			said++
		}
	}
	if said == 0 {
		t.Errorf("no event says that the address is here: %v", list)
	}
	if restarts.Load() != 1 {
		t.Errorf("%d restarts, want the takeover's", restarts.Load())
	}
	if p, err := backup.Pending(b.cfg.DataDir); err != nil || p == nil {
		t.Errorf("no restore waits: %v", err)
	}
}

// Turning the rule off ends a takeover that did not go through.
func TestTurningTheRuleOffEndsATakeover(t *testing.T) {
	ctx := t.Context()
	b := newServer(t, "standby")
	pass := passphrase
	var restarts atomic.Int32
	svc := standby(t, b, "http://127.0.0.1:9", t.TempDir(), &pass, &restarts, func(s *Settings) { s.Hook = "/bin/true" })
	if _, err := svc.Current(ctx); err != nil {
		t.Fatal(err)
	}
	for auto, want := range map[bool]string{true: "/bin/true", false: ""} {
		svc.state.Attempts = Attempts{Hook: "/bin/true", Tries: 3, Next: time.Now().Add(time.Hour)}
		set, err := Read(ctx, b.db)
		if err != nil {
			t.Fatal(err)
		}
		set.AutoTakeOver = auto
		if err := svc.Change(ctx, set, func(*store.Tx) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if got := New(ctx, svc.o).State().Attempts; got.Hook != want || got.Tries != 0 || !got.Next.IsZero() {
			t.Errorf("rule on %v: %+v", auto, got)
		}
	}
}

// A standby that finds only backups it takes for its own says how many and
// why: it is a copy of the active server, the active server does not name
// itself yet, or its own id does not read. It never takes its own.
func TestAStandbySaysWhichBackupsItTakesForItsOwn(t *testing.T) {
	ctx := t.Context()
	id := func(s *server) string { return filepath.Join(s.cfg.DataDir, backup.ServerIDFile) }
	hide := func(s *server) {
		t.Helper()
		_ = os.Remove(id(s))
		if err := os.Mkdir(id(s), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		set  func(active, standby *server)
		says string
		fix  func(active, standby *server)
	}{
		"a copy of the active server": {
			func(a, b *server) { copyFile(t, id(a), id(b)) }, "it left out 1 with this server's own id",
			func(_, b *server) { _ = os.Remove(id(b)) },
		},
		"an active server that does not name itself": {
			nil, "it left out 1 that have this server's secret and do not say which server made them", nil,
		},
		"the own id does not read": {
			func(_, b *server) { hide(b) }, "does not read", nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			shared := t.TempDir()
			a, b := newServer(t, "active"), newServer(t, "standby")
			copyFile(t, filepath.Join(a.cfg.DataDir, config.SecretFile), filepath.Join(b.cfg.DataDir, config.SecretFile))
			if c.set == nil {
				hide(a)
			}
			made := a.backupTo(shared, passphrase)
			if c.set != nil {
				c.set(a, b)
			}
			pass := passphrase
			var restarts atomic.Int32
			svc := standby(t, b, "http://127.0.0.1:9", shared, &pass, &restarts, nil)
			if err := svc.Sync(ctx); !errors.Is(err, ErrNoneFound) || !strings.Contains(err.Error(), c.says) {
				t.Errorf("the sync: %v", err)
			}
			if c.fix != nil {
				c.fix(a, b)
				if err := svc.Sync(ctx); err != nil || svc.State().BackupID != made.Manifest.ID {
					t.Errorf("after the way out: %v, %+v", err, svc.State())
				}
			}
		})
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	raw, err := os.ReadFile(from)
	if err == nil {
		err = os.WriteFile(to, raw, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}
