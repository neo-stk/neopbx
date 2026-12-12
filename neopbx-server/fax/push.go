package fax

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// PushFunc wakes the phones of accounts for a fax (mobilepush, through
// notifications.Notifier.Fax).
type PushFunc func(accounts []int64, fax int64, at time.Time)

// SetPush sends a notice to the phone app when a fax ends, as for a new
// voicemail: a fax received goes to the people who read its box (Readers,
// the boxes their app lists), a fax sent that went out or failed to the
// person who sent it. A fax received that brought no page, and a fax
// someone stopped, wake nobody.
func (s *Service) SetPush(fn PushFunc) {
	if fn == nil {
		s.push.Store(nil)
		return
	}
	s.push.Store(&fn)
}

// SetReceivedPush tells the browsers of the people who read a box that a
// fax arrived there (webpush, through notifications.Notifier.FaxReceived):
// the same people the phone's push wakes for it (Readers, never everyone
// the box reaches), and only for a fax that arrived with its pages. The
// result of a fax a person sent is the phone's alone.
func (s *Service) SetReceivedPush(fn PushFunc) {
	if fn == nil {
		s.arrivedPush.Store(nil)
		return
	}
	s.arrivedPush.Store(&fn)
}

// pushEnd hands the end of a fax to SetPush's function, and a fax that
// arrived to SetReceivedPush's.
func (s *Service) pushEnd(ctx context.Context, f Fax, hook string) {
	fn, in := s.push.Load(), s.arrivedPush.Load()
	arrived := f.Direction == DirectionIn && hook == EventReceived
	if fn == nil && (in == nil || !arrived) {
		return
	}
	accounts, err := s.pushAccounts(ctx, f, hook)
	if err != nil {
		logging.Logf("fax", "WARN: fax %d: push: %v", f.ID, err)
		return
	}
	if len(accounts) == 0 {
		return
	}
	if fn != nil {
		(*fn)(accounts, f.ID, s.now())
	}
	if in != nil && arrived {
		(*in)(accounts, f.ID, s.now())
	}
}

// pushAccounts is who a fax's end wakes.
func (s *Service) pushAccounts(ctx context.Context, f Fax, hook string) ([]int64, error) {
	switch {
	case f.Direction == DirectionIn && hook == EventReceived:
		b, err := GetBox(ctx, s.o.DB, f.BoxID)
		if err != nil {
			return nil, err
		}
		return Readers(ctx, s.o.DB, b)
	case f.Direction == DirectionOut && (hook == EventSent || hook == EventFailed) && f.SentBy != nil:
		return []int64{*f.SentBy}, nil
	}
	return nil, nil
}
