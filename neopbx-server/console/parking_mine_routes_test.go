package console

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/parking"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// GET /api/me/parked lists the parked calls a person may take back: in
// multi-company mode those on their own company's slots and none of
// another company's, each with its slot, oldest first. The list and the
// retrieve route agree slot by slot: a slot is listed exactly when the
// retrieve route reaches it (#932).
func TestMyParkedCallsAreTheOnesIMayTakeBack(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		dir := t.TempDir()
		bus := events.NewBus()
		secret := "a-test-secret-of-length"
		callsStore, err := calling.New(db, secret)
		if err != nil {
			t.Fatal(err)
		}
		parkStore := parking.For(callsStore)
		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		svc, err := pbx.New(pbx.Options{
			Directory: parkStore.Directory(callsStore.Directory()),
			ConfigDir: dir, Source: src, Control: &pbxControl{}, Link: controlLink{ast}, Bus: bus,
			Tune: func(c *engine.Config) { c.Parking = parkStore.Engine(bus, nil) },
		})
		if err != nil {
			t.Fatal(err)
		}
		svc.Start(ctx)
		t.Cleanup(svc.Stop)
		go callsStore.Directory().Run(ctx)
		s := newServerWith(t, db, nil, func(o *Options) {
			o.Bus = bus
			o.Secret = secret
			o.Calling = callsStore
			o.PBX = svc
		})
		owner := s.setup()
		owner.stepUp(ownerPassword)
		if _, err := db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, '1', ?)`,
			access.MultiCompanyKey, store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		deptA := defaultDepartment(t, owner)
		deptB := s.department(owner, "Company B")
		anaID := s.addUser(owner, "ana", deptA, "user")
		benID := s.addUser(owner, "ben", deptB, "user")
		addExt := func(num, name, dept, acct string, answerAfter time.Duration) (string, *fake.Phone) {
			body := map[string]any{"number": num, "name": name, "department_id": dept}
			if acct != "" {
				body["account_id"] = acct
			}
			xid := owner.do("POST", "/api/extensions", body).want(t, 201, "ext "+num).data()["id"].(string)
			devID := owner.do("POST", "/api/devices", map[string]any{"extension_id": xid, "name": name + " Desk", "kind": "desk_phone"}).
				want(t, 201, "dev "+num).data()["id"].(string)
			src.mu.Lock()
			src.users = append(src.users, engine.Extension{ID: xid, Number: num, Name: name, DepartmentID: dept})
			src.devices = append(src.devices, engine.Device{ID: devID, ExtensionID: xid})
			src.mu.Unlock()
			return xid, ast.AddPhone("dev-"+devID, asterisk.Party{Name: name, Number: num}, fake.Behaviour{AnswerAfter: answerAfter})
		}
		addExt("201", "Ana", deptA, anaID, 0)
		addExt("301", "Ben", deptB, benID, 0)
		_, callerA := addExt("210", "Caller A", deptA, "", 0)
		peerA, _ := addExt("211", "Peer A", deptA, "", time.Millisecond)
		_, callerB := addExt("310", "Caller B", deptB, "", 0)
		peerB, _ := addExt("311", "Peer B", deptB, "", time.Millisecond)
		slotA := owner.do("POST", "/api/park-slots", map[string]any{"number": "701", "name": "Front desk", "department_id": deptA}).
			want(t, 201, "slot A").data()["id"].(string)
		slotB := owner.do("POST", "/api/park-slots", map[string]any{"number": "702", "name": "Company B desk", "department_id": deptB}).
			want(t, 201, "slot B").data()["id"].(string)
		if _, err := svc.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		// A call before the server is connected is nobody's
		waitMobile(t, "the link to Asterisk", svc.Connected)

		park := func(caller *fake.Phone, to, peer, slot string) string {
			caller.Dial(to)
			c := waitLive(t, owner, func(m map[string]any) bool {
				return m["state"] == "talking" && m["to"].(map[string]any)["extension"] == to
			})
			owner.do("POST", "/api/calls/"+c["id"].(string)+"/park", map[string]any{"slot_id": slot, "extension_id": peer}).
				want(t, 200, "park on "+slot)
			return c["id"].(string)
		}
		callA := park(callerA, "211", peerA, slotA)
		callB := park(callerB, "311", peerB, slotB)

		ana := s.login("ana", "ana-password", "192.0.2.191")
		ben := s.login("ben", "ben-password", "192.0.2.192")
		mine := func(c *client) map[string]map[string]any {
			out := map[string]map[string]any{}
			for _, it := range c.do("GET", "/api/me/parked", nil).want(t, 200, "my parked").items() {
				m := it.(map[string]any)
				out[m["slot_id"].(string)] = m
			}
			return out
		}
		a, b := mine(ana), mine(ben)
		if len(a) != 1 || a[slotA] == nil || a[slotA]["call_id"] != callA || a[slotA]["slot_number"] != "701" ||
			a[slotA]["slot_name"] != "Front desk" || a[slotA]["party"].(map[string]any)["number"] != "210" {
			t.Errorf("ana's parked calls: %v", a)
		}
		if len(b) != 1 || b[slotB] == nil || b[slotB]["call_id"] != callB {
			t.Errorf("ben's parked calls: %v", b)
		}
		// The entries name people, not their extension ids
		for _, who := range []string{"party", "parker"} {
			if _, has := a[slotA][who].(map[string]any)["extension_id"]; has {
				t.Errorf("the %s of a parked call carries an extension id: %v", who, a[slotA])
			}
		}
		// The list and the retrieve route agree slot by slot. A call id
		// that does not wait there answers not_parked where the person may
		// retrieve, and like a missing slot where they may not.
		for who, c := range map[string]*client{"ana": ana, "ben": ben} {
			listed := mine(c)
			for _, slot := range []string{slotA, slotB} {
				code := c.do("POST", "/api/park-slots/"+slot+"/retrieve", map[string]any{"call_id": "none-such"}).code()
				reaches := code != "park_slot_not_found"
				if _, ok := listed[slot]; ok != reaches {
					t.Errorf("%s, slot %s: listed %v, the retrieve route answers %s", who, slot, ok, code)
				}
			}
		}
		// Nothing of another company leaks into the list
		for _, it := range ana.do("GET", "/api/me/parked", nil).want(t, 200, "ana").items() {
			if m := it.(map[string]any); slices.Contains([]any{slotB, callB}, m["slot_id"]) || m["call_id"] == callB {
				t.Errorf("ana sees company B's parked call: %v", m)
			}
		}
	})
}
