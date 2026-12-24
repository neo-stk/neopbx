package engine

import "time"

// How long the page going over takes (docs/fax.md, Movement within a page).
//
// Asterisk says when a page is over and nothing about how far it got, so
// the engine works out how long the page should take when it begins, and
// the clients draw the movement from that: a sent page from its size and
// the speed, a received one from the pages before it. The figures change
// only with a page or the speed, so they cost no message of their own.

// FaxPageBits is how many bits a page of a sent fax takes on the line:
// ECM with error correction (T.6), Plain without (T.4).
type FaxPageBits struct{ ECM, Plain int }

// FaxPace is where a fax stands within its page. Its zero value says
// nothing is known.
type FaxPace struct {
	// Began is when the page would have begun had it gone at today's speed
	// from its start: after a change of speed the page goes on from the
	// share it had. Zero while no page goes over.
	Began time.Time
	// Page is how long the page takes in all, 0 while that is not known.
	Page time.Duration
	// Rest is how long the pages after this one take. It holds only with
	// Known.
	Rest time.Duration
	// Known is set when Page and Rest come from the sizes of a sent fax's
	// pages, so they say how long the fax still takes.
	Known bool
}

// Elapsed is how far the page is at now, on the scale of Page.
func (p FaxPace) Elapsed(now time.Time) time.Duration {
	if p.Began.IsZero() {
		return 0
	}
	return max(0, now.Sub(p.Began))
}

// Left is how long the fax still takes at now, 0 when that is not known. A
// page that takes longer than it should counts as almost over.
func (p FaxPace) Left(now time.Time) time.Duration {
	if !p.Known {
		return 0
	}
	return max(time.Second, p.Page-p.Elapsed(now)) + p.Rest
}

// What a page takes besides its bits, measured against the image's
// Asterisk at 4800 and 14400 bit/s, over T.38 and as audio (docs/fax.md).
const (
	// faxFrames is what the frames of the pages add to their bits.
	faxFrames = 1.06
	// faxPageExtra is the training before a page and the word after it that
	// it arrived, once per block of faxBlockBits.
	faxPageExtra = 3700 * time.Millisecond
	// faxFirstOut and faxFirstIn are what the first page of a fax sent and
	// received takes on top: the sender still trains when its Asterisk says
	// that the machines agreed, the receiver is almost through with it.
	faxFirstOut = 7 * time.Second
	faxFirstIn  = time.Second
	// faxBlockBits is the most error correction sends before it waits for
	// the far end: 256 frames of 256 bytes.
	faxBlockBits = 256 * 256 * 8
	// faxTypicalBits stands in for a page nobody knows the size of: a full
	// page of text.
	faxTypicalBits = 300_000
)

// faxPageTime is how long a page of bits takes at rate; first is what it
// takes on top as the fax's first page.
func faxPageTime(bits, rate int, ecm bool, first time.Duration) time.Duration {
	if bits <= 0 || rate <= 0 {
		return 0
	}
	t := time.Duration(faxFrames*float64(bits)/float64(rate)*float64(time.Second)) + faxPageExtra
	if ecm {
		t += time.Duration((bits-1)/faxBlockBits) * faxPageExtra
	}
	return t + first
}

// faxPacer follows one fax page by page.
type faxPacer struct {
	pace FaxPace
	page int
	rate int
	ecm  bool
	// in is set for a received fax.
	in bool
	// real is when the page began; whole is set while it goes over at one
	// speed and was seen from its start, so its time can be learned from.
	real  time.Time
	whole bool
	// planned and took are the sums over the pages that are over, of what
	// they should have taken and what they took.
	planned, took time.Duration
	// seen are the pages of a received fax that took and gone the bits
	// they would have had at their speed.
	seen int
	gone float64
}

// first is what page n takes on top for being the first.
func (p *faxPacer) first(n int) time.Duration {
	switch {
	case n != 1:
		return 0
	case p.in:
		return faxFirstIn
	}
	return faxFirstOut
}

// factor is how much longer the pages of this fax take than they should.
func (p *faxPacer) factor() float64 {
	if p.planned <= 0 {
		return 1
	}
	return min(3, max(0.5, float64(p.took)/float64(p.planned)))
}

// plan is how long page n takes at the speed now, by its size or, without
// one, by the pages before it.
func (p *faxPacer) plan(n int, bits []FaxPageBits) (t time.Duration, known bool) {
	if n >= 1 && n <= len(bits) {
		b := bits[n-1].Plain
		if p.ecm {
			b = bits[n-1].ECM
		}
		if t = faxPageTime(b, p.rate, p.ecm, p.first(n)); t > 0 {
			return time.Duration(float64(t) * p.factor()), true
		}
	}
	size := faxTypicalBits
	if p.seen > 0 {
		// A blank page took no more than what every page takes on top: the
		// next one still has a time
		size = max(1, int(p.gone/float64(p.seen)))
	}
	return faxPageTime(size, p.rate, p.ecm, p.first(n)), false
}

// next takes what is known of the fax at now: page n (0 when none goes
// over) of count (0 when nobody knows it) at rate. began is when the page
// began, known better than now for a received page; fresh is false for a
// page that was under way before anyone looked.
func (p *faxPacer) next(now, began time.Time, n, count, rate int, ecm, fresh bool, bits []FaxPageBits) FaxPace {
	if n != p.page {
		p.over(began, bits)
		p.page, p.real, p.whole = n, began, fresh
		p.rate, p.ecm = rate, ecm
		p.pace = FaxPace{Began: began}
	} else if n > 0 && (rate != p.rate || ecm != p.ecm) {
		// Retrained: the page goes on from the share it had
		share := 0.0
		if p.pace.Page > 0 {
			share = float64(p.pace.Elapsed(now)) / float64(p.pace.Page)
		}
		p.rate, p.ecm, p.whole = rate, ecm, false
		t, _ := p.plan(n, bits)
		p.pace.Began = now.Add(-time.Duration(share * float64(t)))
	}
	if n <= 0 {
		p.pace = FaxPace{}
		return p.pace
	}
	t, known := p.plan(n, bits)
	if p.pace.Page > 0 && known != p.pace.Known {
		// The sizes came while the page went over: it keeps its share too
		share := float64(p.pace.Elapsed(now)) / float64(p.pace.Page)
		p.pace.Began = now.Add(-time.Duration(share * float64(t)))
	}
	p.pace.Page, p.pace.Rest, p.pace.Known = t, 0, known && count > 0
	for i := n + 1; i <= count; i++ {
		t, ok := p.plan(i, bits)
		p.pace.Rest += t
		p.pace.Known = p.pace.Known && ok
	}
	if !p.pace.Known {
		p.pace.Rest = 0
	}
	return p.pace
}

// over learns from the page that ended at now.
func (p *faxPacer) over(now time.Time, bits []FaxPageBits) {
	if p.page < 1 || !p.whole || p.rate <= 0 {
		return
	}
	took := now.Sub(p.real)
	if took <= 0 {
		return
	}
	extra := faxPageExtra + p.first(p.page)
	p.seen++
	p.gone += max(0, (took-extra).Seconds()) * float64(p.rate) / faxFrames
	if p.page <= len(bits) {
		b := bits[p.page-1].Plain
		if p.ecm {
			b = bits[p.page-1].ECM
		}
		if t := faxPageTime(b, p.rate, p.ecm, p.first(p.page)); t > 0 {
			p.planned += t
			p.took += took
		}
	}
}
