package queuestore

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

// The queue login keys of a phone get a hint each, *64<queue>*<number> in
// the extension's department, that follows the key's lamp; the engine gets
// the lamps. A key of a queue of another department, or of no queue, gets
// neither, and two phones with the same key share one hint (#308).
func TestQueueLoginKeysGetAHintThatFollowsTheirLamp(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		ext := f.extension("201")
		queue := func(number string) int64 {
			x := Defaults()
			x.Number, x.Name, x.DepartmentID = number, "Queue "+number, f.dept
			x.Agents = []Agent{{ExtensionID: ext, Skill: 1}}
			var id int64
			f.tx(func(tx *store.Tx) error { var err error; id, err = f.s.Store.Create(f.ctx, tx, x); return err })
			return id
		}
		own, foreign := queue("801"), queue("802")
		f.tx(func(tx *store.Tx) error {
			other, err := access.CreateDepartment(f.ctx, tx, access.Department{Name: "Nordlicht"})
			if err != nil {
				return err
			}
			_, err = tx.Exec(f.ctx, `UPDATE queues SET department_id = ? WHERE id = ?`, other, foreign)
			return err
		})
		cs, err := calling.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"Desk", "Second desk"} {
			f.tx(func(tx *store.Tx) error {
				dev, _, err := cs.CreateDevice(f.ctx, tx, calling.Device{ExtensionID: ext, Name: name, Kind: calling.DeviceDeskPhone,
					Transport: "udp", Enabled: true})
				if err != nil {
					return err
				}
				return presence.SetKeys(f.ctx, tx, dev, []presence.Key{
					{Position: 1, Kind: presence.KeyQueueLogin, Value: "801"},
					{Position: 2, Kind: presence.KeyQueueLogin, Value: ""},
					{Position: 3, Kind: presence.KeyQueueLogin, Value: "802"},
					{Position: 4, Kind: presence.KeyQueueLogin, Value: "899"},
				})
			})
		}
		var m pbx.Model
		if err := f.s.Part().Fill(context.Background(), &m); err != nil {
			t.Fatal(err)
		}
		e, d := strconv.FormatInt(ext, 10), strconv.FormatInt(f.dept, 10)
		var got []string
		for _, h := range m.Asterisk.Hints {
			got = append(got, h.Extension+" "+h.State+" "+h.Department)
		}
		want := []string{"*64*201 queuelogin-all-" + e + " " + d, "*64801*201 queuelogin-" + strconv.FormatInt(own, 10) + "-" + e + " " + d}
		if !slices.Equal(got, want) {
			t.Fatalf("hints %q, want %q", got, want)
		}
		snap, err := f.s.Store.Snapshot(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		var lamps []string
		for _, l := range snap.Lamps {
			lamps = append(lamps, l.Name())
		}
		if !slices.Equal(lamps, []string{"queuelogin-all-" + e, "queuelogin-" + strconv.FormatInt(own, 10) + "-" + e}) {
			t.Fatalf("lamps %q", lamps)
		}
	})
}
