package queues

import (
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// service is a call of the queue an agent took. It ends for the agent with the
// call, or before it when they hand the call on and it goes on without them.
type service struct {
	queueID string
	ext     string
	call    *engine.Call
	// left is when the agent last handed the call on; zero while they did not.
	left time.Time
	// away is set while the call goes on without them.
	away bool
}

// serve follows a call an agent took until it ends.
func (m *Manager) serve(s *service) {
	m.serves = append(m.serves, s)
	s.call.OnEnd(func(*engine.Call) {
		m.serves = slices.DeleteFunc(m.serves, func(o *service) bool { return o == s })
		m.settle(s)
	})
}

// settle counts the agent's talk time on a call that ended or that they
// handed on, and starts their wrap-up. A call they handed on counts again
// only when it came back to them, with the time since.
func (m *Manager) settle(s *service) {
	rec := s.call.Record()
	now := m.eng.Now()
	if rec.EndedAt.IsZero() {
		rec.EndedAt = now
	}
	if s.left.IsZero() {
		s.left = now
		m.talkEnded(s.queueID, s.ext, rec.TalkDuration(), false)
		return
	}
	var talk time.Duration
	for _, l := range s.call.Legs() {
		if !l.Of(s.ext) || l.AnsweredAt.IsZero() || l.AnsweredAt.Before(s.left) {
			continue
		}
		end := l.EndedAt
		if end.IsZero() {
			end = rec.EndedAt
		}
		talk += end.Sub(l.AnsweredAt)
	}
	s.left = now
	if talk > 0 {
		m.talkEnded(s.queueID, s.ext, talk, true)
	}
}

// legsChanged is the engine's OnLegsChange: an agent who has no leg any more on
// the call they took, while it goes on, handed it on, and their part of it
// ends, also while they are on another call.
func (m *Manager) legsChanged() {
	for _, s := range slices.Clone(m.serves) {
		if s.call.Ended() {
			continue
		}
		away := !s.call.Has(s.ext)
		if away && !s.away {
			m.settle(s)
		}
		s.away = away
	}
	for _, cl := range slices.Clone(m.waiting) {
		if cl.callback != nil && cl.callback.placing != nil {
			m.callbackHandedOn(cl, cl.callback.agent)
		}
	}
}

// busyChanged is the engine's OnBusyChange: extensions became busy or free,
// and busy is who is busy now. The callers who wait are offered again only
// when an agent who could take one of them is free.
func (m *Manager) busyChanged(exts []string, busy map[string]bool) {
	freed := false
	for _, ext := range exts {
		freed = freed || !busy[ext] && m.wanted(ext)
	}
	m.republishFor(exts, busy)
	if freed {
		m.dispatch()
	}
}

// callbackHandedOn settles a callback whose caller answered and whom the
// agent handed on: it is done, and the agent is free.
func (m *Manager) callbackHandedOn(cl *caller, ext string) {
	c := cl.callback.placing
	if c == nil || c.Ended() || c.Has(ext) || c.Record().AnsweredAt.IsZero() {
		return
	}
	rec := c.Record()
	rec.EndedAt = m.eng.Now()
	s := &service{queueID: cl.q.cfg.ID, ext: ext, call: c, left: rec.EndedAt, away: true}
	m.callbackEnded(cl, ext, rec)
	m.serve(s)
}

// wanted reports whether somebody waits in a queue the extension is logged
// in to, and it has no offer.
func (m *Manager) wanted(ext string) bool {
	if a := m.agents[ext]; a == nil || a.offer != nil {
		return false
	}
	for _, cl := range m.waiting {
		if mb := cl.q.byExt[ext]; mb != nil && mb.loggedIn {
			return true
		}
	}
	return false
}
