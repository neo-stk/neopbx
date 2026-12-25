//go:build windows

package faxprinter

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp/ipptest"
)

const pdfDriver = "Microsoft Print to PDF"

// psQuote quotes a string for PowerShell.
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// powershellFor runs what the test needs; on a computer where it may not, the
// test is skipped, in CI never.
func powershellFor(t *testing.T, script string) {
	t.Helper()
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference='Stop'; "+script).CombinedOutput()
	if err == nil {
		return
	}
	if os.Getenv("CI") == "" {
		t.Skipf("no printer for the test: %v %s", err, out)
	}
	t.Fatalf("no printer for the test: %v %s", err, out)
}

func removePrinter(t *testing.T, name string) {
	pausePrinter(t, name, printerResume)
	for range 40 {
		h, err := openSpoolPrinter(name, printerAllAccess)
		if err != nil {
			return
		}
		jobs, _ := h.Jobs()
		for _, j := range jobs {
			_ = h.ControlJob(j.ID, jobControlRelease)
			_ = h.ControlJob(j.ID, jobControlDelete)
		}
		h.Close()
		if len(jobs) == 0 {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err := (winSpooler{}).DeletePrinter(name); err != nil {
		t.Logf("removing the printer: %v", err)
	}
}

// longPath is a folder's path without shortened names (RUNNER~1), which the
// spooler takes for no port: the job then stays with an error.
func longPath(t *testing.T, path string) string {
	t.Helper()
	short, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	long := make([]uint16, windows.MAX_LONG_PATH)
	if _, err := windows.GetLongPathName(short, &long[0], uint32(len(long))); err != nil {
		t.Fatal(err)
	}
	return windows.UTF16ToString(long)
}

// filePrinter makes a printer of this test whose port is a file, so its jobs go
// through the spooler as on paper, and removes it afterwards.
func filePrinter(t *testing.T) (name, file string) {
	t.Helper()
	name, file = fmt.Sprintf("Paper test %d %s", os.Getpid(), t.Name()), filepath.Join(longPath(t, t.TempDir()), "paper.pdf")
	powershellFor(t, "Add-PrinterPort -Name "+psQuote(file)+"; Add-Printer -Name "+psQuote(name)+" -DriverName "+psQuote(pdfDriver)+" -PortName "+psQuote(file))
	t.Cleanup(func() {
		removePrinter(t, name)
		_ = exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", "Start-Sleep 1; Remove-PrinterPort -Name "+psQuote(file)).Run()
	})
	return name, file
}

// networkPrinter is a printer on both sides that makes copies, which Windows
// reaches with its own driver for IPP printers. Only in CI: Windows stays paired
// with it, and lists it again after a restart.
func networkPrinter(t *testing.T) (string, *ipptest.Printer) {
	t.Helper()
	if os.Getenv("CI") == "" {
		t.Skip("it leaves a paired printer behind")
	}
	p := ipptest.New(t, false)
	p.Formats = []string{ipp.FormatPWG}
	uri := "ipp://" + p.Address() + "/ipp/print"
	name := fmt.Sprintf("Paper test %d %s", os.Getpid(), t.Name())
	id := fmt.Sprintf("00000000-0000-4000-8000-%012x", time.Now().UnixNano()&0xffffffffffff)
	about := NewPrinter(PrinterOptions{Info: name, UUID: "urn:uuid:" + id, MaxBytes: 1 << 30, IconURI: func(int) string { return "http://" + p.Address() + "/icon.png" }})
	p.Handler = func(w http.ResponseWriter, r *http.Request) bool {
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		m, err := ipp.Decode(raw)
		if err != nil {
			return false
		}
		const validateJob = 0x4
		if m.Code != ipp.OpGetPrinterAttributes && m.Code != validateJob {
			return false
		}
		answer, err := ipp.Decode(about.Handle(raw, RequestContext{PrinterURI: uri, User: "clara", Authorized: true}))
		if err != nil {
			return false
		}
		if a := answer.Find(ipp.TagPrinter, "sides-supported"); a != nil {
			a.Values = []any{"one-sided", "two-sided-long-edge", "two-sided-short-edge"}
		}
		if a := answer.Find(ipp.TagPrinter, "compression-supported"); a != nil {
			a.Values = []any{"none"}
		}
		if a := answer.Find(ipp.TagPrinter, "printer-make-and-model"); a != nil {
			a.Values = []any{"Fernhill LaserPage 20"}
		}
		w.Header().Set("Content-Type", "application/ipp")
		_, _ = w.Write(ipp.Encode(answer))
		return true
	}
	powershellFor(t, "Add-Printer -Name "+psQuote(name)+" -IppURL http://"+p.Address()+"/ipp/print; Get-Printer")
	t.Cleanup(func() {
		removePrinter(t, name)
		if out, err := exec.Command("pnputil", "/remove-device", `SWD\IPP\`+strings.ToUpper(id)).CombinedOutput(); err != nil {
			t.Logf("removing the device: %v %s", err, out)
		}
	})
	return name, p
}

// picturesIn are the pictures of the pages in a PDF Windows made, in order.
func picturesIn(t *testing.T, raw []byte) []image.Image {
	t.Helper()
	var out []image.Image
	for {
		at := bytes.Index(raw, []byte{0xff, 0xd8, 0xff})
		if at < 0 {
			return out
		}
		img, err := jpeg.Decode(bytes.NewReader(raw[at:]))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, img)
		raw = raw[at+bytes.Index(raw[at:], []byte("endstream")):]
	}
}

func dark(img image.Image, x, y int) bool {
	g := color.GrayModel.Convert(img.At(x, y)).(color.Gray)
	return g.Y < 100
}

// paperOf waits for the file the printer writes.
func paperOf(t *testing.T, file, end string) []byte {
	t.Helper()
	var raw []byte
	for range 100 {
		if raw, _ = os.ReadFile(file); bytes.Contains(raw, []byte(end)) {
			return raw
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("no paper came out: %d bytes", len(raw))
	return nil
}

func faxOf(t *testing.T, pages ...*document.Page) []byte {
	t.Helper()
	var b bytes.Buffer
	w := document.NewPDF(&b)
	for _, p := range pages {
		if err := w.AddPage(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close("Fax", time.Time{}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func onWindows(t *testing.T, dir string, j LocalJob, d time.Duration) []LocalState {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	var got []LocalState
	l := &Local{Dir: dir, system: intoAFile{localWindows{}}, pause: 100 * time.Millisecond}
	if err := l.Print(ctx, j, func(s LocalState) { got = append(got, s); t.Logf("%v", s) }); err != nil && ctx.Err() == nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("it said nothing")
	}
	if !got[len(got)-1].final() {
		t.Logf("in the queue: %+v", queued(t, j.Printer))
	}
	return got
}

func fullPage(rows int) *document.Page {
	return document.NewPage(document.FaxWidth, rows, document.FaxXRes, document.FineYRes)
}

// longPage has a line one dot high every half inch, each at its own place.
func longPage(inches float64) (*document.Page, int) {
	p := fullPage(int(inches * document.FineYRes))
	lines := int(inches*2) - 1
	for i := range lines {
		for x := range 24 {
			p.Set(20+i*30+x, (i+1)*98)
		}
	}
	return p, lines
}

func TestWindowsPrintsALongPageOverSeveralSheets(t *testing.T) {
	name, file := filePrinter(t)
	page, lines := longPage(25)
	got := onWindows(t, t.TempDir(), LocalJob{ID: "1-0123456789ab", Printer: name, Copies: 1, PDF: faxOf(t, page)}, time.Minute)
	if got[len(got)-1] != (LocalState{localPrinted, ""}) {
		t.Errorf("it went %v", got)
	}
	sheets := picturesIn(t, paperOf(t, file, "%%EOF"))
	if len(sheets) != 3 {
		t.Fatalf("%d sheets came out, want 3", len(sheets))
	}
	// Every line is on a sheet, and what a sheet ends with begins the next
	found, rows := make([]int, lines), 0
	for n, sheet := range sheets {
		size := sheet.Bounds()
		if rows += size.Dy(); size.Dx() != document.FaxWidth {
			t.Errorf("sheet %d is %d dots wide", n+1, size.Dx())
		}
		for i := range lines {
			for y := range size.Dy() {
				if dark(sheet, 20+i*30+12, y) {
					found[i]++
					break
				}
			}
		}
	}
	for i, n := range found {
		if n == 0 {
			t.Errorf("line %d of %d is on no sheet", i+1, lines)
		}
	}
	if again := rows - page.Height; again < 2*40 || again > 2*60 {
		t.Errorf("the sheets repeat %d rows, want a quarter of an inch at each of two joins", again)
	}
}

func TestWindowsPrintsBothSidesAndCopies(t *testing.T) {
	name, p := networkPrinter(t)
	var pages []*document.Page
	for i := range 3 {
		page := fullPage(2291)
		for y := range 200 {
			for x := range 200 {
				page.Set(200+i*400+x, 300+y)
			}
		}
		pages = append(pages, page)
	}
	got := onWindows(t, t.TempDir(), LocalJob{ID: "2-0123456789ab", Printer: name, Copies: 2, TwoSided: true, PDF: faxOf(t, pages...)}, time.Minute)
	if got[len(got)-1] != (LocalState{localPrinted, ""}) || p.Count() != 1 {
		t.Fatalf("it went %v, %d documents came out", got, p.Count())
	}
	var sides []string
	if _, err := ReadPWG(p.Printed[0], 20, func(g GrayPage) error {
		side := "blank"
		for i := range 3 {
			x, y := (300+400*i)*g.Width/document.FaxWidth, 400*g.Height/2291
			if g.Pix[y*g.Width+x] < 128 {
				side = fmt.Sprint(i + 1)
			}
		}
		sides = append(sides, side)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"1", "2", "3", "blank", "1", "2", "3", "blank"}; !slices.Equal(sides, want) {
		t.Errorf("the sides are %v, want %v", sides, want)
	}
	for _, a := range p.Jobs[0].Attributes {
		if a.Name == "sides" && a.Str() != "two-sided-long-edge" {
			t.Errorf("it prints %s", a.Str())
		}
	}
}

// personDefaults makes the person's own defaults of a printer landscape and two
// copies.
func personDefaults(t *testing.T, name string) {
	t.Helper()
	h, err := openSpoolPrinter(name, printerAllAccess)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	n, _ := windows.UTF16PtrFromString(name)
	mode, _ := deviceMode(h, n, false)
	if mode == nil {
		t.Fatal("no settings")
	}
	at := func(i int) *int16 { return (*int16)(unsafe.Pointer(&mode[i])) }
	*at(devModeOrientationAt), *at(devModeCopiesAt) = 2, 2
	info := struct{ DevMode uintptr }{uintptr(unsafe.Pointer(&mode[0]))}
	done := false
	for _, level := range []uintptr{9, 8} { // the person's, everybody's
		r, _, e := procSetPrinter.Call(uintptr(h.h), level, uintptr(unsafe.Pointer(&info)), 0)
		if done = done || r != 0; r == 0 {
			t.Logf("level %d: %v", level, e)
		}
	}
	runtime.KeepAlive(mode)
	if !done {
		t.Fatal("the defaults cannot be set")
	}
}

func TestWindowsPrintsUprightWhateverThePersonPrefers(t *testing.T) {
	name, file := filePrinter(t)
	personDefaults(t, name)
	page := fullPage(2291)
	for x := range 1500 {
		page.Set(100+x, 1000)
	}
	got := onWindows(t, t.TempDir(), LocalJob{ID: "3-0123456789ab", Printer: name, Copies: 1, PDF: faxOf(t, page)}, time.Minute)
	if got[len(got)-1] != (LocalState{localPrinted, ""}) {
		t.Errorf("it went %v", got)
	}
	raw := paperOf(t, file, "%%EOF")
	box := regexp.MustCompile(`/MediaBox ?\[ ?[0.]+ [0.]+ ([0-9.]+) ([0-9.]+)`).FindSubmatch(raw)
	if box == nil {
		at := bytes.Index(raw, []byte("MediaBox"))
		t.Fatalf("no page: %q", raw[max(0, at):min(len(raw), max(0, at)+80)])
	}
	w, _ := strconv.ParseFloat(string(box[1]), 64)
	h, _ := strconv.ParseFloat(string(box[2]), 64)
	if sheets := picturesIn(t, raw); len(sheets) != 1 || w >= h {
		t.Errorf("%d sheets of %v by %v points", len(sheets), w, h)
	}
}

const (
	printerPause  = 1
	printerResume = 2
)

func pausePrinter(t *testing.T, name string, command uintptr) {
	t.Helper()
	h, err := openSpoolPrinter(name, printerAllAccess)
	if err != nil {
		t.Log(err)
		return
	}
	defer h.Close()
	if r, _, e := procSetPrinter.Call(uintptr(h.h), 0, 0, command); r == 0 {
		t.Log(e)
	}
}

func queued(t *testing.T, name string) []SpoolJob {
	t.Helper()
	h, err := openSpoolPrinter(name, printerAccessUse)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	jobs, err := h.Jobs()
	if err != nil {
		t.Fatal(err)
	}
	return jobs
}

func TestWindowsAJobDeletedFromTheQueueIsNotPrinted(t *testing.T) {
	for _, how := range []string{"by the person", "by the phone system"} {
		t.Run(how, func(t *testing.T) {
			name, file := filePrinter(t)
			pausePrinter(t, name, printerPause)
			dir, job := t.TempDir(), LocalJob{ID: "4-0123456789ab", Printer: name, Copies: 1, PDF: faxOf(t, fullPage(2291))}
			if got := onWindows(t, dir, job, 4*time.Second); got[len(got)-1].final() {
				t.Fatalf("a paused printer: %v", got)
			}
			jobs := queued(t, name)
			if len(jobs) != 1 {
				t.Fatalf("in the queue: %+v", jobs)
			}
			if how == "by the person" {
				h, err := openSpoolPrinter(name, printerAccessUse)
				if err != nil {
					t.Fatal(err)
				}
				err = h.ControlJob(jobs[0].ID, jobControlDelete)
				h.Close()
				if err != nil {
					t.Fatal(err)
				}
			} else if err := (&Local{Dir: dir, system: intoAFile{localWindows{}}, pause: 100 * time.Millisecond}).Drop(context.Background(), job.ID); err != nil {
				t.Fatal(err)
			}
			pausePrinter(t, name, printerResume)
			got := onWindows(t, dir, job, 20*time.Second)
			end, cancelled := got[len(got)-1], LocalState{localFailed, "cancelled_there"}
			if end != cancelled && (how == "by the phone system" || end.State != localUnsure) {
				// The program asked before it took the job back: it never began
				t.Errorf("it went %v", got)
			}
			time.Sleep(2 * time.Second)
			if raw, err := os.ReadFile(file); err == nil && len(raw) > 0 {
				t.Errorf("%d bytes came out", len(raw))
			}
		})
	}
}

const middleOfAJob = "NEOPBX_TEST_MIDDLE_OF_A_JOB"

func manyPages(t *testing.T) []byte {
	var pages []*document.Page
	for i := range 60 {
		p := fullPage(2291)
		for x := range 1000 {
			p.Set(100+x, 100+i)
		}
		pages = append(pages, p)
	}
	return faxOf(t, pages...)
}

// The program ends in the middle of a job: nobody knows what came out, and the
// fax is not printed a second time by itself.
func TestWindowsAProgramKilledInTheMiddleOfAJob(t *testing.T) {
	job := LocalJob{ID: "5-0123456789ab", Copies: 10}
	if where := os.Getenv(middleOfAJob); where != "" {
		dir, name, _ := strings.Cut(where, "|")
		job.Printer, job.PDF = name, manyPages(t)
		_ = (&Local{Dir: dir, system: intoAFile{localWindows{}}, pause: 100 * time.Millisecond}).Print(context.Background(), job, func(LocalState) {})
		return
	}
	name, _ := filePrinter(t)
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run", "^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), middleOfAJob+"="+dir+"|"+name)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	l := &Local{Dir: dir, system: intoAFile{localWindows{}}, pause: 100 * time.Millisecond}
	var e localEntry
	for range 2000 {
		if e, _, _ = l.read(job.ID); e.Job != 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if e, _, _ = l.read(job.ID); e.Job == 0 || e.Taken {
		t.Fatalf("it was not killed in the middle: %+v", e)
	}
	// What the killed program left in the queue is its own: a copy it had just
	// begun stands there, being deleted, until Windows has cleaned up
	left := map[uint32]bool{e.Job: true}
	for _, j := range queued(t, name) {
		left[j.ID] = true
	}
	job.Printer, job.PDF = name, manyPages(t)
	if got := onWindows(t, dir, job, 40*time.Second); got[len(got)-1] != (LocalState{localUnsure, ""}) {
		t.Errorf("it went %v", got)
	}
	for _, j := range queued(t, name) {
		if !left[j.ID] {
			t.Errorf("printed a second time: %+v", j)
		}
	}
}
