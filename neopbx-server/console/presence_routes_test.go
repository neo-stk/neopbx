package console

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The routes of BLF and presence, through the whole pipeline.

func numbersOf(items []any, key string) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.(map[string]any)[key].(string))
	}
	return out
}

func TestDeviceKeysBelongToTheirPersonAndShowOnlyWhatTheyMaySee(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		ben := s.addUser(owner, "ben", main, "user")
		benExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension").data()["id"].(string)
		owner.stepUp(ownerPassword) // adding a device hands out a SIP login (#372)
		benDev := owner.do("POST", "/api/devices", map[string]any{"extension_id": benExt, "name": "Desk", "kind": "desk_phone"}).want(t, 201, "ben's phone").data()["id"].(string)
		colleague := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Ada"}).want(t, 201, "202").data()["id"].(string)
		otherDev := owner.do("POST", "/api/devices", map[string]any{"extension_id": colleague, "name": "Desk", "kind": "desk_phone"}).want(t, 201, "ada's phone").data()["id"].(string)
		salesExt := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Sales desk", "department_id": sales}).want(t, 201, "301").data()["id"].(string)
		b := s.login("ben", "ben-password", "192.0.2.171")

		// Ben has no device permission, and still reads and sets his own
		// phone's keys.
		if got := b.do("GET", "/api/devices/"+benDev+"/keys", nil).want(t, 200, "own keys").data(); got["device_id"] != benDev || len(got["keys"].([]any)) != 0 {
			t.Fatalf("own keys %v", got)
		}
		set := b.do("PUT", "/api/devices/"+benDev+"/keys", map[string]any{"keys": []any{
			map[string]any{"kind": "line"},
			map[string]any{"kind": "blf", "extension_id": colleague, "label": "Ada"},
			map[string]any{"kind": "speed_dial", "value": "+493023125000", "label": "Main number"},
		}}).want(t, 200, "set own keys").data()["keys"].([]any)
		if k := set[1].(map[string]any); k["position"] != float64(2) || k["number"] != "202" || k["extension_id"] != colleague {
			t.Errorf("the BLF key reads back as %v", k)
		}
		// Sales is not published: its extension is not a target.
		a := b.do("PUT", "/api/devices/"+benDev+"/keys", map[string]any{"keys": []any{map[string]any{"kind": "blf", "extension_id": salesExt}}})
		if a.status != 400 || a.code() != "key_target_hidden" {
			t.Errorf("a BLF key on a hidden extension: %d %s", a.status, a.raw)
		}
		if got := numbersOf(b.do("GET", "/api/devices/"+benDev+"/keys/targets", nil).want(t, 200, "targets").items(), "number"); strings.Join(got, ",") != "201,202" {
			t.Errorf("ben's phone may show %v", got)
		}
		// Another person's phone is not Ben's business.
		for _, req := range []struct{ method, path string }{{"GET", "/api/devices/" + otherDev + "/keys"}, {"PUT", "/api/devices/" + otherDev + "/keys"}, {"GET", "/api/devices/" + otherDev + "/keys/targets"}} {
			var body any
			if req.method == "PUT" {
				body = map[string]any{"keys": []any{}}
			}
			if a := b.do(req.method, req.path, body); a.status != 404 {
				t.Errorf("%s %s: %d %s", req.method, req.path, a.status, a.raw)
			}
		}
		// The presence list follows the same visibility.
		if got := numbersOf(b.do("GET", "/api/presence", nil).want(t, 200, "presence").items(), "number"); strings.Join(got, ",") != "201,202" {
			t.Errorf("ben sees the presence of %v", got)
		}
		if a := b.do("GET", "/api/presence/"+salesExt, nil); a.status != 404 {
			t.Errorf("presence of a hidden extension: %d", a.status)
		}
		entry := b.do("GET", "/api/presence/"+colleague, nil).want(t, 200, "one entry").data()
		if entry["line"] != "offline" || entry["status"] != "available" || entry["number"] != "202" {
			t.Errorf("entry %v", entry)
		}

		// Sales shares its presence with the head office: now Ben sees 301.
		rules := owner.do("GET", "/api/departments/"+sales+"/presence", nil).want(t, 200, "rules").data()
		if rules["pickup"] != "department" || len(rules["shared_with"].([]any)) != 0 {
			t.Fatalf("default rules %v", rules)
		}
		if a := b.do("PATCH", "/api/departments/"+sales+"/presence", map[string]any{"shared_with": []string{main}}); a.status != 403 && a.status != 404 {
			t.Errorf("a user changed presence rules: %d", a.status)
		}
		got := owner.do("PATCH", "/api/departments/"+sales+"/presence", map[string]any{"shared_with": []string{main}, "pickup": "permission"}).want(t, 200, "share").data()
		if got["pickup"] != "permission" || got["shared_with"].([]any)[0] != main {
			t.Errorf("saved rules %v", got)
		}
		if a := owner.do("PATCH", "/api/departments/"+sales+"/presence", map[string]any{"pickup": "anyone"}); a.status != 400 || a.code() != "pickup_rule_invalid" {
			t.Errorf("an unknown pickup rule: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/departments/"+sales+"/presence", map[string]any{"shared_with": []string{sales}}); a.status != 400 || a.code() != "presence_share_invalid" {
			t.Errorf("a department shared with itself: %d %s", a.status, a.raw)
		}
		b.do("PUT", "/api/devices/"+benDev+"/keys", map[string]any{"keys": []any{map[string]any{"kind": "blf", "extension_id": salesExt}}}).want(t, 200, "now visible")
		if got := numbersOf(b.do("GET", "/api/devices/"+benDev+"/keys/targets", nil).want(t, 200, "targets").items(), "number"); strings.Join(got, ",") != "201,202,301" {
			t.Errorf("after the share ben's phone may show %v", got)
		}

		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"device.keys_updated", "department.presence_updated"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
	})
}

// An admin who edits another person's phone sees and sets only the
// targets both of them may see, and keeps what the person set.
func TestAnAdminSeesNoMoreThroughAnotherPersonsPhone(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		me := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()
		ownExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Olivia", "account_id": me["id"]}).want(t, 201, "olivia's extension").data()["id"].(string)
		owner.stepUp(ownerPassword) // adding a device hands out a SIP login (#372)
		ownDev := owner.do("POST", "/api/devices", map[string]any{"extension_id": ownExt, "name": "Desk", "kind": "desk_phone"}).want(t, 201, "olivia's phone").data()["id"].(string)
		salesExt := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Sales desk", "department_id": sales}).want(t, 201, "301").data()["id"].(string)
		s.addUser(owner, "gina", main, "group_admin")
		g := s.login("gina", "gina-password", "192.0.2.172")

		// The owner's phone may show Sales; Gina may not see Sales.
		if got := numbersOf(owner.do("GET", "/api/devices/"+ownDev+"/keys/targets", nil).want(t, 200, "owner's targets").items(), "number"); strings.Join(got, ",") != "201,301" {
			t.Errorf("the owner's phone may show %v", got)
		}
		if got := numbersOf(g.do("GET", "/api/devices/"+ownDev+"/keys/targets", nil).want(t, 200, "gina's targets").items(), "number"); strings.Join(got, ",") != "201" {
			t.Errorf("gina lists %v through the owner's phone", got)
		}
		if a := g.do("PUT", "/api/devices/"+ownDev+"/keys", map[string]any{"keys": []any{map[string]any{"kind": "blf", "extension_id": salesExt}}}); a.status != 400 || a.code() != "key_target_hidden" {
			t.Errorf("gina put a key on a hidden extension: %d %s", a.status, a.raw)
		}
		// A key the owner set stays when Gina saves the list again, and so
		// does its label, which Gina never reads (#1052).
		owner.do("PUT", "/api/devices/"+ownDev+"/keys", map[string]any{"keys": []any{map[string]any{"kind": "blf", "extension_id": salesExt,
			"label": "Sales desk"}}}).want(t, 200, "owner's key")
		// She sends the revision of the list as she read it, without the label
		revision := g.do("GET", "/api/devices/"+ownDev+"/keys", nil).want(t, 200, "gina reads the keys").data()["revision"].(string)
		g.headers = map[string]string{"If-Match": `"` + revision + `"`}
		g.do("PUT", "/api/devices/"+ownDev+"/keys", map[string]any{"keys": []any{
			map[string]any{"kind": "line"}, map[string]any{"kind": "blf", "extension_id": salesExt, "label": ""},
		}}).want(t, 200, "gina keeps the owner's key")
		// Somebody renames that key while her save is on its way
		revision = g.do("GET", "/api/devices/"+ownDev+"/keys", nil).want(t, 200, "gina reads the keys again").data()["revision"].(string)
		g.headers = map[string]string{"If-Match": `"` + revision + `"`}
		var late answer
		if err := storetest.Behind(t, db, func(tx *store.Tx) error {
			_, err := tx.Exec(context.Background(), `UPDATE device_keys SET label = 'Sales floor' WHERE label = 'Sales desk'`)
			return err
		}, func(*store.Tx) error { return nil }, func() {
			late = g.do("PUT", "/api/devices/"+ownDev+"/keys", map[string]any{"keys": []any{
				map[string]any{"kind": "line"}, map[string]any{"kind": "blf", "extension_id": salesExt, "label": ""},
			}})
		}); err != nil {
			t.Fatal(err)
		}
		if k := owner.do("GET", "/api/devices/"+ownDev+"/keys", nil).want(t, 200, "the keys after both").data()["keys"].([]any)[1].(map[string]any); k["label"] != "Sales floor" {
			t.Errorf("Gina's save (%d) brought the label %q back", late.status, k["label"])
		}
		if _, err := db.Exec(context.Background(), `UPDATE device_keys SET label = 'Sales desk' WHERE label = 'Sales floor'`); err != nil {
			t.Fatal(err)
		}
		g.headers = nil
		// The phone's files hold the key's number and label for the owner
		// only (#1052).
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example/"}).want(t, 200, "settings")
		phone := owner.do("POST", "/api/phones", map[string]any{"mac": "00:15:65:aa:bb:52", "model": "yealink-t54w", "device_id": ownDev}).
			want(t, 201, "olivia's phone").data()["id"].(string)
		number := regexp.MustCompile(`[^0-9]301[^0-9]`)
		preview := func(stage string, c *client, want bool) {
			t.Helper()
			raw := string(c.do("GET", "/api/phones/"+phone+"/config", nil).want(t, 200, stage).raw)
			if got := number.MatchString(raw); got != want {
				t.Errorf("%s: the preview names 301: %v, want %v", stage, got, want)
			}
			if got := strings.Contains(raw, "Sales desk"); got != want {
				t.Errorf("%s: the preview shows the key's label: %v, want %v", stage, got, want)
			}
		}
		preview("owner's preview, one company", owner, true)
		preview("gina's preview, one company", g, false)
		// The phone's own keys follow the same rule, in its answer, its
		// list and the answer to a save (#2544)
		owner.do("PATCH", "/api/phones/"+phone, map[string]any{"keys": []any{map[string]any{"index": 1, "kind": "blf", "value": "301",
			"label": "Sales desk"}}}).want(t, 200, "the phone's own key")
		phoneKey := func(stage string, c *client, want bool) {
			t.Helper()
			for _, v := range []map[string]any{c.do("GET", "/api/phones/"+phone, nil).want(t, 200, stage).data(),
				c.do("GET", "/api/phones", nil).want(t, 200, stage).items()[0].(map[string]any)} {
				k := v["keys"].([]any)[0].(map[string]any)
				if k["kind"] != "blf" || (k["value"] == "" && k["label"] == "") != want || (k["value"] == "301") == want {
					t.Errorf("%s: the phone's Sales key reads %v", stage, k)
				}
			}
		}
		phoneKey("gina, one company", g, true)
		phoneKey("owner, one company", owner, false)
		g.stepUp("gina-password")
		read := g.do("GET", "/api/phones/"+phone, nil).want(t, 200, "gina reads the phone").data()["keys"]
		saved := g.do("PATCH", "/api/phones/"+phone, map[string]any{"keys": read}).want(t, 200, "gina saves the phone's keys").data()
		if k := saved["keys"].([]any)[0].(map[string]any); k["value"] != "" {
			t.Errorf("the answer to Gina's save of the phone names %v", k)
		}
		phoneKey("owner after gina saved the phone", owner, false)

		// Reading the keys shows Gina neither the number nor the name of
		// the Sales extension, in one company and in two (#351); the
		// owner still sees them, and the key keeps its target.
		hidden := func(stage string, c *client, want bool) {
			t.Helper()
			keys := c.do("GET", "/api/devices/"+ownDev+"/keys", nil).want(t, 200, stage).data()["keys"].([]any)
			k := keys[1].(map[string]any)
			if k["extension_id"] != salesExt {
				t.Errorf("%s: the key lost its target: %v", stage, k)
			}
			if got := k["number"] == "" && k["name"] == "" && k["label"] == ""; got != want {
				t.Errorf("%s: the Sales key reads %v", stage, k)
			}
		}
		hidden("gina, one company", g, true)
		hidden("owner, one company", owner, false)
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		hidden("gina, two companies", g, true)
		phoneKey("gina, two companies", g, true)
		// In two companies the phone itself gets no key into Sales
		preview("owner's preview, two companies", owner, false)
		preview("gina's preview, two companies", g, false)
		if got := g.do("PUT", "/api/devices/"+ownDev+"/keys", map[string]any{"keys": []any{
			map[string]any{"kind": "line"}, map[string]any{"kind": "blf", "extension_id": salesExt},
		}}).want(t, 200, "gina saves again in two companies").data()["keys"].([]any)[1].(map[string]any); got["number"] != "" || got["name"] != "" {
			t.Errorf("the answer to Gina's save names the Sales extension: %v", got)
		}
		hidden("owner after gina's saves", owner, false)
	})
}

// Account-level favourites work without a web device, respect department
// visibility, seed a newly created web device, and stay in sync in both
// directions with the web device's BLF keys while keeping non-BLF keys.
func TestMeFavouritesWithoutWebDeviceAndSyncedWithWebKeys(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		support := s.department(owner, "Support")
		sales := s.department(owner, "Sales")

		// Unpublish Sales so a plain Support user cannot see Sales extensions.
		owner.do("PATCH", "/api/departments/"+sales, map[string]any{"published": false}).want(t, 200, "unpublish sales")

		miraID := s.addUser(owner, "mira", support, "user")
		leaID := s.addUser(owner, "lea", support, "user")
		noahID := s.addUser(owner, "noah", sales, "user")

		miraExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Mira", "department_id": support, "account_id": miraID}).want(t, 201, "mira ext").data()["id"].(string)
		leaExt := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Lea", "department_id": support, "account_id": leaID}).want(t, 201, "lea ext").data()["id"].(string)
		noahExt := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Noah", "department_id": sales, "account_id": noahID}).want(t, 201, "noah ext").data()["id"].(string)

		mira := s.login("mira", "mira-password", "192.0.2.51")

		// 1. Mira has no web device yet and starts with empty favourites.
		if prof := mira.do("GET", "/api/webcaller/me", nil).want(t, 200, "profile").data(); prof["web_device_id"] != nil {
			t.Fatalf("expected no web device yet, got %v", prof["web_device_id"])
		}
		if favs := mira.do("GET", "/api/me/favourites", nil).want(t, 200, "initial favs").data(); len(favs["items"].([]any)) != 0 {
			t.Fatalf("expected empty favourites, got %v", favs)
		}

		// 2. Mira cannot favourite Noah in unpublished Sales.
		if a := mira.do("PUT", "/api/me/favourites", map[string]any{
			"items": []any{map[string]any{"extension_id": noahExt, "label": "Noah"}},
		}); a.status != 400 || a.code() != "key_target_hidden" {
			t.Fatalf("favouriting hidden extension: %d %s", a.status, a.raw)
		}

		// 3. Mira saves Lea without a web device.
		saved := mira.do("PUT", "/api/me/favourites", map[string]any{
			"items": []any{map[string]any{"extension_id": leaExt, "label": "Lea"}},
		}).want(t, 200, "save fav").data()
		items := saved["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["extension_id"] != leaExt || items[0].(map[string]any)["number"] != "202" {
			t.Fatalf("unexpected saved favourites: %v", saved)
		}

		// 4. Mira later opens the web caller (IssueWebCredential creates her web device):
		//    the new web device starts with her saved favourite as a BLF key.
		var miraAcctID int64
		_ = json.Unmarshal([]byte(miraID), &miraAcctID)
		cred, err := s.srv.Deps().Calling.IssueWebCredential(context.Background(), miraAcctID, calling.Client{}, 0, nil)
		if err != nil || !cred.Created {
			t.Fatalf("IssueWebCredential: cred=%+v err=%v", cred, err)
		}
		webDevID := cred.DeviceID
		keys := mira.do("GET", "/api/devices/"+webDevID+"/keys", nil).want(t, 200, "web keys").data()["keys"].([]any)
		if len(keys) != 1 || keys[0].(map[string]any)["kind"] != "blf" || keys[0].(map[string]any)["extension_id"] != leaExt {
			t.Fatalf("new web device did not inherit favourites: %v", keys)
		}

		// 5. Web caller updates its keys (adds a speed_dial and swaps BLF to Mira's own ext):
		//    GET /api/me/favourites stays in sync with the BLF keys.
		mira.do("PUT", "/api/devices/"+webDevID+"/keys", map[string]any{
			"keys": []any{
				map[string]any{"kind": "speed_dial", "value": "+493023125000", "label": "Main"},
				map[string]any{"kind": "blf", "extension_id": miraExt, "label": "Me"},
			},
		}).want(t, 200, "web keys update")
		favs := mira.do("GET", "/api/me/favourites", nil).want(t, 200, "synced favs").data()["items"].([]any)
		if len(favs) != 1 || favs[0].(map[string]any)["extension_id"] != miraExt {
			t.Fatalf("favourites did not follow web keys: %v", favs)
		}

		// 6. PUT /api/me/favourites updates the web device's BLF keys while keeping speed_dial.
		mira.do("PUT", "/api/me/favourites", map[string]any{
			"items": []any{map[string]any{"extension_id": leaExt, "label": "Lea"}},
		}).want(t, 200, "update favs")
		keys = mira.do("GET", "/api/devices/"+webDevID+"/keys", nil).want(t, 200, "keys after fav update").data()["keys"].([]any)
		if len(keys) != 2 || keys[0].(map[string]any)["kind"] != "speed_dial" ||
			keys[1].(map[string]any)["kind"] != "blf" || keys[1].(map[string]any)["extension_id"] != leaExt {
			t.Fatalf("web keys did not keep speed_dial + sync BLF: %v", keys)
		}

		// 7. Clearing favourites clears both account_favourites and web device BLF keys.
		mira.do("PUT", "/api/me/favourites", map[string]any{"items": []any{}}).want(t, 200, "clear favs")
		if got := mira.do("GET", "/api/me/favourites", nil).want(t, 200, "empty after clear").data()["items"].([]any); len(got) != 0 {
			t.Fatalf("expected empty after clear, got %v", got)
		}
		keys = mira.do("GET", "/api/devices/"+webDevID+"/keys", nil).want(t, 200, "keys after clear").data()["keys"].([]any)
		if len(keys) != 1 || keys[0].(map[string]any)["kind"] != "speed_dial" {
			t.Fatalf("expected only speed_dial after clearing favourites, got %v", keys)
		}
	})
}

// #683, #686: GET /api/presence and GET /api/presence/{extension_id}
// return department_name and colleague extra numbers restricted strictly
// to what the caller may already read elsewhere (DIDs of visible
// departments, own/permitted forwarding mobile_number, and phonebook
// entries permitted by phonebook.view and multi-company rules).
func TestPresenceDepartmentNameAndColleagueExtraNumbers(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		support := s.department(owner, "Support")
		sales := s.department(owner, "Sales")
		owner.do("PATCH", "/api/departments/"+support, map[string]any{"published": false}).want(t, 200, "unpublish support")
		owner.do("PATCH", "/api/departments/"+sales, map[string]any{"published": false}).want(t, 200, "unpublish sales")

		// Custom role in Support with presence.view only (no phonebook.view).
		owner.do("POST", "/api/roles", map[string]any{
			"key":         "presence_only",
			"name":        "Presence only",
			"base_role":   "user",
			"permissions": []string{"presence.view"},
		}).want(t, 201, "custom role")
		presenceOnlyKey := "presence_only"

		aliceID := s.addUser(owner, "alice", support, "user")
		carolID := s.addUser(owner, "carol", support, "user")
		s.addUser(owner, "mgr", support, "manager")
		s.addUser(owner, "nopb", support, presenceOnlyKey)
		bobID := s.addUser(owner, "bob", sales, "user")

		aliceExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Alice Meyer", "department_id": support, "account_id": aliceID}).want(t, 201, "alice ext").data()["id"].(string)
		carolExt := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Carol Brandt", "department_id": support, "account_id": carolID}).want(t, 201, "carol ext").data()["id"].(string)
		bobExt := owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Bob Klein", "department_id": sales, "account_id": bobID}).want(t, 201, "bob ext").data()["id"].(string)

		// Add a trunk assigned to both departments and DIDs pointing directly to Alice and Bob.
		trunkID := owner.do("POST", "/api/trunks", map[string]any{
			"name": "Main line", "template_id": "generic", "transport": "udp", "enabled": false,
			"settings": map[string]any{"mode": "address", "host": "192.0.2.10", "caller_id_mode": "pai"},
		}).want(t, 201, "trunk").data()["id"].(string)
		owner.do("PUT", "/api/trunks/"+trunkID+"/departments", map[string]any{
			"departments": []map[string]any{{"department_id": support}, {"department_id": sales}},
		}).want(t, 200, "trunk depts")
		owner.do("POST", "/api/dids", map[string]any{
			"number": "+493023125201", "trunk_id": trunkID, "department_id": support,
			"destination": map[string]any{"kind": "extension", "id": aliceExt},
		}).want(t, 201, "alice did")
		owner.do("POST", "/api/dids", map[string]any{
			"number": "+493023125301", "trunk_id": trunkID, "department_id": sales,
			"destination": map[string]any{"kind": "extension", "id": bobExt},
		}).want(t, 201, "bob did")

		alice := s.login("alice", "alice-password", "192.0.2.71")
		carol := s.login("carol", "carol-password", "192.0.2.72")
		mgr := s.login("mgr", "mgr-password", "192.0.2.73")
		nopb := s.login("nopb", "nopb-password", "192.0.2.74")
		bob := s.login("bob", "bob-password", "192.0.2.75")

		// Forwarding private mobile numbers for Alice and Carol.
		alice.do("PATCH", "/api/extensions/"+aliceExt+"/forwarding", map[string]any{"mobile_number": "+493023125901"}).want(t, 200, "alice mobile")
		carol.do("PATCH", "/api/extensions/"+carolExt+"/forwarding", map[string]any{"mobile_number": "+493023125902"}).want(t, 200, "carol mobile")

		// Phonebook entries: Support company (Carol), Carol's personal (Alice), Sales unpublished company (Alice).
		owner.do("POST", "/api/phonebook", map[string]any{
			"scope": "company", "department_id": support,
			"first_name": "Carol", "last_name": "Brandt",
			"numbers": []map[string]any{{"kind": "mobile", "number": "+493023125702"}},
		}).want(t, 201, "support company entry")
		carol.do("POST", "/api/phonebook", map[string]any{
			"scope":      "personal",
			"first_name": "Alice", "last_name": "Meyer",
			"numbers": []map[string]any{{"kind": "other", "number": "+493023125801"}},
		}).want(t, 201, "carol personal entry")
		owner.do("POST", "/api/phonebook", map[string]any{
			"scope": "company", "department_id": sales,
			"first_name": "Alice", "last_name": "Meyer",
			"numbers": []map[string]any{{"kind": "work", "number": "+493023125802"}},
		}).want(t, 201, "sales company entry")

		hasNum := func(entry map[string]any, kind, number string) bool {
			for _, raw := range entry["numbers"].([]any) {
				m := raw.(map[string]any)
				if m["kind"] == kind && m["number"] == number {
					return true
				}
			}
			return false
		}
		byExt := func(items []any) map[string]map[string]any {
			out := map[string]map[string]any{}
			for _, it := range items {
				m := it.(map[string]any)
				out[m["extension_id"].(string)] = m
			}
			return out
		}

		// 1. Plain user Alice: sees Support only, own DID + own forwarding mobile, Carol's company phonebook number (NOT Carol's private forwarding mobile, NOT Carol's personal book, NOT Sales company book).
		aliceList := byExt(alice.do("GET", "/api/presence", nil).want(t, 200, "alice list").items())
		if len(aliceList) != 2 || aliceList[bobExt] != nil {
			t.Fatalf("alice saw unexpected extensions: %v", aliceList)
		}
		if aliceList[aliceExt]["department_name"] != "Support" || aliceList[carolExt]["department_name"] != "Support" {
			t.Errorf("department names: alice=%v carol=%v", aliceList[aliceExt]["department_name"], aliceList[carolExt]["department_name"])
		}
		if !hasNum(aliceList[aliceExt], "did", "+493023125201") || !hasNum(aliceList[aliceExt], "mobile", "+493023125901") {
			t.Errorf("alice own numbers: %v", aliceList[aliceExt]["numbers"])
		}
		if hasNum(aliceList[aliceExt], "other", "+493023125801") || hasNum(aliceList[aliceExt], "work", "+493023125802") {
			t.Errorf("alice saw private/hidden phonebook numbers: %v", aliceList[aliceExt]["numbers"])
		}
		if !hasNum(aliceList[carolExt], "mobile", "+493023125702") {
			t.Errorf("alice missing carol company phonebook number: %v", aliceList[carolExt]["numbers"])
		}
		if hasNum(aliceList[carolExt], "mobile", "+493023125902") {
			t.Errorf("plain user alice saw carol's private forwarding mobile: %v", aliceList[carolExt]["numbers"])
		}

		// 2. Single entry GET /api/presence/{id} matches list rules, and Bob in unpublished Sales gets 404 for Alice.
		carolSingle := alice.do("GET", "/api/presence/"+carolExt, nil).want(t, 200, "carol single").data()
		if carolSingle["department_name"] != "Support" || !hasNum(carolSingle, "mobile", "+493023125702") || hasNum(carolSingle, "mobile", "+493023125902") {
			t.Errorf("carol single: %v", carolSingle)
		}
		if a := bob.do("GET", "/api/presence/"+aliceExt, nil); a.status != 404 {
			t.Errorf("bob reading hidden alice: %d %s", a.status, a.raw)
		}

		// 3. User without phonebook.view does NOT get company phonebook numbers.
		nopbCarol := nopb.do("GET", "/api/presence/"+carolExt, nil).want(t, 200, "nopb carol").data()
		if hasNum(nopbCarol, "mobile", "+493023125702") {
			t.Errorf("user without phonebook.view saw company phonebook number: %v", nopbCarol["numbers"])
		}

		// 4. Manager in Support (has extension.view) sees Carol's forwarding mobile too, still not Sales.
		mgrList := byExt(mgr.do("GET", "/api/presence", nil).want(t, 200, "mgr list").items())
		if mgrList[bobExt] != nil {
			t.Errorf("support manager saw unpublished sales: %v", mgrList[bobExt])
		}
		if !hasNum(mgrList[carolExt], "mobile", "+493023125902") || !hasNum(mgrList[carolExt], "mobile", "+493023125702") {
			t.Errorf("support manager carol numbers: %v", mgrList[carolExt]["numbers"])
		}

		// 5. Publish Support (single-company mode): Bob sees Support department_name, Alice's DID, and Carol's published company phonebook number (still not Carol's forwarding mobile).
		owner.do("PATCH", "/api/departments/"+support, map[string]any{"published": true}).want(t, 200, "publish support")
		s.srv.Deps().Presence.Invalidate()
		bobList := byExt(bob.do("GET", "/api/presence", nil).want(t, 200, "bob after publish").items())
		if bobList[aliceExt] == nil || bobList[aliceExt]["department_name"] != "Support" || !hasNum(bobList[aliceExt], "did", "+493023125201") {
			t.Errorf("bob after publish alice: %v", bobList[aliceExt])
		}
		if hasNum(bobList[aliceExt], "mobile", "+493023125901") {
			t.Errorf("bob saw alice's private forwarding mobile: %v", bobList[aliceExt]["numbers"])
		}
		if bobList[carolExt] == nil || !hasNum(bobList[carolExt], "mobile", "+493023125702") || hasNum(bobList[carolExt], "mobile", "+493023125902") {
			t.Errorf("bob after publish carol: %v", bobList[carolExt])
		}

		// 6. Enable multi-company mode: published Support is hidden from Sales again.
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		s.srv.Deps().Presence.Invalidate()
		bobMC := byExt(bob.do("GET", "/api/presence", nil).want(t, 200, "bob multi-company").items())
		if len(bobMC) != 1 || bobMC[bobExt] == nil || bobMC[bobExt]["department_name"] != "Sales" {
			t.Errorf("bob multi-company: %v", bobMC)
		}
	})
}
