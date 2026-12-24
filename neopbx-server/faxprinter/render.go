package faxprinter

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
)

// pdfDrawer draws a PDF's pages as PNG files into a folder and answers how many there are.
type pdfDrawer interface {
	warmUp() error
	render(pdf, out string, maxPages int) (int, error)
}

// maxPagePixels is the largest page drawn: an A1 sheet at the spool's resolution. A page can claim to
// be a kilometre wide, and would take all the memory there is.
const maxPagePixels = 32 << 20

var errPageTooLarge = errors.New("faxprinter: a page is too large")

// pagePixels is a page's size in pixels at dpi; Windows counts a page's size 96 to the inch.
func pagePixels(width, height, dpi float64) (uint32, uint32, error) {
	w, h := math.RoundToEven(width/96*dpi), math.RoundToEven(height/96*dpi)
	if !(w >= 0 && h >= 0) || max(w, 1)*max(h, 1) > maxPagePixels {
		return 0, 0, errPageTooLarge
	}
	return uint32(max(w, 1)), uint32(max(h, 1)), nil
}

// ServeRender is the program's "render" command on Windows, a process of its own for each printout: a
// PDF that breaks the renderer breaks nothing else. It loads Windows' renderer, says READY, and draws
// the one printout the next line of its input names: the PDF and the folder, split by a tab, which no
// Windows path has. It prints PAGES and their number, TOOMANY, or FAILED and the reason. Without a
// line it ends.
func ServeRender(in io.Reader, out io.Writer) {
	serveRender(in, out, newDrawer)
}

func serveRender(in io.Reader, out io.Writer, load func() (pdfDrawer, error)) {
	failed := func(err error) { fmt.Fprintln(out, "FAILED", strings.Join(strings.Fields(err.Error()), " ")) }
	r, err := load()
	if err == nil {
		err = r.warmUp()
	}
	if err != nil {
		failed(err)
		return
	}
	fmt.Fprintln(out, "READY")
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && line == "" {
		return
	}
	pdf, folder, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "\t")
	if !ok || pdf == "" || folder == "" {
		failed(errors.New("no printout named"))
		return
	}
	switch n, err := r.render(pdf, folder, MaxPages); {
	case errors.Is(err, ErrSpoolTooManyPages):
		fmt.Fprintln(out, "TOOMANY")
	case err != nil:
		failed(err)
	default:
		fmt.Fprintln(out, "PAGES", n)
	}
}
