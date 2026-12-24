package fax

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The sizes of a sent fax's pages come in the background, and a file that
// is no fax gives none.
func TestThePagesOfASentFaxAreCounted(t *testing.T) {
	file := filepath.Join(t.TempDir(), tifName)
	if err := os.WriteFile(file, faxTIFF(t, 2), 0o640); err != nil {
		t.Fatal(err)
	}
	bits := countPages(file)
	for end := time.Now().Add(10 * time.Second); bits() == nil && time.Now().Before(end); time.Sleep(time.Millisecond) {
	}
	got := bits()
	if len(got) != 2 {
		t.Fatalf("sizes %+v", got)
	}
	for i, b := range got {
		// An EOL of 12 bits per row at least; T.6 has none
		if b.ECM <= 0 || b.Plain <= b.ECM {
			t.Errorf("page %d: %+v", i+1, b)
		}
	}
	if countPages(file+".gone")() != nil {
		t.Error("sizes of a file that is not there")
	}
}

// Everything that answers a running fax says how far its page is at that
// moment; once the fax rests it says nothing.
func TestARunningFaxSaysHowFarItsPageIs(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		w := watchBus(t, f)
		jana, b := f.sender()
		x, _ := f.submit(jana, b, "03023125950", pngUpload(t), false)
		snd := &fakeSender{}
		f.s.Attach(snd)
		f.s.RunOnce(f.ctx)
		pace := engine.FaxPace{Began: f.now, Page: 40 * time.Second, Rest: 25 * time.Second, Known: true}
		snd.reqs[0].Progress(engine.FaxProgress{FaxCall: engine.FaxCall{Direction: engine.FaxOut, Stage: engine.FaxTransferring, Page: 1, PageCount: 2, RateBPS: 9600, Pace: pace}})
		f.now = f.now.Add(10 * time.Second)
		get := func() Fax {
			t.Helper()
			row, err := GetFax(f.ctx, db, x.ID)
			if err != nil {
				t.Fatal(err)
			}
			return f.s.Overlay(row)
		}
		if g := get(); g.PageElapsedMS != 10_000 || g.PageEstimateMS != 40_000 || g.LeftMS != 55_000 {
			t.Fatalf("after ten seconds: %d of %d, %d left", g.PageElapsedMS, g.PageEstimateMS, g.LeftMS)
		}
		f.s.Notify(f.ctx, "progress", get())
		if m, _ := w.lastLive(t); m.PageElapsedMS != 10_000 || m.PageEstimateMS != 40_000 || m.LeftMS != 55_000 {
			t.Fatalf("on the socket: %+v", m)
		}
		snd.reqs[0].Done(engine.FaxResult{Success: true, Status: "SUCCESS", Pages: 2, Outcome: engine.OutcomeAnswered})
		f.s.RunOnce(f.ctx)
		if g := get(); g.Stage != StageDone || g.PageElapsedMS != 0 || g.PageEstimateMS != 0 || g.LeftMS != 0 {
			t.Fatalf("once it went out: %+v", g)
		}
	})
}

// A fax that ran on while the server restarted shows the page it is at, as
// Asterisk says it, and its webhooks do not go out again (#3029).
func TestAFaxThatRanOnThroughARestartShowsWhereItIs(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		x, _ := f.submit(jana, b, "03023125950", pngUpload(t), false)
		f.s.Attach(&fakeSender{})
		f.s.RunOnce(f.ctx)
		row, _ := GetFax(f.ctx, db, x.ID)
		file := filepath.Join(f.s.folder(row.file), tifName)
		f.now = f.now.Add(time.Minute)
		st := &engine.FaxSessionState{Page: 1, RateBPS: 4800, Negotiated: true, ECM: true, T38: true}
		sessions := fakeSessions{file: st}
		f.s = New(Options{DB: db, MediaDir: f.s.o.MediaDir, SpoolDir: f.s.o.SpoolDir, Mail: f.mail, Now: func() time.Time { return f.now }, Sessions: sessions})
		w := watchBus(t, f)
		_ = f.s.Reload(f.ctx)
		f.s.Attach(&fakeSender{})
		f.s.runStart = f.now
		f.s.stale.Store(true)
		f.s.RunOnce(f.ctx)
		f.s.prog.mu.Lock()
		r := f.s.prog.byFax[x.ID]
		f.s.prog.mu.Unlock()
		if r == nil {
			t.Fatal("nobody follows the fax Asterisk still sends")
		}
		f.s.pollResumed(f.ctx, r)
		get := func() Fax {
			row, _ := GetFax(f.ctx, db, x.ID)
			return f.s.Overlay(row)
		}
		if g := get(); g.Stage != StageSending || g.Page != 1 || g.PagesDone != 0 || g.RateBPS != 4800 || !g.T38 || g.PageEstimateMS == 0 {
			t.Fatalf("after the restart: %+v", g)
		}
		time.Sleep(20 * time.Millisecond)
		if hooks := w.hooksNow(); len(hooks) != 0 {
			t.Fatalf("webhooks of before went out again: %v", hooks)
		}
		// It goes on from there
		st.PagesDone, f.now = 1, f.now.Add(30*time.Second)
		f.s.pollResumed(f.ctx, r)
		if g := get(); g.PagesDone != 1 {
			t.Fatalf("a page later: %+v", g)
		}
		// Its result ends the following
		delete(sessions, file)
		f.s.Returned(file, engine.FaxResult{Success: true, Status: "SUCCESS", Pages: 1, Outcome: engine.OutcomeAnswered})
		f.s.RunOnce(f.ctx)
		f.s.pollResumed(f.ctx, r)
		if g := get(); g.Stage != StageDone || g.Page != 0 {
			t.Fatalf("once it ended: %+v", g)
		}
	})
}

// A page of a fax coming in can be looked at once Asterisk counted it and
// wrote it whole, never before.
func TestThePagesOfAFaxComingInAreSeenOnceTheyAreWhole(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana := f.account("jana", "jana@fernhill.example", f.main)
		ext := f.extension("201", f.main, jana)
		b := f.box(Box{DepartmentID: f.main, Name: "Jana's fax", Kind: KindUser, ExtensionID: &ext})
		token := newToken()
		progress := f.s.progressIn(token)
		f.s.enqueue(job{kind: jobStart, token: token, boxID: b.ID, from: "+493023125950", callID: "c1", at: f.now})
		f.s.RunOnce(f.ctx)
		pages := func(done int) Fax {
			t.Helper()
			progress(engine.FaxProgress{CallID: "c1", FaxCall: engine.FaxCall{Direction: engine.FaxIn, Stage: engine.FaxTransferring, Page: done + 1, PagesDone: done}})
			f.s.RunOnce(f.ctx)
			list, _, err := ListFaxes(f.ctx, db, FaxFilter{Direction: DirectionIn, AccountID: jana}, 10, 0)
			if err != nil || len(list) != 1 || list[0].Status != StatusReceiving {
				t.Fatalf("the fax coming in: %+v, %v", list, err)
			}
			return list[0]
		}
		picture := func(x Fax, n int) error {
			_, err := f.s.PagePicture(f.ctx, x, n, 320, "account:1")
			return err
		}
		write := func(data []byte) {
			if err := os.WriteFile(f.s.spoolFile(token), data, 0o640); err != nil {
				t.Fatal(err)
			}
		}
		whole := faxTIFF(t, 2)
		write(whole[:8])
		x := pages(0)
		if err := picture(x, 1); !errors.Is(err, ErrNoDocument) {
			t.Fatalf("a page that goes over now: %v", err)
		}
		// Counted, but the file does not have it yet, or only half of it
		x = pages(1)
		if err := picture(x, 1); !errors.Is(err, ErrPagesBusy) {
			t.Fatalf("a page counted before it was written: %v", err)
		}
		write(whole[:len(whole)/4])
		if err := picture(x, 1); !errors.Is(err, ErrPagesBusy) {
			t.Fatalf("half a page: %v", err)
		}
		write(faxTIFF(t, 1))
		if err := picture(x, 1); err != nil {
			t.Fatalf("the page that is over: %v", err)
		}
		if err := picture(x, 2); !errors.Is(err, ErrNoDocument) {
			t.Fatalf("the page after it: %v", err)
		}
		write(whole)
		if err := picture(pages(2), 2); err != nil {
			t.Fatalf("the second page once it is over: %v", err)
		}
	})
}
