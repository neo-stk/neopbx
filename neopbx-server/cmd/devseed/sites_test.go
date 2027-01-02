package main

import (
	"context"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/sites"
)

// checkSeededSites checks the sites step after a whole seed: a paired
// site with its devices, a phone seen and one found by plug and play, and
// a site of Sales that is not paired.
func checkSeededSites(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	list, err := sites.List(ctx, db, access.Scope{All: true})
	if err != nil || len(list) != 2 {
		t.Fatalf("%d sites (%v), want 2", len(list), err)
	}
	by := map[string]sites.Site{}
	for _, s := range list {
		by[s.Name] = s
	}
	potsdam, leipzig := by["Potsdam warehouse"], by["Leipzig office"]
	if !potsdam.Paired || potsdam.GatewayHost != "warehouse-pi" || potsdam.DeviceCount != 2 || potsdam.LastSeenAt == nil {
		t.Errorf("Potsdam warehouse: %+v", potsdam)
	}
	phones, found, err := sites.Phones(ctx, db, potsdam.ID)
	if err != nil || len(phones) != 1 || len(found) != 1 || phones[0].LANAddress != "192.168.20.31:5060" ||
		found[0].MAC != "80:5e:c0:3a:41:07" {
		t.Errorf("Potsdam warehouse: phones %+v, found %+v (%v)", phones, found, err)
	}
	if leipzig.Paired || leipzig.DepartmentID == nil || leipzig.DeviceCount != 0 {
		t.Errorf("Leipzig office: %+v", leipzig)
	}
}
