package console

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// A scoped API token acts on its account's own extension only through the
// permissions it carries: it does not place, see or end the account's
// calls, read or set its phone's keys, or read or set its status (#354).
// The routes of one's own extension refuse it with token_not_for_self,
// not as if the account had no extension (#1051). A full
// token follows the person, and a scoped token that carries call.control
// reaches the extension through its department, never another
// department's or company's.
func TestAScopedTokenDoesNotActForItsOwnExtension(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		dir := t.TempDir()
		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: src, Control: &pbxControl{}, Link: controlLink{ast}})
		if err != nil {
			t.Fatal(err)
		}
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		s := newServerWith(t, db, nil, func(o *Options) { o.PBX = svc })
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		mia := s.addUser(owner, "mia", sales, "manager")
		uma := s.addUser(owner, "uma", main, "manager")
		ext := func(number, name, account, dept string) string {
			return owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": name, "account_id": account, "department_id": dept}).
				want(t, 201, "extension "+number).data()["id"].(string)
		}
		x301, x201 := ext("301", "Mia Example", mia, sales), ext("201", "Uma Example", uma, main)
		x302 := owner.do("POST", "/api/extensions", map[string]any{"number": "302", "name": "Sales desk", "department_id": sales}).
			want(t, 201, "302").data()["id"].(string)
		owner.stepUp(ownerPassword) // adding a device hands out a SIP login (#372)
		miaDev := owner.do("POST", "/api/devices", map[string]any{"extension_id": x301, "name": "Desk", "kind": "desk_phone"}).
			want(t, 201, "mia's phone").data()["id"].(string)
		src.mu.Lock()
		src.users = []engine.Extension{{ID: x301, Number: "301", Name: "Mia Example", DepartmentID: sales},
			{ID: x302, Number: "302", Name: "Sales desk", DepartmentID: sales}, {ID: x201, Number: "201", Name: "Uma Example", DepartmentID: main}}
		src.devices = []engine.Device{{ID: "m1", ExtensionID: x301}, {ID: "s1", ExtensionID: x302}, {ID: "u1", ExtensionID: x201}}
		src.mu.Unlock()
		if _, err := svc.Apply(context.Background()); err != nil {
			t.Fatal(err)
		}
		m1 := ast.AddPhone("dev-m1", asterisk.Party{Name: "Mia Example", Number: "301"}, fake.Behaviour{})
		ast.AddPhone("dev-s1", asterisk.Party{Name: "Sales desk", Number: "302"}, fake.Behaviour{AnswerAfter: time.Millisecond})
		ast.AddPhone("dev-u1", asterisk.Party{Name: "Uma Example", Number: "201"}, fake.Behaviour{})

		miaC := s.login("mia", "mia-password", "192.0.2.181")
		token := func(body map[string]any) *client {
			c := s.client("192.0.2.182")
			c.bearer = miaC.do("POST", "/api/tokens", body).want(t, 201, "token").data()["token"].(string)
			return c
		}
		phonebook := token(map[string]any{"name": "phonebook", "permissions": []string{"phonebook.view"}})
		calls := token(map[string]any{"name": "calls", "permissions": []string{"call.view", "call.control"}})
		full := token(map[string]any{"name": "full", "full": true})

		m1.Dial("302")
		call := waitLive(t, miaC, func(m map[string]any) bool { return m["state"] == "talking" })
		callPath := "/api/calls/" + call["id"].(string)
		liveIDs := func(c *client) []string {
			var out []string
			for _, it := range c.do("GET", "/api/calls/live", nil).want(t, 200, "live").items() {
				out = append(out, it.(map[string]any)["id"].(string))
			}
			return out
		}

		refused := func(stage string) {
			t.Helper()
			// The scoped token without a call or device permission: Mia's
			// extension is not its business.
			if got := liveIDs(phonebook); len(got) != 0 {
				t.Errorf("%s: the phonebook token sees Mia's live call: %v", stage, got)
			}
			if a := phonebook.do("POST", "/api/calls", map[string]any{"number": "302"}); a.status != 403 || a.code() != "token_not_for_self" {
				t.Errorf("%s: the phonebook token places a call from Mia's extension: %d %s", stage, a.status, a.raw)
			}
			if a := phonebook.do("POST", "/api/calls", map[string]any{"extension_id": x301, "number": "302"}); a.status != 404 {
				t.Errorf("%s: the phonebook token places a call for extension 301: %d %s", stage, a.status, a.raw)
			}
			if a := phonebook.do("POST", callPath+"/hangup", nil); a.status != 404 {
				t.Errorf("%s: the phonebook token ends Mia's call: %d %s", stage, a.status, a.raw)
			}
			if a := phonebook.do("GET", "/api/devices/"+miaDev+"/keys", nil); a.status != 404 {
				t.Errorf("%s: the phonebook token reads Mia's keys: %d %s", stage, a.status, a.raw)
			}
			if a := phonebook.do("PUT", "/api/devices/"+miaDev+"/keys", map[string]any{"keys": []any{map[string]any{"kind": "line"}}}); a.status != 404 {
				t.Errorf("%s: the phonebook token sets Mia's keys: %d %s", stage, a.status, a.raw)
			}
			// Nor through the paired browser's routes or the own devices
			// and calls (Your devices)
			if a := phonebook.do("POST", "/api/clicktocall/call", map[string]any{"number": "302"}); a.status != 403 || a.code() != "token_not_for_self" {
				t.Errorf("%s: the phonebook token places a call from Mia's extension through click to call: %d %s", stage, a.status, a.raw)
			}
			if a := phonebook.do("GET", "/api/clicktocall/me", nil); a.status != 403 || a.code() != "token_not_for_self" {
				t.Errorf("%s: the phonebook token reads Mia's extension and phones: %s", stage, a.raw)
			}
			for _, path := range []string{"/api/me/calls", "/api/me/devices"} {
				if a := phonebook.do("GET", path, nil); a.status != 403 || a.code() != "token_not_for_self" {
					t.Errorf("%s: the phonebook token reads %s: %d %s", stage, path, a.status, a.raw)
				}
			}
			if a := phonebook.do("PUT", "/api/me/favourites", map[string]any{"items": []any{}}); a.status != 403 {
				t.Errorf("%s: the phonebook token sets Mia's favourites, the keys of her web caller: %d %s", stage, a.status, a.raw)
			}
			if a := phonebook.do("GET", "/api/me/status", nil); a.status != 403 || a.code() != "token_not_for_self" {
				t.Errorf("%s: the phonebook token reads Mia's status: %d %s", stage, a.status, a.raw)
			}
			if a := phonebook.do("PUT", "/api/extensions/"+x301+"/status", map[string]any{"status": "away"}); a.status != 404 || a.code() != "extension_not_found" {
				t.Errorf("%s: the phonebook token sets Mia's status: %d %s", stage, a.status, a.raw)
			}
			// Without presence.view it sees nobody's status (#297)
			if a := phonebook.do("GET", "/api/extensions/"+x301+"/status", nil); a.status != 404 {
				t.Errorf("%s: the phonebook token reads the status of an extension: %d %s", stage, a.status, a.raw)
			}
			if a := phonebook.do("GET", "/api/statuses", nil).want(t, 200, "statuses"); len(a.items()) != 0 {
				t.Errorf("%s: the phonebook token lists statuses: %s", stage, a.raw)
			}
			// The lookup of a caller of Mia's extension (#2558)
			if a := phonebook.do("GET", "/api/phonebook/lookup?number=302", nil); a.status != 403 || a.code() != "token_not_for_self" {
				t.Errorf("%s: the phonebook token looks up a caller of Mia's extension: %d %s", stage, a.status, a.raw)
			}
			// The call token reaches Mia's extension through call.control in
			// Sales, and Uma's extension in another department or company
			// not at all.
			if got := liveIDs(calls); len(got) != 1 {
				t.Errorf("%s: the call token sees %v, want Mia's call", stage, got)
			}
			if a := calls.do("POST", "/api/calls", map[string]any{"extension_id": x201, "number": "302"}); a.status != 404 {
				t.Errorf("%s: the call token places a call for Uma's extension: %d %s", stage, a.status, a.raw)
			}
			if a := calls.do("POST", "/api/calls", map[string]any{"number": "302"}); a.status != 403 || a.code() != "token_not_for_self" {
				t.Errorf("%s: a scoped token used the own extension without naming it: %d %s", stage, a.status, a.raw)
			}
		}
		refused("one company")

		// The full token follows Mia: her keys and status.
		full.do("GET", "/api/devices/"+miaDev+"/keys", nil).want(t, 200, "full token reads the own keys")
		full.do("PUT", "/api/devices/"+miaDev+"/keys", map[string]any{"keys": []any{map[string]any{"kind": "line"}}}).want(t, 200, "full token sets the own keys")
		full.do("GET", "/api/me/status", nil).want(t, 200, "full token reads the own status")
		full.do("PUT", "/api/me/favourites", map[string]any{"items": []any{}}).want(t, 200, "full token sets the favourites")
		full.do("PUT", "/api/extensions/"+x301+"/status", map[string]any{"status": "away"}).want(t, 200, "full token sets the own status")
		if got := full.do("GET", "/api/me/calls", nil).want(t, 200, "full token lists the own calls").items(); len(got) != 1 {
			t.Errorf("the full token's own calls: %v, want Mia's call", got)
		}
		if x, _ := full.do("GET", "/api/clicktocall/me", nil).want(t, 200, "full token click to call me").data()["extension"].(map[string]any); x == nil || x["number"] != "301" {
			t.Errorf("the full token's click to call extension: %v, want 301", x)
		}
		if got := liveIDs(full); len(got) != 1 {
			t.Errorf("the full token sees %v, want Mia's call", got)
		}
		if a := full.do("GET", "/api/phonebook/lookup?number=302", nil).want(t, 200, "full token looks up the own caller"); a.data()["name"] != "Sales desk" {
			t.Errorf("the full token's lookup of 302: %s", a.raw)
		}

		// Departments become companies: nothing more opens.
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		refused("two companies")

		calls.do("POST", callPath+"/hangup", nil).want(t, 200, "the call token ends a call in Sales")
	})
}

// Test a flow by calling me, the Discord channels one may dial and the
// favourites follow one's own extension: a scoped token, which has none,
// gets 403 token_not_for_self there, as on the other routes of one's own
// extension (#1051, #2539). A browser session and a full token reach
// them; another department's flow stays out of reach, in one company and
// in two.
func TestAScopedTokenHasNoOwnExtensionForFlowTrialsDiscordOrFavourites(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		mia := s.addUser(owner, "mia", sales, "manager")
		uma := s.addUser(owner, "uma", main, "manager")
		for _, x := range [][3]string{{"301", mia, sales}, {"201", uma, main}} {
			owner.do("POST", "/api/extensions", map[string]any{"number": x[0], "name": "Person " + x[0], "account_id": x[1], "department_id": x[2]}).
				want(t, 201, "extension "+x[0])
		}
		flow := owner.do("POST", "/api/call-flows", map[string]any{"number": "700", "name": "Sales line", "department_id": sales}).
			want(t, 201, "flow").data()["id"].(string)
		miaC, umaC := s.login("mia", "mia-password", "192.0.2.191"), s.login("uma", "uma-password", "192.0.2.192")
		token := func(of *client, body map[string]any) *client {
			c := s.client("192.0.2.193")
			c.bearer = of.do("POST", "/api/tokens", body).want(t, 201, "token").data()["token"].(string)
			return c
		}
		scoped := token(miaC, map[string]any{"name": "flows", "permissions": []string{"callflow.edit"}})
		full := token(miaC, map[string]any{"name": "full", "full": true})
		other := token(umaC, map[string]any{"name": "flows", "permissions": []string{"callflow.edit"}})
		check := func(stage string) {
			t.Helper()
			for _, req := range []struct {
				method, path string
				body         any
			}{{"POST", "/api/call-flows/" + flow + "/call-me", nil}, {"GET", "/api/me/discord-channels", nil},
				{"GET", "/api/me/favourites", nil}, {"PUT", "/api/me/favourites", map[string]any{"items": []any{}}}} {
				if a := scoped.do(req.method, req.path, req.body); a.status != 403 || a.code() != "token_not_for_self" {
					t.Errorf("%s: a scoped token on %s %s: %d %s", stage, req.method, req.path, a.status, a.raw)
				}
				for name, c := range map[string]*client{"mia's session": miaC, "mia's full token": full} {
					if a := c.do(req.method, req.path, req.body); a.status == 403 || a.code() == "no_extension" {
						t.Errorf("%s: %s on %s %s: %d %s", stage, name, req.method, req.path, a.status, a.raw)
					}
				}
			}
			if a := other.do("POST", "/api/call-flows/"+flow+"/call-me", nil); a.status != 404 {
				t.Errorf("%s: uma's token tries Sales's flow: %d %s", stage, a.status, a.raw)
			}
		}
		check("one company")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company mode on")
		check("two companies")
	})
}

// A chat that waits for a person's extension reaches their browser
// session and full token, not a token scoped to chat.view: that reads the
// chats its permissions reach in their departments, not those of the
// account's own extension (#2558). Another department's person does not
// get it either, in one company and in two.
func TestAScopedTokenReadsNoChatOfTheOwnExtension(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		// An agent: chat.view without chat.edit, and tokens of their own
		owner.do("POST", "/api/roles", map[string]any{"key": "chat_agent", "name": "Chat agent", "base_role": "group_admin",
			"permissions": []string{"presence.view", "chat.view", "token.create"}}).want(t, 201, "chat agent role")
		ana := s.addUser(owner, "ana", sales, "chat_agent")
		uma := s.addUser(owner, "uma", main, "chat_agent")
		x301 := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Ana", "account_id": ana, "department_id": sales}).
			want(t, 201, "301").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Uma", "account_id": uma, "department_id": main}).
			want(t, 201, "201")
		now := store.TimeValue(time.Now())
		conv, err := db.Insert(context.Background(), `INSERT INTO chat_conversations (kind, department_id, channel, channel_address, state,
			destination_kind, destination_id, created_at, updated_at) VALUES ('external', ?, 'sms', '+493023125100', 'waiting', 'extension', ?, ?, ?)`,
			sales, x301, now, now)
		if err != nil {
			t.Fatal(err)
		}
		path := "/api/chat/conversations/" + strconv.FormatInt(conv, 10)
		anaC, umaC := s.login("ana", "ana-password", "192.0.2.194"), s.login("uma", "uma-password", "192.0.2.195")
		token := func(of *client, body map[string]any) *client {
			c := s.client("192.0.2.196")
			c.bearer = of.do("POST", "/api/tokens", body).want(t, 201, "token").data()["token"].(string)
			return c
		}
		scoped := token(anaC, map[string]any{"name": "chats", "permissions": []string{"chat.view"}})
		full := token(anaC, map[string]any{"name": "full", "full": true})
		umaScoped := token(umaC, map[string]any{"name": "chats", "permissions": []string{"chat.view"}})
		listed := func(c *client) bool {
			for _, it := range c.do("GET", "/api/chat/conversations?kind=external", nil).want(t, 200, "list").items() {
				if it.(map[string]any)["id"] == strconv.FormatInt(conv, 10) {
					return true
				}
			}
			return false
		}
		check := func(stage string) {
			t.Helper()
			for name, c := range map[string]*client{"ana's session": anaC, "ana's full token": full} {
				c.do("GET", path, nil).want(t, 200, stage+": "+name+" reads the chat of her extension")
				if !listed(c) {
					t.Errorf("%s: %s does not list the chat of her extension", stage, name)
				}
			}
			for name, c := range map[string]*client{"ana's scoped token": scoped, "uma's session": umaC, "uma's scoped token": umaScoped} {
				if a := c.do("GET", path, nil); a.status != 404 {
					t.Errorf("%s: %s reads the chat of Ana's extension: %d %s", stage, name, a.status, a.raw)
				}
				if listed(c) {
					t.Errorf("%s: %s lists the chat of Ana's extension", stage, name)
				}
			}
		}
		check("one company")
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company mode on")
		check("two companies")
	})
}

// A person's chats reach their browser session, their full token and a
// token whose permissions name one of the chat; a token made for something
// else neither reads them nor writes in the person's name.
func TestAScopedTokenReachesTheChatsOnlyWithAChatPermission(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		mia := s.addUser(owner, "mia", main, "manager")
		ben := s.addUser(owner, "ben", main, "user")
		miaC := s.login("mia", "mia-password", "192.0.2.197")
		start := func(body map[string]any) string {
			t.Helper()
			return miaC.do("POST", "/api/chat/conversations", body).want(t, 201, "start").data()["id"].(string)
		}
		direct := start(map[string]any{"kind": "direct", "account_id": ben})
		group := start(map[string]any{"kind": "group", "title": "Moving day", "account_ids": []string{ben}})
		now := store.TimeValue(time.Now())
		sms, err := db.Insert(t.Context(), `INSERT INTO chat_conversations (kind, department_id, channel, channel_address, state, assignee_id,
			created_at, updated_at) VALUES ('external', ?, 'sms', '+493023125100', 'active', ?, ?, ?)`, main, mia, now, now)
		if err != nil {
			t.Fatal(err)
		}
		team := ""
		for _, it := range miaC.do("GET", "/api/chat/conversations?show=team", nil).want(t, 200, "team chats").items() {
			if c := it.(map[string]any); c["kind"] == "department" {
				team = c["id"].(string)
			}
		}
		upload, err := db.Insert(t.Context(), `INSERT INTO chat_files (token, uploader_id, name, media_type, size_bytes, scan, created_at)
			VALUES ('0123456789abcdef', ?, 'plan.pdf', 'application/pdf', 5, 'skipped', ?)`, mia, now)
		if err != nil {
			t.Fatal(err)
		}
		file := "/api/chat/files/" + strconv.FormatInt(upload, 10)
		path := filepath.Join(s.srv.deps.Config.MediaDir, chat.FilesFolder, "01", "0123456789abcdef")
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("%PDF-"), 0o640); err != nil {
			t.Fatal(err)
		}
		all := []string{direct, group, team, strconv.FormatInt(sms, 10)}
		for _, id := range all[:3] {
			miaC.do("POST", "/api/chat/conversations/"+id+"/messages", map[string]any{"body": "The keys are at the desk"}).want(t, 201, "write")
		}
		token := func(body map[string]any) *client {
			c := s.client("192.0.2.198")
			c.bearer = miaC.do("POST", "/api/tokens", body).want(t, 201, "token").data()["token"].(string)
			return c
		}

		other := token(map[string]any{"name": "phonebook", "permissions": []string{"phonebook.view"}})
		if a := other.do("GET", "/api/chat/conversations", nil).want(t, 200, "list"); len(a.items()) != 0 || a.data()["total"] != 0.0 {
			t.Errorf("the list for the phonebook's token: %s", a.raw)
		}
		if a := other.do("GET", "/api/chat/search?q=keys", nil).want(t, 200, "search"); len(a.items()) != 0 {
			t.Errorf("the search for the phonebook's token: %s", a.raw)
		}
		if a := other.do("GET", "/api/chat/unread", nil).want(t, 200, "unread"); a.data()["conversations"] != 0.0 {
			t.Errorf("the unread numbers for the phonebook's token: %s", a.raw)
		}
		for _, id := range all {
			for method, path := range map[string]string{"GET": "/messages", "POST": "/messages", "PATCH": "", "DELETE": ""} {
				body := map[string]any{"POST": map[string]any{"body": "Hello"}, "PATCH": map[string]any{"muted": true}}[method]
				if a := other.do(method, "/api/chat/conversations/"+id+path, body); a.status != 404 {
					t.Errorf("the phonebook's token on %s %s%s: %d %s", method, id, path, a.status, a.raw)
				}
			}
		}
		if a := other.do("GET", file, nil); a.status != 404 {
			t.Errorf("an upload not sent yet for the phonebook's token: %d %s", a.status, a.raw)
		}
		for _, r := range []struct {
			method, path string
			body         any
		}{
			{"POST", "/api/chat/conversations", map[string]any{"kind": "group", "title": "News", "account_ids": []string{ben}}},
			{"POST", "/api/chat/conversations", map[string]any{"kind": "direct", "account_id": ben}},
			{"POST", "/api/chat/files", map[string]any{}},
			{"GET", "/api/chat/people", nil},
			{"GET", "/api/chat/preferences", nil},
			{"PATCH", "/api/chat/preferences", map[string]any{"digest_mail": false}},
		} {
			if a := other.do(r.method, r.path, r.body); a.status != 403 || a.code() != "permission_denied" {
				t.Errorf("the phonebook's token on %s %s: %d %s", r.method, r.path, a.status, a.raw)
			}
		}

		for name, c := range map[string]*client{
			"session":   miaC,
			"full":      token(map[string]any{"name": "full", "full": true}),
			"chat.view": token(map[string]any{"name": "chats", "permissions": []string{"chat.view"}}),
			"chat.edit": token(map[string]any{"name": "supervisor", "permissions": []string{"chat.edit"}}),
		} {
			if n := len(c.do("GET", "/api/chat/conversations", nil).want(t, 200, name+" lists").items()); n != len(all) {
				t.Errorf("%s lists %d chats, want %d", name, n, len(all))
			}
			for _, id := range all {
				c.do("GET", "/api/chat/conversations/"+id+"/messages", nil).want(t, 200, name+" reads")
			}
			c.do("POST", "/api/chat/conversations/"+direct+"/messages", map[string]any{"body": "Hello from " + name}).want(t, 201, name+" writes")
			c.do("GET", "/api/chat/people", nil).want(t, 200, name+" finds people")
			c.do("GET", file, nil).want(t, 200, name+" opens an upload not sent yet")
		}
	})
}
