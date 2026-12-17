package callflows

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The variables a flow keeps for a restart are sealed in the database: a
// copy of it shows nothing the caller entered, and the sweep removes the
// rows of calls that are gone (#2016).
func TestTheKeptVariablesAreSealedAndSwept(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		vars, err := NewDBVars(db, "server secret of the test")
		if err != nil {
			t.Fatal(err)
		}
		const plain = `{"account":"4711-0815","pin":"9876"}`
		for _, id := range []string{"live", "gone"} {
			if err := vars.SaveVars(ctx, id, []byte(plain)); err != nil {
				t.Fatal(err)
			}
		}
		if err := vars.SaveVars(ctx, "live", []byte(`{"pin":"1234"}`)); err != nil {
			t.Fatal(err)
		}
		var sealed string
		if err := db.QueryRow(ctx, `SELECT sealed FROM callflow_vars WHERE call_id = ?`, "gone").Scan(&sealed); err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"4711", "9876", "account", "pin"} {
			if strings.Contains(sealed, s) {
				t.Errorf("the row shows %q: %s", s, sealed)
			}
		}
		if b, ok, err := vars.LoadVars(ctx, "live"); err != nil || !ok || string(b) != `{"pin":"1234"}` {
			t.Errorf("live: %s %v %v", b, ok, err)
		}
		// Another server secret cannot read them
		other, err := NewDBVars(db, "another server secret")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := other.LoadVars(ctx, "live"); !errors.Is(err, ErrVarsUnreadable) {
			t.Errorf("another secret: %v", err)
		}
		// A row someone changed is unreadable, not empty
		if _, err := db.Exec(ctx, `UPDATE callflow_vars SET sealed = ? WHERE call_id = ?`, sealed[:len(sealed)-4]+"AAAA", "gone"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := vars.LoadVars(ctx, "gone"); !errors.Is(err, ErrVarsUnreadable) {
			t.Errorf("a changed row: %v", err)
		}

		r := &Runtime{Vars: vars}
		if err := r.SweepVars(ctx, func(context.Context) (map[string]bool, error) {
			return map[string]bool{"live": true}, nil
		}); err != nil {
			t.Fatal(err)
		}
		ids, err := vars.CallsWithVars(ctx)
		if err != nil || len(ids) != 1 || ids[0] != "live" {
			t.Errorf("after the sweep %v %v", ids, err)
		}
		if err := vars.DeleteVars(ctx, "live"); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := vars.LoadVars(ctx, "live"); ok || err != nil {
			t.Errorf("deleted: %v %v", ok, err)
		}
	})
}
