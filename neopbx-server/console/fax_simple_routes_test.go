package console

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/pbxcli"
)

// Fax without setup: the routes, through the whole pipeline.

func boxOf(t *testing.T, items []any, kind string) map[string]any {
	t.Helper()
	for _, it := range items {
		b := it.(map[string]any)
		if b["kind"] == kind && b["automatic"] == true {
			return b
		}
	}
	t.Fatalf("no automatic box of kind %s in %v", kind, items)
	return nil
}

func newTrunk(t *testing.T, owner *client) string {
	t.Helper()
	return owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
		"settings": map[string]any{"mode": "address", "host": "198.51.100.7"}}).want(t, 201, "trunk").data()["id"].(string)
}

// A person new to the server has their own box with no admin action, and
// sends with nothing but a number and a file. Their box cannot be deleted
// or given away; a box made by hand needs only a name and who reads it.
func TestANewPersonFaxesWithoutSetup(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		ben := s.addUser(owner, "ben", main, "user")
		tinaID := s.addUser(owner, "tina", sales, "user")
		benExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension").data()["id"].(string)

		b := s.login("ben", "ben-password", "192.0.2.201")
		own := boxOf(t, b.do("GET", "/api/fax/boxes", nil).want(t, 200, "ben's boxes").items(), "user")
		if own["extension_id"] != benExt || own["name"] != "ben" || own["department_id"] != main {
			t.Errorf("ben's own box %v", own)
		}
		if got := boxOf(t, b.do("GET", "/api/fax/boxes?sendable=true", nil).want(t, 200, "ben sends from").items(), "user"); got["id"] != own["id"] {
			t.Errorf("ben may send from %v", got)
		}
		sent := b.sendFax(map[string]string{"number": "030 23125950"}, faxPNG()).want(t, 201, "a fax without a box").data()
		if sent["box_id"] != own["id"] || sent["status"] != "queued" {
			t.Errorf("the fax %v", sent)
		}
		// The send limit is a setting (#490): with 1, ben's next fax waits.
		if a := owner.do("PATCH", "/api/fax/settings", map[string]any{"max_faxes_per_10_minutes": 0}); a.status != 422 || a.code() != "fax_settings_invalid" {
			t.Errorf("a limit of 0: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/fax/settings", map[string]any{"max_faxes_per_10_minutes": 1}).want(t, 200, "a limit of 1")
		if a := b.sendFax(map[string]string{"number": "030 23125950"}, faxPNG()); a.status != 429 || a.code() != "fax_rate_limited" || a.header.Get("Retry-After") == "" {
			t.Errorf("ben's second fax with a limit of 1: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/fax/settings", map[string]any{"max_faxes_per_10_minutes": 30}).want(t, 200, "the limit back")
		tina := s.login("tina", "tina-password", "192.0.2.202")
		if a := tina.sendFax(map[string]string{"number": "030 23125950"}, faxPNG()); a.status != 409 || a.code() != "fax_no_extension" {
			t.Errorf("tina without an extension: %d %s", a.status, a.raw)
		}

		id := own["id"].(string)
		if a := owner.do("DELETE", "/api/fax/boxes/"+id, nil); a.status != 409 || a.code() != "fax_box_automatic" {
			t.Errorf("deleting ben's box: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/fax/boxes/"+id, map[string]any{"kind": "shared"}); a.status != 409 || a.code() != "fax_box_automatic" {
			t.Errorf("giving ben's box away: %d %s", a.status, a.raw)
		}
		if got := owner.do("PATCH", "/api/fax/boxes/"+id, map[string]any{"header": "Fernhill IT"}).want(t, 200, "header").data(); got["name"] != "ben" || got["header"] != "Fernhill IT" {
			t.Errorf("after a header %v", got)
		}
		// Only a name and who reads it: a person's box goes into their
		// extension's department.
		tinaExt := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Tina", "account_id": tinaID, "department_id": sales}).
			want(t, 201, "tina's extension").data()["id"].(string)
		made := owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Tina's orders", "kind": "user", "extension_id": tinaExt}).want(t, 201, "a box for tina").data()
		if made["department_id"] != sales || made["automatic"] != false || made["mail_members"] != true {
			t.Errorf("tina's box %v", made)
		}
		if a := owner.do("POST", "/api/fax/boxes", map[string]any{"kind": "shared"}); a.status != 422 || a.code() != "fax_box_invalid" {
			t.Errorf("a box without a name: %d %s", a.status, a.raw)
		}

		// A department with nothing but its own box is deleted with it.
		projects := s.department(owner, "Projects")
		owner.do("GET", "/api/fax/boxes", nil).want(t, 200, "boxes")
		var n int
		_ = db.QueryRow(t.Context(), `SELECT COUNT(*) FROM fax_boxes WHERE department_id = ?`, projects).Scan(&n)
		if n != 1 {
			t.Fatalf("projects has %d boxes", n)
		}
		// While its box holds a fax, the department is not empty.
		fx, err := db.Insert(t.Context(), `INSERT INTO faxes (box_id, department_id, direction, status, created_at)
			SELECT id, department_id, 'in', 'received', ? FROM fax_boxes WHERE department_id = ?`, store.TimeValue(time.Now()), projects)
		if err != nil {
			t.Fatal(err)
		}
		if a := owner.do("DELETE", "/api/departments/"+projects, nil); a.status != 409 || a.code() != "department_has_faxes" {
			t.Errorf("deleting a department whose box holds a fax: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/faxes/"+strconv.FormatInt(fx, 10), nil).want(t, 200, "the fax goes")
		owner.do("DELETE", "/api/departments/"+projects, nil).want(t, 200, "delete projects")
	})
}

// Receiving on a number is one switch: without a box it picks the
// person's own when the number leads straight to one, else the
// department's; every new number listens as the setting says; the
// number's own answers say whether and where it takes faxes.
func TestANumberTakesFaxesWithOneSwitch(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		benExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension").data()["id"].(string)
		trunk := newTrunk(t, owner)
		toBen := map[string]any{"kind": "extension", "id": benExt}

		if got := owner.do("GET", "/api/fax/settings", nil).want(t, 200, "settings").data(); got["detect_new_numbers"] != "all" {
			t.Fatalf("a new server's settings %v", got)
		}
		direct := owner.do("POST", "/api/dids", map[string]any{"number": "+493023125021", "trunk_id": trunk, "destination": toBen}).want(t, 201, "ben's number").data()
		office := owner.do("POST", "/api/dids", map[string]any{"number": "+493023125022", "trunk_id": trunk}).want(t, 201, "a number").data()
		if x, _ := direct["fax_detection"].(map[string]any); x == nil || x["box_name"] != "ben" {
			t.Errorf("ben's number takes faxes into %v", direct["fax_detection"])
		}
		if x, _ := office["fax_detection"].(map[string]any); x == nil || x["box_name"] != "Head office" {
			t.Errorf("a number of the office takes faxes into %v", office["fax_detection"])
		}
		for _, it := range owner.do("GET", "/api/dids", nil).want(t, 200, "numbers").items() {
			if it.(map[string]any)["fax_detection"] == nil {
				t.Errorf("the list says %v takes no faxes", it)
			}
		}
		// The setting is off: a new number does not listen, and says so.
		if got := owner.do("PATCH", "/api/fax/settings", map[string]any{"detect_new_numbers": "off"}).want(t, 200, "off").data(); got["detect_new_numbers"] != "off" {
			t.Errorf("settings %v", got)
		}
		if a := owner.do("PATCH", "/api/fax/settings", map[string]any{"detect_new_numbers": "sometimes"}); a.status != 422 || a.code() != "fax_settings_invalid" {
			t.Errorf("a value that does not exist: %d %s", a.status, a.raw)
		}
		quiet := owner.do("POST", "/api/dids", map[string]any{"number": "+493023125023", "trunk_id": trunk, "destination": toBen}).want(t, 201, "a quiet number").data()
		if quiet["fax_detection"] != nil {
			t.Errorf("a number entered while the setting is off listens: %v", quiet["fax_detection"])
		}
		if got := owner.do("GET", "/api/dids/"+quiet["id"].(string), nil).want(t, 200, "read").data(); got["fax_detection"] != nil {
			t.Errorf("read: %v", got["fax_detection"])
		}
		// One switch, no box: the answer names the box it picked.
		got := owner.do("PUT", "/api/fax/detection/"+quiet["id"].(string), map[string]any{}).want(t, 200, "switch on").data()
		if got["box_name"] != "ben" {
			t.Errorf("the switch picked %v", got)
		}
		owner.do("DELETE", "/api/fax/detection/"+office["id"].(string), nil).want(t, 200, "switch off")
		got = owner.do("PUT", "/api/fax/detection/"+office["id"].(string), map[string]any{}).want(t, 200, "switch on again").data()
		if got["box_name"] != "Head office" {
			t.Errorf("the switch picked %v for a number of nobody", got)
		}
		var audits int
		_ = db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'fax_detection.set' AND via = 'system'`).Scan(&audits)
		if audits != 2 {
			t.Errorf("%d audit entries for new numbers", audits)
		}
	})
}

// A person's numbers take faxes into their own box in one step (#1300),
// in two departments: an admin of one department changes the numbers of
// that department only, and the switch changes all of a person's numbers
// or none.
func TestAPersonsNumbersTakeFaxesInOneStep(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		owner.do("PATCH", "/api/fax/settings", map[string]any{"detect_new_numbers": "off"}).want(t, 200, "off")
		ben := s.addUser(owner, "ben", sales, "user")
		kim := s.addUser(owner, "kim", main, "user")
		lea := s.addUser(owner, "lea", sales, "user")
		s.addUser(owner, "sven", sales, "group_admin")
		s.addUser(owner, "mona", main, "group_admin")
		benExt := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Ben", "account_id": ben, "department_id": sales}).want(t, 201, "ben's extension").data()["id"].(string)
		kimExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Kim", "account_id": kim}).want(t, 201, "kim's extension").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "302", "name": "Lea", "account_id": lea, "department_id": sales}).want(t, 201, "lea's extension")
		trunk := newTrunk(t, owner)
		benNo := owner.do("POST", "/api/dids", map[string]any{"number": "+493023125031", "trunk_id": trunk, "department_id": sales,
			"destination": map[string]any{"kind": "extension", "id": benExt}}).want(t, 201, "ben's number").data()["id"].(string)
		// Kim's number of the main department and one of Sales.
		owner.do("POST", "/api/dids", map[string]any{"number": "+493023125021", "trunk_id": trunk,
			"destination": map[string]any{"kind": "extension", "id": kimExt}}).want(t, 201, "kim's number")
		owner.do("POST", "/api/dids", map[string]any{"number": "+493023125032", "trunk_id": trunk, "department_id": sales,
			"destination": map[string]any{"kind": "extension", "id": kimExt}}).want(t, 201, "kim's sales number")

		sven := s.login("sven", "sven-password", "192.0.2.211")
		mona := s.login("mona", "mona-password", "192.0.2.212")
		b := s.login("ben", "ben-password", "192.0.2.213")

		if a := b.do("PUT", "/api/users/"+ben+"/fax", nil); a.status != 403 {
			t.Errorf("ben switches his own numbers: %d %s", a.status, a.raw)
		}
		if a := mona.do("PUT", "/api/users/"+ben+"/fax", nil); a.status != 404 {
			t.Errorf("an admin of the main department switches ben's numbers: %d %s", a.status, a.raw)
		}
		got := sven.do("PUT", "/api/users/"+ben+"/fax", nil).want(t, 200, "ben's numbers on").data()
		nums := got["numbers"].([]any)
		if got["box_name"] != "ben" || len(nums) != 1 || nums[0].(map[string]any)["fax_detection"].(map[string]any)["box_id"] != got["box_id"] {
			t.Fatalf("ben's numbers %v", got)
		}
		if d := owner.do("GET", "/api/dids/"+benNo, nil).want(t, 200, "ben's number").data(); d["fax_detection"] == nil {
			t.Error("the number does not say it takes faxes")
		}
		// Kim has a number in each department: one admin alone may not
		// switch them.
		for _, c := range []*client{sven, mona} {
			if a := c.do("PUT", "/api/users/"+kim+"/fax", nil); a.status != 403 && a.status != 404 {
				t.Errorf("one department's admin switches kim's numbers: %d %s", a.status, a.raw)
			}
		}
		if a := mona.do("PUT", "/api/users/"+kim+"/fax", nil); a.status != 403 || a.code() != "fax_numbers_not_covered" {
			t.Errorf("mona: %d %s", a.status, a.raw)
		}
		var n int
		_ = db.QueryRow(t.Context(), `SELECT COUNT(*) FROM fax_detection`).Scan(&n)
		if n != 1 {
			t.Fatalf("%d numbers listen after the refusals", n)
		}
		owner.do("PUT", "/api/users/"+kim+"/fax", nil).want(t, 200, "kim's numbers on")
		_ = db.QueryRow(t.Context(), `SELECT COUNT(*) FROM fax_detection`).Scan(&n)
		if n != 3 {
			t.Fatalf("%d numbers listen", n)
		}
		if a := owner.do("PUT", "/api/users/"+lea+"/fax", nil); a.status != 409 || a.code() != "fax_no_direct_number" {
			t.Errorf("lea without a number: %d %s", a.status, a.raw)
		}
		// A person without an extension: their department's admin is told
		// why, an admin of another department learns nothing of them.
		uwe := s.addUser(owner, "uwe", sales, "user")
		if a := sven.do("GET", "/api/users/"+uwe+"/fax", nil); a.status != 409 || a.code() != "fax_person_no_extension" {
			t.Errorf("sven asks for uwe without an extension: %d %s", a.status, a.raw)
		}
		if a := mona.do("GET", "/api/users/"+uwe+"/fax", nil); a.status != 404 || a.code() != "account_not_found" {
			t.Errorf("mona asks for uwe of another department: %d %s", a.status, a.raw)
		}
		// Off keeps the box and its faxes.
		got = sven.do("DELETE", "/api/users/"+ben+"/fax", nil).want(t, 200, "ben's numbers off").data()
		if got["numbers"].([]any)[0].(map[string]any)["fax_detection"] != nil {
			t.Errorf("still listening %v", got)
		}
		if a := owner.do("GET", "/api/fax/boxes/"+got["box_id"].(string), nil); a.status != 200 {
			t.Errorf("the box went: %d", a.status)
		}
		var audits int
		_ = db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action IN ('fax_detection.set', 'fax_detection.removed') AND details LIKE '%"person":true%'`).Scan(&audits)
		if audits != 4 {
			t.Errorf("%d audit entries", audits)
		}
	})
}

// Deleting a fax, received or sent, from a box one reads: a session may,
// an API token only with fax.send, the right it needs to send from the
// box. A token made to read faxes deletes none, by one or by many.
func TestATokenThatReadsFaxesDeletesNone(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		owner.do("POST", "/api/roles", map[string]any{"key": "fax_clerk", "name": "Fax clerk", "base_role": "receptionist",
			"permissions": []string{"fax.view", "fax.send", "token.create"}}).want(t, 201, "a role that reads and sends faxes")
		s.addUser(owner, "vera", main, "fax_clerk")
		vera := s.login("vera", "vera-password", "192.0.2.221")
		boxes := vera.do("GET", "/api/fax/boxes", nil).want(t, 200, "vera's boxes").items()
		office := boxOf(t, boxes, "department")["id"].(string)
		owner.do("GET", "/api/fax/boxes", nil).want(t, 200, "make the boxes")
		var salesBox int64
		if err := db.QueryRow(t.Context(), `SELECT id FROM fax_boxes WHERE department_id = ?`, sales).Scan(&salesBox); err != nil {
			t.Fatal(err)
		}
		received := func(box any, dept string) string {
			t.Helper()
			id, err := db.Insert(t.Context(), `INSERT INTO faxes (box_id, department_id, direction, status, created_at) VALUES (?, ?, 'in', 'received', ?)`,
				box, dept, store.TimeValue(time.Now()))
			if err != nil {
				t.Fatal(err)
			}
			return strconv.FormatInt(id, 10)
		}
		token := func(name string, perms []string) *client {
			c := s.client("192.0.2.222")
			c.bearer = vera.do("POST", "/api/tokens", map[string]any{"name": name, "permissions": perms}).want(t, 201, name).data()["token"].(string)
			return c
		}
		reader := token("reader", []string{"fax.view"})
		sender := token("sender", []string{"fax.view", "fax.send"})

		one, two := received(office, main), received(office, main)
		if a := reader.do("DELETE", "/api/faxes/"+one, nil); a.status != 403 {
			t.Errorf("a token that reads faxes deletes one: %d %s", a.status, a.raw)
		}
		if a := reader.do("POST", "/api/faxes/delete", map[string]any{"ids": []string{one, two}}); a.status != 403 {
			t.Errorf("a token that reads faxes deletes several: %d %s", a.status, a.raw)
		}
		if a := reader.do("GET", "/api/faxes/"+one, nil); a.status != 200 {
			t.Errorf("the token reads the fax: %d", a.status)
		}
		sender.do("DELETE", "/api/faxes/"+one, nil).want(t, 200, "a token that sends deletes")
		vera.do("POST", "/api/faxes/delete", map[string]any{"ids": []string{two}}).want(t, 200, "vera deletes")
		// Reach does not widen: a fax of Sales stays out of vera's reach.
		other := received(salesBox, sales)
		if a := sender.do("DELETE", "/api/faxes/"+other, nil); a.status != 404 {
			t.Errorf("a token deletes a fax of another department: %d %s", a.status, a.raw)
		}
	})
}

// The command line sends without a box, switches a number and a
// person's numbers without one, and changes the setting for new numbers.
func TestTheFaxCommandsNeedNoBox(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		web := httptest.NewServer(s.srv)
		t.Cleanup(web.Close)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		owner.do("POST", "/api/roles", map[string]any{"key": "scripting_user", "name": "Scripting user", "base_role": "user",
			"permissions": []string{"token.create"}}).want(t, 201, "a user who makes API tokens")
		ben := s.addUser(owner, "ben", main, "scripting_user")
		benExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension").data()["id"].(string)
		trunk := newTrunk(t, owner)
		owner.do("PATCH", "/api/fax/settings", map[string]any{"detect_new_numbers": "off"}).want(t, 200, "off")
		did := owner.do("POST", "/api/dids", map[string]any{"number": "+493023125021", "trunk_id": trunk,
			"destination": map[string]any{"kind": "extension", "id": benExt}}).want(t, 201, "ben's number").data()["id"].(string)
		b := s.login("ben", "ben-password", "192.0.2.231")
		benToken := b.do("POST", "/api/tokens", map[string]any{"name": "laptop", "full": true}).want(t, 201, "ben's token").data()["token"].(string)
		ownerToken := owner.do("POST", "/api/tokens", map[string]any{"name": "admin", "full": true}).want(t, 201, "owner's token").data()["token"].(string)

		cli := func(token string, args ...string) (int, string) {
			t.Helper()
			var out, errOut bytes.Buffer
			env := &pbxcli.Env{
				Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut,
				Getenv: func(k string) string {
					return map[string]string{pbxcli.EnvURL: web.URL, pbxcli.EnvToken: token}[k]
				},
				UserConfigDir: func() (string, error) { return t.TempDir(), nil },
				Terminal:      func(any) bool { return false },
				Version:       "test",
			}
			code := pbxcli.Main(args, env)
			return code, out.String() + errOut.String()
		}
		page := filepath.Join(t.TempDir(), "page.png")
		if err := os.WriteFile(page, faxPNG(), 0o600); err != nil {
			t.Fatal(err)
		}
		if code, out := cli(benToken, "fax", "send", "--number", "030 23125950", "--file", page); code != 0 || !strings.Contains(out, "queued") {
			t.Errorf("fax send without a box: %d %s", code, out)
		}
		if code, out := cli(ownerToken, "fax", "settings-set", "--detect-new-numbers", "direct"); code != 0 || !strings.Contains(out, "direct") {
			t.Errorf("settings-set: %d %s", code, out)
		}
		if code, out := cli(ownerToken, "users", "fax-on", ben); code != 0 || !strings.Contains(out, "+493023125021") {
			t.Errorf("users fax-on: %d %s", code, out)
		}
		if code, out := cli(ownerToken, "users", "fax-off", ben, "--yes"); code != 0 {
			t.Errorf("users fax-off: %d %s", code, out)
		}
		if code, out := cli(ownerToken, "fax", "detection-set", did); code != 0 || !strings.Contains(out, "ben") {
			t.Errorf("detection-set without a box: %d %s", code, out)
		}
	})
}

// A person's own box is read and sent from by that person only
// (decision P107), in two departments: a front desk role with fax.view and
// fax.send reads and sends from its department's box and gets 404 for a
// colleague's own box on every route, and the lists leave it out; a
// number admin may not choose it, but the switch without a box sends the
// person's number's faxes to it; fax.edit still manages it.
func TestAPersonsBoxIsTheirsAlone(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		owner.do("POST", "/api/roles", map[string]any{"key": "front_desk", "name": "Front desk", "base_role": "receptionist",
			"permissions": []string{"fax.view", "fax.send", "token.create"}}).want(t, 201, "a front desk role")
		owner.do("POST", "/api/roles", map[string]any{"key": "numbers", "name": "Numbers", "base_role": "group_admin",
			"permissions": []string{"number.view", "number.edit", "fax.view", "fax.send"}}).want(t, 201, "a numbers role")
		ben := s.addUser(owner, "ben", main, "user")
		s.addUser(owner, "rita", main, "front_desk")
		s.addUser(owner, "nils", main, "numbers")
		tina := s.addUser(owner, "tina", sales, "user")
		benExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Tina", "account_id": tina, "department_id": sales}).want(t, 201, "tina's extension")
		all := owner.do("GET", "/api/fax/boxes", nil).want(t, 200, "every box").items()
		var bens, office, salesBox string
		for _, it := range all {
			b := it.(map[string]any)
			switch {
			case b["kind"] == "user" && b["extension_id"] == benExt:
				bens = b["id"].(string)
			case b["kind"] == "department" && b["department_id"] == main:
				office = b["id"].(string)
			case b["kind"] == "department" && b["department_id"] == sales:
				salesBox = b["id"].(string)
			}
		}
		if bens == "" || office == "" || salesBox == "" {
			t.Fatalf("boxes %v", all)
		}
		received := func(box, dept string) string {
			id, err := db.Insert(t.Context(), `INSERT INTO faxes (box_id, department_id, direction, status, created_at) VALUES (?, ?, 'in', 'received', ?)`,
				box, dept, store.TimeValue(time.Now()))
			if err != nil {
				t.Fatal(err)
			}
			return strconv.FormatInt(id, 10)
		}
		benFax, officeFax := received(bens, main), received(office, main)
		received(salesBox, sales)
		var benOut string
		{
			id, err := db.Insert(t.Context(), `INSERT INTO faxes (box_id, department_id, direction, status, created_at) VALUES (?, ?, 'out', 'failed', ?)`,
				bens, main, store.TimeValue(time.Now()))
			if err != nil {
				t.Fatal(err)
			}
			benOut = strconv.FormatInt(id, 10)
		}

		rita := s.login("rita", "rita-password", "192.0.2.241")
		ritaToken := s.client("192.0.2.242")
		ritaToken.bearer = rita.do("POST", "/api/tokens", map[string]any{"name": "desk", "permissions": []string{"fax.view", "fax.send"}}).
			want(t, 201, "rita's token").data()["token"].(string)
		for _, c := range []struct {
			name string
			who  *client
		}{{"rita", rita}, {"rita's token", ritaToken}} {
			if got := namesOf(c.who.do("GET", "/api/fax/boxes", nil).want(t, 200, c.name).items()); got != "Head office" {
				t.Errorf("%s sees %q", c.name, got)
			}
			if got := namesOf(c.who.do("GET", "/api/fax/boxes?sendable=true", nil).want(t, 200, c.name).items()); got != "Head office" {
				t.Errorf("%s may send from %q", c.name, got)
			}
			if items := c.who.do("GET", "/api/faxes", nil).want(t, 200, c.name).items(); len(items) != 1 || items[0].(map[string]any)["id"] != officeFax {
				t.Errorf("%s sees the faxes %v", c.name, items)
			}
			for _, r := range []struct{ method, path string }{
				{"GET", "/api/fax/boxes/" + bens},
				{"GET", "/api/faxes/" + benFax},
				{"GET", "/api/faxes/" + benFax + "/document"},
				{"POST", "/api/faxes/" + benFax + "/read"},
				{"DELETE", "/api/faxes/" + benFax},
				{"POST", "/api/faxes/" + benOut + "/retry"},
				{"POST", "/api/faxes/" + benOut + "/cancel"},
				{"GET", "/api/faxes/" + benFax + "/pages/1"},
				{"POST", "/api/faxes/" + benFax + "/unread"},
				{"POST", "/api/faxes/" + benFax + "/forward"},
			} {
				if a := c.who.do(r.method, r.path, map[string]any{"to": []string{"desk@example.com"}}); a.status != 404 {
					t.Errorf("%s: %s %s: %d %s", c.name, r.method, r.path, a.status, a.raw)
				}
			}
			if a := c.who.sendFax(map[string]string{"box_id": bens, "number": "030 23125950"}, faxPNG()); a.status != 404 {
				t.Errorf("%s sends from ben's box: %d %s", c.name, a.status, a.raw)
			}
			if a := c.who.faxForm("/api/faxes/preview", map[string]string{"box_id": bens, "number": "030 23125950"}, faxPNG()); a.status != 404 {
				t.Errorf("%s previews a fax from ben's box: %d %s", c.name, a.status, a.raw)
			}
			if a := c.who.do("GET", "/api/faxes/"+officeFax, nil); a.status != 200 {
				t.Errorf("%s reads the department's fax: %d", c.name, a.status)
			}
		}
		if a := rita.sendFax(map[string]string{"box_id": office, "number": "030 23125950"}, faxPNG()); a.status != 409 || a.code() != "fax_no_extension" {
			t.Errorf("rita sends from the department's box (she has no extension): %d %s", a.status, a.raw)
		}

		// The number admin may not choose ben's box, but the switch picks
		// it for ben's own number.
		trunk := newTrunk(t, owner)
		owner.do("PATCH", "/api/fax/settings", map[string]any{"detect_new_numbers": "off"}).want(t, 200, "off")
		did := owner.do("POST", "/api/dids", map[string]any{"number": "+493023125021", "trunk_id": trunk,
			"destination": map[string]any{"kind": "extension", "id": benExt}}).want(t, 201, "ben's number").data()["id"].(string)
		nils := s.login("nils", "nils-password", "192.0.2.243")
		if a := nils.do("PUT", "/api/fax/detection/"+did, map[string]any{"box_id": bens}); a.status != 404 {
			t.Errorf("nils chooses ben's box: %d %s", a.status, a.raw)
		}
		if got := nils.do("PUT", "/api/fax/detection/"+did, nil).want(t, 200, "nils switches ben's number on").data(); got["box_id"] != bens {
			t.Errorf("the switch picked %v", got)
		}
		if got := nils.do("PUT", "/api/users/"+ben+"/fax", nil).want(t, 200, "ben's numbers").data(); got["box_id"] != bens {
			t.Errorf("ben's numbers %v", got)
		}

		// fax.edit manages it and helps with a failed fax; ben reads it.
		owner.do("GET", "/api/fax/boxes/"+bens, nil).want(t, 200, "the owner reads ben's box")
		if a := owner.sendFax(map[string]string{"box_id": bens, "number": "030 23125950"}, faxPNG()); a.status != 403 {
			t.Errorf("the owner sends from ben's box: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/faxes/"+benOut+"/retry", nil); a.status == 404 || a.status == 403 {
			t.Errorf("the owner retries ben's failed fax: %d %s", a.status, a.raw)
		}
		b := s.login("ben", "ben-password", "192.0.2.244")
		b.do("GET", "/api/faxes/"+benFax, nil).want(t, 200, "ben reads his fax")
		// The preview without a box shows what sending without one does:
		// ben's own box, with its cover page.
		if got := b.faxForm("/api/faxes/preview", map[string]string{"number": "030 23125950", "cover": "true"}, faxPNG()).
			want(t, 200, "ben previews from his own box").data(); got["pages"] != float64(2) {
			t.Errorf("ben's preview %v", got["pages"])
		}
		if a := owner.faxForm("/api/faxes/preview", map[string]string{"box_id": bens, "number": "030 23125950"}, faxPNG()); a.status != 403 {
			t.Errorf("the owner previews a fax from ben's box: %d %s", a.status, a.raw)
		}
	})
}

// A person without an extension keeps their box and reads it, cannot
// send from it and is told why; the next person on the extension starts
// with an empty box of their own (decision P108).
func TestAPersonKeepsTheirBoxWithoutAnExtension(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		kim := s.addUser(owner, "kim", main, "user")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension").data()["id"].(string)
		b := s.login("ben", "ben-password", "192.0.2.251")
		own := boxOf(t, b.do("GET", "/api/fax/boxes", nil).want(t, 200, "ben's boxes").items(), "user")
		b.sendFax(map[string]string{"number": "030 23125950"}, faxPNG()).want(t, 201, "ben sends")

		owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": kim}).want(t, 200, "the extension goes to kim")
		got := boxOf(t, b.do("GET", "/api/fax/boxes", nil).want(t, 200, "ben's boxes").items(), "user")
		if got["id"] != own["id"] || got["extension_id"] != nil || got["user_id"] != ben {
			t.Errorf("ben's box without an extension %v", got)
		}
		if items := b.do("GET", "/api/faxes", nil).want(t, 200, "ben's faxes").items(); len(items) != 1 {
			t.Errorf("ben sees %d faxes", len(items))
		}
		for _, it := range b.do("GET", "/api/fax/boxes?sendable=true", nil).want(t, 200, "ben sends from").items() {
			if it.(map[string]any)["kind"] == "user" {
				t.Errorf("ben may send from his box without an extension: %v", it)
			}
		}
		if a := b.sendFax(map[string]string{"number": "030 23125950"}, faxPNG()); a.status != 409 || a.code() != "fax_no_extension" {
			t.Errorf("ben sends without an extension: %d %s", a.status, a.raw)
		}
		// Not even to a box of the server, which needs no line.
		office := boxOf(t, owner.do("GET", "/api/fax/boxes?kind=department", nil).want(t, 200, "the office box").items(), "department")
		owner.do("PATCH", "/api/fax/boxes/"+office["id"].(string), map[string]any{"number": "888"}).want(t, 200, "a number for the office box")
		if a := b.sendFax(map[string]string{"number": "888"}, faxPNG()); a.status != 409 || a.code() != "fax_no_extension" {
			t.Errorf("ben sends to the office box without an extension: %d %s", a.status, a.raw)
		}
		k := s.login("kim", "kim-password", "192.0.2.252")
		kims := boxOf(t, k.do("GET", "/api/fax/boxes", nil).want(t, 200, "kim's boxes").items(), "user")
		if kims["id"] == own["id"] || kims["extension_id"] != ext {
			t.Errorf("kim's box %v", kims)
		}
		if items := k.do("GET", "/api/faxes", nil).want(t, 200, "kim's faxes").items(); len(items) != 0 {
			t.Errorf("kim sees %d of ben's faxes", len(items))
		}
	})
}

// Send again is refused before anything is queued when the fax's sender
// has no extension (#1530), for the sender with a session or a token and
// for someone with fax.edit.
func TestARetryWithoutAnExtensionIsRefused(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		owner.do("POST", "/api/roles", map[string]any{"key": "scripting_user", "name": "Scripting user", "base_role": "user",
			"permissions": []string{"token.create", "fax.view", "fax.send"}}).want(t, 201, "a user who makes API tokens")
		ben := s.addUser(owner, "ben", main, "scripting_user")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension").data()["id"].(string)
		b := s.login("ben", "ben-password", "192.0.2.61")
		script := s.client("192.0.2.62")
		script.bearer = b.do("POST", "/api/tokens", map[string]any{"name": "laptop", "permissions": []string{"fax.view", "fax.send"}}).
			want(t, 201, "ben's token").data()["token"].(string)
		id := b.sendFax(map[string]string{"number": "030 23125950"}, faxPNG()).want(t, 201, "send").data()["id"].(string)
		b.do("POST", "/api/faxes/"+id+"/cancel", nil).want(t, 200, "cancel")
		owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"account_id": ""}).want(t, 200, "ben loses his extension")
		for _, c := range []struct {
			name string
			who  *client
			code string
		}{{"ben", b, "fax_no_extension"}, {"ben's token", script, "fax_no_extension"}, {"the owner", owner, "fax_sender_left"}} {
			if a := c.who.do("POST", "/api/faxes/"+id+"/retry", nil); a.status != 409 || a.code() != c.code {
				t.Errorf("%s sends ben's fax again: %d %s", c.name, a.status, a.raw)
			}
		}
		if got := b.do("GET", "/api/faxes/"+id, nil).want(t, 200, "the fax").data(); got["status"] != "cancelled" {
			t.Errorf("the fax is %v", got["status"])
		}
	})
}

// The allowance of faxes from the console or the API is one per account:
// a token adds none, a refused fax uses none, and an admin signed in as
// a person uses the admin's (#1486).
func TestTheSendAllowanceIsOnePerAccount(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		main := defaultDepartment(t, owner)
		owner.do("PATCH", "/api/fax/settings", map[string]any{"max_faxes_per_10_minutes": 2}).want(t, 200, "two faxes in ten minutes")
		owner.do("POST", "/api/roles", map[string]any{"key": "scripting_user", "name": "Scripting user", "base_role": "user",
			"permissions": []string{"token.create", "fax.view", "fax.send"}}).want(t, 201, "a user who makes API tokens")
		ben := s.addUser(owner, "ben", main, "scripting_user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension")
		b := s.login("ben", "ben-password", "192.0.2.71")
		script := s.client("192.0.2.72")
		script.bearer = b.do("POST", "/api/tokens", map[string]any{"name": "laptop", "permissions": []string{"fax.view", "fax.send"}}).
			want(t, 201, "ben's token").data()["token"].(string)

		for range 3 {
			if a := b.sendFax(map[string]string{"number": "112"}, faxPNG()); a.status != 422 {
				t.Fatalf("a fax to 112: %d %s", a.status, a.raw)
			}
		}
		b.sendFax(map[string]string{"number": "030 23125950"}, faxPNG()).want(t, 201, "the first fax")
		script.sendFax(map[string]string{"number": "030 23125950"}, faxPNG()).want(t, 201, "the second fax, with the token")
		for _, c := range []struct {
			name string
			who  *client
		}{{"ben", b}, {"ben's token", script}} {
			a := c.who.sendFax(map[string]string{"number": "030 23125950"}, faxPNG())
			if a.status != 429 || a.code() != "fax_rate_limited" || a.header.Get("Retry-After") == "" {
				t.Errorf("%s's third fax: %d %s %q", c.name, a.status, a.raw, a.header.Get("Retry-After"))
			}
		}
		// The owner signed in as ben sends on the owner's allowance.
		owner.do("POST", "/api/impersonation/start", map[string]any{"user_id": ben, "reason": "Ticket 42"}).want(t, 200, "sign in as ben")
		owner.sendFax(map[string]string{"number": "030 23125950"}, faxPNG()).want(t, 201, "the owner as ben")
	})
}

// The forward domains take a domain in either form of an internationalised
// name and refuse an entry that is no domain by naming it (#1541).
func TestForwardDomainsAreTakenInEitherForm(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		got := owner.do("PATCH", "/api/fax/settings", map[string]any{"forward": "domains", "forward_domains": []string{"Bücher.example.", "xn--mnchen-3ya.example"}}).
			want(t, 200, "domains in both forms").data()
		if d, _ := got["forward_domains"].([]any); len(d) != 2 || d[0] != "bücher.example" || d[1] != "münchen.example" {
			t.Errorf("forward_domains %v", got["forward_domains"])
		}
		a := owner.do("PATCH", "/api/fax/settings", map[string]any{"forward_domains": []string{"fernhill.example", "*.fernhill.example"}})
		if a.status != 422 || a.code() != "fax_forward_domain_invalid" || !strings.Contains(string(a.raw), "*.fernhill.example") {
			t.Errorf("a wildcard: %d %s", a.status, a.raw)
		}
	})
}
