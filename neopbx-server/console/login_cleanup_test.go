package console

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

type loginSource struct {
	*pbxSource
	part pbx.Part
}

type heldPublication struct {
	loginSource
	read, resume chan struct{}
	once         sync.Once
}

func (source *heldPublication) Model(ctx context.Context) (pbx.Model, error) {
	model, err := source.loginSource.Model(ctx)
	if err == nil && len(model.LoginChanges) == 1 && model.LoginChanges[0].Phase == "publish" {
		source.once.Do(func() {
			close(source.read)
			select {
			case <-source.resume:
			case <-ctx.Done():
			}
		})
	}
	return model, err
}

func TestSupersededLoginNeverReopensRegistration(t *testing.T) {
	for _, action := range []string{"password", "move"} {
		t.Run(action, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				server := newServerWith(t, db, nil, nil)
				owner := server.setup()
				dept := defaultDepartment(t, owner)
				baseDevice, _ := storeDevice(t, owner, dept, "201")
				target, _ := storeDevice(t, owner, dept, "202")
				base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": baseDevice}).want(t, 201, "base").data()["id"].(string)
				owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": target}).want(t, 200, "handset")
				reset := func() {
					if owner.do("POST", "/api/devices/"+target+"/password", nil).status != 200 {
						t.Fatal("could not reset the device")
					}
				}
				reset()
				dir := t.TempDir()
				source := &heldPublication{loginSource: loginSource{&pbxSource{dir: dir}, server.srv.Deps().Calling.Part()}, read: make(chan struct{}), resume: make(chan struct{})}
				control := &registrationControl{dir: dir, target: astconf.DeviceEndpoint(target), sibling: astconf.DeviceEndpoint(baseDevice), db: db}
				service, err := pbx.New(pbx.Options{ConfigDir: dir, Source: source, Control: control,
					Link: &pbxLink{Fake: fake.New(intclock.Real(), fake.Options{}), out: make(chan asterisk.Event, 16)}})
				if err != nil {
					t.Fatal(err)
				}
				service.Start(t.Context())
				defer service.Stop()
				select {
				case <-source.read:
				case <-time.After(10 * time.Second):
					t.Fatal("no publication reached the source")
				}
				if action == "move" {
					ext := owner.do("GET", "/api/devices/"+target, nil).want(t, 200, "device").data()["extension_id"].(string)
					owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"department_id": server.department(owner, "Support"), "number": "302"}).want(t, 200, "move")
				} else {
					reset()
				}
				close(source.resume)
				if _, err := service.Apply(t.Context()); err != nil {
					t.Fatal("newest login did not converge")
				}
				service.Stop()
				if control.unexpected {
					t.Fatal("a superseded login was enabled before the latest retirement")
				}
				var remaining int
				if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM devices WHERE id = ? AND login_generation = 2 AND login_change = ''`, target).Scan(&remaining); err != nil || remaining != 1 {
					t.Fatal("the second generation was not published")
				}
			})
		})
	}
}

func TestPendingLoginMarksItsPhoneBeforeAdminHome(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newConnectedHomeServer(t, db)
		owner := server.setup()
		dept := defaultDepartment(t, owner)
		primary, _ := storeDevice(t, owner, dept, "201")
		handset, _ := storeDevice(t, owner, dept, "202")
		manual, _ := storeDevice(t, owner, dept, "203")
		storeDevice(t, owner, dept, "204")
		owner.stepUp(ownerPassword)
		base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": primary}).want(t, 201, "base").data()["id"].(string)
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": handset}).want(t, 200, "handset")
		for _, device := range []string{manual, handset} {
			if owner.do("POST", "/api/devices/"+device+"/password", nil).status != 200 {
				t.Fatal("could not reset password")
			}
		}
		checkRows := func(waiting bool) {
			t.Helper()
			rows, total := deskItems(t, owner, "")
			if total != 3 {
				t.Fatal("expected the base and two manual phones")
			}
			for _, row := range rows {
				affected := row["device_id"] == primary || row["device_id"] == manual
				if (row["login_change_pending"] == true) != (waiting && affected) {
					t.Error("incorrect login status in the phones list")
				}
			}
		}
		checkRows(true)
		if _, err := db.Exec(t.Context(), `UPDATE devices SET login_changed_at = ? WHERE login_change <> ''`, store.TimeValue(server.clock.Now())); err != nil {
			t.Fatal(err)
		}
		attention := func() map[string]map[string]any {
			return homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())
		}
		server.clock.Add(5 * time.Minute)
		if attention()[overview.AttentionPhoneLoginPending] != nil {
			t.Error("home warned too soon")
		}
		server.clock.Add(time.Second)
		item := attention()[overview.AttentionPhoneLoginPending]
		if item["count"] != float64(2) || item["href"] != "/admin/settings/network#phone-engine" {
			t.Error("home did not link both pending changes to the phone engine")
		}
		service := server.srv.Deps().PBX
		server.srv.Deps().PBX = nil
		off := attention()
		server.srv.Deps().PBX = service
		if off[overview.AttentionPhoneEngineOff] == nil || off[overview.AttentionPhoneLoginPending] != nil {
			t.Error("the engine notice must replace the login warning")
		}
		source := loginSource{&pbxSource{dir: t.TempDir()}, server.srv.Deps().Calling.Part()}
		for _, phase := range []string{"retire", "publish"} {
			model, err := source.Model(t.Context())
			if err != nil || len(model.LoginChanges) != 2 || model.LoginChanges[0].Phase != phase || model.AdvanceLogins(t.Context(), model.LoginChanges) != nil {
				t.Fatal("could not confirm login changes")
			}
		}
		checkRows(false)
		if attention()[overview.AttentionPhoneLoginPending] != nil {
			t.Error("home kept the warning after publication")
		}
	})
}

func (source loginSource) Model(ctx context.Context) (pbx.Model, error) {
	model, err := source.pbxSource.Model(ctx)
	if err != nil {
		return pbx.Model{}, err
	}
	err = source.part.Fill(ctx, &model)
	return model, err
}

func TestPhoneEngineReportsAnUnfinishedLoginSeparately(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		server := newServerWith(t, db, nil, nil)
		owner := server.setup()
		target, _ := storeDevice(t, owner, defaultDepartment(t, owner), "201")
		dir := t.TempDir()
		source := loginSource{&pbxSource{dir: dir}, server.srv.Deps().Calling.Part()}
		service, err := pbx.New(pbx.Options{ConfigDir: dir, Source: source, Control: &pbxControl{down: true},
			Link: &pbxLink{Fake: fake.New(intclock.Real(), fake.Options{}), out: make(chan asterisk.Event, 16)}})
		if err != nil {
			t.Fatal(err)
		}
		service.Start(t.Context())
		defer service.Stop()
		if _, err := service.Apply(t.Context()); err != nil {
			t.Fatal("initial apply failed")
		}
		if owner.do("POST", "/api/devices/"+target+"/password", nil).status != 200 {
			t.Fatal("could not reset password")
		}
		admin := newPBXServer(t, service).setup()
		response := admin.do("POST", "/api/pbx/apply", nil)
		if response.status != 503 || response.code() != pbx.ErrCodeLoginPending {
			t.Errorf("unexpected apply result: %d", response.status)
		}
		config := admin.do("GET", "/api/pbx/status", nil).want(t, 200, "status").data()["config"].(map[string]any)
		if config["login_changes_pending"] != float64(1) || config["last_error"] != nil || config["revision"] == nil {
			t.Error("missing separate login status for the applied configuration")
		}
	})
}

type registrationControl struct {
	db                   *store.DB
	dir, target, sibling string
	deletes              int
	unexpected           bool
}

func (control *registrationControl) Send(ctx context.Context, command string) error {
	_, err := control.Command(ctx, command)
	return err
}

func (control *registrationControl) Command(ctx context.Context, command string) (string, error) {
	key := control.target + ";@abc"
	switch command {
	case "pjsip show aor " + control.target:
		files, err := os.ReadFile(filepath.Join(control.dir, astconf.FilePJSIPDevices))
		if err != nil {
			return "", err
		}
		if strings.Count(string(files), "max_contacts = 0") == 1 {
			return "max_contacts : 0", nil
		}
		if control.db != nil {
			var retiring int
			if err := control.db.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE login_change = 'retire'`).Scan(&retiring); err != nil || retiring != 0 {
				control.unexpected = true
			}
		}
		return "max_contacts : 1", nil
	case "database show registrar/contact":
		listing := "/registrar/contact/" + control.sibling + ";@def: {}\n"
		if control.deletes == 0 {
			return listing + "/registrar/contact/" + key + ": {}\n2 results found.", nil
		}
		return listing + "1 result found.", nil
	case "database del registrar/contact " + key:
		control.deletes++
		return "Database entry removed.", nil
	}
	if strings.HasPrefix(command, "database del ") || strings.HasPrefix(command, "pjsip show aor ") {
		control.unexpected = true
		return "", errors.New("unexpected device")
	}
	return "", nil
}

func TestRetiredLoginsReachAsteriskAfterRestart(t *testing.T) {
	for _, action := range []string{"password", "phone", "handset", "move"} {
		t.Run(action, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				server := newServerWith(t, db, nil, nil)
				owner := server.setup()
				dept := defaultDepartment(t, owner)
				sibling, _ := storeDevice(t, owner, dept, "201")
				target, _ := storeDevice(t, owner, dept, "202")
				owner.stepUp(ownerPassword)
				ctx := t.Context()
				switch action {
				case "password":
					reset := func() {
						if owner.do("POST", "/api/devices/"+target+"/password", nil).status != 200 {
							t.Fatal("could not reset password")
						}
					}
					reset()
					source := loginSource{&pbxSource{dir: t.TempDir()}, server.srv.Deps().Calling.Part()}
					stale, err := source.Model(ctx)
					if err != nil || len(stale.LoginChanges) != 1 {
						t.Fatal("no first generation")
					}
					reset()
					if stale.AdvanceLogins(ctx, stale.LoginChanges) == nil {
						t.Fatal("first generation acknowledged the second")
					}
				case "phone":
					phone := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005304", "model": "grandstream-grp2602", "device_id": target}).want(t, 201, "desk").data()["id"].(string)
					owner.do("DELETE", "/api/phones/"+phone, nil).want(t, 200, "delete phone")
				case "handset", "move":
					base := owner.do("POST", "/api/phones", map[string]any{"mac": "00005e005302", "model": "grandstream-dp752", "device_id": sibling}).want(t, 201, "base").data()["id"].(string)
					owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": target}).want(t, 200, "add handset")
					if action == "handset" {
						owner.do("DELETE", "/api/phones/"+base+"/handsets/2", nil).want(t, 200, "remove handset")
					} else {
						ext := owner.do("GET", "/api/devices/"+target, nil).want(t, 200, "device").data()["extension_id"].(string)
						owner.do("PATCH", "/api/extensions/"+ext, map[string]any{"department_id": server.department(owner, "Support"), "number": "302"}).want(t, 200, "move")
					}
				}
				again := newServerWith(t, db, nil, nil)
				dir := t.TempDir()
				source := loginSource{&pbxSource{dir: dir}, again.srv.Deps().Calling.Part()}
				control := &registrationControl{dir: dir, target: astconf.DeviceEndpoint(target), sibling: astconf.DeviceEndpoint(sibling)}
				service, err := pbx.New(pbx.Options{ConfigDir: dir, Source: source, Control: control,
					Link: &pbxLink{Fake: fake.New(intclock.Real(), fake.Options{}), out: make(chan asterisk.Event, 16)}})
				if err != nil {
					t.Fatal(err)
				}
				service.Start(ctx)
				_, err = service.Apply(ctx)
				service.Stop()
				if err != nil || control.unexpected || control.deletes != 1 {
					t.Fatalf("expected only the retired contact to go: %d deletes, other device %t, apply failed %t", control.deletes, control.unexpected, err != nil)
				}
				var pending int
				if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE login_change <> ''`).Scan(&pending); err != nil || pending != 0 {
					t.Error("login completion was not persisted")
				}
			})
		})
	}
}
