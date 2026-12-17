package faxprinter

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// A printout waiting to go out as a fax, in memory only: from the moment
// it arrives until the app sends or cancels it. Nothing of it is written
// to disk.
type Printout struct {
	ID       string
	Name     string
	Pages    []*document.Page
	Received time.Time
	Delivery *Delivery
	// tiff is the pages as the send route takes them, written once
	tiff []byte
}

// MaxWaitingPages is the most pages that may wait in all, so a runaway
// program cannot fill the memory.
const MaxWaitingPages = 1000

// Event is what the app hears: the printouts changed, a printout was
// refused, or the printer's state changed.
type Event struct {
	Type   string    `json:"type"`
	ID     string    `json:"id,omitempty"`
	Replay bool      `json:"replay,omitempty"`
	Jobs   []jobView `json:"jobs"`
	// For "refused": why (unreadable, too_many_pages, full, foreign) and the document's name
	Reason string `json:"reason,omitempty"`
	Name   string `json:"name,omitempty"`
	Max    int    `json:"max,omitempty"`
}

// Jobs keeps the printouts in the order they came. The app shows the
// first; the others wait behind it.
type Jobs struct {
	mu        sync.Mutex
	list      []*Printout
	subs      map[chan Event]bool
	streams   map[*stream]bool
	converts  chan Document
	pending   []*admission
	paused    bool
	holdOnEOF bool
	quitting  bool
	discard   bool
	eof       bool
	// drawn keeps the pages last drawn for the window
	drawn      map[pageKey][]byte
	drawnOrder []pageKey
	// OnHeld is told how many accepted printouts the program holds that the
	// app has not sent or let go, whenever that number changes; 0 once the
	// person chose to discard them
	OnHeld func(int)
	held   int
	// unsaid is how many prints of another account were taken out while no
	// app listened: the next stream hears of them
	unsaid int
}

type pageKey struct {
	id string
	n  int
}

// drawnPages is how many drawn pages the printer keeps for the window.
const drawnPages = 24

// PagePNG draws a printout's page n (from 1) as the window shows it: at the
// fax's own resolution, as the receiver gets it, so it can be read. Pages
// are drawn when the window asks for them and only the last few are kept.
func (j *Jobs) PagePNG(p *Printout, n int) []byte {
	if n < 1 || n > len(p.Pages) {
		return nil
	}
	key := pageKey{p.ID, n}
	j.mu.Lock()
	if b, ok := j.drawn[key]; ok {
		j.mu.Unlock()
		return b
	}
	j.mu.Unlock()
	b := Preview(p.Pages[n-1], document.FaxWidth)
	j.mu.Lock()
	if j.drawn == nil {
		j.drawn = map[pageKey][]byte{}
	}
	if _, ok := j.drawn[key]; !ok {
		j.drawn[key] = b
		j.drawnOrder = append(j.drawnOrder, key)
		for len(j.drawnOrder) > drawnPages {
			delete(j.drawn, j.drawnOrder[0])
			j.drawnOrder = j.drawnOrder[1:]
		}
	}
	j.mu.Unlock()
	return b
}

// NewJobs starts the converter that turns documents into fax pages, one at
// a time, so a long printout never holds up the printer.
func NewJobs() *Jobs {
	return newJobs(Convert)
}

func newJobs(convert func(Document) (*Printout, error)) *Jobs {
	j := &Jobs{subs: map[chan Event]bool{}, streams: map[*stream]bool{}, converts: make(chan Document, 16)}
	go j.convertLoop(convert)
	return j
}

type admission struct {
	id string
	// name is the document's name as the printing program gave it, when the queue says
	name     string
	received time.Time
	queued   bool
	// first is the first page's preview while the rest is still drawn (#2157)
	first    []byte
	delivery *Delivery
	offer    bool
}

func (j *Jobs) begin() *admission {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.paused || j.quitting || j.eof {
		return nil
	}
	work := &admission{id: newID(), received: time.Now()}
	j.pending = append(j.pending, work)
	return work
}

func (j *Jobs) accept(work *admission, delivery *Delivery) {
	j.mu.Lock()
	defer j.mu.Unlock()
	work.queued = true
	work.delivery = delivery
	j.publish(Event{Type: "printouts"}, true)
}

func (j *Jobs) pause(paused, explicit bool) {
	j.mu.Lock()
	if paused {
		for _, work := range j.pending {
			work.offer = true
		}
	}
	if explicit {
		for index, printout := range j.list {
			j.list[index] = printout.asOffer()
		}
	}
	j.holdOnEOF = paused && (explicit || j.holdOnEOF)
	j.paused = paused
	if paused && (len(j.pending) > 0 || explicit && len(j.list) > 0) {
		j.publish(Event{Type: "printouts"}, true)
	}
	j.mu.Unlock()
}

func (printout *Printout) asOffer() *Printout {
	copy := *printout
	copy.Delivery = printout.Delivery.asOffer()
	return &copy
}

func (original *Delivery) asOffer() *Delivery {
	delivery := Delivery{}
	if original != nil {
		delivery = *original
	}
	delivery.OfferOnly = true
	return &delivery
}

func (j *Jobs) accepting() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return !j.paused && !j.quitting && !j.eof
}

func (j *Jobs) snapshot() ([]*Printout, int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Clone(j.list), len(j.pending)
}

func (j *Jobs) quit(action string) (listed, pending int, ok bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	switch action {
	case "pause":
		j.quitting = true
	case "resume":
		if j.discard {
			return 0, 0, false
		}
		j.quitting = false
	case "discard":
		if !j.quitting {
			return 0, 0, false
		}
		j.discard = true
		j.notify(Event{Type: "printouts"})
	default:
		return 0, 0, false
	}
	return len(j.list), len(j.pending), true
}

func (j *Jobs) stopIfIdle() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.list) != 0 || len(j.pending) != 0 {
		return false
	}
	j.eof = true
	return true
}

func (j *Jobs) WaitForDecision() {
	events, done := j.Subscribe()
	defer done()
	j.mu.Lock()
	j.eof = true
	for (j.holdOnEOF || j.quitting) && !j.discard && (len(j.pending) != 0 || len(j.list) != 0) {
		j.mu.Unlock()
		<-events
		j.mu.Lock()
	}
	j.mu.Unlock()
}

// Add takes a finished document; it is converted in the background.
func (j *Jobs) Add(d Document) {
	if d.work == nil {
		d.work = j.begin()
		if d.work == nil {
			return
		}
	}
	j.accept(d.work, d.Delivery)
	select {
	case j.converts <- d:
	default:
		j.finish(d.work, nil, "full", d.Name)
	}
}

func (j *Jobs) convertLoop(convert func(Document) (*Printout, error)) {
	for d := range j.converts {
		p, err := convert(d)
		var reason string
		switch {
		case errors.Is(err, ErrTooManyPages):
			reason = "too_many_pages"
		case err != nil:
			reason = "unreadable"
		}
		j.finish(d.work, p, reason, d.Name)
	}
}

// Convert turns a document into a printout of fax pages and previews.
func Convert(d Document) (*Printout, error) {
	printout, err := printoutOf(d.Name, d.work, func(each func(GrayPage) error) error {
		_, err := ReadDocument(d.Format, d.Data, MaxPages, each)
		return err
	})
	if printout != nil {
		printout.Delivery = d.Delivery
	}
	return printout, err
}

// printoutOf makes a printout of the pages a reader hands on.
func printoutOf(name string, work *admission, read func(each func(GrayPage) error) error) (*Printout, error) {
	if work == nil {
		work = &admission{id: newID(), received: time.Now()}
	}
	p := &Printout{ID: work.id, Name: name, Received: work.received}
	err := read(func(g GrayPage) error {
		if len(p.Pages) >= MaxPages {
			return ErrTooManyPages
		}
		page := FaxPage(g)
		p.Pages = append(p.Pages, page)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if p.tiff, err = document.WriteTIFF(p.Pages); err != nil {
		return nil, err
	}
	return p, nil
}

// printoutOfPages makes a printout of n pages that page(i) makes, as many at
// a time as the computer has cores and never more than that in memory, in
// their order.
func printoutOfPages(name string, work *admission, n int, page func(i int) (*document.Page, error)) (*Printout, error) {
	if n > MaxPages {
		return nil, ErrTooManyPages
	}
	if work == nil {
		work = &admission{id: newID(), received: time.Now()}
	}
	p := &Printout{ID: work.id, Name: name, Received: work.received, Pages: make([]*document.Page, n)}
	errs := make([]error, n)
	step := max(1, min(runtime.NumCPU(), 8))
	for start := 0; start < n; start += step {
		end := min(n, start+step)
		var wg sync.WaitGroup
		for i := start; i < end; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				p.Pages[i], errs[i] = page(i)
			}()
		}
		wg.Wait()
		for i := start; i < end; i++ {
			if errs[i] != nil {
				return nil, errs[i]
			}
		}
	}
	var err error
	if p.tiff, err = document.WriteTIFF(p.Pages); err != nil {
		return nil, err
	}
	return p, nil
}

func (j *Jobs) finish(work *admission, p *Printout, reason, name string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	index := slices.Index(j.pending, work)
	j.pending = slices.Delete(j.pending, index, index+1)
	if p == nil {
		if reason != "" {
			event := Event{Type: "refused", ID: work.id, Reason: reason, Name: name}
			if reason == "too_many_pages" {
				event.Max = MaxPages
			}
			j.notify(event)
		} else {
			j.publish(Event{Type: "printouts"}, !j.paused && !j.quitting && !j.eof)
		}
		return
	}
	p.Delivery = work.marker()
	j.putLocked(p)
}

func (work *admission) marker() *Delivery {
	if work.offer {
		return work.delivery.asOffer()
	}
	return work.delivery
}

func (j *Jobs) putLocked(p *Printout) {
	n := len(p.Pages)
	for _, q := range j.list {
		n += len(q.Pages)
	}
	if n > MaxWaitingPages {
		j.notify(Event{Type: "refused", ID: p.ID, Reason: "full", Name: p.Name})
		return
	}
	j.list = append(j.list, p)
	j.notify(Event{Type: "printouts"})
}

// List returns the printouts in order.
func (j *Jobs) List() []*Printout {
	list, _ := j.snapshot()
	return list
}

// Get returns a printout by its id.
// firstDrawn gives a printout on its way its first page's preview: the fax
// window shows it while the rest is still drawn.
func (j *Jobs) firstDrawn(work *admission, preview []byte) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !slices.Contains(j.pending, work) || work.first != nil {
		return
	}
	work.first = preview
	j.publish(Event{Type: "printouts"}, true)
}

// PendingPreview is the first page's preview of a printout still on its
// way, or nil.
func (j *Jobs) PendingPreview(id string) []byte {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, work := range j.pending {
		if work.id == id {
			return work.first
		}
	}
	return nil
}

func (j *Jobs) Get(id string) *Printout {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, p := range j.list {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// Delete drops a printout: it was sent or cancelled.
func (j *Jobs) Delete(id string) bool {
	j.mu.Lock()
	i := slices.IndexFunc(j.list, func(p *Printout) bool { return p.ID == id })
	if i >= 0 {
		j.list = slices.Delete(j.list, i, i+1)
	}
	j.mu.Unlock()
	if i >= 0 {
		j.emit(Event{Type: "printouts"})
	}
	return i >= 0
}

// ErrJoin is a join that cannot be made.
var (
	ErrNothingToJoin = errors.New("faxprinter: no printout waits behind this one")
	ErrJoinTooLarge  = errors.New("faxprinter: together the printouts have too many pages")
)

// JoinNext adds the pages of the printout behind id to it, within maxPages.
func (j *Jobs) JoinNext(id string, maxPages int) error {
	j.mu.Lock()
	i := slices.IndexFunc(j.list, func(p *Printout) bool { return p.ID == id })
	if i < 0 || i+1 >= len(j.list) {
		j.mu.Unlock()
		return ErrNothingToJoin
	}
	cur, next := j.list[i], j.list[i+1]
	if len(cur.Pages)+len(next.Pages) > maxPages {
		j.mu.Unlock()
		return ErrJoinTooLarge
	}
	joined := &Printout{ID: cur.ID, Name: cur.Name, Received: cur.Received, Delivery: cur.Delivery,
		Pages: append(slices.Clone(cur.Pages), next.Pages...)}
	if next.Delivery != nil && next.Delivery.OfferOnly {
		joined.Delivery = joined.Delivery.asOffer()
	}
	tif, err := document.WriteTIFF(joined.Pages)
	if err != nil {
		j.mu.Unlock()
		return err
	}
	joined.tiff = tif
	j.list[i] = joined
	j.list = slices.Delete(j.list, i+1, i+2)
	j.mu.Unlock()
	j.emit(Event{Type: "printouts"})
	return nil
}

// TIFF is the printout as the TIFF the send route takes.
func (p *Printout) TIFF() []byte { return p.tiff }

// Subscribe returns a channel of events and its end. A reader that falls
// behind misses events: it is for waiting on a change, not for the app.
func (j *Jobs) Subscribe() (chan Event, func()) {
	ch := make(chan Event, 32)
	j.mu.Lock()
	j.subs[ch] = true
	j.mu.Unlock()
	return ch, func() {
		j.mu.Lock()
		delete(j.subs, ch)
		j.mu.Unlock()
	}
}

// streamBehind is how many events a stream keeps for a reader that falls
// behind before it drops the oldest set; a refusal is never dropped.
const streamBehind = 32

// streamRefusals is how many undelivered refusals a stream keeps; past
// that the reader is gone and the stream ends.
const streamRefusals = 1000

// stream is the app's event stream: every event carries the full set, so a
// reader that falls behind needs only the last set, but every refusal.
type stream struct {
	wake  chan struct{}
	queue []Event
	ended bool
	// last is the set the reader has or will have: an unchanged set is not sent again (#1678)
	last []jobView
}

// subscribe opens a stream: its first event, a wake-up whenever events
// wait, the events that wait (nil once the stream ended) and its end.
func (j *Jobs) subscribe() (Event, <-chan struct{}, func() ([]Event, bool), func()) {
	st := &stream{wake: make(chan struct{}, 1)}
	j.mu.Lock()
	j.streams[st] = true
	initial := Event{Type: "printouts", Replay: true, Jobs: j.viewsLocked()}
	st.last = initial.Jobs
	for range j.unsaid {
		st.queue = append(st.queue, Event{Type: "refused", Reason: "foreign", Jobs: initial.Jobs})
	}
	if j.unsaid > 0 {
		j.unsaid = 0
		select {
		case st.wake <- struct{}{}:
		default:
		}
	}
	j.mu.Unlock()
	take := func() ([]Event, bool) {
		j.mu.Lock()
		defer j.mu.Unlock()
		events := st.queue
		st.queue = nil
		return events, !st.ended
	}
	return initial, st.wake, take, func() {
		j.mu.Lock()
		delete(j.streams, st)
		j.mu.Unlock()
	}
}

func (j *Jobs) emit(e Event) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.notify(e)
}

// Removed tells the app, once for each, that a print of another account
// was taken out of the account's queue (P146, "foreign"); with no app
// listening, the next app that does hears of it.
func (j *Jobs) Removed(n int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.streams) == 0 {
		j.unsaid = min(j.unsaid+n, streamRefusals)
	}
	for range n {
		j.notify(Event{Type: "refused", Reason: "foreign"})
	}
}

func (j *Jobs) notify(e Event) {
	j.publish(e, false)
}

// heldLocked is how many accepted printouts wait for the app: listed and
// accepted ones still converting, none after a confirmed discard.
func (j *Jobs) heldLocked() int {
	if j.discard {
		return 0
	}
	n := len(j.list)
	for _, work := range j.pending {
		if work.queued {
			n++
		}
	}
	return n
}

func (j *Jobs) publish(event Event, streamOnly bool) {
	if held := j.heldLocked(); held != j.held {
		j.held = held
		if j.OnHeld != nil {
			j.OnHeld(held)
		}
	}
	for ch := range j.subs {
		if streamOnly {
			break
		}
		select {
		case ch <- event:
		default:
		}
	}
	if len(j.streams) == 0 {
		return
	}
	if event.Jobs == nil {
		event.Jobs = j.viewsLocked()
	}
	for st := range j.streams {
		st.add(event)
	}
}

func (st *stream) add(event Event) {
	if st.ended {
		return
	}
	// A refusal always goes; a set only when it changed
	if event.Type == "printouts" && sameViews(event.Jobs, st.last) {
		return
	}
	st.last = event.Jobs
	st.queue = append(st.queue, event)
	if len(st.queue) > streamBehind {
		// The oldest set goes: a later event carries a newer one
		for i, e := range st.queue[:len(st.queue)-1] {
			if e.Type != "refused" {
				st.queue = slices.Delete(st.queue, i, i+1)
				break
			}
		}
	}
	if len(st.queue) > streamRefusals {
		st.queue, st.ended = nil, true
	}
	select {
	case st.wake <- struct{}{}:
	default:
	}
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// sameViews reports whether two sets name the same jobs in the same states.
func sameViews(a, b []jobView) bool {
	return slices.EqualFunc(a, b, func(x, y jobView) bool {
		if x.ID != y.ID || x.State != y.State || x.Name != y.Name || x.Preview != y.Preview || x.Received != y.Received ||
			(x.Delivery == nil) != (y.Delivery == nil) {
			return false
		}
		return x.Delivery == nil || *x.Delivery == *y.Delivery
	})
}
