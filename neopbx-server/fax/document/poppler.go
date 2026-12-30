package document

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Rasterizer draws the pages of a PDF as gray images.
type Rasterizer interface {
	// Rasterize draws the pages at dpi and hands each to each, first page
	// first. A PDF with more than maxPages pages, or a page larger than
	// maxInches on a side, fails with ErrTooLarge; one that does not read
	// with ErrCorrupt.
	Rasterize(ctx context.Context, pdf []byte, dpi, maxPages int, maxInches float64, each func(*Gray) error) error
}

// Poppler draws PDFs with poppler's pdfinfo and pdftoppm. Each run starts
// through Self with LimitedExecArg, so it gets CPU, memory and file size
// limits before the program starts, works in a folder of its own that is
// removed afterwards, gets an empty environment and ends at Timeout.
type Poppler struct {
	// Self is the server's binary (os.Executable), or a test binary whose
	// TestMain calls MaybeLimitedExec.
	Self string
	// TempDir holds the run folders; empty means os.TempDir.
	TempDir string
	// Timeout ends one program run; zero means 60 seconds.
	Timeout time.Duration
	// Limit is what one run may use; the zero value means 60 CPU seconds,
	// 1 GiB of memory and 512 MiB per file.
	Limit Limit
}

// Available reports whether pdfinfo and pdftoppm are installed.
func (p Poppler) Available() bool {
	for _, prog := range []string{"pdfinfo", "pdftoppm"} {
		if _, err := exec.LookPath(prog); err != nil {
			return false
		}
	}
	return p.Self != ""
}

func (p Poppler) run(ctx context.Context, dir string, prog string, args ...string) ([]byte, error) {
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	lim := p.Limit
	if lim.CPUSeconds == 0 {
		lim = Limit{CPUSeconds: 60, MemoryBytes: 1 << 30, FileBytes: 512 << 20}
	}
	path, err := exec.LookPath(prog)
	if err != nil {
		return nil, ErrNoRasterizer
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.Self, limitedArgs(lim, path, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &limitedBuffer{b: &stdout, max: 1 << 20}
	cmd.Stderr = &limitedBuffer{b: &stderr, max: 64 << 10}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%w: %s took longer than %s", ErrTooLarge, prog, timeout)
		}
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return nil, fmt.Errorf("%w: %s: %v: %s", ErrCorrupt, prog, err, msg)
	}
	return stdout.Bytes(), nil
}

type limitedBuffer struct {
	b   *bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := l.max - l.b.Len(); room > 0 {
		if len(p) > room {
			l.b.Write(p[:room])
		} else {
			l.b.Write(p)
		}
	}
	return len(p), nil
}

var (
	pagesLine = regexp.MustCompile(`(?m)^Pages:\s+(\d+)\s*$`)
	sizeLine  = regexp.MustCompile(`(?m)^Page\s+\d+\s+size:\s+([0-9.]+)\s+x\s+([0-9.]+)\s+pts`)
)

// Rasterize implements Rasterizer.
func (p Poppler) Rasterize(ctx context.Context, pdf []byte, dpi, maxPages int, maxInches float64, each func(*Gray) error) error {
	if !p.Available() {
		return ErrNoRasterizer
	}
	dir, err := os.MkdirTemp(p.TempDir, "neopbx-fax-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "in.pdf"), pdf, 0o600); err != nil {
		return err
	}
	out, err := p.run(ctx, dir, "pdfinfo", "in.pdf")
	if err != nil {
		return err
	}
	m := pagesLine.FindSubmatch(out)
	if m == nil {
		return fmt.Errorf("%w: pdfinfo names no page count", ErrCorrupt)
	}
	pages, _ := strconv.Atoi(string(m[1]))
	if pages < 1 {
		return fmt.Errorf("%w: no pages", ErrCorrupt)
	}
	if pages > maxPages {
		return tooLarge("%d pages, at most %d", pages, maxPages)
	}
	out, err = p.run(ctx, dir, "pdfinfo", "-f", "1", "-l", strconv.Itoa(pages), "in.pdf")
	if err != nil {
		return err
	}
	sizes := sizeLine.FindAllSubmatch(out, -1)
	if len(sizes) != pages {
		return fmt.Errorf("%w: pdfinfo names %d page sizes for %d pages", ErrCorrupt, len(sizes), pages)
	}
	for i, s := range sizes {
		w, _ := strconv.ParseFloat(string(s[1]), 64)
		h, _ := strconv.ParseFloat(string(s[2]), 64)
		if w <= 0 || h <= 0 || w/72 > maxInches || h/72 > maxInches {
			return tooLarge("page %d is %.0f by %.0f points", i+1, w, h)
		}
	}
	for i := 1; i <= pages; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := strconv.Itoa(i)
		if _, err := p.run(ctx, dir, "pdftoppm", "-gray", "-r", strconv.Itoa(dpi), "-f", n, "-l", n, "-singlefile", "in.pdf", "page"); err != nil {
			return err
		}
		data, err := os.ReadFile(filepath.Join(dir, "page.pgm"))
		if err != nil {
			return fmt.Errorf("%w: pdftoppm wrote no page: %v", ErrCorrupt, err)
		}
		_ = os.Remove(filepath.Join(dir, "page.pgm"))
		g, err := ReadPGM(data, int(maxInches*float64(dpi))+1)
		if err != nil {
			return err
		}
		if err := each(g); err != nil {
			return err
		}
	}
	return nil
}

// ReadPGM reads a binary PGM (P5) with 8-bit values and at most maxSide
// pixels on a side.
func ReadPGM(data []byte, maxSide int) (*Gray, error) {
	r := bufio.NewReader(bytes.NewReader(data))
	var fields []int
	magic := make([]byte, 2)
	if _, err := r.Read(magic); err != nil || string(magic) != "P5" {
		return nil, fmt.Errorf("%w: not a PGM", ErrCorrupt)
	}
	for len(fields) < 3 {
		c, err := r.ReadByte()
		if err != nil {
			return nil, fmt.Errorf("%w: PGM header", ErrCorrupt)
		}
		switch {
		case c == '#':
			if _, err := r.ReadString('\n'); err != nil {
				return nil, fmt.Errorf("%w: PGM header", ErrCorrupt)
			}
		case c >= '0' && c <= '9':
			n := int(c - '0')
			for {
				d, err := r.ReadByte()
				if err != nil {
					return nil, fmt.Errorf("%w: PGM header", ErrCorrupt)
				}
				if d < '0' || d > '9' {
					break
				}
				n = n*10 + int(d-'0')
				if n > 1<<20 {
					return nil, fmt.Errorf("%w: PGM header", ErrCorrupt)
				}
			}
			fields = append(fields, n)
		}
	}
	w, h, maxval := fields[0], fields[1], fields[2]
	if w < 1 || h < 1 || w > maxSide || h > maxSide || maxval != 255 {
		return nil, tooLarge("a page of %d by %d pixels", w, h)
	}
	pix := make([]byte, w*h)
	if _, err := io.ReadFull(r, pix); err != nil {
		return nil, fmt.Errorf("%w: the PGM ends early", ErrCorrupt)
	}
	return &Gray{Width: w, Height: h, Pix: pix}, nil
}

// RasterizePage draws one page (1 is the first) of a PDF width pixels
// wide, in gray, through the same limited child process as Rasterize. It
// reads the page count and that page's size first, so a PDF with fewer
// pages fails with ErrTooLarge, a page larger than maxInches on a side too,
// and one that does not read with ErrCorrupt.
func (p Poppler) RasterizePage(ctx context.Context, pdf []byte, page, width int, maxInches float64) (*Gray, error) {
	data, err := p.onePage(ctx, pdf, page, width, 0, maxInches, "page.pgm", "-gray")
	if err != nil {
		return nil, err
	}
	return ReadPGM(data, int(float64(width)*maxInches)+1)
}

// PagePNG is RasterizePage in colour, as a PNG file. A page that would be
// higher than height is drawn that high, and less wide.
func (p Poppler) PagePNG(ctx context.Context, pdf []byte, page, width, height int, maxInches float64) ([]byte, error) {
	return p.onePage(ctx, pdf, page, width, height, maxInches, "page.png", "-png")
}

// Pages counts the pages of a PDF; one that does not read fails with ErrCorrupt.
func (p Poppler) Pages(ctx context.Context, pdf []byte) (int, error) {
	if !p.Available() {
		return 0, ErrNoRasterizer
	}
	dir, err := p.folder(pdf)
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	return p.pages(ctx, dir)
}

// folder makes a run folder with the PDF in it as in.pdf.
func (p Poppler) folder(pdf []byte) (string, error) {
	dir, err := os.MkdirTemp(p.TempDir, "neopbx-fax-")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "in.pdf"), pdf, 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func (p Poppler) pages(ctx context.Context, dir string) (int, error) {
	out, err := p.run(ctx, dir, "pdfinfo", "in.pdf")
	if err != nil {
		return 0, err
	}
	m := pagesLine.FindSubmatch(out)
	if m == nil {
		return 0, fmt.Errorf("%w: pdfinfo names no page count", ErrCorrupt)
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n, nil
}

// onePage draws one page through pdftoppm into file and reads that. height 0
// is as high as it gets.
func (p Poppler) onePage(ctx context.Context, pdf []byte, page, width, height int, maxInches float64, file, format string) ([]byte, error) {
	if !p.Available() {
		return nil, ErrNoRasterizer
	}
	if page < 1 || width < 1 {
		return nil, tooLarge("page %d at %d pixels", page, width)
	}
	dir, err := p.folder(pdf)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if pages, err := p.pages(ctx, dir); err != nil {
		return nil, err
	} else if page > pages {
		return nil, tooLarge("page %d of %d", page, pages)
	}
	n := strconv.Itoa(page)
	out, err := p.run(ctx, dir, "pdfinfo", "-f", n, "-l", n, "in.pdf")
	if err != nil {
		return nil, err
	}
	sizes := sizeLine.FindAllSubmatch(out, -1)
	if len(sizes) != 1 {
		return nil, fmt.Errorf("%w: pdfinfo names no size for page %d", ErrCorrupt, page)
	}
	w, _ := strconv.ParseFloat(string(sizes[0][1]), 64)
	h, _ := strconv.ParseFloat(string(sizes[0][2]), 64)
	if w <= 0 || h <= 0 || w/72 > maxInches || h/72 > maxInches {
		return nil, tooLarge("page %d is %.0f by %.0f points", page, w, h)
	}
	toX, toY := strconv.Itoa(width), "-1"
	if height > 0 && h/w*float64(width) > float64(height) {
		toX, toY = "-1", strconv.Itoa(height)
	}
	if _, err := p.run(ctx, dir, "pdftoppm", format, "-scale-to-x", toX, "-scale-to-y", toY,
		"-f", n, "-l", n, "-singlefile", "in.pdf", "page"); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return nil, fmt.Errorf("%w: pdftoppm wrote no page: %v", ErrCorrupt, err)
	}
	return data, nil
}
