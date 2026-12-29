package console

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/alerts"
	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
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

// The witness is on for an automatic takeover that is turned on now. One from
// before there was a witness gets a hint on Admin home until somebody decides,
// and another setting decides nothing.
func TestAdminHomeSuggestsTheWitness(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		says := func(what, reason string) {
			t.Helper()
			item := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["standby_witness"]
			if reason == "" && item != nil || reason != "" && (item == nil || item["details"].(map[string]any)["reason"] != reason) {
				t.Errorf("%s: Admin home says %v, want %q", what, item, reason)
			}
		}
		save := func(what string, body map[string]any, on, decided bool) {
			t.Helper()
			got := owner.do("PUT", "/api/system/standby", body).want(t, 200, what).data()
			if got["witness"] != on || got["witness_decided"] != decided {
				t.Errorf("%s: witness %v, decided %v", what, got["witness"], got["witness_decided"])
			}
		}
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Shared", "kind": "folder", "path": filepath.Join(t.TempDir(), "shared")}).
			want(t, 201, "target").data()
		save("a new standby", map[string]any{"role": "standby", "active_url": "https://pbx.fernhill-it.example", "target_id": tgt["id"], "auto_take_over": true}, true, true)
		says("a new standby", "")

		// As a server from before the witness saved it
		set, err := failover.Read(t.Context(), db)
		if err != nil {
			t.Fatal(err)
		}
		set.Witness = nil
		if err := failover.Save(t.Context(), db, set, time.Now()); err != nil {
			t.Fatal(err)
		}
		says("after the update", failover.HintSuggest)
		save("another setting", map[string]any{"sync_minutes": 20}, false, false)
		says("after another setting", failover.HintSuggest)
		save("left off", map[string]any{"witness": false}, false, true)
		says("left off", "")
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

// Sync now on a standby that has a checked backup answers the state, whose
// error names the file it left out. That backup cannot be deleted while the
// server is a standby.
func TestSyncNowAnswersTheStateWithABackup(t *testing.T) {
	db := storetest.Migrated(t)
	s := newServer(t, db, nil)
	owner := s.setup()
	owner.stepUp(ownerPassword)
	shared := t.TempDir()
	active := backup.Env{Config: testServerConfig(t, map[string]string{"NEOPBX_DATA_DIR": t.TempDir(), "NEOPBX_SECRET": "another-secret-of-length"}),
		Store: db, Version: s.srv.Deps().Version}
	made := func(age time.Duration, pass string) string {
		t.Helper()
		active.Now = func() time.Time { return time.Now().Add(-age) }
		info, err := backup.Create(t.Context(), active, backup.CreateOptions{Kind: backup.KindScheduled, Dir: shared, Passphrase: pass})
		if err != nil {
			t.Fatal(err)
		}
		return info.Manifest.ID
	}
	good, bad := made(time.Hour, "standby passphrase"), made(0, "another passphrase")
	tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Shared", "kind": "folder", "path": shared}).want(t, 201, "target").data()
	owner.do("PUT", "/api/system/standby", map[string]any{"role": "standby", "active_url": "https://pbx.fernhill-it.example", "target_id": tgt["id"],
		"passphrase": "standby passphrase"}).want(t, 200, "save")
	st := owner.do("POST", "/api/system/standby/sync", nil).want(t, 200, "sync").data()["state"].(map[string]any)
	if why, _ := st["sync_error"].(string); st["backup_id"] != good || !strings.HasPrefix(why, backup.FileName(bad)) {
		t.Errorf("the state %v, want the backup %s and an error of %s", st, good, bad)
	}
	if a := owner.do("DELETE", "/api/backups/"+good, nil); a.status != 409 || a.code() != "backup_used_by_standby" {
		t.Errorf("deleting the backup: %d %s", a.status, a.raw)
	}
	// A saved state that does not read holds nothing up
	saved, _, err := db.GetConfig(t.Context(), failover.StateKey)
	if err == nil {
		err = store.PutConfig(t.Context(), db, failover.StateKey, "{", time.Now())
	}
	if err != nil {
		t.Fatal(err)
	}
	owner.do("GET", "/api/console/home", nil).want(t, 200, "Admin home with a state that does not read")
	if id, err := backup.StandbyBackup(t.Context(), db); id != "" || err != nil {
		t.Errorf("the backup of a state that does not read: %q, %v", id, err)
	}
	if err := store.PutConfig(t.Context(), db, failover.StateKey, saved, time.Now()); err != nil {
		t.Fatal(err)
	}
	owner.do("PUT", "/api/system/standby", map[string]any{"role": "active"}).want(t, 200, "active again")
	owner.do("DELETE", "/api/backups/"+good, nil).want(t, 200, "deleting it on an active server")
}

// While the address is here and the takeover is not through, Admin home of the
// standby says so, until the rule is turned off.
func TestAdminHomeSaysThatATakeoverIsNotFinished(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		moved := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
		raw, err := json.Marshal(failover.State{Attempts: failover.Attempts{Hook: "/opt/move.sh", Moved: moved, Tries: 2, Error: "the disk is full"}})
		if err == nil {
			err = store.PutConfig(t.Context(), db, failover.StateKey, string(raw), time.Now())
		}
		if err != nil {
			t.Fatal(err)
		}
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		item := func() map[string]any {
			t.Helper()
			return homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["standby_takeover_unfinished"]
		}
		if got := item(); got != nil {
			t.Errorf("an active server: %v", got)
		}
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Shared", "kind": "folder", "path": t.TempDir()}).want(t, 201, "target").data()
		id, _ := strconv.ParseInt(tgt["id"].(string), 10, 64)
		set := failover.Defaults()
		set.Role, set.ActiveURL, set.TargetID, set.AutoTakeOver, set.Hook = failover.RoleStandby, "https://pbx.fernhill-it.example", id, true, "/opt/move.sh"
		if err := failover.Save(t.Context(), db, set, time.Now()); err != nil {
			t.Fatal(err)
		}
		got := item()
		if got == nil || got["severity"] != "critical" || got["details"].(map[string]any)["error"] != "the disk is full" ||
			got["details"].(map[string]any)["since"] != "2026-12-01T03:00:00.000Z" {
			t.Errorf("a standby whose takeover is not through: %v", got)
		}
		owner.do("PUT", "/api/system/standby", map[string]any{"auto_take_over": false}).want(t, 200, "the rule off")
		if got := item(); got != nil {
			t.Errorf("with the rule off: %v", got)
		}
	})
}

// While the malware check of chat files fails, Admin home says so to whoever
// sees Chat settings, with the reason for those who change server settings.
func TestAdminHomeSaysThatTheMalwareCheckFails(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		s.addUser(owner, "mia", defaultDepartment(t, owner), "manager")
		s.addUser(owner, "ben", defaultDepartment(t, owner), "user")
		mia, ben := s.login("mia", "mia-password", "192.0.2.41"), s.login("ben", "ben-password", "192.0.2.42")
		item := func(c *client) map[string]any {
			t.Helper()
			a := c.do("GET", "/api/console/home", nil)
			if a.status != 200 {
				return nil
			}
			return homeAttentionMap(t, a.data())["malware_check_failing"]
		}
		check := func(address string) {
			t.Helper()
			if err := db.SetConfig(t.Context(), "chat.clamd_address", address); err != nil {
				t.Fatal(err)
			}
			if err := chat.New(chat.Options{DB: db}).CheckScanner(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		check("127.0.0.1:1")
		got := item(owner)
		if got == nil || got["severity"] != "warning" || got["details"].(map[string]any)["since"] == nil || got["details"].(map[string]any)["error"] == nil {
			t.Errorf("the owner's Admin home: %v", got)
		}
		if got := item(mia); got == nil || got["details"].(map[string]any)["error"] != nil {
			t.Errorf("a manager's Admin home: %v", got)
		}
		if got := item(ben); got != nil {
			t.Errorf("ben's Admin home: %v", got)
		}
		check("")
		if got := item(owner); got != nil {
			t.Errorf("without a malware check: %v", got)
		}
	})
}

// Another server took over while this one was off. Admin home and the standby's
// settings say so, and a person says that this one goes on or makes it the
// standby, with the passphrase its schedule had.
func TestAServerAnotherOneTookOverFrom(t *testing.T) {
	db := storetest.Migrated(t)
	dir := t.TempDir()
	state := `{"by":{"count":4,"at":"2026-12-04T22:00:00Z","from":"` + strings.Repeat("c", 32) + `","to":"` + backup.ServerID(dir) + `"},"out":true}`
	if err := os.WriteFile(filepath.Join(dir, "standby-pair.json"), []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}
	var lines []bool
	s := newServerWith(t, db, map[string]string{"NEOPBX_DATA_DIR": dir, "NEOPBX_PUBLIC_URL": "https://pbx.fernhill-it.example"}, func(o *Options) {
		o.Pair = failover.NewActive(failover.ActiveOptions{Config: o.Config,
			Targets:  func(context.Context) ([]target.Settings, error) { return nil, nil },
			LinesOut: func(_ context.Context, out bool) { lines = append(lines, out) }})
	})
	owner := s.setup()
	home := func() map[string]any {
		return homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["standby_other_active"]
	}
	if item := home(); item == nil || item["severity"] != "critical" || item["details"].(map[string]any)["state"] != "stepped_back" {
		t.Fatalf("Admin home says %v", item)
	}
	owner.stepUp(ownerPassword)
	tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Shared", "kind": "folder", "path": filepath.Join(t.TempDir(), "shared")}).
		want(t, 201, "target").data()["id"].(string)
	owner.do("PUT", "/api/backups/schedule", map[string]any{"enabled": true, "frequency": "daily", "time": "02:00", "keep_count": 7, "target_ids": []string{tgt}, "passphrase": "a long passphrase for keys"}).
		want(t, 200, "schedule")
	other, _ := owner.do("GET", "/api/system/standby", nil).want(t, 200, "standby").data()["other_active"].(map[string]any)
	if other["state"] != "stepped_back" || other["active_url"] != "https://pbx.fernhill-it.example" || other["target_id"] != tgt {
		t.Errorf("the settings say %v", other)
	}
	got := owner.do("PUT", "/api/system/standby", map[string]any{"role": "standby", "active_url": other["active_url"], "target_id": tgt}).want(t, 200, "the standby").data()
	if got["passphrase_set"] != true {
		t.Error("the standby lacks the passphrase of the schedule")
	}
	owner.do("PUT", "/api/system/standby", map[string]any{"role": "active"}).want(t, 200, "active again")
	if got := owner.do("POST", "/api/system/standby/go-on", nil).want(t, 200, "go on").data(); got["other_active"] != nil {
		t.Errorf("after the word: %v", got["other_active"])
	}
	if home() != nil || len(lines) != 1 || lines[0] {
		t.Errorf("Admin home says %v, the lines %v", home(), lines)
	}
	if a := owner.do("POST", "/api/system/standby/go-on", nil); a.status != 409 || a.code() != "standby_no_other" {
		t.Errorf("without another one: %d %s", a.status, a.raw)
	}
}
