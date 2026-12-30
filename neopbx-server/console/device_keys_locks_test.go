package console

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

// keysOfAna is a server with two companies, where Ana (201) has a web caller
// with a key for Ben (202) and may have one for Cem (203).
type keysOfAna struct {
	*server
	owner, ana    *client
	account, main int64
	ext, ben, cem int64
	device, sales string
}

func newKeysOfAna(t *testing.T, db *store.DB, keys []any) keysOfAna {
	t.Helper()
	s := newServer(t, db, nil)
	x := keysOfAna{server: s, owner: s.setup()}
	main := defaultDepartment(t, x.owner)
	x.sales = s.department(x.owner, "Sales")
	extension := func(number, account string) int64 {
		body := map[string]any{"number": number, "name": "Extension " + number, "department_id": main}
		if account != "" {
			body["account_id"] = account
		}
		return keyID(t, x.owner.do("POST", "/api/extensions", body).want(t, 201, number).data()["id"])
	}
	account := s.addUser(x.owner, "ana", main, "user")
	x.account, x.main = keyID(t, account), keyID(t, main)
	x.ext, x.ben, x.cem = extension("201", account), extension("202", ""), extension("203", "")
	x.ana = s.login("ana", "ana-password", "192.0.2.2")
	x.device = x.ana.do("POST", "/api/webcaller/credentials", map[string]any{"client_id": "ana-browser-0001"}).want(t, 200, "ana's web caller").data()["device_id"].(string)
	x.save(keys).want(t, 200, "ana's keys")
	if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
		t.Fatal(err)
	}
	return x
}

func keyID(t *testing.T, v any) int64 {
	t.Helper()
	n, err := strconv.ParseInt(fmt.Sprint(v), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func blf(extension int64, label string) any {
	return map[string]any{"kind": "blf", "extension_id": strconv.FormatInt(extension, 10), "label": label}
}

func (x keysOfAna) save(keys []any) answer {
	return x.ana.do("PUT", "/api/devices/"+x.device+"/keys", map[string]any{"keys": keys})
}

// inTheMiddle has other wait for the transaction between first and then.
func inTheMiddle(t *testing.T, db *store.DB, first, then func(tx *store.Tx) error, other func() answer) (a answer, err error) {
	t.Helper()
	err = storetest.Behind(t, db, first, then, func() { a = other() })
	return a, err
}

func nothing(*store.Tx) error { return nil }

// A save of a device's keys that meets another writer of them does not write
// the old ones back.
func TestASaveOfKeysDoesNotUndoWhatOthersWriteMeanwhile(t *testing.T) {
	for _, c := range []struct {
		name  string
		keys  func(x keysOfAna) []any
		write func(t *testing.T, db *store.DB, x keysOfAna, tx *store.Tx) error
		want  string
	}{
		{"favourites", func(x keysOfAna) []any { return []any{blf(x.ben, "Ben")} }, writeFavourites, "blf Cem"},
		{"favourites of a device without keys", func(keysOfAna) []any { return []any{} }, writeFavourites, "blf Cem"},
		{"a move to another company", func(x keysOfAna) []any { return []any{blf(x.ben, "Ben")} },
			func(t *testing.T, db *store.DB, x keysOfAna, tx *store.Tx) error {
				calls, err := calling.New(db, "a-test-secret-of-length")
				if err != nil {
					return err
				}
				ben, err := calling.GetExtension(t.Context(), tx, x.ben)
				if err != nil {
					return err
				}
				ben.DepartmentID = keyID(t, x.sales)
				_, err = calls.UpdateExtension(t.Context(), tx, ben)
				return err
			}, "none "},
	} {
		t.Run(c.name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				x := newKeysOfAna(t, db, []any{})
				keys := c.keys(x)
				x.save(keys).want(t, 200, "ana's keys")
				a, err := inTheMiddle(t, db, func(tx *store.Tx) error { return c.write(t, db, x, tx) }, nothing, func() answer { return x.save(keys) })
				if err != nil {
					t.Fatal(err)
				}
				if a.status != 412 {
					t.Errorf("the save: %d %s", a.status, a.raw)
				}
				after, err := presence.Keys(t.Context(), db, keyID(t, x.device))
				if err != nil {
					t.Fatal(err)
				}
				if len(after) != 1 || string(after[0].Kind)+" "+after[0].Label != c.want {
					t.Errorf("the keys afterwards: %+v, want %q", after, c.want)
				}
			})
		})
	}
}

// Somebody who moves to another company while a key or a favourite for them is
// saved gets none.
func TestNoKeyForSomebodyWhoMovesToAnotherCompanyMeanwhile(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		x := newKeysOfAna(t, db, []any{})
		calls, err := calling.New(db, "a-test-secret-of-length")
		if err != nil {
			t.Fatal(err)
		}
		move := func(department int64) func(tx *store.Tx) error {
			return func(tx *store.Tx) error {
				ben, err := calling.GetExtension(t.Context(), tx, x.ben)
				if err != nil {
					return err
				}
				ben.DepartmentID = department
				_, err = calls.UpdateExtension(t.Context(), tx, ben)
				return err
			}
		}
		a, err := inTheMiddle(t, db, move(keyID(t, x.sales)), nothing, func() answer { return x.save([]any{blf(x.ben, "Ben")}) })
		if err != nil || a.status != 412 {
			t.Errorf("the save of a key: %v, %d %s", err, a.status, a.raw)
		}
		if err := db.InTx(t.Context(), move(x.main)); err != nil {
			t.Fatal(err)
		}
		a, err = inTheMiddle(t, db, move(keyID(t, x.sales)), nothing, func() answer {
			return x.ana.do("PUT", "/api/me/favourites", map[string]any{"items": []any{map[string]any{"extension_id": strconv.FormatInt(x.ben, 10), "label": "Ben"}}})
		})
		if err != nil || a.status != 400 || a.code() != "key_target_hidden" {
			t.Errorf("the save of a favourite: %v, %d %s", err, a.status, a.raw)
		}
		if after, err := presence.Keys(t.Context(), db, keyID(t, x.device)); err != nil || len(after) != 0 {
			t.Errorf("the keys afterwards: %+v %v", after, err)
		}
	})
}

// Nor does a device whose own extension moves to another company meanwhile,
// also when it had no keys whose change would show it.
func TestNoKeyOnADeviceThatMovesToAnotherCompanyMeanwhile(t *testing.T) {
	for name, save := range map[string]func(x keysOfAna) answer{
		"a key": func(x keysOfAna) answer {
			return x.owner.do("PUT", "/api/devices/"+x.device+"/keys", map[string]any{"keys": []any{blf(x.ben, "Ben")}})
		},
		"a favourite": func(x keysOfAna) answer {
			return x.ana.do("PUT", "/api/me/favourites", map[string]any{"items": []any{map[string]any{"extension_id": strconv.FormatInt(x.ben, 10), "label": "Ben"}}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				x := newKeysOfAna(t, db, []any{})
				a, err := inTheMiddle(t, db, func(tx *store.Tx) error {
					// As UpdateExtension does it, but Ana keeps her extension
					if _, err := tx.Exec(t.Context(), `SELECT id FROM extensions WHERE id = ?`+tx.Pick("", " FOR NO KEY UPDATE"), x.ext); err != nil {
						return err
					}
					_, err := tx.Exec(t.Context(), `UPDATE extensions SET department_id = ? WHERE id = ?`, keyID(t, x.sales), x.ext)
					return err
				}, nothing, func() answer { return save(x) })
				if err != nil || a.status == 200 {
					t.Errorf("the save: %v, %d %s", err, a.status, a.raw)
				}
				if after, err := presence.Keys(t.Context(), db, keyID(t, x.device)); err != nil || len(after) != 0 {
					t.Errorf("the keys afterwards: %+v %v", after, err)
				}
			})
		})
	}
}

func writeFavourites(t *testing.T, _ *store.DB, x keysOfAna, tx *store.Tx) error {
	_, err := presence.SyncFavouritesToWebDevices(t.Context(), tx, x.ext, []presence.Favourite{{ExtensionID: x.cem, Label: "Cem"}})
	return err
}

// Whoever else writes keys or favourites waits for a save of the keys, and the
// two never wait for each other.
func TestASaveOfKeysAndOtherWritersDoNotLockEachOtherOut(t *testing.T) {
	favourites := func(x keysOfAna) answer {
		return x.ana.do("PUT", "/api/me/favourites", map[string]any{"items": []any{map[string]any{"extension_id": strconv.FormatInt(x.cem, 10), "label": "Cem"}}})
	}
	move := func(x keysOfAna) answer {
		return x.owner.do("PATCH", "/api/extensions/"+strconv.FormatInt(x.ben, 10), map[string]any{"department_id": x.sales})
	}
	for _, c := range []struct {
		name string
		// had: the device had a key for Ben before, keeps: the save has one too
		had, keeps bool
		other      func(x keysOfAna) answer
		want       []string
	}{
		{"favourites", true, true, favourites, []string{"line ", "blf Cem"}},
		{"favourites of a device without keys", false, true, favourites, []string{"line ", "blf Cem"}},
		{"a move to another company", true, true, move, []string{"line ", "none "}},
		{"a move to another company as the key goes", true, false, move, []string{"line "}},
		{"the deletion of an extension", true, true, func(x keysOfAna) answer {
			return x.owner.do("DELETE", "/api/extensions/"+strconv.FormatInt(x.ben, 10), nil)
		}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				x := newKeysOfAna(t, db, []any{})
				if c.had {
					x.save([]any{blf(x.ben, "Ben")}).want(t, 200, "ana's keys")
				}
				device := keyID(t, x.device)
				ctx := context.WithoutCancel(t.Context())
				keys, targets := []presence.Key{{Position: 1, Kind: presence.KeyLine, Line: 1}}, map[int64]int64{}
				if c.keeps {
					keys = append(keys, presence.Key{Position: 2, Kind: presence.KeyBLF, Label: "Ben again", ExtensionID: &x.ben, Line: 1})
					targets[x.ben] = x.main
				}
				// The save in slow motion: its first half, the other writer, its second half
				a, err := inTheMiddle(t, db, func(tx *store.Tx) error {
					if _, err := presence.HoldTargets(ctx, tx, targets); err != nil {
						return err
					}
					if err := routeutil.LockRow(ctx, tx, "devices", device); err != nil {
						return err
					}
					return presence.HoldKeys(ctx, tx, device)
				}, func(tx *store.Tx) error {
					if err := presence.SetKeys(ctx, tx, device, keys); err != nil {
						return err
					}
					return presence.SyncFavouritesFromKeys(ctx, tx, x.account, keys)
				}, func() answer { return c.other(x) })
				if err != nil {
					t.Errorf("the save: %v", err)
				}
				if a.status != 200 {
					t.Errorf("the other writer: %d %s", a.status, a.raw)
				}
				if c.want == nil {
					return
				}
				// The other one came second, and changed what the save had written
				after, err := presence.Keys(t.Context(), db, device)
				if err != nil {
					t.Fatal(err)
				}
				var got []string
				for _, k := range after {
					got = append(got, string(k.Kind)+" "+k.Label)
				}
				if !slices.Equal(got, c.want) {
					t.Errorf("the keys afterwards: %q, want %q", got, c.want)
				}
			})
		})
	}
}
