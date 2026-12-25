//go:build !windows

package faxprinter

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp/ipptest"
)

// localOn is a computer whose CUPS is a scripted printer.
func localOn(t *testing.T, dir string) (*Local, *ipptest.Printer) {
	t.Helper()
	p := ipptest.New(t, false)
	p.Handler = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/" { // CUPS-Get-Printers
			raw, _ := io.ReadAll(r.Body)
			m, _ := ipp.Decode(raw)
			out := &ipp.Message{Major: 2, RequestID: m.RequestID, Groups: []ipp.Group{{Tag: ipp.TagOperation, Attrs: []ipp.Attr{
				ipp.ACharset("attributes-charset", "utf-8"), ipp.ALang("attributes-natural-language", "en")}}}}
			for _, name := range []string{"office", "NeoPBX_Fax"} {
				out.Groups = append(out.Groups, ipp.Group{Tag: ipp.TagPrinter, Attrs: []ipp.Attr{ipp.AName("printer-name", name)}})
			}
			w.Header().Set("Content-Type", "application/ipp")
			_, _ = w.Write(ipp.Encode(out))
			return true
		}
		r.URL.Path = strings.Replace(strings.Replace(r.URL.Path, "/printers/office", "/ipp/print", 1), "/printers/NeoPBX_Fax", "/ipp/print", 1)
		return false
	}
	dial := func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", p.Address())
	}
	return &Local{Dir: dir, system: localCUPS{dial: dial, as: "clara"}, pause: 5 * time.Millisecond}, p
}

func faxPDF(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	w := document.NewPDF(&b)
	pg := document.NewPage(document.FaxWidth, 400, document.FaxXRes, document.FineYRes)
	pg.Set(20, 20)
	if err := w.AddPage(pg); err != nil {
		t.Fatal(err)
	}
	if err := w.Close("Fax", time.Time{}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func printLocal(t *testing.T, l *Local, d time.Duration) []LocalState {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	var got []LocalState
	_ = l.Print(ctx, LocalJob{ID: "7-0123456789ab", Printer: "office", Copies: 1, PDF: faxPDF(t)}, func(s LocalState) { got = append(got, s) })
	return got
}

// giveLocal gives a job to the print system and ends the program once it has it.
func giveLocal(t *testing.T, l *Local, p *ipptest.Printer) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			p.Set(func(p *ipptest.Printer) {
				if len(p.Jobs) > 0 && p.Jobs[0].Document != nil {
					cancel()
				}
			})
			time.Sleep(5 * time.Millisecond)
		}
	}()
	_ = l.Print(ctx, LocalJob{ID: "7-0123456789ab", Printer: "office", Copies: 1, PDF: faxPDF(t)}, func(LocalState) {})
}

func TestAComputerPrintsAJobOnce(t *testing.T) {
	dir := t.TempDir()
	l, p := localOn(t, dir)
	if got := printLocal(t, l, 5*time.Second); len(got) == 0 || got[len(got)-1] != (LocalState{localPrinted, ""}) {
		t.Fatalf("%v", got)
	}
	// The server repeats it after a lost answer, also to the app started anew
	again := &Local{Dir: dir, system: l.system, pause: l.pause}
	if got := printLocal(t, again, 5*time.Second); !slices.Equal(got, []LocalState{{localPrinted, ""}}) || p.Count() != 1 {
		t.Errorf("a second time: %v, %d came out", got, p.Count())
	}
}

func TestAComputerThatStopsInTheMiddle(t *testing.T) {
	for name, tc := range map[string]struct {
		lose  []uint16
		stops time.Duration
	}{
		"after the document, without an answer": {[]uint16{ipp.OpSendDocument, ipp.OpGetJobAttributes}, 200 * time.Millisecond},
		"after the job was made":                {[]uint16{ipp.OpCreateJob}, 200 * time.Millisecond},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			l, p := localOn(t, dir)
			p.Set(func(p *ipptest.Printer) {
				for _, op := range tc.lose {
					p.Lose[op] = true
				}
			})
			printLocal(t, l, tc.stops)
			p.Set(func(p *ipptest.Printer) { p.Lose = map[uint16]bool{} })
			got := printLocal(t, l, 5*time.Second)
			if len(got) == 0 || got[len(got)-1].State != localPrinted || p.Count() != 1 {
				t.Errorf("%v, %d came out", got, p.Count())
			}
		})
	}
}

func TestAComputersPrinterWithoutPaper(t *testing.T) {
	l, p := localOn(t, t.TempDir())
	p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 5, []string{"media-empty-error"} })
	if got := printLocal(t, l, 150*time.Millisecond); !slices.Equal(got, []LocalState{{localPrinting, "no_paper"}}) || len(p.Jobs) != 0 {
		t.Errorf("%v, %d jobs", got, len(p.Jobs))
	}
}

func TestAComputerKeepsItsNumberWithItsJournal(t *testing.T) {
	dir := t.TempDir()
	l, _ := localOn(t, dir)
	first, _ := l.Offer(context.Background())
	second, _ := l.Offer(context.Background())
	other, _ := localOn(t, t.TempDir())
	third, _ := other.Offer(context.Background())
	if len(first.Computer) != 32 || first.Computer != second.Computer || first.Computer == third.Computer {
		t.Errorf("%v, %v, %v", first, second, third)
	}
}

// A fax the print system refuses each time ends, so the next one gets its turn;
// a busy one is waited for.
func TestAFaxTheComputerRefusesEnds(t *testing.T) {
	l, p := localOn(t, t.TempDir())
	p.Set(func(p *ipptest.Printer) { p.Refuse[ipp.OpSendDocument] = 0x0408 })
	if got := printLocal(t, l, 5*time.Second); len(got) == 0 || got[len(got)-1] != (LocalState{localFailed, "gave_up"}) || p.Count() != 0 {
		t.Errorf("%v, %d came out", got, p.Count())
	}
	busy, p := localOn(t, t.TempDir())
	p.Set(func(p *ipptest.Printer) { p.Refuse[ipp.OpSendDocument] = 0x0507 })
	if got := printLocal(t, busy, 400*time.Millisecond); len(got) == 0 || got[len(got)-1].final() {
		t.Errorf("busy: %v", got)
	}
}

// Two phone systems number their jobs alike, and so does one after a backup was
// restored.
func TestAnotherFaxWithTheSameNumberIsPrinted(t *testing.T) {
	l, p := localOn(t, t.TempDir())
	printLocal(t, l, 5*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := l.Print(ctx, LocalJob{ID: "7-ba9876543210", Printer: "office", Copies: 1, PDF: faxPDF(t)}, func(LocalState) {}); err != nil || p.Count() != 2 {
		t.Errorf("%d came out, %v", p.Count(), err)
	}
}

// The program of an app that ended goes on beside the one the next app starts.
func TestTwoProgramsPrintAJobOnce(t *testing.T) {
	dir := t.TempDir()
	l, p := localOn(t, dir)
	p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 5, []string{"paused"} })
	var both sync.WaitGroup
	for _, one := range []*Local{l, {Dir: dir, system: l.system, pause: l.pause}} {
		both.Go(func() { printLocal(t, one, 5*time.Second) })
	}
	time.Sleep(200 * time.Millisecond)
	p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 3, nil })
	if both.Wait(); p.Count() != 1 {
		t.Errorf("%d came out", p.Count())
	}
}

func TestAPrinterThatIsNotOfferedGetsNothing(t *testing.T) {
	l, p := localOn(t, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	var got []LocalState
	_ = l.Print(ctx, LocalJob{ID: "8-0123456789ab", Printer: "NeoPBX_Fax", Copies: 1, PDF: faxPDF(t)}, func(s LocalState) { got = append(got, s) })
	if !slices.Equal(got, []LocalState{{localPrinting, "missing"}}) || len(p.Jobs) != 0 {
		t.Errorf("%v, %d jobs", got, len(p.Jobs))
	}
}

// endsTheProgram is a print system over which the program ends.
type endsTheProgram struct{ given int }

func (*endsTheProgram) Printers(context.Context) ([]LocalPrinter, error) {
	return []LocalPrinter{{Name: "office"}}, nil
}
func (*endsTheProgram) Ready(context.Context, string) string { return "" }
func (e *endsTheProgram) Give(context.Context, LocalJob, string, func(uint32, bool) error) (bool, error) {
	e.given++
	panic(errors.New("the program ends"))
}
func (*endsTheProgram) Follow(context.Context, localEntry) (LocalState, bool, error) {
	return LocalState{}, true, nil
}

func (*endsTheProgram) Cancel(context.Context, localEntry) (bool, error) { return true, nil }

func TestAFaxThatEndsTheProgramIsGivenUp(t *testing.T) {
	dir, system := t.TempDir(), &endsTheProgram{}
	var last LocalState
	for range 6 {
		func() {
			defer func() { _ = recover() }()
			_ = (&Local{Dir: dir, system: system, pause: time.Millisecond}).Print(context.Background(),
				LocalJob{ID: "7-0123456789ab", Printer: "office", Copies: 1}, func(s LocalState) { last = s })
		}()
	}
	if system.given != 3 || last != (LocalState{localFailed, "gave_up"}) {
		t.Errorf("given %d times, then %v", system.given, last)
	}
}

// A fax the server wants no more is taken back, by an app started anew too, and
// never printed again. Where the print system had begun, nobody knows what is on
// paper.
func TestAJobIsTakenBack(t *testing.T) {
	const id = "7-0123456789ab"
	for name, tc := range map[string]struct {
		begun, printed bool
		want           LocalState
	}{
		"in the queue": {false, false, LocalState{localFailed, "cancelled_there"}},
		"begun":        {true, false, LocalState{localUnsure, ""}},
		"printed":      {true, true, LocalState{localPrinted, ""}},
	} {
		t.Run(name, func(t *testing.T) {
			l, p := localOn(t, t.TempDir())
			p.Set(func(p *ipptest.Printer) { p.Finish, p.Hold = false, !tc.begun })
			giveLocal(t, l, p)
			if o, err := l.Offer(context.Background()); err != nil || !slices.Equal(o.Held, []string{id}) {
				t.Fatalf("it holds %v, %v", o.Held, err)
			}
			if tc.printed {
				p.Set(func(p *ipptest.Printer) { p.Print(p.Jobs[0]) })
			}
			if err := l.Drop(context.Background(), id); err != nil {
				t.Fatal(err)
			}
			papers := p.Count()
			if p.Set(func(p *ipptest.Printer) { p.Finish, p.Hold = true, false }); len(p.Jobs) != 1 || !tc.printed && p.Jobs[0].State != 7 {
				t.Errorf("the job at the printer: %+v", p.Jobs[0])
			}
			if got := printLocal(t, l, time.Second); !slices.Equal(got, []LocalState{tc.want}) || p.Count() != papers {
				t.Errorf("handed out again: %v, %d came out", got, p.Count())
			}
			if o, err := l.Offer(context.Background()); err != nil || len(o.Held) != 0 {
				t.Errorf("it still holds %v, %v", o.Held, err)
			}
		})
	}
	// One that never came is not printed either
	l, p := localOn(t, t.TempDir())
	if err := l.Drop(context.Background(), id); err != nil {
		t.Error(err)
	}
	if got := printLocal(t, l, time.Second); !slices.Equal(got, []LocalState{{localFailed, "cancelled_there"}}) || p.Count() != 0 {
		t.Errorf("never here: %v, %d came out", got, p.Count())
	}
}

// Two phone systems, or two accounts of one, share a computer and nothing else.
func TestEachPhoneSystemHasItsOwnJournal(t *testing.T) {
	dir := t.TempDir()
	first, p := localOn(t, dir)
	p.Set(func(p *ipptest.Printer) { p.Hold = true })
	first.For = "fernhill/1"
	second := &Local{Dir: dir, For: "fernhill/2", system: first.system, pause: first.pause}
	giveLocal(t, first, p)
	a, _ := first.Offer(context.Background())
	b, _ := second.Offer(context.Background())
	if a.Computer == b.Computer || len(a.Held) != 1 || len(b.Held) != 0 {
		t.Errorf("the first is %s with %v, the second %s with %v", a.Computer, a.Held, b.Computer, b.Held)
	}
	if err := second.Drop(context.Background(), a.Held[0]); err != nil || p.Jobs[0].State != 4 {
		t.Errorf("the second took the first one's job back: %+v, %v", p.Jobs[0], err)
	}
	outside := &Local{Dir: dir, For: "../../elsewhere", system: first.system, pause: first.pause}
	if _, err := outside.Offer(context.Background()); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "paper")); len(entries) != 3 {
		t.Errorf("%d folders", len(entries))
	}
}
