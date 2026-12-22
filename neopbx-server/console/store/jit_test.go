package store_test

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// TestPostgresRunsWithoutItsJIT: it takes seconds to compile a report that
// answers in a fraction of one (#2734).
func TestPostgresRunsWithoutItsJIT(t *testing.T) {
	var jit string
	if err := storetest.Postgres(t).QueryRow(t.Context(), `SHOW jit`).Scan(&jit); err != nil || jit != "off" {
		t.Fatalf("jit is %q, %v", jit, err)
	}
}
