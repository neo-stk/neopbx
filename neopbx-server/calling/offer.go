package calling

import (
	"slices"
	"sync"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// transports is what the store knows of the SIP transports the server
// offers devices (#2573): the offer of the last configuration Asterisk
// took, the fallback before there is one, and who wants to hear of a
// change.
type transports struct {
	mu  sync.Mutex
	now func() astconf.Offer
	// applied is the offer of the last configuration applied (Applied);
	// nil before the first.
	applied *astconf.Offer
	// written says that configuration wrote the TLS listener.
	written bool
	changed []func(astconf.Offer)
}

// SetOffer sets where the store learns which SIP transports the server
// offers devices before the first configuration is applied: TLS while
// Asterisk has a certificate (pbx.TLSPart). Without it every transport
// counts as offered.
func (s *Store) SetOffer(now func() astconf.Offer) {
	s.offer.mu.Lock()
	defer s.offer.mu.Unlock()
	s.offer.now = now
}

// Offer is which SIP transports the server offers devices: those of the
// last configuration Asterisk took and runs (Applied), so TLS only once
// Asterisk has the TLS transport. A device on one it does not offer runs
// on another (astconf.Offer.DeviceTransport), and so does its phone's
// file, the media settings' Held list, the engine's restrictions and
// Admin Home. Before the first apply it is SetOffer's.
func (s *Store) Offer() astconf.Offer {
	s.offer.mu.Lock()
	now, applied := s.offer.now, s.offer.applied
	s.offer.mu.Unlock()
	switch {
	case applied != nil:
		return *applied
	case now == nil:
		return astconf.Offer{UDP: true, TCP: true, TLS: true}
	}
	return now()
}

// TLSWaitsForRestart says the configuration Asterisk took writes the TLS
// listener, but Asterisk does not have it yet: the reload that brings it
// up has not happened, or Asterisk could not open it and may at its next
// start.
func (s *Store) TLSWaitsForRestart() bool {
	s.offer.mu.Lock()
	defer s.offer.mu.Unlock()
	return s.offer.applied != nil && s.offer.written && !s.offer.applied.TLS
}

// OnOffer adds a function that runs, in its own goroutine, after the
// first configuration since the start was applied, with its offer, and
// after each apply that changed it: devices set to TLS moved onto TLS or
// off it. Added after the first apply, it runs at once with that offer.
func (s *Store) OnOffer(fn func(astconf.Offer)) {
	s.offer.mu.Lock()
	defer s.offer.mu.Unlock()
	s.offer.changed = append(s.offer.changed, fn)
	if a := s.offer.applied; a != nil {
		go fn(*a)
	}
}

// Applied notes the offer of a configuration Asterisk took and runs the
// OnOffer functions when it is new (pbx.Service.OnApplied). A failed
// apply never gets here, so the phones' files keep the offer of the
// configuration Asterisk still runs.
func (s *Store) Applied(m pbx.Model) {
	if m.DeviceOffer == nil {
		return
	}
	o := *m.DeviceOffer
	s.offer.mu.Lock()
	s.offer.written = m.Asterisk.System.TLS.Enabled
	if s.offer.applied != nil && *s.offer.applied == o {
		s.offer.mu.Unlock()
		return
	}
	s.offer.applied = &o
	fns := slices.Clone(s.offer.changed)
	s.offer.mu.Unlock()
	for _, fn := range fns {
		go fn(o)
	}
}
