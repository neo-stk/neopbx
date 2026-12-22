package calling

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A ring time outside 0 to 600 seconds is refused as one, not as a call
// limit (#2631).
func TestAWrongRingTimeOfAnExtensionIsRefusedAsOne(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		for _, seconds := range []int{-1, 601} {
			wantProblem(t, f.try(func(tx *store.Tx) error {
				_, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: "201", DepartmentID: f.main, Name: "Ann", Enabled: true, RingSeconds: seconds})
				return err
			}), ErrExtensionRingInvalid)
		}
	})
}
