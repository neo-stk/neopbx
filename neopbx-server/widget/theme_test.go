package widget

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestConfigAppliesDepartmentThemeProvider(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		svc := NewService(Options{DB: db})
		w := Widget{ID: "1", DepartmentID: "7", Name: "Support", Look: DefaultLook()}

		if got := svc.Config(context.Background(), w, "192.0.2.1", "en"); got.Theme != nil {
			t.Fatalf("expected nil theme with no provider, got %+v", got.Theme)
		}

		var seenDept int64
		svc.SetTheme(func(deptID int64) *WidgetTheme {
			seenDept = deptID
			if deptID == 7 {
				return &WidgetTheme{Accent: "#006a9c", SurfaceLight: "#ffffff", SurfaceDark: "#181d21", TextLight: "#171c20", TextDark: "#e8edf1", Radius: "4px"}
			}
			return nil
		})

		cfg := svc.Config(context.Background(), w, "192.0.2.1", "en")
		if seenDept != 7 {
			t.Fatalf("provider received dept %d, want 7", seenDept)
		}
		if cfg.Theme == nil || cfg.Theme.Accent != "#006a9c" || cfg.Theme.Radius != "4px" {
			t.Fatalf("unexpected theme in public config: %+v", cfg.Theme)
		}

		w2 := w
		w2.DepartmentID = "8"
		if got := svc.Config(context.Background(), w2, "192.0.2.1", "en"); got.Theme != nil {
			t.Fatalf("expected nil theme for dept 8, got %+v", got.Theme)
		}
	})
}
