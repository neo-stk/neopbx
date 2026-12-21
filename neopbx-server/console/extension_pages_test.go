package console

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The routes the console's extension pages use on top of core calling.
// Numbers come from the Bundesnetzagentur's range for made-up numbers in
// Berlin.

func TestBulkCheckSaysWhatEachItemWouldDoAndMakesNothing(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.do("POST", "/api/extensions", map[string]any{"number": "300", "name": "Taken"}).want(t, 201, "extension")
		got := owner.do("POST", "/api/extensions/bulk/check", map[string]any{"items": []any{
			map[string]any{"number": "301", "name": "One"},
			map[string]any{"number": "301", "name": "Twin"},
			map[string]any{"number": "300", "name": "Old"},
			map[string]any{"number": "0815", "name": "Zero"},
			map[string]any{"number": "302", "name": "Two"},
		}}).want(t, 200, "check").data()
		want := []string{"301 ok", "301 number_taken", "300 number_taken", "0815 number_invalid", "302 ok"}
		items := got["items"].([]any)
		if len(items) != len(want) || got["valid"] != float64(2) {
			t.Fatalf("check %v", got)
		}
		for i, it := range items {
			v := it.(map[string]any)
			verdict := v["code"].(string)
			if v["ok"] == true {
				verdict = "ok"
			} else if v["error"] == "" {
				t.Errorf("item %d refused without a sentence: %v", i, v)
			}
			if line := fmt.Sprintf("%s %s", v["number"], verdict); line != want[i] || v["index"] != float64(i) {
				t.Errorf("item %d: %s, want %s", i, line, want[i])
			}
		}
		if n := len(owner.do("GET", "/api/extensions", nil).want(t, 200, "list").items()); n != 1 {
			t.Fatalf("the check left %d extensions", n)
		}
		if a := owner.do("GET", "/api/numbers/301", nil).want(t, 200, "lookup"); a.data()["free"] != true {
			t.Fatalf("the check kept 301: %s", a.raw)
		}
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		if strings.Count(string(log.raw), `"extension.created"`) != 1 {
			t.Errorf("the check wrote audit entries: %s", log.raw)
		}
	})
}

func TestBulkCheckRefusesADepartmentThePermissionDoesNotReach(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.171")
		got := gina.do("POST", "/api/extensions/bulk/check", map[string]any{"items": []any{
			map[string]any{"number": "301", "name": "Sales", "department_id": sales},
			map[string]any{"number": "201", "name": "Head office", "department_id": main},
		}}).want(t, 200, "check").data()
		items := got["items"].([]any)
		if items[0].(map[string]any)["ok"] != true || items[1].(map[string]any)["code"] != "permission_denied" || got["valid"] != float64(1) {
			t.Fatalf("check %v", got)
		}
	})
}

func TestExtensionListFiltersByAccountStateAndLink(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		uid := s.addUser(owner, "ursula", main, "user")
		owner.do("PATCH", "/api/users/"+uid, map[string]any{"first_name": "Ursula", "last_name": "Brandt"}).want(t, 200, "name")
		linked := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Desk 201", "account_id": uid}).
			want(t, 201, "linked").data()
		if linked["account_name"] != "Ursula Brandt" {
			t.Fatalf("account name %v", linked["account_name"])
		}
		owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Lobby", "enabled": false}).want(t, 201, "lobby")
		owner.do("POST", "/api/extensions", map[string]any{"number": "203", "name": "Store room"}).want(t, 201, "store room")
		for query, want := range map[string]string{
			"account_id=" + uid: "201",
			"linked=true":       "201",
			"linked=false":      "202,203",
			"enabled=false":     "202",
			"enabled=true":      "201,203",
			"":                  "201,202,203",
		} {
			list := owner.do("GET", "/api/extensions?"+query, nil).want(t, 200, query).items()
			var got []string
			for _, it := range list {
				x := it.(map[string]any)
				got = append(got, x["number"].(string))
				if x["number"] != "201" && x["account_name"] != "" {
					t.Errorf("%s: an extension without an account has a name %v", query, x["account_name"])
				}
			}
			if strings.Join(got, ",") != want {
				t.Errorf("?%s lists %v, want %s", query, got, want)
			}
		}
		for _, bad := range []string{"enabled=maybe", "linked=2x", "account_id=x"} {
			if a := owner.do("GET", "/api/extensions?"+bad, nil); a.status != 400 || a.code() != "filter_invalid" {
				t.Errorf("?%s: %d %s", bad, a.status, a.raw)
			}
		}
	})
}

func TestNumberSpaceShowsTheFreeRunsAndTheDepartmentsRange(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		for _, n := range []string{"100", "101", "105", "2000"} {
			owner.do("POST", "/api/extensions", map[string]any{"number": n, "name": "Ext " + n}).want(t, 201, n)
		}
		sp := owner.do("GET", "/api/numbers/space", nil).want(t, 200, "space").data()
		var runs []string
		for _, r := range sp["ranges"].([]any) {
			m := r.(map[string]any)
			runs = append(runs, fmt.Sprintf("%s-%s:%v", m["start"], m["end"], m["count"]))
		}
		// 110 and 112 are Germany's emergency numbers: nobody gets them.
		if strings.Join(runs, " ") != "102-104:3 106-109:4 111-111:1 113-999:887" ||
			sp["taken"] != float64(3) || sp["reserved"] != float64(2) || sp["free"] != float64(895) ||
			sp["start"] != "100" || sp["end"] != "999" || sp["own_range"] != false {
			t.Fatalf("space %v", sp)
		}

		// The list of the space filters by the start of the number and by
		// the owner's name.
		for query, want := range map[string]int{"q=10": 3, "q=2000": 1, "q=ext%20105": 1, "kind=extension": 4, "kind=queue": 0} {
			if got := len(owner.do("GET", "/api/numbers?"+query, nil).want(t, 200, query).items()); got != want {
				t.Errorf("?%s lists %d numbers, want %d", query, got, want)
			}
		}

		sales := s.department(owner, "Sales")
		owner.do("PATCH", "/api/departments/"+sales, map[string]any{"number_range_start": "300", "number_range_end": "309"}).
			want(t, 200, "range")
		owner.do("POST", "/api/extensions", map[string]any{"number": "303", "name": "Sales", "department_id": sales}).want(t, 201, "303")
		sp = owner.do("GET", "/api/numbers/space?department_id="+sales, nil).want(t, 200, "sales space").data()
		if sp["own_range"] != true || sp["start"] != "300" || sp["free"] != float64(9) || len(sp["ranges"].([]any)) != 2 {
			t.Fatalf("sales space %v", sp)
		}
		if a := owner.do("GET", "/api/numbers?department_id="+sales, nil).want(t, 200, "sales numbers"); len(a.items()) != 1 {
			t.Errorf("numbers of Sales: %s", a.raw)
		}

		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.172")
		// A department out of reach is not there (P23, #373).
		if a := gina.do("GET", "/api/numbers/space?department_id="+defaultDepartment(t, owner), nil); a.status != 404 || a.code() != "department_not_found" {
			t.Errorf("the space of a department the account cannot see: %d %s", a.status, a.raw)
		}

		// The runs are paged (#373).
		sp = owner.do("GET", "/api/numbers/space?runs_limit=2&runs_offset=1", nil).want(t, 200, "a page of runs").data()
		if runs := sp["ranges"].([]any); len(runs) != 2 || runs[0].(map[string]any)["start"] != "106" || sp["ranges_total"] != float64(5) {
			t.Fatalf("a page of runs %v", sp)
		}
		if a := owner.do("GET", "/api/numbers/space?runs_limit=0", nil); a.status != 400 || a.code() != "invalid_page" {
			t.Errorf("no runs: %d %s", a.status, a.raw)
		}
	})
}

func TestDIDsListByDestination(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}}).want(t, 201, "trunk").data()["id"].(string)
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "extension").data()["id"].(string)
		dest := map[string]any{"kind": "extension", "id": ext}
		owner.do("POST", "/api/dids", map[string]any{"number": "+493023125001", "trunk_id": trunk, "destination": dest}).want(t, 201, "did 1")
		owner.do("POST", "/api/dids", map[string]any{"number": "+493023125002", "trunk_id": trunk}).want(t, 201, "did 2")
		owner.do("POST", "/api/dids", map[string]any{"number": "+493023125003", "trunk_id": trunk, "destination": dest}).want(t, 201, "did 3")
		list := owner.do("GET", "/api/dids?destination_kind=extension&destination_id="+ext, nil).want(t, 200, "to the extension")
		var got []string
		for _, it := range list.items() {
			got = append(got, it.(map[string]any)["number"].(string))
		}
		if strings.Join(got, ",") != "+493023125001,+493023125003" || list.data()["total"] != float64(2) {
			t.Fatalf("DIDs to the extension: %s", list.raw)
		}
		if n := len(owner.do("GET", "/api/dids", nil).want(t, 200, "all").items()); n != 3 {
			t.Errorf("all DIDs: %d", n)
		}
		for _, bad := range []string{"destination_kind=extension", "destination_id=" + ext, "destination_kind=moon&destination_id=1"} {
			if a := owner.do("GET", "/api/dids?"+bad, nil); a.status != 400 || a.code() != "filter_invalid" {
				t.Errorf("?%s: %d %s", bad, a.status, a.raw)
			}
		}
	})
}

func TestDIDsAndRegistrationsKeepToTheDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}}).want(t, 201, "trunk").data()["id"].(string)
		head := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "head").data()["id"].(string)
		own := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Sales desk", "department_id": sales}).
			want(t, 201, "sales").data()["id"].(string)
		owner.stepUp(ownerPassword) // adding a device hands out a SIP login (#372)
		owner.do("POST", "/api/devices", map[string]any{"extension_id": head, "name": "Desk"}).want(t, 201, "head desk")
		salesDesk := owner.do("POST", "/api/devices", map[string]any{"extension_id": own, "name": "Desk"}).want(t, 201, "sales desk").data()["id"].(string)
		owner.do("POST", "/api/dids", map[string]any{"number": "+493023125001", "trunk_id": trunk,
			"destination": map[string]any{"kind": "extension", "id": head}}).want(t, 201, "did")

		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.173")
		if a := gina.do("GET", "/api/dids?destination_kind=extension&destination_id="+head, nil).want(t, 200, "dids"); len(a.items()) != 0 {
			t.Errorf("a group admin of Sales sees the head office's DIDs: %s", a.raw)
		}
		reg := gina.do("GET", "/api/devices/registrations", nil).want(t, 200, "registrations").data()
		items := reg["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["device_id"] != salesDesk {
			t.Errorf("a group admin of Sales sees the registrations of %v", items)
		}
	})
}

func TestNewDeviceSaysWhereToRegister(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_SIP_PORT": "5070", "NEOPBX_SIP_TLS_PORT": "5071"})
		owner := s.setup()
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "extension").data()["id"].(string)
		for transport, port := range map[string]float64{"udp": 5070, "tcp": 5070, "tls": 5071} {
			owner.stepUp(ownerPassword) // adding a device hands out a SIP login (#372)
			dev := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Phone " + transport, "transport": transport}).
				want(t, 201, transport).data()
			if dev["sip_port"] != port || dev["sip_server"] == "" || strings.Contains(dev["sip_server"].(string), ":") {
				t.Errorf("%s: server %v port %v", transport, dev["sip_server"], dev["sip_port"])
			}
		}
		web := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Browser", "kind": "web"}).want(t, 201, "web").data()
		if web["sip_port"] != float64(0) {
			t.Errorf("a web device's port %v", web["sip_port"])
		}
	})
}

func TestDeviceRegistrationsFollowTheEndpointEvents(t *testing.T) {
	// Without Asterisk nothing is known.
	off := newServer(t, storetest.Migrated(t), nil)
	o := off.setup()
	ext := o.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "extension").data()["id"].(string)
	o.stepUp(ownerPassword) // adding a device hands out a SIP login (#372)
	o.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Desk"}).want(t, 201, "device")
	got := o.do("GET", "/api/devices/registrations", nil).want(t, 200, "off").data()
	if got["asterisk"] != "off" || len(got["items"].([]any)) != 1 || got["items"].([]any)[0].(map[string]any)["state"] != "unknown" {
		t.Fatalf("without Asterisk: %v", got)
	}

	dir := t.TempDir()
	link := &pbxLink{Fake: fake.New(intclock.Real(), fake.Options{}), out: make(chan asterisk.Event, 16)}
	svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: &pbxSource{dir: dir}, Control: &pbxControl{}, Link: link})
	if err != nil {
		t.Fatal(err)
	}
	svc.Start(context.Background())
	t.Cleanup(svc.Stop)
	s := newPBXServer(t, svc)
	owner := s.setup()
	ext = owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Anna"}).want(t, 201, "extension").data()["id"].(string)
	owner.stepUp(ownerPassword) // adding a device hands out a SIP login (#372)
	desk := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Desk"}).want(t, 201, "desk").data()
	app := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "App", "kind": "app"}).want(t, 201, "app").data()
	other := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Ben"}).want(t, 201, "other").data()["id"].(string)
	owner.do("POST", "/api/devices", map[string]any{"extension_id": other, "name": "Desk"}).want(t, 201, "other desk")

	states := func() string {
		got := owner.do("GET", "/api/devices/registrations?extension_id="+ext, nil).want(t, 200, "registrations").data()
		var out []string
		for _, it := range got["items"].([]any) {
			m := it.(map[string]any)
			out = append(out, fmt.Sprintf("%s=%s", m["device_id"], m["state"]))
		}
		return fmt.Sprintf("%s %s", got["asterisk"], strings.Join(out, " "))
	}
	waitFor := func(want string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			got := states()
			if got == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("registrations %q, want %q", got, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	deskID, appID := desk["id"].(string), app["id"].(string)
	waitFor(fmt.Sprintf("connected %s=offline %s=offline", deskID, appID))
	link.out <- asterisk.EndpointStateChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: desk["sip_username"].(string), State: asterisk.EndpointOnline}}
	waitFor(fmt.Sprintf("connected %s=online %s=offline", deskID, appID))
	link.out <- asterisk.EndpointStateChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: desk["sip_username"].(string), State: asterisk.EndpointOffline}}
	waitFor(fmt.Sprintf("connected %s=offline %s=offline", deskID, appID))
	link.out <- asterisk.ConnectionLost{}
	waitFor(fmt.Sprintf("disconnected %s=unknown %s=unknown", deskID, appID))
}
