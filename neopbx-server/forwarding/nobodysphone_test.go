package forwarding_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

// The phone of an extension without a person forwards outside only where the
// extension, or else the server, allows it (#3260). Once that ends, what the phone
// set ends with it; what somebody set in the console, a forward to a colleague and
// the forward of a person stay.
func TestNobodysPhoneForwardsOutsideWhereItIsAllowed(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		calls, err := calling.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		mobile := *to("external_number", "+494066969123")
		dial := func(ext int64, name string, target forwarding.Target) error {
			_, err := f.s.SetForwardByCode(f.ctx, forwarding.ForwardChange{ExtensionID: itoa(ext), Case: name, On: true, Target: target,
				Code: "*21*", Device: "7", DeviceName: "Workshop"})
			return err
		}
		server := func(on bool) {
			t.Helper()
			f.tx(func(tx *store.Tx) error { return forwarding.SetPhonesOutside(f.ctx, tx, calls, on) })
		}
		choose := func(ext int64, choice string) error {
			return db.InTx(f.ctx, func(tx *store.Tx) error {
				return f.s.UpdateForwarding(f.ctx, tx, ext, forwarding.ForwardingChange{PhoneOutside: &choice})
			})
		}
		end := func(ext int64) (out []string) {
			t.Helper()
			f.tx(func(tx *store.Tx) error {
				ended, err := f.s.EndPhoneForwards(f.ctx, tx, ext)
				for _, e := range ended {
					out = append(out, itoa(e.ExtensionID)+" "+e.Case+" "+e.Forward.Number)
				}
				return err
			})
			return out
		}
		on := func(ext int64) (all, noAnswer, busy bool) {
			t.Helper()
			got, err := forwarding.GetForwarding(f.ctx, db, ext)
			if err != nil {
				t.Fatal(err)
			}
			return got.Forwards.All.Enabled, got.Forwards.NoAnswer.Enabled, got.Forwards.Busy.Enabled
		}

		for _, tc := range []struct {
			server  bool
			choice  string
			allowed bool
		}{{false, "server", false}, {true, "server", true}, {true, "off", false}, {false, "on", true}, {false, "off", false}, {true, "on", true}} {
			server(tc.server)
			if err := choose(f.alice, tc.choice); err != nil {
				t.Fatal(err)
			}
			if err := dial(f.alice, "all", mobile); (err == nil) != tc.allowed || err != nil && !errors.Is(err, forwarding.ErrNobodysPhone) {
				t.Errorf("server %v, extension %s: %v", tc.server, tc.choice, err)
			}
			got, err := forwarding.GetForwarding(f.ctx, db, f.alice)
			if err != nil || got.PhoneOutside != tc.choice || got.PhoneOutsideServer == nil || *got.PhoneOutsideServer != tc.server {
				t.Errorf("server %v, extension %s: read %q %v, %v", tc.server, tc.choice, got.PhoneOutside, got.PhoneOutsideServer, err)
			}
			end(f.alice)
			if all, _, _ := on(f.alice); all != tc.allowed {
				t.Errorf("server %v, extension %s: the forward is on: %v", tc.server, tc.choice, all)
			}
		}
		if err := dial(f.alice, "all", *to("external_number", "+49112")); !errors.Is(err, forwarding.ErrTargetEmergency) {
			t.Errorf("an emergency number where it is allowed: %v", err)
		}
		if err := choose(f.alice, "yes"); !errors.Is(err, forwarding.ErrPhoneOutsideInvalid) {
			t.Errorf("a wrong choice: %v", err)
		}
		var details string
		if err := db.QueryRow(f.ctx, `SELECT details FROM audit_log WHERE action = 'extension.call_forward_changed' ORDER BY id DESC LIMIT 1`).Scan(&details); err != nil {
			t.Fatal(err)
		}
		var d map[string]any
		if err := json.Unmarshal([]byte(details), &d); err != nil || d["device_id"] != "7" || d["device"] != "Workshop" || d["number"] != mobile.ID || d["dialled"] != "*21*" {
			t.Errorf("the audit log says %s, %v", details, err)
		}

		// The end: alice follows the server, bob has a yes of his own
		server(true)
		for _, ext := range []int64{f.alice, f.bob} {
			if err := errors.Join(choose(ext, map[int64]string{f.alice: "server", f.bob: "on"}[ext]), dial(ext, "all", mobile)); err != nil {
				t.Fatal(err)
			}
		}
		if err := dial(f.alice, "no_answer", *to("extension", itoa(f.bob))); err != nil {
			t.Fatal(err)
		}
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.SetForward(f.ctx, tx, f.alice, "busy", true, mobile)
			return err
		})
		if got := end(0); len(got) != 0 {
			t.Errorf("ended while allowed: %v", got)
		}
		server(false)
		if got := end(0); len(got) != 1 || got[0] != itoa(f.alice)+" all "+mobile.ID {
			t.Errorf("ended %v", got)
		}
		if all, noAnswer, busy := on(f.alice); all || !noAnswer || !busy {
			t.Errorf("alice has all %v, no answer %v, busy %v", all, noAnswer, busy)
		}
		if all, _, _ := on(f.bob); !all {
			t.Error("the forward of an extension that allows it itself ended")
		}
		// Dialled again alone, the old number needs the permission too
		if err := dial(f.alice, "all", forwarding.Target{}); !errors.Is(err, forwarding.ErrNobodysPhone) {
			t.Errorf("the old number: %v", err)
		}

		// With a person the setting is gone, and theirs is the word
		now := store.TimeValue(time.Now())
		f.tx(func(tx *store.Tx) error {
			ada, err := tx.Insert(f.ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('ada', ?, ?)`, now, now)
			if err == nil {
				_, err = tx.Exec(f.ctx, `UPDATE extensions SET account_id = ?, phone_forwards_outside = 'off' WHERE id = ?`, ada, f.alice)
			}
			return err
		})
		if err := dial(f.alice, "all", mobile); err != nil {
			t.Errorf("a person's phone: %v", err)
		}
		if got := end(0); len(got) != 0 {
			t.Errorf("a person's forward ended: %v", got)
		}
		if got, err := forwarding.GetForwarding(f.ctx, db, f.alice); err != nil || got.PhoneOutside != "" || got.PhoneOutsideServer != nil {
			t.Errorf("a person's extension shows %q %v, %v", got.PhoneOutside, got.PhoneOutsideServer, err)
		}
		if err := choose(f.alice, "on"); !errors.Is(err, forwarding.ErrPhoneOutsidePerson) {
			t.Errorf("a person's extension takes the setting: %v", err)
		}
	})
}

// Somebody dials the code while an administrator switches the permission off: the
// phone waits for the administrator and is refused, so no forward outlives the
// switch.
func TestADialCodeDoesNotPassTheEndOfThePermission(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		calls, err := calling.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		f.tx(func(tx *store.Tx) error { return forwarding.SetPhonesOutside(f.ctx, tx, calls, true) })
		dialled := make(chan error, 1)
		f.tx(func(tx *store.Tx) error {
			if err := forwarding.SetPhonesOutside(f.ctx, tx, calls, false); err != nil {
				return err
			}
			if _, err := f.s.EndPhoneForwards(f.ctx, tx, 0); err != nil {
				return err
			}
			go func() {
				_, err := f.s.SetForwardByCode(f.ctx, forwarding.ForwardChange{ExtensionID: itoa(f.alice), Case: "all", On: true,
					Target: *to("external_number", "+494066969123"), Code: "*21*"})
				dialled <- err
			}()
			time.Sleep(300 * time.Millisecond)
			return nil
		})
		if err := <-dialled; !errors.Is(err, forwarding.ErrNobodysPhone) {
			t.Errorf("the dial code beside the end: %v", err)
		}
		if got, err := forwarding.GetForwarding(f.ctx, db, f.alice); err != nil || got.Forwards.All.Enabled {
			t.Errorf("the forward is on: %+v, %v", got.Forwards.All, err)
		}
	})
}

// whileLeaving runs in the middle of a person's departure, after their forwards went.
var whileLeaving func()

func init() {
	calling.RegisterPersonLeaving(func(context.Context, *store.Tx, int64, time.Time) error {
		if whileLeaving != nil {
			whileLeaving()
		}
		return nil
	})
}

// The extension's own choice ends with a person's arrival and departure and with a
// move to another company, where the outside forward its phone set ends too. A
// dial code beside a departure leaves no outside forward behind.
func TestTheChoiceEndsWithAPersonAndTheCompany(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		calls, err := calling.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(time.Now())
		var ada, sales int64
		f.tx(func(tx *store.Tx) error {
			if ada, err = tx.Insert(f.ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('ada', ?, ?)`, now, now); err != nil {
				return err
			}
			if _, err := tx.Exec(f.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`, ada, f.main, now); err != nil {
				return err
			}
			sales, err = access.CreateDepartment(f.ctx, tx, access.Department{Name: "Sales", NumberRangeStart: "300", NumberRangeEnd: "399"})
			return err
		})
		save := func(tx *store.Tx, change func(*calling.Extension)) (calling.MoveEffect, error) {
			x, err := calling.GetExtension(f.ctx, tx, f.alice)
			if err != nil {
				return calling.MoveEffect{}, err
			}
			change(&x)
			return calls.UpdateExtension(f.ctx, tx, x)
		}
		update := func(change func(*calling.Extension)) (effect calling.MoveEffect) {
			t.Helper()
			f.tx(func(tx *store.Tx) error { effect, err = save(tx, change); return err })
			return effect
		}
		choose := func() {
			t.Helper()
			on := forwarding.PhoneOn
			f.tx(func(tx *store.Tx) error {
				return f.s.UpdateForwarding(f.ctx, tx, f.alice, forwarding.ForwardingChange{PhoneOutside: &on})
			})
		}
		dial := func() error {
			_, err := f.s.SetForwardByCode(f.ctx, forwarding.ForwardChange{ExtensionID: itoa(f.alice), Case: "all", On: true,
				Target: *to("external_number", "+494066969123"), Code: "*21*"})
			return err
		}
		read := func() forwarding.Forwarding {
			t.Helper()
			got, err := forwarding.GetForwarding(f.ctx, db, f.alice)
			if err != nil {
				t.Fatal(err)
			}
			return got
		}

		choose()
		update(func(x *calling.Extension) { x.Name = "Workshop" })
		if got := read(); got.PhoneOutside != forwarding.PhoneOn {
			t.Errorf("a new name ended the choice: %q", got.PhoneOutside)
		}
		update(func(x *calling.Extension) { x.AccountID = &ada })
		dialled := make(chan error, 1)
		whileLeaving = func() {
			go func() { dialled <- dial() }()
			time.Sleep(300 * time.Millisecond)
		}
		update(func(x *calling.Extension) { x.AccountID = nil })
		whileLeaving = nil
		if err := <-dialled; !errors.Is(err, forwarding.ErrNobodysPhone) {
			t.Errorf("a dial code beside the departure: %v", err)
		}
		if got := read(); got.PhoneOutside != forwarding.PhoneAsServer || got.Forwards.All.Enabled {
			t.Errorf("after the person left: %q, the forward %+v", got.PhoneOutside, got.Forwards.All)
		}

		choose()
		if err := dial(); err != nil {
			t.Fatal(err)
		}
		f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, true) })
		effect := update(func(x *calling.Extension) { x.DepartmentID, x.Number = sales, "301" })
		if got := read(); got.PhoneOutside != forwarding.PhoneAsServer || got.Forwards.All.Enabled {
			t.Errorf("in the other company: %q, the forward %+v", got.PhoneOutside, got.Forwards.All)
		}
		named := false
		for _, l := range effect.Left {
			named = named || l.Kind == "call_forward" && l.Name == "all" && l.Details["target_id"] == "+494066969123"
		}
		if !named {
			t.Errorf("the move names %+v", effect.Left)
		}
	})
}
