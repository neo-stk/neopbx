package main

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
)

// A person's desk phone is asked to answer the call they placed only when its
// file lets it answer for the server alone, and never while intercom is off
// (#315).
func TestAPhoneIsAskedToAnswerOnlyWhereItsFileAndIntercomAllowIt(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	calls, err := calling.New(db, "test-only-server-secret-of-some-length")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := provisioning.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	groups := ringgroups.For(calls)
	asks := answersItself(groups, func(id string) *provisioning.Model { return catalog.Model(id) })
	scope := func(scope string) {
		t.Helper()
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			return groups.SetIntercom(ctx, tx, ringgroups.IntercomSettings{Code: ringgroups.DefaultIntercomCode, Scope: scope})
		}); err != nil {
			t.Fatal(err)
		}
		calls.Changed()
	}
	scope(ringgroups.IntercomDepartment)
	for model, want := range map[string]bool{"yealink-t54w": true, "snom-d385": true, "mitel-6930": true,
		"grandstream-grp2614": false, "snom-c620": false, "snom-m900": false, "yealink-w70b": false, "": false} {
		if got := asks(engine.Device{ID: model}); (len(got) > 0) != want {
			t.Errorf("%q is asked with %v, want it asked: %v", model, got, want)
		}
	}
	scope(ringgroups.IntercomOff)
	if got := asks(engine.Device{ID: "yealink-t54w"}); len(got) != 0 {
		t.Errorf("with intercom off the phone is asked with %v", got)
	}
}
