package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/fax"
	"github.com/neo-stk/neopbx/neopbx-server/fax/document"
)

// A seeded fax that waits to be sent or may go again keeps the TIFF the
// server sends, as a fax queued through the console does; a received or
// sent one keeps only its PDF.
func TestSeededFaxesKeepThePagesToSend(t *testing.T) {
	old := mediaDir
	mediaDir = t.TempDir()
	t.Cleanup(func() { mediaDir = old })

	pdf, pages, tif, err := faxPDF("Fax\n\nTo: Hotel am See", true, true)
	if err != nil || pages != 2 || tif == nil {
		t.Fatalf("faxPDF: %d pages, tif %d bytes, %v", pages, len(tif), err)
	}
	token, err := writeFaxFile(pdf, tif)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(mediaDir, fax.Dir, token, "fax.tif"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	if _, err := document.ReadTIFF(data, document.ReceiveLimits, func(*document.Page) error { n++; return nil }); err != nil || n != 2 {
		t.Fatalf("the kept TIFF has %d pages: %v", n, err)
	}

	pdf, _, tif, err = faxPDF("Delivery note", false, false)
	if err != nil || tif != nil {
		t.Fatalf("a fax without pages to send got a TIFF: %v", err)
	}
	token, err = writeFaxFile(pdf, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(mediaDir, fax.Dir, token, "fax.tif")); !os.IsNotExist(err) {
		t.Fatalf("fax.tif of a received fax: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mediaDir, fax.Dir, token, "fax.pdf")); err != nil {
		t.Fatal(err)
	}
}
