package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// fakeSessions reads the fake's running faxes as AMI's FAXSession would.
type fakeSessions struct{ f *fake.Fake }

func (s fakeSessions) FaxSession(ctx context.Context, channel string) (FaxSessionState, error) {
	info, ok := s.f.FaxSession(channel)
	if !ok {
		return FaxSessionState{}, errors.New("no fax session")
	}
	return FaxSessionState{Page: info.Page, PagesDone: info.PagesDone, RateBPS: info.RateBPS, Negotiated: info.Negotiated}, nil
}

// forgettingSessions is fakeSessions that records the channels whose fax
// ended (FaxSessionForgetter).
type forgettingSessions struct {
	fakeSessions
	mu     sync.Mutex
	forgot []string
}

func (s *forgettingSessions) ForgetFaxSession(channel string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgot = append(s.forgot, channel)
}

// progressHarness is the fax harness with the fake playing every fax, the
// pages read from it, and every progress recorded.
type progressHarness struct {
	*faxHarness
	progress []FaxProgress
}

func newProgressHarness(t *testing.T, script fake.FaxScript, change ...func(*Routing)) *progressHarness {
	t.Helper()
	h := &progressHarness{}
	h.faxHarness = newFaxHarness(t, change...)
	h.eng.cfg.FaxSessions = fakeSessions{h.ast}
	h.ast.PlayFaxes(script)
	// The fax box's receive application reports its progress here.
	h.eng.dests.Register(DestinationFax, ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		return NewFaxReceive(FaxReceiveSpec{
			Box: ref.ID, File: faxFile, Settings: FaxSettings{ECM: true, MaxDuration: 10 * time.Minute},
			Done:     func(r FaxResult) { h.results = append(h.results, r) },
			Progress: func(p FaxProgress) { h.progress = append(h.progress, p) },
		}), nil
	}))
	return h
}

// step moves the clock a second and waits for the poll it starts.
func (h *progressHarness) step() {
	h.t.Helper()
	h.advance(time.Second)
	for range 20 {
		time.Sleep(2 * time.Millisecond)
		h.settle()
	}
}

func (h *progressHarness) sendFax(number string, pages int) string {
	h.t.Helper()
	id, err := h.eng.SendFax(context.Background(), FaxSendRequest{
		ExtensionID: "alice", Number: number, File: "/var/lib/neopbx/media/fax/out-1.tif", BoxID: "box7", Pages: pages,
		Settings: FaxSettings{ECM: true, StationID: "+49 30 23125001", MaxDuration: 10 * time.Minute},
		Done:     func(r FaxResult) { h.results = append(h.results, r) },
		Progress: func(p FaxProgress) { h.progress = append(h.progress, p) },
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return id
}

// trail is the progress as "stage page/count", one entry per change.
func (h *progressHarness) trail() []string {
	var out []string
	for _, p := range h.progress {
		out = append(out, fmt.Sprintf("%s %d/%d done %d", p.Stage, p.Page, p.PageCount, p.PagesDone))
	}
	return out
}

// checkOrder fails unless the stages never go back and the pages only
// rise.
func (h *progressHarness) checkOrder() {
	h.t.Helper()
	rank := map[FaxStage]int{FaxDialling: 0, FaxConnected: 1, FaxTransferring: 2, FaxEnded: 3}
	for i := 1; i < len(h.progress); i++ {
		a, b := h.progress[i-1], h.progress[i]
		if rank[b.Stage] < rank[a.Stage] || b.PagesDone < a.PagesDone || (b.Stage == FaxTransferring && a.Stage == FaxTransferring && b.Page < a.Page) {
			h.t.Fatalf("progress went back at %d: %v", i, h.trail())
		}
	}
}

func TestASentFaxReportsEveryStageAndPageInOrder(t *testing.T) {
	h := newProgressHarness(t, fake.FaxScript{Pages: 3, Negotiate: 2 * time.Second, PageTime: 4 * time.Second, T38: true, RateBPS: 9600})
	sessions := &forgettingSessions{fakeSessions: fakeSessions{h.ast}}
	h.eng.cfg.FaxSessions = sessions
	id := h.sendFax("03023125950", 3)
	if len(h.progress) != 1 || h.progress[0].Stage != FaxDialling || h.progress[0].PageCount != 3 || h.progress[0].BoxID != "box7" ||
		h.progress[0].Direction != FaxOut {
		t.Fatalf("first progress %+v", h.progress)
	}
	// The live call is a fax call from its first moment.
	if calls := h.liveCalls(); len(calls) != 1 || calls[0].Fax == nil || calls[0].Fax.Direction != FaxOut || calls[0].Fax.BoxID != "box7" {
		t.Fatalf("live calls %+v", calls)
	}
	for range 25 {
		h.step()
	}
	want := []string{"dialling 0/3 done 0", "connected 0/3 done 0", "transferring 1/3 done 0", "transferring 2/3 done 1",
		"transferring 3/3 done 2", "transferring 3/3 done 3", "ended 0/3 done 3"}
	got := h.trail()
	// The T.38 switch adds a change of its own; the pages must be these.
	var pages []string
	for _, g := range got {
		if len(pages) == 0 || pages[len(pages)-1] != g {
			pages = append(pages, g)
		}
	}
	if strings.Join(pages, ", ") != strings.Join(want, ", ") {
		t.Fatalf("progress\n got %v\nwant %v", got, want)
	}
	h.checkOrder()
	last := h.progress[len(h.progress)-1]
	if !last.T38 || last.RateBPS != 9600 {
		t.Fatalf("last progress %+v", last)
	}
	if len(h.results) != 1 || !h.results[0].Success || h.results[0].Pages != 3 || h.results[0].Cancelled {
		t.Fatalf("results %+v", h.results)
	}
	rec := h.call(id)
	if len(rec.Segments) == 0 || rec.Segments[0].Kind != SegmentFax || rec.Segments[0].Target.ID != "box7" || rec.Segments[0].Result != "fax_done" {
		t.Fatalf("segments %+v", rec.Segments)
	}
	for _, s := range rec.Segments {
		if s.Kind == "ring" {
			t.Fatalf("a fax call has a ringing segment: %+v", rec.Segments)
		}
	}
	// call.fax went out with the pages.
	n := 0
	for _, ev := range h.sink.Events() {
		if ev.Type == LiveCallFax && ev.Call.Fax != nil && ev.Call.Fax.Page > 0 {
			n++
		}
	}
	if n < 3 {
		t.Fatalf("%d call.fax events with a page", n)
	}
	// The reader is told that the channel's fax ended.
	sessions.mu.Lock()
	forgot := sessions.forgot
	sessions.mu.Unlock()
	if len(forgot) != 1 || forgot[0] == "" {
		t.Fatalf("forgotten channels %q", forgot)
	}
	h.assertClean()
}

func TestAReceivedFaxReportsThePagesThatArrived(t *testing.T) {
	h := newProgressHarness(t, fake.FaxScript{Pages: 2, Negotiate: 2 * time.Second, PageTime: 6 * time.Second})
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	for range 20 {
		h.step()
	}
	// After a page the next is named three seconds later; after the last
	// no page 3 shows, although Asterisk names one while the machines say
	// goodbye.
	want := "connected 0/0 done 0, transferring 1/0 done 0, transferring 1/0 done 1, transferring 2/0 done 1, transferring 2/0 done 2, ended 0/0 done 2"
	if got := strings.Join(h.trail(), ", "); got != want {
		t.Fatalf("progress\n got %s\nwant %s", got, want)
	}
	if h.progress[0].BoxID != "box1" || h.progress[0].Direction != FaxIn {
		t.Fatalf("progress %+v", h.progress[0])
	}
	if len(h.results) != 1 || !h.results[0].Success || h.results[0].Pages != 2 {
		t.Fatalf("results %+v", h.results)
	}
	h.assertClean()
}

func TestAnOutgoingFaxCallIsAFaxCall(t *testing.T) {
	// #1452: recording, hold and listening in are refused on it as on
	// every fax call.
	h := newProgressHarness(t, fake.FaxScript{Pages: 2, PageTime: time.Minute})
	id := h.sendFax("03023125950", 2)
	h.step()
	h.step()
	err := h.eng.WithCall(context.Background(), id, func(c *Call) error {
		if !c.FaxCall() {
			return errors.New("not a fax call")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.eng.Hold(context.Background(), id, "alice"); !errors.Is(err, ErrFaxCall) {
		t.Fatalf("hold: %v", err)
	}
}

func TestCancellingAFaxEndsItAtEveryStep(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps int
		pages int
	}{
		{"while it rings", 0, 0},
		{"while the machines negotiate", 2, 0},
		{"mid-page", 9, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newProgressHarness(t, fake.FaxScript{Pages: 3, Negotiate: 2 * time.Second, PageTime: 5 * time.Second})
			if tc.steps == 0 {
				h.carrierA.SetBehaviour(fake.Behaviour{AnswerAfter: time.Hour})
			}
			id := h.sendFax("03023125950", 3)
			for range tc.steps {
				h.step()
			}
			if err := h.eng.CancelFax(context.Background(), id); err != nil {
				t.Fatal(err)
			}
			for range 5 {
				h.step()
			}
			if len(h.results) != 1 {
				t.Fatalf("results %+v", h.results)
			}
			r := h.results[0]
			if !r.Cancelled || r.Success || r.Pages != tc.pages {
				t.Fatalf("result %+v", r)
			}
			rec := h.call(id)
			if rec.Outcome == "" || rec.EndedAt.IsZero() {
				t.Fatalf("record %+v", rec)
			}
			if last := h.progress[len(h.progress)-1]; last.Stage != FaxEnded || last.PagesDone != tc.pages {
				t.Fatalf("progress %v", h.trail())
			}
			if err := h.eng.CancelFax(context.Background(), id); !errors.Is(err, ErrCallNotFound) {
				t.Fatalf("a second cancel: %v", err)
			}
			h.assertClean()
		})
	}
}

func TestAFarEndThatHangsUpEndsTheFaxWithThePagesItTook(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps int
		pages int
		err   string
	}{
		{"while the machines negotiate", 1, 0, "The call dropped prematurely"},
		{"mid-page", 14, 2, "The call dropped prematurely"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newProgressHarness(t, fake.FaxScript{Pages: 3, Negotiate: 2 * time.Second, PageTime: 5 * time.Second})
			h.sendFax("03023125950", 3)
			for range tc.steps {
				h.step()
			}
			h.carrierA.HangUp()
			for range 5 {
				h.step()
			}
			if len(h.results) != 1 || h.results[0].Cancelled || h.results[0].Pages != tc.pages || h.results[0].Error != tc.err {
				t.Fatalf("results %+v", h.results)
			}
			h.assertClean()
		})
	}
}

func TestAFaxThatRanOnWhileTheEngineRestartedComesBackAsItsResult(t *testing.T) {
	h := newProgressHarness(t, fake.FaxScript{Pages: 2, Negotiate: time.Second, PageTime: 4 * time.Second})
	type returned struct {
		file string
		r    FaxResult
	}
	got := make(chan returned, 1)
	h.sendFax("03023125950", 2)
	h.step()
	h.step()
	h.stopEngine()
	h.cfg.FaxReturned = func(file string, r FaxResult) { got <- returned{file, r} }
	h.cfg.FaxSessions = fakeSessions{h.ast}
	h.startEngine()
	// The returned fax is read and hung up outside the loop: its events
	// come while the clock moves on.
	h.lenient = true
	h.settle()
	h.advance(20 * time.Second)
	select {
	case x := <-got:
		if x.file != "/var/lib/neopbx/media/fax/out-1.tif" || !x.r.Success || x.r.Pages != 2 {
			t.Fatalf("returned %+v", x)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the fax's result did not come back")
	}
	for range 10 {
		time.Sleep(2 * time.Millisecond)
		h.settle()
	}
	// No call was made of the channel that came back, and it is gone.
	if calls := h.liveCalls(); len(calls) != 0 {
		t.Fatalf("live calls %+v", calls)
	}
	if _, ok := h.ast.ChannelState(asterisk.ChannelID("c1-1")); ok {
		t.Fatal("the fax's channel is still there")
	}
	n := 0
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "originate") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("dialled again: %v", h.ast.Actions())
	}
}
