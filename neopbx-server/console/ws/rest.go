package ws

import (
	"net/http"
	"time"
)

// A phone app without push stays connected to ring, and every message on its
// sockets wakes a sleeping phone. While the app says that it rests (Rest), its
// sockets are pinged only together with Asterisk's check of the phone (Checked),
// once a minute, in place of every PingInterval (#3235). That check has to stay:
// it finds a line that is gone.

// pause is how long a socket goes without a ping: at rest longer than between two
// of Asterisk's checks (a minute), so that it pings by itself only when they stay
// away.
func pause(interval time.Duration, resting bool) time.Duration {
	if resting {
		return interval * 5 / 2
	}
	return interval
}

// proxied reports whether a proxy passed the request on. Many close a connection
// on which nothing came for a minute, so sockets behind one keep their pings.
func proxied(r *http.Request) bool {
	for _, name := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Proto", "X-Real-IP", "Via"} {
		if r.Header.Get(name) != "" {
			return true
		}
	}
	return false
}

// Rest says that the phone app of this socket rests, or no longer does. It holds
// for all sockets of the app's session, also ones that open meanwhile, until the
// app says otherwise, on this socket or a newer one, or the last socket that said
// it ends.
func (c *Conn) Rest(on bool) {
	if c.session == "" {
		return
	}
	c.reg.mu.Lock()
	defer c.reg.mu.Unlock()
	c.restLocked(on)
}

func (c *Conn) restLocked(on bool) {
	g := c.reg
	was := g.resting[c.session] != nil
	if on {
		g.resting[c.session] = c
	} else {
		delete(g.resting, c.session)
	}
	if on == was {
		return
	}
	for other := range g.sessions[c.session] {
		other.turn(on)
	}
}

// Resting reports whether the phone app of this socket rests.
func (c *Conn) Resting() bool { return c.resting.Load() }

func (c *Conn) turn(on bool) {
	c.resting.Store(on)
	select {
	case c.turned <- struct{}{}:
	default:
	}
}

// Checked says that Asterisk checks the phone now: its app's resting sockets are
// pinged in the same moment.
func (c *Conn) Checked() {
	if !c.resting.Load() {
		return
	}
	c.reg.mu.Lock()
	defer c.reg.mu.Unlock()
	for other := range c.reg.sessions[c.session] {
		select {
		case other.checked <- struct{}{}:
		default:
		}
	}
}

// join puts a socket with the others of its app's session.
func (g *Registry) join(session string, conn *Conn) {
	g.mu.Lock()
	defer g.mu.Unlock()
	conn.reg, conn.session = g, session
	if g.sessions[session] == nil {
		g.sessions[session] = map[*Conn]struct{}{}
	}
	g.sessions[session][conn] = struct{}{}
	if g.resting[session] != nil {
		conn.turn(true)
	}
}

func (g *Registry) leave(conn *Conn) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.resting[conn.session] == conn {
		conn.restLocked(false)
	}
	delete(g.sessions[conn.session], conn)
	if len(g.sessions[conn.session]) == 0 {
		delete(g.sessions, conn.session)
	}
}
