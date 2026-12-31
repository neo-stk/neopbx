package gateway

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// How the gateway keeps its tunnel (docs/sbc.md, Reconnecting). A server that
// stops says goodbye; one that vanishes is noticed by its silence. Silence ends
// nothing: the gateway looks for the server beside the tunnel it has, and
// changes over only once the server took the new one.
const (
	// pingEvery is how often the gateway asks for a sign of life.
	pingEvery = 2 * time.Second
	// silentAfter is how long nothing at all came from the server until the
	// gateway looks for it beside the tunnel.
	silentAfter = 6 * time.Second
	// goneAfter is how long a silent server gets until calls are refused. An
	// emergency call never is while there is a tunnel: a line that only stood
	// still brings it there all the same.
	goneAfter = 12 * time.Second
	// ownAfter is how long a silent server gets until the site's own line takes
	// the emergency calls: silentAfter, and what a search takes to find it.
	ownAfter = silentAfter + 2*time.Second
	// endAfter is how long a tunnel may be silent, over the WebSocket as over
	// QUIC, which ends it by itself.
	endAfter = 30 * time.Second
	// holdFor is how long calls wait for the next tunnel once one ended: a
	// server that restarted is often back by then.
	holdFor = 2 * time.Second
	// soonFor is how long the tries come close together after a tunnel ended.
	soonFor = 2 * time.Minute
	// stillThere is how long a silent tunnel gets to speak up once the server
	// was reached over a new one, and QUIC once the WebSocket stands.
	stillThere = 500 * time.Millisecond
	// quicFirst is the start QUIC gets before the WebSocket is tried beside it.
	quicFirst = 2 * time.Second
	// dialLimit is how long one round of tries takes at most.
	dialLimit = 20 * time.Second
	// helloLimit is how long the server may take to welcome the gateway.
	helloLimit = 10 * time.Second
	// maxPause is the longest pause between two rounds.
	maxPause = time.Minute
	// quicProbe is when a gateway on the WebSocket tries QUIC the first time;
	// each time after that takes twice as long, up to quicRetry.
	quicProbe = 5 * time.Second
	quicRetry = 10 * time.Minute
	// outgoing is how many SIP messages may wait for the tunnel.
	outgoing = 256
)

// tunnel is a link whose server welcomed the gateway.
type tunnel struct {
	link    sbc.Link
	welcome []byte
}

// refusedError is a server that was reached and did not welcome the gateway.
type refusedError struct{ reason string }

func (e refusedError) Error() string {
	return "no welcome: the server refused the gateway (" + e.reason + "); is the site on and this gateway paired with it?"
}

// search looks for a tunnel in the background.
type search struct {
	found  chan tunnel // one tunnel, or closed without
	cancel context.CancelFunc
}

// either is a, or b without one.
func either(a, b func(context.Context) (tunnel, bool)) func(context.Context) (tunnel, bool) {
	if a != nil {
		return a
	}
	return b
}

func (g *Gateway) start(ctx context.Context, find func(context.Context) (tunnel, bool)) *search {
	ctx, cancel := context.WithCancel(ctx)
	s := &search{found: make(chan tunnel, 1), cancel: cancel}
	go func() {
		defer cancel()
		if t, ok := find(ctx); ok {
			s.found <- t
		}
		close(s.found)
	}()
	return s
}

// stop ends the search. It returns the tunnel it had found by then: the server
// took it already and closed the one before.
func (s *search) stop() (tunnel, bool) {
	if s == nil {
		return tunnel{}, false
	}
	s.cancel()
	t, ok := <-s.found
	return t, ok
}

// settle ends searches and returns the one tunnel the server kept of what they
// found and t.
func settle(t tunnel, others ...*search) tunnel {
	for _, s := range others {
		if u, ok := s.stop(); ok {
			t = kept(t, u)
		}
	}
	return t
}

// kept closes one of two tunnels: the server ends the one before when it takes
// another, and only it knows which came last.
func kept(a, b tunnel) tunnel {
	if a.link == nil {
		return b
	}
	late := time.NewTimer(stillThere)
	defer late.Stop()
	select {
	case <-b.link.Done():
		a, b = b, a
	case <-a.link.Done():
	case <-late.C:
	}
	a.link.Close("")
	return b
}

// soon waits a moment for a tunnel: the server closes the one before as soon as
// it took the new one, and that can be heard first.
func (s *search) soon() (tunnel, bool) {
	if s == nil {
		return tunnel{}, false
	}
	late := time.NewTimer(stillThere)
	defer late.Stop()
	select {
	case t, ok := <-s.result():
		return t, ok
	case <-late.C:
		return tunnel{}, false
	}
}

func (s *search) result() <-chan tunnel {
	if s == nil {
		return nil
	}
	return s.found
}

// keepUp keeps the tunnel up until ctx ends.
func (g *Gateway) keepUp(ctx context.Context) {
	soon, short := true, 0
	var s *search
	for ctx.Err() == nil {
		if s == nil {
			s = g.start(ctx, func(ctx context.Context) (tunnel, bool) { return g.find(ctx, soon, short, nil) })
		}
		t, ok := <-s.found
		s = nil
		for ok {
			started := time.Now()
			var err error
			t, s, err = g.session(ctx, t)
			g.reconnects.Add(1)
			if ok = t.link != nil; ok {
				continue
			}
			if ctx.Err() != nil {
				break
			}
			g.setErr(err)
			g.log().Errorf("the tunnel ended: %v", err)
			held := time.Since(started)
			if short++; held >= time.Minute {
				short = 0
			}
			// Two gateways with one secret replace each other: they must not
			// do so at full speed
			soon = endedBy(err, sbc.ReasonStopping) || held >= 10*time.Second && !endedBy(err, "replaced")
		}
	}
	if t, ok := s.stop(); ok {
		t.link.Close("")
	}
}

func (g *Gateway) step() time.Duration {
	if g.Backoff > 0 {
		return g.Backoff
	}
	return time.Second
}

func endedBy(err error, reason string) bool { return errors.Is(err, sbc.EndedError{Reason: reason}) }

// find looks for the server until it welcomes the gateway: with soon, try after
// try for soonFor, then in rounds with growing pauses, which start longer after
// a number of short tunnels. With old set it looks
// beside a tunnel that fell silent; once the server is reached, old says
// whether that one speaks again and stays.
func (g *Gateway) find(ctx context.Context, soon bool, short int, old func() bool) (tunnel, bool) {
	pause := min(g.step()<<min(short, 10), maxPause)
	until := time.Now().Add(soonFor)
	for {
		limit := dialLimit
		if soon = soon && time.Now().Before(until); soon {
			limit = time.Until(until)
		}
		g.reached.Store(false)
		l, err := g.reach(ctx, limit, soon)
		if err == nil {
			g.reached.Store(true)
			if old != nil && old() {
				l.Close("")
				return tunnel{}, false
			}
			var t tunnel
			g.findLAN(ctx)
			if t, err = hello(ctx, l, g.hello()); err == nil {
				return t, true
			}
			l.Close("")
			var no refusedError
			if errors.As(err, &no) && no.reason == sbc.ReasonUnknownGateway {
				g.notKnown(ctx)
			}
			if errors.As(err, &no) && no.reason != sbc.ReasonStopping {
				soon = false
			}
		}
		if ctx.Err() != nil {
			return tunnel{}, false
		}
		g.setErr(err)
		wait := g.step()
		if !soon {
			wait, pause = pause, min(pause*2, maxPause)
			g.log().Errorf("the tunnel to %s: %v; again in %s", g.server().Host, err, wait.Round(time.Millisecond))
		}
		if !sleep(ctx, jitter(wait)) {
			return tunnel{}, false
		}
	}
}

// reach opens a connection to the server: QUIC, and beside it after a moment
// the WebSocket. The first one that stands is taken; a WebSocket waits a moment
// for QUIC where QUIC worked before, since a server that starts opens both. With again set it starts
// a new QUIC try and, after a failure, a new WebSocket every step, so a server
// that comes back is found within one; a try that waits for an answer goes on.
func (g *Gateway) reach(ctx context.Context, limit time.Duration, again bool) (sbc.Link, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	type result struct {
		l   sbc.Link
		err error
		ws  bool
	}
	out := make(chan result)
	try := func(ws bool, dial func(context.Context) (sbc.Link, error)) {
		go func() {
			l, err := dial(ctx)
			select {
			case out <- result{l, err, ws}:
			case <-ctx.Done():
				if l != nil {
					l.Close("")
				}
			}
		}()
	}
	u := g.server()
	g.mu.Lock()
	port, byWS := g.state.TunnelPort, g.byWS
	g.mu.Unlock()
	first := time.Duration(0)
	if port > 0 && !byWS {
		first = min(quicFirst, g.quicTimeout())
	}
	ws := time.NewTimer(first)
	defer ws.Stop()
	quicDue := time.NewTimer(0)
	defer quicDue.Stop()
	left := 2 // the ways a round without again waits for
	if port == 0 {
		quicDue.Stop()
		left = 1
	}
	last := errors.New("the server does not answer")
	var spare sbc.Link // a WebSocket while QUIC gets its moment
	var over <-chan time.Time
	defer func() {
		if spare != nil {
			spare.Close("")
		}
	}()
	take := func(l sbc.Link) (sbc.Link, error) { spare = nil; return l, nil }
	for {
		select {
		case <-ctx.Done():
			return nil, last
		case <-over:
			return take(spare)
		case <-quicDue.C:
			try(false, func(ctx context.Context) (sbc.Link, error) { return g.dialQUIC(ctx, u, port) })
			if again {
				quicDue.Reset(jitter(g.step()))
			}
		case <-ws.C:
			try(true, func(ctx context.Context) (sbc.Link, error) {
				ctx, cancel := context.WithTimeout(ctx, dialLimit)
				defer cancel()
				return sbc.DialWebSocket(ctx, u.String(), httpClient(u, g.Roots, g.pins))
			})
		case r := <-out:
			if r.err == nil && r.ws && first > 0 {
				spare, over = r.l, time.After(stillThere)
				continue
			}
			if r.err == nil {
				return r.l, nil
			}
			if ctx.Err() == nil && (r.ws || port > 0 && errors.Is(r.err, sbc.ErrUntrusted)) {
				last = r.err
			}
			if r.ws && again {
				ws.Reset(jitter(g.step()))
			}
			if left--; !again && left == 0 {
				if spare != nil {
					return take(spare)
				}
				return nil, last
			}
		}
	}
}

func (g *Gateway) quicTimeout() time.Duration {
	if g.QUICTimeout > 0 {
		return g.QUICTimeout
	}
	return 5 * time.Second
}

// hello is the gateway's first frame.
func (g *Gateway) hello() sbc.Frame {
	g.mu.Lock()
	secret := g.state.Secret
	g.mu.Unlock()
	host, _ := os.Hostname()
	b, _ := json.Marshal(sbc.Hello{Secret: secret, Version: g.Version, Host: host, Arch: runtime.GOARCH, LANAddress: g.lanAddress().String(), Can: []string{sbc.CanLine, sbc.CanGiveUp}})
	return sbc.Frame{Type: sbc.FrameHello, Body: b}
}

// hello introduces the gateway on a new link and waits for the welcome.
func hello(ctx context.Context, l sbc.Link, h sbc.Frame) (tunnel, error) {
	defer context.AfterFunc(ctx, func() { l.Close("") })()
	late := time.AfterFunc(helloLimit, func() { l.Close("") })
	defer late.Stop()
	if err := l.WriteFrame(h); err != nil {
		return tunnel{}, err
	}
	f, err := l.ReadFrame()
	var ended sbc.EndedError
	switch {
	case err == nil && f.Type == sbc.FrameWelcome:
		return tunnel{link: l, welcome: f.Body}, nil
	case errors.As(err, &ended):
		return tunnel{}, refusedError{ended.Reason}
	case err != nil && l.Transport() == "quic":
		return tunnel{}, fmt.Errorf("no welcome: %w", err)
	}
	// An older server says no reason over the WebSocket, it only ends it
	return tunnel{}, refusedError{"it ended the connection"}
}

// take makes the tunnel the current one.
func (g *Gateway) take(ctx context.Context, t tunnel) (*outbox, error) {
	if err := g.welcome(ctx, t.welcome); err != nil {
		return nil, err
	}
	out := &outbox{link: t.link, frames: make(chan sbc.Frame, outgoing)}
	go out.run()
	g.mu.Lock()
	g.link, g.out, g.since, g.lastErr = t.link, out, time.Now(), ""
	g.gone, g.away, g.byWS, g.unknown = false, false, t.link.Transport() == "websocket", time.Time{}
	g.mu.Unlock()
	g.log().Infof("the tunnel is up over %s", t.link.Transport())
	g.lan.waiting.again()
	g.deliver()
	g.lan.own.tellAll()
	return out, nil
}

// down notes that the tunnel ended. Calls wait a moment for the next one; when
// the server said goodbye, only emergency calls do.
func (g *Gateway) down(err error) {
	goodbye := endedBy(err, sbc.ReasonStopping)
	g.mu.Lock()
	g.link, g.out, g.gone, g.away = nil, nil, false, false
	g.holdUntil, g.goodbye = time.Now().Add(holdFor), goodbye
	g.mu.Unlock()
	if goodbye {
		g.lan.divert()
		g.lan.unanswered(false)
	}
	time.AfterFunc(holdFor, func() {
		g.lan.divert()
		if !g.takes(true) {
			g.lan.unanswered(true)
		}
	})
}

// session runs a tunnel until it ends or another one takes its place, which it
// returns. A tunnel that ends while the gateway looks for the server already
// leaves that search to the caller.
func (g *Gateway) session(ctx context.Context, t tunnel) (next tunnel, looking *search, err error) {
	l := t.link
	out, err := g.take(ctx, t)
	if err != nil {
		l.Close("")
		g.down(err)
		return tunnel{}, nil, err
	}
	sctx, cancel := context.WithCancel(ctx)
	ended := make(chan error, 1)
	go func() { ended <- g.frames(ctx, l) }()
	go g.mediaLoop(sctx, l)
	var better *search
	if g.byWS {
		better = g.start(ctx, either(g.probe, g.probeQUIC))
	}
	defer func() {
		cancel()
		// Only one search may find a tunnel in the end: each new one makes the
		// server close the one before
		if next = settle(next, better); next.link != nil {
			next, looking = settle(next, looking), nil
			// What the server sent over the old one still counts
			time.AfterFunc(stillThere, func() { l.Close("") })
			return
		}
		l.Close("")
		g.down(err)
	}()
	tick := time.NewTicker(silentAfter / 12)
	defer tick.Stop()
	heard, at := l.Heard(), time.Now()
	var pinged, counted time.Time
	for {
		select {
		case <-ctx.Done():
			return tunnel{}, looking, nil
		case err := <-ended:
			if endedBy(err, "replaced") {
				for _, s := range []*search{looking, better} {
					if t, ok := s.soon(); ok {
						return t, looking, nil
					}
				}
			}
			return tunnel{}, looking, err
		case t, ok := <-looking.result():
			if ok {
				return t, looking, nil
			}
			looking = nil // the tunnel spoke again
		case t, ok := <-better.result():
			if ok {
				g.log().Infof("QUIC answers again; the tunnel moves off the WebSocket")
				return t, looking, nil
			}
			better = nil
		case now := <-tick.C:
			if n := l.Heard(); n != heard {
				heard, at = n, now
				g.setGone(false)
				if t, ok := looking.stop(); ok {
					return t, nil, nil
				}
				looking = nil
			} else if now.Sub(at) >= silentAfter && looking == nil {
				g.log().Errorf("nothing came from the server for %s; the gateway looks for it", silentAfter)
				g.setErr(fmt.Errorf("nothing came from the server for %s", silentAfter))
				old := heard
				looking = g.start(ctx, either(g.look, func(ctx context.Context) (tunnel, bool) {
					return g.find(ctx, true, 0, func() bool { return speaks(ctx, l, old) })
				}))
			}
			// A search that reached the server has a tunnel in a moment
			if silent := now.Sub(at); silent >= goneAfter && (!g.reached.Load() || silent >= goneAfter+helloLimit) {
				g.setGone(true)
				g.lan.unanswered(false)
			}
			if silent := now.Sub(at); silent >= ownAfter && (!g.reached.Load() || silent >= ownAfter+holdFor) {
				g.mu.Lock()
				g.away = true
				g.mu.Unlock()
				g.lan.divert()
			}
			if now.Sub(at) >= endAfter {
				return tunnel{}, looking, fmt.Errorf("nothing came from the server for %s", endAfter)
			}
			g.deliver() // what the tunnel had no room for
			if now.Sub(pinged) >= pingEvery {
				pinged = now
				out.put(ping(now))
			}
			if now.Sub(at) > pingEvery {
				probe(l)
			}
			if now.Sub(counted) >= 30*time.Second {
				counted = now
				b, _ := json.Marshal(g.Stats())
				out.put(sbc.Frame{Type: sbc.FrameStats, Body: b})
			}
		}
	}
}

// speaks waits a moment for a sign of life on a silent link.
func speaks(ctx context.Context, l sbc.Link, heard uint64) bool {
	end := time.NewTimer(stillThere)
	defer end.Stop()
	look := time.NewTicker(stillThere / 10)
	defer look.Stop()
	for {
		select {
		case <-ctx.Done():
			return true
		case <-l.Done():
			return false
		case <-end.C:
			return false
		case <-look.C:
			if l.Heard() != heard {
				return true
			}
		}
	}
}

func (g *Gateway) setGone(v bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.gone = v
	if !v {
		g.away = false
		g.lastErr = ""
	}
}

// ping is a frame the server sends back. It is so long that a server that has
// started anew answers the packet with "I don't know this connection" (a
// stateless reset, RFC 9000 10.3), which it does not for the smallest ones.
func ping(now time.Time) sbc.Frame {
	b := make([]byte, 32)
	binary.BigEndian.PutUint64(b, uint64(now.UnixNano()))
	return sbc.Frame{Type: sbc.FramePing, Body: b}
}

// probe asks a server that has missed a ping for a sign of life, with a datagram:
// a frame on the stream waits for QUIC's pauses between repeats, which grow. The
// server's QUIC confirms the packet, and its end drops the datagram, which
// belongs to no call.
func probe(l sbc.Link) {
	if l.Transport() == "quic" {
		go func() { _ = l.SendMedia(sbc.Datagram(0, false, make([]byte, 32))) }()
	}
}

// frames takes what the server sends until the link ends.
func (g *Gateway) frames(ctx context.Context, l sbc.Link) error {
	for {
		f, err := l.ReadFrame()
		if err != nil {
			return err
		}
		switch f.Type {
		case sbc.FrameSIP:
			flow, msg, err := sbc.ParseSIPFrame(f.Body)
			if err == nil {
				g.lan.toPhone(flow, msg)
			}
		case sbc.FrameConfig:
			if err := g.welcome(ctx, f.Body); err != nil {
				g.log().Errorf("new settings: %v", err)
			}
		case sbc.FramePong:
			if len(f.Body) >= 8 {
				sent := int64(binary.BigEndian.Uint64(f.Body))
				g.rtt.Store(time.Since(time.Unix(0, sent)).Milliseconds())
			}
		case sbc.FrameRefused:
			var r sbc.Refusal
			if json.Unmarshal(f.Body, &r) == nil {
				g.log().Errorf("the server refused a request of %s (user %q): %s", r.Flow, r.User, r.Reason)
			}
		case sbc.FrameLine:
			g.lan.own.hear(f.Body)
		case sbc.FramePing:
			g.send(sbc.Frame{Type: sbc.FramePong, Body: f.Body})
		}
	}
}

// outbox writes frames into a link, so that nobody who has one waits for a
// line that stands still.
type outbox struct {
	link   sbc.Link
	frames chan sbc.Frame
}

func (o *outbox) run() {
	for {
		select {
		case f := <-o.frames:
			if o.link.WriteFrame(f) != nil {
				return
			}
		case <-o.link.Done():
			return
		}
	}
}

// put hands a frame over; false when too many wait already.
func (o *outbox) put(f sbc.Frame) bool {
	select {
	case o.frames <- f:
		return true
	default:
		return false
	}
}

// send passes a frame into the current tunnel; false without one, or while it
// takes nothing.
func (g *Gateway) send(f sbc.Frame) bool {
	g.mu.Lock()
	o := g.out
	g.mu.Unlock()
	return o != nil && o.put(f)
}

// deliver sends the tunnel what the server is to get of the calls that wait. The
// tunnel is read under the calls' lock: what still went into one that a new one
// replaces is due again, since take asks for everything after the change.
func (g *Gateway) deliver() { g.lan.waiting.deliver(g.send, g.serverAway()) }

// takes reports whether a new call goes to the server or waits for a tunnel to
// it. A silent server does not count as away for an emergency call.
func (g *Gateway) takes(emergency bool) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.link != nil {
		return emergency || !g.gone
	}
	return time.Now().Before(g.holdUntil) && (emergency || !g.goodbye)
}

// serverAway reports whether the site's own line takes the emergency calls now:
// without a tunnel after a goodbye or the time calls wait for the next one, and
// while the server is silent for ownAfter.
func (g *Gateway) serverAway() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.link != nil {
		return g.away
	}
	return g.goodbye || !time.Now().Before(g.holdUntil)
}

// probeQUIC tries QUIC from time to time while the tunnel is a WebSocket, and
// moves to it when no call is up.
func (g *Gateway) probeQUIC(ctx context.Context) (tunnel, bool) {
	g.mu.Lock()
	port := g.state.TunnelPort
	g.mu.Unlock()
	if port == 0 {
		return tunnel{}, false
	}
	for wait := quicProbe; sleep(ctx, jitter(wait)); wait = min(wait*2, quicRetry) {
		l, err := g.dialQUIC(ctx, g.server(), port)
		if err != nil {
			continue
		}
		if g.busy() {
			// It answers: the move waits for the end of the call
			l.Close("")
			for g.busy() {
				if !sleep(ctx, quicProbe) {
					return tunnel{}, false
				}
			}
			if l, err = g.dialQUIC(ctx, g.server(), port); err != nil {
				continue
			}
		}
		if t, err := hello(ctx, l, g.hello()); err == nil {
			return t, true
		}
		l.Close("")
	}
	return tunnel{}, false
}

func (g *Gateway) busy() bool {
	m := g.lan.mediaNow()
	return m != nil && m.Busy()
}
