package authn

import (
	"context"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/config"
	"github.com/neo-stk/neopbx/neopbx-server/console/store/storetest"
)

// NEOPBX_REQUIRE_SECOND_FACTOR turns the mandatory second factor on
// before anyone signs in; a value saved in the console, on or off, wins
// over it (#301).
func TestTheEnvironmentCanRequireASecondFactor(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		env, saved string
		want       bool
	}{
		{"", "", false},
		{"on", "", true},
		{"on", "0", false},
		{"off", "1", true},
	} {
		db := storetest.Migrated(t)
		dir := t.TempDir()
		cfg, err := config.Load(func(k string) string {
			switch k {
			case "NEOPBX_DATA_DIR":
				return dir
			case "NEOPBX_REQUIRE_SECOND_FACTOR":
				return tc.env
			}
			return ""
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if tc.saved != "" {
			if err := db.SetConfig(ctx, KeyRequireSecond, tc.saved); err != nil {
				t.Fatal(err)
			}
		}
		s, err := New(Options{Store: db, Config: cfg, Secret: "a-test-secret-of-length"})
		if err != nil {
			t.Fatal(err)
		}
		set, err := s.Settings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if set.RequireSecondFactor != tc.want {
			t.Errorf("env %q, saved %q: required %v, want %v", tc.env, tc.saved, set.RequireSecondFactor, tc.want)
		}
	}
}
