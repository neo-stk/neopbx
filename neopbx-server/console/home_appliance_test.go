package console

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// On the VM image Admin Home names what its own system needs (#819): security
// updates waiting longer than a few days, a restart that waits because the VM
// may not restart by itself or that waited through more than three windows
// for calls to end, a clock that is not synced, backups that stay on the VM,
// and an update that rolled back. Each goes once its cause does.
func TestHomeNamesWhatTheVMImagesSystemNeeds(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		data := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_INSTALL_KIND": "appliance", "NEOPBX_DATA_DIR": data, "NEOPBX_UPDATE_CHECK": "off"})
		owner := s.setup()
		schema := newSchemaCheck(t)
		home := func() map[string]map[string]any {
			t.Helper()
			h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
			schema.want(h, "ConsoleHome")
			return homeAttentionMap(t, h)
		}
		kinds := []string{overview.AttentionApplianceSecurityUpdates, overview.AttentionApplianceRestart,
			overview.AttentionApplianceClock, overview.AttentionApplianceRolledBack}

		// Before the root timer read anything only the backups are named
		got := home()
		for _, k := range kinds {
			if got[k] != nil {
				t.Errorf("%s before the root timer read the system", k)
			}
		}
		if got[overview.AttentionApplianceBackupLocal] == nil {
			t.Error("no item while backups stay on the VM")
		}

		now := s.clock.Now()
		old := now.Add(-4 * 24 * time.Hour)
		// The list names only some of the waiting updates: the counts say
		// how many
		if err := updater.WriteOSStatus(data, updater.OSStatus{At: now, Settings: updater.OSSettings{WindowStart: 3, WindowHours: 3, Restart: false},
			Updates: 3, SecurityUpdates: 2, SecuritySince: &old,
			Waiting:       []updater.OSPackage{{Name: "libc6", Version: "2", Security: true, Since: old}},
			RestartNeeded: true, RestartPackages: []string{"linux-image-amd64"}, RestartSince: &now, ClockSynced: false}); err != nil {
			t.Fatal(err)
		}
		if err := updater.WriteResult(data, updater.Result{From: "9.8.0", To: "9.9.0", Outcome: updater.OutcomeRolledBack, At: now}); err != nil {
			t.Fatal(err)
		}
		got = home()
		if it := got[overview.AttentionApplianceSecurityUpdates]; it == nil || it["count"] != float64(2) ||
			it["details"].(map[string]any)["since"] != old.Format("2006-01-02T15:04:05.000Z") {
			t.Errorf("the waiting security updates: %v", it)
		}
		if it := got[overview.AttentionApplianceRestart]; it == nil || it["details"].(map[string]any)["packages"] != "linux-image-amd64" ||
			it["details"].(map[string]any)["allowed"] != "false" {
			t.Errorf("the waiting restart: %v", it)
		}
		if got[overview.AttentionApplianceClock] == nil {
			t.Error("no item while the clock is not synced")
		}
		if it := got[overview.AttentionApplianceRolledBack]; it == nil || it["details"].(map[string]any)["to"] != "9.9.0" {
			t.Errorf("the rolled back update: %v", it)
		}

		// Restart allowed, but calls kept it waiting for four nights
		if err := updater.WriteOSStatus(data, updater.OSStatus{At: now, Settings: updater.OSSettings{WindowStart: 3, WindowHours: 3, Restart: true},
			RestartNeeded: true, RestartPackages: []string{"linux-image-amd64"}, RestartSince: &old, ClockSynced: true}); err != nil {
			t.Fatal(err)
		}
		got = home()
		if it := got[overview.AttentionApplianceRestart]; it == nil || it["details"].(map[string]any)["allowed"] != "true" ||
			it["details"].(map[string]any)["since"] != old.Format("2006-01-02T15:04:05.000Z") {
			t.Errorf("a restart that waited through four windows: %v", it)
		}

		// Their causes gone: a fresh security update only, a restart
		// allowed and needed since today, the clock synced, a backup
		// target, the next update installed
		if err := updater.WriteOSStatus(data, updater.OSStatus{At: now, Settings: updater.OSSettings{WindowStart: 3, WindowHours: 3, Restart: true},
			Updates: 1, SecurityUpdates: 1, SecuritySince: &now,
			Waiting:       []updater.OSPackage{{Name: "openssl", Version: "3", Security: true, Since: now}},
			RestartNeeded: true, RestartSince: &now, ClockSynced: true}); err != nil {
			t.Fatal(err)
		}
		if err := updater.WriteResult(data, updater.Result{From: "9.8.0", To: "9.9.1", Outcome: updater.OutcomeInstalled, At: now}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(t.Context(), `INSERT INTO backup_targets (name, kind, enabled, settings, secrets, created_at, updated_at)
			VALUES ('NAS', 'sftp', 1, '{}', '', ?, ?)`, store.TimeValue(now), store.TimeValue(now)); err != nil {
			t.Fatal(err)
		}
		got = home()
		for _, k := range append(kinds, overview.AttentionApplianceBackupLocal) {
			if got[k] != nil {
				t.Errorf("%s stays after its cause went: %v", k, got[k])
			}
		}
	})
}

// Other installs do not get the VM image's items.
func TestHomeNamesNoVMImageItemsElsewhere(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		data := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_INSTALL_KIND": "native", "NEOPBX_DATA_DIR": data, "NEOPBX_UPDATE_CHECK": "off"})
		owner := s.setup()
		if err := updater.WriteOSStatus(data, updater.OSStatus{At: time.Now(), ClockSynced: false}); err != nil {
			t.Fatal(err)
		}
		got := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())
		for _, k := range []string{overview.AttentionApplianceClock, overview.AttentionApplianceBackupLocal} {
			if got[k] != nil {
				t.Errorf("a native install names %s", k)
			}
		}
	})
}
