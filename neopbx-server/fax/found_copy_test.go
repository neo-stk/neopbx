package fax

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// After a restore a fax goes back to its box from a copy this server made, also
// from one made before the name had the server's code. The document on the server
// does not say whose it is, so another file beside it does not either (#2945).
func TestOnlyCopiesThisServerMadeGoBackToAFaxBox(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		_, b := f.sender()
		dir := f.archived(func(x *Settings) { x.ArchiveAfterDays = 0 })
		target, _ := parseID(f.s.Settings().ArchiveTargetID)
		var faxes []Fax
		for range 4 {
			x, err := GetFax(f.ctx, db, f.document(b, StatusReceived, 2))
			if err != nil {
				t.Fatal(err)
			}
			faxes = append(faxes, x)
		}
		genuine, older, onServer, damaged := faxes[0], faxes[1], faxes[2], faxes[3]
		if n, err := f.s.RunArchive(f.ctx); n != len(faxes) || err != nil {
			t.Fatalf("copied %d, %v", n, err)
		}
		code := regexp.MustCompile("-code[0-9a-f]{64}")
		rename := func(from, to string) {
			t.Helper()
			if err := os.Rename(filepath.Join(dir, from), filepath.Join(dir, to)); err != nil {
				t.Fatal(err)
			}
		}
		old := code.ReplaceAllString(nameOfCopy(older), "")
		rename(nameOfCopy(older), old)
		if _, err := db.Exec(f.ctx, `UPDATE faxes SET archive_name = ? WHERE id = ?`, old, older.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.RunArchive(f.ctx); err != nil {
			t.Fatal(err)
		}

		if _, err := db.Exec(f.ctx, `DELETE FROM faxes`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(f.ctx, `UPDATE fax_boxes SET created_at = ?`, store.TimeValue(f.now.AddDate(0, 0, -60))); err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(f.s.removeFolder(genuine.file), f.s.removeFolder(older.file),
			os.WriteFile(f.s.document(damaged.file), []byte("%PDF-1.4 tesT"), 0o640),
			os.WriteFile(filepath.Join(f.s.o.MediaDir, Dir, copies.Marker), nil, 0o640)); err != nil {
			t.Fatal(err)
		}
		at := f.now.Add(-2 * time.Hour)
		for _, x := range []Fax{onServer, damaged} {
			if err := os.Chtimes(f.s.folder(x.file), at, at); err != nil {
				t.Fatal(err)
			}
		}
		// One on the server whose copy is gone, with another file in its place
		theirs := code.ReplaceAllString(nameOfCopy(onServer), "")
		rename(nameOfCopy(onServer), theirs)
		stray := strings.Replace(nameOfCopy(genuine), genuine.file, strings.Repeat("a1", 16), 1)
		if err := os.WriteFile(filepath.Join(dir, stray), []byte("%PDF-1.4 test"), 0o600); err != nil {
			t.Fatal(err)
		}

		gap := found.Gap{From: f.now.AddDate(0, 0, -30), SeenAt: f.now, Until: f.now.Add(found.KeepFor)}
		items := map[string]found.Item{}
		list, not, err := f.s.Found().Find(f.ctx, gap, []found.TargetRef{{ID: target, Name: "NAS"}})
		if err != nil || len(not) != 0 || len(list) != 5 {
			t.Fatalf("listed are %+v, not looked at %v, %v", list, not, err)
		}
		for _, it := range list {
			items[strings.TrimPrefix(it.ID, found.KindFax+":")] = it
		}
		for _, token := range []string{onServer.file, strings.Repeat("a1", 16)} {
			it := items[token]
			if it.CanAdopt || it.Into != "" || it.Reason != found.ReasonUnproven {
				t.Errorf("a file this server did not archive is listed as %+v", it)
			}
			if err := f.s.Found().Adopt(f.ctx, gap, it); !errors.Is(err, found.ErrChanged) {
				t.Errorf("it is taken back: %v", err)
			}
		}
		for _, x := range []Fax{genuine, older, damaged} {
			it := items[x.file]
			if !it.CanAdopt || it.Reason != "" {
				t.Errorf("a copy this server made is listed as %+v", it)
				continue
			}
			if err := f.s.Found().Adopt(f.ctx, gap, it); err != nil {
				t.Errorf("a copy this server made is not taken back: %v", err)
				continue
			}
			if pdf, err := os.ReadFile(f.s.document(x.file)); err != nil || string(pdf) != "%PDF-1.4 test" {
				t.Errorf("the document is %q, %v", pdf, err)
			}
		}
	})
}
