package calling

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// pointAtExtension makes a DID, a trunk's default destination, an inbound
// rule and the inbound fallback setting point at extension x.
func (f *fixture) pointAtExtension(x int64) (trunk, did, rule int64) {
	f.t.Helper()
	dest := Destination{Kind: KindExtension, ID: idText(x)}
	f.tx(func(tx *store.Tx) error {
		var err error
		trunk, err = f.s.CreateTrunk(f.ctx, tx, Trunk{
			Name: "Carrier", TemplateID: GenericTemplate, Transport: "udp", Enabled: true, Inbound: true, Outbound: true,
			Settings: GenericSettings{Mode: "address", Host: "192.0.2.10", Port: 5060, CallerIDMode: "pai"}, DefaultDestination: &dest,
		}, "")
		if err != nil {
			return err
		}
		if did, err = f.s.CreateDID(f.ctx, tx, DID{Number: "+493023125000", TrunkID: trunk, DepartmentID: f.main, Destination: &dest}); err != nil {
			return err
		}
		if rule, err = f.s.CreateInboundRule(f.ctx, tx, InboundRule{DIDID: did, CallerPattern: "*", Destination: dest}); err != nil {
			return err
		}
		return setConfig(f.ctx, tx, KeyFallbackExtension, idText(x), time.Now())
	})
	return trunk, did, rule
}

func TestDeletingADestinationReleasesEveryReference(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		x := f.extension("201", f.main)
		other := f.extension("202", f.main)
		trunk, did, rule := f.pointAtExtension(x)
		// A reference to another extension stays.
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.CreateInboundRule(f.ctx, tx, InboundRule{DIDID: did, Position: 2, CallerPattern: "anonymous",
				Destination: Destination{Kind: KindExtension, ID: idText(other)}})
			return err
		})
		var rel Released
		f.tx(func(tx *store.Tx) error {
			var err error
			rel, err = f.s.DeleteExtension(f.ctx, tx, x)
			return err
		})
		if rel.Cleared != 3 || rel.Deleted != 1 {
			t.Fatalf("released %+v, want 3 cleared (DID, trunk, setting) and 1 deleted (rule)", rel)
		}
		d, err := GetDID(f.ctx, db, did)
		if err != nil || d.Destination != nil {
			t.Fatalf("DID still points somewhere: %+v %v", d.Destination, err)
		}
		tr, err := GetTrunk(f.ctx, db, trunk)
		if err != nil || tr.DefaultDestination != nil {
			t.Fatalf("trunk default still points somewhere: %+v %v", tr.DefaultDestination, err)
		}
		if _, err := GetInboundRule(f.ctx, db, rule); !errors.Is(err, ErrRuleNotFound) {
			t.Fatalf("the rule to the deleted extension is still there: %v", err)
		}
		rules, _, _ := ListInboundRules(f.ctx, db, access.Scope{All: true}, did, 10, 0)
		if len(rules) != 1 || rules[0].Destination.ID != idText(other) {
			t.Fatalf("the rule to the other extension went too: %+v", rules)
		}
		if v, err := config(f.ctx, db, KeyFallbackExtension); err != nil || v != "" {
			t.Fatalf("fallback setting %q %v", v, err)
		}
	})
}

func TestARefusingReferenceKeepsTheDestination(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		x := f.extension("201", f.main)
		_, did, rule := f.pointAtExtension(x)
		restore := RegisteredDestinationColumns()
		t.Cleanup(func() {
			destinations.Lock()
			destinations.columns = restore
			destinations.Unlock()
		})
		RegisterDestinationColumns(DestinationColumns{Table: "dids", KindColumn: "destination_kind", IDColumn: "destination_id", OnRelease: ReleaseRefuse})
		wantProblem(t, f.try(func(tx *store.Tx) error {
			_, err := f.s.DeleteExtension(f.ctx, tx, x)
			return err
		}), ErrDestinationInUse)
		if _, err := GetExtension(f.ctx, db, x); err != nil {
			t.Fatalf("extension went although a DID refused: %v", err)
		}
		if _, err := GetInboundRule(f.ctx, db, rule); err != nil {
			t.Fatalf("rule went although the delete was refused: %v", err)
		}
		// Once the DID points elsewhere, the delete goes through.
		f.tx(func(tx *store.Tx) error {
			d, err := GetDID(f.ctx, tx, did)
			if err != nil {
				return err
			}
			d.Destination = nil
			return f.s.UpdateDID(f.ctx, tx, d)
		})
		f.tx(func(tx *store.Tx) error { _, err := f.s.DeleteExtension(f.ctx, tx, x); return err })
	})
}

func TestALaterKindIsCheckedThroughTheRegistry(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		trunk := f.genericTrunk("Carrier")
		did := DID{Number: "+493023125000", TrunkID: trunk, DepartmentID: f.main, Destination: &Destination{Kind: "queue", ID: "7"}}
		wantProblem(t, f.try(func(tx *store.Tx) error { _, err := f.s.CreateDID(f.ctx, tx, did); return err }), ErrDestinationInvalid)
		RegisterDestinationKind(DestinationKind{Name: "queue", Department: func(_ context.Context, _ store.Querier, id int64) (int64, error) {
			if id != 7 {
				return 0, ErrDestinationInvalid
			}
			return f.main, nil
		}})
		t.Cleanup(func() {
			destinations.Lock()
			delete(destinations.kinds, "queue")
			destinations.Unlock()
		})
		if !slices.Contains(DestinationKinds(), "queue") {
			t.Fatalf("kinds %v", DestinationKinds())
		}
		f.tx(func(tx *store.Tx) error { _, err := f.s.CreateDID(f.ctx, tx, did); return err })
		did.Number, did.Destination = "+493023125001", &Destination{Kind: "queue", ID: "8"}
		wantProblem(t, f.try(func(tx *store.Tx) error { _, err := f.s.CreateDID(f.ctx, tx, did); return err }), ErrDestinationInvalid)
	})
}

// TestEveryDestinationColumnIsRegistered fails when a migration adds a
// pair of destination columns that no RegisterDestinationColumns names,
// so deleting a destination would leave its rows pointing at nothing.
func TestEveryDestinationColumnIsRegistered(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	tables, err := db.Tables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	registered := RegisteredDestinationColumns()
	for _, table := range tables {
		cols, err := db.Columns(ctx, table)
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]bool{}
		for _, c := range cols {
			names[c.Name] = true
		}
		for _, c := range cols {
			prefix, ok := strings.CutSuffix(c.Name, "destination_kind")
			if !ok {
				continue
			}
			if !names[prefix+"destination_id"] {
				t.Errorf("%s.%s has no %sdestination_id next to it", table, c.Name, prefix)
			}
			if !slices.ContainsFunc(registered, func(r DestinationColumns) bool {
				return r.Table == table && r.KindColumn == c.Name && r.IDColumn == prefix+"destination_id"
			}) {
				t.Errorf("%s.%s holds destinations but is not registered with RegisterDestinationColumns", table, c.Name)
			}
		}
	}
	for _, r := range registered {
		if !slices.Contains(tables, r.Table) {
			t.Errorf("registered table %s does not exist", r.Table)
		}
	}
}
