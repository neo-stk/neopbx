package console

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// After a restart of Asterisk the home page counts the phones that were registered
// and are not back, names them after some minutes, and is quiet once they are. A
// browser that was closed is no phone (#3149).
func TestTheHomePageCountsThePhonesThatAreNotBack(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		dir := t.TempDir()
		src := &controlSource{dir: dir}
		ast := fake.New(intclock.Real(), fake.Options{})
		svc, err := pbx.New(pbx.Options{ConfigDir: filepath.Join(dir, "asterisk"), Source: src, Link: controlLink{ast}})
		if err != nil {
			t.Fatal(err)
		}
		var later atomic.Int64
		s := newServerWith(t, db, nil, func(o *Options) {
			o.PBX = svc
			o.Now = func() time.Time { return time.Now().Add(time.Duration(later.Load())) }
		})
		owner := s.setup()
		main := defaultDepartment(t, owner)
		phones := map[string]*fake.Phone{}
		for _, x := range []struct{ number, name, kind string }{{"201", "Uma Berg", "desk_phone"}, {"202", "Bob Lind", "sip"}, {"203", "Ida Holm", "desk_phone"}, {"204", "Per Dahl", "web"}} {
			ext := owner.do("POST", "/api/extensions", map[string]any{"number": x.number, "name": x.name, "department_id": main}).want(t, 201, "extension").data()["id"].(string)
			var id string
			if err := db.QueryRow(t.Context(), `INSERT INTO devices (extension_id, name, kind, sip_password, created_at, updated_at) VALUES (?, ?, ?, '', '', '') RETURNING CAST(id AS TEXT)`,
				ext, x.name, x.kind).Scan(&id); err != nil {
				t.Fatal(err)
			}
			src.users = append(src.users, engine.Extension{ID: ext, Number: x.number, Name: x.name})
			src.devices = append(src.devices, engine.Device{ID: id, ExtensionID: ext})
			phones[x.number] = ast.AddPhone("dev-"+id, asterisk.Party{Number: x.number}, fake.Behaviour{})
		}
		phones["203"].SetOnline(false) // off before
		svc.Start(context.Background())
		t.Cleanup(svc.Stop)
		if _, err := svc.Apply(context.Background()); err != nil {
			t.Fatal(err)
		}
		registered := func(n int) {
			t.Helper()
			deadline := time.Now().Add(10 * time.Second)
			for !svc.Connected() || !svc.DevicesKnown() || len(svc.OnlineDevices()) != n {
				if time.Now().After(deadline) {
					t.Fatalf("registered: %v, want %d", svc.OnlineDevices(), n)
				}
				time.Sleep(5 * time.Millisecond)
			}
		}
		item := func() map[string]any {
			t.Helper()
			return homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())[overview.AttentionPhonesAway]
		}
		registered(3)
		if got := item(); got != nil {
			t.Errorf("before a restart: %v", got)
		}
		// controlLink's Asterisk has a new start time at each connect
		ast.Disconnect()
		for _, n := range []string{"201", "202", "204"} {
			phones[n].SetOnline(false)
		}
		ast.Reconnect()
		registered(0)
		if got := item(); got == nil || got["count"] != float64(2) || got["details"].(map[string]any)["names"] != nil {
			t.Errorf("right after the restart: %v", got)
		}
		phones["201"].SetOnline(true)
		registered(1)
		later.Store(int64(6 * time.Minute))
		if got := item(); got == nil || got["count"] != float64(1) || got["details"].(map[string]any)["names"] != "202 Bob Lind" {
			t.Errorf("one not back after some minutes: %v", got)
		}
		phones["202"].SetOnline(true)
		registered(2)
		if got := item(); got != nil {
			t.Errorf("all are back: %v", got)
		}
	})
}
