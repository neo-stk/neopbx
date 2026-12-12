package store_test

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
)

// f0 is when the test writes its rows.
var f0 = time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)

// The migration of an install from before gives every person and
// department their box, changes no box, number or detection that was
// there, and keeps numbers entered after the update from listening;
// a new server lets them listen.
func TestMigration0063KeepsWhatAnInstallHas(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(all, func(m store.Migration) bool { return m.Version == 63 })
		if at < 0 {
			t.Fatal("migration 0063 not found")
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(f0)
		exec := func(q string, args ...any) int64 {
			t.Helper()
			id, err := db.Insert(ctx, q, args...)
			if err != nil {
				t.Fatalf("%s: %v", q, err)
			}
			return id
		}
		var main int64
		if err := db.QueryRow(ctx, `SELECT id FROM departments WHERE is_default = 1`).Scan(&main); err != nil {
			t.Fatal(err)
		}
		jana := exec(`INSERT INTO accounts (username, created_at, updated_at) VALUES ('jana', ?, ?)`, now, now)
		kim := exec(`INSERT INTO accounts (username, created_at, updated_at) VALUES ('kim', ?, ?)`, now, now)
		janaExt := exec(`INSERT INTO extensions (number, department_id, account_id, name, created_at, updated_at) VALUES ('201', ?, ?, 'Jana', ?, ?)`, main, jana, now, now)
		kimExt := exec(`INSERT INTO extensions (number, department_id, account_id, name, created_at, updated_at) VALUES ('202', ?, ?, 'Kim', ?, ?)`, main, kim, now, now)
		kimsOwn := exec(`INSERT INTO fax_boxes (department_id, name, kind, extension_id, fax_number, created_at, updated_at) VALUES (?, 'Kim', 'user', ?, '+493023125020', ?, ?)`,
			main, kimExt, now, now)
		trunk := exec(`INSERT INTO trunks (name, template_id, created_at, updated_at) VALUES ('Carrier', 'generic', ?, ?)`, now, now)
		did := exec(`INSERT INTO dids (number, trunk_id, department_id, destination_kind, destination_id, created_at, updated_at) VALUES ('+493023125020', ?, ?, 'extension', ?, ?, ?)`,
			trunk, main, strconv.FormatInt(kimExt, 10), now, now)
		if _, err := db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES ('fax.settings', '{"ecm":false,"min_rate_bps":2400,"max_rate_bps":9600,"t38":true,"adapter_t38":true,"resolution":"fine","retention_days":30,"max_upload_bytes":20000000,"max_pages":50,"attempts":3,"retry_minutes":5,"detect_seconds":5,"cover_template":""}', ?)`, now); err != nil {
			t.Fatal(err)
		}
		var before string
		if err := db.QueryRow(ctx, `SELECT name || fax_number || CAST(updated_at AS TEXT) FROM fax_boxes WHERE id = ?`, kimsOwn).Scan(&before); err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatalf("migrate 0063: %v", err)
		}
		var n int
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM fax_boxes WHERE automatic = 1 AND kind = 'user' AND extension_id = ?`, janaExt).Scan(&n)
		if n != 1 {
			t.Errorf("jana got %d boxes", n)
		}
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM fax_boxes WHERE kind = 'user' AND extension_id = ?`, kimExt).Scan(&n)
		if n != 1 {
			t.Errorf("kim, who had a box, has %d", n)
		}
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM fax_boxes WHERE automatic = 1 AND kind = 'department' AND department_id = ?`, main).Scan(&n)
		if n != 1 {
			t.Errorf("the department got %d boxes", n)
		}
		var after string
		if err := db.QueryRow(ctx, `SELECT name || fax_number || CAST(updated_at AS TEXT) FROM fax_boxes WHERE id = ?`, kimsOwn).Scan(&after); err != nil || after != before {
			t.Errorf("kim's box changed: %q, was %q (%v)", after, before, err)
		}
		// Kim's box is hers now, not her extension's (decision P108); Jana's new box is hers.
		for name, c := range map[string]struct {
			query string
			want  int64
		}{
			"kim":  {`SELECT account_id FROM fax_boxes WHERE id = ?`, kim},
			"jana": {`SELECT account_id FROM fax_boxes WHERE automatic = 1 AND kind = 'user' AND extension_id = ?`, jana},
		} {
			arg := kimsOwn
			if name == "jana" {
				arg = janaExt
			}
			var owner int64
			if err := db.QueryRow(ctx, c.query, arg).Scan(&owner); err != nil || owner != c.want {
				t.Errorf("%s's box belongs to %d (%v), want %d", name, owner, err, c.want)
			}
		}
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM fax_detection WHERE did_id = ?`, did).Scan(&n)
		if n != 0 {
			t.Error("the update turned listening on for a number")
		}
		set, err := fax.LoadSettings(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		if set.DetectNewNumbers != fax.DetectOff || set.ECM || set.MaxRateBPS != 9600 || set.RetentionDays != 30 {
			t.Errorf("settings after the update %+v", set)
		}
		// The old server, still running while the update migrates, saves
		// its settings without the new member: new numbers stay off.
		if _, err := db.Exec(ctx, `UPDATE server_config SET value = '{"ecm":true,"min_rate_bps":2400,"max_rate_bps":9600,"t38":true,"adapter_t38":true,"resolution":"fine","retention_days":30,"max_upload_bytes":20000000,"max_pages":50,"attempts":3,"retry_minutes":5,"detect_seconds":5,"cover_template":""}' WHERE key = 'fax.settings'`); err != nil {
			t.Fatal(err)
		}
		if set, err := fax.LoadSettings(ctx, db); err != nil || set.DetectNewNumbers != fax.DetectOff || !set.ECM {
			t.Errorf("settings an old server saved during the update: %+v %v", set, err)
		}
	})
	// An install without saved fax settings that was set up before keeps
	// new numbers off too; a new one lets them listen.
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(all, func(m store.Migration) bool { return m.Version == 63 })
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(f0)
		if _, err := db.Exec(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('owner', ?, ?)`, now, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all); err != nil {
			t.Fatal(err)
		}
		if set, _ := fax.LoadSettings(ctx, db); set.DetectNewNumbers != fax.DetectOff || set.RetentionDays != 365 {
			t.Errorf("an install set up before: %+v", set)
		}
	})
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		if _, err := db.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
		if set, _ := fax.LoadSettings(t.Context(), db); set.DetectNewNumbers != fax.DetectAll {
			t.Errorf("a new server: %q", set.DetectNewNumbers)
		}
	})
}
