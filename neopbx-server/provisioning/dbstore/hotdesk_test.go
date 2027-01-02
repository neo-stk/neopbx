package dbstore

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// A shared phone's files hold the keys and the name of whoever is logged in,
// and nothing of them once they left: not after a logout and not after the
// next person's login (#454).
func TestASharedPhoneHoldsItsPersonAndNothingOfThemAfterwards(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		home, homePassword := f.device("290", f.main, "")
		alice, alicePassword := f.device("201", f.main, "de")
		bob, bobPassword := f.device("202", f.main, "")
		f.device("301", f.sales, "")
		id := func(number string) (out int64) {
			if err := db.QueryRow(f.ctx, `SELECT id FROM extensions WHERE number = ?`, number).Scan(&out); err != nil {
				t.Fatal(err)
			}
			return out
		}
		dev := func(s string) int64 { n, _ := parseID(s); return n }
		x202, x301 := id("202"), id("301")
		f.tx(func(tx *store.Tx) error {
			// The last key is on the third expansion module
			keys := []presence.Key{
				{Position: 1, Kind: presence.KeyLine, Line: 1},
				{Position: 2, Kind: presence.KeyBLF, ExtensionID: &x202, Label: "Bob at work", Line: 1},
				{Position: 3, Kind: presence.KeyBLF, ExtensionID: &x301, Label: "Sales secret", Line: 1},
				{Position: 4, Kind: presence.KeySpeedDial, Value: "+493023125123", Label: "Home", Line: 1},
				{Position: 150, Kind: presence.KeySpeedDial, Value: "+493023125124", Label: "Module", Line: 1},
			}
			if err := presence.SetKeys(f.ctx, tx, dev(alice), keys); err != nil {
				return err
			}
			return presence.SetKeys(f.ctx, tx, dev(home), []presence.Key{{Position: 1, Kind: presence.KeySpeedDial, Value: "204", Label: "Reception", Line: 1}})
		})
		desks := hotdesk.For(f.calls)
		if err := desks.UseSecret(testSecret); err != nil {
			t.Fatal(err)
		}
		yes, pin := true, "8264"
		f.tx(func(tx *store.Tx) error {
			if _, err := desks.Enable(f.ctx, tx, dev(home), "", ""); err != nil {
				return err
			}
			for _, x := range []string{"201", "202"} {
				if err := desks.SaveUser(f.ctx, tx, id(x), &yes, &pin); err != nil {
					return err
				}
			}
			return nil
		})
		now := time.Now().UTC().Truncate(time.Millisecond)
		ph, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "001565aabb77", Model: "yealink-t54w", DeviceID: home, AdminPassword: "phone-admin",
			Keys: []prov.Key{{Index: 5, Kind: prov.KeySpeedDial, Value: "205", Label: "The phone's own"}}, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		set := prov.DefaultSettings()
		set.BaseURL, set.NTPServers = "https://pbx.example.com", []string{"ntp.example.com"}
		svc, err := prov.NewService(f.s, prov.NewTokens(testSecret), func(context.Context) (prov.Settings, error) { return set, nil })
		if err != nil {
			t.Fatal(err)
		}
		svc.Text = func(lang, key string, vars map[string]any) string {
			out := key[strings.LastIndex(key, ".")+1:] + "-" + lang
			if n, ok := vars["number"].(string); ok {
				out += "-" + n
			}
			return out
		}
		render := func() string {
			t.Helper()
			p, err := svc.Profile(f.ctx, set, ph)
			if err != nil {
				t.Fatal(err)
			}
			m := svc.Catalog.Model(ph.Model)
			d := svc.Drivers[m.VendorID]
			var all strings.Builder
			for _, spec := range d.Files(m, ph.MAC) {
				r, err := d.Render(spec, prov.RenderInput{Profile: &p, Model: m, MAC: ph.MAC})
				if err != nil {
					t.Fatal(err)
				}
				all.Write(r.Body)
			}
			return all.String()
		}
		holds := func(when, file string, want bool, texts ...string) {
			t.Helper()
			for _, s := range texts {
				if strings.Contains(file, s) != want {
					t.Errorf("%s: %q in the files: %v, want %v", when, s, !want, want)
				}
			}
		}
		login := func(x string) {
			f.tx(func(tx *store.Tx) error { _, err := desks.Login(f.ctx, tx, dev(home), id(x)); return err })
		}
		ofAlice := []string{"Mia Lorenz 201", "Bob at work", "+493023125123", "+493023125124", "lang.gui = German", "shared_logout-de"}
		// The phone signs in as itself, whoever uses it, and every module's
		// keys are written, so a key that went is gone from the phone
		always := []string{homePassword, "features.save_call_history = 0", "expansion_module.3.key.60.type = 0"}

		file := render()
		holds("idle", file, true, append(always, "shared_idle-en-290", "linekey.1.value = *77*", "label = shared_login-en", "Reception")...)
		holds("idle", file, false, ofAlice...)

		login("201")
		file = render()
		holds("Alice", file, true, append(always, ofAlice...)...)
		holds("Alice", file, true, "linekey.1.type = 15", "linekey.2.value = *77*", "linekey.3.value = 202\n", "linekey.4.type = 0")
		// With the line's end: the phone's own password is random and can
		// start with 301 (#2883)
		holds("Alice", file, false, "Sales secret", "= 301\n", "Reception", "The phone's own", "shared_idle", alicePassword)

		// Bob has no keys: he gets none of Alice's and none of the phone's
		login("202")
		file = render()
		holds("Bob", file, true, append(always, "Mia Lorenz 202", "label = 202")...)
		holds("Bob", file, false, append(ofAlice, "Reception", "The phone's own", bobPassword)...)

		// A reader who may not see Alice's devices sees none of her keys
		login("201")
		files, err := svc.PreviewFor(f.ctx, set, ph, &prov.Reader{Hidden: func(n string) bool { return n == "201" }, Devices: func(d int64) bool { return false }})
		if err != nil {
			t.Fatal(err)
		}
		seen := files[0].Content + files[1].Content
		holds("preview", seen, false, "Bob at work", "+493023125123", "Mia Lorenz 201", homePassword)
		holds("preview", seen, true, "linekey.2.value = *77*")

		// Disabled while logged in (or already disabled before an update), Alice's keys go too
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE accounts SET status = 'disabled' WHERE username = 'user201'`)
			return err
		})
		file = render()
		holds("disabled account", file, false, ofAlice...)
		holds("disabled account", file, true, append(always, "shared_idle-en-290", "Reception")...)
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE accounts SET status = 'active' WHERE username = 'user201'`)
			return err
		})

		// Turned off while logged in, Alice's keys go too
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE extensions SET enabled = 0 WHERE number = '201'`)
			return err
		})
		holds("turned off", render(), false, ofAlice...)
		f.tx(func(tx *store.Tx) error { _, err := desks.Logout(f.ctx, tx, dev(home)); return err })
		file = render()
		holds("after the logout", file, true, append(always, "shared_idle-en-290", "Reception")...)
		holds("after the logout", file, false, ofAlice...)

		// An ordinary phone keeps its calls listed. Its modules' keys are
		// written empty, so a removed key leaves the phone (#2769).
		f.tx(func(tx *store.Tx) error { return desks.Disable(f.ctx, tx, dev(home)) })
		file = render()
		holds("not shared", file, true, "features.save_call_history = 1", "label = 290")
		holds("not shared", file, false, "*77*")
		holds("not shared", file, true, "expansion_module.")
		_ = bob
	})
}
