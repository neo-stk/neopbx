package console

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	iclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
	"github.com/neodeskapp/neopbx/neopbx-server/storage"
	"github.com/neodeskapp/neopbx/neopbx-server/updater/updatertest"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

func homeAttentionMap(t *testing.T, data map[string]any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	list, ok := data["attention"].([]any)
	if !ok {
		t.Fatalf("attention is not an array: %#v", data["attention"])
	}
	for _, raw := range list {
		item := raw.(map[string]any)
		out[item["kind"].(string)] = item
	}
	return out
}

func homeStepMap(t *testing.T, data map[string]any) map[string]map[string]any {
	t.Helper()
	setup := data["setup"].(map[string]any)
	out := map[string]map[string]any{}
	for _, raw := range setup["steps"].([]any) {
		step := raw.(map[string]any)
		out[step["key"].(string)] = step
	}
	return out
}

func setHealthyDisks(t *testing.T) {
	t.Helper()
	old := overview.HomeDisks
	overview.HomeDisks = func(*config.Config, storage.Thresholds) []storage.Disk {
		return []storage.Disk{{Path: "/var/lib/neopbx", TotalBytes: 100 << 30, FreeBytes: 60 << 30, FreePercent: 60, State: storage.StateOK}}
	}
	t.Cleanup(func() { overview.HomeDisks = old })
}

func TestHomeSetupGuideProgressesFromServerState(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, hub := newHomeServerWithLines(t, db)
		schema := newSchemaCheck(t)
		owner := s.setup()
		deptID := firstDepartment(t, owner)

		// Brand-new system: 0 of 4 steps done, mode = setup.
		h := owner.do("GET", "/api/console/home", nil).want(t, 200, "fresh").data()
		schema.want(h, "ConsoleHome")
		if h["mode"] != overview.HomeModeSetup {
			t.Fatalf("fresh mode = %v, want setup", h["mode"])
		}
		// The guide's heading names the company the first run asked for,
		// which became the default department, not the server's name (#833)
		if h["company"] != "Head office" || h["server_name"] != "NeoPBX" {
			t.Fatalf("the heading's names: company %v, server %v", h["company"], h["server_name"])
		}
		setup := h["setup"].(map[string]any)
		if setup["done"] != float64(0) || setup["count"] != float64(4) {
			t.Fatalf("fresh setup = %v", setup)
		}

		// Step 1: connect an enabled line; a line that is off connects nothing.
		trunkID := owner.do("POST", "/api/trunks", map[string]any{
			"name": "Main line", "template_id": "generic", "transport": "udp", "enabled": false,
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10"},
		}).want(t, 201, "trunk").data()["id"].(string)
		h = owner.do("GET", "/api/console/home", nil).want(t, 200, "line off").data()
		if homeStepMap(t, h)["connect_line"]["done"].(bool) {
			t.Fatalf("a line that is off counts as connected: %v", h["setup"])
		}
		owner.do("PATCH", "/api/trunks/"+trunkID, map[string]any{"enabled": true}).want(t, 200, "line on")
		// A line that is only switched on is not connected yet (#833)
		h = owner.do("GET", "/api/console/home", nil).want(t, 200, "line on, not up").data()
		if homeStepMap(t, h)["connect_line"]["done"].(bool) {
			t.Fatalf("a line that is not up counts as connected: %v", h["setup"])
		}
		hub.TrunksRegistered(map[string]live.Registration{"trk-" + trunkID: {Status: "Registered"}})
		if err := hub.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
		h = owner.do("GET", "/api/console/home", nil).want(t, 200, "after line").data()
		if h["mode"] != overview.HomeModeSetup {
			t.Fatalf("after line mode = %v, want setup", h["mode"])
		}
		steps := homeStepMap(t, h)
		if !steps["connect_line"]["done"].(bool) || steps["add_numbers"]["done"].(bool) {
			t.Fatalf("after line steps = %v", steps)
		}

		// Step 2: add a number (DID) without a destination yet.
		didID := owner.do("POST", "/api/dids", map[string]any{
			"number": "+493023125100", "trunk_id": trunkID, "department_id": deptID, "name": "Main number",
		}).want(t, 201, "did").data()["id"].(string)
		h = owner.do("GET", "/api/console/home", nil).want(t, 200, "after did").data()
		if h["setup"].(map[string]any)["done"] != float64(2) || h["mode"] != overview.HomeModeSetup {
			t.Fatalf("after did = %v", h["setup"])
		}

		// Step 3: add a person's extension.
		extID := owner.do("POST", "/api/extensions", map[string]any{
			"number": "200", "name": "Olivia", "department_id": deptID,
		}).want(t, 201, "ext").data()["id"].(string)
		h = owner.do("GET", "/api/console/home", nil).want(t, 200, "after ext").data()
		if h["setup"].(map[string]any)["done"] != float64(3) || h["mode"] != overview.HomeModeSetup {
			t.Fatalf("after ext = %v", h["setup"])
		}

		// Step 4: decide what happens to incoming calls on the DID.
		owner.do("PATCH", "/api/dids/"+didID, map[string]any{
			"destination": map[string]any{"kind": "extension", "id": extID},
		}).want(t, 200, "route did")
		h = owner.do("GET", "/api/console/home", nil).want(t, 200, "after route").data()
		if h["setup"].(map[string]any)["done"] != float64(4) || h["mode"] != overview.HomeModeRunning {
			t.Fatalf("after route: mode=%v setup=%v", h["mode"], h["setup"])
		}

		// The step reads the number's path (GET /api/incoming-paths): on a
		// line that is off the number refuses its calls, so nothing is decided.
		owner.do("PATCH", "/api/trunks/"+trunkID, map[string]any{"enabled": false}).want(t, 200, "line off")
		paths := owner.do("GET", "/api/incoming-paths", nil).want(t, 200, "paths").items()
		open := paths[0].(map[string]any)["open"].([]any)[0].(map[string]any)
		if open["kind"] != "refuse" || open["reason"] != "line_off" {
			t.Fatalf("path with the line off = %v", open)
		}
		h = owner.do("GET", "/api/console/home", nil).want(t, 200, "line off").data()
		if homeStepMap(t, h)["route_calls"]["done"].(bool) {
			t.Fatalf("route_calls done while the number refuses its calls: %v", h["setup"])
		}
	})
}

func TestHomePermissionsDepartmentsAndMultiCompanyIsolation(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newConnectedHomeServer(t, db)
		owner := s.setup()
		owner.stepUp(ownerPassword)

		salesID := s.department(owner, "Sales")
		supportID := s.department(owner, "Support")

		// Accounts in two departments.
		s.addUser(owner, "sales_mgr", salesID, "manager")
		s.addUser(owner, "support_mgr", supportID, "manager")
		salesUserID := s.addUser(owner, "sales_rep", salesID, "user")
		supportUserID := s.addUser(owner, "support_rep", supportID, "user")
		s.addUser(owner, "plain_user", salesID, "user")

		// Custom role with ONLY account.view (in Admin area, cannot see lines, devices, voicemail, backups, settings, audit).
		owner.do("POST", "/api/roles", map[string]any{
			"key": "accounts_only", "name": "Accounts only", "base_role": "manager",
			"permissions": []string{"account.view"},
		}).want(t, 201, "custom role")
		s.addUser(owner, "acct_admin", salesID, "accounts_only")

		// Pure supervisor custom role (Supervisor area only, no Admin area entries).
		owner.do("POST", "/api/roles", map[string]any{
			"key": "pure_sup", "name": "Pure supervisor", "base_role": "user",
			"permissions": []string{"call.view"},
		}).want(t, 201, "sup role")
		s.addUser(owner, "sup_only", salesID, "pure_sup")

		// Sales gets a disabled trunk, an extension with no device, a DID with routing, and a full voicemail box.
		salesTrunkID := owner.do("POST", "/api/trunks", map[string]any{
			"name": "Sales line", "template_id": "generic", "transport": "udp", "enabled": false,
			"settings": map[string]any{"mode": "address", "host": "192.0.2.11"},
		}).want(t, 201, "sales trunk").data()["id"].(string)
		owner.do("PUT", "/api/trunks/"+salesTrunkID+"/departments", map[string]any{
			"departments": []map[string]any{{"department_id": salesID}},
		}).want(t, 200, "assign sales trunk")
		// Unassigned trunk (visible to department admins in single-company mode, hidden in multi-company mode).
		owner.do("POST", "/api/trunks", map[string]any{
			"name": "Shared carrier", "template_id": "generic", "transport": "udp", "enabled": false,
			"settings": map[string]any{"mode": "address", "host": "192.0.2.12"},
		}).want(t, 201, "shared trunk")

		salesExtID := owner.do("POST", "/api/extensions", map[string]any{
			"number": "401", "name": "Sales Rep", "department_id": salesID, "account_id": salesUserID,
		}).want(t, 201, "sales ext").data()["id"].(string)
		owner.do("POST", "/api/dids", map[string]any{
			"number": "+493023125401", "trunk_id": salesTrunkID, "department_id": salesID,
			"destination": map[string]any{"kind": "extension", "id": salesExtID},
		}).want(t, 201, "sales did")

		// Support gets an unreachable person (device offline) and no DID/routing yet.
		supportExtID := owner.do("POST", "/api/extensions", map[string]any{
			"number": "301", "name": "Support Rep", "department_id": supportID, "account_id": supportUserID,
		}).want(t, 201, "support ext").data()["id"].(string)
		owner.do("POST", "/api/devices", map[string]any{
			"extension_id": supportExtID, "name": "Support desk", "kind": "desk_phone",
		}).want(t, 201, "support dev")

		// Fill a voicemail box in Sales only (max_messages = 1, 1 message).
		ctx := context.Background()
		vmBox, err := voicemail.EnsureBoxes(ctx, db, voicemail.DeliveryNotify, s.clock.Now())
		if err != nil || !vmBox {
			t.Fatalf("ensure boxes: %v %v", vmBox, err)
		}
		var salesBoxID int64
		if err := db.QueryRow(ctx, `SELECT id FROM voicemail_boxes WHERE extension_id = ?`, salesExtID).Scan(&salesBoxID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `UPDATE voicemail_boxes SET max_messages = 1 WHERE id = ?`, salesBoxID); err != nil {
			t.Fatal(err)
		}
		nowVal := store.TimeValue(s.clock.Now())
		if _, err := db.Exec(ctx, `INSERT INTO voicemail_messages (box_id, call_id, caller_number, caller_name, received_at, duration_ms, size_bytes, file)
			VALUES (?, 'c-1', '+493023125999', 'Caller', ?, 10000, 1024, 'v.wav')`, salesBoxID, nowVal); err != nil {
			t.Fatal(err)
		}

		// Record a failed backup and a Sales-only audit entry.
		failedOp, _ := json.Marshal(backup.Operation{Kind: "backup", Trigger: "schedule", State: "failed", ErrorCode: "backup_upload_failed", FinishedAt: s.clock.Now()})
		if err := db.SetConfig(ctx, "backup.last_operation", string(failedOp)); err != nil {
			t.Fatal(err)
		}
		salesDeptInt := parseInt64(t, salesID)
		supportDeptInt := parseInt64(t, supportID)
		if err := auditlog.Write(ctx, db, auditlog.Actor{Name: "sales_mgr"}, auditlog.Entry{
			Action: "phonebook.created", TargetType: "phonebook", TargetID: "1", DepartmentID: salesDeptInt,
			Details: map[string]any{"name": "Sales secret contact"},
		}); err != nil {
			t.Fatal(err)
		}
		if err := auditlog.Write(ctx, db, auditlog.Actor{Name: "support_mgr"}, auditlog.Entry{
			Action: "phonebook.created", TargetType: "phonebook", TargetID: "2", DepartmentID: supportDeptInt,
			Details: map[string]any{"name": "Support secret contact"},
		}); err != nil {
			t.Fatal(err)
		}

		// Signed-out -> 401.
		s.client("192.0.2.50").do("GET", "/api/console/home", nil).want(t, 401, "signed out")

		// Plain user and pure supervisor -> 403.
		s.login("plain_user", "plain_user-password", "192.0.2.51").do("GET", "/api/console/home", nil).want(t, 403, "plain user")
		s.login("sup_only", "sup_only-password", "192.0.2.52").do("GET", "/api/console/home", nil).want(t, 403, "pure supervisor")

		// Accounts-only admin learns nothing about lines, people devices, voicemail, backups, server settings, or audit.
		acctClient := s.login("acct_admin", "acct_admin-password", "192.0.2.53")
		ah := acctClient.do("GET", "/api/console/home", nil).want(t, 200, "acct admin").data()
		if len(ah["attention"].([]any)) != 0 {
			t.Fatalf("accounts-only admin saw attention items: %v", ah["attention"])
		}
		aFigs := ah["figures"].(map[string]any)
		if aFigs["people"] != nil || aFigs["lines"] != nil || aFigs["live_calls"] != nil || aFigs["version"] != nil {
			t.Fatalf("accounts-only admin saw figures: %v", aFigs)
		}
		if ah["recent_activity"] != nil {
			t.Fatalf("accounts-only admin saw audit activity: %v", ah["recent_activity"])
		}
		aSteps := homeStepMap(t, ah)
		if len(aSteps) != 1 || aSteps["add_people"] == nil {
			t.Fatalf("accounts-only admin steps = %v", aSteps)
		}

		// Sales manager sees ONLY Sales data (never Support, never backup/server alerts).
		salesMgr := s.login("sales_mgr", "sales_mgr-password", "192.0.2.54")
		sh := salesMgr.do("GET", "/api/console/home", nil).want(t, 200, "sales mgr").data()
		sAtt := homeAttentionMap(t, sh)
		if sAtt[overview.AttentionBackupFailed] != nil || sAtt[overview.AttentionPhoneEngineOff] != nil {
			t.Fatalf("sales mgr leaked system alerts: %v", sAtt)
		}
		if sAtt[overview.AttentionVoicemailFull] == nil || sAtt[overview.AttentionPeopleUnreachable] == nil {
			t.Fatalf("sales mgr missing own alerts: %v", sAtt)
		}
		if got := sAtt[overview.AttentionPeopleUnreachable]["details"].(map[string]any); got["no_device"] != "1" || got["offline"] != "0" {
			t.Fatalf("sales mgr people alert leaked support: %v", got)
		}
		if sh["figures"].(map[string]any)["people"].(map[string]any)["count"] != float64(1) {
			t.Fatalf("sales mgr people total = %v", sh["figures"])
		}
		if sh["figures"].(map[string]any)["version"] != nil {
			t.Fatalf("sales mgr saw version figure: %v", sh["figures"])
		}
		// Single-company mode: Sales sees Sales line + unassigned Shared carrier (2 trunks).
		if sh["figures"].(map[string]any)["lines"].(map[string]any)["count"] != float64(2) {
			t.Fatalf("single-company sales lines = %v", sh["figures"].(map[string]any)["lines"])
		}
		for _, raw := range sh["recent_activity"].([]any) {
			if raw.(map[string]any)["summary"] == "Support secret contact" {
				t.Fatalf("sales mgr leaked support audit entry: %v", raw)
			}
		}

		// Support manager sees ONLY Support data (never Sales voicemail full, never Sales line, never Sales audit).
		supportMgr := s.login("support_mgr", "support_mgr-password", "192.0.2.55")
		suph := supportMgr.do("GET", "/api/console/home", nil).want(t, 200, "support mgr").data()
		supAtt := homeAttentionMap(t, suph)
		if supAtt[overview.AttentionVoicemailFull] != nil {
			t.Fatalf("support mgr leaked sales voicemail alert: %v", supAtt)
		}
		if got := supAtt[overview.AttentionPeopleUnreachable]["details"].(map[string]any); got["offline"] != "1" || got["no_device"] != "0" {
			t.Fatalf("support mgr people alert leaked sales: %v", got)
		}
		if suph["mode"] != overview.HomeModeSetup {
			t.Fatalf("support mgr should see setup mode (no DID/routing in Support), got %v", suph["mode"])
		}
		for _, raw := range suph["recent_activity"].([]any) {
			if raw.(map[string]any)["summary"] == "Sales secret contact" {
				t.Fatalf("support mgr leaked sales audit entry: %v", raw)
			}
		}

		// Switch on multi-company mode: unassigned trunk disappears from both companies!
		if err := db.SetConfig(ctx, access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		schema := newSchemaCheck(t)
		shMulti := salesMgr.do("GET", "/api/console/home", nil).want(t, 200, "sales multi").data()
		schema.want(shMulti, "ConsoleHome")
		if shMulti["figures"].(map[string]any)["lines"].(map[string]any)["count"] != float64(1) {
			t.Fatalf("multi-company sales saw unassigned trunk: %v", shMulti["figures"].(map[string]any)["lines"])
		}
		supMulti := supportMgr.do("GET", "/api/console/home", nil).want(t, 200, "support multi").data()
		if supMulti["figures"].(map[string]any)["lines"].(map[string]any)["count"] != float64(0) {
			t.Fatalf("multi-company support saw unassigned/sales trunk: %v", supMulti["figures"].(map[string]any)["lines"])
		}
		supMultiAtt := homeAttentionMap(t, supMulti)
		if supMultiAtt[overview.AttentionLinesDown] != nil {
			t.Fatalf("multi-company support saw lines_down for another company's trunk: %v", supMultiAtt)
		}
	})
}

func TestHomeDetectsAllNineAttentionConditionsAndClearsThem(t *testing.T) {
	trustTestKey(t)
	src := updatertest.New(t)
	src.Add("9.10.0", "", false, updatertest.Script("9.10.0", "", 0))

	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		diskState := storage.StateLow
		diskFree := 10
		oldDisks := overview.HomeDisks
		overview.HomeDisks = func(*config.Config, storage.Thresholds) []storage.Disk {
			return []storage.Disk{{Path: "/var/lib/neopbx", TotalBytes: 100 << 30, FreeBytes: int64(diskFree) << 30, FreePercent: diskFree, State: diskState}}
		}
		t.Cleanup(func() { overview.HomeDisks = oldDisks })

		// Build server with a real live.Hub and disconnected pbx.Service so we can test phone engine down and trunk down.
		var hub *live.Hub
		var certMgr *certs.Manager
		schema := newSchemaCheck(t)
		s := newServerWith(t, db, map[string]string{
			"NEOPBX_UPDATE_SOURCE": src.URL + "/repos/neo-stk/neopbx",
			"NEOPBX_INSTALL_KIND":  "native",
		}, func(o *Options) {
			hub = live.NewHub(live.Options{Bus: o.Bus, Now: o.Now})
			hubCtx, cancelHub := context.WithCancel(context.Background())
			go hub.Run(hubCtx)
			t.Cleanup(cancelHub)
			o.Live = hub
			svc, err := pbx.New(pbx.Options{
				ConfigDir: t.TempDir(),
				Source:    emptyPBXSource{},
				Control:   &pbxControl{down: true},
				Link:      &disconnectedPBXLink{Fake: fake.New(iclock.Real(), fake.Options{}), out: make(chan asterisk.Event, 4)},
			})
			if err != nil {
				t.Fatal(err)
			}
			svc.Start(context.Background())
			t.Cleanup(svc.Stop)
			o.PBX = svc
			m, err := certs.NewManager(certs.Options{
				DataDir: o.Config.DataDir,
				Clock:   testClock{Clock: iclock.Real(), c: o.Now},
				Load:    func(context.Context) (certs.Settings, error) { return o.Config.CertSettings(), nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := m.Load(context.Background()); err != nil {
				t.Fatal(err)
			}
			certMgr = m
			o.Certs = m
		})
		_ = certMgr
		owner := s.setup()
		owner.stepUp(ownerPassword)
		deptID := firstDepartment(t, owner)

		// 1. Trigger update_ready via /api/system/updates/check.
		owner.do("POST", "/api/system/updates/check", nil).want(t, 200, "check updates")

		// 2. Enabled trunk that reports down on live hub + disabled trunk.
		upTrunkID := owner.do("POST", "/api/trunks", map[string]any{
			"name": "Primary carrier", "template_id": "generic", "transport": "udp", "enabled": true,
			"settings": map[string]any{"mode": "address", "host": "192.0.2.20"},
		}).want(t, 201, "primary trunk").data()["id"].(string)
		owner.do("POST", "/api/trunks", map[string]any{
			"name": "Backup carrier", "template_id": "generic", "transport": "udp", "enabled": false,
			"settings": map[string]any{"mode": "address", "host": "192.0.2.21"},
		}).want(t, 201, "backup trunk")
		hub.TrunksRegistered(map[string]live.Registration{
			"trk-" + upTrunkID: {Status: "Rejected"},
		})
		if err := hub.Sync(ctx); err != nil {
			t.Fatal(err)
		}

		// 3. People unreachable: one with no device, one with offline device.
		u1 := s.addUser(owner, "alice", deptID, "user")
		u2 := s.addUser(owner, "bob", deptID, "user")
		owner.do("POST", "/api/extensions", map[string]any{
			"number": "201", "name": "Alice", "department_id": deptID, "account_id": u1,
		}).want(t, 201, "alice ext")
		ext2 := owner.do("POST", "/api/extensions", map[string]any{
			"number": "202", "name": "Bob", "department_id": deptID, "account_id": u2,
		}).want(t, 201, "bob ext").data()["id"].(string)
		owner.do("POST", "/api/devices", map[string]any{
			"extension_id": ext2, "name": "Bob phone", "kind": "desk_phone",
		}).want(t, 201, "bob dev")

		// 4. Voicemail nearly full (4 of 5 = 80%).
		if _, err := voicemail.EnsureBoxes(ctx, db, voicemail.DeliveryNotify, s.clock.Now()); err != nil {
			t.Fatal(err)
		}
		var bobBoxID int64
		if err := db.QueryRow(ctx, `SELECT id FROM voicemail_boxes WHERE extension_id = ?`, ext2).Scan(&bobBoxID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `UPDATE voicemail_boxes SET max_messages = 5 WHERE id = ?`, bobBoxID); err != nil {
			t.Fatal(err)
		}
		nowVal := store.TimeValue(s.clock.Now())
		for i := 0; i < 4; i++ {
			if _, err := db.Exec(ctx, `INSERT INTO voicemail_messages (box_id, call_id, caller_number, caller_name, received_at, duration_ms, size_bytes, file)
				VALUES (?, ?, '+493023125999', 'Caller', ?, 5000, 512, 'm.wav')`, bobBoxID, "vm-"+string(rune('a'+i)), nowVal); err != nil {
				t.Fatal(err)
			}
		}

		// 5. Overdue daily backup schedule (updated 30 hours ago, no recent backup).
		sch, _ := json.Marshal(backup.Schedule{Enabled: true, Frequency: backup.Daily, Time: "02:30", KeepCount: 7, KeepDays: 30})
		oldTime := store.TimeValue(s.clock.Now().Add(-30 * time.Hour))
		if _, err := db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES ('backup.schedule', ?, ?)`, string(sch), oldTime); err != nil {
			t.Fatal(err)
		}

		// 6. Mail failing in outbox.
		if _, err := db.Exec(ctx, `INSERT INTO mail_queue (kind, recipient, subject, status, attempts, next_attempt_at, last_error, created_at, updated_at)
			VALUES ('test', 'owner@example.com', 'Test', 'failed', 8, ?, 'connection refused', ?, ?)`, nowVal, nowVal, nowVal); err != nil {
			t.Fatal(err)
		}

		// 7. Certificate expiring soon (advance clock to 10 days before NotAfter; sign in again as the clock moved past session lifetime).
		certStatus := certMgr.Status()
		if certStatus.Active == nil {
			t.Fatal("expected active self-signed cert")
		}
		s.clock.Add(certStatus.Active.NotAfter.Sub(s.clock.Now()) - 10*24*time.Hour)
		owner = s.login("olivia", ownerPassword, "192.0.2.10")
		// Refresh mail failure updated_at so it's still within 7 days of moved clock.
		freshVal := store.TimeValue(s.clock.Now().Add(-1 * time.Hour))
		if _, err := db.Exec(ctx, `UPDATE mail_queue SET updated_at = ?`, freshVal); err != nil {
			t.Fatal(err)
		}

		h := owner.do("GET", "/api/console/home", nil).want(t, 200, "all alerts").data()
		schema.want(h, "ConsoleHome")
		att := homeAttentionMap(t, h)
		for _, wantKind := range []string{
			overview.AttentionPhoneEngineDown,
			overview.AttentionPeopleUnreachable,
			overview.AttentionVoicemailFull,
			overview.AttentionBackupOverdue,
			overview.AttentionUpdateReady,
			overview.AttentionCertificateExpiring,
			overview.AttentionDiskLow,
			overview.AttentionMailFailing,
		} {
			if att[wantKind] == nil {
				t.Errorf("missing attention item %q; got %v", wantKind, att)
			}
		}
		if att["lines_off"] != nil {
			t.Errorf("switched-off trunk must not raise an attention alarm: %v", att["lines_off"])
		}
		if gotLines := h["figures"].(map[string]any)["lines"].(map[string]any); gotLines["count"] != float64(2) || gotLines["registered"] != float64(0) {
			t.Errorf("lines figure should count both enabled and switched-off trunks: %v", gotLines)
		}
		if diskDet := att[overview.AttentionDiskLow]["details"].(map[string]any); diskDet["path"] != nil || diskDet["free_bytes"] == nil || diskDet["total_bytes"] == nil {
			t.Errorf("disk details should include bytes without exposing server path: %v", diskDet)
		}
		// Critical outages come before warnings, and telephony outages precede background items.
		rawAtt := h["attention"].([]any)
		if firstKind := rawAtt[0].(map[string]any)["kind"]; firstKind != overview.AttentionPhoneEngineDown {
			t.Errorf("first critical item = %v, want phone_engine_down", firstKind)
		}
		// While the phone engine is not connected a line's state is not
		// known (package lines): the engine's item says it, no line is
		// called down on an old registration. TestHomeNamesALineThatIsDown
		// covers lines_down with a connected engine.
		if att[overview.AttentionLinesDown] != nil {
			t.Errorf("a line called down while the phone engine is not connected: %v", att[overview.AttentionLinesDown])
		}
		if att[overview.AttentionPhoneEngineDown]["severity"] != overview.SeverityCritical {
			t.Errorf("phone engine down severity = %v", att[overview.AttentionPhoneEngineDown])
		}
		if att[overview.AttentionVoicemailFull]["severity"] != overview.SeverityWarning {
			t.Errorf("nearly full voicemail severity = %v", att[overview.AttentionVoicemailFull])
		}
		if h["figures"].(map[string]any)["version"].(map[string]any)["available"] != "9.10.0" {
			t.Errorf("version available = %v", h["figures"].(map[string]any)["version"])
		}

		// Escalate disk to full, certificate to expired, backup to failed, and clear mail by recording a newer sent mail.
		diskState, diskFree = storage.StateFull, 2
		s.clock.Add(15 * 24 * time.Hour)
		owner = s.login("olivia", ownerPassword, "192.0.2.10")
		failedOp, _ := json.Marshal(backup.Operation{Kind: "backup", Trigger: "schedule", State: "failed", ErrorCode: "backup_upload_failed", FinishedAt: s.clock.Now()})
		if err := db.SetConfig(ctx, "backup.last_operation", string(failedOp)); err != nil {
			t.Fatal(err)
		}
		sentAt := store.TimeValue(s.clock.Now())
		if _, err := db.Exec(ctx, `INSERT INTO mail_queue (kind, recipient, subject, status, attempts, next_attempt_at, last_error, created_at, sent_at, updated_at)
			VALUES ('test', 'owner@example.com', 'Recovered', 'sent', 1, ?, '', ?, ?, ?)`, sentAt, sentAt, sentAt, sentAt); err != nil {
			t.Fatal(err)
		}

		h2 := owner.do("GET", "/api/console/home", nil).want(t, 200, "escalated").data()
		schema.want(h2, "ConsoleHome")
		att2 := homeAttentionMap(t, h2)
		if att2[overview.AttentionDiskFull] == nil || att2[overview.AttentionDiskLow] != nil {
			t.Errorf("expected disk_full, got %v", att2)
		}
		if att2[overview.AttentionCertificateExpired] == nil || att2[overview.AttentionCertificateExpiring] != nil {
			t.Errorf("expected certificate_expired, got %v", att2)
		}
		if att2[overview.AttentionBackupFailed] == nil || att2[overview.AttentionBackupOverdue] != nil {
			t.Errorf("expected backup_failed replacing overdue, got %v", att2)
		}
		if att2[overview.AttentionMailFailing] != nil {
			t.Errorf("mail_failing should clear after newer sent mail, got %v", att2[overview.AttentionMailFailing])
		}

		// Switching the down trunk off intentionally clears lines_down without raising a switched-off alarm.
		owner.do("PATCH", "/api/trunks/"+upTrunkID, map[string]any{"enabled": false}).want(t, 200, "disable down trunk")
		h3 := owner.do("GET", "/api/console/home", nil).want(t, 200, "after disabling trunk").data()
		att3 := homeAttentionMap(t, h3)
		if att3[overview.AttentionLinesDown] != nil || att3["lines_off"] != nil {
			t.Errorf("disabling trunk should clear lines_down cleanly, got %v", att3)
		}
	})
}

func TestHomeRestrictedImpersonationPanelSectionsAndNameLeaks(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s := newServer(t, db, nil)
		schema := newSchemaCheck(t)
		owner := s.setup()
		owner.stepUp(ownerPassword)

		salesID := s.department(owner, "Sales")
		supportID := s.department(owner, "Support")
		salesMgrID := s.addUser(owner, "sales_mgr", salesID, "manager")
		plainID := s.addUser(owner, "plain_user", salesID, "user")
		outsiderID := s.addUser(owner, "hidden_exec", salesID, "user")
		if _, err := db.Exec(ctx, `UPDATE accounts SET first_name = 'Olivia', last_name = 'SecretOwner' WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `UPDATE accounts SET first_name = 'Hidden', last_name = 'Executive' WHERE id = ?`, outsiderID); err != nil {
			t.Fatal(err)
		}

		// Extension in Sales assigned to an account later moved to Support (outside sales_mgr's account.view memberships).
		owner.do("POST", "/api/extensions", map[string]any{
			"number": "455", "name": "Desk 455", "department_id": salesID, "account_id": outsiderID,
		}).want(t, 201, "cross-dept ext")
		if _, err := db.Exec(ctx, `UPDATE memberships SET department_id = ? WHERE account_id = ?`, parseInt64(t, supportID), outsiderID); err != nil {
			t.Fatal(err)
		}

		// Audit entry in Sales performed by olivia (who has no membership in Sales).
		var ownerID int64
		if err := db.QueryRow(ctx, `SELECT id FROM accounts WHERE username = 'olivia'`).Scan(&ownerID); err != nil {
			t.Fatal(err)
		}
		salesDeptInt := parseInt64(t, salesID)
		if err := auditlog.Write(ctx, db, auditlog.Actor{ID: ownerID, Name: "olivia"}, auditlog.Entry{
			Action: "schedule.updated", TargetType: "schedule", TargetID: "1", DepartmentID: salesDeptInt,
			Details: map[string]any{"name": "Sales hours"},
		}); err != nil {
			t.Fatal(err)
		}
		// Four noisy queue login/break rows and three consecutive identical admin rows.
		sys := auditlog.Actor{Via: auditlog.ViaSystem}
		for _, act := range []string{"queue.agent_logged_in", "queue.agent_logged_out", "queue.break_started", "queue.break_ended", "auth.sign_in_failed"} {
			if err := auditlog.Write(ctx, db, sys, auditlog.Entry{
				Action: act, TargetType: "queue", TargetID: "1", DepartmentID: salesDeptInt,
			}); err != nil {
				t.Fatal(err)
			}
		}
		for i := 0; i < 3; i++ {
			if err := auditlog.Write(ctx, db, auditlog.Actor{Name: "sales_mgr"}, auditlog.Entry{
				Action: "ring_group.updated", TargetType: "ring_group", TargetID: "1", DepartmentID: salesDeptInt,
				Details: map[string]any{"name": "Sales ring"},
			}); err != nil {
				t.Fatal(err)
			}
		}

		// Sales manager must NOT learn Hidden Executive's name or Olivia SecretOwner's full name.
		salesMgr := s.login("sales_mgr", "sales_mgr-password", "192.0.2.60")
		sh := salesMgr.do("GET", "/api/console/home", nil).want(t, 200, "sales home").data()
		schema.want(sh, "ConsoleHome")
		rawJSON, _ := json.Marshal(sh)
		if strings.Contains(string(rawJSON), "Hidden Executive") || strings.Contains(string(rawJSON), "SecretOwner") {
			t.Fatalf("leaked out-of-scope account full name to department manager: %s", rawJSON)
		}
		acts := sh["recent_activity"].([]any)
		ringCount := 0
		for _, raw := range acts {
			a := raw.(map[string]any)
			actName := a["action"].(string)
			if strings.HasPrefix(actName, "queue.agent_") || strings.HasPrefix(actName, "queue.break_") || actName == "auth.sign_in_failed" {
				t.Fatalf("queue shift noise leaked into recent_activity: %v", a)
			}
			if actName == "ring_group.updated" {
				ringCount++
			}
		}
		if ringCount != 1 {
			t.Fatalf("expected 3 consecutive identical ring_group.updated rows to coalesce to 1, got %d (%v)", ringCount, acts)
		}

		// Role with extension.view + device.view WITHOUT account.view must not see people figure or person names.
		owner.do("POST", "/api/roles", map[string]any{
			"key": "devices_no_accounts", "name": "Devices no accounts", "base_role": "manager",
			"permissions": []string{"extension.view", "device.view"},
		}).want(t, 201, "devices_no_accounts")
		s.addUser(owner, "dev_only", salesID, "devices_no_accounts")
		dh := s.login("dev_only", "dev_only-password", "192.0.2.61").do("GET", "/api/console/home", nil).want(t, 200, "dev_only").data()
		if dh["figures"].(map[string]any)["people"] != nil || homeAttentionMap(t, dh)[overview.AttentionPeopleUnreachable] != nil {
			t.Fatalf("dev_only without account.view leaked people reachability: %v", dh)
		}

		// Role with broad system permissions capped by single panel_access section ("backups": "read", all others "none").
		failedOp, _ := json.Marshal(backup.Operation{Kind: "backup", Trigger: "schedule", State: "failed", ErrorCode: "backup_upload_failed", FinishedAt: s.clock.Now()})
		if err := db.SetConfig(ctx, "backup.last_operation", string(failedOp)); err != nil {
			t.Fatal(err)
		}
		owner.do("POST", "/api/roles", map[string]any{
			"key": "panel_backups_only", "name": "Panel backups only", "base_role": "system_admin",
			"permissions": []string{"account.view", "extension.view", "device.view", "trunk.view", "backup.view", "audit.view", "server.config"},
		}).want(t, 201, "panel role")
		sections := map[string]string{}
		for _, key := range access.SectionKeys() {
			sections[key] = "none"
		}
		sections["backup"] = "read"
		owner.do("PUT", "/api/roles/panel_backups_only/panel-access", map[string]any{"sections": sections}).want(t, 200, "set panel access")
		panelUserID := s.addUser(owner, "panel_bak", salesID, "user")
		if _, err := db.Exec(ctx, `UPDATE accounts SET system_role = 'panel_backups_only' WHERE id = ?`, panelUserID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `DELETE FROM memberships WHERE account_id = ?`, panelUserID); err != nil {
			t.Fatal(err)
		}
		ph := s.login("panel_bak", "panel_bak-password", "192.0.2.62").do("GET", "/api/console/home", nil).want(t, 200, "panel_bak").data()
		pAtt := homeAttentionMap(t, ph)
		if len(pAtt) != 1 || pAtt[overview.AttentionBackupFailed] == nil {
			t.Fatalf("single-panel-section backups admin saw wrong attention items: %v", pAtt)
		}
		pFigs := ph["figures"].(map[string]any)
		if pFigs["people"] != nil || pFigs["lines"] != nil || pFigs["live_calls"] != nil || pFigs["version"] != nil || ph["recent_activity"] != nil {
			t.Fatalf("single-panel-section backups admin leaked other sections: figs=%v activity=%v", pFigs, ph["recent_activity"])
		}

		// Impersonation: impersonating plain_user gets 403; impersonating sales_mgr gets sales_mgr's department scope only.
		impPlain := s.login("olivia", ownerPassword, "192.0.2.63")
		impPlain.stepUp(ownerPassword)
		impPlain.do("POST", "/api/impersonation/start", map[string]any{"user_id": plainID, "reason": "Check plain user"}).want(t, 200, "imp plain")
		impPlain.do("GET", "/api/console/home", nil).want(t, 403, "impersonated plain user refused")

		impMgr := s.login("olivia", ownerPassword, "192.0.2.64")
		impMgr.stepUp(ownerPassword)
		impMgr.do("POST", "/api/impersonation/start", map[string]any{"user_id": salesMgrID, "reason": "Check sales mgr"}).want(t, 200, "imp mgr")
		imh := impMgr.do("GET", "/api/console/home", nil).want(t, 200, "impersonated sales mgr").data()
		if homeAttentionMap(t, imh)[overview.AttentionBackupFailed] != nil || imh["figures"].(map[string]any)["version"] != nil {
			t.Fatalf("impersonating session leaked impersonator's system permissions: %v", imh)
		}

		// Mandatory 2FA enrolment restriction: pre-2FA session MUST get 403 second_factor_enrolment_required on GET /api/console/home.
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": true}).want(t, 200, "require 2fa")
		restrClient := s.client("192.0.2.65")
		loginAns := restrClient.do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": ownerPassword}).want(t, 200, "login must enrol")
		if loginAns.data()["must_enrol"] != true {
			t.Fatalf("expected must_enrol=true: %s", loginAns.raw)
		}
		if ans := restrClient.do("GET", "/api/console/home", nil); ans.status != 403 || ans.code() != "second_factor_enrolment_required" {
			t.Fatalf("pre-2FA restricted session bypassed gate on /api/console/home: %d %s", ans.status, ans.raw)
		}
		bootData := restrClient.do("GET", "/api/console/bootstrap", nil).want(t, 200, "bootstrap while restricted").data()
		if bootData["is_owner"] != false || len(bootData["permissions"].([]any)) != 0 {
			t.Fatalf("restricted bootstrap leaked owner/permissions before 2FA enrolment: %v", bootData)
		}
	})
}

func TestHomeEdgeConditionsRoutingLinksAndSecondAdmin(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		deptID := firstDepartment(t, owner)

		// Step 4 link: queue.view alone does NOT link to /admin/incoming-calls/queues (needs queue.edit);
		// queue.edit DOES link to /admin/incoming-calls/queues.
		owner.do("POST", "/api/roles", map[string]any{
			"key": "q_view_only", "name": "Queue view only", "base_role": "manager",
			"permissions": []string{"extension.view", "queue.view", "voicemail.view"},
		}).want(t, 201, "q_view_only")
		owner.do("POST", "/api/roles", map[string]any{
			"key": "q_editor", "name": "Queue editor", "base_role": "manager",
			"permissions": []string{"extension.view", "queue.view", "queue.edit"},
		}).want(t, 201, "q_editor")
		s.addUser(owner, "qv_admin", deptID, "q_view_only")
		s.addUser(owner, "qe_admin", deptID, "q_editor")

		qvh := s.login("qv_admin", "qv_admin-password", "192.0.2.70").do("GET", "/api/console/home", nil).want(t, 200, "qv").data()
		if gotHref := homeStepMap(t, qvh)["route_calls"]["href"]; gotHref != "/admin/incoming-calls/voicemail" {
			t.Fatalf("queue.view without queue.edit linked to %v, want /admin/incoming-calls/voicemail", gotHref)
		}
		qeh := s.login("qe_admin", "qe_admin-password", "192.0.2.71").do("GET", "/api/console/home", nil).want(t, 200, "qe").data()
		if gotHref := homeStepMap(t, qeh)["route_calls"]["href"]; gotHref != "/admin/incoming-calls/queues" {
			t.Fatalf("queue.edit linked to %v, want /admin/incoming-calls/queues", gotHref)
		}

		// Enabling a daily backup schedule right now when an old backup exists from 3 days ago must NOT false-alarm overdue.
		oldOp, _ := json.Marshal(backup.Operation{Kind: "backup", Trigger: "manual", State: "succeeded", FinishedAt: s.clock.Now().Add(-72 * time.Hour)})
		if err := db.SetConfig(ctx, "backup.last_operation", string(oldOp)); err != nil {
			t.Fatal(err)
		}
		sch, _ := json.Marshal(backup.Schedule{Enabled: true, Frequency: backup.Daily, Time: "02:30", KeepCount: 7, KeepDays: 30})
		nowVal := store.TimeValue(s.clock.Now())
		if _, err := db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES ('backup.schedule', ?, ?)`, string(sch), nowVal); err != nil {
			t.Fatal(err)
		}
		hNow := owner.do("GET", "/api/console/home", nil).want(t, 200, "fresh schedule").data()
		if homeAttentionMap(t, hNow)[overview.AttentionBackupOverdue] != nil {
			t.Fatalf("newly enabled schedule false-alarmed backup_overdue because of 3-day-old manual backup: %v", hNow["attention"])
		}

		// Mail failure clears when settings.mail_test_sent with ok:true is recorded after the failure.
		failTime := store.TimeValue(s.clock.Now().Add(-10 * time.Minute))
		if _, err := db.Exec(ctx, `INSERT INTO mail_queue (kind, recipient, subject, status, attempts, next_attempt_at, last_error, created_at, updated_at)
			VALUES ('test', 'owner@example.com', 'Fail', 'failed', 5, ?, 'smtp timeout', ?, ?)`, failTime, failTime, failTime); err != nil {
			t.Fatal(err)
		}
		if homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "mail failing").data())[overview.AttentionMailFailing] == nil {
			t.Fatal("expected mail_failing before test mail")
		}
		if err := auditlog.Write(ctx, db, auditlog.Actor{Name: "olivia"}, auditlog.Entry{
			Action: "settings.mail_test_sent", TargetType: "settings", TargetID: "mail",
			Details: map[string]any{"to": "owner@example.com", "ok": true},
		}); err != nil {
			t.Fatal(err)
		}
		if homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "mail cleared").data())[overview.AttentionMailFailing] != nil {
			t.Fatal("mail_failing did not clear after successful settings.mail_test_sent")
		}

		// Complete setup as owner, then disable the trunk: setup guide stays gone for both owner and second limited admin.
		trunkID := owner.do("POST", "/api/trunks", map[string]any{
			"name": "Carrier", "template_id": "generic", "transport": "udp", "enabled": true,
			"settings": map[string]any{"mode": "address", "host": "192.0.2.30"},
		}).want(t, 201, "trunk").data()["id"].(string)
		extID := owner.do("POST", "/api/extensions", map[string]any{
			"number": "210", "name": "Main Desk", "department_id": deptID,
		}).want(t, 201, "ext").data()["id"].(string)
		owner.do("POST", "/api/dids", map[string]any{
			"number": "+493023125210", "trunk_id": trunkID, "department_id": deptID,
			"destination": map[string]any{"kind": "extension", "id": extID},
		}).want(t, 201, "did")
		owner.do("PATCH", "/api/trunks/"+trunkID, map[string]any{"enabled": false}).want(t, 200, "disable trunk")

		if got := owner.do("GET", "/api/console/home", nil).want(t, 200, "owner after disable").data()["mode"]; got != overview.HomeModeRunning {
			t.Fatalf("guide reappeared after disabling trunk: mode=%v", got)
		}
		if got := s.login("qe_admin", "qe_admin-password", "192.0.2.71").do("GET", "/api/console/home", nil).want(t, 200, "second admin").data()["mode"]; got != overview.HomeModeRunning {
			t.Fatalf("second limited admin saw setup guide on configured system: mode=%v", got)
		}
	})
}

func TestHomeBackupOverdueAfterADayAndAnHour(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s := newServer(t, db, nil)
		owner := s.setup()
		sch, _ := json.Marshal(backup.Schedule{Enabled: true, Frequency: backup.Daily, Time: "02:30", KeepCount: 7, KeepDays: 30})
		at := func(ago time.Duration) {
			t.Helper()
			op, _ := json.Marshal(backup.Operation{Kind: "backup", Trigger: "schedule", State: "succeeded", FinishedAt: s.clock.Now().Add(-ago)})
			if err := db.SetConfig(ctx, "backup.last_operation", string(op)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES ('backup.schedule', ?, ?)`,
			string(sch), store.TimeValue(s.clock.Now().Add(-90*24*time.Hour))); err != nil {
			t.Fatal(err)
		}
		at(25 * time.Hour)
		if a := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "25 h").data()); a[overview.AttentionBackupOverdue] != nil {
			t.Fatalf("daily backup 25 hours ago is overdue: %v", a)
		}
		at(27 * time.Hour)
		if a := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "27 h").data()); a[overview.AttentionBackupOverdue] == nil {
			t.Fatalf("daily backup 27 hours ago is not overdue: %v", a)
		}
	})
}

func TestHomeLargeSystemLatency(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s := newConnectedHomeServer(t, db)
		owner := s.setup()
		deptID := firstDepartment(t, owner)
		deptInt := parseInt64(t, deptID)
		nowVal := store.TimeValue(s.clock.Now())

		// Seed 3,000 active accounts, 3,000 extensions, 6,000 devices, 1,000 voicemail boxes (with box #950 full), and 5,000 CDR rows.
		err := db.InTx(ctx, func(tx *store.Tx) error {
			for i := 1; i <= 3000; i++ {
				uname := fmt.Sprintf("bulk_user_%04d", i)
				var acctID int64
				if err := tx.QueryRow(ctx, `INSERT INTO accounts (username, password_hash, first_name, last_name, status, created_at, updated_at)
					VALUES (?, 'x', 'User', ?, 'active', ?, ?) RETURNING id`, uname, fmt.Sprintf("%04d", i), nowVal, nowVal).Scan(&acctID); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`, acctID, deptInt, nowVal); err != nil {
					return err
				}
				extNum := fmt.Sprintf("%d", 1000+i)
				var extID int64
				if err := tx.QueryRow(ctx, `INSERT INTO extensions (number, name, department_id, account_id, enabled, created_at, updated_at)
					VALUES (?, ?, ?, ?, 1, ?, ?) RETURNING id`, extNum, "Ext "+extNum, deptInt, acctID, nowVal, nowVal).Scan(&extID); err != nil {
					return err
				}
				for d := 0; d < 2; d++ {
					if _, err := tx.Exec(ctx, `INSERT INTO devices (extension_id, name, kind, sip_password, enabled, created_at, updated_at)
						VALUES (?, ?, 'desk_phone', 'x', 1, ?, ?)`,
						extID, fmt.Sprintf("Dev %d-%d", i, d), nowVal, nowVal); err != nil {
						return err
					}
				}
				if i <= 1000 {
					var boxID int64
					if err := tx.QueryRow(ctx, `INSERT INTO voicemail_boxes (kind, department_id, extension_id, name, enabled, max_messages, created_at, updated_at)
						VALUES ('extension', ?, ?, ?, 1, 5, ?, ?) RETURNING id`, deptInt, extID, "Box "+extNum, nowVal, nowVal).Scan(&boxID); err != nil {
						return err
					}
					if i == 950 {
						for m := 0; m < 5; m++ {
							if _, err := tx.Exec(ctx, `INSERT INTO voicemail_messages (box_id, call_id, caller_number, caller_name, received_at, duration_ms, size_bytes, file)
								VALUES (?, ?, '+493023125999', 'Caller', ?, 5000, 512, 'm.wav')`, boxID, fmt.Sprintf("bulk-vm-%d", m), nowVal); err != nil {
								return err
							}
						}
					}
				}
			}
			for c := 0; c < 5000; c++ {
				if _, err := tx.Exec(ctx, `INSERT INTO calls (id, department_id, direction, from_number, to_number, outcome, started_at, ended_at, talk_ms)
					VALUES (?, ?, 'internal', '1001', '1002', 'answered', ?, ?, 12000)`,
					fmt.Sprintf("bulk-call-%d", c), deptInt, nowVal, nowVal); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		// 60 numbers on a line that is on, none with a destination: the setup
		// guide follows every number's path to find that each refuses calls.
		line := owner.do("POST", "/api/trunks", map[string]any{
			"name": "Main line", "template_id": "generic", "transport": "udp", "enabled": true,
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10"},
		}).want(t, 201, "line").data()["id"].(string)
		for i := 0; i < 60; i++ {
			owner.do("POST", "/api/dids", map[string]any{
				"number": fmt.Sprintf("+4930231253%02d", i), "trunk_id": line, "department_id": deptID,
			}).want(t, 201, "did")
		}

		// Warm up once, then measure 5 calls.
		owner.do("GET", "/api/console/home", nil).want(t, 200, "warmup")
		start := time.Now()
		const runs = 5
		var last map[string]any
		for i := 0; i < runs; i++ {
			last = owner.do("GET", "/api/console/home", nil).want(t, 200, "measure").data()
		}
		avg := time.Since(start) / runs
		t.Logf("GET /api/console/home large-system avg latency (3000 extensions, 6000 devices, 1000 voicemail boxes, 5000 calls): %v", avg)
		// Here it takes tens of milliseconds; a shared CI runner on SQLite
		// takes up to a second. Reading per person (as GET /api/people does)
		// takes several seconds at this size, so the bound still catches it.
		if avg > 1500*time.Millisecond {
			t.Fatalf("GET /api/console/home too slow on large system: %v", avg)
		}
		if homeStepMap(t, last)["route_calls"]["done"].(bool) {
			t.Fatalf("numbers without a destination decide what happens to a call: %v", last["setup"])
		}
		if got := last["figures"].(map[string]any)["people"].(map[string]any)["count"]; got != float64(3000) {
			t.Fatalf("large-system people count = %v, want 3000", got)
		}
		if p := homeAttentionMap(t, last)[overview.AttentionPeopleUnreachable]; p == nil || p["count"] != float64(3000) ||
			p["details"].(map[string]any)["offline"] != "3000" {
			t.Fatalf("large-system people item = %v, want all 3000 offline", p)
		}
		// Box #950 (> 500 MaxDevices) must still be caught!
		if vm := homeAttentionMap(t, last)[overview.AttentionVoicemailFull]; vm == nil || vm["severity"] != overview.SeverityCritical {
			t.Fatalf("expected voicemail_full critical for box #950 (>500), got %v", vm)
		}
	})
}

// newConnectedHomeServer is a server whose phone engine is connected, so
// the devices' registrations are known (and nobody has registered yet).
// The engine gets an empty model: Home only needs the registrations, and
// building Asterisk's configuration for thousands of seeded devices would
// run beside the latency measurement.
// newHomeServerWithLines is a server whose lines' states come from the
// returned live hub, as the phone engine reports them.
func newHomeServerWithLines(t *testing.T, db *store.DB) (*server, *live.Hub) {
	t.Helper()
	link := &pbxLink{Fake: fake.New(iclock.Real(), fake.Options{}), out: make(chan asterisk.Event, 16)}
	svc, err := pbx.New(pbx.Options{ConfigDir: t.TempDir(), Source: emptyPBXSource{}, Control: &pbxControl{}, Link: link})
	if err != nil {
		t.Fatal(err)
	}
	svc.Start(context.Background())
	t.Cleanup(svc.Stop)
	deadline := time.Now().Add(10 * time.Second)
	for !svc.Connected() {
		if time.Now().After(deadline) {
			t.Fatal("the phone engine never connected")
		}
		time.Sleep(5 * time.Millisecond)
	}
	var hub *live.Hub
	s := newServerWith(t, db, nil, func(o *Options) {
		o.PBX = svc
		hub = live.NewHub(live.Options{Bus: o.Bus, Now: o.Now})
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		go hub.Run(ctx)
		o.Live = hub
		c, err := calling.New(o.Store, o.Secret)
		if err != nil {
			t.Fatal(err)
		}
		o.Calling = c
		go c.Directory().Run(ctx)
	})
	return s, hub
}

func newConnectedHomeServer(t *testing.T, db *store.DB) *server {
	t.Helper()
	return newConnectedHomeServerWith(t, db, &pbxControl{})
}

// newConnectedHomeServerWith is newConnectedHomeServer with Asterisk's
// remote console answering through control.
func newConnectedHomeServerWith(t *testing.T, db *store.DB, control pbx.Controller) *server {
	t.Helper()
	dir := t.TempDir()
	link := &pbxLink{Fake: fake.New(iclock.Real(), fake.Options{}), out: make(chan asterisk.Event, 16)}
	svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: emptyPBXSource{}, Control: control, Link: link})
	if err != nil {
		t.Fatal(err)
	}
	svc.Start(context.Background())
	t.Cleanup(svc.Stop)
	deadline := time.Now().Add(10 * time.Second)
	for !svc.Connected() {
		if time.Now().After(deadline) {
			t.Fatal("the phone engine never connected")
		}
		time.Sleep(5 * time.Millisecond)
	}
	return newServerWith(t, db, nil, func(o *Options) {
		o.PBX = svc
		// The calling directory's job runs as on a server, so a reading is
		// made once after a change and not on every request.
		c, err := calling.New(o.Store, o.Secret)
		if err != nil {
			t.Fatal(err)
		}
		o.Calling = c
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		go c.Directory().Run(ctx)
	})
}

func firstDepartment(t *testing.T, owner *client) string {
	t.Helper()
	items := owner.do("GET", "/api/departments", nil).want(t, 200, "depts").items()
	return items[0].(map[string]any)["id"].(string)
}

func parseInt64(t *testing.T, s string) int64 {
	t.Helper()
	var n int64
	for _, c := range s {
		n = n*10 + int64(c-'0')
	}
	return n
}

type testClock struct {
	iclock.Clock
	c func() time.Time
}

func (tc testClock) Now() time.Time { return tc.c() }

type emptyPBXSource struct{}

func (emptyPBXSource) Model(context.Context) (pbx.Model, error) {
	return pbx.Model{}, nil
}

type disconnectedPBXLink struct {
	*fake.Fake
	out chan asterisk.Event
}

func (l *disconnectedPBXLink) Events() <-chan asterisk.Event { return l.out }
func (l *disconnectedPBXLink) Run(ctx context.Context) error { <-ctx.Done(); return nil }
func (l *disconnectedPBXLink) Info(context.Context) (ari.Info, error) {
	return ari.Info{}, nil
}

var _ calling.Extension

// With the phone engine connected, Home names a line that is down with the
// reason and since when, from package lines as the Lines pages say it, and
// warns when emergency calls have no line or no chosen line. Someone
// without route.view hears nothing about emergency calls.
func TestHomeNamesALineThatIsDownAndWarnsAboutEmergencyCalls(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		dir := t.TempDir()
		link := &pbxLink{Fake: fake.New(iclock.Real(), fake.Options{}), out: make(chan asterisk.Event, 16)}
		svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: emptyPBXSource{}, Control: &pbxControl{}, Link: link})
		if err != nil {
			t.Fatal(err)
		}
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		deadline := time.Now().Add(10 * time.Second)
		for !svc.Connected() {
			if time.Now().After(deadline) {
				t.Fatal("the phone engine never connected")
			}
			time.Sleep(5 * time.Millisecond)
		}
		var hub *live.Hub
		s := newServerWith(t, db, nil, func(o *Options) {
			o.PBX = svc
			hub = live.NewHub(live.Options{Bus: o.Bus, Now: o.Now})
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			go hub.Run(ctx)
			o.Live = hub
		})
		schema := newSchemaCheck(t)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.173")
		// Lines without the routing: trunk.view but no route.view
		owner.do("POST", "/api/roles", map[string]any{
			"key": "lines_only", "name": "Lines only", "base_role": "user",
			"permissions": []string{"trunk.view"},
		}).want(t, 201, "lines_only role")
		s.addUser(owner, "uli", sales, "lines_only")
		uli := s.login("uli", "uli-password", "192.0.2.174")

		main := owner.do("POST", "/api/trunks", map[string]any{"name": "Main line", "template_id": "generic", "transport": "udp",
			"password": "test-only-trunk-password", "settings": map[string]any{"mode": "register", "host": "sip.provider.example.com",
				"username": "acct-1", "from_user": "acct-1", "caller_id_mode": "pai"}}).want(t, 201, "main line").data()["id"].(string)
		hub.TrunksRegistered(map[string]live.Registration{"trk-" + main: {Status: "Rejected"}})
		if err := hub.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}

		h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
		schema.want(h, "ConsoleHome")
		att := homeAttentionMap(t, h)
		down := att[overview.AttentionLinesDown]
		if down == nil {
			t.Fatalf("no lines_down with the engine connected: %v", att)
		}
		d := down["details"].(map[string]any)
		st := owner.do("GET", "/api/trunks/"+main+"/status", nil).want(t, 200, "status").data()
		if d["name"] != "Main line" || d["reason"] != "rejected" || d["reason"] != st["reason"] || d["since"] == nil || d["since"] != st["since"] {
			t.Errorf("lines_down says %v, the line's status %v", d, st)
		}
		if down["href"] != "/admin/lines/providers/"+main {
			t.Errorf("lines_down leads to %v", down["href"])
		}
		// A line is on but none is chosen for emergency calls: a warning
		em := att[overview.AttentionEmergency]
		if em == nil || em["severity"] != overview.SeverityWarning || em["href"] != "/admin/lines/emergency" ||
			em["details"].(map[string]any)["gap"] != "no_trunk_set" {
			t.Errorf("emergency without a chosen line: %v", em)
		}
		// Every line off: emergency calls go nowhere, critical
		owner.do("PATCH", "/api/trunks/"+main, map[string]any{"enabled": false}).want(t, 200, "turn off")
		att = homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home off").data())
		if em := att[overview.AttentionEmergency]; em == nil || em["severity"] != overview.SeverityCritical {
			t.Errorf("emergency with every line off: %v", em)
		}
		if att[overview.AttentionLinesDown] != nil {
			t.Errorf("a line that is off is called down: %v", att[overview.AttentionLinesDown])
		}
		// A department admin with route.view hears that no emergency call
		// goes out; a user without does not
		if em := homeAttentionMap(t, gina.do("GET", "/api/console/home", nil).want(t, 200, "gina").data())[overview.AttentionEmergency]; em == nil ||
			em["severity"] != overview.SeverityCritical {
			t.Errorf("the group admin hears nothing about emergency calls going nowhere: %v", em)
		}
		if em := homeAttentionMap(t, uli.do("GET", "/api/console/home", nil).want(t, 200, "uli").data())[overview.AttentionEmergency]; em != nil {
			t.Errorf("an account without route.view hears about emergency calls: %v", em)
		}
		// The server's route has no chosen line: only someone who can choose
		// one hears it (#879), not a department admin
		owner.do("PATCH", "/api/trunks/"+main, map[string]any{"enabled": true}).want(t, 200, "turn on")
		if em := homeAttentionMap(t, gina.do("GET", "/api/console/home", nil).want(t, 200, "gina no line chosen").data())[overview.AttentionEmergency]; em != nil {
			t.Errorf("a department admin hears about the server's route: %v", em)
		}
		// A department's own line is off: its admin hears it, an admin of
		// another department does not, the owner does
		spare := owner.do("POST", "/api/trunks", map[string]any{"name": "Sales emergency line", "template_id": "generic", "transport": "udp",
			"enabled": false, "settings": map[string]any{"mode": "address", "host": "192.0.2.20", "caller_id_mode": "pai"}}).
			want(t, 201, "sales emergency line").data()["id"].(string)
		owner.do("PUT", "/api/trunks/"+spare+"/departments", map[string]any{"departments": []any{map[string]any{"department_id": sales}}}).
			want(t, 200, "assign the sales emergency line")
		owner.do("PUT", "/api/emergency", map[string]any{"trunk_id": main, "caller_id": "+493023125100"}).want(t, 200, "choose")
		owner.do("PUT", "/api/emergency/departments/"+sales, map[string]any{"trunk_id": spare}).want(t, 200, "sales' own line")
		em = homeAttentionMap(t, gina.do("GET", "/api/console/home", nil).want(t, 200, "gina sales line off").data())[overview.AttentionEmergency]
		if em == nil || em["severity"] != overview.SeverityWarning || em["details"].(map[string]any)["gap"] != "department_trunk_off" ||
			em["details"].(map[string]any)["department"] != "Sales" {
			t.Errorf("the sales admin hears about the sales line being off: %v", em)
		}
		support := s.department(owner, "Support")
		s.addUser(owner, "sam", support, "group_admin")
		sam := s.login("sam", "sam-password", "192.0.2.175")
		if em := homeAttentionMap(t, sam.do("GET", "/api/console/home", nil).want(t, 200, "sam").data())[overview.AttentionEmergency]; em != nil {
			t.Errorf("the support admin hears about the sales line: %v", em)
		}
		owner.do("PUT", "/api/emergency/departments/"+sales, map[string]any{"trunk_id": ""}).want(t, 200, "sales follows the server")
		// Chosen and on: nothing to say
		if em := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home ready").data())[overview.AttentionEmergency]; em != nil {
			t.Errorf("emergency ready still warns: %v", em)
		}
	})
}

// An RTP range kept from before such ranges were refused, which holds the
// port browsers never send to, is a row on Admin Home that leads to the
// audio ports; a range above 10080 clears it (#1201).
func TestHomeNamesAnRTPRangeThatHoldsTheBlockedPort(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	for k, v := range map[string]string{"rtp.port_start": "10000", "rtp.port_end": "12000"} {
		if err := db.SetConfig(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	s := newServer(t, db, nil)
	owner := s.setup()
	schema := newSchemaCheck(t)
	h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
	schema.want(h, "ConsoleHome")
	row := homeAttentionMap(t, h)[overview.AttentionRTPBlockedPort]
	if row == nil {
		t.Fatalf("no row for the range 10000-12000: %v", h["attention"])
	}
	details, _ := row["details"].(map[string]any)
	if row["severity"] != overview.SeverityWarning || row["href"] != "/admin/settings/network#rtp-group" ||
		details["start"] != "10000" || details["end"] != "12000" {
		t.Errorf("row %v", row)
	}

	owner.stepUp(ownerPassword)
	owner.do("PATCH", "/api/settings/network", map[string]any{"rtp_port_start": 10082}).want(t, 200, "fix")
	h = owner.do("GET", "/api/console/home", nil).want(t, 200, "home after").data()
	if row := homeAttentionMap(t, h)[overview.AttentionRTPBlockedPort]; row != nil {
		t.Errorf("row after the range moved above 10080: %v", row)
	}
}

// A dial code saved before such codes were refused, which calls the
// emergency services when dialled, is a row on Admin Home that leads to
// the Emergency calls page, a line there and a mark on the code; another
// code clears all three.
func TestHomeNamesADialCodeThatCallsTheEmergencyServices(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `UPDATE feature_codes SET code = '*31#5' WHERE feature = 'status.away'`); err != nil {
		t.Fatal(err)
	}
	s := newServer(t, db, nil)
	owner := s.setup()
	schema := newSchemaCheck(t)
	h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
	schema.want(h, "ConsoleHome")
	row := homeAttentionMap(t, h)[overview.AttentionDialCodeEmergency]
	if row == nil {
		t.Fatalf("no row for *31#5: %v", h["attention"])
	}
	details, _ := row["details"].(map[string]any)
	if row["severity"] != overview.SeverityWarning || row["href"] != "/admin/lines/dial-codes" || row["count"] != float64(1) ||
		details["code"] != "*31#5" || details["feature"] != "status.away" {
		t.Errorf("row %v", row)
	}
	em := owner.do("GET", "/api/emergency", nil).want(t, 200, "emergency").data()
	schema.want(em, "Emergency")
	if fmt.Sprint(em["dial_code_clashes"]) != "[map[code:*31#5 feature:status.away]]" {
		t.Errorf("emergency clashes %v", em["dial_code_clashes"])
	}
	var awayID string
	for _, it := range owner.do("GET", "/api/feature-codes", nil).want(t, 200, "codes").items() {
		c, _ := it.(map[string]any)
		if c["feature"] == "status.away" {
			awayID, _ = c["id"].(string)
			if c["emergency_clash"] != true {
				t.Errorf("away %v", c)
			}
		} else if c["emergency_clash"] != false {
			t.Errorf("%v", c)
		}
	}

	owner.stepUp(ownerPassword)
	owner.do("PATCH", "/api/feature-codes/"+awayID, map[string]any{"code": "*39"}).want(t, 200, "fix")
	h = owner.do("GET", "/api/console/home", nil).want(t, 200, "home after").data()
	if row := homeAttentionMap(t, h)[overview.AttentionDialCodeEmergency]; row != nil {
		t.Errorf("row after the code changed: %v", row)
	}
	em = owner.do("GET", "/api/emergency", nil).want(t, 200, "emergency after").data()
	if fmt.Sprint(em["dial_code_clashes"]) != "[]" {
		t.Errorf("emergency clashes after %v", em["dial_code_clashes"])
	}
}

// An internal number saved before an outbound rule made it read as an
// emergency number (P153) is a row on Admin Home that leads to the
// Emergency calls page and a line there; giving the extension another
// number clears both.
func TestHomeNamesAnInternalNumberThatCallsTheEmergencyServices(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	s := newServer(t, db, nil)
	owner := s.setup()
	schema := newSchemaCheck(t)
	deptID := firstDepartment(t, owner)
	extID := owner.do("POST", "/api/extensions", map[string]any{"number": "9112", "name": "Olivia", "department_id": deptID}).
		want(t, 201, "9112").data()["id"].(string)
	// The rule as an older server saved it, without the check
	if _, err := db.Exec(ctx, `INSERT INTO outbound_rules (department_id, position, name, prefix, min_length, max_length, extensions,
		strip_digits, prepend, trunk_ids, created_at, updated_at) VALUES (NULL, 0, 'Outside line 9', '9', 0, 0, '', 1, '', '[]', ?, ?)`,
		store.TimeValue(time.Now()), store.TimeValue(time.Now())); err != nil {
		t.Fatal(err)
	}
	h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
	schema.want(h, "ConsoleHome")
	row := homeAttentionMap(t, h)[overview.AttentionNumberEmergency]
	details, _ := row["details"].(map[string]any)
	if row == nil || row["href"] != "/admin/lines/emergency" || row["count"] != float64(1) || details["number"] != "9112" || details["emergency"] != "112" || details["numbers"] != "9112" {
		t.Fatalf("row %v in %v", row, h["attention"])
	}
	em := owner.do("GET", "/api/emergency", nil).want(t, 200, "emergency").data()
	schema.want(em, "Emergency")
	if fmt.Sprint(em["number_clashes"]) != "[map[department_id:"+deptID+" emergency:112 kind:extension number:9112]]" {
		t.Errorf("number clashes %v", em["number_clashes"])
	}
	owner.do("PATCH", "/api/extensions/"+extID, map[string]any{"number": "9101"}).want(t, 200, "renumber")
	h = owner.do("GET", "/api/console/home", nil).want(t, 200, "home after").data()
	if row := homeAttentionMap(t, h)[overview.AttentionNumberEmergency]; row != nil {
		t.Errorf("row after the new number: %v", row)
	}
	if em := owner.do("GET", "/api/emergency", nil).want(t, 200, "emergency after").data(); fmt.Sprint(em["number_clashes"]) != "[]" {
		t.Errorf("number clashes after %v", em["number_clashes"])
	}
}

// A site with its own country (P156, P156a) through the API: refused
// without its department's own emergency line (the text says so), saved
// with it and given to every site of the department, also one added
// later, and listed on the Emergency calls page with that line. When the
// line is off or gone, Home has the critical item naming the site, the
// line's state and the numbers that now reach nobody, the page lists the
// site so, and the site can still be renamed and switched off.
func TestASiteInAnotherCountryNeedsItsDepartmentsEmergencyLine(t *testing.T) {
	db := storetest.Migrated(t)
	s := newServer(t, db, nil)
	owner := s.setup()
	schema := newSchemaCheck(t)
	deptID := firstDepartment(t, owner)
	trunk := newTrunk(t, owner)
	site := owner.do("POST", "/api/sites", map[string]any{"name": "Vienna office", "department_id": deptID}).want(t, 201, "site").data()
	id := site["id"].(string)
	if got := owner.do("PATCH", "/api/sites/"+id, map[string]any{"country": "AT"}).want(t, 409, "country without a line").code(); got != "site_country_department" {
		t.Fatalf("refusal %s", got)
	}
	owner.do("PUT", "/api/emergency/departments/"+deptID, map[string]any{"trunk_id": trunk, "caller_id": "+431034567"}).want(t, 200, "department line")
	saved := owner.do("PATCH", "/api/sites/"+id, map[string]any{"country": "at"}).want(t, 200, "country").data()
	schema.want(saved, "Site")
	if saved["country"] != "AT" {
		t.Fatalf("site %v", saved)
	}
	// A second site of the department takes its country
	graz := owner.do("POST", "/api/sites", map[string]any{"name": "Graz office", "department_id": deptID}).want(t, 201, "second site").data()
	if graz["country"] != "AT" {
		t.Fatalf("the department's second site %v", graz)
	}
	em := owner.do("GET", "/api/emergency", nil).want(t, 200, "emergency").data()
	schema.want(em, "Emergency")
	sites, _ := em["sites"].([]any)
	if len(sites) != 2 || sites[1].(map[string]any)["trunk_id"] != trunk || sites[1].(map[string]any)["line"] != "ok" ||
		fmt.Sprint(sites[1].(map[string]any)["unreached"]) == "[]" {
		t.Fatalf("sites %v", em["sites"])
	}
	h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
	if row := homeAttentionMap(t, h)[overview.AttentionSiteEmergencyLine]; row != nil {
		t.Fatalf("a site with its line: %v", row)
	}
	// The line switched off
	owner.do("PATCH", "/api/trunks/"+trunk, map[string]any{"enabled": false}).want(t, 200, "line off")
	h = owner.do("GET", "/api/console/home", nil).want(t, 200, "home with the line off").data()
	schema.want(h, "ConsoleHome")
	row := homeAttentionMap(t, h)[overview.AttentionSiteEmergencyLine]
	details, _ := row["details"].(map[string]any)
	if row == nil || row["severity"] != overview.SeverityCritical || row["count"] != float64(2) || details["line_state"] != "off" ||
		details["line"] != "Carrier" || !strings.Contains(fmt.Sprint(details["numbers"]), "133") {
		t.Fatalf("row with the line off %v in %v", row, h["attention"])
	}
	// The line gone: the sites can still be renamed and switched off
	owner.do("PUT", "/api/emergency/departments/"+deptID, map[string]any{"trunk_id": "", "caller_id": ""}).want(t, 200, "no department line")
	h = owner.do("GET", "/api/console/home", nil).want(t, 200, "home without the line").data()
	row = homeAttentionMap(t, h)[overview.AttentionSiteEmergencyLine]
	details, _ = row["details"].(map[string]any)
	if row == nil || details["line_state"] != "none" || details["site"] != "Graz office" || row["href"] != "/admin/lines/emergency" {
		t.Fatalf("row without the line %v in %v", row, h["attention"])
	}
	em = owner.do("GET", "/api/emergency", nil).want(t, 200, "emergency without the line").data()
	if sites, _ := em["sites"].([]any); len(sites) != 2 || sites[0].(map[string]any)["line"] != "none" {
		t.Fatalf("sites without the line %v", em["sites"])
	}
	owner.do("PATCH", "/api/sites/"+id, map[string]any{"name": "Vienna branch", "enabled": false}).want(t, 200, "rename and switch off")

	// A site moved into the department takes its country; a move that
	// names another one is refused (P156b). The move is checked, so the
	// department gets its line back first.
	owner.do("PUT", "/api/emergency/departments/"+deptID, map[string]any{"trunk_id": trunk, "caller_id": ""}).want(t, 200, "department line back")
	munich := owner.do("POST", "/api/sites", map[string]any{"name": "Munich office"}).want(t, 201, "site of no department").data()
	mid := munich["id"].(string)
	if got := owner.do("PATCH", "/api/sites/"+mid, map[string]any{"department_id": deptID, "country": "CH"}).want(t, 409, "move naming CH").code(); got != "site_country_move" {
		t.Fatalf("refusal %s", got)
	}
	moved := owner.do("PATCH", "/api/sites/"+mid, map[string]any{"department_id": deptID, "country": ""}).want(t, 200, "move").data()
	if moved["country"] != "AT" {
		t.Fatalf("the moved site %v", moved)
	}
	// A country set on one site goes to all of them, each with an audit
	// entry naming the numbers its phones lost (P156c).
	owner.do("PATCH", "/api/sites/"+id, map[string]any{"country": ""}).want(t, 200, "back to the server's country")
	lost := map[string]string{}
	for _, raw := range owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit log").items() {
		m := raw.(map[string]any)
		if m["action"] != "site.updated" {
			continue
		}
		d, _ := m["details"].(map[string]any)
		if d["emergency_numbers_lost"] == nil {
			continue
		}
		if _, seen := lost[fmt.Sprint(m["target_id"])]; !seen {
			lost[fmt.Sprint(m["target_id"])] = fmt.Sprint(d["emergency_numbers_lost"], " ", d["changed_with"])
		}
	}
	for _, site := range []string{graz["id"].(string), mid} {
		if got := lost[site]; !strings.Contains(got, "133") || !strings.HasSuffix(got, " "+id) {
			t.Errorf("audit of site %s: %q in %v", site, got, lost)
		}
	}
	if got := lost[id]; !strings.Contains(got, "133") {
		t.Errorf("audit of the saved site: %q", got)
	}
}

// refusingLink is the fake Asterisk that refuses every module reload.
type refusingLink struct{ *pbxLink }

func (refusingLink) ReloadModule(context.Context, string) error {
	return &asterisk.Error{Op: "reload module", Kind: asterisk.ErrFailed, Status: 409}
}

// Info says Asterisk started before the files were written, so what an
// apply owes stays owed.
func (refusingLink) Info(context.Context) (ari.Info, error) {
	return ari.Info{Version: "24.0.0", StartedAt: time.Now().Add(-time.Hour)}, nil
}

// When Asterisk refuses to reload the phone system's configuration, Admin
// Home says so: it runs the configuration before, and the server tries
// again on its own (P153b).
func TestHomeSaysWhenThePhoneSystemsConfigurationWasNotLoaded(t *testing.T) {
	dir := t.TempDir()
	src := &pbxSource{dir: dir}
	svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: src, Control: &pbxControl{},
		Link: refusingLink{&pbxLink{Fake: fake.New(iclock.Real(), fake.Options{}), out: make(chan asterisk.Event, 16)}}})
	if err != nil {
		t.Fatal(err)
	}
	svc.Start(context.Background())
	t.Cleanup(svc.Stop)
	s := newPBXServer(t, svc)
	owner := s.setup()
	for deadline := time.Now().Add(5 * time.Second); !svc.Connected(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the link did not connect")
		}
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if e := svc.Status(context.Background()).Config.LastError; e != nil && e.Code == pbx.ErrCodeReload {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no failed reload")
		}
	}
	h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
	newSchemaCheck(t).want(h, "ConsoleHome")
	row := homeAttentionMap(t, h)[overview.AttentionPhoneConfigNotLoaded]
	if row == nil || row["severity"] != overview.SeverityCritical || row["href"] != "/admin/settings/network#phone-engine" {
		t.Fatalf("row %v in %v", row, h["attention"])
	}
}

// versionControl is pbxControl that says which build Asterisk is.
type versionControl struct {
	pbxControl
	version string
}

func (c *versionControl) Command(ctx context.Context, cmd string) (string, error) {
	if cmd == "core show version" {
		return c.version, nil
	}
	return c.pbxControl.Command(ctx, cmd)
}

func (c *versionControl) Send(ctx context.Context, cmd string) error {
	_, err := c.Command(ctx, cmd)
	return err
}

// An Asterisk that is not the build the server expects (older, or one
// that names no build) shows on Admin Home with the build it reports,
// while a current one shows nothing (P159). The phone engine's status
// says which build runs and which is expected.
func TestHomeSaysWhenAsteriskIsNotTheExpectedBuild(t *testing.T) {
	for _, c := range []struct {
		version string
		want    bool
		build   string
		status  string
	}{
		{"Asterisk 24.0.0 built by neopbx @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", true, "neopbx",
			`{"expected":false,"level":0,"recipe":null,"user":"neopbx"}`},
		{"Asterisk 24.0.0 built by neopbx level 3 24.0.0-ef0f2ab45c3c @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", true, "neopbx level 3 24.0.0-ef0f2ab45c3c",
			`{"expected":false,"level":3,"recipe":"24.0.0-ef0f2ab45c3c","user":"neopbx level 3 24.0.0-ef0f2ab45c3c"}`},
		{"No such command 'core show version'", true, "",
			`{"expected":false,"level":0,"recipe":null,"user":null}`},
		{"Asterisk 24.0.0 built by neopbx level 4 24.0.0-cf37bd44b4f6 @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", true, "neopbx level 4 24.0.0-cf37bd44b4f6",
			`{"expected":false,"level":4,"recipe":"24.0.0-cf37bd44b4f6","user":"neopbx level 4 24.0.0-cf37bd44b4f6"}`},
		{"Asterisk 24.0.0 built by neopbx level 5 24.0.0-b8bd3c992d89 @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", true, "neopbx level 5 24.0.0-b8bd3c992d89",
			`{"expected":false,"level":5,"recipe":"24.0.0-b8bd3c992d89","user":"neopbx level 5 24.0.0-b8bd3c992d89"}`},
		{"Asterisk 24.0.0 built by neopbx level 6 24.0.0-840bfeeb3603 @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", true, "neopbx level 6 24.0.0-840bfeeb3603",
			`{"expected":false,"level":6,"recipe":"24.0.0-840bfeeb3603","user":"neopbx level 6 24.0.0-840bfeeb3603"}`},
		{"Asterisk 24.0.0 built by neopbx level 7 24.0.0-fdba04720a78 @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", true, "neopbx level 7 24.0.0-fdba04720a78",
			`{"expected":false,"level":7,"recipe":"24.0.0-fdba04720a78","user":"neopbx level 7 24.0.0-fdba04720a78"}`},
		{"Asterisk 24.0.0 built by neopbx level 8 24.0.0-a7021d28550d @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", true, "neopbx level 8 24.0.0-a7021d28550d",
			`{"expected":false,"level":8,"recipe":"24.0.0-a7021d28550d","user":"neopbx level 8 24.0.0-a7021d28550d"}`},
		{"Asterisk 24.0.0 built by neopbx level 9 24.0.0-6525b050e449 @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", true, "neopbx level 9 24.0.0-6525b050e449",
			`{"expected":false,"level":9,"recipe":"24.0.0-6525b050e449","user":"neopbx level 9 24.0.0-6525b050e449"}`},
		{"Asterisk 24.0.0 built by neopbx level 10 24.0.0-9d43eb7f240d @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", true, "neopbx level 10 24.0.0-9d43eb7f240d",
			`{"expected":false,"level":10,"recipe":"24.0.0-9d43eb7f240d","user":"neopbx level 10 24.0.0-9d43eb7f240d"}`},
		{"Asterisk 24.0.0 built by neopbx level 11 24.0.0-b8bd3c992d89 @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", true, "neopbx level 11 24.0.0-b8bd3c992d89",
			`{"expected":false,"level":11,"recipe":"24.0.0-b8bd3c992d89","user":"neopbx level 11 24.0.0-b8bd3c992d89"}`},
		{"Asterisk 24.0.0 built by neopbx level 12 24.0.0-da795c3d51ab @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", true, "neopbx level 12 24.0.0-da795c3d51ab",
			`{"expected":false,"level":12,"recipe":"24.0.0-da795c3d51ab","user":"neopbx level 12 24.0.0-da795c3d51ab"}`},
		{"Asterisk 24.0.0 built by neopbx level 13 24.0.0-b8bd3c992d89 @ neopbx-build on a x86_64 running Linux on 2026-11-05 13:20:25 UTC\n", false, "",
			`{"expected":true,"level":13,"recipe":"24.0.0-b8bd3c992d89","user":"neopbx level 13 24.0.0-b8bd3c992d89"}`},
	} {
		eachDB(t, func(t *testing.T, db *store.DB) {
			s := newConnectedHomeServerWith(t, db, &versionControl{version: c.version})
			owner := s.setup()
			got := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())[overview.AttentionAsteriskOutdated]
			switch {
			case c.want && (got == nil || got["severity"] != overview.SeverityWarning || got["details"].(map[string]any)["build"] != c.build):
				t.Errorf("%q: %v", c.version, got)
			case !c.want && got != nil:
				t.Errorf("a current Asterisk shows %v", got)
			}
			a := owner.do("GET", "/api/pbx/status", nil).want(t, 200, "status").data()["asterisk"].(map[string]any)
			build, _ := json.Marshal(a["build"])
			if string(build) != c.status || a["expected_level"] != float64(pbx.ExpectedAsteriskLevel) {
				t.Errorf("%q: status build %s, expected level %v; want %s", c.version, build, a["expected_level"], c.status)
			}
		})
	}
}

type opusControl struct {
	pbxControl
	paths string
}

func (c *opusControl) Command(ctx context.Context, cmd string) (string, error) {
	if cmd == pbx.OpusPaths {
		return c.paths, nil
	}
	return c.pbxControl.Command(ctx, cmd)
}

// Admin Home says when Asterisk runs without its Opus module (#2650).
func TestHomeSaysWhenAsteriskHasNoOpus(t *testing.T) {
	for paths, want := range map[string]bool{
		"\topus:48000       To slin:8000       : (opus@48000)->(slin@8000)     \n": false,
		"\topus:48000       To slin:8000       :                               \n": true,
	} {
		s := newConnectedHomeServerWith(t, storetest.Migrated(t), &opusControl{paths: paths})
		owner := s.setup()
		h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
		if got := homeAttentionMap(t, h)[overview.AttentionOpusMissing]; (got != nil) != want {
			t.Errorf("%q: %v", paths, got)
		}
	}
}

// Home names a chosen emergency line that cannot carry the emergency
// caller ID, with its name and department, until it carries it again
// (P42a (3)).
func TestHomeNamesAnEmergencyLineThatCannotCarryTheCallerID(t *testing.T) {
	db := storetest.Migrated(t)
	s := newServer(t, db, nil)
	owner := s.setup()
	schema := newSchemaCheck(t)
	deptID := firstDepartment(t, owner)
	line := owner.do("POST", "/api/trunks", map[string]any{"name": "Branch line", "template_id": "generic", "transport": "udp",
		"settings": map[string]any{"mode": "address", "host": "198.51.100.7", "from_user": "3023125", "caller_id_mode": "pai"}}).
		want(t, 201, "line").data()["id"].(string)
	owner.do("PUT", "/api/emergency/departments/"+deptID, map[string]any{"trunk_id": line, "caller_id": "+493023125000"}).want(t, 200, "department line")
	h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
	if row := homeAttentionMap(t, h)[overview.AttentionEmergencyCallerID]; row != nil {
		t.Fatalf("a line that carries the caller ID: %v", row)
	}
	// Its settings changed outside the check (an older server, a restore)
	if _, err := db.Exec(context.Background(), `UPDATE trunks SET settings = REPLACE(settings, '"caller_id_mode":"pai"', '"caller_id_mode":"from"') WHERE id = ?`, line); err != nil {
		t.Fatal(err)
	}
	s.srv.Deps().Calling.Directory().Invalidate()
	h = owner.do("GET", "/api/console/home", nil).want(t, 200, "home with the old line").data()
	schema.want(h, "ConsoleHome")
	row := homeAttentionMap(t, h)[overview.AttentionEmergencyCallerID]
	details, _ := row["details"].(map[string]any)
	if row == nil || row["severity"] != overview.SeverityWarning || details["line"] != "Branch line" || details["department"] == "" ||
		row["href"] != "/admin/lines/providers/"+line {
		t.Fatalf("row %v in %v", row, h["attention"])
	}
	// Set to P-Asserted-Identity again, it carries the number and the item goes
	owner.do("PATCH", "/api/trunks/"+line, map[string]any{"settings": map[string]any{"mode": "address", "host": "198.51.100.7",
		"from_user": "3023125", "caller_id_mode": "pai"}}).want(t, 200, "line with PAI")
	h = owner.do("GET", "/api/console/home", nil).want(t, 200, "home fixed").data()
	if row := homeAttentionMap(t, h)[overview.AttentionEmergencyCallerID]; row != nil {
		t.Fatalf("the item stayed: %v", row)
	}
}

// TestHomeNamesWhoSendsTooManySIPRequests: while an address or a phone is
// over the limit of SIP requests, Admin Home names it, a phone of the
// server by its name and extension once it registered: anybody else may only
// call itself so. The item goes when the flood ends (#409).
func TestHomeNamesWhoSendsTooManySIPRequests(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		var mu sync.Mutex
		now := time.Now()
		sec := security.New(security.Options{DB: db, Now: func() time.Time { mu.Lock(); defer mu.Unlock(); return now }})
		s := newServerWith(t, db, nil, func(o *Options) { o.Security = sec })
		owner := s.setup()
		stamp := store.TimeValue(now)
		ext, err := db.Insert(ctx, `INSERT INTO extensions (number, department_id, name, created_at, updated_at)
			VALUES ('201', (SELECT MIN(id) FROM departments), 'Ada', ?, ?)`, stamp, stamp)
		if err != nil {
			t.Fatal(err)
		}
		dev, err := db.Insert(ctx, `INSERT INTO devices (extension_id, name, kind, sip_password, created_at, updated_at)
			VALUES (?, 'Desk phone', 'phone', 'sealed', ?, ?)`, ext, stamp, stamp)
		if err != nil {
			t.Fatal(err)
		}
		item := func() map[string]any {
			return homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())[overview.AttentionSIPRequestsLimited]
		}
		registered := false
		flood := func(user, limit string) {
			sec.HandleRequestLimit(ctx, security.LimitReport{Address: "203.0.113.9", User: user, Limit: limit, Registered: registered, Dropped: 10})
		}
		wait := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
		flood(fmt.Sprintf("dev-%d", dev), security.LimitPhone)
		if got := item(); got != nil {
			t.Errorf("shown at once: %v", got)
		}
		wait(time.Minute)
		flood(fmt.Sprintf("dev-%d", dev), security.LimitPhone)
		got := item()
		if got == nil || got["severity"] != overview.SeverityWarning || got["count"] != float64(1) {
			t.Fatalf("home: %v", got)
		}
		if d := got["details"].(map[string]any); d["address"] != "203.0.113.9" || d["phone"] != nil || d["extension"] != nil {
			t.Errorf("details of a sender that did not register: %v", d)
		}
		registered = true
		flood(fmt.Sprintf("dev-%d", dev), security.LimitPhone)
		if d := item()["details"].(map[string]any); d["address"] != "203.0.113.9" || d["phone"] != "Desk phone" || d["extension"] != "201" {
			t.Errorf("details: %v", d)
		}
		wait(time.Hour)
		if got := item(); got != nil {
			t.Errorf("shown after the flood: %v", got)
		}
	})
}

// The database cannot be read after a change: Admin Home says since when calls
// run on older settings and why, also to an admin of one department, and no
// longer once it could be read (#2943).
func TestHomeSaysThatCallsRunOnOlderSettings(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		since := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
		var why error
		readings := &refresh.Readings{}
		readings.Add(func() (time.Time, error) {
			if why == nil {
				return time.Time{}, nil
			}
			return since, why
		})
		s := newServerWith(t, db, nil, func(o *Options) { o.Readings = readings })
		owner := s.setup()
		main := defaultDepartment(t, owner)
		s.addUser(owner, "dana", main, "group_admin")
		for _, c := range []*client{owner, s.login("dana", "dana-password", "192.0.2.71")} {
			for reason, err := range map[string]error{"": nil, "timeout": fmt.Errorf("read: %w", context.DeadlineExceeded), "error": errors.New("disk I/O error")} {
				why = err
				got := homeAttentionMap(t, c.do("GET", "/api/console/home", nil).want(t, 200, "home").data())[overview.AttentionCallSettingsOld]
				if reason == "" {
					if got != nil {
						t.Errorf("current settings show %v", got)
					}
					continue
				}
				if got == nil || got["details"].(map[string]any)["since"] != "2026-12-05T09:30:00.000Z" || got["details"].(map[string]any)["reason"] != reason {
					t.Errorf("%s: %v", reason, got)
				}
			}
		}
	})
}
