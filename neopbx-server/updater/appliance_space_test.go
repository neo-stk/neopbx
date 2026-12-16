package updater_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
	"github.com/neodeskapp/neopbx/neopbx-server/updater/updatertest"
)

// An update checks the free disk space before it downloads the bundle and
// again once the bundle is unpacked, before the backup and the database
// copy: a disk without room stops it before it changes anything, with the
// numbers the Updates page shows (#840).
func TestAnUpdateTheDiskHasNoRoomForChangesNothing(t *testing.T) {
	const db = 1 << 30 // a database of 1 GiB: two copies of it
	release := func(t *testing.T) (*updatertest.Server, int64) {
		src := updatertest.New(t)
		src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
		bundle := makeBundle(t, "1.2.0", src.Key)
		src.AddAsset("1.2.0", updater.BundleName("1.2.0", "amd64"), bundle)
		return src, int64(len(bundle))
	}
	const spare = 512 << 20
	for _, c := range []struct {
		name string
		// free answers the free bytes of each look, in order
		free     func(look int, size int64) int64
		sameDisk bool
		refused  bool
		need     func(size int64) int64
	}{
		{"room for all of it", func(int, int64) int64 { return 2*db + 2<<20 + spare + 4096 }, true, false, nil},
		{"no room for the database's copies", func(_ int, size int64) int64 { return 2*size + spare + db }, true, true,
			func(size int64) int64 { return 2*size + 2*db + spare }},
		{"room before the download, none once it is unpacked", func(look int, size int64) int64 {
			if look < 1 {
				return 2*db + 2*size + spare
			}
			return 2*db + spare - 1
		}, true, true, func(int64) int64 { return 2*db + spare }},
		{"room for each part alone, not for both on one disk", func(_ int, size int64) int64 { return 2*db + spare + size }, true, true,
			func(size int64) int64 { return 2*size + 2*db + spare }},
		{"the folders on two disks each with room for their part", func(_ int, size int64) int64 { return 2*db + spare }, false, false, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			src, size := release(t)
			a := newAppliance(t, src.Source(), "1.0.0", "1.2.0")
			a.DatabaseBytes = func() int64 { return db }
			// Each check looks at both folders once
			looks := 0
			a.Free = func(dir string) (int64, uint64, error) {
				check := looks / 2
				looks++
				if !c.sameDisk {
					if strings.HasPrefix(dir, a.DataDir) {
						return 2*db + spare, 2, nil
					}
					return 2*size + spare, 1, nil
				}
				return c.free(check, size), 1, nil
			}
			res, err := a.Run(context.Background(), updater.Request{Version: "1.2.0"})
			if !c.refused {
				if err != nil || res.Outcome != updater.OutcomeInstalled {
					t.Fatalf("result %+v, %v", res, err)
				}
				return
			}
			if !errors.Is(err, updater.ErrNoSpace) || res.Outcome != updater.OutcomeFailed || res.Reason != updater.ReasonNoSpace {
				t.Fatalf("result %+v, %v; want refused for the space", res, err)
			}
			if want := c.need(size); res.NeedBytes != want || res.FreeBytes >= want {
				t.Errorf("need %d free %d, want need %d and less free", res.NeedBytes, res.FreeBytes, want)
			}
			if len(a.steps) != 0 {
				t.Errorf("steps %v: the backup or the install ran", a.steps)
			}
			if last := updater.LastResult(a.DataDir); last == nil || last.Reason != updater.ReasonNoSpace || last.NeedBytes != res.NeedBytes {
				t.Errorf("result.json %+v", last)
			}
		})
	}
}
