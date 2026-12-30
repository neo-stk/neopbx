package sites

import (
	"context"
	"errors"
	"log"
	"math"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// A call goes on in Asterisk and at the gateway while the server starts anew. Only the
// relay between them is new and knows none of its ports. Asterisk does: it sends the
// call's audio to the port the relay had. So the relay asks for the calls of the site's
// devices and opens the same ports again (docs/sbc.md, "Calls over a restart").

// LiveCall is a call Asterisk has with a device.
type LiveCall struct {
	Device, CallID string
	// FromPhone is a call the device started, to the number Dialled; Up one that is
	// answered.
	FromPhone, Up bool
	Dialled       string
	Audio, Video  LivePorts
}

// LivePorts are the ports of a call's audio or video: Asterisk's own and the one it sends
// to, which has the port 0 or is not valid before the call is answered.
type LivePorts struct{ Here, There netip.AddrPort }

// ErrNotYet is Options.Calls' answer while there is no connection to Asterisk.
var ErrNotYet = errors.New("sites: no connection to Asterisk yet")

const (
	// takesFor is for how long after a site's gateway is back, with a relay that knows
	// nothing, audio without a call has the server look for the call.
	takesFor = 10 * time.Minute
	// takesAgain is the pause of a site between two looks. It doubles up to takesRarely with
	// each look that finds nothing: a phone may go on talking in a call that is over.
	takesAgain  = 2 * time.Second
	takesRarely = 30 * time.Second
	// takesRetry is the pause while there is no connection to Asterisk, and the first one
	// after a look that failed. That one doubles up to takesRarely too.
	takesRetry = 250 * time.Millisecond
	// takesOnce is how long one look may take, for every site that waits.
	takesOnce = 30 * time.Second
	// notNow is the time of the next look of a site that waits for one, or gets no more.
	notNow = math.MaxInt64
)

// looks are the looks for calls from before, one at a time for all sites: after a restart
// they come back together.
type looks struct {
	mu   sync.Mutex
	wait []*siteConn
	on   bool // a goroutine looks
}

// missed has the server look for calls from before the relay was there, unless the site
// waits for a look already or just had one.
func (sc *siteConn) missed() {
	next := sc.nextLook.Load()
	if sc.s.o.Calls == nil || time.Now().UnixNano() < next || !sc.nextLook.CompareAndSwap(next, notNow) {
		return
	}
	l := &sc.s.looks
	l.mu.Lock()
	defer l.mu.Unlock()
	l.wait = append(l.wait, sc)
	if !l.on {
		l.on = true
		go sc.s.lookForCalls()
	}
}

// lookForCalls looks until no site waits any more.
func (s *Service) lookForCalls() {
	pause := takesRetry
	for {
		s.looks.mu.Lock()
		waiting := slices.DeleteFunc(s.looks.wait, func(sc *siteConn) bool { return sc.ctx.Err() != nil || time.Since(sc.began) > takesFor })
		s.looks.wait = nil
		s.looks.on = len(waiting) > 0
		s.looks.mu.Unlock()
		if len(waiting) == 0 {
			return
		}
		err := s.takeBack(waiting)
		if err == nil {
			pause = takesRetry
			continue
		}
		s.looks.mu.Lock()
		s.looks.wait = append(s.looks.wait, waiting...)
		s.looks.mu.Unlock()
		if errors.Is(err, ErrNotYet) {
			time.Sleep(takesRetry)
			continue
		}
		log.Printf("WARN: sites: ask Asterisk for the calls from before the start: %v", err)
		time.Sleep(pause)
		pause = min(2*pause, takesRarely)
	}
}

// takeBack gives the calls Asterisk has with the devices of sites their ports again, also
// those it could tell about when it could not about others. Only a port on the site's own
// address counts, so no site gets a call of another one.
func (s *Service) takeBack(waiting []*siteConn) error {
	ctx, cancel := context.WithTimeout(context.Background(), takesOnce)
	defer cancel()
	a := s.assignments(ctx)
	of := func(sc *siteConn) func(string) bool {
		return func(device string) bool {
			dev, ok := deviceOf(device)
			return ok && a.Site[dev] == sc.id
		}
	}
	calls, err := s.o.Calls(ctx, func(device string) bool {
		return slices.ContainsFunc(waiting, func(sc *siteConn) bool { return of(sc)(device) })
	})
	for _, sc := range waiting {
		back, moved := sc.restore(calls, of(sc))
		if back > 0 {
			log.Printf("sites: %d calls of %q from before the start have their sound again", back, sc.name)
		}
		if moved > 0 {
			log.Printf("WARN: sites: the ports of %d calls of %q from before the start are taken: they may stay silent until somebody holds and resumes them", moved, sc.name)
		}
		if err != nil {
			continue
		}
		if back > 0 || sc.pause == 0 {
			sc.pause = takesAgain
		} else {
			sc.pause = min(2*sc.pause, takesRarely)
		}
		sc.nextLook.Store(time.Now().Add(sc.pause).UnixNano())
	}
	return err
}

// restore gives the site's calls their ports and says how many have them again, and how many
// have others.
func (sc *siteConn) restore(calls []LiveCall, of func(string) bool) (back, moved int) {
	for _, c := range calls {
		if !of(c.Device) {
			continue
		}
		b := sbc.Before{CallID: c.CallID, FromPhone: c.FromPhone, Answered: c.Up, Owner: "user " + c.Device, Dialled: c.Dialled}
		for i, p := range []LivePorts{c.Audio, c.Video} {
			if p.Here.Port() == 0 || (p.There.Port() != 0 && p.There.Addr().Unmap() != sc.bind) {
				continue
			}
			b.Streams = append(b.Streams, sbc.Stream{Index: i, Port: int(p.There.Port()), Party: netip.AddrPortFrom(sc.s.o.AsteriskMedia, p.Here.Port())})
		}
		switch opened, same := sc.media.Restore(b); {
		case same:
			back++
		case opened:
			moved++
		}
	}
	return back, moved
}
