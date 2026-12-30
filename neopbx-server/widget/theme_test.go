package widget

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestWidgetThemeDerivesReadableMutedBorderBubbleAndErrorColours(t *testing.T) {
	rawJS, err := os.ReadFile("assets/widget.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(rawJS)
	for _, hook := range []string{
		"--mu:var(--mu-l,#5b6475)",
		"--in:var(--in-d,#252e3f)",
		"--err:var(--err-l,#b3261e)",
		"muted: 'mu'",
		"bubble: 'in'",
		"error: 'err'",
	} {
		if !strings.Contains(js, hook) {
			t.Fatalf("widget.js missing theme hook %q", hook)
		}
	}

	cases := []struct {
		name string
		bg   string
		fg   string
	}{
		{"light_slate", "#5b6475", "#ffffff"},
		{"dark_muted", "#a9b1c1", "#111111"},
		{"light_min", "#ffffff", "#757575"},
		{"dark_min", "#1b2230", "#8d96a6"},
		{"light_err_edge", "#dcdcdc", "#111111"},
		{"dark_err_edge", "#4d4d4d", "#ffffff"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mu, bd, bub, errCol := deriveWidgetSurface(tc.bg, tc.fg)
			if r, ok := branding.ContrastRatio(tc.fg, bub); !ok || r < 4.5 {
				t.Errorf("text %s on bubble %s contrast %.2f < 4.5", tc.fg, bub, r)
			}
			if r, ok := branding.ContrastRatio(mu, tc.bg); !ok || r < 4.5 {
				t.Errorf("muted %s on surface %s contrast %.2f < 4.5", mu, tc.bg, r)
			}
			if r, ok := branding.ContrastRatio(mu, bub); !ok || r < 4.5 {
				t.Errorf("muted %s on bubble %s contrast %.2f < 4.5", mu, bub, r)
			}
			if r, ok := branding.ContrastRatio(errCol, tc.bg); !ok || r < 4.5 {
				t.Errorf("error %s on surface %s contrast %.2f < 4.5", errCol, tc.bg, r)
			}
			if r, ok := branding.ContrastRatio(errCol, bub); !ok || r < 4.5 {
				t.Errorf("error %s on bubble %s contrast %.2f < 4.5", errCol, bub, r)
			}
			if r, ok := branding.ContrastRatio(bd, tc.bg); !ok || r <= 1.2 {
				t.Errorf("border %s on surface %s contrast %.2f too close to surface", bd, tc.bg, r)
			}
		})
	}
}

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
		if cfg.Theme.MutedLight == "" || cfg.Theme.BubbleDark == "" || cfg.Theme.ErrorLight == "" || cfg.Theme.BorderDark == "" {
			t.Fatalf("expected derived widget surface colours to be populated: %+v", cfg.Theme)
		}

		w2 := w
		w2.DepartmentID = "8"
		if got := svc.Config(context.Background(), w2, "192.0.2.1", "en"); got.Theme != nil {
			t.Fatalf("expected nil theme for dept 8, got %+v", got.Theme)
		}
	})
}
