package console

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// A department, a queue and an extension choose the prompt set they speak
// with (#231): calls hear it at once, an account names only sets it may
// see, and with several companies none speaks with another's.
func TestADepartmentAQueueAndAnExtensionChooseTheirPromptSet(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lib := prompts.NewLibrary(prompts.MustLoad())
		m := media.New(t.TempDir(), db, lib)
		s := newServerWith(t, db, nil, func(o *Options) { o.Media = m })
		owner := s.setup()
		sales := defaultDepartment(t, owner)
		support := s.department(owner, "Support")
		set := func(name, department string) string {
			id := owner.do("POST", "/api/prompts/sets", map[string]any{"name": name, "department_id": department}).want(t, 201, name).data()["id"].(string)
			owner.upload("/api/prompts/sets/"+id+"/sounds/queue.full?language=en", "file", name+".wav", speechWAV(8000)).want(t, 200, "upload")
			return id
		}
		voice, other := set("Sales voice", sales), set("Support voice", support)
		file := func(id string) string {
			var folder string
			if err := db.QueryRow(t.Context(), `SELECT folder FROM prompt_recordings WHERE set_id = ?`, id).Scan(&folder); err != nil {
				t.Fatal(err)
			}
			return folder
		}
		hears := func(department, extension string) string {
			got, _ := prompts.Player{Library: lib, Languages: []string{"en"}, Department: department, Extension: extension}.Media(prompts.Say("queue.full", nil))
			return strings.Join(got, " ")
		}
		speaks := func(department, extension, id string) {
			t.Helper()
			if got := hears(department, extension); id == "" && got != "" || id != "" && !strings.Contains(got, file(id)) {
				t.Errorf("department %s, extension %q hears %q, want the set %q", department, extension, got, id)
			}
		}

		if a := owner.do("PATCH", "/api/departments/"+sales, map[string]any{"prompt_set_id": voice}).want(t, 200, "choose"); a.data()["prompt_set_id"] != voice {
			t.Errorf("the department answers %s", a.raw)
		}
		speaks(sales, "", voice)
		speaks(support, "", "")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "310", "name": "Ada", "department_id": sales, "prompt_set_id": other}).
			want(t, 201, "extension").data()["id"].(string)
		speaks(sales, ext, other)
		queue := owner.do("POST", "/api/queues", map[string]any{"number": "600", "name": "Sales", "department_id": sales, "prompt_set_id": other}).
			want(t, 201, "queue").data()["id"].(string)
		uses := []string{}
		for _, u := range owner.do("GET", "/api/prompts/sets/"+other, nil).want(t, 200, "set").data()["uses"].([]any) {
			uses = append(uses, u.(map[string]any)["kind"].(string)+" "+u.(map[string]any)["name"].(string))
		}
		if got := strings.Join(uses, ","); got != "queue Sales,extension 310" {
			t.Errorf("the set's uses: %s", got)
		}

		// Gina runs Sales and does not see Support's set, nor what of
		// Support names hers
		s.addUser(owner, "gina", sales, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.31")
		for path, method := range map[string]string{"/api/extensions/" + ext: "PATCH", "/api/queues/" + queue: "PATCH"} {
			gina.do(method, path, map[string]any{"prompt_set_id": other}).want(t, 200, "what it names already")
			gina.do(method, path, map[string]any{"prompt_set_id": voice}).want(t, 200, "her own")
			if a := gina.do(method, path, map[string]any{"prompt_set_id": other}); a.status != 400 || a.code() != "prompt_set_invalid" {
				t.Errorf("%s names a set she does not see: %d %s", path, a.status, a.raw)
			}
		}
		speaks(sales, ext, voice)
		// A menu too, new or changed, in the words of a set that does not exist
		menu := func(in map[string]any) map[string]any {
			in["number"], in["name"], in["department_id"] = "800", "Sales menu", sales
			in["options"] = []any{map[string]any{"key": "9", "action": "repeat"}}
			return in
		}
		if a := gina.do("POST", "/api/ivr-menus", menu(map[string]any{"prompt_set_id": other})); a.status != 400 || a.code() != "ivr_prompt_set_invalid" {
			t.Errorf("a new menu names a set she does not see: %d %s", a.status, a.raw)
		}
		path := "/api/ivr-menus/" + owner.do("POST", "/api/ivr-menus", menu(map[string]any{"prompt_set_id": other})).want(t, 201, "menu").data()["id"].(string)
		gina.do("PATCH", path, map[string]any{"prompt_set_id": other, "name": "Sales line"}).want(t, 200, "what the menu names already")
		gina.do("PATCH", path, map[string]any{"prompt_set_id": voice}).want(t, 200, "her own on a menu")
		hidden := gina.do("PATCH", path, map[string]any{"prompt_set_id": other})
		missing := gina.do("PATCH", path, map[string]any{"prompt_set_id": "999"})
		if hidden.status != 400 || hidden.code() != "ivr_prompt_set_invalid" || hidden.code() != missing.code() || hidden.status != missing.status {
			t.Errorf("a menu names a set she does not see: %d %s, one that does not exist: %d %s", hidden.status, hidden.raw, missing.status, missing.raw)
		}
		owner.do("DELETE", path, nil).want(t, 200, "delete the menu")
		owner.do("PATCH", "/api/departments/"+support, map[string]any{"prompt_set_id": voice}).want(t, 200, "one company: any set")
		speaks(support, "", voice)
		if a := gina.do("GET", "/api/prompts/sets/"+voice, nil).want(t, 200, "her set"); strings.Contains(string(a.raw), "Support\"") {
			t.Errorf("she reads what of Support names it: %s", a.raw)
		}
		if a := owner.do("PATCH", "/api/departments/"+sales, map[string]any{"prompt_set_id": "999"}); a.status != 400 || a.code() != "prompt_set_invalid" {
			t.Errorf("a set that does not exist: %d %s", a.status, a.raw)
		}
		if _, n, err := auditlog.List(t.Context(), db, auditlog.Filter{Action: "department.updated"}, 10, 0); err != nil || n != 2 {
			t.Errorf("audit: %d %v", n, err)
		}

		// Two companies: each speaks with its own sets only
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
		speaks(sales, "", voice)
		speaks(support, "", "")
		if a := owner.do("GET", "/api/departments/"+support, nil).want(t, 200, "support"); a.data()["prompt_set_id"] != "" {
			t.Errorf("Support still names Sales' set: %s", a.raw)
		}
		for path, in := range map[string]map[string]any{
			"/api/departments/" + support: {"prompt_set_id": voice},
			"/api/extensions/" + ext:      {"prompt_set_id": other},
			"/api/queues/" + queue:        {"prompt_set_id": other},
		} {
			if a := owner.do("PATCH", path, in); a.status != 400 || a.code() != "prompt_set_invalid" {
				t.Errorf("%s names another company's set: %d %s", path, a.status, a.raw)
			}
		}
		owner.do("PATCH", "/api/departments/"+support, map[string]any{"prompt_set_id": other}).want(t, 200, "its own")
		speaks(support, "", other)
		// An extension that moves to another company leaves the set behind
		if a := owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"department_id": support}).want(t, 200, "move"); a.data()["prompt_set_id"] != "" {
			t.Errorf("the moved extension keeps the set: %s", a.raw)
		}

		// A deleted set gives the word back to the packs
		owner.do("DELETE", "/api/prompts/sets/"+voice, nil).want(t, 200, "delete")
		speaks(sales, "", "")
	})
}
