package fax

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/ccitt"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// What the service knows of a running fax besides the engine's reports
// (docs/fax.md): the sizes of the pages it sends, how far a fax is whose
// call ran on while the server restarted, and the pages of a fax coming in
// that are over.

// countPages counts the bits of a sent fax's pages in the background and
// returns what gives them once they are there, nil before
// (engine.FaxSendRequest.PageBits).
func countPages(file string) func() []engine.FaxPageBits {
	var bits atomic.Pointer[[]engine.FaxPageBits]
	go func() {
		data, err := os.ReadFile(file)
		if err != nil {
			return
		}
		var out []engine.FaxPageBits
		if _, err := document.ReadTIFF(data, document.ReceiveLimits, func(p *document.Page) error {
			b := ccitt.PageBits(p.Bits, p.Width, p.Height)
			out = append(out, engine.FaxPageBits{ECM: b.MMR, Plain: b.MH})
			return nil
		}); err != nil {
			logging.Logf("fax", "WARN: the sizes of a fax's pages: %v", err)
			return
		}
		bits.Store(&out)
	}()
	return func() []engine.FaxPageBits {
		if b := bits.Load(); b != nil {
			return *b
		}
		return nil
	}
}

// resumed is a fax a previous run of the server left running in Asterisk.
// The new engine has no call of it, so the service asks Asterisk for its
// state by its file.
type resumed struct {
	file   string
	call   engine.FaxCall
	follow engine.FaxFollower
	bits   func() []engine.FaxPageBits
	// seen is set once Asterisk said where the fax is.
	seen bool
}

// resume follows a fax that runs on, until its result comes back.
func (s *Service) resume(id int64, direction, token, file string, pages int, visible bool) {
	s.prog.mu.Lock()
	defer s.prog.mu.Unlock()
	if s.prog.byFax[id] != nil {
		return
	}
	r := &running{faxID: id, resumed: &resumed{file: file, follow: engine.FaxFollower{Resumed: true},
		call: engine.FaxCall{Direction: direction, Stage: engine.FaxConnected}}}
	if direction == DirectionOut {
		r.resumed.call.PageCount, r.resumed.bits = pages, countPages(file)
	} else {
		r.token, r.paging = token, visible
	}
	s.prog.byFax[id] = r
}

// runResumed asks Asterisk once every engine.FaxPollInterval for the faxes
// that ran on, until ctx ends.
func (s *Service) runResumed(ctx context.Context) {
	tick := time.NewTicker(engine.FaxPollInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if s.o.Sessions == nil {
			continue
		}
		var list []*running
		s.prog.mu.Lock()
		for _, r := range s.prog.byFax {
			if r.resumed != nil {
				list = append(list, r)
			}
		}
		s.prog.mu.Unlock()
		for _, r := range list {
			s.pollResumed(ctx, r)
		}
	}
}

func (s *Service) pollResumed(ctx context.Context, r *running) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	x := r.resumed
	st, runs, err := s.o.Sessions.FaxState(ctx, x.file)
	if err != nil || !runs {
		// It ended: its result comes back, or finishStale takes it
		return
	}
	var bits []engine.FaxPageBits
	if x.bits != nil {
		bits = x.bits()
	}
	next := x.follow.Note(s.now(), x.call, st, bits)
	next.T38 = next.T38 || st.T38
	if next == x.call && x.seen {
		return
	}
	x.call, x.seen = next, true
	s.noteProgress(r, engine.FaxProgress{At: s.now(), FaxCall: next})
}

// arrivedPage reads page n of a fax that is still coming in. Asterisk
// writes a page into its file in one piece when the page is over, and only
// then counts it (docs/fax.md, What Asterisk reports while a fax runs): a
// page it has not counted, or the last one counted while its rows are not
// all there, is not given out. A page before that one is as whole as it
// gets.
func (s *Service) arrivedPage(f Fax, n int) (*document.Page, error) {
	if n < 1 || n > f.PagesDone || f.file == "" || s.o.SpoolDir == "" {
		return nil, ErrNoDocument
	}
	path := s.spoolFile(f.file)
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrPagesBusy
	}
	if err != nil {
		return nil, err
	}
	if fi.Size() > int64(document.ReceiveLimits.MaxBytes) {
		return nil, ErrNoDocument
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var page *document.Page
	seen, found := 0, errors.New("found")
	_, _ = document.ReadTIFF(data, document.ReceiveLimits, func(p *document.Page) error {
		if seen++; seen == n {
			page = p
			return found
		}
		return nil
	})
	if page == nil || page.Truncated && n == f.PagesDone {
		// Asterisk just counted it and is about to write it: asked again
		return nil, ErrPagesBusy
	}
	return page, nil
}

// arrivedPicture draws a page of a fax that is still coming in.
func (s *Service) arrivedPicture(ctx context.Context, f Fax, n, width int, holder string) ([]byte, error) {
	width = pictureWidth(width)
	// The document drawn once the fax ended has its own pictures
	key := fmt.Sprintf("%s/in%d/%d", f.file, n, width)
	ps := s.pages.ready()
	if png, ok := ps.pictures.get(key); ok {
		return png, nil
	}
	release, err := ps.drawers.take(ctx, holder, ps.drawing, drawWait)
	if err != nil {
		return nil, err
	}
	defer release()
	page, err := s.arrivedPage(f, n)
	if err != nil {
		return nil, err
	}
	png, err := page.Picture(width).PNG()
	if err != nil {
		return nil, err
	}
	ps.pictures.put(key, png)
	return png, nil
}
