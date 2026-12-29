package console

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/sysadmin"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
	"github.com/neodeskapp/neopbx/neopbx-server/updater/updatertest"
)

// trustTestKey makes the routes trust the test release key.
func trustTestKey(t *testing.T) {
	t.Helper()
	old := sysadmin.ReleaseKeys
	sysadmin.ReleaseKeys = func() []ed25519.PublicKey {
		return []ed25519.PublicKey{updatertest.TestKey().Public().(ed25519.PublicKey)}
	}
	t.Cleanup(func() { sysadmin.ReleaseKeys = old })
}

func TestConsoleTestServersDefaultToAnEmptyLocalReleaseList(t *testing.T) {
	for name, server := range map[string]*Server{
		"accounts": newServer(t, storetest.Migrated(t), nil).srv,
		"console":  newHarness(t, nil, Seams{}).srv,
	} {
		source := server.Deps().Config.UpdateSource
		if !strings.HasPrefix(source, "http://127.0.0.1:") {
			t.Errorf("%s: update source is not local", name)
			continue
		}
		response, err := http.Get(source + "/releases")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != 200 || strings.TrimSpace(string(body)) != "[]" {
			t.Errorf("%s: want an empty release list, got %d %q, %v", name, response.StatusCode, body, err)
		}
	}
}

func TestTheUpdatesPageFindsARequestsAndCancelsAnInstall(t *testing.T) {
	trustTestKey(t)
	src := updatertest.New(t)
	src.Add("9.10.0", "", false, updatertest.Script("9.10.0", "", 0))
	eachDB(t, func(t *testing.T, db *store.DB) {
		data := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_UPDATE_SOURCE": src.URL + "/repos/neo-stk/neopbx",
			"NEOPBX_INSTALL_KIND": "native", "NEOPBX_DATA_DIR": data})
		owner := s.setup()
		st := owner.do("GET", "/api/system/updates", nil).want(t, 200, "status").data()
		if st["version"] != "9.9.9" || st["install_kind"] != "native" || st["key_configured"] != true || st["available"] != nil ||
			st["can_install"] != false || st["checked_at"] != nil {
			t.Fatalf("status before a check: %v", st)
		}
		st = owner.do("POST", "/api/system/updates/check", nil).want(t, 200, "check").data()
		avail, _ := st["available"].(map[string]any)
		if avail["version"] != "9.10.0" || st["can_install"] != true || st["check_error"] != "" {
			t.Fatalf("status after the check: %v", st)
		}
		// One event per version, however often it is checked
		owner.do("POST", "/api/system/updates/check", nil).want(t, 200, "check again")
		events, _, err := eventlog.List(t.Context(), db, eventlog.Filter{Source: eventlog.SourceUpdates}, 10, 0)
		if err != nil || len(events) != 1 || events[0].Code != eventlog.CodeUpdateAvailable || events[0].Details["version"] != "9.10.0" {
			t.Fatalf("events %+v, %v", events, err)
		}
		if a := owner.do("POST", "/api/system/updates/install", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("install without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		st = owner.do("POST", "/api/system/updates/install", nil).want(t, 202, "install").data()
		if st["state"] != "requested" || st["requested_version"] != "9.10.0" || st["can_install"] != false {
			t.Fatalf("after the request: %v", st)
		}
		if req, err := updater.ReadRequest(data); err != nil || req.Version != "9.10.0" || req.By != "olivia" {
			t.Fatalf("request %+v, %v", req, err)
		}
		if a := owner.do("POST", "/api/system/updates/install", nil); a.status != 409 || a.code() != "update_requested" {
			t.Fatalf("second install: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/system/updates/request", nil).want(t, 200, "cancel")
		if _, err := updater.ReadRequest(data); err == nil {
			t.Fatal("the request stayed")
		}
		if n := auditCount(t, db, "update.requested") + auditCount(t, db, "update.request_cancelled"); n != 2 {
			t.Fatalf("audit entries: %d", n)
		}
	})
}

func TestADockerInstallNamesTheCommandAndNeverInstalls(t *testing.T) {
	trustTestKey(t)
	src := updatertest.New(t)
	src.Add("9.10.0", "", false, updatertest.Script("9.10.0", "", 0))
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_UPDATE_SOURCE": src.URL + "/repos/neo-stk/neopbx", "NEOPBX_INSTALL_KIND": "docker"})
		owner := s.setup()
		st := owner.do("POST", "/api/system/updates/check", nil).want(t, 200, "check").data()
		// The installed manager takes the release, checked with its key
		if st["command"] != "sudo /opt/neopbx/neopbx-docker.sh update --release 9.10.0" ||
			st["can_install"] != false || st["available"] == nil {
			t.Fatalf("docker status: %v", st)
		}
		owner.stepUp(ownerPassword)
		if a := owner.do("POST", "/api/system/updates/install", nil); a.status != 409 || a.code() != "update_by_manager" {
			t.Fatalf("docker install: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/system/updates/go-back", nil); a.status != 409 || a.code() != "update_by_manager" {
			t.Fatalf("docker go back without helper: %d %s", a.status, a.raw)
		}
	})
}

func TestADockerInstallWithHostHelperInstallsTracksProgressAndGoesBack(t *testing.T) {
	trustTestKey(t)
	src := updatertest.New(t)
	src.Add("9.10.0", "", false, updatertest.Script("9.10.0", "", 0))
	eachDB(t, func(t *testing.T, db *store.DB) {
		data := t.TempDir()
		if err := os.MkdirAll(updater.UpdatesDir(data), 0o750); err != nil {
			t.Fatal(err)
		}
		helperPath := filepath.Join(updater.UpdatesDir(data), "docker-updater.json")
		if err := os.WriteFile(helperPath, []byte(`{"enabled":true,"previous_version":"9.8.0"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		s := newServer(t, db, map[string]string{
			"NEOPBX_UPDATE_SOURCE": src.URL + "/repos/neo-stk/neopbx",
			"NEOPBX_INSTALL_KIND":  "docker",
			"NEOPBX_DATA_DIR":      data,
		})
		owner := s.setup()
		st := owner.do("POST", "/api/system/updates/check", nil).want(t, 200, "check").data()
		if st["install_kind"] != "docker" || st["can_install"] != true || st["command"] != "" ||
			st["previous_version"] != "9.8.0" || st["can_upload"] != false {
			t.Fatalf("docker helper status: %v", st)
		}

		// Install requires step-up, writes request.json with action "install", and audits update.requested
		if a := owner.do("POST", "/api/system/updates/install", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("install without step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		st = owner.do("POST", "/api/system/updates/install", nil).want(t, 202, "install").data()
		if st["state"] != "requested" || st["requested_version"] != "9.10.0" || st["can_install"] != false {
			t.Fatalf("after install request: %v", st)
		}
		req, err := updater.ReadRequest(data)
		if err != nil || req.Action != updater.ActionInstall || req.Version != "9.10.0" || req.By != "olivia" {
			t.Fatalf("request.json: %+v, %v", req, err)
		}

		// Cancel clears the request
		st = owner.do("DELETE", "/api/system/updates/request", nil).want(t, 200, "cancel").data()
		if st["state"] != "idle" {
			t.Fatalf("after cancel: %v", st)
		}

		// Go back writes request.json with action "go_back"
		st = owner.do("POST", "/api/system/updates/go-back", nil).want(t, 202, "go back").data()
		if st["state"] != "requested" || st["requested_version"] != "9.8.0" {
			t.Fatalf("after go back request: %v", st)
		}
		req, err = updater.ReadRequest(data)
		if err != nil || req.Action != updater.ActionGoBack || req.Version != "9.8.0" || req.By != "olivia" {
			t.Fatalf("go back request.json: %+v, %v", req, err)
		}
		owner.do("DELETE", "/api/system/updates/request", nil).want(t, 200, "cancel go back")

		// Progress and last_result are exposed via GET /api/system/updates
		if err := updater.WriteProgress(data, updater.Progress{
			Action:    updater.ActionInstall,
			Version:   "9.10.0",
			Step:      updater.StepInstall,
			StartedAt: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		if err := updater.WriteResult(data, updater.Result{
			From:    "9.8.0",
			To:      "9.9.9",
			Outcome: updater.OutcomeInstalled,
			Reason:  updater.ReasonAsteriskWaits,
			At:      time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		st = owner.do("GET", "/api/system/updates", nil).want(t, 200, "status with progress").data()
		p, _ := st["progress"].(map[string]any)
		lr, _ := st["last_result"].(map[string]any)
		if st["state"] != "installing" || p["step"] != "install" || p["version"] != "9.10.0" ||
			lr["outcome"] != "installed" || lr["reason"] != "asterisk_waits" {
			t.Fatalf("progress/result status: %v", st)
		}
		if n := auditCount(t, db, "update.requested") + auditCount(t, db, "update.go_back_requested"); n != 2 {
			t.Fatalf("audit entries: %d", n)
		}
	})
}

func TestARefusedSignatureIsAnErrorAndOnlyServerAdminsSeeUpdates(t *testing.T) {
	trustTestKey(t)
	src := updatertest.New(t)
	src.Add("9.10.0", "", false, updatertest.Script("9.10.0", "", 0))
	src.Replace("9.10.0", updater.ManifestSigName, make([]byte, ed25519.SignatureSize))
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_UPDATE_SOURCE": src.URL + "/repos/neo-stk/neopbx", "NEOPBX_INSTALL_KIND": "native"})
		owner := s.setup()
		st := owner.do("POST", "/api/system/updates/check", nil).want(t, 200, "check").data()
		if st["check_error"] != "update_bad_signature" || st["available"] != nil || st["can_install"] != false {
			t.Fatalf("a bad signature: %v", st)
		}
		s.addUser(owner, "uma", defaultDepartment(t, owner), "user")
		uma := s.login("uma", "uma-password", "192.0.2.20")
		uma.do("GET", "/api/system/updates", nil).want(t, 403, "a user reads updates")
		uma.do("POST", "/api/system/updates/check", nil).want(t, 403, "a user checks")
	})
}

func TestUpdateSettingsSaveTheChannel(t *testing.T) {
	trustTestKey(t)
	src := updatertest.New(t)
	src.Add("9.10.0", "", false, updatertest.Script("9.10.0", "", 0))
	src.Add("9.11.0-rc.1", "", true, updatertest.Script("9.11.0-rc.1", "", 0))
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_UPDATE_SOURCE": src.URL + "/repos/neo-stk/neopbx", "NEOPBX_INSTALL_KIND": "native"})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		if a := owner.do("PUT", "/api/settings/updates", map[string]any{"channel": "nightly"}); a.status != 400 || a.code() != "update_channel_invalid" {
			t.Fatalf("bad channel: %d %s", a.status, a.raw)
		}
		got := owner.do("PUT", "/api/settings/updates", map[string]any{"channel": "prerelease", "check_enabled": false}).want(t, 200, "save").data()
		if got["channel"] != "prerelease" || got["check_enabled"] != false {
			t.Fatalf("saved %v", got)
		}
		st := owner.do("POST", "/api/system/updates/check", nil).want(t, 200, "check").data()
		if avail, _ := st["available"].(map[string]any); avail["version"] != "9.11.0-rc.1" || st["check_enabled"] != false {
			t.Fatalf("prerelease channel: %v", st)
		}
		if auditCount(t, db, "settings.updates_changed") != 1 {
			t.Fatal("no audit entry")
		}
	})
}

// testBundle is an appliance bundle of version, signed with the test key.
func testBundle(t *testing.T, version string) []byte {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "install"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "install", "neopbx.sh"), []byte("#!/bin/bash\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	m := updater.BundleManifestData{Version: version, Arch: runtime.GOARCH, CreatedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)}
	if err := updater.WriteBundle(&b, dir, m, updatertest.TestKey()); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// On the VM image an update file is checked before the server keeps it
// and becomes a request for the root unit; Go back is there only after an
// install of the running version. Both need a step-up.
func TestTheVMImageTakesAnUpdateFileAndGoesBack(t *testing.T) {
	trustTestKey(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		data := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_INSTALL_KIND": "appliance", "NEOPBX_DATA_DIR": data, "NEOPBX_UPDATE_CHECK": "off"})
		owner := s.setup()
		st := owner.do("GET", "/api/system/updates", nil).want(t, 200, "status").data()
		if st["install_kind"] != "appliance" || st["can_upload"] != true || st["previous_version"] != "" || st["progress"] != nil {
			t.Fatalf("status: %v", st)
		}
		owner.headers = map[string]string{"Content-Type": "application/x-tar"}
		if a := owner.do("POST", "/api/system/updates/upload", testBundle(t, "9.10.0")); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("upload without a step-up: %d %s", a.status, a.raw)
		}
		owner.headers = nil
		if a := owner.do("POST", "/api/system/updates/go-back", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("go back without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		owner.headers = map[string]string{"Content-Type": "application/x-tar"}
		if a := owner.do("POST", "/api/system/updates/upload", []byte("not a bundle")); a.status != 422 || a.code() != "update_bad_file" {
			t.Fatalf("a file that is no bundle: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/system/updates/upload", testBundle(t, "9.9.9")); a.status != 409 || a.code() != "update_none" {
			t.Fatalf("the running version: %d %s", a.status, a.raw)
		}
		st = owner.do("POST", "/api/system/updates/upload", testBundle(t, "9.10.0")).want(t, 202, "upload").data()
		if st["state"] != "requested" || st["requested_version"] != "9.10.0" {
			t.Fatalf("after the upload: %v", st)
		}
		req, err := updater.ReadRequest(data)
		if err != nil || req.Version != "9.10.0" || req.File != updater.BundleName("9.10.0", runtime.GOARCH) {
			t.Fatalf("request %+v, %v", req, err)
		}
		if _, err := os.Stat(filepath.Join(updater.UploadDir(data), req.File)); err != nil {
			t.Fatalf("the upload: %v", err)
		}
		owner.do("DELETE", "/api/system/updates/request", nil).want(t, 200, "cancel")

		if a := owner.do("POST", "/api/system/updates/go-back", nil); a.status != 409 || a.code() != "update_no_previous" {
			t.Fatalf("go back without an install: %d %s", a.status, a.raw)
		}
		if err := updater.WriteResult(data, updater.Result{From: "9.8.0", To: "9.9.9", Outcome: updater.OutcomeInstalled, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if st := owner.do("GET", "/api/system/updates", nil).data(); st["previous_version"] != "9.8.0" {
			t.Fatalf("previous version: %v", st)
		}
		owner.do("POST", "/api/system/updates/go-back", nil).want(t, 202, "go back")
		if req, err := updater.ReadRequest(data); err != nil || req.Action != updater.ActionGoBack || req.Version != "9.8.0" {
			t.Fatalf("go back request %+v, %v", req, err)
		}
		if n := auditCount(t, db, "update.uploaded") + auditCount(t, db, "update.go_back_requested"); n != 2 {
			t.Fatalf("audit entries: %d", n)
		}
		// The root unit's progress shows, also after a restart of the server
		owner.do("DELETE", "/api/system/updates/request", nil).want(t, 200, "cancel go back")
		if err := updater.WriteProgress(data, updater.Progress{Action: "install", Version: "9.10.0", Step: updater.StepBackup, StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		st = owner.do("GET", "/api/system/updates", nil).data()
		p, _ := st["progress"].(map[string]any)
		if st["state"] != "installing" || p["step"] != "backup" || p["version"] != "9.10.0" || st["can_upload"] != false {
			t.Fatalf("status while installing: %v", st)
		}
		if a := owner.do("POST", "/api/system/updates/upload", testBundle(t, "9.10.0")); a.status != 409 || a.code() != "update_busy" {
			t.Fatalf("upload while installing: %d %s", a.status, a.raw)
		}
	})
}

// Only the VM image takes update files.
func TestANativeInstallTakesNoUpdateFile(t *testing.T) {
	trustTestKey(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		data := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_INSTALL_KIND": "native", "NEOPBX_UPDATE_CHECK": "off", "NEOPBX_DATA_DIR": data})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		owner.headers = map[string]string{"Content-Type": "application/x-tar"}
		if a := owner.do("POST", "/api/system/updates/upload", testBundle(t, "9.10.0")); a.status != 409 || a.code() != "update_by_manager" {
			t.Fatalf("upload: %d %s", a.status, a.raw)
		}
		if _, err := os.Stat(updater.UploadDir(data)); !os.IsNotExist(err) {
			t.Fatalf("the server kept the file: %v", err)
		}
		if a := owner.do("POST", "/api/system/updates/go-back", nil); a.status != 409 || a.code() != "update_by_manager" {
			t.Fatalf("go back: %d %s", a.status, a.raw)
		}
	})
}

// The page may be left or loaded again while the server asks for the
// release: the install goes on.
func TestAnInstallGoesOnWithoutThePageThatStartedIt(t *testing.T) {
	trustTestKey(t)
	src := updatertest.New(t)
	src.Add("9.10.0", "", false, updatertest.Script("9.10.0", "", 0))
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leave()
		src.Config.Handler.ServeHTTP(w, r)
	}))
	defer source.Close()
	data := t.TempDir()
	s := newServer(t, storetest.Migrated(t), map[string]string{"NEOPBX_UPDATE_SOURCE": source.URL + "/repos/neo-stk/neopbx",
		"NEOPBX_INSTALL_KIND": "native", "NEOPBX_DATA_DIR": data})
	owner := s.setup()
	owner.stepUp(ownerPassword)
	owner.ctx = ctx
	a := owner.do("POST", "/api/system/updates/install", nil)
	if ctx.Err() == nil {
		t.Fatal("the page was not left")
	}
	if req, err := updater.ReadRequest(data); err != nil || req.Version != "9.10.0" {
		t.Fatalf("request %+v, %v, answer %d %s", req, err, a.status, a.raw)
	}
}
