package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The dial codes of the call forwards (#3187) go in switched on, and switched
// off under a spare code where an administrator's code would start one.
func TestMigration0137KeepsTheCodesThereAre(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:136]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(time.Now().UTC())
		for feature, code := range map[string]string{"test.a": "*2", "test.b": "#61", "test.c": "#*210#"} {
			if _, err := db.Exec(ctx, `INSERT INTO feature_codes (feature, code, enabled, updated_at) VALUES (?, ?, 1, ?)`, feature, code, now); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.MigrateWith(ctx, all[:137]); err != nil {
			t.Fatal(err)
		}
		for feature, want := range map[string]struct {
			code string
			on   int
		}{"forward.all": {"#*211#", 0}, "forward.all_off": {"#21", 1}, "forward.no_answer": {"*61*", 1},
			"forward.no_answer_off": {"#*610#", 0}, "forward.busy": {"*68*", 1}, "forward.busy_off": {"#68", 1}} {
			var code string
			var on int
			if err := db.QueryRow(ctx, `SELECT code, enabled FROM feature_codes WHERE feature = ?`, feature).Scan(&code, &on); err != nil || code != want.code || on != want.on {
				t.Errorf("%s is %s on %d, %v; want %+v", feature, code, on, err, want)
			}
		}
	})
}
