package store_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Migration 0102 moves the devices of provisioned phones and their DECT
// handsets to the transport provisioning gave the phones (#436): TLS unless
// an admin saved another. Other devices keep theirs.
func TestMigration0102MovesPhoneDevicesToTheirPhonesTransport(t *testing.T) {
	for _, tc := range []struct{ saved, want string }{{"", "tls"}, {`{"base_url":"","transport":"tcp"}`, "tcp"}} {
		storetest.Each(t, func(t *testing.T, db *store.DB) {
			ctx := context.Background()
			all, err := store.Migrations(db.Dialect())
			if err != nil {
				t.Fatal(err)
			}
			idx := slices.IndexFunc(all, func(m store.Migration) bool { return m.Version == 102 })
			if idx < 0 {
				t.Fatalf("0102 not found in %s migrations", db.Dialect())
			}
			if _, err := db.MigrateWith(ctx, all[:idx]); err != nil {
				t.Fatal(err)
			}
			devices := map[string]int64{}
			if err := db.InTx(ctx, func(tx *store.Tx) error {
				now := store.TimeValue(time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC))
				dept, err := tx.Insert(ctx, `INSERT INTO departments (name, published, created_at, updated_at) VALUES ('Main 0102', 1, ?, ?)`, now, now)
				if err != nil {
					return err
				}
				ext, err := tx.Insert(ctx, `INSERT INTO extensions (number, department_id, name, created_at, updated_at) VALUES ('201', ?, 'Anna', ?, ?)`, dept, now, now)
				if err != nil {
					return err
				}
				for _, d := range []struct{ name, kind, transport string }{
					{"phone", "desk_phone", "udp"}, {"handset", "desk_phone", "udp"}, {"softphone", "sip", "udp"}, {"web", "web", "ws"},
				} {
					if devices[d.name], err = tx.Insert(ctx, `INSERT INTO devices (extension_id, name, kind, transport, sip_password, created_at, updated_at)
						VALUES (?, ?, ?, ?, 'sealed', ?, ?)`, ext, d.name, d.kind, d.transport, now, now); err != nil {
						return err
					}
				}
				phone, err := tx.Insert(ctx, `INSERT INTO phones (mac, model, device_id, created_at, updated_at) VALUES ('000413aabb01', 'snom-m300', ?, ?, ?)`,
					devices["phone"], now, now)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO phone_handsets (phone_id, slot, device_id) VALUES (?, 2, ?)`, phone, devices["handset"]); err != nil {
					return err
				}
				if tc.saved != "" {
					_, err = tx.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES ('provisioning.settings', ?, ?)`, tc.saved, now)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := db.MigrateWith(ctx, all[:idx+1]); err != nil {
				t.Fatal(err)
			}
			for name, want := range map[string]string{"phone": tc.want, "handset": tc.want, "softphone": "udp", "web": "ws"} {
				var got string
				if err := db.QueryRow(ctx, `SELECT transport FROM devices WHERE id = ?`, devices[name]).Scan(&got); err != nil {
					t.Fatal(err)
				}
				if got != want {
					t.Errorf("saved %q: the %s device is on %s after 0102, want %s", tc.saved, name, got, want)
				}
			}
		})
	}
}
