package mobilepush

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/relay/protocol"
)

// A call that comes in at the moment the device is switched on again wakes its
// app: the active devices are read before the kept ones, and it is in neither.
func TestACallWakesADeviceSwitchedOnMeanwhile(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		now, later := store.TimeValue(time.Now()), store.TimeValue(time.Now().Add(time.Hour))
		insert := func(query string, args ...any) int64 {
			t.Helper()
			id, err := db.Insert(ctx, query, args...)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		exec := func(query string, args ...any) {
			t.Helper()
			if _, err := db.Exec(ctx, query, args...); err != nil {
				t.Fatal(err)
			}
		}
		account := insert(`INSERT INTO accounts (username, created_at, updated_at) VALUES ('vera', ?, ?)`, now, now)
		session := insert(`INSERT INTO sessions (token_hash, account_id, created_at, last_seen_at, expires_at) VALUES ('x', ?, ?, ?, ?)`, account, now, now, later)
		ext := insert(`INSERT INTO extensions (number, department_id, account_id, name, created_at, updated_at) VALUES ('231', 1, ?, 'Vera', ?, ?)`, account, now, now)
		device := insert(`INSERT INTO devices (extension_id, name, kind, sip_password, created_at, updated_at) VALUES (?, 'Phone', 'app', '', ?, ?)`, ext, now, now)
		exec(`INSERT INTO mobile_push_devices (device_id, session_id, credential_hash) VALUES (?, ?, 'c')`, device, session)
		exec(`INSERT INTO mobile_push_tokens (device_id, platform, kind, app_version, app_id, sealed_token, token_hash) VALUES (?, 'android', 'alert', '1.0', 'org.neopbx.app', 'sealed', 'hash')`, device)

		s := &Service{db: db, now: time.Now}
		id := strconv.FormatInt(device, 10)
		kept := map[string]json.RawMessage{id: s.KeptFor(ctx, id)}
		for _, kind := range []protocol.Kind{protocol.IncomingCall, protocol.EndedElsewhere} {
			exec(`UPDATE devices SET enabled = 0 WHERE id = ?`, device)
			read := func() map[string]json.RawMessage {
				exec(`UPDATE devices SET enabled = 1 WHERE id = ?`, device)
				return kept
			}
			s.kept.Store(&read)
			got, err := s.tokens(ctx, "p.device_id", []any{device}, kind)
			if err != nil || len(got) != 1 || got[0].device != device || got[0].kept != nil {
				t.Errorf("%s: tokens %+v, %v, want the one of the device", kind, got, err)
			}
		}
	})
}
