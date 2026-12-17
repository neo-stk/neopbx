package faxprinter

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// generic hides an image's type, so grayOfImage reads it through At.
type generic struct{ image.Image }

// The drawn pages' usual images give the same gray read directly as through
// At, also half transparent and on an offset rectangle.
func TestGrayOfImageReadsTheUsualImagesAsAtDoes(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	rect := image.Rect(3, 5, 3+37, 5+29)
	rgba, nrgba, gray := image.NewRGBA(rect), image.NewNRGBA(rect), image.NewGray(rect)
	for i := range nrgba.Pix {
		nrgba.Pix[i] = uint8(r.IntN(256))
	}
	for i := 0; i < len(rgba.Pix); i += 4 {
		a := uint8(r.IntN(256))
		// Premultiplied: no colour above its alpha
		rgba.Pix[i], rgba.Pix[i+1], rgba.Pix[i+2], rgba.Pix[i+3] = uint8(r.IntN(int(a)+1)), uint8(r.IntN(int(a)+1)), uint8(r.IntN(int(a)+1)), a
	}
	for i := range gray.Pix {
		gray.Pix[i] = uint8(r.IntN(256))
	}
	for name, img := range map[string]image.Image{"RGBA": rgba, "NRGBA": nrgba, "Gray": gray} {
		fast, slow := grayOfImage(img), grayOfImage(generic{img})
		if fast.Width != slow.Width || fast.Height != slow.Height || !slices.Equal(fast.Pix, slow.Pix) {
			t.Errorf("%s: read directly %dx%d differs from At", name, fast.Width, fast.Height)
		}
	}
}

// Pages made several at a time come in their order; a page that fails or
// too many pages refuse the printout.
func TestAPrintoutsPagesMadeSeveralAtATimeKeepTheirOrder(t *testing.T) {
	made := make([]*document.Page, MaxPages+1)
	for i := range 23 {
		g := &document.Gray{Width: 8, Height: 8, Pix: make([]uint8, 64)}
		made[i] = FaxPage(GrayPage{g, SpoolDPI, SpoolDPI})
	}
	page := func(i int) (*document.Page, error) {
		// The later pages take less time: made in parallel, they end first
		time.Sleep(time.Duration(23-min(i, 23)) * time.Millisecond)
		return made[min(i, 22)], nil
	}
	p, err := printoutOfPages("letter", nil, 23, page)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Pages) != 23 || len(p.tiff) == 0 {
		t.Fatalf("%d pages, %d TIFF bytes", len(p.Pages), len(p.tiff))
	}
	for i, got := range p.Pages {
		if got != made[i] {
			t.Fatalf("page %d is not the page made %d-th", i, i)
		}
	}
	broken := errors.New("unreadable page")
	if _, err := printoutOfPages("letter", nil, 23, func(i int) (*document.Page, error) {
		if i == 17 {
			return nil, broken
		}
		return page(i)
	}); !errors.Is(err, broken) {
		t.Errorf("a failed page gave %v", err)
	}
	if _, err := printoutOfPages("letter", nil, MaxPages+1, page); !errors.Is(err, ErrTooManyPages) {
		t.Errorf("too many pages gave %v", err)
	}
}

// A long printout's first page is there for the fax window while the
// renderer still draws the rest (#2157).
func TestAPrintoutsFirstPageShowsWhileTheRestIsDrawn(t *testing.T) {
	dir := t.TempDir()
	page := pngPage(t, framedPage(1, 1, SpoolDPI, 1))
	jobs := NewJobs()
	drawing, finish := make(chan struct{}), make(chan struct{})
	spool := &Spool{Dir: dir, Jobs: jobs, Render: func(pdf, out string) ([]string, error) {
		var files []string
		for i := range 3 {
			f := filepath.Join(out, fmt.Sprintf("page-%04d.png", i))
			if err := os.WriteFile(f, page, 0o600); err != nil {
				return nil, err
			}
			files = append(files, f)
			if i == 1 {
				close(drawing)
				<-finish
			}
		}
		return files, nil
	}}
	pdf := filepath.Join(dir, "printout-1-1.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	work := jobs.begin()
	jobs.accept(work, nil)
	// What the app reads: the event stream
	_, _, events, unsubscribe := jobs.subscribe()
	defer unsubscribe()
	taken := make(chan struct{})
	go func() { spool.take(pdf, work); close(taken) }()
	<-drawing
	var first []byte
	for deadline := time.Now().Add(5 * time.Second); first == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no first page while the rest was drawn")
		}
		first = jobs.PendingPreview(work.id)
	}
	if _, err := png.Decode(bytes.NewReader(first)); err != nil {
		t.Fatalf("the first page is no PNG: %v", err)
	}
	jobs.mu.Lock()
	views := jobs.viewsLocked()
	jobs.mu.Unlock()
	if len(views) != 1 || views[0].State != "pending" || !views[0].Preview {
		t.Fatalf("views while drawing: %+v", views)
	}
	streamed, _ := events()
	told := slices.ContainsFunc(streamed, func(e Event) bool {
		return slices.ContainsFunc(e.Jobs, func(v jobView) bool { return v.ID == work.id && v.Preview })
	})
	if !told {
		t.Errorf("the app's stream did not hear of the first page: %+v", streamed)
	}
	close(finish)
	<-taken
	if list := jobs.List(); len(list) != 1 || len(list[0].Pages) != 3 {
		t.Fatalf("printouts after the drawing: %v", list)
	}
	if jobs.PendingPreview(work.id) != nil {
		t.Error("a listed printout still has a first page on its way")
	}
}

// A one-page printout's page shows as soon as it is drawn, before it turns
// into a fax page, and a page still being written is looked at again
// instead of given up (#2286).
func TestAPagesPreviewShowsAsSoonAsItIsWritten(t *testing.T) {
	dir := t.TempDir()
	page := pngPage(t, framedPage(1, 1, SpoolDPI, 1))
	jobs := NewJobs()
	halfway, written, finish := make(chan struct{}), make(chan struct{}), make(chan struct{})
	spool := &Spool{Dir: dir, Jobs: jobs, Render: func(pdf, out string) ([]string, error) {
		f := filepath.Join(out, "page-0000.png")
		// Half the file first, as a renderer that writes it in place leaves it for a moment
		if err := os.WriteFile(f, page[:len(page)/2], 0o600); err != nil {
			return nil, err
		}
		close(halfway)
		time.Sleep(150 * time.Millisecond)
		if err := os.WriteFile(f, page, 0o600); err != nil {
			return nil, err
		}
		close(written)
		// The renderer has not said it is done yet: one page, no second one behind it
		<-finish
		return []string{f}, nil
	}}
	pdf := filepath.Join(dir, "printout-1-1.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	work := jobs.begin()
	jobs.accept(work, nil)
	taken := make(chan struct{})
	go func() { spool.take(pdf, work); close(taken) }()
	<-halfway
	if jobs.PendingPreview(work.id) != nil {
		t.Fatal("half a page shown")
	}
	<-written
	var first []byte
	for deadline := time.Now().Add(2 * time.Second); first == nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the one page did not show before the renderer was done")
		}
		first = jobs.PendingPreview(work.id)
	}
	if _, err := png.Decode(bytes.NewReader(first)); err != nil {
		t.Fatalf("the first page is no PNG: %v", err)
	}
	close(finish)
	<-taken
	if list := jobs.List(); len(list) != 1 || len(list[0].Pages) != 1 {
		t.Fatalf("printouts after the drawing: %v", list)
	}
}

// Windows' warm renderer writes each page under another name and names it
// once complete, so a page named page-NNNN.png is always whole.
func TestTheWarmRendererNamesAPageOnlyOnceItIsWritten(t *testing.T) {
	script := WindowsWarmRenderScript(MaxPages)
	create := strings.Index(script, "File]::Create($part)")
	move := strings.Index(script, "File]::Move($part")
	dispose := strings.Index(script, "$stream.Dispose()")
	if create < 0 || move < 0 || !(create < dispose && dispose < move) {
		t.Fatalf("the page is not written as .part, closed, then named:\n%s", script)
	}
	if small, loop := strings.Index(script, "'first.part'"), strings.Index(script, "for ($i = 0"); small < 0 || small > loop {
		t.Error("the small first page is not drawn before the pages")
	}
	if strings.Contains(script, "File]::Create([System.IO.Path]::Combine(") {
		t.Error("a page is still created under its final name")
	}
}

// The first page's quick preview has the shape of the fax preview that takes
// its place once the printout is there, upright and on its side, so the
// page in the fax window keeps its size (#2286).
func TestTheQuickPreviewHasTheFaxPreviewsShape(t *testing.T) {
	for name, page := range map[string]testPage{
		"portrait":  framedPage(8.5, 11, SpoolDPI, 1),
		"landscape": framedPage(11, 8.5, SpoolDPI, 1),
	} {
		img, err := png.Decode(bytes.NewReader(pngPage(t, page)))
		if err != nil {
			t.Fatal(err)
		}
		g := grayOfImage(img)
		quick, err := png.Decode(bytes.NewReader(quickPreview(g, SpoolDPI, firstPreviewWidth)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		fax, err := png.Decode(bytes.NewReader(Preview(FaxPage(GrayPage{g, SpoolDPI, SpoolDPI}), document.FaxWidth)))
		if err != nil {
			t.Fatal(err)
		}
		q, f := quick.Bounds(), fax.Bounds()
		if q.Dx() != firstPreviewWidth {
			t.Errorf("%s: %d wide, want %d", name, q.Dx(), firstPreviewWidth)
		}
		ratio := func(r image.Rectangle) float64 { return float64(r.Dy()) / float64(r.Dx()) }
		if d := ratio(q) / ratio(f); d < 0.99 || d > 1.01 {
			t.Errorf("%s: quick preview %v, fax preview %v: not the same shape", name, q.Size(), f.Size())
		}
		// The page's frame sits at the same place in both, as a share of the preview
		edge := func(img image.Image) (float64, float64) {
			b := img.Bounds()
			top, left := -1, -1
			for y := 0; y < b.Dy() && top < 0; y++ {
				for x := 0; x < b.Dx(); x++ {
					if c, _, _, _ := img.At(x, y).RGBA(); c < 0x8000 {
						top, left = y, x
						break
					}
				}
			}
			return float64(top) / float64(b.Dy()), float64(left) / float64(b.Dx())
		}
		qt, ql := edge(quick)
		ft, fl := edge(fax)
		if math.Abs(qt-ft) > 0.01 || math.Abs(ql-fl) > 0.01 {
			t.Errorf("%s: the page starts at %.3f, %.3f in the quick preview and %.3f, %.3f in the fax preview", name, qt, ql, ft, fl)
		}
	}
}

// The first page Windows' warm renderer draws small shows before the full
// page is there.
func TestTheSmallFirstPageShowsBeforeThePages(t *testing.T) {
	dir := t.TempDir()
	small := pngPage(t, framedPage(8.5, 11, 100, 1))
	jobs := NewJobs()
	finish := make(chan struct{})
	spool := &Spool{Dir: dir, Jobs: jobs, Render: func(pdf, out string) ([]string, error) {
		if err := os.WriteFile(filepath.Join(out, firstPageFile), small, 0o600); err != nil {
			return nil, err
		}
		<-finish
		f := filepath.Join(out, "page-0000.png")
		return []string{f}, os.WriteFile(f, pngPage(t, framedPage(8.5, 11, SpoolDPI, 1)), 0o600)
	}}
	pdf := filepath.Join(dir, "printout-1-1.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	work := jobs.begin()
	jobs.accept(work, nil)
	taken := make(chan struct{})
	go func() { spool.take(pdf, work); close(taken) }()
	var first []byte
	for deadline := time.Now().Add(2 * time.Second); first == nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the small first page did not show before the pages")
		}
		first = jobs.PendingPreview(work.id)
	}
	img, err := png.Decode(bytes.NewReader(first))
	if err != nil || img.Bounds().Dx() != firstPreviewWidth {
		t.Errorf("first page preview: %v, %v", img.Bounds(), err)
	}
	close(finish)
	<-taken
	if list := jobs.List(); len(list) != 1 || len(list[0].Pages) != 1 {
		t.Fatalf("printouts after the drawing: %v", list)
	}
}

// Two prints in a row: the second's window never gets the first's page,
// only its own once it is drawn (#2286).
func TestTheNextPrintoutNeverShowsTheLastOnesPage(t *testing.T) {
	dir := t.TempDir()
	jobs := NewJobs()
	pages := map[string][]byte{
		"first":  pngPage(t, framedPage(8.5, 11, firstPageDPI, 1)),
		"second": pngPage(t, framedPage(4, 6, firstPageDPI, 2)),
	}
	gate := make(chan struct{})
	var printing string
	spool := &Spool{Dir: dir, Jobs: jobs, Render: func(pdf, out string) ([]string, error) {
		if printing == "second" {
			<-gate
		}
		if err := os.WriteFile(filepath.Join(out, firstPageFile), pages[printing], 0o600); err != nil {
			return nil, err
		}
		time.Sleep(100 * time.Millisecond)
		f := filepath.Join(out, "page-0000.png")
		return []string{f}, os.WriteFile(f, pngPage(t, framedPage(1, 1, SpoolDPI, 1)), 0o600)
	}}
	take := func(name string) (*admission, chan struct{}) {
		printing = name
		pdf := filepath.Join(dir, "printout-"+name+".pdf")
		if err := os.WriteFile(pdf, []byte("%PDF"), 0o600); err != nil {
			t.Fatal(err)
		}
		work := jobs.begin()
		jobs.accept(work, nil)
		done := make(chan struct{})
		go func() { spool.take(pdf, work); close(done) }()
		return work, done
	}
	_, done := take("first")
	<-done
	second, done := take("second")
	time.Sleep(150 * time.Millisecond)
	if got := jobs.PendingPreview(second.id); got != nil {
		t.Fatal("the second printout has a page before its own is drawn")
	}
	close(gate)
	var got []byte
	for deadline := time.Now().Add(2 * time.Second); got == nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the second printout's page did not show")
		}
		got = jobs.PendingPreview(second.id)
	}
	own, err := png.Decode(bytes.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	img, _ := png.Decode(bytes.NewReader(pages["second"]))
	want, _ := png.Decode(bytes.NewReader(quickPreview(grayOfImage(img), firstPageDPI, firstPreviewWidth)))
	if !bytes.Equal(own.(*image.Gray).Pix, want.(*image.Gray).Pix) {
		t.Error("the second printout shows another page than its own")
	}
	<-done
}
