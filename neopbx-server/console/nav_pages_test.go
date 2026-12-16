package console

import (
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/webui"
)

func TestQueueSupervisionAddsOnlyTheLiveAndWallboardLinks(t *testing.T) {
	for _, mode := range []string{"departments", "companies"} {
		t.Run(mode, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				server := newServer(t, db, nil)
				owner := server.setup()
				sales := defaultDepartment(t, owner)
				support := server.department(owner, "Support")
				if mode == "companies" {
					owner.stepUp(ownerPassword)
					owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
				}
				type team struct {
					person                           *client
					account, extension, queue, board string
				}
				makeTeam := func(department, username, number, queueNumber string) team {
					account := server.addUser(owner, username, department, "user")
					extension := owner.do("POST", "/api/extensions", map[string]any{
						"name": username, "number": number, "account_id": account, "department_id": department,
					}).want(t, 201, "extension").data()["id"].(string)
					queue := owner.do("POST", "/api/queues", map[string]any{
						"name": username, "number": queueNumber, "department_id": department,
					}).want(t, 201, "queue").data()["id"].(string)
					board := owner.do("POST", "/api/wallboards", map[string]any{
						"name": username, "queue_ids": []string{queue}, "department_id": department,
					}).want(t, 201, "board").data()["id"].(string)
					return team{server.login(username, username+"-password", "192.0.2.49"), account, extension, queue, board}
				}
				teams := []team{makeTeam(sales, "anna", "201", "701"), makeTeam(support, "ben", "301", "801")}
				checkLinks := func(person *client, want ...string) {
					t.Helper()
					boot := person.do("GET", "/api/console/bootstrap", nil).want(t, 200, "bootstrap").data()
					if slices.Contains(boot["permissions"].([]any), "queue.view") {
						t.Fatal("supervision granted queue.view")
					}
					var links []string
					for _, area := range boot["nav"].([]any) {
						if area.(map[string]any)["id"] == "supervisor" {
							for _, entry := range area.(map[string]any)["entries"].([]any) {
								links = append(links, entry.(map[string]any)["href"].(string))
							}
						}
					}
					if !slices.Equal(links, want) {
						t.Errorf("supervisor links %v, want %v", links, want)
					}
					policy := boot["access"].(map[string]any)
					if policy["sections"].(map[string]any)["queues"] != "none" {
						t.Fatal("supervision opened the queue administration panel")
					}
					blocked := map[any]bool{}
					for _, raw := range policy["pages"].([]any) {
						page := raw.(map[string]any)
						if page["section"] == "queues" {
							blocked[page["prefix"]] = true
						}
					}
					wantBlocked := !slices.Contains(want, "/supervisor/wallboard")
					if !blocked["/admin/incoming-calls/queues"] || blocked["/supervisor/wallboard"] != wantBlocked {
						t.Errorf("pages blocked by the queues panel: %v, wanted links %v", blocked, want)
					}
				}
				for index, own := range teams {
					other := teams[1-index]
					path := "/api/queues/" + own.queue + "/supervisors"
					checkLinks(own.person)
					owner.do("PUT", path, map[string]any{"extension_ids": []string{own.extension}}).want(t, 200, "assign")
					checkLinks(own.person, "/supervisor/live", "/supervisor/wallboard")
					checkLinks(other.person)
					own.person.do("GET", "/api/queues", nil).want(t, 403, "queue administration")
					own.person.do("GET", "/api/supervisor/live", nil).want(t, 200, "live")
					own.person.do("GET", "/api/wallboards/"+own.board, nil).want(t, 200, "own board")
					own.person.do("GET", "/api/wallboards/"+other.board, nil).want(t, 404, "other board")
					own.person.do("GET", "/api/supervisor/queues/"+other.queue, nil).want(t, 404, "other queue")
					setPanel := func(levels map[string]string) {
						subject := access.AccountSubject(mustID(t, own.account))
						if err := db.InTx(t.Context(), func(tx *store.Tx) error {
							return access.SetPanelRows(t.Context(), tx, signinproof.ForTest(), subject, levels)
						}); err != nil {
							t.Fatal(err)
						}
					}
					setPanel(map[string]string{"queues": "none"})
					checkLinks(own.person)
					setPanel(nil)
					checkLinks(own.person, "/supervisor/live", "/supervisor/wallboard")
					owner.do("PUT", path, map[string]any{"extension_ids": []string{}}).want(t, 200, "remove")
					checkLinks(own.person)
					own.person.do("GET", "/api/supervisor/live", nil).want(t, 403, "after removal")
				}
			})
		})
	}
}

// The navigation of the bootstrap names only pages the web app's build
// has. A page that is planned but not built would answer "Page not found".
func TestTheNavigationNamesOnlyBuiltPages(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		routes := `[
	{"id": "/(console)/admin", "pattern": "^\\/admin\\/?$"},
	{"id": "/(console)/admin/people", "pattern": "^\\/admin\\/people\\/?$"},
	{"id": "/(console)/admin/settings/server", "pattern": "^\\/admin\\/settings\\/server\\/?$"},
	{"id": "/(console)/admin/settings/backup", "pattern": "^\\/admin\\/settings\\/backup\\/?$"},
	{"id": "/(caller)/phone", "pattern": "^\\/phone\\/?$"}
]`
		s := newServerWith(t, db, nil, func(o *Options) {
			o.WebUI = webui.NewFS(fstest.MapFS{
				"index.html":  {Data: []byte("<html>app</html>")},
				"routes.json": {Data: []byte(routes)},
			}, false)
		})
		owner := s.setup()
		hrefs := map[string]bool{}
		for _, area := range owner.do("GET", "/api/console/bootstrap", nil).data()["nav"].([]any) {
			entries := area.(map[string]any)["entries"].([]any)
			if len(entries) == 0 {
				t.Errorf("area %v is shown without an entry", area.(map[string]any)["id"])
			}
			for _, e := range entries {
				em := e.(map[string]any)
				hrefs[em["href"].(string)] = true
				for _, tab := range em["tabs"].([]any) {
					hrefs[tab.(map[string]any)["href"].(string)] = true
				}
			}
		}
		for _, want := range []string{"/phone", "/admin", "/admin/people", "/admin/settings/server", "/admin/settings/backup"} {
			if !hrefs[want] {
				t.Errorf("the navigation lacks %s, whose page is built", want)
			}
		}
		for _, not := range []string{"/admin/incoming-calls/ring-groups", "/admin/incoming-calls/queues", "/phone/meetings", "/admin/people/departments", "/supervisor/live"} {
			if hrefs[not] {
				t.Errorf("the navigation names %s, which the build has no page for", not)
			}
		}
	})
}
