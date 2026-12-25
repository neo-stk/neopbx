package console

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/doors"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// Who sets a door up: door.edit in the door's department. The code and
// the camera's password are never answered, a reader without the right to
// change the door sees no camera address, and people the reader may not see
// are counted and kept.
func TestADoorIsItsDepartmentsAndKeepsItsSecrets(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := owner.do("POST", "/api/departments", map[string]any{"name": "Sales", "number_range_start": "300", "number_range_end": "399"}).want(t, 201, "sales").data()["id"].(string)
		ext := func(number, dept, account string) string {
			in := map[string]any{"number": number, "name": "Extension " + number, "department_id": dept}
			if account != "" {
				in["account_id"] = account
			}
			return owner.do("POST", "/api/extensions", in).want(t, 201, "extension "+number).data()["id"].(string)
		}
		uma := s.addUser(owner, "uma", main, "user")
		owner.do("POST", "/api/roles", map[string]any{"key": "porter", "name": "Porter", "base_role": "group_admin",
			"permissions": []string{"extension.view", "door.edit"}}).want(t, 201, "role")
		s.addUser(owner, "gus", main, "porter")
		s.addUser(owner, "sam", sales, "porter")
		door, x201, x301 := ext("211", main, ""), ext("201", main, uma), ext("301", sales, "")
		path := "/api/doors/" + door

		if a := owner.do("PUT", path, map[string]any{"code": "7391"}); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("a door without the password again: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		made := owner.do("PUT", path, map[string]any{"code": "7391", "people": []string{x201, x301},
			"camera_url": "http://192.168.7.20/snap.jpg?token=abc", "camera_user": "viewer", "camera_password": "cam-secret"}).want(t, 200, "door").data()
		if made["has_code"] != true || made["open_key"] != "#" || made["tones"] != "rfc4733" || made["outside"] != false || made["has_camera_password"] != true {
			t.Errorf("made %v", made)
		}
		gus, sam, ulf := s.login("gus", "gus-password", "192.0.2.191"), s.login("sam", "sam-password", "192.0.2.192"), s.login("uma", "uma-password", "192.0.2.193")
		gus.stepUp("gus-password")
		sam.stepUp("sam-password")
		// Another department's admin: the door is not there
		for _, a := range []answer{sam.do("GET", path, nil), sam.do("PUT", path, map[string]any{"code": "1"}), sam.do("DELETE", path, nil)} {
			if a.status != 404 {
				t.Errorf("another department's admin got %d %s", a.status, a.raw)
			}
		}
		if n := len(sam.do("GET", "/api/doors", nil).want(t, 200, "list").items()); n != 0 {
			t.Errorf("another department's admin lists %d doors", n)
		}
		if a := ulf.do("GET", path, nil); a.status != 403 {
			t.Errorf("a person without the permission: %d", a.status)
		}
		// The department's own admin sees one of the two people, and a save
		// keeps the other
		mine := gus.do("GET", path, nil).want(t, 200, "own door").data()
		if len(mine["people"].([]any)) != 1 || mine["other_people"] != 1.0 {
			t.Errorf("people %v, others %v", mine["people"], mine["other_people"])
		}
		if a := gus.do("PUT", path, map[string]any{"people": []string{x301}}); a.status != 400 || a.code() != "door_person_invalid" {
			t.Errorf("listing somebody one may not see: %d %s", a.status, a.raw)
		}
		gus.do("PUT", path, map[string]any{"people": []string{}, "open_key": "5"}).want(t, 200, "own change")
		all := owner.do("GET", path, nil).want(t, 200, "door").data()
		if p := all["people"].([]any); len(p) != 1 || p[0].(map[string]any)["number"] != "301" || all["has_code"] != true || all["open_key"] != "5" {
			t.Errorf("after the department admin's change %v", all)
		}
		// A camera at another address does not get the old one's password
		moved := owner.do("PUT", path, map[string]any{"camera_url": "http://192.168.7.21/snap.jpg"}).want(t, 200, "camera").data()
		if moved["has_camera_password"] != false {
			t.Error("the password went along to another address")
		}
		for _, bad := range []struct {
			body map[string]any
			code string
		}{
			{map[string]any{"code": "12a4"}, "door_code_invalid"}, {map[string]any{"code": "123456789"}, "door_code_invalid"},
			{map[string]any{"open_key": "##"}, "door_key_invalid"}, {map[string]any{"tones": "inband"}, "door_tones_invalid"},
			{map[string]any{"camera_url": "http://127.0.0.1:8088/ari"}, "door_camera_invalid"},
			{map[string]any{"people": []string{door}}, "door_person_invalid"},
		} {
			if a := owner.do("PUT", path, bad.body); a.status != 400 || a.code() != bad.code {
				t.Errorf("%v: %d %s, want %s", bad.body, a.status, a.raw, bad.code)
			}
		}
		if a := owner.do("PUT", "/api/doors/"+x201, map[string]any{"code": "1"}); a.status != 409 || a.code() != "door_has_person" {
			t.Errorf("a person's extension as a door: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", path, nil).want(t, 200, "remove")
		var log strings.Builder
		rows, err := db.Query(context.Background(), `SELECT action, details FROM audit_log ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var a, d string
			_ = rows.Scan(&a, &d)
			log.WriteString(a + " " + d + "\n")
		}
		rows.Close()
		for _, secret := range []string{"7391", "cam-secret", "token=abc"} {
			if strings.Contains(log.String(), secret) || strings.Contains(string(owner.do("GET", "/api/doors", nil).raw), secret) {
				t.Errorf("%s is in the audit log or an answer", secret)
			}
		}
		for _, want := range []string{"door.added ", "door.updated ", "door.removed ", `"people_added":["201","301"]`, `"people_removed":["201"]`, `"opening_changed":true`, `"camera_host":"192.168.7.20"`} {
			if !strings.Contains(log.String(), want) {
				t.Errorf("no %s in the audit log:\n%s", want, log.String())
			}
		}
	})
}

// Changing extensions brings nobody the right to set a door up, or a
// department's manager could list themselves for the front door: every
// route that changes one refuses them, in their own department, another and
// another company, and they see the door without its camera's address. A role
// made before the right existed does not get it with the update.
func TestADoorNeedsARightOfItsOwn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		other := s.department(owner, "Other company")
		// The roles of an older server: everything they could hold then
		for key, base := range map[string]string{"site_lead": "manager", "operator": "system_admin"} {
			var old []string
			for _, p := range auth.Permissions {
				if p.Name != "door.edit" && (base == "system_admin" || !p.System) {
					old = append(old, p.Name)
				}
			}
			owner.do("POST", "/api/roles", map[string]any{"key": key, "name": key, "base_role": base, "permissions": old}).want(t, 201, "role "+key)
		}
		ext := func(number, dept string) string {
			return owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": "Extension " + number, "department_id": dept}).want(t, 201, number).data()["id"].(string)
		}
		door, theirs, plain := ext("211", main), ext("311", other), ext("212", main)
		owner.stepUp(ownerPassword)
		for _, id := range []string{door, theirs} {
			owner.do("PUT", "/api/doors/"+id, map[string]any{"code": "7391", "camera_url": "http://192.168.7.20/snap.jpg", "camera_user": "viewer"}).want(t, 200, "door")
		}
		s.addUser(owner, "mia", main, "manager")
		s.addUser(owner, "gus", main, "group_admin")
		s.addUser(owner, "lea", main, "site_lead")
		op := s.addUser(owner, "ops", main, "user")
		owner.do("PUT", "/api/users/"+op+"/system-role", map[string]any{"role": "operator"}).want(t, 200, "system role")
		adm := s.addUser(owner, "adm", main, "user")
		owner.do("PUT", "/api/users/"+adm+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system role")
		clients := map[string]*client{}
		for i, name := range []string{"mia", "gus", "lea", "ops", "adm"} {
			clients[name] = s.login(name, name+"-password", fmt.Sprintf("192.0.2.%d", 171+i))
			clients[name].stepUp(name + "-password")
		}
		for _, company := range []bool{false, true} {
			owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": company}).want(t, 200, "multi-company mode")
			for _, name := range []string{"mia", "gus", "lea", "ops"} {
				c := clients[name]
				c.do("PATCH", "/api/extensions/"+plain, map[string]any{"name": "Changed by " + name}).want(t, 200, name+" changes extensions")
				for _, id := range []string{door, theirs, plain} {
					for _, a := range []answer{c.do("PUT", "/api/doors/"+id, map[string]any{"people": []string{plain}}), c.do("PUT", "/api/doors/"+id, map[string]any{"code": "1"}), c.do("DELETE", "/api/doors/"+id, nil)} {
						if a.status != 403 || a.code() != "permission_denied" {
							t.Errorf("%s, companies %v: %d %s", name, company, a.status, a.raw)
						}
					}
				}
				if d := c.do("GET", "/api/doors/"+door, nil).want(t, 200, name+" sees the door").data(); d["has_camera"] != true || d["camera_url"] != "" || d["camera_user"] != "" {
					t.Errorf("%s sees the camera's address: %v", name, d)
				}
			}
			clients["adm"].do("PUT", "/api/doors/"+door, map[string]any{"open_key": "5"}).want(t, 200, "the system administrator")
		}
		for _, id := range []string{door, theirs} {
			if d := owner.do("GET", "/api/doors/"+id, nil).want(t, 200, "door").data(); d["has_code"] != true || len(d["people"].([]any)) != 0 {
				t.Errorf("a refused change went through: %v", d)
			}
		}
	})
}

// In multi-company mode a door lists people of its own company alone; one
// listed before the mode came on opens nothing, and a move of either
// extension takes them off.
func TestADoorStaysInItsCompany(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		other := owner.do("POST", "/api/departments", map[string]any{"name": "Other company", "number_range_start": "300", "number_range_end": "399"}).want(t, 201, "company").data()["id"].(string)
		ext := func(number, dept string) string {
			return owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": "Extension " + number, "department_id": dept}).want(t, 201, number).data()["id"].(string)
		}
		door, near, far := ext("211", main), ext("201", main), ext("301", other)
		owner.stepUp(ownerPassword)
		owner.do("PUT", "/api/doors/"+door, map[string]any{"code": "7391", "people": []string{near, far}}).want(t, 200, "door")
		ds := doors.For(s.srv.Deps().Calling)
		may := func(who string) bool { d, _ := ds.Engine(door); return d.People[who] }
		if !may(near) || !may(far) {
			t.Fatal("before multi-company mode not both are listed")
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "multi-company mode")
		ds.Invalidate()
		if !may(near) || may(far) {
			t.Errorf("in multi-company mode: own company %v, other company %v", may(near), may(far))
		}
		if a := owner.do("PUT", "/api/doors/"+door, map[string]any{"people": []string{near, far}}); a.status != 400 || a.code() != "door_person_invalid" {
			t.Errorf("listing another company's extension: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/extensions/"+near, map[string]any{"department_id": other, "number": "302"}).want(t, 200, "move")
		var left int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM door_people WHERE extension_id = ?`, near).Scan(&left); err != nil || left != 0 {
			t.Errorf("after the move the extension is still on %d doors, %v", left, err)
		}
	})
}

// Asterisk's configuration marks the station's devices and no others, with
// either kind of tones, so the failsafe keeps tones from them (#2783).
// Without the doors none is written: it would let the tones through.
func TestTheConfigurationMarksTheDevicesOfADoorStation(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		number := map[string]string{}
		owner.stepUp(ownerPassword)
		for _, n := range []string{"201", "211"} {
			x := owner.do("POST", "/api/extensions", map[string]any{"number": n, "name": "Extension " + n}).want(t, 201, n).data()["id"].(string)
			owner.do("POST", "/api/devices", map[string]any{"extension_id": x, "name": "Phone " + n, "kind": "sip"}).want(t, 201, "device")
			number[n] = x
		}
		calls := s.srv.Deps().Calling
		fill := func(ctx context.Context) (map[string]astconf.Device, error) {
			cfg := astconf.Defaults()
			cfg.System.ARIPassword = "test-only-ari-password"
			m := pbx.Model{Asterisk: cfg}
			if err := calls.Part().Fill(context.Background(), &m); err != nil {
				t.Fatal(err)
			}
			err := doors.For(calls).Part().Fill(ctx, &m)
			out := map[string]astconf.Device{}
			for _, d := range m.Asterisk.Devices {
				out[d.Extension] = d
			}
			return out, err
		}
		for _, tones := range []string{"rfc4733", "info"} {
			owner.do("PUT", "/api/doors/"+number["211"], map[string]any{"code": "7391", "tones": tones}).want(t, 200, "door")
			got, err := fill(context.Background())
			if err != nil || !got["211"].DoorStation || got["201"].DoorStation || (got["211"].DTMF == "info") != (tones == "info") {
				t.Errorf("tones %s: door %+v, phone %+v, %v", tones, got["211"], got["201"], err)
			}
		}
		doors.For(calls).Invalidate()
		gone, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := fill(gone); err == nil {
			t.Error("a configuration is written although the doors cannot be read")
		}
	})
}

// A person on a call with a door opens it and sees its camera, for as long
// as the call lasts; nobody else does, and nothing answers the code.
func TestAPersonOnACallWithADoorOpensItAndSeesItsCamera(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		dir := t.TempDir()
		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		var ds *doors.Store
		svc, err := pbx.New(pbx.Options{ConfigDir: dir, Source: src, Control: &pbxControl{}, Link: controlLink{ast},
			Tune: func(c *engine.Config) {
				c.Doors = func(ext string) (engine.Door, bool) { return ds.Engine(ext) }
				c.DoorOpened = func(o engine.DoorOpening) { ds.Opened(o) }
			}})
		if err != nil {
			t.Fatal(err)
		}
		s := newServerWith(t, db, nil, func(o *Options) { o.PBX = svc })
		ds = doors.For(s.srv.Deps().Calling)
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		uma, vic := s.addUser(owner, "uma", main, "user"), s.addUser(owner, "vic", main, "user")
		ext := func(number, account string) string {
			in := map[string]any{"number": number, "name": "Extension " + number}
			if account != "" {
				in["account_id"] = account
			}
			return owner.do("POST", "/api/extensions", in).want(t, 201, number).data()["id"].(string)
		}
		door, x201, x202 := ext("211", ""), ext("201", uma), ext("202", vic)
		owner.stepUp(ownerPassword)
		dev := func(x string) string {
			return owner.do("POST", "/api/devices", map[string]any{"extension_id": x, "name": "Phone", "kind": "desk_phone"}).want(t, 201, "device").data()["id"].(string)
		}
		station, desk, vics := dev(door), dev(x201), dev(x202)

		var pic bytes.Buffer
		if err := jpeg.Encode(&pic, image.NewGray(image.Rect(0, 0, 8, 6)), nil); err != nil {
			t.Fatal(err)
		}
		cam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(pic.Bytes()) }))
		defer cam.Close()
		owner.do("PUT", "/api/doors/"+door, map[string]any{"code": "7391", "people": []string{x201}}).want(t, 200, "door")
		// The camera stands on the loopback address here, which a save
		// refuses
		if _, err := db.Exec(context.Background(), `UPDATE doors SET camera_url = ?`, cam.URL); err != nil {
			t.Fatal(err)
		}
		ds.AllowCamerasAnywhereForTest()
		ds.Invalidate()

		src.mu.Lock()
		src.users = []engine.Extension{{ID: x201, Number: "201", DepartmentID: main}, {ID: x202, Number: "202", DepartmentID: main}, {ID: door, Number: "211", DepartmentID: main}}
		src.devices = []engine.Device{{ID: desk, ExtensionID: x201}, {ID: vics, ExtensionID: x202}, {ID: station, ExtensionID: door}}
		src.mu.Unlock()
		if _, err := svc.Apply(context.Background()); err != nil {
			t.Fatal(err)
		}
		umasPhone := ast.AddPhone("dev-"+desk, asterisk.Party{Number: "201"}, fake.Behaviour{})
		vicsPhone := ast.AddPhone("dev-"+vics, asterisk.Party{Number: "202"}, fake.Behaviour{})
		bell := ast.AddPhone("dev-"+station, asterisk.Party{Number: "211"}, fake.Behaviour{})
		u, v := s.login("uma", "uma-password", "192.0.2.194"), s.login("vic", "vic-password", "192.0.2.195")

		own := func(c *client) map[string]any {
			items := c.do("GET", "/api/me/calls", nil).want(t, 200, "own calls").items()
			if len(items) != 1 {
				return nil
			}
			return items[0].(map[string]any)
		}
		bell.Dial("201")
		waitFor(t, func() bool { return umasPhone.Ringing() })
		call := own(u)
		id := call["id"].(string)
		if d, _ := call["door"].(map[string]any); d == nil || d["name"] != "Extension 211" || d["can_open"] != false || d["camera"] != true {
			t.Fatalf("while it rings the call's door is %v", call["door"])
		}
		open, picture := "/api/calls/"+id+"/door/open", "/api/calls/"+id+"/door/picture"
		if a := u.do("POST", open, nil); a.status != 409 || a.code() != "call_not_answered" {
			t.Errorf("opening while it rings: %d %s", a.status, a.raw)
		}
		if a := u.do("GET", picture, nil); a.status != 200 || !bytes.Equal(a.raw, pic.Bytes()) {
			t.Errorf("the picture while it rings: %d, %d bytes", a.status, len(a.raw))
		}
		umasPhone.Answer()
		waitFor(t, func() bool { c := own(u); return c != nil && c["door"].(map[string]any)["can_open"] == true })
		// An admin without the right who is signed in as Uma opens nothing
		owner.stepUp(ownerPassword)
		makeClerk(t, s, owner, defaultDepartment(t, owner))
		clerk := s.login("clerk", "clerk-password", "192.0.2.196")
		if _, err := db.Exec(context.Background(), `UPDATE sessions SET impersonating_id = (SELECT id FROM accounts WHERE username = 'uma'), impersonation_reason = 'x',
			impersonation_started_at = ?, impersonation_expires_at = ? WHERE account_id = (SELECT id FROM accounts WHERE username = 'clerk')`,
			store.TimeValue(s.clock.Now()), store.TimeValue(s.clock.Now().Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
		if a := clerk.do("POST", open, nil); a.status != 404 || bell.ReceivedDTMF() != "" {
			t.Errorf("signed in as Uma without the right: %d %s, the station got %q", a.status, a.raw, bell.ReceivedDTMF())
		}
		u.do("POST", open, nil).want(t, 200, "open")
		waitFor(t, func() bool { return bell.ReceivedDTMF() == "7391" })
		if a := u.do("POST", open, nil); a.status != 429 || a.code() != "door_too_fast" {
			t.Errorf("again at once: %d %s", a.status, a.raw)
		}
		// Neither a colleague nor the owner is on the call
		for name, c := range map[string]*client{"vic": v, "the owner": owner} {
			for _, a := range []answer{c.do("POST", open, nil), c.do("GET", picture, nil)} {
				if a.status != 404 {
					t.Errorf("%s got %d %s", name, a.status, a.raw)
				}
			}
		}
		if a := u.do("POST", "/api/calls/"+id+"/dtmf", map[string]any{"digits": "7391"}); a.status != 409 {
			t.Errorf("the code as digits: %d %s", a.status, a.raw)
		}
		umasPhone.HangUp()
		waitFor(t, func() bool { return own(u) == nil })
		if a := u.do("GET", picture, nil); a.status != 404 {
			t.Errorf("the picture after the call: %d", a.status)
		}

		// Vic is on a call with the door and not listed for it
		vicsPhone.Dial("211")
		waitFor(t, func() bool { return bell.Ringing() })
		bell.Answer()
		waitFor(t, func() bool { return vicsPhone.TalksTo(bell) })
		theirs := own(v)
		if theirs["door"] != nil {
			t.Errorf("a person who is not listed is told of the door: %v", theirs["door"])
		}
		for _, a := range []answer{v.do("POST", "/api/calls/"+theirs["id"].(string)+"/door/open", nil), v.do("GET", "/api/calls/"+theirs["id"].(string)+"/door/picture", nil)} {
			if a.status != 404 {
				t.Errorf("not listed: %d %s", a.status, a.raw)
			}
		}
		if got := bell.ReceivedDTMF(); got != "7391" {
			t.Errorf("the station got %q", got)
		}
		// Once listed, the key on Vic's phone opens it, in the same call
		owner.do("PUT", "/api/doors/"+door, map[string]any{"people": []string{x201, x202}}).want(t, 200, "list Vic")
		vicsPhone.SendDTMF("#")
		waitFor(t, func() bool { return strings.Count(bell.ReceivedDTMF(), "7391") == 2 })
		var entries []any
		waitFor(t, func() bool {
			entries = owner.do("GET", "/api/audit-log?action=door.opened", nil).want(t, 200, "audit").items()
			return len(entries) == 2
		})
		log := string(mustJSON(t, map[string]any{"entries": entries}))
		if strings.Contains(log, "7391") || !strings.Contains(log, `"via":"api"`) || !strings.Contains(log, `"via":"key"`) || !strings.Contains(log, id) || !strings.Contains(log, `"extension":"201"`) || !strings.Contains(log, `"extension":"202"`) {
			t.Errorf("audit %s", log)
		}
	})
}

// A camera's certificate can be pinned (#2784): the page takes the one the
// camera shows now without asking it anything, and a camera with another one
// gets no request and so no login, whatever the address. The door says since
// when, to whoever may change it.
func TestADoorCamerasLoginGoesToThePinnedCertificateOnly(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s := newServer(t, db, nil)
		ds := doors.For(s.srv.Deps().Calling)
		ds.AllowCamerasAnywhereForTest()
		ds.UseNetworks(func(context.Context) []string { return []string{"127.0.0.0/8"} })
		owner := s.setup()
		main := defaultDepartment(t, owner)
		ext := func(number, account string) string {
			in := map[string]any{"number": number, "name": "Extension " + number}
			if account != "" {
				in["account_id"] = account
			}
			return owner.do("POST", "/api/extensions", in).want(t, 201, number).data()["id"].(string)
		}
		door, x201 := ext("211", ""), ext("201", s.addUser(owner, "uma", main, "user"))
		owner.do("POST", "/api/roles", map[string]any{"key": "viewer", "name": "Viewer", "base_role": "user",
			"permissions": []string{"extension.view"}}).want(t, 201, "role")
		s.addUser(owner, "vic", main, "viewer")
		vic := s.login("vic", "vic-password", "192.0.2.192")
		path := "/api/doors/" + door

		var pic bytes.Buffer
		if err := jpeg.Encode(&pic, image.NewGray(image.Rect(0, 0, 8, 6)), nil); err != nil {
			t.Fatal(err)
		}
		first, second := cameraCertificate(t), cameraCertificate(t)
		shown, asked := atomic.Pointer[tls.Certificate]{}, atomic.Int32{}
		shown.Store(&first)
		cam := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			asked.Add(1)
			if u, p, _ := r.BasicAuth(); u != "viewer" || p != "cam-secret" {
				w.Header().Set("WWW-Authenticate", `Basic realm="cam"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write(pic.Bytes())
		}))
		cam.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			return &tls.Config{Certificates: []tls.Certificate{*shown.Load()}}, nil
		}}
		cam.Config.ErrorLog = log.New(io.Discard, "", 0)
		cam.StartTLS()
		defer cam.Close()
		sum := func(c tls.Certificate) string { h := sha256.Sum256(c.Certificate[0]); return hex.EncodeToString(h[:]) }

		take := map[string]any{"camera_url": cam.URL + "/snap.jpg?token=abc"}
		if a := owner.do("POST", path+"/camera-certificate", take); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("without the password again: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		if a := vic.do("POST", path+"/camera-certificate", take); a.status != 403 {
			t.Errorf("a reader has the server connect: %d %s", a.status, a.raw)
		}
		owner.do("PUT", path, map[string]any{"people": []string{x201}, "camera_url": "https://192.168.7.20/snap.jpg", "camera_user": "viewer", "camera_password": "cam-secret"}).want(t, 200, "door")
		// It stands on the loopback address here, which a save refuses
		if _, err := db.Exec(ctx, `UPDATE doors SET camera_url = ?`, take["camera_url"]); err != nil {
			t.Fatal(err)
		}
		ds.Invalidate()
		look := func(what string, works bool) {
			t.Helper()
			before := asked.Load()
			// A failure is kept for three seconds, and a person asks three times a
			// second at most: look again until it is gone
			var err error
			for range 12 {
				if _, err = ds.Picture(ctx, door, x201); (err == nil) == works {
					break
				}
				time.Sleep(400 * time.Millisecond)
			}
			if (err == nil) != works {
				t.Fatalf("%s: %v", what, err)
			}
			if n := asked.Load() - before; !works && n != 0 {
				t.Errorf("%s: the camera got %d requests", what, n)
			}
		}
		look("without a pin", true)
		shown.Store(&second)
		time.Sleep(time.Second)
		look("without a pin, another certificate", true)
		shown.Store(&first)

		n := asked.Load()
		got := owner.do("POST", path+"/camera-certificate", take).want(t, 200, "the certificate").data()["camera_certificate"]
		if got != sum(first) || asked.Load() != n {
			t.Errorf("the camera shows %v, want %s, and got %d requests", got, sum(first), asked.Load()-n)
		}
		// As a program writes it
		typed := strings.ToUpper(sum(first)[:2])
		for i := 2; i < 64; i += 2 {
			typed += ":" + strings.ToUpper(sum(first)[i:i+2])
		}
		if d := owner.do("PUT", path, map[string]any{"camera_certificate": typed}).want(t, 200, "pin").data(); d["camera_certificate"] != sum(first) || d["has_camera_password"] != true {
			t.Errorf("pinned: %v", d)
		}
		look("the pinned one", true)
		shown.Store(&second)
		time.Sleep(time.Second)
		look("another one than the pinned", false)
		if d := owner.do("GET", path, nil).want(t, 200, "door").data(); d["camera_changed_at"] == nil {
			t.Error("the door does not say that the certificate changed")
		}
		if d := vic.do("GET", path, nil).want(t, 200, "door").data(); d["camera_changed_at"] != nil || d["camera_certificate"] != "" {
			t.Errorf("a reader sees %v", d)
		}
		if d := owner.do("PUT", path, map[string]any{"camera_certificate": sum(second)}).want(t, 200, "take the new one").data(); d["camera_changed_at"] != nil {
			t.Error("the door still says that the certificate changed")
		}
		look("the new one", true)

		for what, body := range map[string]map[string]any{
			"no SHA-256":     {"camera_certificate": "ab:cd"},
			"without TLS":    {"camera_url": "http://192.168.7.20/snap.jpg", "camera_certificate": sum(second)},
			"letters past f": {"camera_certificate": strings.Repeat("x", 64)},
		} {
			if a := owner.do("PUT", path, body); a.status != 400 || a.code() != "door_camera_certificate_invalid" {
				t.Errorf("%s: %d %s", what, a.status, a.raw)
			}
		}
		if a := owner.do("POST", path+"/camera-certificate", map[string]any{"camera_url": "http://192.168.7.20/snap.jpg"}); a.status != 400 {
			t.Errorf("a certificate without TLS: %d %s", a.status, a.raw)
		}
		// Each one is a connection to an address somebody enters
		for n := 1; ; n++ {
			a := owner.do("POST", path+"/camera-certificate", take)
			if a.status == 429 {
				if a.code() != "door_camera_certificate_rate_limited" || n < 15 {
					t.Errorf("refused after %d: %s", n, a.raw)
				}
				break
			}
			if n > 20 {
				t.Fatal("no limit")
			}
		}
		// Another host is another camera: neither the password nor the pin goes along
		if d := owner.do("PUT", path, map[string]any{"camera_url": "https://192.168.7.21/snap.jpg"}).want(t, 200, "another camera").data(); d["camera_certificate"] != "" || d["has_camera_password"] != false {
			t.Errorf("another camera: %v", d)
		}
	})
}

// cameraCertificate is one a camera signs for itself.
func cameraCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}
