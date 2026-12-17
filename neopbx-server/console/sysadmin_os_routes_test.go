package console

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// On the VM image the console shows the system's updates as the root timer
// saw them and sets the update window, which the root unit carries out
// (#818). Changing it needs server.config and a step-up and is audited.
func TestTheVMImageShowsTheSystemsUpdatesAndSetsTheWindow(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		data := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_INSTALL_KIND": "appliance", "NEOPBX_DATA_DIR": data, "NEOPBX_UPDATE_CHECK": "off"})
		owner := s.setup()
		v := owner.do("GET", "/api/system/os", nil).want(t, 200, "os before the timer ran").data()
		if v["available"] != true || v["status"] != nil || v["waiting"] != false {
			t.Fatalf("before the root timer: %v", v)
		}
		if set := v["settings"].(map[string]any); set["window_start"] != float64(3) || set["window_hours"] != float64(3) || set["restart"] != true {
			t.Errorf("the image's window: %v", set)
		}

		old := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
		newer := time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)
		ran := time.Date(2026, 12, 17, 3, 20, 0, 0, time.UTC)
		if err := updater.WriteOSStatus(data, updater.OSStatus{At: ran, Settings: updater.OSSettings{WindowStart: 2, Restart: false},
			Updates: 3, SecurityUpdates: 2, SecuritySince: &old,
			Waiting: []updater.OSPackage{
				{Name: "libc6", Version: "2.41-12+deb13u6", Security: true, Since: newer},
				{Name: "openssl", Version: "3.5.1-1+deb13u2", Security: true, Since: old},
				{Name: "base-files", Version: "13.8+deb13u8", Since: old},
			},
			LastRun: &ran, RestartNeeded: true, RestartPackages: []string{"linux-image-amd64"}, RestartSince: &newer,
			RestartHold: &updater.OSRestartHold{At: ran, Reason: updater.RestartHeldByCalls, Calls: 2, Since: old},
			LastRestart: &updater.OSRestart{At: newer.Add(time.Hour), Packages: []string{"linux-image-amd64"}, NeededSince: &old, HeldSince: &newer},
			ClockSynced: true, JournalBytes: 1 << 20}); err != nil {
			t.Fatal(err)
		}
		v = owner.do("GET", "/api/system/os", nil).want(t, 200, "os").data()
		st := v["status"].(map[string]any)
		if st["updates"] != float64(3) || st["security_updates"] != float64(2) || st["security_since"] != "2026-12-10T03:00:00Z" ||
			st["restart_needed"] != true || st["clock_synced"] != true || st["journal_bytes"] != float64(1<<20) {
			t.Errorf("the status: %v", st)
		}
		if hold, _ := st["restart_hold"].(map[string]any); st["restart_since"] != "2026-12-16T03:00:00Z" || hold["reason"] != "calls" || hold["calls"] != float64(2) {
			t.Errorf("the waiting restart: %v %v", st["restart_since"], st["restart_hold"])
		}
		if last, _ := st["last_restart"].(map[string]any); last["at"] != "2026-12-16T04:00:00Z" || last["held_since"] != "2026-12-16T03:00:00Z" {
			t.Errorf("the last restart: %v", st["last_restart"])
		}
		// The restart goes into the audit log once, as the root unit's
		owner.do("GET", "/api/system/os", nil).want(t, 200, "os again")
		if n := auditCount(t, db, "system.restarted_for_updates"); n != 1 {
			t.Fatalf("audit entries of the restart: %d", n)
		}
		var actor, via, details string
		if err := db.QueryRow(t.Context(), `SELECT actor_name, via, details FROM audit_log WHERE action = 'system.restarted_for_updates'`).Scan(&actor, &via, &details); err != nil {
			t.Fatal(err)
		}
		if actor != "the VM's root unit" || !strings.Contains(details, `"waited_seconds":3600`) || !strings.Contains(details, `"linux-image-amd64"`) ||
			!strings.Contains(details, `"needed_since":"2026-12-10T03:00:00Z"`) {
			t.Errorf("the restart's audit entry: %s %s %s", actor, via, details)
		}
		if set := v["settings"].(map[string]any); set["window_start"] != float64(2) || set["window_hours"] != float64(3) || set["restart"] != false {
			t.Errorf("the window as the root timer read it: %v", set)
		}

		if a := owner.do("PUT", "/api/system/os", map[string]any{"window_start": 1}); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("a window without a step-up: %d %s", a.status, a.raw)
		}
		s.addUser(owner, "uma", defaultDepartment(t, owner), "user")
		uma := s.login("uma", "uma-password", "192.0.2.30")
		uma.do("GET", "/api/system/os", nil).want(t, 403, "os for a user")
		owner.stepUp(ownerPassword)
		if a := owner.do("PUT", "/api/system/os", map[string]any{"window_start": 24}); a.status != 400 || a.code() != "os_window_invalid" {
			t.Errorf("hour 24: %d %s", a.status, a.raw)
		}
		if a := owner.do("PUT", "/api/system/os", map[string]any{"window_hours": 9}); a.status != 400 || a.code() != "os_window_invalid" {
			t.Errorf("nine hours: %d %s", a.status, a.raw)
		}
		if updater.OSRequestWaits(data) {
			t.Fatal("a refused window left a request")
		}
		// Only what changes: the restart stays as the root timer read it
		v = owner.do("PUT", "/api/system/os", map[string]any{"window_start": 23, "window_hours": 4}).want(t, 202, "a window").data()
		if v["waiting"] != true {
			t.Errorf("after the change: %v", v)
		}
		req, err := updater.TakeOSRequest(data)
		if err != nil || req.WindowStart != 23 || req.WindowHours != 4 || req.Restart || req.By != "olivia" {
			t.Fatalf("the request: %+v %v", req, err)
		}
		if n := auditCount(t, db, "system.update_window_changed"); n != 1 {
			t.Errorf("audit entries: %d", n)
		}
	})
}

// Other installs run their system's updates themselves.
func TestOnlyTheVMImageSetsTheUpdateWindow(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		data := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_INSTALL_KIND": "native", "NEOPBX_DATA_DIR": data, "NEOPBX_UPDATE_CHECK": "off"})
		owner := s.setup()
		if v := owner.do("GET", "/api/system/os", nil).want(t, 200, "os").data(); v["available"] != false || v["status"] != nil {
			t.Fatalf("a native install shows the VM's system: %v", v)
		}
		owner.stepUp(ownerPassword)
		if a := owner.do("PUT", "/api/system/os", map[string]any{"window_start": 1}); a.status != 409 || a.code() != "os_not_here" {
			t.Fatalf("a native install takes a window: %d %s", a.status, a.raw)
		}
		if updater.OSRequestWaits(data) {
			t.Error("a native install wrote a request")
		}
	})
}
