package console

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// #500: through the API a person picks up a call that rings at a colleague
// of their department, on their own phone. Someone of another department
// cannot, also with a token of theirs: they are refused at the extension,
// and a call they do not see is not told from none. A scoped token acts for
// nobody's phone.
func TestPickingUpACallThroughTheAPI(t *testing.T) {
	db := storetest.Migrated(t)
	source := &controlSource{dir: t.TempDir()}
	phones := fake.New(intclock.Real(), fake.Options{})
	service, err := pbx.New(pbx.Options{ConfigDir: source.dir, Source: source, Control: &pbxControl{}, Link: controlLink{phones},
		Journal: calling.NewJournal(db)})
	if err != nil {
		t.Fatal(err)
	}
	service.Start(t.Context())
	t.Cleanup(service.Stop)
	server := newServerWith(t, db, nil, func(options *Options) { options.PBX = service })
	owner := server.setup()
	office, shop := defaultDepartment(t, owner), server.department(owner, "Shop")
	owner.do("POST", "/api/roles", map[string]any{"key": "watch", "name": "Sees calls", "base_role": "group_admin",
		"permissions": []string{"call.view"}}).want(t, 201, "role")
	owner.do("POST", "/api/roles", map[string]any{"key": "scripts", "name": "Makes tokens", "base_role": "group_admin",
		"permissions": []string{"token.create"}}).want(t, 201, "role for tokens")
	ids, accounts := map[string]string{}, map[string]string{}
	desk := func(name, number, department, role, address string) (*client, *fake.Phone) {
		t.Helper()
		accounts[name] = server.addUser(owner, name, department, role)
		id := owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": name, "department_id": department,
			"account_id": accounts[name]}).want(t, 201, "extension").data()["id"].(string)
		ids[name] = id
		source.mu.Lock()
		source.users = append(source.users, engine.Extension{ID: id, Number: number, Name: name, DepartmentID: department})
		source.devices = append(source.devices, engine.Device{ID: number, ExtensionID: id})
		source.mu.Unlock()
		return server.login(name, name+"-password", address), phones.AddPhone("dev-"+number, asterisk.Party{Number: number}, fake.Behaviour{})
	}
	_, caller := desk("alice", "201", office, "user", "192.0.2.70")
	ben, benPhone := desk("ben", "202", office, "user", "192.0.2.71")
	kim, kimPhone := desk("kim", "203", office, "user", "192.0.2.72")
	olaf, olafPhone := desk("olaf", "301", shop, "scripts", "192.0.2.73")
	if _, err := service.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
		}
	}
	refused := func(c *client, body map[string]any, status int, code, what string) {
		t.Helper()
		if a := c.do("POST", "/api/calls/pickup", body); a.status != status || a.code() != code {
			t.Errorf("%s: %d %s", what, a.status, a.raw)
		}
	}
	refused(kim, nil, 409, "nothing_to_pick_up", "nothing rings")
	caller.Dial("202")
	id := waitLive(t, ben, func(call map[string]any) bool { return call["state"] == "ringing" })["id"].(string)
	until("Ben's phone does not ring", benPhone.Ringing)

	tok := olaf.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "olaf's token").data()["token"].(string)
	olafsScript := server.client("192.0.2.74")
	olafsScript.bearer = tok
	for name, c := range map[string]*client{"olaf": olaf, "olaf's token": olafsScript} {
		refused(c, map[string]any{"call_id": id}, 409, "nothing_to_pick_up", name+", a call they do not see")
		refused(c, map[string]any{"ringing_extension_id": ids["ben"]}, 403, "pickup_refused", name+", at the extension")
		refused(c, nil, 409, "nothing_to_pick_up", name+", anywhere")
	}
	owner.do("PUT", "/api/departments/"+office+"/members/"+accounts["olaf"], map[string]any{"role": "watch"}).want(t, 200, "olaf sees the office's calls")
	refused(olaf, map[string]any{"call_id": id}, 403, "pickup_refused", "olaf, a call he sees")
	owner.stepUp(ownerPassword)
	scoped := server.client("192.0.2.75")
	scoped.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "scoped", "permissions": []string{"call.control", "call.view"}}).
		want(t, 201, "scoped token").data()["token"].(string)
	refused(scoped, map[string]any{"call_id": id}, 403, "token_not_for_self", "a scoped token")
	refused(kim, map[string]any{"call_id": id, "device_id": "202"}, 409, "no_device_online", "on Ben's device")
	if olafPhone.Calls() != 0 || kimPhone.Calls() != 0 || !benPhone.Ringing() {
		t.Fatal("a refused pickup rang a phone")
	}

	got := kim.do("POST", "/api/calls/pickup", map[string]any{"call_id": id}).want(t, 201, "Kim picks up").data()
	if got["call_id"] != id || got["id"] == id {
		t.Errorf("answer %v", got)
	}
	until("Kim's phone does not ring", kimPhone.Ringing)
	kimPhone.Answer()
	until("Alice and Kim do not talk", func() bool { return caller.TalksTo(kimPhone) })
	until("Ben's phone still rings", func() bool { return benPhone.Calls() == 0 })
	found := false
	for _, raw := range owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit").items() {
		e := raw.(map[string]any)
		found = found || e["action"] == "call.pickup_started" && e["target_id"] == id && e["department_id"] == office
	}
	if !found {
		t.Error("the pickup is not in the audit log")
	}
	owner.do("POST", "/api/calls/"+id+"/hangup", nil).want(t, 200, "hang up")
}
