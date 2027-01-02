package main

import (
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
)

// The reach rule of multi-company mode (engine.Routing.Reaches) knows
// the department of a record only when its kind lists them. The server
// links every package that registers a kind, so this sees all of them.
func TestEveryDestinationKindListsItsDepartments(t *testing.T) {
	kinds := calling.RegisteredDestinationKinds()
	if len(kinds) < 5 {
		t.Fatalf("only %d kinds registered: %+v", len(kinds), kinds)
	}
	for _, k := range kinds {
		if k.Departments == nil {
			t.Errorf("destination kind %q has no Departments: calls could reach its records across companies", k.Name)
		}
	}
}
