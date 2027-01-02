package console

import (
	"runtime"
	"testing"
	"weak"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/conferences"
	"github.com/neo-stk/neopbx/neopbx-server/console/store/storetest"
	"github.com/neo-stk/neopbx/neopbx-server/hotdesk"
	"github.com/neo-stk/neopbx/neopbx-server/parking"
	"github.com/neo-stk/neopbx/neopbx-server/ringgroups"
)

// The stores of ring groups, parking, conferences and hot desking are one
// per calling store, shared by the routes and the engine, and go away with
// it: a server that stops (or a test's server) leaves nothing behind.
func TestPartStoresAreSharedAndGoWithTheirCallingStore(t *testing.T) {
	db := storetest.Migrated(t)
	calls, err := calling.New(db, "a-test-secret-of-length")
	if err != nil {
		t.Fatal(err)
	}
	if ringgroups.For(calls) != ringgroups.For(calls) || parking.For(calls) != parking.For(calls) ||
		conferences.For(calls) != conferences.For(calls) || hotdesk.For(calls) != hotdesk.For(calls) {
		t.Fatal("a part made a second store for the same calling store")
	}
	gone := weak.Make(calls)
	calls = nil
	for range 5 {
		runtime.GC()
	}
	if gone.Value() != nil {
		t.Error("the calling store stays in memory after its last use, held by a part's store")
	}
}
