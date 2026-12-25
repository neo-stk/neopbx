package engine

import (
	"testing"
	"time"
)

// The pages of the measured faxes (docs/fax.md, Movement within a page):
// 1.06 x bits / rate, 3.7 s around each page and 7 s more for the first of a
// fax sent.
var paceBits = []FaxPageBits{{ECM: 392_802, Plain: 684_582}, {ECM: 400_358, Plain: 695_031}, {ECM: 120_658, Plain: 253_728}, {ECM: 286_372, Plain: 517_562}}

func near(t *testing.T, what string, got, want, by time.Duration) {
	t.Helper()
	if got < want-by || got > want+by {
		t.Errorf("%s: %s, want %s give or take %s", what, got.Round(100*time.Millisecond), want, by)
	}
}

func TestAPageTakesAsLongAsItsBitsAtTheSpeed(t *testing.T) {
	for _, tc := range []struct {
		name       string
		bits, rate int
		ecm        bool
		first      time.Duration
		want       time.Duration
	}{
		// What real faxes took (error correction)
		{"first page sent at 14400", 392_802, 14400, true, faxFirstOut, 38700 * time.Millisecond},
		{"first page sent at 4800", 63_400, 4800, true, faxFirstOut, 24650 * time.Millisecond},
		{"first page received at 4800", 569_349, 4800, true, faxFirstIn, 133900 * time.Millisecond},
		{"second page at 14400", 400_358, 14400, true, 0, 33200 * time.Millisecond},
		{"short third page at 14400", 120_658, 14400, true, 0, 12100 * time.Millisecond},
		{"fourth page at 14400", 286_372, 14400, true, 0, 24600 * time.Millisecond},
		// Error correction asks after every 64 KiB
		{"a page of two blocks", 700_000, 14400, true, 0, 58900 * time.Millisecond},
		{"the same without error correction", 700_000, 14400, false, 0, 55200 * time.Millisecond},
		{"no size", 0, 14400, true, 0, 0},
		{"no speed", 100_000, 0, true, 0, 0},
	} {
		near(t, tc.name, faxPageTime(tc.bits, tc.rate, tc.ecm, tc.first), tc.want, time.Second)
	}
}

func TestThePaceOfASentFax(t *testing.T) {
	t0 := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	at := func(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }
	var p faxPacer
	first := p.next(at(0), at(0), 1, 4, 14400, true, true, paceBits)
	if !first.Known || first.Page <= 0 || first.Rest <= first.Page {
		t.Fatalf("the first page: %+v", first)
	}
	// Nothing new says nothing new, so no message goes out
	if again := p.next(at(5), at(5), 1, 4, 14400, true, true, paceBits); again != first {
		t.Fatalf("the pace changed on its own: %+v, then %+v", first, again)
	}
	near(t, "left at the start", first.Left(at(0)), first.Page+first.Rest, 0)
	near(t, "left after ten seconds", first.Left(at(10)), first.Page+first.Rest-10*time.Second, 0)
	// A page that takes longer than it should never counts as over
	if left := first.Left(at(500)); left <= first.Rest {
		t.Errorf("left on a slow page: %s with %s to come", left, first.Rest)
	}
	// The first page took a fifth longer: the others are planned so
	took := time.Duration(1.2 * float64(first.Page))
	second := p.next(t0.Add(took), t0.Add(took), 2, 4, 14400, true, true, paceBits)
	near(t, "the second page", second.Page, time.Duration(1.2*float64(faxPageTime(paceBits[1].ECM, 14400, true, 0))), 100*time.Millisecond)
	// The last page has nothing after it
	last := p.next(at(200), at(200), 4, 4, 14400, true, true, paceBits)
	if last.Rest != 0 || !last.Known {
		t.Errorf("the last page: %+v", last)
	}
	// The page is over: nothing moves
	if done := p.next(at(230), at(230), 0, 4, 14400, true, true, paceBits); done != (FaxPace{}) {
		t.Errorf("after the last page: %+v", done)
	}
}

func TestARetrainGoesOnFromWhereThePageWas(t *testing.T) {
	t0 := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	share := func(p FaxPace, now time.Time) float64 { return float64(p.Elapsed(now)) / float64(p.Page) }
	var p faxPacer
	before := p.next(t0, t0, 1, 4, 14400, true, true, paceBits)
	now := t0.Add(before.Page / 2)
	after := p.next(now, now, 1, 4, 7200, true, true, paceBits)
	if s := share(after, now); s < 0.499 || s > 0.501 {
		t.Errorf("the page jumped from half to %.3f", s)
	}
	if after.Page <= before.Page || after.Rest <= before.Rest {
		t.Errorf("a slower line did not make it longer: %+v, then %+v", before, after)
	}
	// The mixed page teaches nothing about the next
	next := p.next(now.Add(time.Hour), now.Add(time.Hour), 2, 4, 7200, true, true, paceBits)
	near(t, "the page after a retrain", next.Page, faxPageTime(paceBits[1].ECM, 7200, true, 0), time.Millisecond)
}

func TestTheSizesMayComeWhileAPageGoesOver(t *testing.T) {
	t0 := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	var p faxPacer
	guess := p.next(t0, t0, 1, 2, 9600, true, true, nil)
	if guess.Known || guess.Page <= 0 || guess.Left(t0) != 0 {
		t.Fatalf("without sizes: %+v", guess)
	}
	now := t0.Add(guess.Page / 4)
	known := p.next(now, now, 1, 2, 9600, true, true, paceBits[:2])
	if s := float64(known.Elapsed(now)) / float64(known.Page); !known.Known || s < 0.249 || s > 0.251 {
		t.Errorf("the page jumped to %.3f: %+v", s, known)
	}
}

func TestAReceivedPageTakesWhatThePagesBeforeItTook(t *testing.T) {
	t0 := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	p := faxPacer{in: true}
	first := p.next(t0, t0, 1, 0, 4800, true, true, nil)
	if first.Page <= 0 || first.Known {
		t.Fatalf("the first page: %+v", first)
	}
	end := t0.Add(faxPageTime(120_000, 4800, true, faxFirstIn))
	p.next(end, end, 0, 0, 4800, true, true, nil)
	// Named three seconds after the page before it ended, begun at its end
	second := p.next(end.Add(3*time.Second), end, 2, 0, 4800, true, true, nil)
	near(t, "the second page", second.Page, faxPageTime(120_000, 4800, true, 0), 100*time.Millisecond)
	if second.Elapsed(end.Add(3*time.Second)) != 3*time.Second {
		t.Errorf("the second page began at its naming: %+v", second)
	}
	// At half the speed the same page takes about twice as long
	slow := faxPacer{in: true}
	slow.next(t0, t0, 1, 0, 4800, true, true, nil)
	slow.next(end, end, 2, 0, 2400, true, true, nil)
	near(t, "the second page at 2400", slow.pace.Page, faxPageTime(120_000, 2400, true, 0), 100*time.Millisecond)
	// A fax that ran before anyone looked: its page teaches nothing
	late := faxPacer{in: true}
	late.next(t0, t0, 3, 0, 4800, true, false, nil)
	after := late.next(t0.Add(time.Second), t0.Add(time.Second), 4, 0, 4800, true, true, nil)
	near(t, "after a restart", after.Page, faxPageTime(faxTypicalBits, 4800, true, 0), time.Millisecond)
}

// A fax that ran on through a restart is at once on the page Asterisk names:
// nobody saw the page before it end, so nothing waits for that.
func TestAFaxFoundRunningIsOnThePageItIsAt(t *testing.T) {
	t0 := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	w := FaxFollower{Resumed: true}
	f := w.Note(t0, FaxCall{Direction: FaxIn, Stage: FaxConnected}, FaxSessionState{Page: 3, PagesDone: 2, RateBPS: 4800, Negotiated: true, ECM: true}, nil)
	if f.Page != 3 || f.PagesDone != 2 || f.Pace.Page <= 0 || f.Pace.Elapsed(t0) != 0 {
		t.Fatalf("found running: %+v", f)
	}
	// From here on a page's end is seen, and the next is named after it
	f = w.Note(t0.Add(time.Second), f, FaxSessionState{Page: 4, PagesDone: 3, RateBPS: 4800, Negotiated: true, ECM: true}, nil)
	if f.Page != 3 || f.PagesDone != 3 {
		t.Fatalf("a page later: %+v", f)
	}
}

// A received page after one with hardly anything on it still has an
// estimate, so its bar moves.
func TestAPageAfterABlankOneHasAnEstimate(t *testing.T) {
	now := time.Unix(1000, 0)
	w := FaxFollower{}
	f := FaxCall{Direction: FaxIn, Stage: FaxConnected}
	st := FaxSessionState{Page: 1, RateBPS: 14400, Negotiated: true, ECM: true}
	f = w.Note(now, f, st, nil)
	if f.Pace.Page <= 0 {
		t.Fatalf("first page %+v", f.Pace)
	}
	now = now.Add(4 * time.Second)
	st.PagesDone = 1
	f = w.Note(now, f, st, nil)
	now = now.Add(4 * time.Second)
	st.Page = 2
	f = w.Note(now, f, st, nil)
	if f.Page != 2 || f.Pace.Page <= 0 {
		t.Fatalf("page %d after a blank one: %+v", f.Page, f.Pace)
	}
}
