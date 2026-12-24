//go:build calls

package faxcalls_test

import (
	"bytes"
	"compress/zlib"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp/ipptest"
)

// A fax from outside comes over the carrier into a box that prints, and the
// page the printer gets is the page the fax machine sent.
func TestAFaxFromOutsideComesOutOfThePrinter(t *testing.T) {
	t.Parallel()
	f := newFaxServer(t)
	// The same folder in the test's container and in Asterisk's
	spool := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(spool, fax.Dir), 0o755))
	f.s = fax.New(fax.Options{DB: f.db, MediaDir: t.TempDir(), SpoolDir: spool, Now: time.Now})
	p := ipptest.New(t, false)
	address := p.Address()
	printer, err := f.s.PreparePrinter(f.ctx, fax.Printer{}, fax.PrinterInput{Address: &address})
	must(t, err)
	must(t, f.db.InTx(f.ctx, func(tx *store.Tx) error {
		id, err := fax.SavePrinter(f.ctx, tx, printer, time.Now())
		if err != nil {
			return err
		}
		f.box.PrinterID = &id
		return fax.UpdateBox(f.ctx, tx, f.box, time.Now())
	}))
	must(t, f.s.Reload(f.ctx))

	setup := faxSetup(true, nil, func(r *engine.Routing) {
		d := r.DIDs[carriersim.AddressDID(5)]
		d.Destination.ID = strconv.FormatInt(f.box.ID, 10)
		r.DIDs[d.Number] = d
	})
	setup.Extend = func(_ *calls.PBX, dests *engine.Destinations, dir engine.Directory) engine.Directory {
		dests.Register(engine.DestinationFax, f.s.Resolver())
		return dir
	}
	pbx := calls.Start(t, setup)
	ctx := faxContext(t)
	folder := path.Join(spool, fax.Dir)
	if out, code, err := pbx.Asterisk.Exec(ctx, "sh", "-c", "mkdir -p "+folder+" && chmod 777 "+folder); err != nil || code != 0 {
		t.Fatal(out, err)
	}
	page, tiff := testPage(t)
	key, err := pbx.Carrier.SendFax(ctx, carriersim.FaxRequest{Trunk: carriersim.Address, To: carriersim.AddressDID(5), From: "+493023125701", Pages: tiff})
	must(t, err)
	_, err = pbx.Carrier.WaitRecord(ctx, func(rec carriersim.Record) bool { return rec.Key == key && rec.Fax != nil })
	must(t, err)
	pbx.AssertIdle(ctx)

	// The server reads Asterisk's spool folder; here they are two containers
	out, code, err := pbx.Asterisk.Exec(ctx, "ls", folder)
	if name := strings.TrimSpace(out); err != nil || code != 0 || !strings.HasSuffix(name, ".tif") {
		t.Fatalf("the spool holds %q: %v", name, err)
	} else {
		data, err := sandbox.ReadBinary(ctx, pbx.Asterisk, path.Join(folder, name))
		must(t, err)
		must(t, os.WriteFile(filepath.Join(spool, fax.Dir, name), data, 0o600))
	}
	f.s.RunOnce(ctx)
	var x fax.Fax
	for x.Print == nil || x.Print.State != fax.PrintPrinted {
		_, err := f.s.PrintOnce(ctx)
		must(t, err)
		select {
		case <-ctx.Done():
			t.Fatalf("the fax is %+v, its print %+v", x, x.Print)
		case <-time.After(200 * time.Millisecond):
		}
		x = f.get(1)
	}
	if x.Status != fax.StatusReceived || p.Count() != 1 {
		t.Fatalf("the fax is %s, %d came out", x.Status, p.Count())
	}
	pictures := printedPicture.FindAllSubmatchIndex(p.Printed[0], -1)
	if len(pictures) != 1 {
		t.Fatalf("%d pages printed", len(pictures))
	}
	number := func(i int) int {
		n, err := strconv.Atoi(string(p.Printed[0][pictures[0][i]:pictures[0][i+1]]))
		must(t, err)
		return n
	}
	got := document.NewPage(number(2), number(4), page.XRes, page.YRes)
	zr, err := zlib.NewReader(bytes.NewReader(p.Printed[0][pictures[0][1]:]))
	must(t, err)
	_, err = io.ReadFull(zr, got.Bits)
	must(t, err)
	if msg := pageDiffers(page, got); msg != "" {
		t.Errorf("the printed page: %s", msg)
	}
}

// printedPicture is a page's picture in the PDF the printer gets.
var printedPicture = regexp.MustCompile(`/Subtype /Image /Width ([0-9]+) /Height ([0-9]+) [^>]*/Filter /FlateDecode /Length [0-9]+ >>\nstream\n`)
