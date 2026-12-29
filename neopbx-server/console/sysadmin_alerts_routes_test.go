package console

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/alerts"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
)

func TestSystemNotificationsMailEachTopicOncePerInterval(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, fake)
		// Only the extra address: the owner has none
		got := owner.do("PUT", "/api/settings/alerts", map[string]any{"addresses": []string{"oncall@fernhill-it.example"},
			"interval_minutes": 30, "topics": map[string]any{"certificate": false}}).want(t, 200, "save").data()
		if got["mail_ready"] != true || got["admin_recipients"].(float64) != 0 || got["interval_minutes"].(float64) != 30 {
			t.Fatalf("saved %v", got)
		}
		ctx := context.Background()
		clock := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
		n := &alerts.Notifier{DB: db, Mail: s.srv.Deps().Mail, I18n: s.srv.Deps().I18n, DefaultLanguage: func() string { return "de" },
			Now: func() time.Time { return clock }}
		write := func(code string, details map[string]string) {
			t.Helper()
			if err := eventlog.Write(ctx, db, code, details, clock); err != nil {
				t.Fatal(err)
			}
		}
		run := func() int {
			t.Helper()
			sent, err := n.RunOnce(ctx)
			if err != nil {
				t.Fatal(err)
			}
			return sent
		}
		write(eventlog.CodeTrunkDown, map[string]string{"name": "Before the first run"})
		if got := run(); got != 0 {
			t.Fatalf("the first run mailed %d old events", got)
		}
		write(eventlog.CodeTrunkDown, map[string]string{"name": "Plusnet", "registration": "rejected"})
		write(eventlog.CodeTrunkDown, map[string]string{"name": "Plusnet", "registration": "rejected"})
		write(eventlog.CodeCertificateWarning, map[string]string{"host": "pbx.fernhill-it.example"})
		write(eventlog.CodeServerStarted, map[string]string{"version": "9.9.9"})
		if got := run(); got != 1 {
			t.Fatalf("mails %d, want 1: one trunk mail, the second within the interval, the certificate off, a start no topic", got)
		}
		clock = clock.Add(31 * time.Minute)
		write(eventlog.CodeTrunkDown, map[string]string{"name": "Plusnet", "registration": "timeout"})
		write(eventlog.CodeStorageFull, map[string]string{"path": "/var/lib/neopbx", "free_percent": "3"})
		if got := run(); got != 2 {
			t.Fatalf("after the interval: %d mails, want 2", got)
		}
		s.deliver()
		mails := fake.Wait(t, 3, 5*time.Second)
		first := readMail(t, mails[0])
		if first.to != "oncall@fernhill-it.example" || first.lang != "de" || !strings.Contains(first.subject, "Plusnet") {
			t.Fatalf("first alert: %+v", first)
		}
		// Switched off, nothing goes
		owner.do("PUT", "/api/settings/alerts", map[string]any{"topics": map[string]any{"disk": false}}).want(t, 200, "disk off")
		clock = clock.Add(2 * time.Hour)
		write(eventlog.CodeStorageLow, map[string]string{"path": "/var/lib/neopbx", "free_percent": "10"})
		if got := run(); got != 0 {
			t.Fatalf("a topic that is off mailed %d", got)
		}
		if auditCount(t, db, "settings.alerts_changed") != 2 {
			t.Fatal("audit entries missing")
		}
	})
}

func TestAlertSettingsRefuseWhatDoesNotCheckAndSendATest(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		if a := owner.do("POST", "/api/settings/alerts/test", nil); a.status != 409 || a.code() != "mail_not_configured" {
			t.Fatalf("test without mail: %d %s", a.status, a.raw)
		}
		configureMail(t, owner, fake)
		if a := owner.do("POST", "/api/settings/alerts/test", nil); a.status != 409 || a.code() != "alerts_no_recipients" {
			t.Fatalf("test without recipients: %d %s", a.status, a.raw)
		}
		for body, code := range map[string]map[string]any{
			"alerts_addresses_invalid":        {"addresses": []string{"not an address"}},
			"alerts_interval_minutes_invalid": {"interval_minutes": 1},
			"alerts_topics_invalid":           {"topics": map[string]any{"weather": true}},
		} {
			if a := owner.do("PUT", "/api/settings/alerts", code); a.status != 400 || a.code() != body {
				t.Errorf("%v: %d %s", code, a.status, a.raw)
			}
		}
		// A browser session that has not confirmed its password lately
		// changes nothing (decision P26)
		fresh := s.login("olivia", ownerPassword, "192.0.2.31")
		for _, w := range []struct{ method, path string }{{"PUT", "/api/settings/alerts"}, {"PUT", "/api/settings/storage"}, {"PUT", "/api/settings/updates"}} {
			if a := fresh.do(w.method, w.path, map[string]any{}); a.status != 403 || a.code() != "step_up_required" {
				t.Errorf("%s %s without a step-up: %d %s", w.method, w.path, a.status, a.raw)
			}
		}
		owner.do("PUT", "/api/settings/alerts", map[string]any{"addresses": []string{"oncall@fernhill-it.example"}}).want(t, 200, "save")
		if got := owner.do("POST", "/api/settings/alerts/test", nil).want(t, 200, "test").data(); got["sent"].(float64) != 1 {
			t.Fatalf("test %v", got)
		}
		s.deliver()
		if m := readMail(t, fake.Wait(t, 1, 5*time.Second)[0]); m.to != "oncall@fernhill-it.example" {
			t.Fatalf("test mail to %s", m.to)
		}
	})
}

func TestStorageShowsTheAreasAndSavesTheThresholds(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		got := owner.do("GET", "/api/system/storage", nil).want(t, 200, "storage").data()
		areas := got["areas"].([]any)
		keys := []string{}
		for _, a := range areas {
			keys = append(keys, a.(map[string]any)["key"].(string))
		}
		if strings.Join(keys, ",") != "database,recordings,voicemail,fax,chat_files,backups,prompts,call_journal,event_log" {
			t.Fatalf("areas %v", keys)
		}
		if len(got["disks"].([]any)) == 0 {
			t.Fatal("no disk")
		}
		rec := areas[1].(map[string]any)
		if rec["retention_days"].(float64) != 90 || rec["settings_path"] != "/admin/settings/recording#recording-retention" || rec["retention_count"] != nil {
			t.Fatalf("recordings %v", rec)
		}
		if c := areas[4].(map[string]any); c["retention_days"] == nil || c["settings_path"] != "/admin/messaging" {
			t.Fatalf("chat files %v", c)
		}
		if p := areas[6].(map[string]any); p["retention_days"] != nil {
			t.Fatalf("prompts %v", p)
		}
		if a := owner.do("PUT", "/api/settings/storage", map[string]any{"low_free_percent": 10, "full_free_percent": 20}); a.status != 403 {
			t.Fatalf("save without a step-up: %d", a.status)
		}
		owner.stepUp(ownerPassword)
		if a := owner.do("PUT", "/api/settings/storage", map[string]any{"low_free_percent": 10, "full_free_percent": 20}); a.status != 400 || a.code() != "storage_thresholds_invalid" {
			t.Fatalf("full above low: %d %s", a.status, a.raw)
		}
		saved := owner.do("PUT", "/api/settings/storage", map[string]any{"low_free_percent": 25}).want(t, 200, "save").data()
		if saved["low_free_percent"].(float64) != 25 || saved["full_free_percent"].(float64) != 5 {
			t.Fatalf("saved %v", saved)
		}
		if th := owner.do("POST", "/api/system/storage/measure", nil).want(t, 200, "measure").data()["thresholds"].(map[string]any); th["low_free_percent"].(float64) != 25 {
			t.Fatalf("thresholds %v", th)
		}
	})
}

func TestTheAdvancedSettingsSearchAndNameTheSource(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_LOG_LEVEL": "debug", "NEOPBX_SECRET": "an-env-secret-of-length"})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.do("PUT", "/api/settings/updates", map[string]any{"channel": "prerelease"}).want(t, 200, "save the channel")
		page := owner.do("GET", "/api/system/parameters?q=NEOPBX_UPDATE", nil).want(t, 200, "search").data()
		var names []string
		for _, it := range page["items"].([]any) {
			p := it.(map[string]any)
			names = append(names, p["name"].(string))
			if p["name"] == "NEOPBX_UPDATE_CHANNEL" && (p["source"] != "saved" || p["value"] != "prerelease" || p["restart"] != false) {
				t.Errorf("channel %v", p)
			}
		}
		if strings.Join(names, ",") != "NEOPBX_UPDATE_SOURCE,NEOPBX_UPDATE_CHANNEL,NEOPBX_UPDATE_CHECK" || page["total"].(float64) != 3 {
			t.Fatalf("search update: %v", names)
		}
		env := owner.do("GET", "/api/system/parameters?source=environment", nil).want(t, 200, "from the environment").items()
		for _, it := range env {
			p := it.(map[string]any)
			if p["name"] == "NEOPBX_SECRET" && (p["value"] != "" || p["set"] != true) {
				t.Fatalf("the secret shows: %v", p)
			}
			if p["source"] != "environment" {
				t.Fatalf("source filter: %v", p)
			}
		}
		owner.do("GET", "/api/system/parameters?source=disk", nil).want(t, 400, "a bad source")
	})
}

func TestTheAdvancedSettingsAnswerInTheReadersLanguage(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		de := s.client("192.0.2.90")
		de.cookies, de.headers = owner.cookies, map[string]string{"Accept-Language": "de"}
		about := func(c *client, q string) map[string]string {
			out := map[string]string{}
			for _, it := range c.do("GET", "/api/system/parameters?q="+q, nil).want(t, 200, q).items() {
				p := it.(map[string]any)
				out[p["name"].(string)] = p["about"].(string)
			}
			return out
		}
		if got := about(owner, "NEOPBX_SIP_TLS_PORT")["NEOPBX_SIP_TLS_PORT"]; got != "Port of SIP over TLS." {
			t.Errorf("English: %q", got)
		}
		// The word of the reader's language finds a setting, and so does the English one
		for _, q := range []string{"Ansagenpaketen", "archives"} {
			got := about(de, q)
			if len(got) != 1 || got["NEOPBX_SOUND_PACKS_DIR"] != "Ordner mit Archiven von Ansagenpaketen, die der Server beim Start installiert." {
				t.Errorf("German, %s: %v", q, got)
			}
		}
	})
}

func TestTheStandbySettingsNeedTheRestoreRight(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		got := owner.do("GET", "/api/system/standby", nil).want(t, 200, "read").data()
		if got["role"] != "active" || got["running"] != false || got["passphrase_set"] != false || got["state"].(map[string]any)["active"] != "unknown" {
			t.Fatalf("a new server %v", got)
		}
		folder := filepath.Join(t.TempDir(), "shared")
		if err := os.MkdirAll(folder, 0o750); err != nil {
			t.Fatal(err)
		}
		body := map[string]any{"role": "standby", "active_url": "https://pbx.fernhill-it.example", "target_id": "999", "passphrase": "standby passphrase"}
		if a := owner.do("PUT", "/api/system/standby", body); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		if a := owner.do("PUT", "/api/system/standby", body); a.status != 400 || a.code() != "standby_target_id_invalid" {
			t.Fatalf("an unknown target: %d %s", a.status, a.raw)
		}
		// A database that fails says nothing about the target
		rename := func(from, to string) {
			if _, err := db.Exec(t.Context(), `ALTER TABLE `+from+` RENAME TO `+to); err != nil {
				t.Fatal(err)
			}
		}
		rename("backup_targets", "backup_targets_away")
		if a := owner.do("PUT", "/api/system/standby", body); a.status != 500 || a.code() != "internal" {
			t.Errorf("a target the database cannot look up: %d %s", a.status, a.raw)
		}
		rename("backup_targets_away", "backup_targets")
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Shared", "kind": "folder", "path": folder}).want(t, 201, "target").data()
		body["target_id"] = tgt["id"]
		body["active_url"] = "pbx.fernhill-it.example"
		if a := owner.do("PUT", "/api/system/standby", body); a.status != 400 || a.code() != "standby_active_url_invalid" {
			t.Fatalf("an address without a scheme: %d %s", a.status, a.raw)
		}
		body["active_url"] = "https://pbx.fernhill-it.example"
		saved := owner.do("PUT", "/api/system/standby", body).want(t, 200, "save").data()
		if saved["role"] != "standby" || saved["passphrase_set"] != true || saved["running"] != false || strings.Contains(string(owner.do("GET", "/api/system/standby", nil).raw), "standby passphrase") {
			t.Fatalf("saved %v", saved)
		}
		if a := owner.do("POST", "/api/system/standby/sync", nil); a.status != 409 || a.code() != "standby_none_found" {
			t.Fatalf("sync of an empty folder: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/system/standby/take-over", nil); a.status != 409 || a.code() != "standby_no_backup" {
			t.Fatalf("takeover without a backup: %d %s", a.status, a.raw)
		}
		// A system admin may look but not change it: a backup with keys
		// opens every sealed value
		samID := s.addUser(owner, "sam", defaultDepartment(t, owner), "user")
		owner.do("PUT", "/api/users/"+samID+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		sam := s.login("sam", "sam-password", "192.0.2.30")
		sam.do("GET", "/api/system/standby", nil).want(t, 200, "a system admin reads")
		sam.stepUp("sam-password")
		sam.do("PUT", "/api/system/standby", map[string]any{"role": "active"}).want(t, 403, "a system admin changes")
		sam.do("POST", "/api/system/standby/take-over", nil).want(t, 403, "a system admin takes over")
		if auditCount(t, db, "standby.changed") != 1 || auditCount(t, db, "standby.take_over") != 1 {
			t.Fatal("audit entries")
		}
		// The refused takeover's entry says so, with why (#644)
		var details string
		if err := db.QueryRow(t.Context(), `SELECT details FROM audit_log WHERE action = 'standby.take_over'`).Scan(&details); err != nil ||
			!strings.Contains(details, `"outcome":"refused"`) || !strings.Contains(details, `"error":"standby_no_backup"`) {
			t.Errorf("the refused takeover's entry: %s %v", details, err)
		}
	})
}
