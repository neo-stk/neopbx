package fax

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// cancelSender is a fake engine that can also end a fax's call: CancelFax
// hands the request's Done the result a hung up call brings, with the
// pages that went over.
type cancelSender struct {
	fakeSender
	f         *fixture
	pagesDone int
	// delay holds the result back, as a real call takes a moment to end;
	// hold, when set, holds it until the test closes it.
	delay time.Duration
	hold  chan struct{}

	mu      sync.Mutex
	cancels []string
	workers sync.WaitGroup
}

// hungUp is the calls ended so far.
func (s *cancelSender) hungUp() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.cancels)
}

func (s *cancelSender) CancelFax(ctx context.Context, callID string) error {
	s.mu.Lock()
	s.cancels = append(s.cancels, callID)
	s.mu.Unlock()
	req := s.reqs[len(s.reqs)-1]
	s.workers.Go(func() {
		time.Sleep(s.delay)
		if s.hold != nil {
			<-s.hold
		}
		req.Done(engine.FaxResult{CallID: callID, Status: "FAILED", Error: "The call dropped prematurely", Pages: s.pagesDone,
			Outcome: engine.OutcomeAnswered, Cancelled: true})
		s.f.s.RunOnce(s.f.ctx)
	})
	return nil
}

// busWatch records the fax's live messages and webhook events.
type busWatch struct {
	mu    sync.Mutex
	live  []*live.Message
	hooks []Event
}

func watchBus(t *testing.T, f *fixture) *busWatch {
	bus := events.NewBus()
	f.s.o.Bus = bus
	w := &busWatch{}
	ls := bus.SubscribeBuffered(live.BusType, 1024)
	hs := bus.SubscribeBuffered(BusType, 1024)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-ls.Ch:
				if m, ok := ev.Payload.(*live.Message); ok && m.Fax != nil {
					w.mu.Lock()
					w.live = append(w.live, m)
					w.mu.Unlock()
				}
			case ev := <-hs.Ch:
				if e, ok := ev.Payload.(Event); ok {
					w.mu.Lock()
					w.hooks = append(w.hooks, e)
					w.mu.Unlock()
				}
			}
		}
	}()
	t.Cleanup(func() { cancel(); <-done; bus.Unsubscribe(ls); bus.Unsubscribe(hs) })
	return w
}

// hookTypes waits a moment for the webhook events that go out in the
// background and returns their types.
func (w *busWatch) hookTypes(want ...string) []string {
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := w.hooksNow()
		missing := false
		for _, x := range want {
			missing = missing || !slices.Contains(got, x)
		}
		if !missing || time.Now().After(deadline) {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (w *busWatch) hooksNow() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, h := range w.hooks {
		out = append(out, h.Type+":"+h.Fax.Stage)
	}
	return out
}

func (w *busWatch) lastLive(t *testing.T) (live.Fax, *live.Message) {
	t.Helper()
	time.Sleep(20 * time.Millisecond)
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.live) == 0 {
		t.Fatal("no fax.changed message")
	}
	m := w.live[len(w.live)-1]
	return *m.Fax, m
}

func TestProgressWorkerDrainsInOrderAndExitsBetweenBursts(t *testing.T) {
	fixture := newFixture(t, storetest.Migrated(t))
	_, box := fixture.sender()
	id := fixture.receivedFax(box)
	service := fixture.s
	service.o.Bus = events.NewBus()
	for _, first := range []int{1, 4} {
		synctest.Test(t, func(t *testing.T) {
			sub := service.o.Bus.SubscribeBuffered(BusType, 3)
			defer service.o.Bus.Unsubscribe(sub)
			for page := first; page < first+3; page++ {
				service.hookLater(id, false, running{stage: StageReceiving, page: page})
			}
			for page := first; page < first+3; page++ {
				event := <-sub.Ch
				if got := event.Payload.(Event).Fax.Page; got != page {
					t.Fatalf("got page %d, want %d", got, page)
				}
			}
		})
	}
}

func TestASentFaxShowsEveryStageWaitsForARetryAndGoesOut(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		w := watchBus(t, f)
		set := DefaultSettings()
		set.Attempts, set.RetryMinutes = 3, 5
		if err := SaveSettings(f.ctx, db, set, f.now); err != nil {
			t.Fatal(err)
		}
		_ = f.s.Reload(f.ctx)
		jana, b := f.sender()
		x, err := f.submit(jana, b, "03023125950", pngUpload(t), true)
		if err != nil {
			t.Fatal(err)
		}
		if x.Stage != StageQueued || x.Pages != 2 || x.PagesDone != 0 {
			t.Fatalf("queued %+v", x)
		}
		snd := &fakeSender{}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		req := snd.reqs[0]
		if req.BoxID != idText(b.ID) || req.Pages != 2 || req.Progress == nil {
			t.Fatalf("request %+v", req)
		}
		stage := func() Fax {
			t.Helper()
			got, err := GetFax(f.ctx, db, x.ID)
			if err != nil {
				t.Fatal(err)
			}
			return f.s.Overlay(got)
		}
		if got := stage(); got.Stage != StageDialling {
			t.Fatalf("before the engine says anything: %s", got.Stage)
		}
		call := engine.FaxCall{BoxID: idText(b.ID), Direction: engine.FaxOut, PageCount: 2}
		for _, step := range []struct {
			stage engine.FaxStage
			page  int
			done  int
			want  string
		}{
			{engine.FaxDialling, 0, 0, StageDialling},
			{engine.FaxConnected, 0, 0, StageConnected},
			{engine.FaxTransferring, 1, 0, StageSending},
			{engine.FaxTransferring, 2, 1, StageSending},
		} {
			call.Stage, call.Page, call.PagesDone, call.RateBPS = step.stage, step.page, step.done, 9600
			req.Progress(engine.FaxProgress{CallID: "c1", FaxCall: call})
			got := stage()
			if got.Stage != step.want || got.Page != step.page || got.PagesDone != step.done || got.Pages != 2 {
				t.Fatalf("at %s page %d: %+v", step.stage, step.page, got)
			}
		}
		// The far end was busy after all (a second machine on the line):
		// the fax waits for its next try, and says so.
		req.Done(engine.FaxResult{Status: "FAILED", Error: "BUSY", Outcome: engine.OutcomeBusy})
		f.s.RunOnce(f.ctx)
		got := stage()
		if got.Stage != StageRetryWait || got.Error != ReasonBusy || got.Attempts != 1 || got.MaxAttempts != 3 ||
			!got.NextAttemptAt.Time.Equal(f.now.Add(5*time.Minute)) || got.Page != 0 {
			t.Fatalf("waiting for the retry %+v", got)
		}
		if lf, m := w.lastLive(t); lf.Stage != StageRetryWait || lf.Error != ReasonBusy || lf.Event != "retry_scheduled" || lf.Attempts != 1 ||
			lf.MaxAttempts != 3 || lf.NextAttemptAt == nil || m.Type != live.TypeFax {
			t.Fatalf("live %+v", lf)
		}
		f.advance(6 * time.Minute)
		f.s.RunOnce(f.ctx)
		if len(snd.reqs) != 2 {
			t.Fatalf("%d tries", len(snd.reqs))
		}
		snd.reqs[1].Done(engine.FaxResult{Success: true, Status: "SUCCESS", Pages: 2, RateBPS: 14400, Outcome: engine.OutcomeAnswered})
		f.s.RunOnce(f.ctx)
		got = stage()
		if got.Stage != StageDone || got.PagesDone != 2 || got.Attempts != 2 || got.Error != "" {
			t.Fatalf("sent %+v", got)
		}
		wanted := []string{"fax.progress:queued", "fax.progress:dialling", "fax.progress:connected", "fax.progress:sending",
			"fax.page:sending", "fax.progress:retry_wait", "fax.sent:done"}
		hooks := w.hookTypes(wanted...)
		for _, want := range wanted {
			if !slices.Contains(hooks, want) {
				t.Errorf("no webhook %s in %v", want, hooks)
			}
		}
	})
}

// Deleting a fax mid-page stops its call the way cancel does and then
// deletes it: no call runs on without its row, and no retry follows.
func TestDeletingAFaxMidPageStopsItsCallAndDeletesIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		x, err := f.submit(jana, b, "03023125950", pngUpload(t), true)
		if err != nil {
			t.Fatal(err)
		}
		snd := &cancelSender{f: f, pagesDone: 1, delay: 300 * time.Millisecond}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		cur, _ := GetFax(f.ctx, db, x.ID)
		if cur.Status != StatusSending {
			t.Fatalf("fax %+v", cur)
		}
		if err := f.s.Delete(f.ctx, []Fax{cur}, func(*store.Tx, Fax) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(snd.cancels, []string{"c1"}) {
			t.Fatalf("cancels %v", snd.cancels)
		}
		if _, err := GetFax(f.ctx, db, x.ID); !errors.Is(err, ErrFaxNotFound) {
			t.Fatalf("the fax is still there: %v", err)
		}
		snd.workers.Wait()
		f.advance(time.Hour)
		f.s.RunOnce(f.ctx)
		if len(snd.reqs) != 1 {
			t.Fatalf("%d tries after deleting", len(snd.reqs))
		}
	})
}

func TestCancellingAFaxMidPageKeepsItsPagesAndStartsNoRetry(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		w := watchBus(t, f)
		jana, b := f.sender()
		x, err := f.submit(jana, b, "03023125950", pngUpload(t), true)
		if err != nil {
			t.Fatal(err)
		}
		snd := &cancelSender{f: f, pagesDone: 1}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		req := snd.reqs[0]
		req.Progress(engine.FaxProgress{CallID: "c1", FaxCall: engine.FaxCall{Direction: engine.FaxOut, Stage: engine.FaxTransferring, Page: 2, PagesDone: 1, PageCount: 2}})
		cur, _ := GetFax(f.ctx, db, x.ID)
		audited := 0
		got, err := f.s.Cancel(f.ctx, cur, func(tx *store.Tx) error { audited++; return nil })
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != StatusCancelled || got.Stage != StageCancelled || got.PagesDone != 1 || got.Pages != 2 || got.Error != "" || audited != 1 {
			t.Fatalf("cancelled %+v (audited %d)", got, audited)
		}
		if lf, _ := w.lastLive(t); lf.Event != "cancelled" || lf.PagesDone != 1 || lf.Pages != 2 {
			t.Fatalf("live %+v", lf)
		}
		if !slices.Equal(snd.cancels, []string{"c1"}) {
			t.Fatalf("cancels %v", snd.cancels)
		}
		// No retry, and no delivery report for a fax the person stopped.
		snd.workers.Wait()
		f.advance(time.Hour)
		f.s.RunOnce(f.ctx)
		if len(snd.reqs) != 1 {
			t.Fatalf("%d tries after cancelling", len(snd.reqs))
		}
		if mails := f.sinkMails(); len(mails) != 0 {
			t.Fatalf("mails %+v", mails)
		}
		if hooks := w.hookTypes("fax.cancelled:cancelled"); !slices.Contains(hooks, "fax.cancelled:cancelled") {
			t.Fatalf("hooks %v", hooks)
		}
		// Send again goes out again.
		again, err := f.s.Retry(f.ctx, got, *got.SentBy, func(tx *store.Tx) error { return nil })
		if err != nil || again.Stage != StageQueued || again.PagesDone != 0 {
			t.Fatalf("send again %+v %v", again, err)
		}
		f.s.RunOnce(f.ctx)
		if len(snd.reqs) != 2 {
			t.Fatalf("%d tries after sending again", len(snd.reqs))
		}
	})
}

func TestARunningFaxGoesOnlyToWhoMaySeeIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		w := watchBus(t, f)
		jana, b := f.sender()
		x, err := f.submit(jana, b, "03023125950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		// A running fax goes to whoever reads its box and whoever its
		// box's rule reaches (Readers, Reaches), as every fax event.
		_, m := w.lastLive(t)
		a := m.Audience
		if !slices.Equal(a.Accounts, []int64{jana}) || a.Reach == nil || m.Fax.ID != idText(x.ID) || m.Fax.Stage != StageQueued {
			t.Fatalf("audience %+v of %+v", a, m.Fax)
		}
		if !a.Reach(access.TestGrants(map[int64][]string{f.main: {"fax.edit"}})) || a.Reach(access.TestGrants(map[int64][]string{f.sales: {"fax.edit"}})) {
			t.Fatal("the reach rule")
		}
		// While it runs, its progress goes to the same people (decision
		// P107): Jana's own box is not for a front desk that holds
		// fax.view and fax.send in her department, only for fax.edit.
		snd := &fakeSender{}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		f.advance(2 * publishEvery)
		ctx, cancel := context.WithCancel(f.ctx)
		defer cancel()
		go f.s.runProgress(ctx)
		snd.reqs[0].Progress(engine.FaxProgress{CallID: "c1", FaxCall: engine.FaxCall{Direction: engine.FaxOut, Stage: engine.FaxTransferring, Page: 1, PageCount: 1}})
		var progress *live.Message
		for deadline := time.Now().Add(5 * time.Second); progress == nil && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			w.mu.Lock()
			for _, m := range w.live {
				if m.Fax.Event == "progress" {
					progress = m
				}
			}
			w.mu.Unlock()
		}
		if progress == nil {
			t.Fatal("no progress on the socket")
		}
		pa := progress.Audience
		frontDesk := access.TestGrants(map[int64][]string{f.main: {"fax.view", "fax.send"}})
		if !slices.Equal(pa.Accounts, []int64{jana}) || pa.Reach(frontDesk) || !pa.Reach(access.TestGrants(map[int64][]string{f.main: {"fax.edit"}})) {
			t.Fatalf("progress audience %+v (front desk reached: %v)", pa, pa.Reach(frontDesk))
		}
		if progress.Fax.Stage != StageSending || progress.Fax.Page != 1 {
			t.Fatalf("progress %+v", *progress.Fax)
		}
		// A department's box is for its front desk too.
		office := f.box(Box{DepartmentID: f.main, Name: "Office", Kind: KindDepartment})
		if !Reaches(frontDesk, office) || Reaches(frontDesk, b) {
			t.Fatal("the reach of fax.view")
		}
	})
}

func TestARunningFaxIsSentToTheSocketAtMostOnceASecond(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		w := watchBus(t, f)
		jana, b := f.sender()
		x, _ := f.submit(jana, b, "03023125950", pngUpload(t), true)
		snd := &fakeSender{}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		ctx, cancel := context.WithCancel(f.ctx)
		defer cancel()
		go f.s.runProgress(ctx)
		f.s.o.Now = time.Now
		w.mu.Lock()
		before := len(w.live)
		w.mu.Unlock()
		// A change every 100 ms for 1.5 s makes at most one message a
		// second, and the last change still arrives. The bound follows the
		// time the changes really took: on a slow runner the loop runs
		// longer than 1.5 s, and a fourth message is then right (#1682).
		start := time.Now()
		for i := 1; i <= 15; i++ {
			snd.reqs[0].Progress(engine.FaxProgress{FaxCall: engine.FaxCall{Direction: engine.FaxOut, Stage: engine.FaxTransferring, Page: 1, RateBPS: 9600 + i}})
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(1200 * time.Millisecond)
		// Count only the messages of the changes the loop made (a rate
		// above 9600): a message of the send's start can reach the watcher
		// late on a slow runner (#1682)
		w.mu.Lock()
		n := 0
		for _, m := range w.live[before:] {
			if m.Fax.RateBPS > 9600 {
				n++
			}
		}
		w.mu.Unlock()
		took := time.Since(start)
		if most := int(took/time.Second) + 1; n < 1 || n > most {
			t.Fatalf("%d messages for one fax within %v, at most %d", n, took.Round(time.Millisecond), most)
		}
		if got, _ := w.lastLive(t); got.RateBPS != 9615 || got.ID != idText(x.ID) || got.Stage != StageSending || got.Event != "progress" {
			t.Fatalf("the last change did not arrive: %+v", got)
		}
	})
}

// fakeSessions are the faxes Asterisk still runs, by file.
type fakeSessions map[string]*engine.FaxSessionState

func (s fakeSessions) FaxState(ctx context.Context, file string) (engine.FaxSessionState, bool, error) {
	if st := s[file]; st != nil {
		return *st, true, nil
	}
	return engine.FaxSessionState{}, false, nil
}

func TestARestartFinishesFaxesWhoseCallEndedAndWaitsForTheOthers(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		gone, _ := f.submit(jana, b, "03023125950", pngUpload(t), false)
		runs, _ := f.submit(jana, b, "03023125951", pngUpload(t), false)
		snd := &fakeSender{}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		// A third fax the queue took but whose call was never placed.
		unplaced, _ := f.submit(jana, b, "03023125952", pngUpload(t), false)
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE faxes SET status = 'sending', attempts = 1, started_at = ? WHERE id = ?`, store.TimeValue(f.now), unplaced.ID)
			return err
		})
		token := newToken()
		f.s.enqueue(job{kind: jobStart, token: token, boxID: b.ID, from: "+493023125950", callID: "c9", at: f.now})
		f.s.RunOnce(f.ctx)
		if err := os.WriteFile(f.s.spoolFile(token), faxTIFF(t, 1), 0o640); err != nil {
			t.Fatal(err)
		}
		// The server stops; a new one starts a minute later. Asterisk still
		// sends the second fax.
		running, _ := GetFax(f.ctx, db, runs.ID)
		sendFile := filepath.Join(f.s.folder(running.file), tifName)
		f.advance(time.Minute)
		f.s = New(Options{DB: db, MediaDir: f.s.o.MediaDir, SpoolDir: f.s.o.SpoolDir, Mail: f.mail, Now: f.clock,
			Sessions: fakeSessions{sendFile: {}}})
		_ = f.s.Reload(f.ctx)
		f.s.Attach(&fakeSender{})
		f.s.runStart = f.now
		f.s.stale.Store(true)
		f.s.RunOnce(f.ctx)
		f.s.RunOnce(f.ctx)
		// Its call was placed: it may have reached the recipient, so it
		// is not sent again on its own (#1497).
		g, _ := GetFax(f.ctx, db, gone.ID)
		if g.Status != StatusFailed || g.Error != ReasonMaybeSent || g.Attempts != 1 {
			t.Fatalf("the fax whose call ended %+v", g)
		}
		u, _ := GetFax(f.ctx, db, unplaced.ID)
		if u = f.s.Overlay(u); u.Stage != StageRetryWait || u.Error != ReasonInterrupted {
			t.Fatalf("the fax whose call was never placed %+v", u)
		}
		r, _ := GetFax(f.ctx, db, runs.ID)
		if r.Status != StatusSending {
			t.Fatalf("the fax Asterisk still sends %+v", r)
		}
		var in Fax
		list, _, _ := ListFaxes(f.ctx, db, FaxFilter{Direction: DirectionIn, AccountID: jana}, 10, 0)
		if len(list) == 1 {
			in = list[0]
		}
		if in.Status != StatusReceived || in.Error != ReasonIncomplete || in.Pages != 1 {
			t.Fatalf("the fax being received %+v", in)
		}
		if !f.s.stale.Load() {
			t.Fatal("stopped waiting for the fax Asterisk still sends")
		}
		// Its result comes back when it ends.
		f.s.Returned(sendFile, engine.FaxResult{Success: true, Status: "SUCCESS", Pages: 2, Outcome: engine.OutcomeAnswered})
		f.s.RunOnce(f.ctx)
		if r, _ = GetFax(f.ctx, db, runs.ID); r.Status != StatusSent || r.PagesDone != 2 {
			t.Fatalf("the fax that came back %+v", r)
		}
		f.s.RunOnce(f.ctx)
		if f.s.stale.Load() {
			t.Fatal("still waiting after every fax ended")
		}
	})
}

func TestEveryFaxErrorOfAsteriskHasAReason(t *testing.T) {
	for in, want := range map[string]string{
		"Timed out waiting for initial communication":         ReasonNotAFax,
		"The call dropped prematurely":                        ReasonLineDropped,
		"Unexpected DCN while waiting for image data":         ReasonLineDropped,
		"Timer T2 expired while waiting for next fax page":    ReasonLineDropped,
		"Failed to train with any of the compatible modems":   ReasonNegotiationFailed,
		"Disconnected after permitted retries":                ReasonTransmissionFailed,
		"TIFF/F file cannot be opened":                        ReasonDocument,
		"TIMEOUT":                                             ReasonTimeout,
		"something Asterisk says that nobody has seen before": ReasonFailed,
	} {
		if got := reasonOfFaxError(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
	for code := range t30Reasons {
		if r := t30Reasons[code]; ErrorKey(r) == "fax.error.failed" && r != "failed" {
			t.Errorf("reason %s of %q has no text", r, code)
		}
	}
	for kind, want := range map[string]string{"barred": ReasonNumberNotAllowed, "blocked": ReasonNumberNotAllowed, "no_route": ReasonNumberUnreachable,
		"unknown_number": ReasonNumberUnreachable, "emergency": ReasonRecipientEmergency} {
		if got := reasonOfOutcome(kind); got != want || ErrorKey(got) != "api_errors.fax_"+want {
			t.Errorf("%s: %s (%s)", kind, got, ErrorKey(got))
		}
	}
	// A call limit of the sender is no fault of the lines, and it passes
	// (#2753)
	if got := errorCode(engine.FaxResult{Status: "FAILED", Error: "LIMITED", Outcome: engine.OutcomeLimited}); got != ReasonCallLimit || !retryable(got) || ErrorKey(got) != "fax.error.call_limit" {
		t.Errorf("a call limit: %s, retryable %v, text %s", got, retryable(got), ErrorKey(got))
	}
	if !retryable(ReasonBusy) || retryable(ReasonNotAFax) || retryable(ReasonNumberNotAllowed) {
		t.Error("retryable")
	}
}

// A number the engine refuses when the queue dials it has the reason the
// API gives when the fax is sent (prepare.go), and is not tried again;
// so has a sender who may no longer send from the box.
func TestARefusedNumberOrSenderIsNotTriedAgain(t *testing.T) {
	for kind, want := range map[engine.DecisionKind]string{
		engine.DecideBarred: ReasonNumberNotAllowed, engine.DecideBlocked: ReasonNumberNotAllowed,
		engine.DecideRefused: ReasonNumberNotAllowed, engine.DecideCountry: ReasonNumberNotAllowed,
		engine.DecideNoRoute: ReasonNumberUnreachable, engine.DecideUnknown: ReasonNumberUnreachable,
		engine.DecisionKind(ReasonSenderLeft): ReasonSenderLeft, engine.DecisionKind(ReasonNoExtension): ReasonNoExtension,
	} {
		got := errorCode(engine.FaxResult{Status: "FAILED", Outcome: engine.Outcome(kind)})
		if got != want || retryable(got) {
			t.Errorf("%s: reason %q (retryable %v), want %q and no retry", kind, got, retryable(got), want)
		}
	}
}

// A fax whose sender may no longer send from the box goes from the queue
// straight to failed with sender_left: it never shows as dialling, on the
// socket or in a webhook, and is not tried again.
func TestAFaxWhoseSenderLeftNeverShowsAsDialling(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		w := watchBus(t, f)
		jana, b := f.sender()
		x, err := f.submit(jana, b, "03023125950", pngUpload(t), false)
		if err != nil {
			t.Fatal(err)
		}
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE accounts SET status = 'disabled' WHERE id = ?`, jana)
			return err
		})
		snd := &fakeSender{}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		f.s.RunOnce(f.ctx)
		hooks := w.hookTypes("fax.failed:failed")
		if lf, _ := w.lastLive(t); lf.Stage != StageFailed || lf.Error != ReasonSenderLeft {
			t.Fatalf("last live %+v", lf)
		}
		w.mu.Lock()
		for _, m := range w.live {
			if m.Fax.Stage == StageDialling {
				t.Errorf("the socket said dialling: %+v", *m.Fax)
			}
		}
		w.mu.Unlock()
		if slices.Contains(hooks, "fax.progress:dialling") || !slices.Contains(hooks, "fax.failed:failed") {
			t.Errorf("hooks %v", hooks)
		}
		f.advance(time.Hour)
		f.s.RunOnce(f.ctx)
		if got, _ := GetFax(f.ctx, db, x.ID); len(snd.reqs) != 0 || got.Status != StatusFailed || got.Error != ReasonSenderLeft || got.Attempts != 1 {
			t.Fatalf("after an hour: %d calls, %+v", len(snd.reqs), got)
		}
	})
}

// A call answered as a fax whose first page never began (it only sounded
// like a fax, or the machines never agreed) leaves no fax: nobody saw it
// on the socket or in a list, no webhook went out, no audit entry or file
// stays. One whose first page began and broke off is a failed fax.
func TestACallWithNoPageBegunLeavesNoFax(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		w := watchBus(t, f)
		b := f.box(Box{DepartmentID: f.main, Name: "Office", Kind: KindDepartment, MailTo: []string{"office@fernhill.example"}})
		every := FaxFilter{Scope: access.Scope{All: true}, EditScope: access.Scope{All: true}}
		receive := func(call string, began bool) string {
			token := newToken()
			progress := f.s.progressIn(token)
			f.s.enqueue(job{kind: jobStart, token: token, boxID: b.ID, from: "+493023125950", callID: call, at: f.now})
			f.s.RunOnce(f.ctx)
			progress(engine.FaxProgress{CallID: call, FaxCall: engine.FaxCall{Direction: engine.FaxIn, Stage: engine.FaxConnected}})
			if began {
				progress(engine.FaxProgress{CallID: call, FaxCall: engine.FaxCall{Direction: engine.FaxIn, Stage: engine.FaxTransferring, Page: 1}})
			}
			f.s.RunOnce(f.ctx)
			f.s.enqueue(job{kind: jobReceived, token: token, result: engine.FaxResult{CallID: call, Status: "FAILED", Error: "The call dropped prematurely",
				Outcome: engine.OutcomeAnswered, PageStarted: began}})
			f.s.RunOnce(f.ctx)
			return token
		}
		token := receive("c1", false)
		if list, _, _ := ListFaxes(f.ctx, db, every, 10, 0); len(list) != 0 {
			t.Fatalf("a call with no page left %+v", list)
		}
		var rows int
		_ = db.QueryRow(f.ctx, `SELECT COUNT(*) FROM faxes`).Scan(&rows)
		if rows != 0 || f.audits("fax.receive_failed") != 0 {
			t.Fatalf("%d rows, %d audit entries", rows, f.audits("fax.receive_failed"))
		}
		if _, err := os.Stat(f.s.spoolFile(token)); !os.IsNotExist(err) {
			t.Errorf("the spool file stays: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
		if hooks := w.hooksNow(); len(hooks) != 0 {
			t.Fatalf("webhooks of a call with no page: %v", hooks)
		}
		w.mu.Lock()
		n := len(w.live)
		w.mu.Unlock()
		if n != 0 {
			t.Fatalf("%d socket messages of a call with no page", n)
		}

		// A first page that began and broke off is a failed fax.
		receive("c2", true)
		list, _, _ := ListFaxes(f.ctx, db, every, 10, 0)
		if len(list) != 1 || list[0].Status != StatusFailed || list[0].Error != ReasonLineDropped || list[0].CallID != "c2" {
			t.Fatalf("a fax that broke off: %+v", list)
		}
		if hooks := w.hookTypes("fax.failed:failed"); !slices.Contains(hooks, "fax.progress:receiving") || !slices.Contains(hooks, "fax.failed:failed") ||
			slices.Contains(hooks, "fax.progress:connected") {
			t.Fatalf("hooks %v", hooks)
		}
	})
}

// idSender records, for each fax it is handed, the call id its row held
// at that moment: what a server that dies right after the originate
// leaves behind.
type idSender struct {
	fakeSender
	f      *fixture
	stored []string
}

func (s *idSender) SendFax(ctx context.Context, req engine.FaxSendRequest) (string, error) {
	var id string
	if err := s.f.s.o.DB.QueryRow(ctx, `SELECT call_id FROM faxes WHERE status = 'sending' ORDER BY id DESC LIMIT 1`).Scan(&id); err != nil {
		return "", err
	}
	s.stored = append(s.stored, id)
	if s.err != nil {
		return "", s.err
	}
	s.reqs = append(s.reqs, req)
	return req.CallID, nil
}

// A try's call id is in the database before its call is placed, the id
// of an earlier try is gone when the next one starts, and a try that
// placed no call leaves none (#1497): so a restart right after the
// originate never sends the fax again on its own.
func TestATryCarriesItsCallIDBeforeItsCallIsPlaced(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		x, _ := f.submit(jana, b, "03023125950", pngUpload(t), false)
		snd := &idSender{f: f}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		if len(snd.reqs) != 1 || snd.reqs[0].CallID == "" || snd.stored[0] != snd.reqs[0].CallID {
			t.Fatalf("the first try dialled with call id %q stored, asked for %+v", snd.stored, snd.reqs)
		}
		first := snd.reqs[0].CallID
		snd.reqs[0].Done(engine.FaxResult{Status: "FAILED", Error: "BUSY", Outcome: engine.OutcomeBusy})
		f.s.RunOnce(f.ctx)
		// The second try fails in a way that does not say whether the
		// engine placed the call: its own id stays, the first try's went.
		f.advance(time.Hour)
		snd.err = engine.ErrStopped
		f.s.RunOnce(f.ctx)
		f.s.RunOnce(f.ctx)
		got, _ := GetFax(f.ctx, db, x.ID)
		if len(snd.stored) != 2 || snd.stored[1] == first || got.CallID != snd.stored[1] || got.Attempts != 2 {
			t.Fatalf("the try that may have placed a call: stored %q, fax %+v", snd.stored, got)
		}
		// A number the routing refuses places no call and keeps no id.
		y, _ := f.submit(jana, b, "03023125951", pngUpload(t), false)
		snd.err = &engine.FaxRefusedError{Kind: engine.DecideBarred}
		f.s.RunOnce(f.ctx)
		f.s.RunOnce(f.ctx)
		if got, _ := GetFax(f.ctx, db, y.ID); got.Status != StatusFailed || got.CallID != "" || len(snd.stored) != 3 || snd.stored[2] == "" {
			t.Fatalf("the refused fax: stored %q, fax %+v", snd.stored, got)
		}
		// The third try is handed over, and the server dies before the
		// engine's answer is stored: a restart finds its call id.
		f.advance(time.Hour)
		snd.err = nil
		f.s.RunOnce(f.ctx)
		third := snd.reqs[len(snd.reqs)-1].CallID
		if len(snd.stored) != 4 || snd.stored[3] != third || third == first {
			t.Fatalf("the third try: stored %q, asked for %q", snd.stored, third)
		}
		f.advance(time.Minute)
		f.s = New(Options{DB: db, MediaDir: f.s.o.MediaDir, SpoolDir: f.s.o.SpoolDir, Mail: f.mail, Now: f.clock,
			Sessions: fakeSessions{}})
		_ = f.s.Reload(f.ctx)
		again := &fakeSender{}
		f.s.Attach(again)
		f.s.runStart = f.now
		f.s.stale.Store(true)
		f.s.RunOnce(f.ctx)
		f.s.RunOnce(f.ctx)
		if got, _ = GetFax(f.ctx, db, x.ID); got.Status != StatusFailed || got.Error != ReasonMaybeSent || len(again.reqs) != 0 {
			t.Fatalf("after the restart %+v, %d calls", got, len(again.reqs))
		}
	})
}

// fakeResults is Asterisk's database of sent faxes' results.
type fakeResults map[string]string

func (r fakeResults) FaxResults(context.Context) (map[string]string, error) { return r, nil }
func (r fakeResults) ForgetFaxResult(_ context.Context, key string) error {
	delete(r, key)
	return nil
}

// busyResults is Asterisk's database behind a control socket that does not answer
// while busy is set.
type busyResults struct {
	fakeResults
	busy bool
}

func (r *busyResults) FaxResults(ctx context.Context) (map[string]string, error) {
	if r.busy {
		return nil, errors.New("test: the socket is busy")
	}
	return r.fakeResults.FaxResults(ctx)
}

// Asterisk does not say how a sent fax ended: the fax waits for that instead of
// ending as MAYBE_SENT, for as long as for a fax that still runs.
func TestARestartWaitsForTheResultABusyAsteriskHas(t *testing.T) {
	for _, answers := range []bool{true, false} {
		storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
			f := newFixture(t, db)
			jana, b := f.sender()
			x, _ := f.submit(jana, b, "03023125950", pngUpload(t), false)
			f.s.Attach(&fakeSender{})
			f.s.RunOnce(f.ctx)
			sent, _ := GetFax(f.ctx, db, x.ID)
			f.advance(time.Minute)
			stored := &busyResults{busy: true, fakeResults: fakeResults{
				sent.file: fmt.Sprintf("%d|SUCCESS||2|9600|yes|audio|+49 30 23125960", f.now.Unix())}}
			f.s = New(Options{DB: db, MediaDir: f.s.o.MediaDir, SpoolDir: f.s.o.SpoolDir, Mail: f.mail, Now: f.clock,
				Sessions: fakeSessions{}, Results: stored})
			_ = f.s.Reload(f.ctx)
			f.s.Attach(&fakeSender{})
			f.s.runStart = f.now
			f.s.stale.Store(true)
			f.s.RunOnce(f.ctx)
			f.s.RunOnce(f.ctx)
			if g, _ := GetFax(f.ctx, db, x.ID); g.Status != StatusSending {
				t.Fatalf("while Asterisk is busy: %+v", g)
			}
			want, reason := StatusSent, ""
			if stored.busy = !answers; stored.busy {
				f.advance(2 * time.Hour)
				want, reason = StatusFailed, ReasonMaybeSent
			}
			f.s.RunOnce(f.ctx)
			f.s.RunOnce(f.ctx)
			if g, _ := GetFax(f.ctx, db, x.ID); g.Status != want || g.Error != reason {
				t.Fatalf("it answers %v: %+v", answers, g)
			}
		})
	}
}

// A sent fax whose call ended while the server was down ends as Asterisk
// stored it, not MAYBE_SENT, and the stored result goes; one no fax took
// is swept after a day (#1554).
func TestARestartReadsTheResultAsteriskStored(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		x, _ := f.submit(jana, b, "03023125950", pngUpload(t), false)
		f.s.Attach(&fakeSender{})
		f.s.RunOnce(f.ctx)
		sent, _ := GetFax(f.ctx, db, x.ID)
		f.advance(time.Minute)
		stored := fakeResults{
			sent.file: fmt.Sprintf("%d|SUCCESS||2|9600|yes|audio|+49 30 23125960", f.now.Unix()),
			"old":     fmt.Sprintf("%d|FAILED|HANGUP|0|0|no|audio|", f.now.Add(-25*time.Hour).Unix()),
		}
		f.s = New(Options{DB: db, MediaDir: f.s.o.MediaDir, SpoolDir: f.s.o.SpoolDir, Mail: f.mail, Now: f.clock,
			Sessions: fakeSessions{}, Results: stored})
		_ = f.s.Reload(f.ctx)
		f.s.Attach(&fakeSender{})
		f.s.runStart = f.now
		f.s.stale.Store(true)
		f.s.RunOnce(f.ctx)
		f.s.RunOnce(f.ctx)
		g, _ := GetFax(f.ctx, db, x.ID)
		if g.Status != StatusSent || g.PagesDone != 2 {
			t.Fatalf("the fax whose call ended %+v", g)
		}
		if _, ok := stored[sent.file]; ok {
			t.Error("the stored result stayed after the fax took it")
		}
		f.s.sweep(f.ctx)
		if _, ok := stored["old"]; ok {
			t.Error("a result older than a day stayed")
		}
	})
}
