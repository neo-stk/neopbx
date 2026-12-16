package fax

import (
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"os"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// boxNames lists the names of the boxes an account reads itself, and with
// scope the ones fax.view reaches.
func (f *fixture) boxNames(account int64, scope access.Scope) string {
	f.t.Helper()
	list, _, err := ListBoxes(f.ctx, f.db, BoxFilter{Scope: scope, AccountID: account}, 100, 0)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, b := range list {
		out = append(out, b.Name)
	}
	return strings.Join(out, ", ")
}

func (f *fixture) ensure() bool {
	f.t.Helper()
	made, err := EnsureBoxes(f.ctx, f.db, f.now)
	if err != nil {
		f.t.Fatal(err)
	}
	return made
}

func (f *fixture) count(query string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.db.QueryRow(f.ctx, query, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// ownBox is the automatic box of an extension.
func (f *fixture) ownBox(ext int64) Box {
	f.t.Helper()
	var id int64
	if err := f.db.QueryRow(f.ctx, `SELECT id FROM fax_boxes WHERE automatic = 1 AND kind = 'user' AND extension_id = ?`, ext).Scan(&id); err != nil {
		f.t.Fatalf("the box of extension %d: %v", ext, err)
	}
	b, err := GetBox(f.ctx, f.db, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return b
}

// Every person with an extension and every department has a box of their
// own without anyone making it: once, whatever else they have, with the
// name of the person or department while it has none of its own, and a
// person's box in their extension's department. Who reads the boxes does
// not widen: a person's box only the person, a department's its members.
func TestEveryPersonAndDepartmentHasABoxOfTheirOwn(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana := f.account("jana", "jana@fernhill.example", f.main)
		tom := f.account("tom", "tom@fernhill.example", f.main) // no extension
		kim := f.account("kim", "kim@fernhill.example", f.sales)
		janaExt := f.extension("201", f.main, jana)
		kimExt := f.extension("301", f.sales, kim)
		lobby := f.extension("202", f.main, 0) // a phone without a person
		// Kim and Sales have boxes of their kind already.
		kimsOwn := f.box(Box{DepartmentID: f.sales, Name: "Kim's fax", Kind: KindUser, ExtensionID: &kimExt})
		f.box(Box{DepartmentID: f.sales, Name: "Sales orders", Kind: KindDepartment})

		if !f.ensure() {
			t.Fatal("nothing was made")
		}
		if f.ensure() {
			t.Error("a second run made more")
		}
		if n := f.count(`SELECT COUNT(*) FROM fax_boxes WHERE kind = 'user' AND extension_id = ?`, kimExt); n != 1 {
			t.Errorf("kim has %d boxes of her own", n)
		}
		if n := f.count(`SELECT COUNT(*) FROM fax_boxes WHERE kind = 'department' AND department_id = ?`, f.sales); n != 1 {
			t.Errorf("Sales has %d department boxes", n)
		}
		if n := f.count(`SELECT COUNT(*) FROM fax_boxes WHERE extension_id = ?`, lobby); n != 0 {
			t.Errorf("a phone without a person got %d boxes", n)
		}
		own := f.ownBox(janaExt)
		if own.Name != "jana" || own.DepartmentID != f.main || own.Number != "" || !own.MailMembers {
			t.Errorf("jana's box %+v", own)
		}
		if b, err := OwnBox(f.ctx, db, kim); err != nil || b.ID != kimsOwn.ID {
			t.Errorf("kim's own box is %+v (%v), want the one she had", b, err)
		}
		if _, err := OwnBox(f.ctx, db, tom); !errors.Is(err, ErrNoExtension) {
			t.Errorf("tom without an extension: %v", err)
		}
		if got := f.boxNames(jana, access.Scope{}); got != "Main, jana" {
			t.Errorf("jana reads %q", got)
		}
		if got := f.boxNames(tom, access.Scope{}); got != "Main" {
			t.Errorf("tom reads %q", got)
		}
		if got := f.boxNames(kim, access.Scope{}); got != "Sales orders, Kim's fax" {
			t.Errorf("kim reads %q", got)
		}
		// fax.view reaches the department's box, not a person's (P107).
		if got := f.boxNames(0, access.Scope{IDs: []int64{f.sales}}); got != "Sales orders" {
			t.Errorf("fax.view in Sales sees %q", got)
		}

		// The name follows the person and the department.
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE accounts SET first_name = 'Jana', last_name = 'Becker' WHERE id = ?`, jana)
			return err
		})
		d, _, _ := access.GetDepartment(f.ctx, db, f.main)
		d.Name = "Fernhill IT"
		f.tx(func(tx *store.Tx) error { return access.UpdateDepartment(f.ctx, tx, d) })
		if got := f.boxNames(jana, access.Scope{}); got != "Fernhill IT, Jana Becker" {
			t.Errorf("after the renames jana reads %q", got)
		}
		// A name of its own stays; an empty one follows again.
		own = f.ownBox(janaExt)
		own.Rename("Jana's fax")
		f.tx(func(tx *store.Tx) error { return UpdateBox(f.ctx, tx, own, f.now) })
		if got := f.ownBox(janaExt).Name; got != "Jana's fax" {
			t.Errorf("a name of its own: %q", got)
		}
		own = f.ownBox(janaExt)
		own.Header = "Fernhill IT"
		f.tx(func(tx *store.Tx) error { return UpdateBox(f.ctx, tx, own, f.now) })
		if got := f.ownBox(janaExt).Name; got != "Jana's fax" {
			t.Errorf("a change of the header renamed the box to %q", got)
		}
		own = f.ownBox(janaExt)
		own.Rename("")
		f.tx(func(tx *store.Tx) error { return UpdateBox(f.ctx, tx, own, f.now) })
		if got := f.ownBox(janaExt).Name; got != "Jana Becker" {
			t.Errorf("an empty name: %q", got)
		}
		// A box made by hand needs a name.
		err := db.InTx(f.ctx, func(tx *store.Tx) error {
			_, err := CreateBox(f.ctx, tx, Box{DepartmentID: f.main, Kind: KindShared}, f.now)
			return err
		})
		if !errors.Is(err, ErrBoxInvalid) {
			t.Errorf("a box without a name: %v", err)
		}

		// An automatic box is not given to anyone else.
		for name, change := range map[string]func(b *Box){
			"kind":       func(b *Box) { b.Kind = KindShared },
			"department": func(b *Box) { b.DepartmentID = f.sales },
			"extension":  func(b *Box) { b.ExtensionID = &lobby },
		} {
			b := f.ownBox(janaExt)
			change(&b)
			err := db.InTx(f.ctx, func(tx *store.Tx) error { return UpdateBox(f.ctx, tx, b, f.now) })
			if !errors.Is(err, ErrBoxAutomatic) {
				t.Errorf("changing the %s of jana's box: %v", name, err)
			}
		}

		// Jana moves to Sales: her box and its faxes go along.
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `INSERT INTO faxes (box_id, department_id, direction, status, created_at) VALUES (?, ?, 'in', 'received', ?)`,
				own.ID, f.main, store.TimeValue(f.now))
			return err
		})
		x, err := calling.GetExtension(f.ctx, db, janaExt)
		if err != nil {
			t.Fatal(err)
		}
		x.DepartmentID = f.sales
		f.tx(func(tx *store.Tx) error {
			if _, err := tx.Exec(f.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`, jana, f.sales, store.TimeValue(f.now)); err != nil {
				return err
			}
			_, err := f.calls.UpdateExtension(f.ctx, tx, x)
			return err
		})
		if !f.ensure() {
			t.Fatal("the move was not followed")
		}
		if b := f.ownBox(janaExt); b.DepartmentID != f.sales {
			t.Errorf("jana's box stayed in %d", b.DepartmentID)
		}
		if n := f.count(`SELECT COUNT(*) FROM faxes WHERE box_id = ? AND department_id = ?`, own.ID, f.sales); n != 1 {
			t.Errorf("%d faxes followed the box", n)
		}
	})
}

// personBox is a person's automatic box.
func (f *fixture) personBox(account int64) Box {
	f.t.Helper()
	var id int64
	if err := f.db.QueryRow(f.ctx, `SELECT id FROM fax_boxes WHERE automatic = 1 AND kind = 'user' AND account_id = ?`, account).Scan(&id); err != nil {
		f.t.Fatalf("the box of account %d: %v", account, err)
	}
	b, err := GetBox(f.ctx, f.db, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return b
}

// giveExtension links an extension to an account, or to nobody with 0.
func (f *fixture) giveExtension(ext, account int64) {
	f.t.Helper()
	x, err := calling.GetExtension(f.ctx, f.db, ext)
	if err != nil {
		f.t.Fatal(err)
	}
	x.AccountID = nil
	if account != 0 {
		x.AccountID = &account
	}
	f.tx(func(tx *store.Tx) error { _, err := f.calls.UpdateExtension(f.ctx, tx, x); return err })
}

func (f *fixture) receivedFax(box Box) int64 {
	f.t.Helper()
	var id int64
	f.tx(func(tx *store.Tx) error {
		var err error
		id, err = tx.Insert(f.ctx, `INSERT INTO faxes (box_id, department_id, direction, status, created_at) VALUES (?, ?, 'in', 'received', ?)`,
			box.ID, box.DepartmentID, store.TimeValue(f.now))
		return err
	})
	return id
}

// A person's box belongs to the person, not to the extension (decision
// P108): the next person on an extension starts with an empty box of
// their own and never sees the previous person's faxes; the previous
// person keeps theirs without an extension (they read, they cannot send)
// and has it back as theirs with another extension; deleting the
// extension deletes no fax.
func TestAPersonsBoxBelongsToThePerson(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		WatchNumbers(f.calls)
		jana := f.account("jana", "jana@fernhill.example", f.main)
		kim := f.account("kim", "kim@fernhill.example", f.main)
		ext := f.extension("201", f.main, jana)
		f.ensure()
		janas := f.personBox(jana)
		fax := f.receivedFax(janas)

		// The extension goes to kim.
		f.giveExtension(ext, kim)
		f.ensure()
		kims := f.personBox(kim)
		if kims.ID == janas.ID {
			t.Fatal("kim got jana's box with the extension")
		}
		if list, _, _ := ListFaxes(f.ctx, db, FaxFilter{AccountID: kim}, 10, 0); len(list) != 0 {
			t.Errorf("kim sees %d faxes of jana's", len(list))
		}
		if ok, _ := Reads(f.ctx, db, kim, janas); ok {
			t.Error("kim reads jana's box")
		}
		if b, err := OwnBox(f.ctx, db, kim); err != nil || b.ID != kims.ID || b.Unread != 0 {
			t.Errorf("kim's own box %+v %v", b, err)
		}
		// Jana keeps her box and its fax without an extension, reads it and
		// cannot send from it.
		if list, _, _ := ListFaxes(f.ctx, db, FaxFilter{AccountID: jana}, 10, 0); len(list) != 1 || list[0].ID != fax {
			t.Errorf("jana sees %+v", list)
		}
		own, err := OwnBox(f.ctx, db, jana)
		if err != nil || own.ID != janas.ID || own.ExtensionID != nil || own.UserID == nil || *own.UserID != jana {
			t.Fatalf("jana's own box without an extension %+v %v", own, err)
		}
		if _, err := f.submit(jana, own, "03023125950", pngUpload(t), false); !errors.Is(err, ErrNoExtension) {
			t.Errorf("jana sends without an extension: %v", err)
		}

		// With another extension the box is hers again, and no second one
		// is made.
		other := f.extension("202", f.main, jana)
		f.ensure()
		if n := f.count(`SELECT COUNT(*) FROM fax_boxes WHERE kind = 'user' AND account_id = ?`, jana); n != 1 {
			t.Errorf("jana has %d boxes", n)
		}
		if b, _ := OwnBox(f.ctx, db, jana); b.ID != janas.ID || b.ExtensionID == nil || *b.ExtensionID != other {
			t.Errorf("jana's box with her new extension %+v", b)
		}
		if _, err := f.submit(jana, own, "03023125950", pngUpload(t), false); err != nil {
			t.Errorf("jana sends with her new extension: %v", err)
		}

		// Deleting the extension alone deletes no fax.
		f.tx(func(tx *store.Tx) error { _, err := f.calls.DeleteExtension(f.ctx, tx, other); return err })
		f.s.sweep(f.ctx)
		if n := f.count(`SELECT COUNT(*) FROM faxes WHERE box_id = ?`, janas.ID); n != 2 {
			t.Errorf("%d faxes left in jana's box after her extension went", n)
		}

		// The account goes, and the box with its faxes.
		f.tx(func(tx *store.Tx) error { return lifecycle.Delete(f.ctx, tx, signinproof.ForTest(), jana) })
		if n := f.count(`SELECT COUNT(*) FROM fax_boxes WHERE id = ?`, janas.ID); n != 0 {
			t.Error("the box of a deleted account stayed")
		}
		if n := f.count(`SELECT COUNT(*) FROM faxes WHERE box_id = ?`, janas.ID); n != 0 {
			t.Error("its faxes stayed")
		}
		if f.audits("fax_box.deleted") != 1 {
			t.Error("no audit entry for the deleted box")
		}
	})
}

// A number that takes faxes into the own box of the person it leads to
// takes them into the next person's box once the extension changes hands;
// a box an admin chose stays; a fax being received lands where it
// started; when the person is deleted the number goes on into the
// department's box.
func TestANumberFollowsThePersonItLeadsTo(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		WatchNumbers(f.calls)
		jana := f.account("jana", "jana@fernhill.example", f.main)
		kim := f.account("kim", "kim@fernhill.example", f.main)
		ext := f.extension("201", f.main, jana)
		f.ensure()
		janas := f.personBox(jana)
		toJana := &calling.Destination{Kind: calling.KindExtension, ID: idText(ext)}
		picked := f.did("+493023125021", f.main, toJana)
		chosen := f.did("+493023125022", f.main, toJana)
		f.tx(func(tx *store.Tx) error {
			if err := PickDetection(f.ctx, tx, picked, janas, f.now); err != nil {
				return err
			}
			return SetDetection(f.ctx, tx, chosen, janas, f.now)
		})
		box := func(d calling.DID) int64 {
			t.Helper()
			x, found, err := GetDetection(f.ctx, db, d.ID)
			if err != nil || !found {
				t.Fatalf("%s: %v %v", d.Number, found, err)
			}
			return x.BoxID
		}
		// A fax starts arriving into jana's box.
		if err := f.s.Reload(f.ctx); err != nil {
			t.Fatal(err)
		}
		token := newToken()
		f.s.enqueue(job{kind: jobStart, token: token, boxID: janas.ID, from: "+493023125950", callID: "c1", at: f.now})
		f.s.RunOnce(f.ctx)

		f.giveExtension(ext, kim)
		f.ensure()
		kims := f.personBox(kim)
		if got := box(picked); got != kims.ID {
			t.Errorf("the number kim's extension leads to takes faxes into box %d, want kim's %d", got, kims.ID)
		}
		if got := box(chosen); got != janas.ID {
			t.Errorf("the box an admin chose moved to %d", got)
		}
		if err := os.WriteFile(f.s.spoolFile(token), faxTIFF(t, 1), 0o640); err != nil {
			t.Fatal(err)
		}
		f.s.enqueue(job{kind: jobReceived, token: token, result: engine.FaxResult{CallID: "c1", Success: true, Status: "SUCCESS", Pages: 1,
			Outcome: engine.OutcomeAnswered}})
		f.s.RunOnce(f.ctx)
		if n := f.count(`SELECT COUNT(*) FROM faxes WHERE box_id = ? AND status = 'received'`, janas.ID); n != 1 {
			t.Errorf("the fax being received landed elsewhere: %d in jana's box", n)
		}

		// Kim is deleted: the number takes faxes into the department's box.
		f.tx(func(tx *store.Tx) error { return lifecycle.Delete(f.ctx, tx, signinproof.ForTest(), kim) })
		dept, err := departmentBox(f.ctx, db, f.main)
		if err != nil {
			t.Fatal(err)
		}
		if got := box(picked); got != dept.ID {
			t.Errorf("after kim went the number takes faxes into box %d, want the department's %d", got, dept.ID)
		}
	})
}

// A fax in the queue of a person who lost their extension stays home
// (no_extension); one of a person who only changed extension goes out
// with the new one.
func TestAQueuedFaxOfAPersonWhoChangedExtension(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana := f.account("jana", "jana@fernhill.example", f.main)
		ext := f.extension("201", f.main, jana)
		f.ensure()
		own := f.personBox(jana)
		x, err := f.submit(jana, own, "03023125950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		f.giveExtension(ext, 0)
		snd := &fakeSender{}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		f.s.RunOnce(f.ctx)
		if got, _ := GetFax(f.ctx, db, x.ID); len(snd.reqs) != 0 || got.Error != "no_extension" {
			t.Fatalf("a fax of a person without an extension: %d calls, %s %s", len(snd.reqs), got.Status, got.Error)
		}
		f.giveExtension(ext, jana)
		y, err := f.submit(jana, own, "03023125950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		f.giveExtension(ext, 0)
		other := f.extension("202", f.main, jana)
		f.s.RunOnce(f.ctx)
		if len(snd.reqs) != 1 || snd.reqs[0].ExtensionID != idText(other) {
			t.Fatalf("a fax of a person who changed extension: %+v", snd.reqs)
		}
		if got, _ := GetFax(f.ctx, db, y.ID); got.Status != StatusSending {
			t.Errorf("status %s", got.Status)
		}
	})
}

// A department's box goes with the department, which an automatic box
// does not keep from being deleted.
func TestADepartmentsBoxGoesWithIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		var dept int64
		f.tx(func(tx *store.Tx) error {
			var err error
			dept, err = access.CreateDepartment(f.ctx, tx, access.Department{Name: "Projects"})
			return err
		})
		f.ensure()
		var box int64
		if err := db.QueryRow(f.ctx, `SELECT id FROM fax_boxes WHERE automatic = 1 AND department_id = ?`, dept).Scan(&box); err != nil {
			t.Fatalf("the department's box: %v", err)
		}
		// While its box holds a fax the department is not empty: deleting
		// a department needs no fax permission and deletes no fax.
		b, err := GetBox(f.ctx, db, box)
		if err != nil {
			t.Fatal(err)
		}
		fx := f.receivedFax(b)
		err = db.InTx(f.ctx, func(tx *store.Tx) error { return access.DeleteDepartment(f.ctx, tx, dept) })
		if !errors.Is(err, access.ErrDepartmentHasFaxes) {
			t.Fatalf("deleting a department whose box holds a fax: %v", err)
		}
		if n := f.count(`SELECT COUNT(*) FROM faxes WHERE id = ?`, fx); n != 1 {
			t.Fatal("the department's fax went")
		}
		f.tx(func(tx *store.Tx) error { _, err := DeleteFax(f.ctx, tx, fx); return err })
		f.tx(func(tx *store.Tx) error { return access.DeleteDepartment(f.ctx, tx, dept) })
		if n := f.count(`SELECT COUNT(*) FROM fax_boxes WHERE id = ?`, box); n != 0 {
			t.Error("the department's box stayed")
		}
	})
}

// The setting detect_new_numbers decides whether a number entered from
// now on listens for fax machines, and into which box: a number that
// leads straight to a person into their own box, any other into its
// department's. Numbers entered before are never touched.
func TestNewNumbersListenAsTheSettingSays(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		WatchNumbers(f.calls)
		jana := f.account("jana", "jana@fernhill.example", f.main)
		janaExt := f.extension("201", f.main, jana)
		lobby := f.extension("202", f.main, 0)
		var trunk int64
		f.tx(func(tx *store.Tx) error {
			var err error
			trunk, err = f.calls.CreateTrunk(f.ctx, tx, calling.Trunk{Name: "Carrier", TemplateID: calling.GenericTemplate, Transport: "udp", Enabled: true, Inbound: true,
				Settings: calling.GenericSettings{Mode: "address", Host: "198.51.100.7"}}, "")
			return err
		})
		number := 100
		enter := func(dest *calling.Destination, dept int64) calling.DID {
			t.Helper()
			number++
			var id int64
			f.tx(func(tx *store.Tx) error {
				var err error
				id, err = f.calls.CreateDID(f.ctx, tx, calling.DID{Number: "+4930231255" + idText(int64(number))[1:], TrunkID: trunk, DepartmentID: dept, Destination: dest})
				return err
			})
			d, err := calling.GetDID(f.ctx, db, id)
			if err != nil {
				t.Fatal(err)
			}
			return d
		}
		listensInto := func(d calling.DID) string {
			t.Helper()
			x, found, err := GetDetection(f.ctx, db, d.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !found {
				return ""
			}
			return x.BoxName
		}
		toJana := &calling.Destination{Kind: calling.KindExtension, ID: idText(janaExt)}
		toLobby := &calling.Destination{Kind: calling.KindExtension, ID: idText(lobby)}
		setTo := func(v string) {
			t.Helper()
			set, err := LoadSettings(f.ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			set.DetectNewNumbers = v
			if err := SaveSettings(f.ctx, db, set, f.now); err != nil {
				t.Fatal(err)
			}
		}
		if set, _ := LoadSettings(f.ctx, db); set.DetectNewNumbers != DetectAll {
			t.Fatalf("a new server's setting is %q", set.DetectNewNumbers)
		}
		direct, main, sales := enter(toJana, f.main), enter(nil, f.main), enter(nil, f.sales)
		if got := listensInto(direct); got != "jana" {
			t.Errorf("a number to jana listens into %q", got)
		}
		if got := listensInto(main); got != "Main" {
			t.Errorf("a number without a destination listens into %q", got)
		}
		if got := listensInto(sales); got != "Sales" {
			t.Errorf("a number of Sales listens into %q", got)
		}
		if f.audits("fax_detection.set") != 3 {
			t.Errorf("%d audit entries", f.audits("fax_detection.set"))
		}

		setTo(DetectDirect)
		if got := listensInto(enter(toJana, f.main)); got != "jana" {
			t.Errorf("direct: a number to jana listens into %q", got)
		}
		if got := listensInto(enter(nil, f.main)); got != "" {
			t.Errorf("direct: a number to nobody listens into %q", got)
		}
		if got := listensInto(enter(toLobby, f.main)); got != "" {
			t.Errorf("direct: a number to a phone without a person listens into %q", got)
		}

		setTo(DetectOff)
		if got := listensInto(enter(toJana, f.main)); got != "" {
			t.Errorf("off: a number to jana listens into %q", got)
		}
		// The numbers entered before keep what they had, and one turned
		// off stays off.
		f.tx(func(tx *store.Tx) error { _, err := DeleteDetection(f.ctx, tx, main.ID); return err })
		setTo(DetectAll)
		for _, d := range []calling.DID{direct, sales} {
			if listensInto(d) == "" {
				t.Errorf("%s stopped listening", d.Number)
			}
		}
		if got := listensInto(main); got != "" {
			t.Errorf("a number turned off listens again into %q", got)
		}
		if b, err := DetectionBox(f.ctx, db, direct); err != nil || b.Name != "jana" {
			t.Errorf("the box picked for jana's number: %+v %v", b, err)
		}
	})
}
