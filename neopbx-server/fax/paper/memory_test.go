package paper_test

import (
	"context"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/paper"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
)

// mostMemory is what printing may take at any moment, whatever the fax.
const mostMemory = 24 << 20

// A fax of 200 pages of noise, which no coding makes smaller, goes to a printer
// at 600 dots an inch without the server ever holding more than a page of it.
// As pictures 20 of them do, which is over the limit three times; with
// NEOPBX_TEST_LONG_FAX=1 all 200 go, for over a minute.
func TestALongFaxNeverIsInMemoryWhole(t *testing.T) {
	const pages = 200
	file, err := os.Create(filepath.Join(t.TempDir(), "fax.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	w := document.NewPDF(file)
	page, noise := document.NewPage(document.FaxWidth, 2291, document.FaxXRes, 196), rand.NewChaCha8([32]byte{7})
	for range pages {
		_, _ = noise.Read(page.Bits)
		if err := w.AddPage(page); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close("Fax", time.Time{}); err != nil {
		t.Fatal(err)
	}
	size, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		t.Fatal(err)
	}
	var got atomic.Int64
	printer := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		got.Store(n)
		rw.Header().Set("Content-Type", "application/ipp")
		_, _ = rw.Write(ipp.Encode(&ipp.Message{Major: 2, RequestID: 1, Groups: []ipp.Group{{Tag: ipp.TagOperation, Attrs: []ipp.Attr{
			ipp.ACharset("attributes-charset", "utf-8"), ipp.ALang("attributes-natural-language", "en")}}}}))
	}))
	defer printer.Close()
	ipp.AllowLocalPortsForTest(true)
	at, err := ipp.Candidates("ipp://" + printer.Listener.Addr().String() + "/ipp/print")
	if err != nil {
		t.Fatal(err)
	}
	for format, send := range map[string]int{ipp.FormatPDF: pages, ipp.FormatPWG: 20} {
		if os.Getenv("NEOPBX_TEST_LONG_FAX") != "" {
			send = pages
		}
		t.Run(format, func(t *testing.T) {
			most := watch()
			list, err := document.OpenPDF(file, size, document.Limits{MaxPages: pages, MaxPagePixels: document.ReceiveLimits.MaxPagePixels})
			if err != nil {
				t.Fatal(err)
			}
			info := ipp.Info{Formats: []string{format}, PWGTypes: []string{"sgray_8"}, PWG: []ipp.Resolution{{X: 600, Y: 600, Units: 3}}, Copies: 1}
			job, err := paper.Lay(first{list, send}, info, paper.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if err := (&ipp.Client{Address: at[0]}).Send(context.Background(), 1, job); err != nil {
				t.Fatal(err)
			}
			used := most()
			t.Logf("%d MB sent, %.1f MB of memory at most", got.Load()>>20, float64(used)/(1<<20))
			if got.Load() < int64(send)*int64(len(page.Bits)) {
				t.Errorf("only %d bytes arrived", got.Load())
			}
			if used > mostMemory {
				t.Errorf("printing took %d MB of memory, the limit is %d", used>>20, mostMemory>>20)
			}
		})
	}
}

// first are the first pages of a document.
type first struct {
	document.Pages
	n int
}

func (f first) Len() int { return f.n }

// watch measures how much more heap than now is in use, garbage included, until
// the function it answers is called.
func watch() func() uint64 {
	read := func() uint64 {
		s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/memory/classes/heap/unused:bytes"}}
		metrics.Read(s)
		return s[0].Value.Uint64() + s[1].Value.Uint64()
	}
	runtime.GC()
	debug.FreeOSMemory()
	before, most := read(), uint64(0)
	end, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			most = max(most, read())
			select {
			case <-end:
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	}()
	return func() uint64 {
		close(end)
		<-done
		return most - min(before, most)
	}
}
