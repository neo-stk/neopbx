package fax

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A fax whose document is gone from the server opens from its copy in the
// archive, and the document is back afterwards. A copy that is another file, or
// that has another box in its name, does not open (#2903).
func TestAFaxWhoseDocumentIsGoneOpensFromItsCopy(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		_, b := f.sender()
		dir := f.archived(func(x *Settings) { x.ArchiveAfterDays = 0 })
		id := f.document(b, StatusReceived, 2)
		if n, err := f.s.RunArchive(f.ctx); n != 1 || err != nil {
			t.Fatalf("copied %d, %v", n, err)
		}
		x, err := GetFax(f.ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		copied, _ := filepath.Glob(filepath.Join(dir, "*.pdf"))
		if len(copied) != 1 {
			t.Fatalf("the target holds %v", copied)
		}
		lose := func() {
			t.Helper()
			if err := f.s.removeFolder(x.file); err != nil {
				t.Fatal(err)
			}
		}
		lose()
		// The admin's word that the folder without its files is the right one
		if err := os.WriteFile(filepath.Join(f.s.o.MediaDir, Dir, copies.Marker), nil, 0o640); err != nil {
			t.Fatal(err)
		}
		if pdf, err := f.s.Document(f.ctx, x); err != nil || string(pdf) != "%PDF-1.4 test" {
			t.Errorf("from the copy: %q, %v", pdf, err)
		}
		if _, err := os.Stat(filepath.Join(f.s.folder(x.file), pdfName)); err != nil {
			t.Errorf("the document is not back: %v", err)
		}
		lose()
		if err := os.WriteFile(copied[0], []byte("%PDF-1.4 tesT"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Document(f.ctx, x); !errors.Is(err, ErrNoDocument) {
			t.Errorf("another file opens: %v", err)
		}
		name := filepath.Base(copied[0])
		theirs := strings.Replace(name, "-box"+idText(b.ID)+"-", "-box999-", 1)
		if err := os.WriteFile(filepath.Join(filepath.Dir(copied[0]), theirs), []byte("%PDF-1.4 test"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(f.ctx, `UPDATE faxes SET archive_name = ?`, theirs); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Document(f.ctx, x); !errors.Is(err, ErrNoDocument) {
			t.Errorf("another box's copy opens: %v", err)
		}
		if _, err := os.Stat(f.s.folder(x.file)); !os.IsNotExist(err) {
			t.Errorf("a document that is not the fax was put on the server: %v", err)
		}
	})
}
