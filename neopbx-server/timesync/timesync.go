// Package timesync compares the server's clock with time servers (NTP). It
// sets no clock: it says when the clock is wrong, because call records,
// certificates, sign-in codes and signed requests need the right time.
package timesync

import (
	"context"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The states of the clock.
const (
	StateOK      = "ok"
	StateWrong   = "wrong"
	StateUnknown = "unknown" // no time server answered
	StateOff     = "off"     // there is no check
)

const (
	checkEvery      = time.Hour
	checkWrongEvery = 5 * time.Minute
	answerWithin    = 5 * time.Second
	ntpPort         = "123"
)

// Config are the settings of the check.
type Config struct {
	// Servers are the time servers, names or addresses without a port. All
	// of them are asked.
	Servers []string
	// MaxSkew is the largest offset of a clock that counts as right.
	MaxSkew time.Duration
	// OnStatus gets the result of every check.
	OnStatus func(Status)
}

// Status is the result of a check.
type Status struct {
	// Synced is true while the clock is right.
	Synced bool
	// OffsetMS is the time server's clock minus this server's, positive
	// when this one is behind.
	OffsetMS int64
	// NTPServer is the time server the offset is from, empty when none
	// answered. "os" or "os:<service>" is the operating system, which only
	// says that it keeps its clock right: Stratum is 0 then, and OffsetMS
	// is not known.
	NTPServer string
	Stratum   uint8
	// LastCheckAt is zero before the first check.
	LastCheckAt httpx.Time
	MaxSkewMS   int64
}

// State is StateOK, StateWrong or StateUnknown.
func (s Status) State() string {
	switch {
	case s.Synced:
		return StateOK
	case s.NTPServer != "":
		return StateWrong
	}
	return StateUnknown
}

// OffsetKnown is false when no time server answered: the operating system
// says only that it keeps the clock right, not how far it is off.
func (s Status) OffsetKnown() bool { return s.Stratum > 0 }

// OffsetSeconds is how far the clock is off, in seconds with one decimal and
// without a sign, for texts.
func (s Status) OffsetSeconds() string {
	tenths := (max(s.OffsetMS, -s.OffsetMS) + 50) / 100
	return strconv.FormatInt(tenths/10, 10) + "." + strconv.FormatInt(tenths%10, 10)
}

// Service checks the clock while Run runs. A nil Service is a check that is
// off.
type Service struct {
	changed chan struct{}
	ask     func(ctx context.Context, address string) (answer, error)
	system  func() (name string, synced bool)

	mu     sync.Mutex
	cfg    Config
	status Status
}

// NewService returns the check with the settings cfg.
func NewService(cfg Config) *Service {
	return &Service{
		changed: make(chan struct{}, 1), ask: query, system: systemClock,
		cfg: cfg, status: Status{MaxSkewMS: cfg.MaxSkew.Milliseconds()},
	}
}

// Run checks the clock at once, every hour, and every five minutes while it
// is wrong, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	for {
		wait := checkEvery
		if s.check(ctx).State() == StateWrong {
			wait = checkWrongEvery
		}
		next := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			next.Stop()
			return
		case <-next.C:
		case <-s.changed:
			next.Stop()
		}
	}
}

// ApplyConfig takes new settings. Other servers or another largest offset
// bring the next check forward to now.
func (s *Service) ApplyConfig(cfg Config) {
	s.mu.Lock()
	same := slices.Equal(cfg.Servers, s.cfg.Servers) && cfg.MaxSkew == s.cfg.MaxSkew
	s.cfg = cfg
	s.mu.Unlock()
	if same {
		return
	}
	select {
	case s.changed <- struct{}{}:
	default: // the check that is due reads the newest settings
	}
}

// GetStatus is the result of the last check.
func (s *Service) GetStatus() Status {
	if s == nil {
		return Status{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// State is the state after the last check, StateOff for a nil Service.
func (s *Service) State() string {
	if s == nil {
		return StateOff
	}
	return s.GetStatus().State()
}

// check asks the time servers and keeps what they say.
func (s *Service) check(ctx context.Context) Status {
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()

	st := Status{MaxSkewMS: cfg.MaxSkew.Milliseconds()}
	if a, ok := s.closest(ctx, cfg.Servers); ok {
		st.NTPServer, st.Stratum, st.OffsetMS = a.server, a.stratum, a.offset.Milliseconds()
		st.Synced = a.offset.Abs() <= cfg.MaxSkew
	} else if ctx.Err() != nil {
		// The server stops: no answer says nothing now
		return s.GetStatus()
	} else if name, synced := s.system(); synced {
		st.NTPServer, st.Synced = name, true
	}
	st.LastCheckAt = httpx.TimeOf(time.Now())
	if st.State() == StateWrong {
		direction := "behind"
		if st.OffsetMS < 0 {
			direction = "ahead of"
		}
		logging.Logf("timesync", "WARN: the clock is %s seconds %s the time server %s; up to %d ms are allowed (NEOPBX_NTP_MAX_SKEW_MS)",
			st.OffsetSeconds(), direction, st.NTPServer, st.MaxSkewMS)
	}

	s.mu.Lock()
	s.status = st
	s.mu.Unlock()
	if cfg.OnStatus != nil {
		cfg.OnStatus(st)
	}
	return st
}

// closest asks all servers at the same time and returns the answer nearest
// to this clock. A time server that is wrong itself then raises no false
// alarm: it takes all of them to call the clock wrong, and two clocks that
// are wrong by the same amount are next to impossible.
func (s *Service) closest(ctx context.Context, servers []string) (best answer, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	answers := make([]answer, len(servers))
	errs := make([]error, len(servers))
	var wg sync.WaitGroup
	for i, server := range servers {
		wg.Go(func() {
			answers[i], errs[i] = s.ask(ctx, net.JoinHostPort(server, ntpPort))
			answers[i].server = server
		})
	}
	wg.Wait()
	for i, a := range answers {
		if errs[i] != nil {
			if ctx.Err() != context.Canceled {
				logging.Logf("timesync", "No time from %s: %v", a.server, errs[i])
			}
			continue
		}
		if !ok || a.offset.Abs() < best.offset.Abs() {
			best, ok = a, true
		}
	}
	return best, ok
}
