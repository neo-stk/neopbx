package provisioning

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning/dbstore"
)

type toldPhones []string

func (n *toldPhones) Notify(_ context.Context, _, endpoint string) error {
	*n = append(*n, endpoint)
	return nil
}

// A phone that loads the server's phonebook is told to fetch its files
// after its extension changed, so the list of the person before goes
// (#2664). One that fetched since, and one that loads none, is not.
func TestAPhoneIsToldThatItsExtensionChanged(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		const secret = "test-only-server-secret-of-some-length"
		calls, err := calling.New(db, secret)
		if err != nil {
			t.Fatal(err)
		}
		phones, err := dbstore.New(db, calls, secret)
		if err != nil {
			t.Fatal(err)
		}
		d := &kit.Deps{Store: db}
		svc, err := NewService(d, phones, secret, nil)
		if err != nil {
			t.Fatal(err)
		}
		var told toldPhones
		svc.Notifier = &told
		h := &handlers{d: d, svc: svc}
		main, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		devices := map[string]string{}
		for i, model := range []string{"yealink-t54w", "grandstream-grp2614", "snom-d385", "snom-d120"} {
			var device int64
			if err := db.InTx(ctx, func(tx *store.Tx) error {
				ext, err := calls.CreateExtension(ctx, tx, calling.Extension{Number: strconv.Itoa(201 + i), DepartmentID: main, Name: model, Enabled: true})
				if err != nil {
					return err
				}
				device, _, err = calls.CreateDevice(ctx, tx, calling.Device{ExtensionID: ext, Name: "Desk", Kind: calling.DeviceDeskPhone, Enabled: true})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC().Truncate(time.Millisecond)
			if _, err := phones.CreatePhone(ctx, prov.Phone{MAC: "001565aabb0" + strconv.Itoa(i), Model: model, DeviceID: strconv.FormatInt(device, 10), CreatedAt: now, UpdatedAt: now}); err != nil {
				t.Fatal(err)
			}
			devices[model] = "dev-" + strconv.FormatInt(device, 10)
		}
		fetched := func(at time.Time) {
			t.Helper()
			if _, err := db.Exec(ctx, `UPDATE phones SET last_fetch_at = ?`, store.TimeValue(at)); err != nil {
				t.Fatal(err)
			}
		}
		expect := func(what string, want ...string) {
			t.Helper()
			told = nil
			h.tellShared(ctx, map[int64]lastTold{}, 0)
			got := slices.Sorted(slices.Values(told))
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("%s: told %v, want %v", what, got, want)
			}
		}
		fetched(time.Now().Add(time.Hour))
		expect("files from after the change")
		fetched(time.Now().Add(-time.Hour))
		expect("files from before it", devices["yealink-t54w"], devices["grandstream-grp2614"], devices["snom-d385"])
		if err := db.SetConfig(ctx, keySettings, `{"phonebook":false}`); err != nil {
			t.Fatal(err)
		}
		expect("the phonebook is off")
	})
}
