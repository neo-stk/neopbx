package console

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// Only the account that records by phone cancels it: not a colleague with the
// same permission and not a token that may not act for the account. The call
// ends, and the audit log says who did it (#2802).
func TestOnlyWhoRecordsByPhoneCancelsIt(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		dir, secret, bus := t.TempDir(), "a-test-secret-of-length", events.NewBus()
		callsStore, err := calling.New(db, secret)
		if err != nil {
			t.Fatal(err)
		}
		vm, err := voicemail.New(voicemail.Options{DB: db, Secret: secret, Bus: bus, MediaDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		svc, err := pbx.New(pbx.Options{Directory: callsStore.Directory(), ConfigDir: dir, Source: src, Control: &pbxControl{},
			Link: controlLink{ast}, Bus: bus, Routing: callsStore.Directory()})
		if err != nil {
			t.Fatal(err)
		}
		vm.SetCalls(svc)
		svc.Start(ctx)
		t.Cleanup(svc.Stop)
		go callsStore.Directory().Run(ctx)
		s := newServerWith(t, db, nil, func(o *Options) {
			o.Bus, o.Secret, o.Calling, o.PBX, o.Voicemail = bus, secret, callsStore, svc, vm
		})
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		ids := map[string]string{}
		for _, name := range []string{"ann", "ben"} {
			ids[name] = s.addUser(owner, name, dept, "manager")
		}
		owner.stepUp(ownerPassword)
		clients := map[string]*client{}
		for i, name := range []string{"ann", "ben"} {
			num := []string{"201", "202"}[i]
			x := owner.do("POST", "/api/extensions", map[string]any{"number": num, "name": name, "department_id": dept, "account_id": ids[name]}).want(t, 201, name).data()["id"].(string)
			dev := owner.do("POST", "/api/devices", map[string]any{"extension_id": x, "name": name, "kind": "desk_phone"}).want(t, 201, name).data()["id"].(string)
			src.mu.Lock()
			src.users = append(src.users, engine.Extension{ID: x, Number: num, Name: name, DepartmentID: dept})
			src.devices = append(src.devices, engine.Device{ID: dev, ExtensionID: x})
			src.mu.Unlock()
			ast.AddPhone("dev-"+dev, asterisk.Party{Name: name, Number: num}, fake.Behaviour{})
			clients[name] = s.login(name, name+"-password", "192.0.2.24"+num[2:])
		}
		if _, err := callsStore.Directory().Fresh(ctx); err != nil {
			t.Fatal(err)
		}
		waitFor(t, svc.Connected)
		clients["ann"].stepUp("ann-password")
		const path = "/api/prompts/phone-recording"
		clients["ann"].do("POST", path, nil).want(t, 202, "ann's phone rings")
		calls := func() int {
			list, err := svc.Calls(ctx)
			if err != nil {
				t.Fatal(err)
			}
			return len(list)
		}
		scoped := extensionClient(s, clients["ann"].do("POST", "/api/tokens", map[string]any{"name": "prompts",
			"permissions": []string{"prompt.view", "prompt.edit"}}).want(t, 201, "token").data()["token"].(string))
		if a := scoped.do("DELETE", path, nil); a.status != 403 {
			t.Errorf("ann's token for prompts only: %d %s", a.status, a.raw)
		}
		if a := clients["ben"].do("DELETE", path, nil); a.status != 404 {
			t.Errorf("a colleague: %d %s", a.status, a.raw)
		}
		if calls() != 1 {
			t.Fatalf("%d calls before ann cancels", calls())
		}
		clients["ann"].do("DELETE", path, nil).want(t, 200, "ann cancels")
		waitFor(t, func() bool { return calls() == 0 })
		clients["ann"].do("DELETE", path, nil).want(t, 404, "nothing is left to cancel")
		var n int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log a JOIN accounts x ON x.id = a.actor_id
			WHERE a.action = 'prompt.phone_recording_cancelled' AND x.username = 'ann'`).Scan(&n); err != nil || n != 1 {
			t.Errorf("%d audit entries: %v", n, err)
		}
	})
}
