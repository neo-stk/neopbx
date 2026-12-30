package widget

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestWidgetJSThemeDerivesReadableMutedBorderAndBubbleColours(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not installed")
	}
	rawJS, err := os.ReadFile("assets/widget.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(rawJS)
	if !strings.Contains(js, "--mu:var(--mu-l,#5b6475)") || !strings.Contains(js, "--in:var(--in-d,#252e3f)") {
		t.Fatal("widget.js missing derived theme CSS variable hooks")
	}
	// Run the exact applySurface derivation from widget.js against hostile-but-valid
	// surfaces that previously collided 1.00:1 with hardcoded #5b6475 / #a9b1c1 / #f3f5f8.
	script := `
const fs = require('fs');
const src = fs.readFileSync('assets/widget.js', 'utf8');
const m = src.match(/var toRGB = function[\s\S]*?w\.style\.setProperty\('--err-' \+ suf, toHex\(err\)\);\s*\};/);
if (!m) throw new Error('applySurface block not found');
const results = {};
const cases = [
  ['light_slate', 'l', '#5b6475', '#ffffff'],
  ['dark_muted',  'd', '#a9b1c1', '#111111'],
  ['light_min',   'l', '#ffffff', '#757575'],
  ['dark_min',    'd', '#1b2230', '#8d96a6'],
  ['light_err_edge', 'l', '#dcdcdc', '#111111'],
  ['dark_err_edge',  'd', '#4d4d4d', '#ffffff']
];
for (const [name, suf, bg, fg] of cases) {
  const props = {};
  const w = { style: { setProperty: (k, v) => { props[k] = v; } } };
  eval(m[0] + '; applySurface(suf, bg, fg);');
  results[name] = {
    bg: props['--bg-' + suf],
    fg: props['--fg-' + suf],
    mu: props['--mu-' + suf],
    bd: props['--bd-' + suf],
    in: props['--in-' + suf],
    err: props['--err-' + suf]
  };
}
console.log(JSON.stringify(results));
`
	out, err := exec.Command("node", "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("node check failed: %v\n%s", err, out)
	}
	var got map[string]struct {
		BG  string `json:"bg"`
		FG  string `json:"fg"`
		MU  string `json:"mu"`
		BD  string `json:"bd"`
		IN  string `json:"in"`
		ERR string `json:"err"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, out)
	}
	for name, p := range got {
		if r, ok := branding.ContrastRatio(p.FG, p.IN); !ok || r < 4.5 {
			t.Errorf("%s: text %s on bubble %s contrast %.2f < 4.5", name, p.FG, p.IN, r)
		}
		if r, ok := branding.ContrastRatio(p.MU, p.BG); !ok || r < 4.5 {
			t.Errorf("%s: muted %s on surface %s contrast %.2f < 4.5", name, p.MU, p.BG, r)
		}
		if r, ok := branding.ContrastRatio(p.MU, p.IN); !ok || r < 4.5 {
			t.Errorf("%s: muted %s on bubble %s contrast %.2f < 4.5", name, p.MU, p.IN, r)
		}
		if r, ok := branding.ContrastRatio(p.ERR, p.BG); !ok || r < 4.5 {
			t.Errorf("%s: error %s on surface %s contrast %.2f < 4.5", name, p.ERR, p.BG, r)
		}
		if r, ok := branding.ContrastRatio(p.ERR, p.IN); !ok || r < 4.5 {
			t.Errorf("%s: error %s on bubble %s contrast %.2f < 4.5", name, p.ERR, p.IN, r)
		}
		if r, ok := branding.ContrastRatio(p.BD, p.BG); !ok || r <= 1.2 {
			t.Errorf("%s: border %s on surface %s contrast %.2f too close to surface", name, p.BD, p.BG, r)
		}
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

		w2 := w
		w2.DepartmentID = "8"
		if got := svc.Config(context.Background(), w2, "192.0.2.1", "en"); got.Theme != nil {
			t.Fatalf("expected nil theme for dept 8, got %+v", got.Theme)
		}
	})
}
