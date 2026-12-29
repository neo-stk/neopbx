package console

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// An announcement gets a name and recordings, a queue, a menu, a holiday
// and a call flow play it by its key, and it cannot go while they do.
func TestAnnouncementsArePickedByName(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		folders := t.TempDir()
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": folders})
		owner := s.setup()
		ctx := context.Background()

		owner.do("POST", "/api/announcements", map[string]any{"name": " "}).want(t, 400, "no name")
		made := owner.do("POST", "/api/announcements", map[string]any{"name": " Stocktaking "}).want(t, 201, "create").data()
		id, key := made["id"].(string), made["key"].(string)
		if made["name"] != "Stocktaking" || key != "announcement."+id {
			t.Fatalf("created %v", made)
		}
		if a := owner.do("POST", "/api/announcements", map[string]any{"name": "stocktaking"}); a.status != 409 || a.code() != "announcement_name_taken" {
			t.Errorf("the name again: %d %s", a.status, a.raw)
		}

		// Recordings: what is refused, a language of its own, the replaced
		// folder goes, and no path comes from the upload's name
		rec := "/api/announcements/" + id + "/recordings/"
		if a := owner.upload(rec+"default", "file", "x.wav", []byte("no audio")); a.status != 400 || a.code() != "prompt_upload_format" {
			t.Errorf("no audio: %d %s", a.status, a.raw)
		}
		if a := owner.upload(rec+"German", "file", "x.wav", speechWAV(8000)); a.status != 400 || a.code() != "announcement_language_invalid" {
			t.Errorf("a language that is none: %d %s", a.status, a.raw)
		}
		owner.upload(rec+"default", "file", "../../../etc/closed.wav", speechWAV(8000)).want(t, 200, "upload")
		folder := func(lang string) string {
			t.Helper()
			var f string
			if err := db.QueryRow(ctx, `SELECT folder FROM announcement_recordings WHERE announcement_id = ? AND language = ?`, id, lang).Scan(&f); err != nil {
				t.Fatal(err)
			}
			return f
		}
		first := folder("")
		if !strings.HasPrefix(first, "custom/") || strings.Contains(first, "closed") {
			t.Errorf("the folder is %s", first)
		}
		owner.upload(rec+"default", "file", "closed.wav", speechWAV(16000)).want(t, 200, "replace")
		if _, err := os.Stat(filepath.Join(folders, filepath.FromSlash(first))); !os.IsNotExist(err) {
			t.Errorf("the replaced recording's folder is still there: %v", err)
		}
		if a := owner.upload(rec+"de", "file", "zu.wav", speechWAV(8000)).want(t, 200, "German"); len(a.data()["recordings"].([]any)) != 2 {
			t.Errorf("recordings %s", a.raw)
		}
		if a := owner.do("GET", rec+"de", nil); a.status != 200 || !strings.HasPrefix(string(a.raw), "RIFF") {
			t.Errorf("listen: %d", a.status)
		}
		if a := owner.do("GET", rec+"fr", nil); a.status != 404 {
			t.Errorf("a language without a recording: %d", a.status)
		}

		// What plays it
		menu := owner.do("POST", "/api/ivr-menus", map[string]any{"number": "500", "name": "Main",
			"greetings": []any{map[string]any{"language": "", "prompt": key}}}).want(t, 201, "menu").data()["id"].(string)
		owner.do("POST", "/api/queues", map[string]any{"number": "600", "name": "Sales", "intro_prompt": key}).want(t, 201, "queue")
		owner.do("POST", "/api/schedules", map[string]any{"name": "Office", "holidays": []any{map[string]any{"name": "Closed", "date": "2027-01-04",
			"end_date": "", "yearly": false, "prompt": key}}}).want(t, 201, "office hours")
		for _, body := range []struct {
			path string
			in   map[string]any
		}{
			{"/api/ivr-menus", map[string]any{"number": "501", "name": "x", "greetings": []any{map[string]any{"language": "", "prompt": "announcement.999"}}}},
			{"/api/queues", map[string]any{"number": "601", "name": "x", "comfort_prompts": []string{"announcement.999"}}},
		} {
			if a := owner.do("POST", body.path, body.in); a.status != 400 || a.code() != "announcement_invalid" {
				t.Errorf("%s with an announcement that does not exist: %d %s", body.path, a.status, a.raw)
			}
		}
		kinds := []string{}
		for _, u := range owner.do("GET", "/api/announcements/"+id, nil).want(t, 200, "show").data()["uses"].([]any) {
			kinds = append(kinds, u.(map[string]any)["kind"].(string)+" "+u.(map[string]any)["name"].(string))
		}
		for _, want := range []string{"ivr_menu Main", "queue Sales", "schedule Office"} {
			if !strings.Contains(strings.Join(kinds, ","), want) {
				t.Errorf("played by %v, want %s", kinds, want)
			}
		}
		if a := owner.do("DELETE", "/api/announcements/"+id, nil); a.status != 409 || a.code() != "announcement_in_use" {
			t.Errorf("delete while it plays: %d %s", a.status, a.raw)
		}

		// One that nothing plays goes with its files
		other := owner.do("POST", "/api/announcements", map[string]any{"name": "Old"}).want(t, 201, "another").data()["id"].(string)
		owner.upload("/api/announcements/"+other+"/recordings/default", "file", "a.wav", speechWAV(8000)).want(t, 200, "upload")
		id = other
		gone := folder("")
		owner.do("DELETE", "/api/announcements/"+other, nil).want(t, 200, "delete")
		if _, err := os.Stat(filepath.Join(folders, filepath.FromSlash(gone))); !os.IsNotExist(err) {
			t.Errorf("the deleted announcement's folder is still there: %v", err)
		}
		if a := owner.do("PATCH", "/api/ivr-menus/"+menu, map[string]any{"prompt_set_id": "999"}); a.code() != "ivr_prompt_set_invalid" {
			t.Errorf("a prompt set that does not exist: %s", a.raw)
		}
		for action, n := range map[string]int{"announcement.created": 2, "announcement.recording_uploaded": 4, "announcement.deleted": 1} {
			_, total, err := auditlog.List(ctx, db, auditlog.Filter{Action: action}, 10, 0)
			if err != nil || total != n {
				t.Errorf("audit %s: %d %v, want %d", action, total, err, n)
			}
		}
	})
}

// Two departments and two companies: prompt.view and prompt.edit reach the
// announcements of their own department, and in multi-company mode no
// record plays, picks or holds on to another company's.
func TestAnnouncementsStayInTheirDepartmentAndCompany(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		home := defaultDepartment(t, owner)
		other := s.department(owner, "Company B")
		s.addUser(owner, "gina", home, "group_admin")
		s.addUser(owner, "gero", other, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.31")
		gero := s.login("gero", "gero-password", "192.0.2.32")

		a := owner.do("POST", "/api/announcements", map[string]any{"name": "A", "department_id": home}).want(t, 201, "A").data()
		path, key := "/api/announcements/"+a["id"].(string), a["key"].(string)
		gina.upload(path+"/recordings/default", "file", "a.wav", speechWAV(8000)).want(t, 200, "in the own department")
		for _, r := range []struct{ method, path string }{{"GET", path}, {"PATCH", path}, {"DELETE", path},
			{"GET", path + "/recordings/default"}, {"DELETE", path + "/recordings/default"}} {
			var body any
			if r.method == "PATCH" {
				body = map[string]any{"name": "mine"}
			}
			if got := gero.do(r.method, r.path, body); got.status != 404 {
				t.Errorf("%s %s of another department: %d %s", r.method, r.path, got.status, got.raw)
			}
		}
		if got := gero.upload(path+"/recordings/default", "file", "a.wav", speechWAV(8000)); got.status != 404 {
			t.Errorf("upload to another department: %d", got.status)
		}
		if got := gero.do("GET", "/api/announcements", nil).want(t, 200, "list"); len(got.items()) != 0 {
			t.Errorf("another department's announcements are listed: %s", got.raw)
		}
		forB := "/api/announcements?for_department=" + other
		if got := owner.do("GET", forB, nil).want(t, 200, "one company"); len(got.items()) != 1 {
			t.Errorf("one company: a record of B may play %s", got.raw)
		}
		if err := db.InTx(t.Context(), func(tx *store.Tx) error { return access.SetMultiCompany(t.Context(), tx, true) }); err != nil {
			t.Fatal(err)
		}
		if got := owner.do("GET", forB, nil).want(t, 200, "several companies"); len(got.items()) != 0 {
			t.Errorf("several companies: a record of B may play %s", got.raw)
		}
		if err := db.InTx(t.Context(), func(tx *store.Tx) error { return access.SetMultiCompany(t.Context(), tx, false) }); err != nil {
			t.Fatal(err)
		}
		if got := gero.do("POST", "/api/announcements", map[string]any{"name": "B", "department_id": home}); got.status != 404 {
			t.Errorf("add to another department: %d", got.status)
		}

		// Who edits in one department and only sees the other changes nothing
		// there
		owner.do("POST", "/api/roles", map[string]any{"key": "listener", "name": "Listener", "base_role": "group_admin",
			"permissions": []string{"prompt.view"}}).want(t, 201, "a role that sees")
		lea := s.addUser(owner, "lea", other, "group_admin")
		owner.do("PUT", "/api/departments/"+home+"/members/"+lea, map[string]any{"role": "listener"}).want(t, 200, "second membership")
		l := s.login("lea", "lea-password", "192.0.2.33")
		l.do("GET", path+"/recordings/default", nil).want(t, 200, "lea listens")
		for method, on := range map[string]string{"PATCH": path, "DELETE": path + "/recordings/default"} {
			if got := l.do(method, on, map[string]any{"name": "mine"}); got.status != 403 {
				t.Errorf("%s %s by who only sees it: %d %s", method, on, got.status, got.raw)
			}
		}
		if got := l.upload(path+"/recordings/default", "file", "a.wav", speechWAV(8000)); got.status != 403 {
			t.Errorf("upload by who only sees it: %d", got.status)
		}
		if got := l.do("DELETE", path, nil); got.status != 403 {
			t.Errorf("delete by who only sees it: %d", got.status)
		}
		owner.do("DELETE", "/api/departments/"+home+"/members/"+lea, nil).want(t, 200, "one department again")

		// A record of the other department that plays it is not named
		menu := owner.do("POST", "/api/ivr-menus", map[string]any{"number": "500", "name": "Secret menu", "department_id": other,
			"greetings": []any{map[string]any{"language": "", "prompt": key}}}).want(t, 201, "one company: any department").data()["id"].(string)
		if got := gina.do("GET", path, nil).want(t, 200, "show"); strings.Contains(string(got.raw), "Secret") || !strings.Contains(string(got.raw), `"kind":"ivr_menu"`) {
			t.Errorf("what plays it: %s", got.raw)
		}

		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
		set := owner.do("POST", "/api/prompts/sets", map[string]any{"name": "Voice", "department_id": home}).want(t, 201, "set").data()["id"].(string)
		for name, in := range map[string]map[string]any{
			"announcement_invalid":   {"name": "Other"},
			"ivr_prompt_set_invalid": {"greetings": []any{}, "prompt_set_id": set},
		} {
			if got := owner.do("PATCH", "/api/ivr-menus/"+menu, in); got.status != 400 || got.code() != name {
				t.Errorf("%v on another company's menu: %d %s", in, got.status, got.raw)
			}
		}
		if got := owner.do("POST", "/api/queues", map[string]any{"number": "600", "name": "q", "department_id": other, "comfort_prompts": []string{key}}); got.code() != "announcement_invalid" {
			t.Errorf("another company's queue: %d %s", got.status, got.raw)
		}
		if got := owner.do("POST", "/api/schedules", map[string]any{"name": "h", "department_id": other, "holidays": []any{map[string]any{"name": "x",
			"date": "2027-01-04", "end_date": "", "yearly": false, "prompt": key}}}); got.code() != "announcement_invalid" {
			t.Errorf("another company's holiday: %d %s", got.status, got.raw)
		}
	})
}
