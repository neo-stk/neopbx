package console

import (
	"context"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	intclock "github.com/neo-stk/neopbx/neopbx-server/internal/clock"
	"github.com/neo-stk/neopbx/neopbx-server/pbx"
)

// In multi-company mode parking on and retrieving from a slot of another
// company answers exactly like a slot that does not exist, so slot ids
// cannot be probed (#484, decision P23). Outside it every extension may
// use every slot, and the request reaches the engine.
func TestParkingOnAnotherCompanysSlotAnswersLikeAMissingSlot(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		dir := t.TempDir()
		svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: &controlSource{dir: dir}, Control: &pbxControl{},
			Link: controlLink{fake.New(intclock.Real(), fake.Options{})}})
		if err != nil {
			t.Fatal(err)
		}
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		s := newServerWith(t, db, nil, func(o *Options) { o.PBX = svc })
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		gina := s.addUser(owner, "gina", sales, "user")
		owner.do("POST", "/api/extensions", map[string]any{"number": "401", "name": "Gina Example", "account_id": gina,
			"department_id": sales}).want(t, 201, "extension")
		other := owner.do("POST", "/api/park-slots", map[string]any{"number": "701", "name": "Front desk", "department_id": main}).
			want(t, 201, "slot").data()["id"].(string)
		own := owner.do("POST", "/api/park-slots", map[string]any{"number": "702", "name": "Sales slot", "department_id": sales}).
			want(t, 201, "slot").data()["id"].(string)
		g := s.login("gina", "gina-password", "192.0.2.185")
		deadline := time.Now().Add(10 * time.Second)
		for svc.Engine() == nil && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}

		park := func(slot string) answer {
			return g.do("POST", "/api/calls/c1/park", map[string]any{"slot_id": slot})
		}
		retrieve := func(slot string) answer {
			return g.do("POST", "/api/park-slots/"+slot+"/retrieve", nil)
		}
		// One company: another department's slot reaches the engine,
		// which knows no call c1 and nothing parked.
		if a := park(other); a.code() != "call_not_found" {
			t.Errorf("one company, park on another department's slot: %d %s", a.status, a.raw)
		}
		if a := retrieve(other); a.code() == "park_slot_not_found" {
			t.Errorf("one company, retrieve from another department's slot: %d %s", a.status, a.raw)
		}

		if _, err := db.Exec(context.Background(), `INSERT INTO server_config (key, value, updated_at) VALUES (?, '1', ?)`,
			access.MultiCompanyKey, store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		for name, try := range map[string]func(string) answer{"park": park, "retrieve": retrieve} {
			missing, foreign := try("999999999"), try(other)
			if missing.status != 404 {
				t.Fatalf("%s on a missing slot: %d %s", name, missing.status, missing.raw)
			}
			if foreign.status != missing.status || string(foreign.raw) != string(missing.raw) {
				t.Errorf("%s on another company's slot answers %d %s, a missing slot %d %s", name, foreign.status, foreign.raw,
					missing.status, missing.raw)
			}
			if mine := try(own); mine.code() == missing.code() {
				t.Errorf("%s on the own company's slot: %d %s", name, mine.status, mine.raw)
			}
		}
	})
}
