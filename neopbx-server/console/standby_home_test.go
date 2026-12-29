package console

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/alerts"
	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/failover"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

// While a standby cannot fetch or check the active server's backup, its Admin
// home and its metrics say so, until a sync works again (#2815).
func TestAStandbySaysThatItsSyncFails(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, func(o *Options) { o.Metrics = metrics.New(metrics.Settings{}) })
		owner := s.setup()
		owner.stepUp(ownerPassword)
		says := func(what, reason, metric string) {
			t.Helper()
			item := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["standby_sync_failed"]
			if reason == "" && item != nil || reason != "" && (item == nil || item["details"].(map[string]any)["error"] != reason) {
				t.Errorf("%s: Admin home says %v, want %q", what, item, reason)
			}
			var buf strings.Builder
			if err := s.srv.Deps().Metrics.WritePrometheus(&buf); err != nil || !strings.Contains(buf.String(), "\nneopbx_standby_sync_ok "+metric+"\n") {
				t.Errorf("%s: the metrics lack neopbx_standby_sync_ok %s, %v", what, metric, err)
			}
		}
		says("an active server", "", "NaN")
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Shared", "kind": "folder", "path": filepath.Join(t.TempDir(), "shared")}).
			want(t, 201, "target").data()
		body := map[string]any{"role": "standby", "active_url": "https://pbx.fernhill-it.example", "target_id": tgt["id"]}
		owner.do("PUT", "/api/system/standby", body).want(t, 200, "save")
		says("before the first sync", "", "NaN")
		owner.do("POST", "/api/system/standby/sync", nil).want(t, 409, "a sync without a backup")
		says("after a sync that failed", "the target has no backup of the active server", "0")
		raw, err := json.Marshal(failover.State{SyncTried: time.Now()})
		if err == nil {
			err = store.PutConfig(t.Context(), db, failover.StateKey, string(raw), time.Now())
		}
		if err != nil {
			t.Fatal(err)
		}
		says("after a sync that worked", "", "1")
	})
}

// A standby that has no backup to take over with says so by mail, also when
// the mail about another failure went out just before: the next one comes a
// day later, and then every day. Admin home names the reason first.
func TestAStandbyWithoutABackupMailsItEveryDay(t *testing.T) {
	db := storetest.Migrated(t)
	s, fake := mailServer(t, db)
	owner := s.setup()
	configureMail(t, owner, fake)
	owner.do("PUT", "/api/settings/alerts", map[string]any{"addresses": []string{"oncall@fernhill-it.example"}}).want(t, 200, "alerts")
	ctx, cfg := t.Context(), s.srv.deps.Config
	clock := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	n := &alerts.Notifier{DB: db, Mail: s.srv.Deps().Mail, I18n: s.srv.Deps().I18n, DefaultLanguage: func() string { return "en" }, Now: now}
	// Not a folder yet: the target is read but cannot be listed
	shared := filepath.Join(t.TempDir(), "nas")
	if err := os.WriteFile(shared, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	start := func() *failover.Service {
		return failover.New(ctx, failover.Options{Config: cfg, DB: db, Version: "9.9.9", Now: now,
			Target: func(context.Context, int64) (target.Settings, error) {
				return target.Settings{Kind: target.KindFolder, Path: shared}, nil
			}})
	}
	set := failover.Defaults()
	set.Role, set.ActiveURL, set.TargetID = failover.RoleStandby, "https://pbx.fernhill-it.example", 1
	if err := failover.Save(ctx, db, set, clock); err != nil {
		t.Fatal(err)
	}
	svc := start()
	mails := func(after time.Duration, want int, what string) {
		t.Helper()
		clock = clock.Add(after)
		if err := svc.Sync(ctx); err == nil {
			t.Errorf("%s: the sync found a backup", what)
		}
		if got, err := n.RunOnce(ctx); err != nil || got != want {
			t.Errorf("%s: %d mails, %v, want %d", what, got, err, want)
		}
	}
	if _, err := n.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	mails(0, 1, "the target does not answer")

	// The backup it has: made by a server whose secret it does not know
	other := testServerConfig(t, map[string]string{"NEOPBX_DATA_DIR": t.TempDir(), "NEOPBX_SECRET": "another-secret-of-length"})
	info, err := backup.Create(ctx, backup.Env{Config: other, Store: db, Version: "9.9.9"}, backup.CreateOptions{Kind: backup.KindScheduled, Dir: cfg.BackupDir})
	if err != nil {
		t.Fatal(err)
	}
	st := svc.State()
	st.BackupID, st.BackupCreatedAt = info.Manifest.ID, info.Manifest.CreatedAt
	raw, err := json.Marshal(st)
	if err == nil {
		err = store.PutConfig(ctx, db, failover.StateKey, string(raw), clock)
	}
	if err != nil {
		t.Fatal(err)
	}
	svc = start()
	if err := os.Remove(shared); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(shared, 0o700); err != nil {
		t.Fatal(err)
	}
	mails(15*time.Minute, 0, "within the interval")
	item := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["standby_sync_failed"]
	if item == nil {
		t.Fatal("Admin home says nothing")
	}
	why := item["details"].(map[string]any)["error"].(string)
	if !strings.HasPrefix(why, "the stored backup "+backup.FileName(info.Manifest.ID)) || !strings.HasSuffix(why, "; the target has no backup of the active server") {
		t.Errorf("Admin home says %q", why)
	}
	mails(2*time.Hour, 0, "the same day")
	svc = start()
	mails(23*time.Hour, 1, "a day later, after a restart")
	mails(2*time.Hour, 0, "the same day again")
	mails(24*time.Hour, 1, "the day after")
	s.deliver()
	for i, m := range fake.Wait(t, 3, 5*time.Second) {
		if got := readMail(t, m).text; strings.Contains(got, backup.FileName(info.Manifest.ID)) != (i > 0) {
			t.Errorf("mail %d: %s", i+1, got)
		}
	}
}
