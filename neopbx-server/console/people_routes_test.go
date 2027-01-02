package console

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	intclock "github.com/neo-stk/neopbx/neopbx-server/internal/clock"
	"github.com/neo-stk/neopbx/neopbx-server/pbx"
	"github.com/neo-stk/neopbx/neopbx-server/voicemail"
)

// The People page's routes (docs/people.md): every account with its
// extension, its devices and whether a call reaches it now, joined under
// the permissions of the routes each part comes from.

// peopleLine is one person of an answer as "username reach".
func peopleLine(items []any) string {
	var out []string
	for _, it := range items {
		p := it.(map[string]any)
		out = append(out, fmt.Sprintf("%s=%s", p["user"].(map[string]any)["username"], p["reach"]))
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

func TestPeopleSaysWhoCanBeReachedFromTheEndpointEvents(t *testing.T) {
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
	main := defaultDepartment(t, owner)
	owner.stepUp(ownerPassword) // adding a device hands out a SIP login (#372)
	ext := func(user, number string) string {
		uid := s.addUser(owner, user, main, "user")
		return owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": user, "account_id": uid}).
			want(t, 201, "extension "+number).data()["id"].(string)
	}
	anna := ext("anna", "201")
	desk := owner.do("POST", "/api/devices", map[string]any{"extension_id": anna, "name": "Desk"}).want(t, 201, "anna desk").data()
	ben := ext("ben", "202")
	owner.do("POST", "/api/devices", map[string]any{"extension_id": ben, "name": "Desk"}).want(t, 201, "ben desk")
	ext("cara", "203")
	s.addUser(owner, "dora", main, "user")
	off := ext("emil", "204")
	owner.do("POST", "/api/devices", map[string]any{"extension_id": off, "name": "Desk"}).want(t, 201, "emil desk")
	owner.do("PATCH", "/api/extensions/"+off, map[string]any{"enabled": false}).want(t, 200, "emil off")
	directNumber(t, owner, main, anna, "+493023125201")

	wait := func(query, want string) map[string]any {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			got := owner.do("GET", "/api/people"+query, nil).want(t, 200, "people").data()
			if line := peopleLine(got["items"].([]any)); line == want {
				return got
			} else if time.Now().After(deadline) {
				t.Fatalf("people%s: %s, want %s", query, line, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	wait("", "anna=unreachable ben=unreachable cara=no_device dora=no_extension emil=extension_off olivia=no_extension")
	link.out <- asterisk.EndpointStateChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: desk["sip_username"].(string), State: asterisk.EndpointOnline}}
	got := wait("", "anna=reachable ben=unreachable cara=no_device dora=no_extension emil=extension_off olivia=no_extension")
	counts := got["counts"].(map[string]any)
	if got["engine"] != "connected" || counts["everyone"] != float64(6) || counts["reachable"] != float64(1) ||
		counts["unreachable"] != float64(1) || counts["no_device"] != float64(1) {
		t.Fatalf("counts %v engine %v", counts, got["engine"])
	}
	homeAgrees(t, owner, 1, 3, 1, 1)
	wait("?reach=unreachable", "ben=unreachable")
	wait("?reach=no_device", "cara=no_device")
	wait("?q=202", "ben=unreachable")
	wait("?q=23125201", "anna=reachable")
	ensureBoxes(t, s.db)
	one := owner.do("GET", "/api/people/"+s.userID(owner, "anna"), nil).want(t, 200, "anna").data()
	x := one["extension"].(map[string]any)
	devices := one["devices"].([]any)
	if x["number"] != "201" || len(devices) != 1 || devices[0].(map[string]any)["state"] != "online" ||
		fmt.Sprint(one["direct_numbers"]) != "[+493023125201]" || one["voicemail_box_id"] == "" || one["engine"] != "connected" {
		t.Fatalf("anna %v", one)
	}
	if a := owner.do("GET", "/api/people?reach=lost", nil); a.status != 400 || a.code() != "filter_invalid" {
		t.Fatalf("a bad filter: %d %s", a.status, a.raw)
	}
	// Without a connection nobody's reach is known
	link.out <- asterisk.ConnectionLost{}
	wait("", "anna=unknown ben=unknown cara=no_device dora=no_extension emil=extension_off olivia=no_extension")
	homeAgrees(t, owner, -1, -1, 0, 1)
	if one := owner.do("GET", "/api/people/"+s.userID(owner, "anna"), nil).want(t, 200, "anna").data(); one["engine"] != "disconnected" {
		t.Fatalf("anna's page says the engine is %v", one["engine"])
	}
}

// Each part of a person follows the permission in the extension's
// department, also when the caller holds it elsewhere: kim manages Sales
// (numbers, devices) and in Support sees accounts and extensions only.
// Sam's extension is in Support, his direct number in Sales.
func TestPeopleShowsEachPartUnderThePermissionOfItsDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		sales := s.department(owner, "Sales")
		support := s.department(owner, "Support")
		owner.do("POST", "/api/roles", map[string]any{
			"key": "extensions_only", "name": "Extensions only", "base_role": "manager",
			"permissions": []string{"account.view", "extension.view"},
		}).want(t, 201, "extensions_only role")
		s.addUser(owner, "kim", sales, "manager")
		owner.do("PUT", "/api/departments/"+support+"/members/"+s.userID(owner, "kim"), map[string]any{"role": "extensions_only"}).
			want(t, 200, "kim in support")
		sid := s.addUser(owner, "sam", support, "user")
		owner.stepUp(ownerPassword)
		x := owner.do("POST", "/api/extensions", map[string]any{"number": "401", "name": "Sam", "account_id": sid, "department_id": support}).
			want(t, 201, "sam's extension").data()["id"].(string)
		directNumber(t, owner, sales, x, "+493023125401")
		kim := s.login("kim", "kim-password", "192.0.2.174")

		sam := kim.do("GET", "/api/people/"+sid, nil).want(t, 200, "sam").data()
		if sam["extension"] == nil || sam["direct_numbers"] != nil || sam["devices"] != nil || sam["reach"] != "unknown" {
			t.Fatalf("kim sees sam as %v", sam)
		}
		list := kim.do("GET", "/api/people", nil).want(t, 200, "kim's people").data()
		if line := peopleLine(list["items"].([]any)); line != "kim=no_extension sam=unknown" {
			t.Fatalf("kim's people: %s", line)
		}
		if counts := list["counts"].(map[string]any); counts["no_device"] != float64(0) {
			t.Fatalf("kim's counts tell that sam has no device: %v", counts)
		}
		for _, q := range []string{"?reach=no_device", "?q=23125401"} {
			if a := kim.do("GET", "/api/people"+q, nil).want(t, 200, q); len(a.items()) != 0 {
				t.Fatalf("people%s for kim: %s", q, a.raw)
			}
		}
		// The owner sees it all, so the parts are there to hide
		all := owner.do("GET", "/api/people/"+sid, nil).want(t, 200, "sam for the owner").data()
		if fmt.Sprint(all["direct_numbers"]) != "[+493023125401]" || all["reach"] != "no_device" {
			t.Fatalf("the owner sees sam as %v", all)
		}
	})
}

// homeAgrees checks that Admin Home counts people by the People page's
// rule: its figure (reachable of count, none while the reach is unknown)
// and its item for those who cannot be reached, with the People filter
// that lists them.
func homeAgrees(t *testing.T, owner *client, reachable, count, offline, noDevice int) {
	t.Helper()
	home := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
	fig, _ := home["figures"].(map[string]any)["people"].(map[string]any)
	if reachable < 0 {
		if fig != nil {
			t.Fatalf("home people figure %v while the reach is unknown", fig)
		}
	} else if fig == nil || fig["reachable"] != float64(reachable) || fig["count"] != float64(count) {
		t.Fatalf("home people figure %v, want %d of %d", fig, reachable, count)
	}
	var item map[string]any
	for _, it := range home["attention"].([]any) {
		if m := it.(map[string]any); m["kind"] == "people_unreachable" {
			item = m
		}
	}
	href := "/admin/people?reach=unreachable"
	if offline == 0 {
		href = "/admin/people?reach=no_device"
	}
	d, _ := item["details"].(map[string]any)
	if item == nil || item["count"] != float64(offline+noDevice) || d["offline"] != fmt.Sprint(offline) ||
		d["no_device"] != fmt.Sprint(noDevice) || item["href"] != href {
		t.Fatalf("home people item %v, want %d offline and %d without a device, link %s", item, offline, noDevice, href)
	}
}

// directNumber gives an extension a DID on a new trunk of the department.
func directNumber(t *testing.T, owner *client, department, extension, number string) {
	t.Helper()
	trunk := owner.do("POST", "/api/trunks", map[string]any{
		"name": "Carrier " + number, "template_id": "generic", "transport": "udp", "enabled": false,
		"settings": map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai"},
	}).want(t, 201, "trunk").data()["id"].(string)
	owner.do("PUT", "/api/trunks/"+trunk+"/departments", map[string]any{
		"departments": []map[string]any{{"department_id": department}},
	}).want(t, 200, "trunk departments")
	owner.do("POST", "/api/dids", map[string]any{"number": number, "trunk_id": trunk, "department_id": department,
		"destination": map[string]any{"kind": "extension", "id": extension}}).want(t, 201, "did")
}

// ensureBoxes makes the extensions' voicemail boxes, as the voicemail
// part does when it reloads.
func ensureBoxes(t *testing.T, db *store.DB) {
	t.Helper()
	if _, err := voicemail.EnsureBoxes(context.Background(), db, "none", time.Now()); err != nil {
		t.Fatal(err)
	}
}

// userID finds an account's id by its username.
func (s *server) userID(by *client, username string) string {
	s.t.Helper()
	for _, it := range by.do("GET", "/api/users?q="+username, nil).want(s.t, 200, "users").items() {
		if u := it.(map[string]any); u["username"] == username {
			return u["id"].(string)
		}
	}
	s.t.Fatalf("no account %s", username)
	return ""
}

func TestPeopleShowsADepartmentAdminOnlyTheirDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		s.addUser(owner, "gina", sales, "group_admin")
		sid := s.addUser(owner, "sam", sales, "user")
		hid := s.addUser(owner, "hugo", main, "user")
		owner.stepUp(ownerPassword)
		for uid, number := range map[string]string{sid: "301", hid: "201"} {
			dept := sales
			if uid == hid {
				dept = main
			}
			x := owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": number, "account_id": uid, "department_id": dept}).
				want(t, 201, "extension "+number).data()["id"].(string)
			owner.do("POST", "/api/devices", map[string]any{"extension_id": x, "name": "Desk"}).want(t, 201, "desk "+number)
		}
		gina := s.login("gina", "gina-password", "192.0.2.172")
		got := gina.do("GET", "/api/people", nil).want(t, 200, "gina's people").data()
		if line := peopleLine(got["items"].([]any)); line != "gina=no_extension sam=unknown" {
			t.Fatalf("gina sees %s", line)
		}
		if a := gina.do("GET", "/api/people/"+hid, nil); a.status != 404 {
			t.Fatalf("gina reads a head office account: %d %s", a.status, a.raw)
		}
		if a := gina.do("GET", "/api/people?department_id="+main, nil).want(t, 200, "other department"); len(a.items()) != 0 {
			t.Fatalf("a department outside the scope lists %s", a.raw)
		}
		if a := gina.do("GET", "/api/people?q=201", nil).want(t, 200, "search"); len(a.items()) != 0 {
			t.Fatalf("a search finds a head office number: %s", a.raw)
		}
		sam := gina.do("GET", "/api/people/"+sid, nil).want(t, 200, "sam").data()
		if sam["extension"].(map[string]any)["number"] != "301" || len(sam["devices"].([]any)) != 1 {
			t.Fatalf("sam %v", sam)
		}
		// Hugo joins Sales too: gina sees his account, but not his
		// extension in Head office, as GET /api/extensions would not
		owner.do("PUT", "/api/departments/"+sales+"/members/"+hid, map[string]any{"role": "user"}).want(t, 200, "hugo joins sales")
		hugo := gina.do("GET", "/api/people/"+hid, nil).want(t, 200, "hugo").data()
		if hugo["extension"] != nil || hugo["devices"] != nil || hugo["reach"] != "no_extension" {
			t.Fatalf("gina sees hugo's head office extension: %v", hugo)
		}
		// A user's role has no account.view: the route refuses
		s.addUser(owner, "ulla", sales, "user")
		ulla := s.login("ulla", "ulla-password", "192.0.2.173")
		if a := ulla.do("GET", "/api/people", nil); a.status != 403 {
			t.Fatalf("a user lists people: %d %s", a.status, a.raw)
		}
	})
}

func TestPeopleLeavesOutWhatTheCallersPanelAccessHides(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		mid := s.addUser(owner, "mona", main, "manager")
		uid := s.addUser(owner, "udo", main, "user")
		owner.stepUp(ownerPassword)
		x := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Udo", "account_id": uid}).want(t, 201, "extension").data()["id"].(string)
		owner.do("POST", "/api/devices", map[string]any{"extension_id": x, "name": "Desk"}).want(t, 201, "desk")
		directNumber(t, owner, main, x, "+493023125201")
		ensureBoxes(t, s.db)
		mona := s.login("mona", "mona-password", "192.0.2.174")
		full := mona.do("GET", "/api/people/"+uid, nil).want(t, 200, "full").data()
		if full["extension"] == nil || full["devices"] == nil || full["direct_numbers"] == nil || full["voicemail_box_id"] == "" {
			t.Fatalf("the manager misses a part: %v", full)
		}
		cap := func(sections map[string]any) map[string]any {
			t.Helper()
			owner.do("PUT", "/api/users/"+mid+"/panel-access", map[string]any{"sections": sections}).want(t, 200, "panel access")
			return mona.do("GET", "/api/people/"+uid, nil).want(t, 200, "capped").data()
		}
		got := cap(map[string]any{"phones": "none"})
		if got["devices"] != nil || got["reach"] != "unknown" || got["extension"] == nil {
			t.Fatalf("without device.view: %v", got)
		}
		got = cap(map[string]any{"numbers": "none", "voicemail": "none"})
		if got["direct_numbers"] != nil || got["voicemail_box_id"] != "" || got["devices"] == nil {
			t.Fatalf("without number.view and voicemail.view: %v", got)
		}
		got = cap(map[string]any{"extensions": "none"})
		if got["extension"] != nil || got["devices"] != nil || got["reach"] != "unknown" {
			t.Fatalf("without extension.view: %v", got)
		}
	})
}

func TestPeopleKeepsEachCompanyToItself(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		other := s.department(owner, "Nordlicht")
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		s.addUser(owner, "mia", main, "manager")
		s.addUser(owner, "nils", other, "manager")
		nid := s.addUser(owner, "nora", other, "user")
		mia := s.login("mia", "mia-password", "192.0.2.175")
		if line := peopleLine(mia.do("GET", "/api/people", nil).want(t, 200, "mia").items()); strings.Contains(line, "nils") || strings.Contains(line, "nora") {
			t.Fatalf("one company sees the other: %s", line)
		}
		if a := mia.do("GET", "/api/people/"+nid, nil); a.status != 404 {
			t.Fatalf("one company reads the other's account: %d %s", a.status, a.raw)
		}
		nils := s.login("nils", "nils-password", "192.0.2.176")
		if line := peopleLine(nils.do("GET", "/api/people", nil).want(t, 200, "nils").items()); line != "nils=no_extension nora=no_extension" {
			t.Fatalf("nils sees %s", line)
		}
	})
}
