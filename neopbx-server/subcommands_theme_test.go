package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/extkit"
	"github.com/neodeskapp/neopbx/neopbx-server/themes"
)

func TestThemeLocalResetAndStatus(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NEOPBX_DATA_DIR", dir)
	t.Setenv("NEOPBX_DB_ENGINE", "sqlite")
	t.Setenv("NEOPBX_DB_DSN", dir+"/neopbx.db")

	ctx := context.Background()
	db, ok := localStore(ctx, &bytes.Buffer{})
	if !ok {
		t.Fatal("failed to open local store")
	}
	b, _, err := extkit.SlateCyanBundle()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	rec, err := themes.SaveBundle(ctx, db, b, themes.SourceBuiltin, "", extkit.VerifyResult{}, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := themes.WriteActivePackageID(ctx, db, rec.ID, now); err != nil {
		t.Fatal(err)
	}
	var deptID int64
	if err := db.QueryRow(ctx, `SELECT MIN(id) FROM departments`).Scan(&deptID); err != nil {
		t.Fatal(err)
	}
	if err := themes.SaveDepartmentOverride(ctx, db, themes.DepartmentOverride{
		DepartmentID:   deptID,
		ThemePackageID: rec.ID,
		ThemeMode:      "dark",
	}, now); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	var out, errBuf bytes.Buffer
	if code := runTheme([]string{"status"}, &out, &errBuf); code != exitOK {
		t.Fatalf("status failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Slate Cyan") || !strings.Contains(out.String(), "Department overrides: 1") {
		t.Fatalf("unexpected status output: %s", out.String())
	}

	out.Reset()
	if code := runTheme([]string{"reset", "--all", "--reason", "recovery"}, &out, &errBuf); code != exitOK {
		t.Fatalf("reset failed: %d %s", code, errBuf.String())
	}

	db, ok = localStore(ctx, &bytes.Buffer{})
	if !ok {
		t.Fatal("reopen failed")
	}
	defer db.Close()
	if id, err := themes.ReadActivePackageID(ctx, db); err != nil || id != 0 {
		t.Fatalf("expected active id 0, got %d err=%v", id, err)
	}
	if ovs, err := themes.ListDepartmentOverrides(ctx, db); err != nil || len(ovs) != 0 {
		t.Fatalf("expected 0 overrides, got %d err=%v", len(ovs), err)
	}
	if rev, err := themes.ReadRevision(ctx, db); err != nil || rev == "" {
		t.Fatalf("expected revision bumped, got %q err=%v", rev, err)
	}
	var auditCount int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'settings.theme_reset_local'`).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("expected audit log entry, got %d err=%v", auditCount, err)
	}
	_ = store.TimeValue(now)
}
