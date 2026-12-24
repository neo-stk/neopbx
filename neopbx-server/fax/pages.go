package fax

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// Pictures of a fax's pages for the web caller: one page of a stored fax,
// and the pages of a fax before it is sent.
//
// A stored fax is drawn by the rasterizer (poppler in the limited child
// process of document.Poppler), one page at a time. Only a few pages are
// drawn at once, the widths come in a few steps, and drawn pages are kept
// in a small cache, so a reader that asks for the 50 pages of a long fax
// starts at most drawSlots processes at a time and none for a page it saw.

// The widths a page picture may be asked for, in pixels. A width is
// drawn at the next step up, so the cache serves every width in between.
const (
	MinPictureWidth = 120
	MaxPictureWidth = document.FaxWidth
)

var pictureSteps = []int{160, 320, 640, 1200, MaxPictureWidth}

// pictureWidth is the step a width is drawn at.
func pictureWidth(width int) int {
	for _, s := range pictureSteps {
		if width <= s {
			return s
		}
	}
	return MaxPictureWidth
}

// The limits of page pictures.
const (
	// maxPicturePage is the highest page number drawn, as for a received
	// fax (document.ReceiveLimits).
	maxPicturePage = 200
	// drawSlots is how many pages are drawn at once on the whole server;
	// a page waits up to drawWait for a slot.
	drawSlots = 2
	drawWait  = 20 * time.Second
	// pictureCacheBytes is how much the drawn pages may take in memory.
	pictureCacheBytes = 48 << 20
	// previewSlots is how many previews are made at once on the whole
	// server; a preview waits up to previewWait for one (#490).
	previewSlots = 2
	previewWait  = 20 * time.Second
)

// ErrPagesBusy answers a page or a preview that found the server drawing
// as many as it may for too long.
var ErrPagesBusy = problem(http.StatusServiceUnavailable, "fax_pages_busy")

// ErrPagesYours answers a page or a preview that waited too long behind
// the same person's other one: each account holds one turn at a time
// (#1478), so one account cannot keep everyone else waiting.
var ErrPagesYours = problem(http.StatusTooManyRequests, "fax_pages_yours")

// pageRasterizer draws one page of a PDF; document.Poppler does.
type pageRasterizer interface {
	RasterizePage(ctx context.Context, pdf []byte, page, width int, maxInches float64) (*document.Gray, error)
}

// pictureCache keeps drawn pages, the least recently used going first.
type pictureCache struct {
	mu    sync.Mutex
	max   int
	size  int
	order *list.List
	items map[string]*list.Element
}

type cachedPicture struct {
	key string
	png []byte
}

func newPictureCache(max int) *pictureCache {
	return &pictureCache{max: max, order: list.New(), items: map[string]*list.Element{}}
}

func (c *pictureCache) get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(e)
	return e.Value.(*cachedPicture).png, true
}

func (c *pictureCache) put(key string, png []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(png) > c.max/4 {
		return
	}
	if e, ok := c.items[key]; ok {
		c.size -= len(e.Value.(*cachedPicture).png)
		c.order.Remove(e)
	}
	c.items[key] = c.order.PushFront(&cachedPicture{key: key, png: png})
	c.size += len(png)
	for c.size > c.max {
		last := c.order.Back()
		p := last.Value.(*cachedPicture)
		c.order.Remove(last)
		delete(c.items, p.key)
		c.size -= len(p.png)
	}
}

// forget drops the pages of a fax's folder, when it is deleted.
func (c *pictureCache) forget(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, e := range c.items {
		if len(key) > len(token) && key[:len(token)+1] == token+"/" {
			c.size -= len(e.Value.(*cachedPicture).png)
			c.order.Remove(e)
			delete(c.items, key)
		}
	}
}

// pageState is the service's part for page pictures and previews, made
// on first use.
type pageState struct {
	once       sync.Once
	pictures   *pictureCache
	drawing    chan struct{}
	previewing chan struct{}
	// drawers and previewers hold one turn per holder: a drawing or a
	// preview waits for the same holder's one before it takes a turn of
	// the server's.
	drawers, previewers holderTurns
}

func (p *pageState) ready() *pageState {
	p.once.Do(func() {
		p.pictures = newPictureCache(pictureCacheBytes)
		p.drawing = make(chan struct{}, drawSlots)
		p.previewing = make(chan struct{}, previewSlots)
	})
	return p
}

// holderTurns is one turn per holder (an account), made
// while someone wants it. busy and yours are the refusals of a request
// that found the server busy or waited behind its own holder's other
// request; nil gives those of pages (ErrPagesBusy, ErrPagesYours).
type holderTurns struct {
	mu          sync.Mutex
	turns       map[string]*holderTurn
	busy, yours error
}

func (h *holderTurns) refusals() (busy, yours error) {
	busy, yours = h.busy, h.yours
	if busy == nil {
		busy = ErrPagesBusy
	}
	if yours == nil {
		yours = ErrPagesYours
	}
	return busy, yours
}

type holderTurn struct {
	ch    chan struct{}
	users int
}

// take waits up to wait for the holder's turn and then for one of the
// server's turns in what is left of wait. A holder that waited too long
// behind its own other request gets ErrPagesYours, one that found the
// server busy ErrPagesBusy. An empty holder takes only the server's turn.
func (h *holderTurns) take(ctx context.Context, holder string, server chan struct{}, wait time.Duration) (func(), error) {
	busy, yours := h.refusals()
	if holder == "" {
		return slot(ctx, server, wait, busy)
	}
	h.mu.Lock()
	if h.turns == nil {
		h.turns = map[string]*holderTurn{}
	}
	t := h.turns[holder]
	if t == nil {
		t = &holderTurn{ch: make(chan struct{}, 1)}
		h.turns[holder] = t
	}
	t.users++
	h.mu.Unlock()
	leave := func() {
		h.mu.Lock()
		if t.users--; t.users == 0 {
			delete(h.turns, holder)
		}
		h.mu.Unlock()
	}
	start := time.Now()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case t.ch <- struct{}{}:
	case <-timer.C:
		leave()
		return nil, yours
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
	release, err := slot(ctx, server, max(time.Millisecond, wait-time.Since(start)), busy)
	if err != nil {
		<-t.ch
		leave()
		return nil, err
	}
	return func() {
		release()
		<-t.ch
		leave()
	}, nil
}

// slot waits for one of a few turns; release gives it back. A request
// that finds none in time gets busy.
func slot(ctx context.Context, turns chan struct{}, wait time.Duration, busy error) (func(), error) {
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case turns <- struct{}{}:
		return func() { <-turns }, nil
	case <-t.C:
		return nil, busy
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// SetRasterizer replaces what draws PDFs; tests give a stand-in.
func (s *Service) SetRasterizer(r document.Rasterizer) { s.o.Rasterizer = r }

// PagePicture draws page n (1 is the first) of a fax's document as a PNG
// about width pixels wide (the next of a few steps up). A page the fax
// does not have answers ErrNoDocument; a server that cannot draw PDFs
// ErrPDFUnsupported. Looking at a page does not mark the fax read. holder
// is the account that asks, with any session or token: each draws one page at a
// time, so the server's few turns are shared fairly.
//
// A fax that is still coming in has pictures of the pages that are over
// (arrivedPage); one asked for a moment too early answers ErrPagesBusy.
func (s *Service) PagePicture(ctx context.Context, f Fax, n, width int, holder string) ([]byte, error) {
	if f.Direction == DirectionIn && f.Status == StatusReceiving {
		return s.arrivedPicture(ctx, s.Overlay(f), n, width, holder)
	}
	if n < 1 || n > f.Pages || n > maxPicturePage || !f.HasDocument || f.file == "" {
		return nil, ErrNoDocument
	}
	width = pictureWidth(width)
	key := fmt.Sprintf("%s/%d/%d", f.file, n, width)
	ps := s.pages.ready()
	if png, ok := ps.pictures.get(key); ok {
		return png, nil
	}
	r, ok := s.o.Rasterizer.(pageRasterizer)
	if !ok || !s.PDFSupported() {
		return nil, ErrPDFUnsupported
	}
	release, err := ps.drawers.take(ctx, holder, ps.drawing, drawWait)
	if err != nil {
		return nil, err
	}
	defer release()
	// Another request may have drawn it while this one waited
	if png, ok := ps.pictures.get(key); ok {
		return png, nil
	}
	pdf, err := s.Document(ctx, f)
	if err != nil {
		return nil, err
	}
	g, err := r.RasterizePage(ctx, pdf, n, width, maxPDFPageInches)
	switch {
	case errors.Is(err, document.ErrTooLarge), errors.Is(err, document.ErrCorrupt):
		return nil, ErrNoDocument
	case err != nil:
		return nil, err
	}
	png, err := g.PNG()
	if err != nil {
		return nil, err
	}
	ps.pictures.put(key, png)
	return png, nil
}

// maxPDFPageInches bounds a stored page's sides: fax pages are A4 or
// letter, a page of a received fax at most 4864 by 6000 pixels at fax
// resolution (about 24 by 31 inches).
const maxPDFPageInches = 40

// Preview makes the pages of a fax as Submit would, with the same checks
// and refusals, and draws each as a PNG about width pixels wide. Nothing
// is stored or queued; only a few previews are made at once, one per
// holder (as PagePicture).
func (s *Service) Preview(ctx context.Context, in SendInput, width int, holder string) ([][]byte, error) {
	ps := s.pages.ready()
	release, err := ps.previewers.take(ctx, holder, ps.previewing, previewWait)
	if err != nil {
		return nil, err
	}
	defer release()
	p, err := s.prepare(ctx, in)
	if err != nil {
		return nil, err
	}
	width = min(pictureWidth(width), 1200)
	out := make([][]byte, 0, len(p.pages))
	for _, pg := range p.pages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		png, err := pg.Picture(width).PNG()
		if err != nil {
			return nil, err
		}
		out = append(out, png)
	}
	return out, nil
}
