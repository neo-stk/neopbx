package console

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// publicRoutes need no sign-in.
var publicRoutes = map[string]bool{
	"GET /api/health":                            true,
	"GET /api/openapi.json":                      true,
	"GET /api/i18n/languages":                    true,
	"GET /api/i18n/strings/{code}":               true,
	"GET /console-boot.js":                       true,
	"GET /css/branding.css":                      true,
	"GET /branding/favicon.svg":                  true,
	"GET /branding/logo":                         true,
	"GET /branding/logo-dark":                    true,
	"GET /api/console/strings/{lang}":            true,
	"PUT /api/console/language":                  true,
	"GET /api/auth/state":                        true,
	"POST /api/setup":                            true,
	"POST /api/auth/login":                       true,
	"POST /api/auth/login/second-factor":         true,
	"POST /api/auth/logout":                      true,
	"GET /api/auth/password-links/{token}":       true,
	"POST /api/auth/password-links/{token}":      true,
	"GET /api/auth/email-confirmations/{token}":  true,
	"POST /api/auth/email-confirmations/{token}": true,
	// An app invitation opened in a browser (docs/app-sign-in.md, Invitation)
	"POST /api/auth/invitation":          true,
	"POST /api/auth/invitation/password": true,
	"GET /api/auth/sign-in-options":      true,
	"GET /api/auth/oidc/{id}/icon":       true,
	"GET /api/auth/oidc/{id}/start":      true,
	"GET /api/auth/oidc/callback":        true,
	// A lookup provider sends the admin's browser back there; without the
	// session that started the sign-in it only leads to the settings
	"GET /api/lookup/callback/{key}": true,
	// The provider's server proves itself with the signed logout token
	"POST /api/auth/oidc/{id}/backchannel-logout": true,
	"POST /api/auth/password-reset":               true,
	"POST /api/auth/passkey/options":              true,
	"POST /api/auth/passkey":                      true,
	// The kiosk screen shows one wallboard with the token of its kiosk
	// link instead of a sign-in (docs/supervisor.md)
	"GET /api/kiosk/wallboard": true,
	// Desk phones fetch their files with their URL, user agent and
	// certificate, not a sign-in (docs/provisioning.md)
	"GET /provisioning/{id}/{token}/{file}":  true,
	"POST /provisioning/{id}/{token}/{file}": true,
	"GET /provisioning/mac/{file}":           true,
	// A remote site's gateway redeems its one-time code (docs/sbc.md)
	"POST /api/sites/pair": true,
	// The browser extension starts and polls its pairing with its own
	// poll secret before it has a token (docs/apps.md)
	"POST /api/clicktocall/pairings":            true,
	"POST /api/clicktocall/pairings/{id}/token": true,
	// The live chat widget on a website: its scripts and texts, and the
	// routes a visitor's browser calls with the widget's key, its origin
	// and the visitor's token (docs/live-chat.md)
	"GET /widget/v1/widget.js":           true,
	"GET /widget/v1/call.js":             true,
	"GET /widget/v1/lang/{code}":         true,
	"GET /widget/v1/w/{key}/config":      true,
	"POST /widget/v1/w/{key}/challenge":  true,
	"POST /widget/v1/w/{key}/sessions":   true,
	"POST /widget/v1/w/{key}/poll":       true,
	"POST /widget/v1/w/{key}/messages":   true,
	"POST /widget/v1/w/{key}/files":      true,
	"POST /widget/v1/w/{key}/end":        true,
	"POST /widget/v1/w/{key}/rating":     true,
	"POST /widget/v1/w/{key}/transcript": true,
	"POST /widget/v1/w/{key}/offline":    true,
	"POST /widget/v1/w/{key}/call":       true,
	// SMS providers prove themselves with the token in the address and
	// their signature (docs/chat.md)
	"POST /api/chat/sms/webhook/{token}": true,
	// The meeting page knows a participant by its key, guests have no
	// account (docs/meetings.md)
	"GET /api/meet/{link}":                                   true,
	"POST /api/meet/{link}/check":                            true,
	"POST /api/meet/{link}/join":                             true,
	"GET /api/meet/{link}/me":                                true,
	"POST /api/meet/{link}/token":                            true,
	"POST /api/meet/{link}/leave":                            true,
	"GET /api/meet/{link}/participants":                      true,
	"POST /api/meet/{link}/participants/{pid}/actions":       true,
	"POST /api/meet/{link}/actions":                          true,
	"POST /api/meet/{link}/hand":                             true,
	"GET /api/meet/{link}/messages":                          true,
	"POST /api/meet/{link}/messages":                         true,
	"POST /api/meet/{link}/dial-out":                         true,
	"GET /api/meet/{link}/invitation.ics":                    true,
	"POST /api/meetings/sfu-events":                          true,
	"POST /api/meet/{link}/files":                            true,
	"GET /api/meet/{link}/files/{file}":                      true,
	"GET /api/meet/{link}/questions":                         true,
	"POST /api/meet/{link}/questions":                        true,
	"POST /api/meet/{link}/questions/{question}/actions":     true,
	"GET /api/meet/{link}/polls":                             true,
	"POST /api/meet/{link}/polls":                            true,
	"POST /api/meet/{link}/polls/{poll}/votes":               true,
	"POST /api/meet/{link}/polls/{poll}/actions":             true,
	"GET /api/meet/{link}/shown":                             true,
	"POST /api/meet/{link}/shown/board":                      true,
	"POST /api/meet/{link}/shown/files":                      true,
	"DELETE /api/meet/{link}/shown/{shown}":                  true,
	"POST /api/meet/{link}/shown/{shown}/page":               true,
	"GET /api/meet/{link}/shown/{shown}/pages/{page}":        true,
	"POST /api/meet/{link}/shown/{shown}/strokes":            true,
	"DELETE /api/meet/{link}/shown/{shown}/strokes":          true,
	"DELETE /api/meet/{link}/shown/{shown}/strokes/{stroke}": true,
	// Native app discovery, sign-in, token refresh and domain associations
	// run before an app holds a session (docs/app-sign-in.md)
	"GET /api/app/discovery":                      true,
	"POST /api/app/sign-in/password":              true,
	"POST /api/app/sign-in/second-factor":         true,
	"POST /api/app/sign-in/passkey/options":       true,
	"POST /api/app/sign-in/passkey":               true,
	"POST /api/app/sign-in/provider/start":        true,
	"GET /api/app/sign-in/provider/browser":       true,
	"GET /api/app/step-up/provider/browser":       true,
	"POST /api/app/sign-in/provider/confirm":      true,
	"POST /api/app/sign-in/provider/exchange":     true,
	"POST /api/app/sign-in/enrolment":             true,
	"POST /api/app/invitation":                    true,
	"POST /api/app/enrolment":                     true,
	"POST /api/app/sign-in/invitation":            true,
	"POST /api/app/refresh":                       true,
	"GET /.well-known/apple-app-site-association": true,
	"GET /.well-known/assetlinks.json":            true,
	"GET /app/return":                             true,
	// A waking phone reads its pending items with its own device
	// credential (docs/push-relay.md)
	"GET /api/me/devices/{id}/push/pending":  true,
	"POST /api/me/devices/{id}/push/decline": true,
	// and the account registration's items with that registration's
	// device credential
	"GET /api/me/push/pending": true,
}

// Every route that needs a sign-in answers 401 signed out, every route
// with a permission answers 403 to an account without it, and the owner
// gets past every guard.
func TestEveryRouteChecksSignInAndPermission(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := s.department(owner, "Sales")
		s.addUser(owner, "ulf", dept, "user")
		target := s.addUser(owner, "tina", dept, "user")
		user := s.login("ulf", "ulf-password", "192.0.2.150")
		anon := s.client("192.0.2.151")
		owner.stepUp(ownerPassword)

		fill := func(path string) string {
			r := strings.NewReplacer("{code}", "en", "{lang}", "en", "{session_id}", "999", "{key}", "user",
				"{user_id}", target, "{token}", strings.Repeat("0", 64))
			path = r.Replace(path)
			switch {
			case strings.HasPrefix(path, "/api/departments/"):
				path = strings.Replace(path, "{id}", dept, 1)
			case strings.HasPrefix(path, "/api/tokens/"):
				path = strings.Replace(path, "{id}", "nope", 1)
			case strings.HasPrefix(path, "/api/notifications/"):
				path = strings.Replace(path, "{id}", "1", 1)
			case strings.HasPrefix(path, "/api/me/sessions/"):
				path = strings.Replace(path, "{id}", "999", 1)
			}
			return strings.Replace(path, "{id}", target, 1)
		}
		body := func(method string) any {
			if method == "GET" || method == "DELETE" {
				return nil
			}
			return map[string]any{}
		}
		routes := s.srv.Deps().Router.Routes()
		for _, rt := range routes {
			key := rt.Method + " " + rt.Path
			if publicRoutes[key] {
				continue
			}
			if a := anon.do(rt.Method, fill(rt.Path), body(rt.Method)); a.status != 401 {
				t.Errorf("%s signed out: %d %s", key, a.status, a.raw)
			}
			if len(rt.Permissions) > 0 {
				if a := user.do(rt.Method, fill(rt.Path), body(rt.Method)); a.status != 403 {
					t.Errorf("%s without %s: %d %s", key, rt.Permissions[0], a.status, a.raw)
				}
			}
		}
		// The owner last, with deletions at the end
		sort.SliceStable(routes, func(i, j int) bool { return routes[i].Method != "DELETE" && routes[j].Method == "DELETE" })
		for _, rt := range routes {
			key := rt.Method + " " + rt.Path
			if publicRoutes[key] || key == "POST /api/auth/logout-everywhere" {
				continue
			}
			a := owner.do(rt.Method, fill(rt.Path), body(rt.Method))
			if a.status == 401 || (a.status == 403 && a.code() == "permission_denied") || a.status >= 500 {
				t.Errorf("%s as the owner: %d %s", key, a.status, a.raw)
			}
		}
	})
}

// A manager sees and changes only its own department, through every
// route that lists or reads accounts and departments.
func TestDepartmentsIsolateManagers(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		d2 := s.department(owner, "Sales")
		d3 := s.department(owner, "Support")
		s.addUser(owner, "mia", d2, "manager")
		inside := s.addUser(owner, "anna", d2, "user")
		outside := s.addUser(owner, "bert", d3, "user")
		mia := s.login("mia", "mia-password", "192.0.2.160")

		names := map[string]bool{}
		for _, u := range mia.do("GET", "/api/users", nil).want(t, 200, "list").items() {
			names[u.(map[string]any)["username"].(string)] = true
		}
		if len(names) != 2 || !names["mia"] || !names["anna"] {
			t.Errorf("the manager lists %v", names)
		}
		if a := mia.do("GET", "/api/users?department_id="+d3, nil); len(a.items()) != 0 {
			t.Errorf("filtering by another department: %s", a.raw)
		}
		for _, req := range []struct{ method, path string }{
			{"GET", "/api/users/" + outside},
			{"PATCH", "/api/users/" + outside},
			{"POST", "/api/users/" + outside + "/disable"},
			{"GET", "/api/departments/" + d3},
			{"GET", "/api/departments/" + d3 + "/members"},
			{"PUT", "/api/departments/" + d2 + "/members/" + outside},
		} {
			var body any
			if req.method != "GET" {
				body = map[string]any{"role": "user"}
			}
			if a := mia.do(req.method, req.path, body); a.status != 404 {
				t.Errorf("%s %s outside the department: %d %s", req.method, req.path, a.status, a.raw)
			}
		}
		if a := mia.do("POST", "/api/users", map[string]any{"username": "x1", "password": "long-enough", "department_id": d3}); a.status != 403 {
			t.Errorf("creating in another department: %d", a.status)
		}
		if d := mia.do("GET", "/api/departments", nil).items(); len(d) != 1 || d[0].(map[string]any)["id"] != d2 {
			t.Errorf("departments of the manager: %v", d)
		}
		if a := mia.do("PUT", "/api/departments/"+d2+"/members/"+inside, map[string]any{"role": "manager"}); a.status != 403 {
			t.Errorf("raising a member to the own rank: %d", a.status)
		}
		mia.do("PUT", "/api/departments/"+d2+"/members/"+inside, map[string]any{"role": "receptionist"}).want(t, 200, "receptionist")
		mia.do("PATCH", "/api/users/"+inside, map[string]any{"first_name": "Anna"}).want(t, 200, "edit inside")
		for _, e := range mia.do("GET", "/api/audit-log", nil).want(t, 200, "audit").items() {
			if e.(map[string]any)["department_id"] != d2 {
				t.Errorf("an audit entry outside the department: %v", e)
			}
		}
		if n := len(owner.do("GET", "/api/audit-log?action=account.created", nil).items()); n != 4 {
			t.Errorf("account.created entries for the owner: %d", n)
		}
		if a := mia.do("GET", "/api/search?q=be", nil); len(a.items()) != 0 {
			t.Errorf("search finds an account outside: %s", a.raw)
		}
		if a := owner.do("GET", "/api/search?q=be", nil); len(a.items()) != 1 {
			t.Errorf("search for the owner: %s", a.raw)
		}
	})
}

// keysFollow checks that got has every member want has, at every level,
// so the console finds what it reads. Lists compare their first items.
func keysFollow(t *testing.T, path string, want, got any) {
	t.Helper()
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			t.Errorf("%s: %T, want an object", path, got)
			return
		}
		for k, v := range w {
			gv, ok := g[k]
			if !ok {
				t.Errorf("%s.%s is missing", path, k)
				continue
			}
			if v != nil && gv != nil {
				keysFollow(t, path+"."+k, v, gv)
			}
		}
	case []any:
		g, ok := got.([]any)
		if !ok {
			t.Errorf("%s: %T, want a list", path, got)
			return
		}
		if len(w) > 0 && len(g) > 0 {
			keysFollow(t, path+"[0]", w[0], g[0])
		}
	}
}

func fixture(t *testing.T, name string) any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "web-ui", "tests", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// The shell's answers have every member of the console's fixtures
// (web-ui/API-NEEDS.md).
func TestShellAnswersFollowTheConsolesFixtures(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		s.addUser(owner, "ulf", dept, "user")
		user := s.login("ulf", "ulf-password", "192.0.2.170")
		for _, c := range []struct {
			fixture, path string
			who           *client
		}{
			{"bootstrap.json", "/api/console/bootstrap", owner},
			{"bootstrap.json", "/api/console/bootstrap", user},
			{"verify.json", "/api/auth/verify", owner},
			{"notifications.json", "/api/notifications?limit=10&offset=0", owner},
			{"search.json", "/api/search?q=ol", owner},
			{"avatars.json", "/api/users/avatars", owner},
		} {
			var got any
			a := c.who.do("GET", c.path, nil).want(t, 200, c.path)
			_ = json.Unmarshal(a.raw, &got)
			keysFollow(t, c.fixture, fixture(t, c.fixture), got)
		}
		b := user.do("GET", "/api/console/bootstrap", nil).data()
		if b["is_owner"] != false || b["access"] == nil || b["user"].(map[string]any)["role"] != "user" {
			t.Errorf("a user's bootstrap: owner %v, access %v, role %v", b["is_owner"], b["access"] != nil, b["user"])
		}
		for _, area := range b["nav"].([]any) {
			am := area.(map[string]any)
			if am["id"] != "phone" {
				t.Errorf("a plain user's navigation shows area %v", am["id"])
			}
			if text := am["text"].(string); strings.HasPrefix(text, "server.") {
				t.Errorf("an untranslated area: %s", text)
			}
			for _, e := range am["entries"].([]any) {
				em := e.(map[string]any)
				if em["id"] == "people" {
					t.Error("a user's navigation shows people")
				}
				if text := em["text"].(string); strings.HasPrefix(text, "server.") {
					t.Errorf("an untranslated entry: %s", text)
				}
			}
		}
		if b := owner.do("GET", "/api/console/bootstrap", nil).data(); b["is_owner"] != true || b["access"] != nil || b["csrf_token"] == "" {
			t.Errorf("the owner's bootstrap: %v %v", b["is_owner"], b["access"])
		}
	})
}

func TestTheBootScript(t *testing.T) {
	head, err := os.ReadFile(filepath.Join("..", "..", "web-ui", "boot", "console-boot.js"))
	if err != nil {
		t.Fatal(err)
	}
	copied, err := os.ReadFile(filepath.Join("routes", "shell", "console-boot.js"))
	if err != nil {
		t.Fatal(err)
	}
	if string(head) != string(copied) {
		t.Fatal("routes/shell/console-boot.js differs from web-ui/boot/console-boot.js: copy it again")
	}
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		c := s.client("192.0.2.180")
		a := c.do("GET", "/console-boot.js", nil).want(t, 200, "boot")
		text := string(a.raw)
		if a.header.Get("Cache-Control") != "no-store" || !strings.HasPrefix(a.header.Get("Content-Type"), "application/javascript") {
			t.Errorf("headers %v", a.header)
		}
		head := strings.TrimRight(string(head), "\n\t ")
		if !strings.HasPrefix(text, head+"(") || !strings.HasSuffix(text, ");\n") {
			t.Fatalf("script %q", text[max(0, len(text)-200):])
		}
		obj := strings.TrimSuffix(strings.TrimPrefix(text, head+"("), ");\n")
		if strings.Contains(obj, "<") {
			t.Error("the boot object holds a <")
		}
		var boot map[string]any
		if err := json.Unmarshal([]byte(obj), &boot); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"lang", "dir", "theme_mode", "palettes", "branding_revision", "app_name", "signed_in", "strings_url", "public_paths"} {
			if _, ok := boot[k]; !ok {
				t.Errorf("the boot object lacks %s", k)
			}
		}
		if boot["signed_in"] != false {
			t.Error("signed in without a session")
		}
		paths := boot["public_paths"].([]any)
		if len(paths) < 2 || paths[0] != "/login" || paths[1] != "/setup" {
			t.Errorf("public paths %v", paths)
		}
		s.setup()
		if a := s.login("olivia", ownerPassword, "192.0.2.181").do("GET", "/console-boot.js", nil); !strings.Contains(string(a.raw), `"signed_in":true`) {
			t.Error("signed_in with a session")
		}
	})
}
