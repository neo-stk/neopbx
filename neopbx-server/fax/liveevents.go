package fax

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Live events of faxes on the console's events socket (live.TypeFax): the
// web caller's Fax tab loads its list and its count again when a fax of a
// box the person reads changes, and tells about a fax that arrived.

// Notify tells the browsers of whoever may read a fax that it changed:
// read, unread or deleted (the routes), or a step of its sending or
// receiving with how far it got (progress.go). Who that is comes from the same rules as the
// routes: the box's readers (Readers) and whoever Reaches the box.
func (s *Service) Notify(ctx context.Context, event string, f Fax) {
	if s.o.Bus == nil {
		return
	}
	if f.Status == StatusConnecting {
		// Nobody sees a fax received before its first page began; once it
		// did, the row says receiving a moment later (jobPaging).
		s.prog.mu.Lock()
		r, ok := s.prog.byFax[f.ID]
		began := ok && r.paging
		s.prog.mu.Unlock()
		if !began {
			return
		}
		f.Status = StatusReceiving
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	b, err := GetBox(ctx, s.o.DB, f.BoxID)
	if err != nil {
		logging.Logf("fax", "WARN: fax %d: live event: %v", f.ID, err)
		return
	}
	readers, err := Readers(ctx, s.o.DB, b)
	if err != nil {
		logging.Logf("fax", "WARN: fax %d: live event: %v", f.ID, err)
		return
	}
	f = s.Overlay(f)
	lf := live.Fax{ID: idText(f.ID), BoxID: idText(f.BoxID), DepartmentID: idText(f.DepartmentID),
		Direction: f.Direction, Status: f.Status, Event: event, Stage: f.Stage, Page: f.Page, PagesDone: f.PagesDone,
		Pages: f.Pages, RateBPS: f.RateBPS, PageElapsedMS: f.PageElapsedMS, PageEstimateMS: f.PageEstimateMS, LeftMS: f.LeftMS,
		T38: f.T38, Attempts: f.Attempts, MaxAttempts: f.MaxAttempts, Error: f.Error}
	if f.SentBy != nil {
		lf.SentBy = *f.SentBy
	}
	if !f.NextAttemptAt.IsZero() {
		next := f.NextAttemptAt
		lf.NextAttemptAt = &next
	}
	live.PublishFax(s.o.Bus, lf, readers, func(g live.Granter) bool { return Reaches(g, b) })
	s.prog.mu.Lock()
	if r, ok := s.prog.byFax[f.ID]; ok {
		r.published, r.due = s.now(), false
	}
	s.prog.mu.Unlock()
}
