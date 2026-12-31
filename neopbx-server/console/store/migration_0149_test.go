package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestMigration0149CreatesExtensionAndThemeTables(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:149]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(time.Now().UTC())
		themeID, err := db.Insert(ctx, `INSERT INTO theme_packages (package_id, name, version, manifest_json, source_kind, sha256, revision, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"org.example.theme", "Example", "1.0.0", "{}", "upload", "abc", "rev1", now, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO theme_package_assets (theme_id, path, kind, content_type, data, sha256, size_bytes) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			themeID, "assets/logo.svg", "logo", "image/svg+xml", []byte("<svg/>"), "def", 6); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO department_themes (department_id, theme_package_id, theme_mode, accent_light, accent_dark, updated_at) SELECT MIN(id), ?, 'light', '', '', ? FROM departments`,
			themeID, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO extension_trusted_keys (key_id, name, public_key, created_at) VALUES (?, ?, ?, ?)`,
			"key-1", "Publisher", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO extension_directories (name, url, key_id, public_key, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			"Main", "https://dir.example/index.json", "key-1", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", now, now); err != nil {
			t.Fatal(err)
		}
		// Deleting the theme cascades assets and nulls department_themes.theme_package_id.
		if _, err := db.Exec(ctx, `DELETE FROM theme_packages WHERE id = ?`, themeID); err != nil {
			t.Fatal(err)
		}
		var assetCount int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM theme_package_assets`).Scan(&assetCount); err != nil || assetCount != 0 {
			t.Fatalf("expected assets cascaded, got %d err=%v", assetCount, err)
		}
		var pkgRef *int64
		if err := db.QueryRow(ctx, `SELECT theme_package_id FROM department_themes LIMIT 1`).Scan(&pkgRef); err != nil || pkgRef != nil {
			t.Fatalf("expected department theme_package_id nulled, got %v err=%v", pkgRef, err)
		}
	})
}
