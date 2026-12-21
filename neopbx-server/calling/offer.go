package calling

import (
	"slices"
	"sync"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// transports is what the store knows of the SIP transports the server
// offers devices (#2573): where to ask now, the offer the last
// configuration was written with, and who wants to hear of a change.
type transports struct {
	mu      sync.Mutex
	now     func() astconf.Offer
	seen    *astconf.Offer
	changed []func(astconf.Offer)
}

// SetOffer sets where the store learns which SIP transports the server
// offers devices now: TLS while Asterisk has a certificate (pbx.TLSPart).
// Without it every transport counts as offered.
func (s *Store) SetOffer(now func() astconf.Offer) {
	s.offer.mu.Lock()
	defer s.offer.mu.Unlock()
	s.offer.now = now
}

// Offer is which SIP transports the server offers devices now. A device
// on one it does not offer runs on another (astconf.Offer.DeviceTransport),
// and so does its phone's file.
func (s *Store) Offer() astconf.Offer {
	s.offer.mu.Lock()
	now := s.offer.now
	s.offer.mu.Unlock()
	if now == nil {
		return astconf.Offer{UDP: true, TCP: true, TLS: true}
	}
	return now()
}

// OnOffer adds a function that runs, in its own goroutine, when Asterisk's
// configuration is written with the offer for the first time since the
// start, and after each change of it: SIP over TLS came on or went off.
// Added after the first configuration was written, it runs at once with
// that offer.
func (s *Store) OnOffer(fn func(astconf.Offer)) {
	s.offer.mu.Lock()
	defer s.offer.mu.Unlock()
	s.offer.changed = append(s.offer.changed, fn)
	if seen := s.offer.seen; seen != nil {
		go fn(*seen)
	}
}

// offerWritten notes the offer a configuration is written with and runs
// the OnOffer functions when it is new.
func (s *Store) offerWritten(o astconf.Offer) {
	s.offer.mu.Lock()
	if s.offer.seen != nil && *s.offer.seen == o {
		s.offer.mu.Unlock()
		return
	}
	s.offer.seen = &o
	fns := slices.Clone(s.offer.changed)
	s.offer.mu.Unlock()
	for _, fn := range fns {
		go fn(o)
	}
}
