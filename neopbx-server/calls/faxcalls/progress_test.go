//go:build calls

package faxcalls_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/ccitt"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// How a fax shows while it runs (docs/fax.md, Progress), against the real
// Asterisk and the carrier simulator's fax peer: the engine reads the
// running fax over the manager interface with the server's own manager
// user, and reports dialling, connected, each page and the end, in order.

// progressPages are pages of a few seconds each at 14400 bit/s: a frame,
// a box that moves from page to page and a few lines of "text".
func progressPages(t *testing.T, n int) ([]*document.Page, []byte) {
	t.Helper()
	var pages []*document.Page
	for i := 0; i < n; i++ {
		p := document.NewPage(document.FaxWidth, document.A4Rows(document.FineYRes), document.FaxXRes, document.FineYRes)
		for x := 150; x < document.FaxWidth-150; x++ {
			for _, y := range []int{150, 151, p.Height - 150} {
				p.Set(x, y)
			}
		}
		for y := 300 + i*200; y < 400+i*200; y++ {
			for x := 200 + i*300; x < 500+i*300; x++ {
				p.Set(x, y)
			}
		}
		for line := 0; line < 6; line++ {
			y := 1200 + line*40
			for x := 200; x < 1500; x++ {
				if (x/7+line+i)%5 != 0 && (x/40)%6 != 0 {
					for dy := 0; dy < 12; dy++ {
						if (x+dy)%3 != 0 {
							p.Set(x, y+dy)
						}
					}
				}
			}
		}
		pages = append(pages, p)
	}
	data, err := document.WriteTIFF(pages)
	if err != nil {
		t.Fatal(err)
	}
	return pages, data
}

// progressLog records a fax's progress from the engine's loop.
type progressLog struct {
	mu   sync.Mutex
	list []engine.FaxProgress
}

func (l *progressLog) add(p engine.FaxProgress) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.list = append(l.list, p)
}

func (l *progressLog) all() []engine.FaxProgress {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]engine.FaxProgress(nil), l.list...)
}

func (l *progressLog) trail() string {
	var b []string
	for _, p := range l.all() {
		b = append(b, fmt.Sprintf("%s %d/%d done %d %d bit/s t38 %v", p.Stage, p.Page, p.PageCount, p.PagesDone, p.RateBPS, p.T38))
	}
	return strings.Join(b, "\n")
}

// waitPage waits until the fax goes over page n.
func (l *progressLog) waitPage(ctx context.Context, n int) bool {
	for ctx.Err() == nil {
		for _, p := range l.all() {
			if p.Stage == engine.FaxTransferring && p.Page >= n {
				return true
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
	return false
}

// checkProgress fails unless the progress went dialling (for a fax sent),
// connected, every page from 1 to pages in order with a speed a modem
// runs at, and ended with every page done.
func checkProgress(t *testing.T, log *progressLog, out bool, pages int, t38 bool) {
	t.Helper()
	list := log.all()
	rank := map[engine.FaxStage]int{engine.FaxDialling: 0, engine.FaxConnected: 1, engine.FaxTransferring: 2, engine.FaxEnded: 3}
	var seen []int
	for i, p := range list {
		if i > 0 {
			a := list[i-1]
			if rank[p.Stage] < rank[a.Stage] || p.PagesDone < a.PagesDone || (p.Stage == engine.FaxTransferring && a.Stage == engine.FaxTransferring && p.Page < a.Page) {
				t.Fatalf("the progress went back at %d:\n%s", i, log.trail())
			}
		}
		if p.Stage == engine.FaxTransferring {
			if !slices.Contains(seen, p.Page) {
				seen = append(seen, p.Page)
			}
			if !slices.Contains([]int{2400, 4800, 7200, 9600, 12000, 14400}, p.RateBPS) {
				t.Fatalf("a speed no modem runs at:\n%s", log.trail())
			}
		}
	}
	want := []int{}
	for i := 1; i <= pages; i++ {
		want = append(want, i)
	}
	if !slices.Equal(seen, want) {
		t.Fatalf("pages %v, want %v:\n%s", seen, want, log.trail())
	}
	first := list[0].Stage
	if (out && first != engine.FaxDialling) || (!out && first != engine.FaxConnected) {
		t.Fatalf("first stage %s:\n%s", first, log.trail())
	}
	if !slices.ContainsFunc(list, func(p engine.FaxProgress) bool { return p.Stage == engine.FaxConnected }) {
		t.Fatalf("no connected stage:\n%s", log.trail())
	}
	last := list[len(list)-1]
	if last.Stage != engine.FaxEnded || last.PagesDone != pages || last.T38 != t38 {
		t.Fatalf("last progress %+v:\n%s", last, log.trail())
	}
}

// checkPace fails unless every page of a fax sent came with how long it
// should take and how long the fax still takes, and the pages took about
// that long (docs/fax.md, Movement within a page). It logs both, so a run
// shows how close the estimate is.
func checkPace(t *testing.T, log *progressLog, out bool, pages int) {
	t.Helper()
	began, planned, ended := map[int]time.Time{}, map[int]engine.FaxPace{}, map[int]time.Time{}
	for _, p := range log.all() {
		if p.Stage == engine.FaxTransferring && p.Page > p.PagesDone {
			if _, seen := began[p.Page]; !seen {
				began[p.Page] = p.Pace.Began
			}
			// The sizes come a moment after the fax began: the last word counts
			planned[p.Page] = p.Pace
		}
		if _, seen := ended[p.PagesDone]; !seen {
			ended[p.PagesDone] = p.At
		}
	}
	for n := 1; n <= pages; n++ {
		p, ok := planned[n]
		if !ok || p.Page <= 0 {
			t.Fatalf("page %d has no estimate:\n%s", n, log.trail())
		}
		took := ended[n].Sub(began[n])
		t.Logf("page %d: estimated %.1f s, took %.1f s, left %.1f s at its start", n, p.Page.Seconds(), took.Seconds(), p.Left(began[n]).Seconds())
		if p.Known != out {
			t.Errorf("page %d: known %v, want %v", n, p.Known, out)
		}
		// A page received goes by the ones before it, so only a fax sent is held to it
		if out && (took > 2*p.Page || p.Page > 2*took) {
			t.Errorf("page %d: estimated %s, took %s", n, p.Page, took)
		}
	}
}

// pageBits are the sizes of pages, as the fax service counts them.
func pageBits(pages []*document.Page) func() []engine.FaxPageBits {
	var bits []engine.FaxPageBits
	for _, p := range pages {
		b := ccitt.PageBits(p.Bits, p.Width, p.Height)
		bits = append(bits, engine.FaxPageBits{ECM: b.MMR, Plain: b.MH})
	}
	return func() []engine.FaxPageBits { return bits }
}

// liveFaxPages are the pages call.fax events named.
func liveFaxPages(pbx *calls.PBX) []int {
	var out []int
	for _, ev := range pbx.Live() {
		if ev.Type == engine.LiveCallFax && ev.Call != nil && ev.Call.Fax != nil && ev.Call.Fax.Page > 0 && !slices.Contains(out, ev.Call.Fax.Page) {
			out = append(out, ev.Call.Fax.Page)
		}
	}
	return out
}

func sendPageByPage(t *testing.T, t38 bool) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	setup := faxSetup(t38, results, nil)
	setup.FaxSessions = true
	pbx := calls.Start(t, setup)
	ctx := faxContext(t)
	pages, tiff := progressPages(t, 3)
	must(t, pbx.Asterisk.Put(ctx, sandbox.Upload{Dir: "/var/lib", Files: map[string][]byte{"neopbx-fax/out.tif": tiff}}))
	to := carriersim.FaxNumber(2)
	if !t38 {
		to = carriersim.AudioFaxNumber(2)
	}
	log := &progressLog{}
	id, err := pbx.Engine().SendFax(ctx, engine.FaxSendRequest{
		ExtensionID: "alice", Number: carriersim.National(to), File: "/var/lib/neopbx-fax/out.tif", BoxID: "box7", Pages: 3,
		Settings: engine.FaxSettings{ECM: true, StationID: "+49 30 23125101", Header: "NeoPBX call test", MaxDuration: 5 * time.Minute},
		Done:     func(r engine.FaxResult) { results <- r },
		Progress: log.add, PageBits: pageBits(pages),
	})
	must(t, err)
	r := waitResult(t, ctx, results)
	if !r.Success || r.Pages != 3 || r.T38 != t38 {
		t.Fatalf("result %+v", r)
	}
	checkProgress(t, log, true, 3, t38)
	checkPace(t, log, true, 3)
	if got := liveFaxPages(pbx); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("call.fax named pages %v", got)
	}
	got, err := pbx.Carrier.WaitRecord(faxContext(t), func(rec carriersim.Record) bool { return rec.Number == carriersim.National(to) && rec.Fax != nil })
	must(t, err)
	data, err := pbx.Carrier.ReadFile(ctx, got.Fax.File)
	must(t, err)
	samePages(t, pages, data)
	rec, err := pbx.WaitEnded(ctx, id)
	must(t, err)
	if rec.Segments[0].Kind != engine.SegmentFax || rec.Segments[0].Target.ID != "box7" || rec.Segments[0].Result != "fax_done" {
		t.Fatalf("segments %+v", rec.Segments)
	}
	pbx.AssertIdle(ctx)
}

func TestAFaxGoesOutPageByPageOverT38(t *testing.T) { sendPageByPage(t, true) }
func TestAFaxGoesOutPageByPageAsAudio(t *testing.T) { sendPageByPage(t, false) }

// The top speed of the settings holds on the line, although the far end
// could run faster: Asterisk itself does not hold a fax to it (docs/fax.md).
func TestAFaxKeepsToTheTopSpeed(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	setup := faxSetup(false, results, nil)
	pbx := calls.Start(t, setup)
	ctx := faxContext(t)
	_, tiff := progressPages(t, 1)
	must(t, pbx.Asterisk.Put(ctx, sandbox.Upload{Dir: "/var/lib", Files: map[string][]byte{"neopbx-fax/out.tif": tiff}}))
	_, err := pbx.Engine().SendFax(ctx, engine.FaxSendRequest{
		ExtensionID: "alice", Number: carriersim.National(carriersim.AudioFaxNumber(4)), File: "/var/lib/neopbx-fax/out.tif", BoxID: "box7", Pages: 1,
		Settings: engine.FaxSettings{ECM: true, MaxRate: 4800, StationID: "+49 30 23125101", MaxDuration: 5 * time.Minute},
		Done:     func(r engine.FaxResult) { results <- r },
	})
	must(t, err)
	if r := waitResult(t, ctx, results); !r.Success || r.RateBPS != 4800 {
		t.Fatalf("result %+v", r)
	}
	pbx.AssertIdle(ctx)
}

func receivePageByPage(t *testing.T, t38 bool) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	log := &progressLog{}
	setup := faxSetup(t38, results, nil)
	setup.FaxSessions = true
	setup.Extend = func(p *calls.PBX, dests *engine.Destinations, dir engine.Directory) engine.Directory {
		dests.Register(engine.DestinationFax, engine.ResolverFunc(func(c *engine.Call, ref engine.Ref) (engine.Application, error) {
			return engine.NewFaxReceive(engine.FaxReceiveSpec{
				Box: ref.ID, File: "/var/spool/asterisk/fax-in-" + c.ID + ".tif",
				Settings: engine.FaxSettings{ECM: true, StationID: "+49 30 23125105", MaxDuration: 5 * time.Minute},
				Done:     func(r engine.FaxResult) { results <- r },
				Progress: log.add,
			}), nil
		}))
		return dir
	}
	pbx := calls.Start(t, setup)
	ctx := faxContext(t)
	pages, tiff := progressPages(t, 3)
	_, err := pbx.Carrier.SendFax(ctx, carriersim.FaxRequest{Trunk: carriersim.Address, To: carriersim.AddressDID(5),
		From: "+493023125701", Pages: tiff, AudioOnly: !t38})
	must(t, err)
	r := waitResult(t, ctx, results)
	if !r.Success || r.Pages != 3 || r.T38 != t38 {
		t.Fatalf("result %+v", r)
	}
	checkProgress(t, log, false, 3, t38)
	checkPace(t, log, false, 3)
	if all := log.all(); all[0].BoxID != "box1" || all[0].Direction != engine.FaxIn || all[0].PageCount != 0 {
		t.Fatalf("first progress %+v", all[0])
	}
	got, err := sandbox.ReadBinary(ctx, pbx.Asterisk, "/var/spool/asterisk/fax-in-"+r.CallID+".tif")
	must(t, err)
	samePages(t, pages, got)
	if _, err := pbx.WaitEnded(ctx, r.CallID); err != nil {
		t.Fatal(err)
	}
	pbx.AssertIdle(ctx)
}

func TestAFaxArrivesPageByPageOverT38(t *testing.T) { receivePageByPage(t, true) }
func TestAFaxArrivesPageByPageAsAudio(t *testing.T) { receivePageByPage(t, false) }

// Cancelling a fax mid-page hangs its call up: the far end keeps the page
// that went over whole and nothing more, and the result says cancelled
// with that page.
func TestCancellingAFaxMidPageEndsItsCall(t *testing.T) {
	t.Parallel()
	results := make(chan engine.FaxResult, 1)
	setup := faxSetup(false, results, nil)
	setup.FaxSessions = true
	pbx := calls.Start(t, setup)
	ctx := faxContext(t)
	pages, tiff := progressPages(t, 3)
	must(t, pbx.Asterisk.Put(ctx, sandbox.Upload{Dir: "/var/lib", Files: map[string][]byte{"neopbx-fax/out.tif": tiff}}))
	to := carriersim.AudioFaxNumber(3)
	log := &progressLog{}
	id, err := pbx.Engine().SendFax(ctx, engine.FaxSendRequest{
		ExtensionID: "alice", Number: carriersim.National(to), File: "/var/lib/neopbx-fax/out.tif", BoxID: "box7", Pages: 3,
		Settings: engine.FaxSettings{ECM: true, StationID: "+49 30 23125101", Header: "NeoPBX call test", MaxDuration: 5 * time.Minute},
		Done:     func(r engine.FaxResult) { results <- r },
		Progress: log.add,
	})
	must(t, err)
	if !log.waitPage(ctx, 2) {
		t.Fatalf("the fax never reached page 2:\n%s", log.trail())
	}
	must(t, pbx.Engine().CancelFax(ctx, id))
	r := waitResult(t, ctx, results)
	if !r.Cancelled || r.Success || r.Pages != 1 {
		t.Fatalf("result %+v", r)
	}
	got, err := pbx.Carrier.WaitRecord(faxContext(t), func(rec carriersim.Record) bool { return rec.Number == carriersim.National(to) && rec.Fax != nil })
	must(t, err)
	if got.Fax.Status == "SUCCESS" || got.Fax.Pages != 1 {
		t.Fatalf("the far end got %+v", got.Fax)
	}
	data, err := pbx.Carrier.ReadFile(ctx, got.Fax.File)
	must(t, err)
	samePages(t, pages[:1], data)
	rec, err := pbx.WaitEnded(ctx, id)
	must(t, err)
	if rec.Segments[0].Result != "fax_cancelled" {
		t.Fatalf("segments %+v", rec.Segments)
	}
	pbx.AssertIdle(ctx)
}
