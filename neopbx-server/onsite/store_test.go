package onsite

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestPlacesAreKeptPerSiteAndForTheMainOffice(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx, now := context.Background(), time.Now()
		var site int64
		main := Place{Location: office(), Extensions: []string{"4", "4", "7"}, Addresses: []string{"front.desk@fernhill.example"}}
		boston := Location{HouseNumber: "1", Street: "Beacon Street", City: "Boston", State: "MA", PostalCode: "02108", Country: "US"}
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			if site, err = tx.Insert(ctx, `INSERT INTO sites (name, created_at, updated_at) VALUES ('Boston', ?, ?)`, store.TimeValue(now), store.TimeValue(now)); err != nil {
				return err
			}
			// Saved twice: the second takes the first one's place
			for range 2 {
				if err := SavePlace(ctx, tx, 0, main, now); err != nil {
					return err
				}
				if err := SavePlace(ctx, tx, site, Place{Location: boston}, now); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		got, err := Read(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		main.Extensions = []string{"4", "7"}
		if !reflect.DeepEqual(got.Main, main) || got.Of(site).Location != boston || got.Of(site).Tells() || !got.Main.Tells() {
			t.Fatalf("%+v", got)
		}
		if _, err := db.Exec(ctx, `DELETE FROM sites WHERE id = ?`, site); err != nil {
			t.Fatal(err)
		}
		if got, err = Read(ctx, db); err != nil || len(got.Sites) != 0 || !got.Main.Tells() {
			t.Fatalf("after the site is gone: %+v %v", got, err)
		}
	})
}

// A wrong address sends help to the wrong place: what is not known stays out.
func TestACallCarriesOnlyALocationThatIsKnown(t *testing.T) {
	home := Location{HouseNumber: "12", Street: "Elm Street", City: "Albany", State: "NY", PostalCode: "12207", Country: "US"}
	p := Places{Main: Place{Location: office()}, Sites: map[int64]Place{5: {}}, Devices: map[int64]Location{2: {Room: "712"}, 3: home}}
	room := office()
	room.Floor, room.Room = "", "712"
	for _, c := range []struct {
		name         string
		device, site int64
		roams        bool
		want         Location
	}{
		{"a desk phone at the main office", 1, 0, false, office()},
		{"a desk phone in a room there", 2, 0, false, room},
		{"a phone at a site without an address", 1, 5, false, Location{}},
		{"an app", 1, 0, true, Location{}},
		{"an app with only a room", 2, 0, true, Location{}},
		{"an app with an address of its own", 3, 0, true, home},
	} {
		if got := p.Where(c.device, c.site, c.roams); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
