package console

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	intclock "github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The audit entry of a call placed with Call from and Number shown names
// the number and the device (#402, review 78).
func TestAStartedCallRecordsTheChosenNumberAndDevice(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		source := &controlSource{dir: t.TempDir()}
		phones := fake.New(intclock.Real(), fake.Options{})
		service, err := pbx.New(pbx.Options{ConfigDir: source.dir, Source: source, Control: &pbxControl{}, Link: controlLink{phones}})
		if err != nil {
			t.Fatal(err)
		}
		service.Start(t.Context())
		t.Cleanup(service.Stop)
		server := newServerWith(t, db, nil, func(options *Options) { options.PBX = service })
		owner := server.setup()
		department := defaultDepartment(t, owner)
		account := server.addUser(owner, "ben", department, "user")
		id := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": account}).
			want(t, 201, "extension").data()["id"].(string)
		trunk := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
			"settings": map[string]any{"mode": "address", "host": "198.51.100.7"}}).want(t, 201, "trunk").data()["id"].(string)
		owner.do("POST", "/api/dids", map[string]any{"number": "+493023125030", "trunk_id": trunk}).want(t, 201, "did")
		source.mu.Lock()
		source.users = append(source.users, engine.Extension{ID: id, Number: "201", DepartmentID: department})
		source.devices = append(source.devices, engine.Device{ID: "201", ExtensionID: id})
		source.mu.Unlock()
		phones.AddPhone("dev-201", asterisk.Party{Number: "201"}, fake.Behaviour{})
		if _, err := service.Apply(t.Context()); err != nil {
			t.Fatal(err)
		}
		ben := server.login("ben", "ben-password", "192.0.2.75")
		call := ben.do("POST", "/api/calls", map[string]any{"number": "04066969123", "caller_id": "+493023125030", "device_id": "201"}).
			want(t, 201, "start").data()["id"].(string)
		var details string
		deadline := time.Now().Add(5 * time.Second)
		for details == "" && time.Now().Before(deadline) {
			_ = db.QueryRow(context.Background(), `SELECT details FROM audit_log WHERE action = 'call.started' AND target_id = ?`, call).
				Scan(&details)
			if details == "" {
				time.Sleep(20 * time.Millisecond)
			}
		}
		if !strings.Contains(details, `"caller_id":"+493023125030"`) || !strings.Contains(details, `"device_id":"201"`) {
			t.Errorf("audit details %q lack the chosen number or device", details)
		}
	})
}
