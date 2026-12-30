package meetings

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// The self test before joining (MEET-20): the browser sends its camera and
// microphone into a room of its own and receives them there again, over the
// same path as a meeting, and measures what arrives. Nobody else can come
// into the room, and it is gone after checkLasts.

const (
	checkLasts = 45 * time.Second
	// checksPerAddress and checksAtOnce hold what a link given away can make
	// the server carry.
	checksPerAddress = 6
	checkWindow      = 10 * time.Minute
	checksAtOnce     = 20
	checkRoomPrefix  = "check-"
)

// Check is what a browser tests itself with: one connection that sends, one
// that receives.
type Check struct {
	Send    Connection
	Receive Connection
}

// allowCheck counts a test, by address and in all.
func (s *Service) allowCheck(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now, running := s.now(), 0
	for a, times := range s.checks {
		kept := times[:0]
		for _, at := range times {
			if now.Sub(at) < checkWindow {
				kept = append(kept, at)
			}
			if now.Sub(at) < checkLasts {
				running++
			}
		}
		if len(kept) == 0 {
			delete(s.checks, a)
			continue
		}
		s.checks[a] = kept
	}
	a := attemptAddress(ip)
	if running >= checksAtOnce || len(s.checks[a]) >= checksPerAddress {
		return false
	}
	s.checks[a] = append(s.checks[a], now)
	return true
}

// StartCheck opens a room for a self test of whoever has a meeting's link.
func (s *Service) StartCheck(ctx context.Context, link, ip string) (*Check, error) {
	m, err := ByLink(ctx, s.db, link)
	if err != nil {
		return nil, err
	}
	if m.Closed() {
		return nil, ErrClosed
	}
	if s.sfu == nil {
		return nil, ErrSFUOff
	}
	if !s.allowCheck(ip) {
		return nil, ErrCheckLimit
	}
	id, _ := newKey()
	room := checkRoomPrefix + id
	if err := s.sfu.CreateRoom(ctx, room, RoomOptions{MaxParticipants: 2, EmptyTimeout: 20, DepartureTimeout: 5}); err != nil {
		s.log.Warn("the SFU did not open a room for a self test", "err", err)
		return nil, ErrSFUUnavailable
	}
	time.AfterFunc(checkLasts, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.sfu.DeleteRoom(ctx, room); err != nil {
			s.log.Warn("the room of a self test was not closed", "err", err)
		}
	})
	yes, no := true, false
	conn := func(identity string, send bool) (Connection, error) {
		g := Grant{Room: room, RoomJoin: true, CanSubscribe: &no, CanPublish: &no, CanPublishData: &no, CanUpdateOwnMetadata: &no, CanPublishSources: []string{}}
		if send {
			g.CanPublish, g.CanPublishSources = &yes, []string{SourceCamera, SourceMicrophone}
		} else {
			g.CanSubscribe = &yes
		}
		tok, exp, err := s.sfu.Token(TokenRequest{Identity: identity, Grant: g, TTL: checkLasts})
		return Connection{Token: tok, Room: room, Identity: identity, ExpiresAt: httpx.TimeOf(exp)}, err
	}
	var c Check
	if c.Send, err = conn("send", true); err != nil {
		return nil, err
	}
	if c.Receive, err = conn("receive", false); err != nil {
		return nil, err
	}
	return &c, nil
}
