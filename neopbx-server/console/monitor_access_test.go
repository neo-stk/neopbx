package console

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
)

func eachCallBoundary(t *testing.T, run func(*testing.T, *store.DB, bool)) {
	t.Helper()
	for name, multi := range map[string]bool{"departments": false, "companies": true} {
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) { run(t, db, multi) })
		})
	}
}

func TestCallFiltersOfferOnlyAssignedTrunks(t *testing.T) {
	eachCallBoundary(t, func(t *testing.T, db *store.DB, multi bool) {
		world := newJournalWorld(t, db)
		world.s.addUser(world.owner, "ben", world.main, "group_admin")
		ben := world.s.login("ben", "ben-password", "192.0.2.22")
		add := func(name, host, department string) string {
			id := world.owner.do("POST", "/api/trunks", map[string]any{
				"name": name, "template_id": "generic", "transport": "udp",
				"settings": map[string]any{"mode": "address", "host": host},
			}).want(t, 201, name).data()["id"].(string)
			world.owner.do("PUT", "/api/trunks/"+id+"/departments", map[string]any{
				"departments": []any{map[string]any{"department_id": department}},
			}).want(t, 200, "assign trunk")
			return id
		}
		sales := add("Sales carrier", "192.0.2.10", world.sales)
		main := add("Office carrier", "192.0.2.11", world.main)
		if multi {
			if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
				t.Fatal(err)
			}
		}
		check := func(person *client, name, id string) {
			trunks := person.do("GET", "/api/calls/filters", nil).want(t, 200, "filters").data()["trunks"].([]any)
			if len(trunks) != 1 || trunks[0].(map[string]any)["id"] != id || trunks[0].(map[string]any)["name"] != name {
				t.Errorf("want only %s (%s), got %v", name, id, trunks)
			}
		}
		check(world.mira, "Sales carrier", sales)
		check(ben, "Office carrier", main)
	})
}

func TestJournalHidesListenInCalls(t *testing.T) {
	eachCallBoundary(t, func(t *testing.T, db *store.DB, multi bool) {
		world := newJournalWorld(t, db)
		account := world.s.addUser(world.owner, "ben", world.sales, "user")
		extension := world.owner.do("POST", "/api/extensions", map[string]any{
			"number": "303", "name": "Ben", "account_id": account, "department_id": world.sales,
		}).want(t, 201, "supervisor").data()["id"].(string)
		world.s.addUser(world.owner, "eva", world.sales, "receptionist")
		world.s.addUser(world.owner, "uma", world.main, "manager")
		if multi {
			if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
				t.Fatal(err)
			}
		}
		ben := world.s.login("ben", "ben-password", "192.0.2.22")
		eva := world.s.login("eva", "eva-password", "192.0.2.23")
		uma := world.s.login("uma", "uma-password", "192.0.2.24")
		at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
		var records []engine.CallRecord
		add := func(id, department, from, mode, target string) {
			records = append(records, engine.CallRecord{ID: id, Direction: engine.DirectionInternal,
				DepartmentID: department, From: engine.Party{ExtensionID: from}, StartedAt: at, EndedAt: at.Add(time.Minute),
				Segments: []engine.Segment{{Kind: mode, Target: engine.Ref{Kind: "call", ID: target}, StartedAt: at, EndedAt: at.Add(time.Minute)}},
			})
		}
		for _, mode := range []string{"listen", "whisper", "barge"} {
			add(mode, world.sales, extension, mode, "callsales1")
		}
		add("office", world.main, world.office, "listen", "callmain1")
		add("cross", world.sales, extension, "listen", "callmain1")
		add("expired", world.sales, extension, "listen", "missing")
		if err := db.InTx(t.Context(), func(tx *store.Tx) error { return calling.WriteCalls(t.Context(), tx, records) }); err != nil {
			t.Fatal(err)
		}
		check := func(label string, person *client, want ...string) {
			t.Helper()
			list := person.do("GET", "/api/calls", nil).want(t, 200, label)
			if got := ids(list); !slices.Equal(got, want) || list.data()["total"] != float64(len(want)) {
				t.Errorf("%s: list %v, total %v, want %v", label, got, list.data()["total"], want)
			}
			page := person.do("GET", "/api/calls?limit=1&offset=1", nil).want(t, 200, label)
			if !slices.Equal(ids(page), want[1:2]) || page.data()["total"] != float64(len(want)) {
				t.Errorf("%s: second call %v, total %v", label, ids(page), page.data()["total"])
			}
			rows, err := exportfile.Read(person.do("GET", "/api/calls/export", nil).want(t, 200, label).raw, ',')
			if err != nil {
				t.Fatal(err)
			}
			var exported []string
			for _, row := range rows[1:] {
				exported = append(exported, row[0])
			}
			if !slices.Equal(exported, want) {
				t.Errorf("%s: export %v, want %v", label, exported, want)
			}
			for _, record := range records {
				reply := person.do("GET", "/api/calls/"+record.ID, nil)
				if slices.Contains(want, record.ID) {
					reply.want(t, 200, label+" reads "+record.ID)
				} else if reply.status != 404 || reply.code() != "call_not_found" {
					t.Errorf("%s reads %s: %d %s", label, record.ID, reply.status, reply.code())
				}
			}
		}
		check("receptionist", eva, "callsales2", "callsales1")
		check("supervisor", ben, "barge", "cross", "expired", "listen", "whisper")
		check("sales manager", world.mira, "barge", "listen", "whisper", "callsales2", "callsales1")
		check("office manager", uma, "office", "callmain1")
	})
}

func TestLiveMonitorAndDiversionFollowCallRights(t *testing.T) {
	eachCallBoundary(t, func(t *testing.T, db *store.DB, multi bool) {
		ctx := t.Context()
		dir := t.TempDir()
		source := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		plan, err := numbering.Get("DE")
		if err != nil {
			t.Fatal(err)
		}
		testPlan := *plan
		testPlan.EmergencyPlan.Numbers = []string{"493023125999"}
		routing := &engine.Routing{Plan: &testPlan, MultiCompany: multi,
			Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
			Trunks:    map[string]engine.Trunk{"1": {ID: "1", Enabled: true, Outbound: true, MainNumber: "+493023125000"}},
		}
		ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Millisecond})
		service, err := pbx.New(pbx.Options{ConfigDir: dir, Source: source, Control: &pbxControl{},
			Link: controlLink{ast}, Routing: engine.StaticRouting{R: routing}})
		if err != nil {
			t.Fatal(err)
		}
		service.Start(ctx)
		t.Cleanup(service.Stop)
		srv := newServerWith(t, db, nil, func(opts *Options) {
			opts.PBX = service
			opts.Supervisor = supervisor.New(db, nil, "en")
			opts.Supervisor.Monitor.Attach(service.Engine())
		})
		owner := srv.setup()
		main := defaultDepartment(t, owner)
		sales := srv.department(owner, "Sales")
		add := func(number, dept, account string, answerAfter time.Duration) (string, *fake.Phone) {
			id := owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": number, "department_id": dept, "account_id": account}).want(t, 201, number).data()["id"].(string)
			source.mu.Lock()
			source.users = append(source.users, engine.Extension{ID: id, Number: number, Name: number, DepartmentID: dept})
			source.devices = append(source.devices, engine.Device{ID: id, ExtensionID: id})
			source.mu.Unlock()
			return id, ast.AddPhone("dev-"+id, asterisk.Party{Number: number}, fake.Behaviour{AnswerAfter: answerAfter})
		}
		_, caller := add("201", main, "", 0)
		ringing, _ := add("202", main, srv.addUser(owner, "ben", main, "user"), 0)
		add("203", main, srv.addUser(owner, "mia", main, "manager"), time.Millisecond)
		owner.do("POST", "/api/roles", map[string]any{"key": "watcher", "name": "Watcher", "base_role": "group_admin",
			"permissions": []string{"call.view", "extension.view"}}).want(t, 201, "watcher")
		add("204", main, srv.addUser(owner, "eva", main, "watcher"), 0)
		peer, _ := add("205", main, "", time.Millisecond)
		emergencyExt, emergencyPhone := add("206", main, "", 0)
		salesExt, _ := add("301", sales, srv.addUser(owner, "uma", sales, "manager"), time.Millisecond)
		salesPeer, _ := add("302", sales, "", 0)
		_, salesCaller := add("303", sales, "", 0)
		if multi {
			if err := db.SetConfig(ctx, access.MultiCompanyKey, "1"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := service.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		ben := srv.login("ben", "ben-password", "192.0.2.21")
		mia := srv.login("mia", "mia-password", "192.0.2.22")
		eva := srv.login("eva", "eva-password", "192.0.2.23")
		uma := srv.login("uma", "uma-password", "192.0.2.24")
		refused := func(reply answer, status int, code string) {
			t.Helper()
			if reply.status != status || reply.code() != code {
				t.Errorf("want %d %s, got %d %s", status, code, reply.status, reply.code())
			}
		}
		monitor := func(person *client, id, extension string) answer {
			return person.do("POST", "/api/calls/"+id+"/monitor", map[string]any{"mode": "listen", "extension_id": extension})
		}
		divert := func(person *client, id, number, extension string) answer {
			return person.do("POST", "/api/calls/"+id+"/divert", map[string]any{"number": number, "extension_id": extension})
		}
		caller.Dial("202")
		id := waitLive(t, ben, func(call map[string]any) bool { return call["state"] == "ringing" })["id"].(string)
		refused(monitor(uma, id, ringing), 404, "call_not_found")
		refused(monitor(mia, id, ringing), 409, "call_not_answered")
		refused(monitor(ben, id, ringing), 409, "call_not_answered")
		refused(divert(uma, id, "301", ""), 404, "call_not_found")
		refused(divert(eva, id, "205", ""), 403, "permission_denied")
		refused(divert(mia, id, "205", salesExt), 404, "extension_not_found")
		refused(divert(ben, id, "205", peer), 404, "extension_not_found")
		divert(ben, id, "205", "").want(t, 200, "own ringing call")
		waitLive(t, owner, func(call map[string]any) bool { return call["id"] == id && call["state"] == "talking" })
		refused(monitor(uma, id, ringing), 404, "call_not_found")
		refused(monitor(mia, id, ringing), 409, "call_party_not_found")
		monitorID := monitor(mia, id, peer).want(t, 200, "listen").data()["call_id"].(string)
		waitLive(t, owner, func(call map[string]any) bool { return call["id"] == monitorID && call["state"] == "talking" })
		refused(monitor(eva, monitorID, ""), 404, "call_not_found")
		for person, want := range map[*client]bool{mia: true, owner: true, eva: false, uma: false} {
			live := ids(person.do("GET", "/api/calls/live", nil).want(t, 200, "live"))
			if slices.Contains(live, monitorID) != want || slices.Contains(live, id) != (person != uma) {
				t.Errorf("live calls %v, want monitor %s visible: %v", live, monitorID, want)
			}
		}
		salesCaller.Dial("302")
		other := waitLive(t, uma, func(call map[string]any) bool { return call["state"] == "ringing" })["id"].(string)
		refused(divert(mia, other, "205", ""), 404, "call_not_found")
		refused(divert(uma, other, "301", peer), 404, "extension_not_found")
		divert(uma, other, "301", salesPeer).want(t, 200, "control of the call and the selected extension")
		waitLive(t, uma, func(call map[string]any) bool { return call["id"] == other && call["state"] == "talking" })
		emergencyPhone.Dial("+493023125999")
		emergency := waitLive(t, owner, func(call map[string]any) bool { return call["emergency"] == true && call["state"] == "talking" })["id"].(string)
		refused(monitor(uma, emergency, emergencyExt), 404, "call_not_found")
		refused(monitor(mia, emergency, emergencyExt), 409, "monitor_emergency")
	})
}
