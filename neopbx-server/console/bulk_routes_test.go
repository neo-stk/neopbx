package console

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/csvfile"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
)

// The bulk changes and CSV imports of extensions, numbers and accounts
// (#330, #345, #332, #145): each row is checked by department and by
// company, and nothing says more about a record of another department than
// about one that does not exist.

// bulkWorld is a server with two departments, Sales and Support, which are
// two companies with multi. Mia manages Sales.
type bulkWorld struct {
	*server
	owner, mia     *client
	sales, support string
	miaID          string
	trunk          string
	multi          bool
}

func newBulkWorld(t *testing.T, db *store.DB, multi bool) *bulkWorld {
	t.Helper()
	w := &bulkWorld{server: newServer(t, db, nil), multi: multi}
	w.owner = w.setup()
	w.owner.stepUp(ownerPassword)
	w.sales, w.support = w.department(w.owner, "Sales"), w.department(w.owner, "Support")
	// A manager who may also change the department's numbers
	permissions := []string{"number.edit"}
	for _, it := range w.owner.do("GET", "/api/roles", nil).want(t, 200, "roles").items() {
		if m := it.(map[string]any); m["key"] == "manager" {
			for _, p := range m["permissions"].([]any) {
				permissions = append(permissions, p.(string))
			}
		}
	}
	w.owner.do("POST", "/api/roles", map[string]any{"key": "lead", "name": "Lead", "base_role": "manager", "permissions": permissions}).want(t, 201, "lead role")
	w.miaID = w.addUser(w.owner, "mia", w.sales, "lead")
	w.trunk = w.owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
		"settings": map[string]any{"mode": "address", "host": "198.51.100.7"}}).want(t, 201, "trunk").data()["id"].(string)
	w.owner.do("PUT", "/api/trunks/"+w.trunk+"/departments", map[string]any{"departments": []map[string]any{{"department_id": w.sales}, {"department_id": w.support}}}).want(t, 200, "trunk departments")
	if multi {
		if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
	}
	w.clock.Add(time.Minute)
	w.mia = w.login("mia", "mia-password", "192.0.2.41")
	return w
}

func (w *bulkWorld) extension(number, department string) string {
	return w.owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": "Desk " + number, "department_id": department}).
		want(w.t, 201, "extension").data()["id"].(string)
}

func (w *bulkWorld) count(query string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.db.QueryRow(w.t.Context(), query, args...).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (c *client) importCSV(path, csv string) answer {
	return c.uploadWith("POST", path, "file", "list.csv", []byte(csv))
}

// eachBulkWorld runs fn with two departments and with two companies.
func eachBulkWorld(t *testing.T, fn func(t *testing.T, w *bulkWorld)) {
	for name, multi := range map[string]bool{"departments": false, "companies": true} {
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) { fn(t, newBulkWorld(t, db, multi)) })
		})
	}
}

// sameAsUnknown checks that a request naming a record of somebody else is
// answered exactly as one naming a record that does not exist.
func sameAsUnknown(t *testing.T, what, code string, foreign, unknown answer) {
	t.Helper()
	if foreign.status != 404 || foreign.code() != code || string(foreign.raw) != string(unknown.raw) || foreign.status != unknown.status {
		t.Errorf("%s: %d %s, for one that does not exist %d %s", what, foreign.status, foreign.raw, unknown.status, unknown.raw)
	}
}

func TestBulkExtensionChangeStaysInTheCallersDepartment(t *testing.T) {
	eachBulkWorld(t, func(t *testing.T, w *bulkWorld) {
		a, b, other := w.extension("301", w.sales), w.extension("302", w.sales), w.extension("401", w.support)
		hidden := w.extension("501", w.department(w.owner, "Depot"))
		// Mia sees Support's extensions through a role that changes none
		if !w.multi {
			w.owner.do("POST", "/api/roles", map[string]any{"key": "viewer", "name": "Viewer", "base_role": "group_admin",
				"permissions": []string{"extension.view"}}).want(t, 201, "viewer role")
			w.owner.do("PUT", "/api/departments/"+w.support+"/members/"+w.miaID, map[string]any{"role": "viewer"}).want(t, 200, "mia views support")
		}
		change := func(ids []string, more map[string]any) answer {
			body := map[string]any{"ids": ids}
			for k, v := range more {
				body[k] = v
			}
			return w.mia.do("POST", "/api/extensions/bulk/update", body)
		}
		off := map[string]any{"enabled": false, "outbound_calls": "internal", "ring_seconds": 40}
		for _, check := range []bool{false, true} {
			off["check"] = check
			sameAsUnknown(t, "another department's extension", "extension_not_found", change([]string{a, hidden}, off), change([]string{a, "999999"}, off))
		}
		delete(off, "check")
		if r := change([]string{a, other}, off); !w.multi && (r.status != 403 || !strings.Contains(string(r.raw), "401: ")) || w.multi && r.status != 404 {
			t.Errorf("an extension she sees but may not change: %d %s", r.status, r.raw)
		}
		if n := w.count(`SELECT COUNT(*) FROM extensions WHERE enabled = 0 OR ring_seconds = 40`); n != 0 {
			t.Fatalf("a refused request changed %d extensions", n)
		}
		// Nor a department they may not use
		if r := change([]string{a}, map[string]any{"department_id": w.support}); r.code() != "department_invalid" {
			t.Errorf("into another department: %d %s", r.status, r.raw)
		}

		if got := change([]string{a, b, a}, map[string]any{"enabled": false, "check": true}).want(t, 200, "check").data(); got["valid"] != 2.0 || got["changed"] != 0.0 {
			t.Errorf("check: %v", got)
		}
		if n := w.count(`SELECT COUNT(*) FROM extensions WHERE enabled = 0`); n != 0 {
			t.Fatal("a check changed something")
		}
		if got := change([]string{a, b}, off).want(t, 200, "change").data(); got["changed"] != 2.0 {
			t.Errorf("change: %v", got)
		}
		if n := w.count(`SELECT COUNT(*) FROM extensions WHERE enabled = 0 AND outbound_calls = 'internal' AND ring_seconds = 40`); n != 2 {
			t.Errorf("changed extensions: %d", n)
		}
		if n := w.count(`SELECT COUNT(*) FROM audit_log WHERE action = 'extension.updated' AND details LIKE '%"bulk":true%'`); n != 2 {
			t.Errorf("audit entries: %d", n)
		}
		if r := change([]string{a}, nil); r.code() != "bulk_no_change" {
			t.Errorf("no change: %d %s", r.status, r.raw)
		}
	})
}

// One extension that cannot take the change keeps the others as they are,
// and the refusal names it.
func TestBulkExtensionChangeIsAllOrNothing(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newBulkWorld(t, db, false)
		ana := w.addUser(w.owner, "ana", w.sales, "user")
		free, held := w.extension("301", w.sales), w.extension("302", w.sales)
		w.owner.do("PATCH", "/api/extensions/"+held, map[string]any{"account_id": ana}).want(t, 200, "ana's extension")
		body := map[string]any{"ids": []string{free, held}, "department_id": w.support}
		r := w.owner.do("POST", "/api/extensions/bulk/update", body)
		if r.status != 400 || r.code() != "account_not_in_department" || !strings.Contains(string(r.raw), "302: ") {
			t.Fatalf("ana is not in Support: %d %s", r.status, r.raw)
		}
		if n := w.count(`SELECT COUNT(*) FROM extensions WHERE department_id = ?`, w.support); n != 0 {
			t.Errorf("%d extensions moved", n)
		}
		body["check"] = true
		if got := w.owner.do("POST", "/api/extensions/bulk/update", body).want(t, 200, "check").data(); got["valid"] != 1.0 {
			t.Errorf("check: %v", got)
		}
	})
}

// What a status does with calls and the voicemail greeting of several
// extensions change in one step (#2630): only what the request names, with
// one audit entry per extension, and nothing at all when one of them, or
// the caller's rights, cannot take it.
func TestBulkForwardingAndGreeting(t *testing.T) {
	eachBulkWorld(t, func(t *testing.T, w *bulkWorld) {
		a, b, other := w.extension("301", w.sales), w.extension("302", w.sales), w.extension("401", w.support)
		hidden := w.extension("501", w.department(w.owner, "Depot"))
		box := func(ext string) string {
			if err := w.srv.Deps().Voicemail.Refresh(t.Context()); err != nil {
				t.Fatal(err)
			}
			for _, it := range w.owner.do("GET", "/api/voicemail/boxes?limit=100", nil).want(t, 200, "boxes").items() {
				if m := it.(map[string]any); m["extension_id"] == ext {
					return m["id"].(string)
				}
			}
			t.Fatalf("no box of %s", ext)
			return ""
		}
		greet := func(ext string) {
			w.owner.uploadWith("PUT", "/api/voicemail/boxes/"+box(ext)+"/greetings/unavailable", "file", "hello.wav", voicemailTone(2)).want(t, 200, "greeting")
		}
		change := func(c *client, ids []string, more map[string]any) answer {
			body := map[string]any{"ids": ids}
			for k, v := range more {
				body[k] = v
			}
			return c.do("POST", "/api/extensions/bulk/update", body)
		}
		available := func(ext string) map[string]any {
			for _, p := range w.owner.do("GET", "/api/extensions/"+ext+"/forwarding", nil).want(t, 200, "forwarding").data()["profiles"].([]any) {
				if m := p.(map[string]any); m["status"] == "available" {
					return m
				}
			}
			return nil
		}
		entries := func() int {
			return w.count(`SELECT COUNT(*) FROM audit_log WHERE target_type IN ('extension', 'voicemail_box') AND details LIKE '%"bulk":true%'`)
		}
		all := func() int {
			return w.count(`SELECT COUNT(*) FROM audit_log WHERE target_type IN ('extension', 'voicemail_box')`)
		}

		// 301 has a rule of its own, which a change of another one keeps
		mine := available(a)
		mine["forward"].(map[string]any)["busy"].(map[string]any)["internal"] = map[string]any{"kind": "extension", "id": b}
		w.owner.do("PATCH", "/api/extensions/"+a+"/forwarding", map[string]any{"profiles": []any{mine}}).want(t, 200, "301's own rule")
		before, everything := entries(), all()
		set := map[string]any{"forwarding": map[string]any{"status": "available", "no_answer_seconds": 15,
			"forward": map[string]any{"no_answer": map[string]any{"external": map[string]any{"kind": "my_mobile"}},
				"unregistered": map[string]any{"internal": map[string]any{"kind": "voicemail"}}}}}
		if got := change(w.mia, []string{a, b}, set).want(t, 200, "forwarding").data(); got["changed"] != 2.0 {
			t.Errorf("forwarding: %v", got)
		}
		for _, x := range []string{a, b} {
			p := available(x)
			rule := p["forward"].(map[string]any)["no_answer"].(map[string]any)
			if p["no_answer_seconds"] != 15.0 || p["ring_devices"] != true || rule["internal"] != nil || rule["external"].(map[string]any)["id"] != x {
				t.Errorf("the profile of %s: %v", x, p)
			}
			if to := p["forward"].(map[string]any)["unregistered"].(map[string]any)["internal"].(map[string]any); to["kind"] != "voicemail" || to["id"] != box(x) {
				t.Errorf("%s does not go to its own mailbox: %v", x, to)
			}
		}
		if kept := available(a)["forward"].(map[string]any)["busy"].(map[string]any)["internal"]; kept == nil {
			t.Error("the change took 301's own rule for busy")
		}
		if got, more := entries()-before, all()-everything; got != 2 || more != 2 {
			t.Errorf("%d audit entries, %d in all, want one per extension", got, more)
		}

		// A target one of them may not have refuses it for both: itself, or
		// a colleague Mia does not see (#2707)
		self := map[string]any{"forwarding": map[string]any{"status": "away", "no_answer_seconds": 20,
			"forward": map[string]any{"busy": map[string]any{"internal": map[string]any{"kind": "extension", "id": b}}}}}
		if r := change(w.mia, []string{a, b}, self); r.code() != "forward_target_invalid" || !strings.Contains(string(r.raw), "302: ") {
			t.Errorf("forwarding 302 to itself: %d %s", r.status, r.raw)
		}
		self["forwarding"].(map[string]any)["forward"].(map[string]any)["busy"].(map[string]any)["internal"].(map[string]any)["id"] = other
		if r := change(w.mia, []string{a, b}, self); r.code() != "forward_target_invalid" {
			t.Errorf("forwarding to Support: %d %s", r.status, r.raw)
		}
		for _, bad := range []map[string]any{{"status": "asleep", "ring_devices": true}, {"status": "away", "ring_everything": true}, {"status": "away", "no_answer_seconds": 2}} {
			if r := change(w.mia, []string{a}, map[string]any{"forwarding": bad}); r.code() != "status_profile_invalid" {
				t.Errorf("%v: %d %s", bad, r.status, r.raw)
			}
		}
		if r := change(w.mia, []string{a}, map[string]any{"forwarding": map[string]any{"status": "away"}}); r.code() != "bulk_no_change" {
			t.Errorf("a status with no change: %d %s", r.status, r.raw)
		}

		// The greeting of 301 for both. The copy is the box's own
		greet(a)
		greet(hidden)
		copyOf := func(ext string) map[string]any {
			return map[string]any{"greeting": map[string]any{"kind": "unavailable", "from_extension_id": ext}}
		}
		sameAsUnknown(t, "the greeting of another department", "voicemail_greeting_not_found", change(w.mia, []string{b}, copyOf(hidden)), change(w.mia, []string{b}, copyOf("999999")))
		checking := copyOf(a)
		checking["check"] = true
		change(w.mia, []string{a, b}, checking).want(t, 200, "check")
		if n := w.count(`SELECT COUNT(*) FROM voicemail_greetings`); n != 2 {
			t.Fatalf("a check left %d greetings", n)
		}
		before = entries()
		change(w.mia, []string{a, b}, copyOf(a)).want(t, 200, "greeting")
		if got := entries() - before; got != 2 {
			t.Errorf("%d audit entries for the greeting", got)
		}
		w.owner.do("DELETE", "/api/voicemail/boxes/"+box(a)+"/greetings/unavailable", nil).want(t, 200, "301 drops its own")
		if r := w.owner.do("GET", "/api/voicemail/boxes/"+box(b)+"/greetings/unavailable/audio", nil); r.status != 200 || !strings.HasPrefix(string(r.raw), "RIFF") {
			t.Errorf("302's copy: %d", r.status)
		}
		change(w.mia, []string{a, b}, copyOf("")).want(t, 200, "standard greeting")
		if n := w.count(`SELECT COUNT(*) FROM voicemail_greetings`); n != 1 {
			t.Errorf("%d greetings after the standard one", n)
		}

		// Changing extensions is not changing their voicemail
		w.owner.do("POST", "/api/roles", map[string]any{"key": "editor", "name": "Editor", "base_role": "manager",
			"permissions": []string{"extension.view", "extension.edit"}}).want(t, 201, "editor role")
		w.addUser(w.owner, "eve", w.sales, "editor")
		eve := w.login("eve", "eve-password", "192.0.2.42")
		if r := change(eve, []string{a}, copyOf("")); r.status != 403 {
			t.Errorf("a greeting without voicemail.edit: %d %s", r.status, r.raw)
		}
		change(eve, []string{a}, map[string]any{"forwarding": map[string]any{"status": "away", "ring_devices": false}}).want(t, 200, "eve's forwarding")
	})
}

func refusedCells(t *testing.T, data map[string]any, member string) string {
	t.Helper()
	var out []string
	for _, c := range data[member].([]any) {
		m := c.(map[string]any)
		if m["error"] == "" || strings.HasPrefix(m["error"].(string), "api_errors.") {
			t.Errorf("no text: %v", m)
		}
		out = append(out, fmt.Sprintf("%v %s %s", m["row"], m["column"], m["code"]))
	}
	return strings.Join(out, "; ")
}

func TestNumberImportStaysInTheCallersDepartment(t *testing.T) {
	eachBulkWorld(t, func(t *testing.T, w *bulkWorld) {
		w.extension("301", w.sales)
		w.extension("401", w.support)
		hidden := w.owner.do("POST", "/api/trunks", map[string]any{"name": "Support line", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "198.51.100.8"}}).want(t, 201, "trunk").data()["id"].(string)
		w.owner.do("PUT", "/api/trunks/"+hidden+"/departments", map[string]any{"departments": []map[string]any{{"department_id": w.support}}}).want(t, 200, "hidden trunk")
		path := "/api/dids/import?trunk_id=" + w.trunk
		// German Excel: semicolons, Windows-1252, a plus it dropped and a
		// number it rounded
		file := "Number;Name;Trunk;Department;Destination\r\n" +
			"030 23125100;B\xfcro;;Sales;301\r\n" +
			"493023125101;=1+1;Carrier;;\r\n" +
			"4,93023E+11;;;;\r\n" +
			"+493023125103;;;Support;\r\n" +
			"+493023125104;;Support line;;\r\n" +
			"+493023125105;;;;401\r\n" +
			"+493023125100;;;;\r\n" +
			"112;;;;\r\n"
		r := w.mia.importCSV(path, file)
		if r.status != 422 || r.code() != "import_refused" {
			t.Fatalf("import with refused rows: %d %s", r.status, r.raw)
		}
		want := "4 Number import_number_rounded; 5 Department import_department_unknown; 6 Trunk import_trunk_unknown; " +
			"7 Destination import_destination_unknown; 8 Number did_taken; 9 Number phone_number_invalid"
		if got := refusedCells(t, r.data(), "refused"); got != want {
			t.Errorf("refused:\n%s\nwant\n%s", got, want)
		}
		if n := w.count(`SELECT COUNT(*) FROM dids`); n != 0 {
			t.Fatalf("%d numbers were imported", n)
		}
		// Names of the other department read as names nobody has
		for _, names := range [][2]string{{"Number,Department\n+493023125103,Support\n", "Number,Department\n+493023125103,Nowhere\n"},
			{"Number,Destination\n+493023125103,401\n", "Number,Destination\n+493023125103,499\n"}} {
			foreign, unknown := w.mia.importCSV(path, names[0]), w.mia.importCSV(path, names[1])
			strip := strings.NewReplacer("Support", "Nowhere", "401", "499")
			if strip.Replace(string(foreign.raw)) != string(unknown.raw) {
				t.Errorf("tells of the other department: %s", foreign.raw)
			}
		}
		for _, trunk := range []string{hidden, "999999"} {
			if r := w.mia.importCSV("/api/dids/import?trunk_id="+trunk, "Number\n+493023125103\n"); r.status != 404 || r.code() != "trunk_not_found" {
				t.Errorf("trunk %s: %d %s", trunk, r.status, r.raw)
			}
		}
		if got := w.mia.importCSV(path+"&good_rows=true&check=true", file).want(t, 200, "check").data(); got["valid"] != 2.0 || got["created"] != 0.0 {
			t.Errorf("check: %v", got)
		}
		if n := w.count(`SELECT COUNT(*) FROM dids`); n != 0 {
			t.Fatal("a check imported something")
		}
		if got := w.mia.importCSV(path+"&good_rows=true", file).want(t, 201, "good rows").data(); got["created"] != 2.0 {
			t.Errorf("good rows: %v", got)
		}
		if n := w.count(`SELECT COUNT(*) FROM dids d JOIN extensions e ON d.destination_id = CAST(e.id AS TEXT) WHERE d.number = '+493023125100'
			AND d.name = 'Büro' AND e.number = '301' AND d.destination_kind = 'extension'`); n != 1 {
			t.Error("the first row is not as the file says")
		}
		if n := w.count(`SELECT COUNT(*) FROM dids WHERE number = '+493023125101' AND name = '=1+1' AND department_id = ?`, w.sales); n != 1 {
			t.Error("the second row is not as the file says")
		}
		if n := w.count(`SELECT COUNT(*) FROM audit_log WHERE action = 'did.created'`); n != 2 {
			t.Errorf("audit entries: %d", n)
		}
	})
}

// A made-up file in the layout 3CX documents for its V20 user export.
const export3CX = "Number,FirstName,LastName,EmailAddress,MobileNumber,OutboundCallerID,DID,Role,Department,Disabled,VMEnable\r\n" +
	"311,Ana,Sommer,ana@fernhill.example,,+493023125110,*493023125110:+493023125999,\"<role name=\"\"users\"\" />\",Sales,0,1\r\n" +
	"312,Ben,Winter,ben@fernhill.example,,,,\"<role name=\"\"receptionists\"\" />\",Sales,1,1\r\n"

func TestExtensionImportReadsThe3CXLayoutInTheCallersDepartment(t *testing.T) {
	eachBulkWorld(t, func(t *testing.T, w *bulkWorld) {
		for _, d := range [][2]string{{"+493023125110", w.sales}, {"+493023125111", w.support}} {
			w.owner.do("POST", "/api/dids", map[string]any{"number": d[0], "trunk_id": w.trunk, "department_id": d[1]}).want(t, 201, "did")
		}
		// The same file makes the people first
		people := w.mia.importCSV("/api/users/import?send_mail=false", export3CX).want(t, 201, "people").data()
		if people["created"] != 2.0 || people["rows"].([]any)[0].(map[string]any)["password_link"] == nil {
			t.Fatalf("people: %v", people)
		}
		w.owner.do("POST", "/api/users", map[string]any{"username": "sam", "email": "sam@fernhill.example", "department_id": w.support, "password": "sam-password-1"}).want(t, 201, "sam")

		file := export3CX + "313,Sam,,sam@fernhill.example,,,+493023125111,,Sales,0,1\r\n"
		data := w.mia.importCSV("/api/extensions/import", file).want(t, 201, "import").data()
		if data["created"] != 3.0 || fmt.Sprint(data["ignored_columns"]) != "[MobileNumber Role VMEnable]" {
			t.Errorf("import: %v", data)
		}
		// Sam and the last number are Support's: as if they did not exist
		if got := refusedCells(t, data, "left_out"); got != "2 DID import_did_unknown; 4 EmailAddress import_person_unknown; 4 DID import_did_unknown" {
			t.Errorf("left out: %s", got)
		}
		if n := w.count(`SELECT COUNT(*) FROM extensions e JOIN accounts a ON a.id = e.account_id JOIN dids d ON d.destination_id = CAST(e.id AS TEXT)
			WHERE e.number = '311' AND a.username = 'ana' AND d.number = '+493023125110' AND e.outbound_caller_id = '+493023125110' AND e.enabled = 1`); n != 1 {
			t.Error("Ana's extension is not as the file says")
		}
		if n := w.count(`SELECT COUNT(*) FROM extensions WHERE number = '312' AND enabled = 0`); n != 1 {
			t.Error("Ben's extension is not off")
		}
		if n := w.count(`SELECT COUNT(*) FROM extensions WHERE number = '313' AND account_id IS NOT NULL`); n != 0 {
			t.Error("an account of the other department was linked")
		}
		if n := w.count(`SELECT COUNT(*) FROM dids WHERE number = '+493023125111' AND destination_kind <> ''`); n != 0 {
			t.Error("a number of the other department was changed")
		}

		r := w.mia.importCSV("/api/extensions/import", "Number,FirstName,Department,Disabled\n321,A,Support,\n311,B,,\n322,,,\n323,C,,maybe\n324,D,,\n")
		if got := refusedCells(t, r.data(), "refused"); r.status != 422 ||
			got != "2 Department import_department_unknown; 3 Number number_taken; 4 FirstName import_cell_empty; 5 Disabled import_value_unknown" {
			t.Errorf("refused: %d %s", r.status, got)
		}
		if n := w.count(`SELECT COUNT(*) FROM extensions`); n != 3 {
			t.Errorf("%d extensions after a refused import", n)
		}
	})
}

// A number that leads somewhere keeps its destination: the row goes in
// without it and names it, and so does a later row with the same number
// (#2637).
func TestExtensionImportMovesNoNumberInUse(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newBulkWorld(t, db, false)
		for _, number := range []string{"+493023125110", "+493023125111"} {
			w.owner.do("POST", "/api/dids", map[string]any{"number": number, "trunk_id": w.trunk, "department_id": w.sales}).want(t, 201, "did")
		}
		file := "Number,FirstName,DID\n311,Ana,+493023125110\n312,Ben,+493023125110:+493023125111\n"
		data := w.mia.importCSV("/api/extensions/import", file).want(t, 201, "import").data()
		if got := refusedCells(t, data, "left_out"); got != "3 DID import_did_in_use" {
			t.Errorf("left out: %s", got)
		}
		again := w.mia.importCSV("/api/extensions/import", "Number,FirstName,DID\n313,Cem,+493023125111\n").want(t, 201, "second import").data()
		cells := again["left_out"].([]any)
		if len(cells) != 1 || !strings.Contains(cells[0].(map[string]any)["error"].(string), "+493023125111") {
			t.Errorf("left out: %v", cells)
		}
		for number, extension := range map[string]string{"+493023125110": "311", "+493023125111": "312"} {
			if n := w.count(`SELECT COUNT(*) FROM dids d JOIN extensions e ON d.destination_id = CAST(e.id AS TEXT) WHERE d.number = ? AND e.number = ?`, number, extension); n != 1 {
				t.Errorf("%s does not lead to %s", number, extension)
			}
		}
	})
}

// An import makes no account with more rights than the importer may give,
// and none outside their department.
func TestAccountImportGivesNoMoreThanTheImporterMay(t *testing.T) {
	eachBulkWorld(t, func(t *testing.T, w *bulkWorld) {
		file := "Username,First name,Department,Role\n" +
			"u1,One,Sales,user\nu2,Two,Sales,manager\nu3,Three,Sales,owner\nu4,Four,Support,user\nu5,Five,,nobody\nmia,Six,,\n" +
			"u7,Seven,,\"<role name=\"\"system_owners\"\" />\"\n"
		r := w.mia.importCSV("/api/users/import", file)
		if r.status != 422 {
			t.Fatalf("import: %d %s", r.status, r.raw)
		}
		if got := refusedCells(t, r.data(), "refused"); got != "3 Role permission_denied; 4 Role role_invalid; 5 Department import_department_unknown; "+
			"6 Role role_invalid; 7 Username username_taken; 8 Role role_invalid" {
			t.Errorf("refused: %s", got)
		}
		// The refused rows as a file to correct: as they came, with the reason
		refused, err := csvfile.Read([]byte(r.data()["refused_file"].(string)), 100)
		if err != nil || len(refused.Rows) != 6 || strings.Join(refused.Header, ",") != "Username,First name,Department,Role,error" {
			t.Fatalf("refused file %q, %v", r.data()["refused_file"], err)
		}
		if row := refused.Rows[5].Cells; row[0] != "u7" || row[3] != `<role name="system_owners" />` || !strings.HasPrefix(row[4], "Role: ") {
			t.Errorf("the last refused row %q", row)
		}
		if n := w.count(`SELECT COUNT(*) FROM accounts`); n != 2 {
			t.Errorf("%d accounts after a refused import", n)
		}
		w.mia.importCSV("/api/users/import?good_rows=true", file).want(t, 201, "good rows")
		if n := w.count(`SELECT COUNT(*) FROM accounts a JOIN memberships m ON m.account_id = a.id WHERE a.username = 'u1' AND m.role = 'user' AND m.department_id = ?`, w.sales); n != 1 {
			t.Error("the good row was not made")
		}
		if n := w.count(`SELECT COUNT(*) FROM accounts`); n != 3 {
			t.Errorf("%d accounts after the good rows", n)
		}
		plain := w.login("mia", "mia-password", "192.0.2.42")
		if r := plain.importCSV("/api/users/import?department_id="+w.support, "Username\nu8\n"); r.status != 404 {
			t.Errorf("into another department: %d %s", r.status, r.raw)
		}
	})
}

func TestBulkAccountChangeStaysInTheCallersDepartment(t *testing.T) {
	eachBulkWorld(t, func(t *testing.T, w *bulkWorld) {
		ana, ben := w.addUser(w.owner, "ana", w.sales, "user"), w.addUser(w.owner, "ben", w.sales, "user")
		sam, boss := w.addUser(w.owner, "sam", w.support, "user"), w.addUser(w.owner, "boss", w.sales, "manager")
		change := func(by *client, ids []string, more map[string]any) answer {
			body := map[string]any{"ids": ids}
			for k, v := range more {
				body[k] = v
			}
			return by.do("POST", "/api/users/bulk/update", body)
		}
		off := map[string]any{"enabled": false}
		role := map[string]any{"department_id": w.sales, "role": "receptionist"}
		for _, body := range []map[string]any{off, role} {
			sameAsUnknown(t, "another department's account", "account_not_found", change(w.mia, []string{ana, sam}, body), change(w.mia, []string{ana, "999999"}, body))
			// Ones she sees: refused as the routes that change one refuse them
			for what, id := range map[string]string{"an equal": boss, "their own account": w.miaID} {
				if r := change(w.mia, []string{ana, id}, body); r.status != 403 || r.code() != "permission_denied" {
					t.Errorf("%s: %d %s", what, r.status, r.raw)
				}
			}
		}
		if n := w.count(`SELECT COUNT(*) FROM accounts WHERE status = 'disabled'`) + w.count(`SELECT COUNT(*) FROM memberships WHERE role = 'receptionist'`); n != 0 {
			t.Fatalf("a refused request changed %d accounts", n)
		}
		if r := change(w.mia, []string{ana}, map[string]any{"department_id": w.support, "role": "user"}); r.status != 404 || r.code() != "department_not_found" {
			t.Errorf("into another department: %d %s", r.status, r.raw)
		}
		if r := change(w.mia, []string{ana}, map[string]any{"department_id": w.sales, "role": "manager"}); r.status != 403 {
			t.Errorf("a role as high as their own: %d %s", r.status, r.raw)
		}
		change(w.mia, []string{ana, ben}, off).want(t, 200, "disable")
		change(w.mia, []string{ana, ben}, role).want(t, 200, "role")
		if n := w.count(`SELECT COUNT(*) FROM accounts a JOIN memberships m ON m.account_id = a.id WHERE a.status = 'disabled' AND m.role = 'receptionist'`); n != 2 {
			t.Errorf("changed accounts: %d", n)
		}
		if n := w.count(`SELECT COUNT(*) FROM audit_log WHERE action IN ('account.disabled', 'department.member_set') AND details LIKE '%"bulk":true%'`); n != 4 {
			t.Errorf("audit entries: %d", n)
		}
		// The owner moves them to the other department, out of this one
		change(w.owner, []string{ana, ben}, map[string]any{"department_id": w.support, "move": true}).want(t, 200, "move")
		if n := w.count(`SELECT COUNT(*) FROM memberships WHERE department_id = ? AND role = 'user'`, w.support); n != 3 {
			t.Errorf("members after the move: %d", n)
		}
		if n := w.count(`SELECT COUNT(*) FROM memberships WHERE account_id IN (?, ?)`, ana, ben); n != 2 {
			t.Errorf("memberships after the move: %d", n)
		}
	})
}

func TestAccountsExportIsSafeInASpreadsheetAndSorted(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newBulkWorld(t, db, false)
		w.owner.do("POST", "/api/users", map[string]any{"username": "zed", "first_name": "=1+1", "last_name": "Zed", "department_id": w.sales}).want(t, 201, "zed")
		w.addUser(w.owner, "sam", w.support, "user")
		rows, err := exportfile.Read(w.mia.do("GET", "/api/users/export", nil).want(t, 200, "export").raw, ',')
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 3 || rows[1][0] != "mia" || rows[2][0] != "zed" || rows[2][2] != "'=1+1" || rows[2][4] != "Sales" {
			t.Errorf("export: %v", rows)
		}
		names := func(path string) string {
			var out []string
			for _, it := range w.owner.do("GET", path, nil).want(t, 200, path).items() {
				m := it.(map[string]any)
				if u, ok := m["user"].(map[string]any); ok {
					m = u
				}
				out = append(out, m["username"].(string))
			}
			return strings.Join(out, " ")
		}
		x := w.extension("302", w.sales)
		w.owner.do("PATCH", "/api/extensions/"+x, map[string]any{"account_id": w.miaID}).want(t, 200, "mia's extension")
		// People without a value of the order come last either way
		for path, want := range map[string]string{
			"/api/users?sort=-username":      "zed sam olivia mia",
			"/api/users?sort=last_sign_in":   "olivia mia sam zed",
			"/api/users?sort=-last_sign_in":  "mia olivia sam zed",
			"/api/people?sort=-name":         "olivia zed sam mia",
			"/api/people?sort=-extension":    "mia sam zed olivia",
			"/api/people?sort=-last_sign_in": "mia olivia sam zed",
		} {
			if got := names(path); got != want {
				t.Errorf("%s: %s, want %s", path, got, want)
			}
		}
		if r := w.owner.do("GET", "/api/users?sort=password_hash", nil); r.code() != "filter_invalid" {
			t.Errorf("an unknown order: %d %s", r.status, r.raw)
		}
	})
}

// A person reads the sign-ins and changes of their own account only, and
// not where an administrator came from.
func TestOwnSecurityEvents(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newBulkWorld(t, db, false)
		w.owner.do("PUT", "/api/departments/"+w.support+"/members/"+w.miaID, map[string]any{"role": "user"}).want(t, 200, "two departments")
		w.owner.do("POST", "/api/users/"+w.miaID+"/password-link", nil).want(t, 201, "password link")
		w.client("203.0.113.9").do("POST", "/api/auth/login", map[string]any{"username": "mia", "password": "wrong"})
		w.client("203.0.113.8").do("POST", "/api/auth/login", map[string]any{"username": "mia2", "password": "wrong"})
		// A new address, where password links go, and one session the
		// administrator ended; another name alone is no matter of security.
		w.owner.do("PATCH", "/api/users/"+w.miaID, map[string]any{"first_name": "Maria"}).want(t, 200, "name")
		w.owner.do("PATCH", "/api/users/"+w.miaID, map[string]any{"email": "mia.new@example.com"}).want(t, 200, "address")
		sessions := w.owner.do("GET", "/api/users/"+w.miaID+"/sessions", nil).want(t, 200, "sessions").items()
		old := w.client("203.0.113.10")
		old.do("POST", "/api/auth/login", map[string]any{"username": "mia", "password": "mia-password"}).want(t, 200, "a second session")
		for _, it := range w.owner.do("GET", "/api/users/"+w.miaID+"/sessions", nil).want(t, 200, "sessions").items() {
			if id := it.(map[string]any)["id"].(string); !slices.ContainsFunc(sessions, func(x any) bool { return x.(map[string]any)["id"] == id }) {
				w.owner.do("DELETE", "/api/users/"+w.miaID+"/sessions/"+id, nil).want(t, 200, "end the session")
			}
		}
		for _, it := range w.owner.do("GET", "/api/me/security-events", nil).want(t, 200, "the owner's events").items() {
			if m := it.(map[string]any); m["action"] == "session.ended" {
				t.Errorf("the owner's own events have the session of somebody else: %v", m)
			}
		}
		var got []string
		for _, it := range w.mia.do("GET", "/api/me/security-events", nil).want(t, 200, "events").items() {
			m := it.(map[string]any)
			got = append(got, fmt.Sprintf("%s own=%v by=%s ip=%s", m["action"], m["own"], m["by_name"], m["ip"]))
		}
		want := []string{"session.ended own=false by=olivia ip=", "auth.signed_in own=true by= ip=203.0.113.10",
			"account.updated own=false by=olivia ip=", "auth.sign_in_failed own=false by= ip=203.0.113.9", "account.password_link_created own=false by=olivia ip=",
			"auth.signed_in own=true by= ip=192.0.2.41"}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("events:\n%s", strings.Join(got, "\n"))
		}
	})
}

// A help line or an emergency number is nobody's own number, however the
// file writes it: also as the digits a spreadsheet leaves of its E.164 form.
func TestNumberImportTakesNoHelpLineOrEmergencyNumber(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newBulkWorld(t, db, false)
		cells := []string{"112", "0112", "+49112", "0049112", "49112", "110", "116117", "+49116117", "0049116117", "49116117",
			"08001110111", "+498001110111", "498001110111"}
		r := w.owner.importCSV("/api/dids/import?trunk_id="+w.trunk, "Number\n"+strings.Join(cells, "\n")+"\n")
		if r.status != 422 {
			t.Fatalf("import: %d %s", r.status, r.raw)
		}
		for _, row := range r.data()["rows"].([]any) {
			if m := row.(map[string]any); m["ok"] != false {
				t.Errorf("%s is imported as %v", cells[int(m["row"].(float64))-2], m["number"])
			}
		}
	})
}

// Disabling an account the directory check disabled takes it from the
// check's hands, in a bulk change as with POST /api/users/{id}/disable: the
// check does not enable it again.
func TestBulkDisableTakesAnAccountFromTheDirectoryCheck(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newBulkWorld(t, db, false)
		lea := w.addUser(w.owner, "lea", w.sales, "user")
		now := store.TimeValue(time.Now())
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET identity_source = 'ldap', status = 'disabled', disabled_at = ?, directory_disabled_at = ? WHERE id = ?`, now, now, lea); err != nil {
			t.Fatal(err)
		}
		w.owner.do("POST", "/api/users/bulk/update", map[string]any{"ids": []string{lea}, "enabled": false}).want(t, 200, "disable")
		if n := w.count(`SELECT COUNT(*) FROM accounts WHERE id = ? AND status = 'disabled' AND directory_disabled_at IS NULL`, lea); n != 1 {
			t.Error("the directory check may enable the account again")
		}
	})
}

// Several extensions moved to another company leave what they held of the
// old one there, as one that moves alone does (#512, #766).
func TestBulkMoveToAnotherCompanyLeavesTheOldOne(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newLinkedCompanies(t, newServer(t, db, nil), db)
		count := func(query string, args ...any) int {
			t.Helper()
			var n int
			if err := db.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		held := `SELECT (SELECT COUNT(*) FROM voicemail_box_members WHERE extension_id IN (?, ?)) + (SELECT COUNT(*) FROM queue_agents WHERE extension_id IN (?, ?))`
		if n := count(held, w.anaExt, w.beaExt, w.anaExt, w.beaExt); n != 3 {
			t.Fatalf("memberships before the move: %d", n)
		}
		w.owner.do("POST", "/api/extensions/bulk/update", map[string]any{"ids": []string{w.anaExt, w.beaExt}, "department_id": w.b}).want(t, 200, "move")
		if n := count(held, w.anaExt, w.beaExt, w.anaExt, w.beaExt); n != 0 {
			t.Errorf("%d memberships of the old company are left", n)
		}
		if n := count(`SELECT COUNT(*) FROM extensions WHERE id IN (?, ?) AND department_id = ? AND account_id IS NULL`, w.anaExt, w.beaExt, w.b); n != 2 {
			t.Errorf("%d extensions moved without their people", n)
		}
		if n := count(`SELECT COUNT(*) FROM audit_log WHERE action = 'extension.left_company' AND department_id = ?`, w.a); n != 2 {
			t.Errorf("%d entries in the old company's log", n)
		}
	})
}

// A bulk change neither touches an account with a system role nor gives
// one, and nobody disables themselves with it.
func TestBulkAccountChangeLeavesSystemRolesAlone(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newBulkWorld(t, db, false)
		ana, root := w.addUser(w.owner, "ana", w.sales, "user"), w.addUser(w.owner, "root", w.sales, "user")
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET system_role = 'owner' WHERE id = ?`, root); err != nil {
			t.Fatal(err)
		}
		var self string
		if err := db.QueryRow(t.Context(), `SELECT CAST(id AS TEXT) FROM accounts WHERE username = 'olivia'`).Scan(&self); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			what, id, code string
			body           map[string]any
		}{
			{"disable an owner", root, "bulk_system_role", map[string]any{"enabled": false}},
			{"an owner's role", root, "bulk_system_role", map[string]any{"department_id": w.sales, "role": "receptionist"}},
			{"disable themselves", self, "permission_denied", map[string]any{"enabled": false}},
			{"give owner", ana, "role_invalid", map[string]any{"department_id": w.sales, "role": "owner"}},
			{"give system admin", ana, "role_invalid", map[string]any{"department_id": w.sales, "role": "system_admin"}},
		} {
			c.body["ids"] = []string{ana, c.id}
			if r := w.owner.do("POST", "/api/users/bulk/update", c.body); r.code() != c.code {
				t.Errorf("%s: %d %s", c.what, r.status, r.raw)
			}
		}
		if n := w.count(`SELECT COUNT(*) FROM accounts WHERE status = 'disabled'`) + w.count(`SELECT COUNT(*) FROM memberships WHERE role = 'receptionist'`); n != 0 {
			t.Errorf("refused requests changed %d records", n)
		}
	})
}

// An address another account has as a confirmed one is not confirmed for an
// imported account either, also when the other one is an earlier row.
func TestAccountImportConfirmsAnAddressOnce(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		w := newBulkWorld(t, db, false)
		w.owner.importCSV("/api/users/import?send_mail=false", "Username,Email\nu1,ana@fernhill.example\nu2,ANA@fernhill.example\n").want(t, 201, "import")
		if n := w.count(`SELECT COUNT(*) FROM accounts WHERE lower(email) = 'ana@fernhill.example' AND email_confirmed = 1`); n != 1 {
			t.Errorf("%d accounts have the address confirmed", n)
		}
	})
}
