package faxprinter

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// Spool takes the printouts the Windows printer writes into the account's
// spool file (windows.go): each one is moved away from the spooler as soon
// as the spooler lets go of it, drawn into pages by Windows' own PDF
// renderer and handed to the jobs like a printout over IPP. The PDF and
// the drawn pages live only in the account's own folder and only until
// the pages are read.
//
// Windows writes every job into the same file. So the account's jobs are
// held in the spooler (Queue), and the spool lets one print at a time: the
// next only once the file of the last one is taken. The spool folder is
// there only while that one job is written: any other job, also one
// printed while the app is closed, cannot be written and waits in the
// spooler until the spool releases it. A file the spool did not release an
// own job for never becomes a printout: it is deleted and said once (P149a),
// as a print of another account. A job is released only with a mark next to
// the spool folder, so a file of the account's that a program which ended
// before taking it left is still taken at the next start.
type Spool struct {
	// File is where the printer writes; Dir holds the files while they are drawn.
	File, Dir string
	Jobs      *Jobs
	// Render draws a PDF's pages as PNG files into a folder and returns them in order.
	Render func(pdf, out string) ([]string, error)
	Log    func(string)
	// Queue is the spooler's queue of the account's printer; nil takes
	// whatever lands in the file.
	Queue SpoolQueue
	// Tick is how often the spool looks; 0 is 100 ms.
	Tick time.Duration
	// Ready reports whether an app shows printouts (nil: always): until
	// one does, the jobs stay held in the spooler and Knock opens the app.
	Ready func() bool
	// Knock opens the app; true when it did
	Knock func() bool

	tidy    atomic.Bool
	control *Control
}

// Tidy has the spool take the spool folder away again once no job is
// released: after the printer was set up, which makes it.
func (s *Spool) Tidy() { s.tidy.Store(true) }

// releasedMark is the file that says the spool released a job whose file it
// has not taken yet: beside the spool folder, in the account's own folder.
// It holds the job's id and when it was released.
func (s *Spool) releasedMark() string {
	return filepath.Join(filepath.Dir(filepath.Dir(s.File)), "released")
}

// markRelease notes a job as released, now.
func (s *Spool) markRelease(id uint32, now time.Time) error {
	return os.WriteFile(s.releasedMark(), []byte(fmt.Sprintf("%d %d", id, now.UnixNano())), 0o600)
}

// marksKept is the file that says a program that marks its releases ran on
// this folder before. Without it, a file in the spool folder is one an
// earlier version of the program left (it marked nothing): taken once, at
// the first start of this one.
func (s *Spool) marksKept() string {
	return filepath.Join(filepath.Dir(filepath.Dir(s.File)), "release-marks")
}

// leftByRelease reports whether the file in the spool folder is the one a
// job an earlier run released wrote: there is a mark, and the file was
// written in the time that job had to land (from its release until
// spoolGiveUp after). A file written later (a print of the system into the
// folder that stayed after the program ended) is not the account's.
func (s *Spool) leftByRelease() bool {
	file, err := os.Stat(s.File)
	if err != nil || !file.Mode().IsRegular() {
		return false
	}
	b, err := os.ReadFile(s.releasedMark())
	if err != nil {
		return false
	}
	var id uint32
	var at int64
	if n, _ := fmt.Sscanf(string(b), "%d %d", &id, &at); n != 2 || id == 0 {
		return false
	}
	released := time.Unix(0, at)
	// The file system keeps times in steps of up to 2 s
	return !file.ModTime().Before(released.Add(-2*time.Second)) && !file.ModTime().After(released.Add(spoolGiveUp))
}

// unreleasedSaid is how close a file nobody released and a print of
// another account the queue took out come to be taken for one print, said
// once: the queue may take a print out while the spooler writes it.
const unreleasedSaid = 10 * time.Second

func (c *Control) spoolWaiting() *Waiting {
	entries, err := c.spool.Queue.Snapshot()
	paused := c.Status().State != StateReady
	if err != nil {
		if paused {
			c.spoolKnown = false
		}
		return nil
	}
	if paused {
		c.spoolOffers, c.spoolKnown = entries, true
	}
	var oldest time.Time
	for _, submitted := range entries {
		if submitted.IsZero() {
			return nil
		}
		if oldest.IsZero() || submitted.Before(oldest) {
			oldest = submitted
		}
	}
	count := len(entries)
	file, err := os.Stat(c.spool.File)
	if err == nil && !c.spool.leftByRelease() {
		// Not released: it is deleted, never a printout
		err = os.ErrNotExist
	}
	switch {
	case err == nil:
		if count != 0 || !file.Mode().IsRegular() {
			return nil
		}
		count, oldest = 1, file.ModTime()
	case !os.IsNotExist(err):
		return nil
	}
	waiting := &Waiting{Count: count}
	if count > 0 {
		waiting.Since = oldest.UTC().Format(StampLayout)
	}
	return waiting
}

func (c *Control) spoolDelivery(id uint32, submitted time.Time) *Delivery {
	if c == nil {
		return nil
	}
	c.apply.Lock()
	defer c.apply.Unlock()
	if id == 0 || submitted.IsZero() || c.activatedAt.IsZero() || !c.spoolKnown {
		return &Delivery{OfferOnly: true}
	}
	old, seen := c.spoolOffers[id]
	offer := seen && (old.IsZero() || old.Equal(submitted)) || !submitted.After(c.activatedAt) || submitted.After(c.now())
	if c.wokeByJob(int64(id)) && !submitted.After(c.now()) {
		offer = false
	}
	return &Delivery{OfferOnly: offer, QueuedAt: submitted.UTC().Format(StampLayout)}
}

// spoolSeen takes the spooler's jobs when the activation could not read
// them: every job there may have waited, so each is an offer. Until then
// spoolDelivery offers every job.
func (c *Control) spoolSeen(entries map[uint32]time.Time) {
	if c == nil {
		return
	}
	c.apply.Lock()
	defer c.apply.Unlock()
	if c.spoolKnown || c.activatedAt.IsZero() || c.Status().State != StateReady {
		return
	}
	if c.spoolOffers == nil {
		c.spoolOffers = map[uint32]time.Time{}
	}
	for id, submitted := range entries {
		if _, seen := c.spoolOffers[id]; !seen {
			c.spoolOffers[id] = submitted
		}
	}
	c.spoolKnown = true
}

// SpoolQueue is the part of the spooler's queue the spool needs.
type SpoolQueue interface {
	// Hold holds every job that came since, but the one released.
	Hold(except uint32) error
	// HoldAll holds every job, also those that failed while the spool was
	// away: done before the spool folder comes back, so none of them
	// writes over another.
	HoldAll() error
	Snapshot() (map[uint32]time.Time, error)
	// Waiting lists the jobs the spooler holds, in the order they came.
	Waiting() ([]uint32, error)
	// Release lets one job print.
	Release(id uint32) error
	// Has reports whether a job is still in the queue.
	Has(id uint32) (bool, error)
	// Done takes a job whose printout was taken out of the queue.
	Done(id uint32) error
	// Printed reports whether the spooler is done writing a job: it left
	// the queue or is marked printed. A job the spooler restarts does not
	// keep its file open while it writes, so the file alone does not say.
	Printed(id uint32) (bool, error)
	// Removed is how many prints of another account the queue took out
	// since it was last asked (P146): they are never the account's printouts.
	Removed() int
	// Document is the name the printing program gave a job ("letter.txt -
	// Notepad"), or "" when the queue does not say.
	Document(id uint32) string
}

// spoolSettled is how long a released job's file must stay the same to be
// taken although the spooler does not say the job printed.
const spoolSettled = 2 * time.Second

// SpoolDPI is the resolution the pages are drawn at: enough for the fax's 204 dpi.
const SpoolDPI = 200

// ErrSpoolTooManyPages is a PDF with more pages than a printout may have.
var ErrSpoolTooManyPages = errors.New("faxprinter: too many pages")

// spoolGiveUp is how long a released job may take to land in the file.
const spoolGiveUp = 5 * time.Minute

// Run looks for printouts until stop closes.
func (s *Spool) Run(stop <-chan struct{}) {
	// With a queue the spool folder is there only while a released job is
	// written: whatever is printed meanwhile, also while the program is not
	// running or after it crashed, finds no folder and waits in the spooler
	gate := s.Queue != nil
	folder := filepath.Dir(s.File)
	// What a program that ended while drawing left behind goes at start
	_ = os.RemoveAll(s.Dir)
	// removedAt and deletedAt are when a print of another account taken out
	// of the queue and a file nobody released were last said, each not yet
	// paired with the other
	var removedAt, deletedAt time.Time
	recent := func(t time.Time) bool { return !t.IsZero() && time.Since(t) <= unreleasedSaid }
	// left is a file of a job an earlier run released and did not take
	left := false
	if gate {
		if err := s.Queue.HoldAll(); err != nil {
			s.log("spool: %v", err)
		} else if w, _ := s.Queue.Waiting(); len(w) > 0 {
			s.log("spool: %d jobs waited while the app was closed", len(w))
		}
		_, err := os.Stat(s.File)
		left = s.leftByRelease()
		if _, kept := os.Stat(s.marksKept()); err == nil && !left && os.IsNotExist(kept) {
			// The first start since an update: the earlier version's printout, from before marks
			s.log("spool: took the printout an earlier version left")
			left = true
		}
		_ = os.WriteFile(s.marksKept(), nil, 0o600)
		if !left {
			if err == nil {
				s.log("spool: deleted a print that was not released")
				s.Jobs.Removed(1)
				deletedAt = time.Now()
			}
			_ = os.RemoveAll(folder)
			_ = os.Remove(s.releasedMark())
		}
	} else {
		_ = os.MkdirAll(folder, 0o700)
	}
	_ = os.MkdirAll(s.Dir, 0o700)
	// One printout is drawn at a time, in the order they were printed
	type acceptedPDF struct {
		file string
		work *admission
	}
	taken := make(chan acceptedPDF, 64)
	takes := make(chan struct{})
	go func() {
		for pdf := range taken {
			s.take(pdf.file, pdf.work)
		}
		close(takes)
	}()
	// The folder of the printouts being drawn goes only once the last one is drawn
	defer func() {
		close(taken)
		<-takes
		_ = os.RemoveAll(s.Dir)
	}()
	// Often enough to hold a job that came before the one ahead of it is done
	tick := s.Tick
	if tick == 0 {
		tick = 100 * time.Millisecond
	}
	t := time.NewTicker(tick)
	defer t.Stop()
	seq := 0
	var released uint32
	var releasedAt, goneAt, submitted time.Time
	var lastErr string
	// Jobs whose printout was taken: never released again, even while the
	// spooler still shows them
	finished := map[uint32]bool{}
	var lastSize int64
	var lastMod, sameSince time.Time
	// early is the released job's printout, there for the app from the
	// release on: the app shows its window while the spooler still writes
	var early *admission
	done := func() {
		if early != nil {
			// The job went without a file (cancelled in the queue, given up): the app hears it is gone
			s.Jobs.finish(early, nil, "", "")
			early = nil
		}
		released, goneAt, left = 0, time.Time{}, false
		if gate {
			_ = os.Remove(s.releasedMark())
			_ = os.Remove(folder)
		}
	}
	// The jobs looked at so far: those of the first look waited before this program ran
	seen := map[uint32]bool{}
	looked := false
	// hold holds every job but the released one, and says an error once, not ten times a second
	hold := func() bool {
		if err := s.Queue.Hold(released); err != nil {
			if msg := err.Error(); msg != lastErr {
				lastErr = msg
				s.log("spool: %v", err)
			}
			return false
		}
		if lastErr != "" {
			s.log("spool: the queue answers again")
		}
		lastErr = ""
		return true
	}
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		if gate {
			if n := s.Queue.Removed(); n > 0 {
				s.log("spool: %d prints of another account removed", n)
				if recent(deletedAt) {
					n, deletedAt = n-1, time.Time{}
				}
				if n > 0 {
					s.Jobs.Removed(n)
					removedAt = time.Now()
				}
			}
		}
		if fi, err := os.Stat(s.File); err == nil {
			if gate && released == 0 && !left {
				// Written while the folder was there for nobody's job (a print of
				// the system, P146a): never a printout. The spooler holds the file
				// while it writes; it goes once it is done
				if os.Remove(s.File) == nil {
					s.log("spool: deleted a print that was not released")
					// The print the queue took out as it was written is said once
					if recent(removedAt) {
						removedAt = time.Time{}
					} else {
						s.Jobs.Removed(1)
						deletedAt = time.Now()
					}
					done()
				}
				continue
			}
			if s.Ready != nil && !s.Ready() {
				if s.Knock != nil {
					s.Knock()
				}
				// The file waits for the app: every other job stays held, or it writes over it
				if gate {
					hold()
				}
				continue
			}
			if fi.Size() != lastSize || !fi.ModTime().Equal(lastMod) {
				lastSize, lastMod, sameSince = fi.Size(), fi.ModTime(), time.Now()
			}
			if gate && released != 0 {
				printed, err := s.Queue.Printed(released)
				if (err != nil || !printed) && time.Since(sameSince) < spoolSettled {
					continue
				}
			}
			seq++
			to := filepath.Join(s.Dir, fmt.Sprintf("printout-%d-%d.pdf", time.Now().UnixNano(), seq))
			// The spooler holds the file while it writes; the move works once it is done
			work, fromRelease := early, early != nil
			early = nil
			if work == nil {
				work = s.Jobs.begin()
			}
			if work == nil {
				// The file waits until the person is signed in, and the folder
				// stays for it: every other job is held meanwhile, or the next
				// print would write over it. A print of the system is not held
				// by the account but cannot write over it either: Windows does not
				// write a print of the system into the account's spool folder (its
				// job stays in the queue with an error until the next look takes
				// it out; the runner case in fax-installed.spec.ts, P146b (6))
				if gate {
					hold()
				}
				continue
			}
			// Counted before the file moves: a program ended right after the move still says it was lost
			if !fromRelease {
				s.Jobs.accept(work, s.control.spoolDelivery(released, submitted))
			}
			if err := os.Rename(s.File, to); err != nil {
				if fromRelease {
					early = work
				} else {
					s.Jobs.finish(work, nil, "", "")
				}
				continue
			}
			select {
			case taken <- acceptedPDF{to, work}:
			case <-stop:
				return
			}
			if released != 0 {
				s.log("spool: took the printout of job %d", released)
				finished[released] = true
				if gate {
					if err := s.Queue.Done(released); err != nil {
						s.log("spool: job %d: %v", released, err)
					}
				}
			}
			done()
			continue
		}
		if !gate {
			continue
		}
		if released == 0 && s.tidy.Swap(false) {
			// The printer's set-up made the folder (Windows adds a port only where it is)
			_ = os.Remove(folder)
		}
		// The printer may be out of the system
		if !hold() {
			continue
		}
		if released != 0 {
			still, err := s.Queue.Has(released)
			switch {
			case err != nil:
			case !still && goneAt.IsZero():
				// Gone from the queue: its file may still be on its way
				goneAt = time.Now()
			case !still && time.Since(goneAt) > 3*time.Second:
				s.log("spool: job %d left the queue without a printout", released)
				done()
			case time.Since(releasedAt) > spoolGiveUp:
				s.log("spool: job %d did not print in %v", released, spoolGiveUp)
				done()
			}
			continue
		}
		all, err := s.Queue.Waiting()
		if err != nil {
			if msg := err.Error(); msg != lastErr {
				lastErr = msg
				s.log("spool: %v", err)
			}
			continue
		}
		if s.Ready != nil && !s.Ready() {
			// The print that opens the app, made since this program runs, opens the fax window (P149)
			if len(all) > 0 && s.Knock != nil && s.Knock() && looked {
				for _, id := range all {
					if !seen[id] {
						s.control.wokeBy(int64(id))
					}
				}
			}
		}
		for _, id := range all {
			seen[id] = true
		}
		looked = true
		if s.Ready != nil && !s.Ready() {
			continue
		}
		var waiting []uint32
		for _, id := range all {
			if !finished[id] {
				waiting = append(waiting, id)
			}
		}
		if len(waiting) == 0 || !s.Jobs.accepting() {
			continue
		}
		entries, err := s.Queue.Snapshot()
		if err != nil {
			continue
		}
		s.control.spoolSeen(entries)
		submitted = entries[waiting[0]]
		if err := s.markRelease(waiting[0], time.Now()); err != nil {
			if msg := err.Error(); msg != lastErr {
				lastErr = msg
				s.log("spool: %v", err)
			}
			continue
		}
		_ = os.MkdirAll(folder, 0o700)
		if err := s.Queue.Release(waiting[0]); err != nil {
			// Said once while it lasts: a print of another account can wait a long time
			if msg := err.Error(); msg != lastErr {
				lastErr = msg
				s.log("spool: job %d: %v", waiting[0], err)
			}
			_ = os.Remove(folder)
			_ = os.Remove(s.releasedMark())
			continue
		}
		lastErr = ""
		released, releasedAt = waiting[0], time.Now()
		s.log("spool: released job %d of %d waiting", released, len(waiting))
		// The person printed a moment ago: the app hears of the printout now and
		// shows its window, while the spooler still writes the file
		if work := s.Jobs.begin(); work != nil {
			work.name = s.Queue.Document(released)
			s.Jobs.accept(work, s.control.spoolDelivery(released, submitted))
			early = work
		}
	}
}

func (s *Spool) log(format string, a ...any) {
	if s.Log != nil {
		s.Log(fmt.Sprintf(format, a...))
	}
}

func (s *Spool) take(pdf string, work *admission) {
	var result *Printout
	reason := "unreadable"
	defer func() { s.Jobs.finish(work, result, reason, work.name) }()
	defer os.Remove(pdf)
	out := strings.TrimSuffix(pdf, ".pdf")
	if err := os.MkdirAll(out, 0o700); err != nil {
		s.log("spool: %v", err)
		return
	}
	defer os.RemoveAll(out)
	files, err := s.renderShowingFirst(pdf, out, work)
	if err == nil {
		s.log("spool: drew %d pages", len(files))
	}
	if err != nil && !errors.Is(err, ErrSpoolTooManyPages) {
		// Windows' renderer fails now and then on a document it draws the next time: once more before the printout is refused
		s.log("spool: the PDF was not drawn, drawing it again: %v", err)
		_ = os.RemoveAll(out)
		if err := os.MkdirAll(out, 0o700); err != nil {
			s.log("spool: %v", err)
			return
		}
		files, err = s.Render(pdf, out)
	}
	if errors.Is(err, ErrSpoolTooManyPages) {
		reason = "too_many_pages"
		return
	}
	if err != nil || len(files) == 0 {
		s.log("spool: the PDF was not drawn: %v", err)
		return
	}
	// Pages turn into fax pages several at a time: a long document is ready in a fraction of the time (#2002)
	p, err := printoutOfPages(work.name, work, len(files), func(i int) (*document.Page, error) {
		b, err := os.ReadFile(files[i])
		if err != nil {
			return nil, err
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrRaster, err)
		}
		return FaxPage(GrayPage{grayOfImage(img), SpoolDPI, SpoolDPI}), nil
	})
	if err != nil {
		s.log("spool: %v", err)
		return
	}
	s.log("spool: the printout's %d fax pages are ready", len(files))
	// The files go before the app hears of the printout
	_ = os.RemoveAll(out)
	_ = os.Remove(pdf)
	result = p
}

// renderShowingFirst draws the PDF's pages and, as soon as the first is
// drawn, gives the printout on its way that page's preview (#2157, #2286):
// also for a one-page printout, whose page then shows before it turns into
// a fax page. The warm renderer names a page only once it is written; a
// page that does not read yet is looked at again until the next one is
// there.
func (s *Spool) renderShowingFirst(pdf, out string, work *admission) ([]string, error) {
	type rendered struct {
		files []string
		err   error
	}
	done := make(chan rendered, 1)
	go func() {
		files, err := s.Render(pdf, out)
		done <- rendered{files, err}
	}()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	looking := work != nil
	// Windows' warm renderer draws the first page small before the pages (first.png); others only the pages
	small, first := filepath.Join(out, firstPageFile), filepath.Join(out, "page-0000.png")
	for {
		select {
		case r := <-done:
			return r.files, r.err
		case <-tick.C:
			if !looking {
				continue
			}
			if preview := firstPreview(small, firstPageDPI); preview != nil {
				looking = false
				s.Jobs.firstDrawn(work, preview)
				s.log("spool: the first page's preview is there")
				continue
			}
			if _, err := os.Stat(first); err != nil {
				continue
			}
			_, next := os.Stat(filepath.Join(out, "page-0001.png"))
			preview := firstPreview(first, SpoolDPI)
			if preview == nil {
				// Still being written, or never readable once the next page is there: the pages show when all are drawn
				looking = next != nil
				continue
			}
			looking = false
			s.Jobs.firstDrawn(work, preview)
			s.log("spool: the first page's preview is there")
		}
	}
}

// firstPageFile is the first page Windows' warm renderer draws small
// before it draws the pages.
const firstPageFile = "first.png"

// firstPreviewWidth is the width of the first page's preview: sharp in
// the fax window, and quick to make.
const firstPreviewWidth = document.FaxWidth / 2

// firstPageDPI is the resolution Windows' warm renderer draws the small
// first page at.
const firstPageDPI = 100

// firstPreview is a drawn page's preview for the fax window while the
// printout is on its way: the page in gray, made in a fraction of the time
// the fax page and its preview take (#2286). It has the fax preview's shape
// and the page sits where FaxPage puts it, so the fax preview takes its
// place without the page moving.
func firstPreview(file string, dpi float64) []byte {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	return quickPreview(grayOfImage(img), dpi, firstPreviewWidth)
}

// quickPreview draws a page drawn at dpi on a fax page width pixels wide,
// as FaxPage and Preview do: turned on its side when wider than high,
// shrunk to fit, centred across and at the top, each pixel the average of
// the ones it covers.
func quickPreview(g *document.Gray, dpi float64, width int) []byte {
	if g.Width > g.Height {
		g = rotateLeft(GrayPage{g, dpi, dpi}).Gray
	}
	pageW := float64(document.FaxWidth) / document.FaxXRes
	pageH := float64(document.A4Rows(document.FineYRes)) / document.FineYRes
	height := max(1, int(math.Round(float64(width)*pageH/pageW)))
	ppi := float64(width) / pageW
	wIn, hIn := float64(g.Width)/dpi, float64(g.Height)/dpi
	scale := math.Min(1, math.Min(pageW/wIn, pageH/hIn))
	tw := max(1, min(width, int(math.Round(wIn*scale*ppi))))
	th := max(1, min(height, int(math.Round(hIn*scale*ppi))))
	left := (width - tw) / 2
	img := image.NewGray(image.Rect(0, 0, width, height))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for ty := 0; ty < th; ty++ {
		y0 := ty * g.Height / th
		y1 := max(y0+1, (ty+1)*g.Height/th)
		for tx := 0; tx < tw; tx++ {
			x0 := tx * g.Width / tw
			x1 := max(x0+1, (tx+1)*g.Width/tw)
			sum := 0
			for y := y0; y < y1; y++ {
				row := g.Pix[y*g.Width:]
				for x := x0; x < x1; x++ {
					sum += int(row[x])
				}
			}
			img.Pix[ty*img.Stride+left+tx] = uint8(sum / ((y1 - y0) * (x1 - x0)))
		}
	}
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	_ = enc.Encode(&b, img)
	return b.Bytes()
}

// windowsRenderSetup loads what Windows' PDF renderer needs: the part of a
// renderer's start that takes the longest.
var windowsRenderSetup = []string{
	"  Add-Type -AssemblyName System.Runtime.WindowsRuntime",
	"  $ext = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 }",
	"  $op = $ext | Where-Object { $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`1' } | Select-Object -First 1",
	"  $act = $ext | Where-Object { $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncAction' } | Select-Object -First 1",
	"  function Await($o, [Type]$t) { $task = $op.MakeGenericMethod($t).Invoke($null, @($o)); $task.Wait() | Out-Null; $task.Result }",
	"  function Done($a) { $act.Invoke($null, @($a)).Wait() | Out-Null }",
	"  [Windows.Storage.StorageFile, Windows.Storage, ContentType = WindowsRuntime] | Out-Null",
	"  [Windows.Storage.StorageFolder, Windows.Storage, ContentType = WindowsRuntime] | Out-Null",
	"  [Windows.Data.Pdf.PdfDocument, Windows.Data.Pdf, ContentType = WindowsRuntime] | Out-Null",
	"  [Windows.Storage.Streams.IRandomAccessStream, Windows.Storage.Streams, ContentType = WindowsRuntime] | Out-Null",
}

// windowsRenderDraw draws the PDF at the PowerShell expression pdf into the
// folder at out.
func windowsRenderDraw(pdf, out string, maxPages int) []string {
	return []string{
		"  $file = Await ([Windows.Storage.StorageFile]::GetFileFromPathAsync(" + pdf + ")) ([Windows.Storage.StorageFile])",
		"  $doc = Await ([Windows.Data.Pdf.PdfDocument]::LoadFromFileAsync($file)) ([Windows.Data.Pdf.PdfDocument])",
		"  if ($doc.PageCount -gt " + strconv.Itoa(maxPages) + ") { Write-Output 'TOOMANY'; exit 0 }",
		"  $folder = Await ([Windows.Storage.StorageFolder]::GetFolderFromPathAsync(" + out + ")) ([Windows.Storage.StorageFolder])",
		"  for ($i = 0; $i -lt $doc.PageCount; $i++) {",
		"    $page = $doc.GetPage($i)",
		"    $opts = New-Object Windows.Data.Pdf.PdfPageRenderOptions",
		"    $opts.DestinationWidth = [uint32][math]::Round($page.Size.Width / 96 * " + strconv.Itoa(SpoolDPI) + ")",
		"    $opts.DestinationHeight = [uint32][math]::Round($page.Size.Height / 96 * " + strconv.Itoa(SpoolDPI) + ")",
		"    $f = Await ($folder.CreateFileAsync(('page-{0:d4}.png' -f $i), [Windows.Storage.CreationCollisionOption]::ReplaceExisting)) ([Windows.Storage.StorageFile])",
		"    $stream = Await ($f.OpenAsync([Windows.Storage.FileAccessMode]::ReadWrite)) ([Windows.Storage.Streams.IRandomAccessStream])",
		"    Done ($page.RenderToStreamAsync($stream, $opts))",
		"    $stream.Dispose()",
		"    $page.Dispose()",
		"  }",
		"  Write-Output ('PAGES ' + $doc.PageCount)",
	}
}

// The innermost exception says why: the outer ones only that a call failed
const windowsRenderFailed = "} catch { Write-Output ('FAILED ' + $_.Exception.GetBaseException().Message) }"

// WindowsRenderScript draws a PDF's pages as PNG files with Windows' own
// PDF renderer (Windows.Data.Pdf, in every Windows 10 and 11) at SpoolDPI;
// it prints PAGES and their number, TOOMANY, or FAILED and the reason.
func WindowsRenderScript(pdf, out string, maxPages int) string {
	lines := append([]string{"$ErrorActionPreference = 'Stop'", "try {"}, windowsRenderSetup...)
	lines = append(lines, windowsRenderDraw(PSQuote(pdf), PSQuote(out), maxPages)...)
	return strings.Join(append(lines, windowsRenderFailed), "\n")
}

// windowsRenderDrawFiles draws as windowsRenderDraw does, through plain file
// streams: Windows' storage calls take a hundred milliseconds and more each.
func windowsRenderDrawFiles(pdf, out string, maxPages int) []string {
	return []string{
		"  $doc = Await ([Windows.Data.Pdf.PdfDocument]::LoadFromStreamAsync([System.IO.WindowsRuntimeStreamExtensions]::AsRandomAccessStream([System.IO.File]::OpenRead(" + pdf + ")))) ([Windows.Data.Pdf.PdfDocument])",
		"  if ($doc.PageCount -gt " + strconv.Itoa(maxPages) + ") { Write-Output 'TOOMANY'; exit 0 }",
		// The first page small, for the fax window, before the pages: drawn and named in a fraction of a page's time
		"  $page = $doc.GetPage(0)",
		"  $opts = New-Object Windows.Data.Pdf.PdfPageRenderOptions",
		"  $opts.DestinationWidth = [uint32][math]::Max(1, [math]::Round($page.Size.Width / 96 * " + strconv.Itoa(firstPageDPI) + "))",
		"  $opts.DestinationHeight = [uint32][math]::Max(1, [math]::Round($page.Size.Height / 96 * " + strconv.Itoa(firstPageDPI) + "))",
		"  $part = [System.IO.Path]::Combine(" + out + ", 'first.part')",
		"  $stream = [System.IO.WindowsRuntimeStreamExtensions]::AsRandomAccessStream([System.IO.File]::Create($part))",
		"  Done ($page.RenderToStreamAsync($stream, $opts))",
		"  $stream.Dispose()",
		"  [System.IO.File]::Move($part, [System.IO.Path]::Combine(" + out + ", '" + firstPageFile + "'))",
		"  $page.Dispose()",
		"  for ($i = 0; $i -lt $doc.PageCount; $i++) {",
		"    $page = $doc.GetPage($i)",
		"    $opts = New-Object Windows.Data.Pdf.PdfPageRenderOptions",
		"    $opts.DestinationWidth = [uint32][math]::Round($page.Size.Width / 96 * " + strconv.Itoa(SpoolDPI) + ")",
		"    $opts.DestinationHeight = [uint32][math]::Round($page.Size.Height / 96 * " + strconv.Itoa(SpoolDPI) + ")",
		// Written under another name and named once complete: the first page shows the moment it is drawn
		"    $part = [System.IO.Path]::Combine(" + out + ", ('page-{0:d4}.part' -f $i))",
		"    $stream = [System.IO.WindowsRuntimeStreamExtensions]::AsRandomAccessStream([System.IO.File]::Create($part))",
		"    Done ($page.RenderToStreamAsync($stream, $opts))",
		"    $stream.Dispose()",
		"    [System.IO.File]::Move($part, [System.IO.Path]::Combine(" + out + ", ('page-{0:d4}.png' -f $i)))",
		"    $page.Dispose()",
		"  }",
		"  Write-Output ('PAGES ' + $doc.PageCount)",
	}
}

// warmPDF is an empty one-page PDF the warm renderer draws once before it
// is ready: Windows' renderer takes half a second for its first page.
func warmPDF() []byte {
	// A line of text: drawing text is the part of the first page that takes long
	text := "BT /F1 12 Tf 6 30 Td (NeoPBX Fax 0123) Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 144 72] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(text), text),
	}
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, o := range objects {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return []byte(b.String())
}

// WindowsWarmRenderScript loads the renderer, says READY, and draws the one
// printout the next line of its input names (the PDF and the folder, split
// by a tab, which no Windows path has), as WindowsRenderScript does. Without
// a line it ends.
func WindowsWarmRenderScript(maxPages int) string {
	lines := append([]string{"$ErrorActionPreference = 'Stop'", "try {"}, windowsRenderSetup...)
	lines = append(lines,
		// One small page drawn into memory now: the printout's first page then draws as fast as the others
		"  [Windows.Storage.Streams.InMemoryRandomAccessStream, Windows.Storage.Streams, ContentType = WindowsRuntime] | Out-Null",
		"  $warm = Await ([Windows.Data.Pdf.PdfDocument]::LoadFromStreamAsync([System.IO.WindowsRuntimeStreamExtensions]::AsRandomAccessStream([System.IO.MemoryStream]::new([Convert]::FromBase64String('"+base64.StdEncoding.EncodeToString(warmPDF())+"'))))) ([Windows.Data.Pdf.PdfDocument])",
		"  $warmPage = $warm.GetPage(0)",
		"  $warmOpts = New-Object Windows.Data.Pdf.PdfPageRenderOptions",
		"  $warmOpts.DestinationWidth = 16; $warmOpts.DestinationHeight = 16",
		"  $warmStream = New-Object Windows.Storage.Streams.InMemoryRandomAccessStream",
		"  Done ($warmPage.RenderToStreamAsync($warmStream, $warmOpts))",
		"  $warmStream.Dispose(); $warmPage.Dispose()",
		"  $null = 'page-{0:d4}.png' -f 0",
		"  $null = 'a b'.Split([char]9)",
		"  [Console]::Out.WriteLine('READY'); [Console]::Out.Flush()",
		"  $line = [Console]::In.ReadLine()",
		"  if ($null -eq $line) { exit 0 }",
		"  $req = $line.Split([char]9)",
	)
	lines = append(lines, windowsRenderDrawFiles("$req[0]", "$req[1]", maxPages)...)
	return strings.Join(append(lines, windowsRenderFailed), "\n")
}

// RenderWithWindows draws a PDF's pages with Windows' own PDF renderer.
func RenderWithWindows(pdf, out string) ([]string, error) {
	stdout, errOut, _ := powershell(WindowsRenderScript(pdf, out, MaxPages), 5*time.Minute)
	return renderResult(stdout, errOut, out)
}

// renderResult reads what a renderer printed: the drawn pages in their
// order, or why there are none.
func renderResult(stdout, errOut, out string) ([]string, error) {
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	switch {
	case last == "TOOMANY":
		return nil, ErrSpoolTooManyPages
	case !strings.HasPrefix(last, "PAGES "):
		return nil, fmt.Errorf("faxprinter: %s %s", strings.TrimPrefix(last, "FAILED "), strings.TrimSpace(errOut))
	}
	files, _ := filepath.Glob(filepath.Join(out, "page-*.png"))
	sort.Strings(files)
	if n, _ := strconv.Atoi(strings.TrimPrefix(last, "PAGES ")); n != len(files) {
		return nil, fmt.Errorf("faxprinter: %d pages drawn of %d", len(files), n)
	}
	return files, nil
}

var spoolNameRE = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// SpoolFile is the file the Windows printer of a folder writes to.
func SpoolFile(dir string) string {
	return filepath.Join(dir, "spool", spoolNameRE.ReplaceAllString("printout.pdf", "_"))
}
