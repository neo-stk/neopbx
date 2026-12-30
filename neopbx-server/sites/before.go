package sites

import (
	"context"
	"log"
	"net/netip"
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

const (
	// takesFor is for how long after a site's gateway is back, with a relay that knows
	// nothing, audio without a call has the relay look for the call.
	takesFor = 10 * time.Minute
	// takesAgain is the pause between two looks. It doubles up to takesRarely with each
	// look that finds nothing: a phone may go on talking in a call that is over.
	// takesRetry is the pause while Asterisk does not answer yet.
	takesAgain  = 2 * time.Second
	takesRarely = 30 * time.Second
	takesRetry  = 250 * time.Millisecond
)

// missed has the relay look for calls from before it was there, unless it does or just did.
func (sc *siteConn) missed() {
	if sc.s.o.Calls == nil {
		return
	}
	now := time.Now().UnixNano()
	sc.looks.CompareAndSwap(0, now+int64(takesFor))
	if now > sc.looks.Load() || now < sc.nextLook.Load() || !sc.takes.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer sc.takes.Store(false)
		if sc.takeBack() || sc.pause == 0 {
			sc.pause = takesAgain
		} else {
			sc.pause = min(2*sc.pause, takesRarely)
		}
		sc.nextLook.Store(time.Now().Add(sc.pause).UnixNano())
	}()
}

// takeBack gives the calls Asterisk has with the site's devices their ports again. Only a
// port on the site's own address counts, so no site gets a call of another one. It reports
// whether a call has its ports again.
func (sc *siteConn) takeBack() bool {
	a := sc.s.assignments(sc.ctx)
	of := func(device string) bool {
		dev, ok := deviceOf(device)
		return ok && a.Site[dev] == sc.id
	}
	var calls []LiveCall
	for {
		ctx, cancel := context.WithTimeout(sc.ctx, 10*time.Second)
		var err error
		calls, err = sc.s.o.Calls(ctx, of)
		cancel()
		if err == nil {
			break
		}
		select {
		case <-sc.ctx.Done():
			return false
		case <-time.After(takesRetry):
		}
	}
	n := 0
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
		if sc.media.Restore(b) {
			n++
		}
	}
	if n > 0 {
		log.Printf("sites: %d calls of %q from before the start have their sound again", n, sc.name)
	}
	return n > 0
}
