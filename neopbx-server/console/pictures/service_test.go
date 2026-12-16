package pictures_test

import (
	"bytes"
	"context"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func plain(c color.Color) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for i := 0; i < 32*32; i++ {
		img.Set(i%32, i/32, c)
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func account(t *testing.T, db *store.DB, name string) int64 {
	t.Helper()
	var id int64
	err := db.InTx(context.Background(), func(tx *store.Tx) error {
		var err error
		id, err = authn.CreateAccount(context.Background(), tx, signinproof.ForTest(), authn.NewAccount{Username: name}, time.Now())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func version(t *testing.T, db *store.DB, id int64) pictures.Row {
	t.Helper()
	r, _, err := pictures.Get(context.Background(), db, id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// take runs one taking and waits for it.
func take(s *pictures.Service, id int64, source string, data []byte, err error) int {
	calls := 0
	s.Take(id, source, pictures.Ref(source, data), func(context.Context) ([]byte, error) { calls++; return data, err })
	s.Wait()
	return calls
}

func TestTheOwnPictureWinsAndARemovedOneIsNotTakenAgainUntilItChanges(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s := pictures.New(db, nil)
		id := account(t, db, "mira.novak")
		red, blue, green := plain(color.NRGBA{R: 200, A: 255}), plain(color.NRGBA{B: 200, A: 255}), plain(color.NRGBA{G: 200, A: 255})

		take(s, id, pictures.SourceProvider, red, nil)
		first := version(t, db, id)
		if first.Version == "" || first.Source != pictures.SourceProvider {
			t.Fatalf("provider's picture: %+v", first)
		}
		// The same claim again is not fetched again
		if n := take(s, id, pictures.SourceProvider, red, nil); n != 0 {
			t.Errorf("the same picture was fetched %d times", n)
		}

		// The person's upload wins over a changed provider picture
		own, err := pictures.Make(blue, pictures.MaxUploadBytes)
		if err != nil {
			t.Fatal(err)
		}
		if err := pictures.Put(ctx, db, id, pictures.SourceUpload, own, "", time.Now()); err != nil {
			t.Fatal(err)
		}
		if n := take(s, id, pictures.SourceProvider, green, nil); n != 0 {
			t.Errorf("a picture was fetched over the person's own")
		}
		if r := version(t, db, id); r.Version != own.Version || r.Source != pictures.SourceUpload {
			t.Fatalf("own picture: %+v", r)
		}

		// Removed: the provider's picture it saw last is not taken again
		if removed, err := pictures.Remove(ctx, db, id, time.Now()); err != nil || !removed {
			t.Fatalf("remove: %v %v", removed, err)
		}
		take(s, id, pictures.SourceProvider, green, nil)
		if r := version(t, db, id); r.Version != "" {
			t.Fatalf("a removed picture came back: %+v", r)
		}
		// until the provider's changes
		take(s, id, pictures.SourceProvider, red, nil)
		if r := version(t, db, id); r.Version != first.Version || r.Source != pictures.SourceProvider {
			t.Fatalf("the changed provider picture: %+v", r)
		}
	})
}

func TestAPictureThatCannotBeFetchedLeavesTheOldOne(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		s := pictures.New(db, nil)
		id := account(t, db, "ben.schulz")
		take(s, id, pictures.SourceProvider, plain(color.NRGBA{R: 200, A: 255}), nil)
		before := version(t, db, id)
		// The host is down: kept, and tried again at the next sign-in
		other := plain(color.NRGBA{B: 200, A: 255})
		take(s, id, pictures.SourceProvider, other, pictures.ErrFetch)
		if r := version(t, db, id); r.Version != before.Version {
			t.Fatalf("after a failed fetch: %+v", r)
		}
		if n := take(s, id, pictures.SourceProvider, other, pictures.ErrFetch); n != 1 {
			t.Errorf("a failed fetch was not tried again (%d)", n)
		}
		// An SVG is refused for good: not tried again until it changes
		svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)
		take(s, id, pictures.SourceProvider, svg, nil)
		if n := take(s, id, pictures.SourceProvider, svg, nil); n != 0 {
			t.Errorf("a refused picture was read again")
		}
		if r := version(t, db, id); r.Version != before.Version {
			t.Fatalf("after a refused picture: %+v", r)
		}
	})
}

func TestTheSwitchStopsTakingAndRemovesWhatWasTaken(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		s := pictures.New(db, nil)
		a, b := account(t, db, "eva.lang"), account(t, db, "tom.berg")
		take(s, a, pictures.SourceDirectory, plain(color.NRGBA{R: 200, A: 255}), nil)
		own, _ := pictures.Make(plain(color.NRGBA{G: 200, A: 255}), pictures.MaxUploadBytes)
		_ = pictures.Put(ctx, db, b, pictures.SourceUpload, own, "", time.Now())
		if _, err := db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, '0', ?)`, pictures.KeyFromSignIn,
			store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		if on, err := pictures.FromSignIn(ctx, db); on || err != nil {
			t.Fatalf("switch: %v %v", on, err)
		}
		if n, err := pictures.RemoveTaken(ctx, db, time.Now()); n != 1 || err != nil {
			t.Fatalf("removed %d: %v", n, err)
		}
		if n := take(s, a, pictures.SourceDirectory, plain(color.NRGBA{B: 200, A: 255}), nil); n != 0 {
			t.Errorf("a picture was taken with the switch off")
		}
		if version(t, db, a).Version != "" || version(t, db, b).Version != own.Version {
			t.Error("the switch took the wrong pictures away")
		}
	})
}

func TestThePictureGoesWithTheAccount(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		id := account(t, db, "lea.kraus")
		own, _ := pictures.Make(plain(color.NRGBA{G: 200, A: 255}), pictures.MaxUploadBytes)
		if err := pictures.Put(ctx, db, id, pictures.SourceUpload, own, "", time.Now()); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `DELETE FROM accounts WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM account_pictures`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("pictures left: %d %v", n, err)
		}
	})
}
