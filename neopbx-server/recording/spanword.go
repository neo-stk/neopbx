package recording

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// spanWord is what Asterisk keeps of one recording, in a global variable of
// its own: what its row says from the start and, once its stop was asked for,
// where its file ends. It is written in the step that starts or ends the
// recording, as word is, and the row follows beside the step, so no call waits
// for a disk (#2897). The next server reads it for a recording whose row does
// not say it ended, or that has none. It goes once the row has the end.
type spanWord struct {
	Start started `json:"start"`
	End   *ended  `json:"end,omitempty"`
}

const spanPrefix = "NPBX_RECSPAN_"

// doer runs a command on Asterisk from the engine's loop: a call or a room.
type doer interface {
	Do(op string, fn func(ctx context.Context, p asterisk.Port) error) error
}

// keepSpan gives Asterisk the word of a recording; end is nil while it runs.
func (s *Service) keepSpan(d doer, m started, end *ended) bool {
	b, err := json.Marshal(spanWord{Start: m, End: end})
	if err == nil {
		err = d.Do("keep where a recording is", func(ctx context.Context, p asterisk.Port) error {
			return p.SetGlobalVariable(ctx, spanPrefix+m.ID, string(b))
		})
	}
	return err == nil
}

// keepEnd keeps the end of a recording whose stop is asked for next: a server
// that stops right after still cuts the file there (P138b). Only when Asterisk
// does not take it the call waits for the database, for a moment, and an
// emergency never does (#2927): its end is written beside the step like every
// other one.
func (s *Service) keepEnd(d doer, m started, e *ended, emergency bool) {
	if !s.keepSpan(d, m, e) && !emergency {
		s.saveEnd(e)
	}
}

func parseSpan(v, id string) *spanWord {
	w := &spanWord{}
	if json.Unmarshal([]byte(v), w) != nil || w.Start.ID != id || w.End != nil && w.End.ID != id {
		return nil
	}
	return w
}

// readSpan is the word a former server kept of a recording, nil for none.
func readSpan(d doer, id string) *spanWord {
	var v string
	if err := d.Do("read where a recording is", func(ctx context.Context, p asterisk.Port) (err error) {
		v, err = p.GlobalVariable(ctx, spanPrefix+id)
		return err
	}); err != nil {
		return nil
	}
	return parseSpan(v, id)
}

// globals is a port with global variables (the ARI client, the fake).
type globals interface {
	GlobalVariable(ctx context.Context, name string) (string, error)
	SetGlobalVariable(ctx context.Context, name, value string) error
}

// leftSpan is readSpan for the service's queue.
func (s *Service) leftSpan(ctx context.Context, id string) (*spanWord, error) {
	g, ok := s.recordings().(globals)
	if !ok {
		return nil, nil
	}
	v, err := g.GlobalVariable(ctx, spanPrefix+id)
	if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
		return nil, err
	}
	return parseSpan(v, id), nil
}

// dropSpan removes the word of a recording whose row says all of it.
func (s *Service) dropSpan(ctx context.Context, id string) {
	g, ok := s.recordings().(globals)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := g.SetGlobalVariable(ctx, spanPrefix+id, ""); err != nil {
		s.log.Warn("could not remove what Asterisk kept of a recording", "recording", id, "err", err)
	}
}

// enqueue hands a message to the queue. The row of a recording that starts or
// ends is written first, beside the engine's step and in order: the queue may
// be busy with a file for minutes.
func (s *Service) enqueue(m any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := false
	switch m.(type) {
	case started, ended:
		rows = true
	}
	if !rows && s.writing == nil {
		s.queue = append(s.queue, m)
		s.poke()
		return
	}
	s.unwritten = append(s.unwritten, m)
	if s.writing == nil {
		s.writing = make(chan struct{})
		go s.writeRows()
	}
}

// writeRows writes what enqueue left to it, and ends.
func (s *Service) writeRows() {
	for {
		s.mu.Lock()
		if len(s.unwritten) == 0 {
			close(s.writing)
			s.writing = nil
			s.mu.Unlock()
			return
		}
		m := s.unwritten[0]
		s.unwritten = s.unwritten[1:]
		s.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		switch v := m.(type) {
		case started:
			if !v.saved {
				if err := s.insertRow(ctx, v); err != nil {
					s.log.Warn("could not save a recording at its start; the queue tries again", "recording", v.ID, "err", err)
				} else {
					v.saved = true
				}
			}
			if v.saved && v.row != nil {
				v.row.Store(true)
			}
			m = v
		case ended:
			if !v.saved {
				var err error
				if v.saved, err = writeEnd(ctx, s.o.Store, v); err != nil {
					s.log.Warn("could not save the end of a recording at its stop; the queue tries again", "recording", v.ID, "err", err)
				}
			}
			m = v
		}
		cancel()
		s.mu.Lock()
		s.queue = append(s.queue, m)
		s.mu.Unlock()
		s.poke()
	}
}

// written waits until writeRows has nothing left, or ctx ends.
func (s *Service) written(ctx context.Context) {
	for {
		s.mu.Lock()
		w := s.writing
		s.mu.Unlock()
		if w == nil {
			return
		}
		select {
		case <-w:
		case <-ctx.Done():
			return
		}
	}
}

// endLeft writes the end a former server kept in Asterisk into the row of a
// recording, which says so far that it runs.
func (s *Service) endLeft(ctx context.Context, m started, e ended) error {
	if _, err := writeEnd(ctx, s.o.Store, e); err != nil {
		return err
	}
	if e.Cut.Reason == CutNoticeMissed {
		s.writeNote(ctx, noteCut(m.ID, m.DepartmentID, e.LimitMS))
	}
	return nil
}

// forgetSpan removes the word of a recording Asterisk refused to make.
func forgetSpan(d doer, id string) {
	_ = d.Do("forget a recording", func(ctx context.Context, p asterisk.Port) error {
		return p.SetGlobalVariable(ctx, spanPrefix+id, "")
	})
}
