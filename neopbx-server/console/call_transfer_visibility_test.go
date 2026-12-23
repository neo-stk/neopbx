package console

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"strings"
	"sync/atomic"
)

func TestLiveCallFollowsThePartiesAfterTransfer(t *testing.T) {
	for _, mode := range []string{"departments", "companies"} {
		t.Run(mode, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				source := &controlSource{dir: t.TempDir()}
				phones := fake.New(intclock.Real(), fake.Options{})
				journal := calling.NewJournal(db)
				service, err := pbx.New(pbx.Options{ConfigDir: source.dir, Source: source, Control: &pbxControl{}, Link: controlLink{phones}, Journal: journal})
				if err != nil {
					t.Fatal(err)
				}
				service.Start(t.Context())
				t.Cleanup(service.Stop)
				server := newServerWith(t, db, nil, func(options *Options) { options.PBX = service })
				owner := server.setup()
				if mode == "companies" {
					owner.stepUp(ownerPassword)
					owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
				}
				department := defaultDepartment(t, owner)
				server.addUser(owner, "inside", department, "receptionist")
				server.addUser(owner, "outside", server.department(owner, "Support"), "receptionist")
				inside := server.login("inside", "inside-password", "192.0.2.61")
				outside := server.login("outside", "outside-password", "192.0.2.62")
				desk := func(name, number, address string) (*client, *fake.Phone) {
					t.Helper()
					account := server.addUser(owner, name, department, "user")
					body := map[string]any{"number": number, "name": name, "department_id": department, "account_id": account}
					id := owner.do("POST", "/api/extensions", body).want(t, 201, "extension").data()["id"].(string)
					source.mu.Lock()
					source.users = append(source.users, engine.Extension{ID: id, Number: number, DepartmentID: department})
					source.devices = append(source.devices, engine.Device{ID: number, ExtensionID: id})
					source.mu.Unlock()
					phone := phones.AddPhone("dev-"+number, asterisk.Party{Number: number}, fake.Behaviour{AnswerAfter: time.Millisecond})
					return server.login(name, name+"-password", address), phone
				}
				alice, caller := desk("alice", "201", "192.0.2.63")
				ben, transferor := desk("ben", "202", "192.0.2.64")
				kim, _ := desk("kim", "203", "192.0.2.65")
				if _, err := service.Apply(t.Context()); err != nil {
					t.Fatal(err)
				}
				for _, kind := range []string{"blind", "attended"} {
					t.Run(kind, func(t *testing.T) {
						caller.Dial("202")
						id := waitLive(t, ben, func(call map[string]any) bool { return call["state"] == "talking" })["id"].(string)
						path := "/api/calls/" + id
						body := map[string]any{"number": "203"}
						if kind == "attended" {
							transferor.Hold()
							transferor.Dial("203")
							other := waitLive(t, ben, func(call map[string]any) bool { return call["id"] != id && call["state"] == "talking" })
							body = map[string]any{"call_id": other["id"]}
						}
						ben.do("POST", path+"/transfer", body).want(t, 200, kind)
						waitLive(t, kim, func(call map[string]any) bool { return call["id"] == id && call["state"] == "talking" })
						for person, want := range map[*client]bool{ben: false, outside: false, alice: true, kim: true, inside: true} {
							items := person.do("GET", "/api/calls/live", nil).want(t, 200, "live calls").items()
							if want && (len(items) != 1 || items[0].(map[string]any)["id"] != id) || !want && len(items) != 0 {
								t.Errorf("live calls after transfer: %d, want visible=%v", len(items), want)
							}
							if !want {
								answer := person.do("POST", path+"/hold", nil)
								if answer.status != 404 || answer.code() != "call_not_found" {
									t.Errorf("hold after transfer: %d %s", answer.status, answer.code())
								}
							}
						}
						for person, want := range map[*client]bool{ben: false, kim: true} {
							seen := false
							for _, row := range person.do("GET", "/api/switchboard", nil).want(t, 200, "switchboard").data()["extensions"].([]any) {
								for _, call := range row.(map[string]any)["calls"].([]any) {
									seen = seen || call.(map[string]any)["call_id"] == id
								}
							}
							if seen != want {
								t.Errorf("switchboard shows the call: %v, want %v", seen, want)
							}
						}
						kim.do("POST", path+"/hold", nil).want(t, 200, "recipient holds")
						kim.do("POST", path+"/resume", nil).want(t, 200, "recipient resumes")
						alice.do("POST", path+"/hangup", nil).want(t, 200, "caller hangs up")
						if err := journal.Flush(t.Context()); err != nil {
							t.Fatal(err)
						}
						ben.do("GET", path, nil).want(t, 200, "Ben's call log")
						outside.do("GET", path, nil).want(t, 404, "other department's call log")
					})
				}
			})
		})
	}
}

// hubSink hands the engine's live events to a hub that starts after the
// service.
type hubSink struct{ hub atomic.Pointer[live.Hub] }

func (l *hubSink) Publish(ev engine.LiveEvent) {
	if h := l.hub.Load(); h != nil {
		h.Publish(ev)
	}
}

// Ben answers Alice's call and hands it on to Kim, whose phone rings.
// Alice keeps the call with its controls while it rings; Kim sees it as
// it rings for her; Ben loses it in the lists and on his console socket,
// which takes it off his views and never tells him who it is with now
// (decision P144).
func TestTheCallerKeepsATransferredCallAndTheTransferrerLosesItEverywhere(t *testing.T) {
	db := storetest.Migrated(t)
	source := &controlSource{dir: t.TempDir()}
	sink := &hubSink{}
	phones := fake.New(intclock.Real(), fake.Options{})
	service, err := pbx.New(pbx.Options{ConfigDir: source.dir, Source: source, Control: &pbxControl{}, Link: controlLink{phones},
		Journal: calling.NewJournal(db), Sink: sink})
	if err != nil {
		t.Fatal(err)
	}
	service.Start(t.Context())
	t.Cleanup(service.Stop)
	server := newServerWith(t, db, nil, func(options *Options) { options.PBX = service })
	sockets := serveLive(t, server)
	hub := live.NewHub(live.Options{Bus: server.srv.Deps().Bus, Lookup: server.srv.Deps().Calling.Directory()})
	go hub.Run(t.Context())
	sink.hub.Store(hub)
	owner := server.setup()
	department := defaultDepartment(t, owner)
	desk := func(name, number, address string, b fake.Behaviour) (*client, *fake.Phone) {
		t.Helper()
		account := server.addUser(owner, name, department, "user")
		body := map[string]any{"number": number, "name": name, "department_id": department, "account_id": account}
		id := owner.do("POST", "/api/extensions", body).want(t, 201, "extension").data()["id"].(string)
		source.mu.Lock()
		source.users = append(source.users, engine.Extension{ID: id, Number: number, DepartmentID: department})
		source.devices = append(source.devices, engine.Device{ID: number, ExtensionID: id})
		source.mu.Unlock()
		return server.login(name, name+"-password", address), phones.AddPhone("dev-"+number, asterisk.Party{Number: number}, b)
	}
	alice, caller := desk("alice", "201", "192.0.2.63", fake.Behaviour{})
	ben, _ := desk("ben", "202", "192.0.2.64", fake.Behaviour{AnswerAfter: time.Millisecond})
	kim, kimPhone := desk("kim", "203", "192.0.2.65", fake.Behaviour{})
	if _, err := service.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	benSocket, status := sockets.dial(ben)
	if benSocket == nil {
		t.Fatalf("Ben's socket: %d", status)
	}
	caller.Dial("202")
	id := waitLive(t, ben, func(call map[string]any) bool { return call["state"] == "talking" })["id"].(string)
	path := "/api/calls/" + id
	for drained := false; !drained; {
		select {
		case <-benSocket.frames:
		case <-time.After(300 * time.Millisecond):
			drained = true
		}
	}
	ben.do("POST", path+"/transfer", map[string]any{"number": "203"}).want(t, 200, "blind transfer")
	for deadline := time.Now().Add(5 * time.Second); !kimPhone.Ringing(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("Kim's phone does not ring")
		}
	}
	shows := func(person *client) bool {
		for _, raw := range person.do("GET", "/api/calls/live", nil).want(t, 200, "live calls").items() {
			if raw.(map[string]any)["id"] == id {
				return true
			}
		}
		return false
	}
	if !shows(alice) || !shows(kim) || shows(ben) {
		t.Errorf("while Kim rings: Alice sees it %v, Kim %v, Ben %v", shows(alice), shows(kim), shows(ben))
	}
	if a := alice.do("POST", path+"/hold", nil); a.status == 404 {
		t.Errorf("Alice lost the call's controls while Kim rings: %d %s", a.status, a.code())
	}
	for _, action := range []string{"hold", "hangup", "dtmf"} {
		var body any
		if action == "dtmf" {
			body = map[string]any{"digits": "1"}
		}
		if a := ben.do("POST", path+"/"+action, body); a.status != 404 || a.code() != "call_not_found" {
			t.Errorf("Ben still reaches the call by %s: %d %s", action, a.status, a.code())
		}
	}
	// Ben's status no longer says he is on a call; Alice's still does
	onCall := func(person *client) bool {
		return person.do("GET", "/api/me/status", nil).want(t, 200, "status").data()["on_call"] == true
	}
	if !onCall(alice) || onCall(ben) {
		t.Errorf("status while Kim rings: Alice on a call %v, Ben %v", onCall(alice), onCall(ben))
	}
	// The call rings for Kim: it is on her switchboard, and the controls
	// she may not use before she answers say so
	if !onSwitchboard(t, kim, id) || onSwitchboard(t, ben, id) {
		t.Errorf("switchboard while Kim rings: Kim %v, Ben %v", onSwitchboard(t, kim, id), onSwitchboard(t, ben, id))
	}
	for _, action := range []string{"hold", "resume"} {
		if a := kim.do("POST", path+"/"+action, nil); a.status != 409 || a.code() != "call_not_answered" {
			t.Errorf("Kim's %s while her phone rings: %d %s", action, a.status, a.code())
		}
	}
	kimPhone.Answer()
	waitLive(t, kim, func(call map[string]any) bool { return call["id"] == id && call["state"] == "talking" })
	taken := false
	for done := false; !done; {
		select {
		case frame, ok := <-benSocket.frames:
			if !ok {
				done = true
				break
			}
			if !strings.Contains(frame, id) {
				continue
			}
			if strings.Contains(frame, `"203"`) || strings.Contains(frame, "kim") {
				t.Errorf("Ben's socket names who the call is with now: %.300s", frame)
			}
			taken = taken || strings.Contains(frame, `"call.ended"`)
		case <-time.After(1500 * time.Millisecond):
			done = true
		}
	}
	if !taken {
		t.Error("Ben's socket did not take the call off his views")
	}
	owner.do("POST", path+"/hangup", nil).want(t, 200, "hang up")
}

// onSwitchboard reports whether the call is on the person's switchboard.
func onSwitchboard(t *testing.T, person *client, id string) bool {
	t.Helper()
	for _, row := range person.do("GET", "/api/switchboard", nil).want(t, 200, "switchboard").data()["extensions"].([]any) {
		for _, call := range row.(map[string]any)["calls"].([]any) {
			if call.(map[string]any)["call_id"] == id {
				return true
			}
		}
	}
	return false
}

// Ben hands Alice's call on to Kim, whose phone rings. Kim hangs up from
// the console: her phone stops ringing and Alice keeps the call (P144).
func TestThePersonATransferRingsForDeclinesOnlyTheirPart(t *testing.T) {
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
	department := defaultDepartment(t, owner)
	desk := func(name, number, address string, b fake.Behaviour) (*client, *fake.Phone) {
		t.Helper()
		account := server.addUser(owner, name, department, "user")
		body := map[string]any{"number": number, "name": name, "department_id": department, "account_id": account}
		id := owner.do("POST", "/api/extensions", body).want(t, 201, "extension").data()["id"].(string)
		source.mu.Lock()
		source.users = append(source.users, engine.Extension{ID: id, Number: number, DepartmentID: department})
		source.devices = append(source.devices, engine.Device{ID: number, ExtensionID: id})
		source.mu.Unlock()
		return server.login(name, name+"-password", address), phones.AddPhone("dev-"+number, asterisk.Party{Number: number}, b)
	}
	alice, caller := desk("alice", "201", "192.0.2.63", fake.Behaviour{})
	ben, benPhone := desk("ben", "202", "192.0.2.64", fake.Behaviour{AnswerAfter: time.Millisecond})
	kim, kimPhone := desk("kim", "203", "192.0.2.65", fake.Behaviour{})
	if _, err := service.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	caller.Dial("202")
	id := waitLive(t, ben, func(call map[string]any) bool { return call["state"] == "talking" })["id"].(string)
	path := "/api/calls/" + id
	ben.do("POST", path+"/transfer", map[string]any{"number": "203"}).want(t, 200, "blind transfer")
	for deadline := time.Now().Add(5 * time.Second); !kimPhone.Ringing(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("Kim's phone does not ring")
		}
	}
	benPhone.SetBehaviour(fake.Behaviour{})
	kim.do("POST", path+"/hangup", nil).want(t, 200, "Kim declines")
	for deadline := time.Now().Add(5 * time.Second); kimPhone.Ringing(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("Kim's phone still rings after she declined")
		}
	}
	if caller.Calls() != 1 {
		t.Errorf("Alice's phone has %d calls after Kim declined, want 1", caller.Calls())
	}
	found := false
	for _, raw := range alice.do("GET", "/api/calls/live", nil).want(t, 200, "live calls").items() {
		found = found || raw.(map[string]any)["id"] == id
	}
	if !found {
		t.Error("Alice lost the call when Kim declined")
	}
	if a := kim.do("POST", path+"/hangup", nil); a.status != 404 {
		t.Errorf("Kim's second hang-up: %d %s", a.status, a.code())
	}
	owner.do("POST", path+"/hangup", nil).want(t, 200, "hang up")
}

// Divert follows the shared rule (decision P144): once Ben handed the call
// on, it is no longer his to send anywhere; Kim, whom it rings for now,
// sends it on as her own, and Alice, the caller, sees it but has no
// divert of her own.
func TestOnlyThePersonACallRingsForDivertsIt(t *testing.T) {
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
	department := defaultDepartment(t, owner)
	desk := func(name, number, address string, b fake.Behaviour) (*client, *fake.Phone) {
		t.Helper()
		account := server.addUser(owner, name, department, "user")
		body := map[string]any{"number": number, "name": name, "department_id": department, "account_id": account}
		id := owner.do("POST", "/api/extensions", body).want(t, 201, "extension").data()["id"].(string)
		source.mu.Lock()
		source.users = append(source.users, engine.Extension{ID: id, Number: number, DepartmentID: department})
		source.devices = append(source.devices, engine.Device{ID: number, ExtensionID: id})
		source.mu.Unlock()
		return server.login(name, name+"-password", address), phones.AddPhone("dev-"+number, asterisk.Party{Number: number}, b)
	}
	alice, caller := desk("alice", "201", "192.0.2.66", fake.Behaviour{})
	ben, benPhone := desk("ben", "202", "192.0.2.67", fake.Behaviour{AnswerAfter: time.Millisecond})
	kim, kimPhone := desk("kim", "203", "192.0.2.68", fake.Behaviour{})
	_, maxPhone := desk("max", "204", "192.0.2.69", fake.Behaviour{})
	if _, err := service.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	caller.Dial("202")
	id := waitLive(t, ben, func(call map[string]any) bool { return call["state"] == "talking" })["id"].(string)
	path := "/api/calls/" + id
	ben.do("POST", path+"/transfer", map[string]any{"number": "203"}).want(t, 200, "blind transfer")
	for deadline := time.Now().Add(5 * time.Second); !kimPhone.Ringing(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("Kim's phone does not ring")
		}
	}
	benPhone.SetBehaviour(fake.Behaviour{})
	if a := ben.do("POST", path+"/divert", map[string]any{"number": "202"}); a.status != 404 {
		t.Errorf("Ben's divert after he handed the call on: %d %s", a.status, a.raw)
	}
	if a := alice.do("POST", path+"/divert", map[string]any{"number": "204"}); a.status != 403 {
		t.Errorf("the caller's divert: %d %s", a.status, a.raw)
	}
	if !kimPhone.Ringing() || maxPhone.Ringing() || benPhone.Ringing() {
		t.Fatalf("a refused divert moved the call: kim %v, max %v, ben %v", kimPhone.Ringing(), maxPhone.Ringing(), benPhone.Ringing())
	}
	kim.do("POST", path+"/divert", map[string]any{"number": "204"}).want(t, 200, "Kim sends the call to Max")
	for deadline := time.Now().Add(5 * time.Second); !maxPhone.Ringing(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("Max's phone does not ring after Kim's divert")
		}
	}
	owner.do("POST", path+"/hangup", nil).want(t, 200, "hang up")
}
