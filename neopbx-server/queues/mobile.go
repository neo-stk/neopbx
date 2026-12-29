package queues

import (
	"errors"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// mobileOffer is the outside leg of an offer to an agent's mobile (#313).
// It rings with the agent's devices, or alone where their status keeps the
// only one asleep (alone), and ends with the offer. When the mobile
// answers, the agent hears which queue calls and takes the call with
// mobileKey within mobileConfirm; until then the caller hears nothing of
// it, and a mobile mailbox that answers takes nothing.
type mobileOffer struct {
	d          engine.Decision
	next       int
	leg        *engine.Leg
	confirming bool
	playback   asterisk.PlaybackID
	// alone is set when no device of the agent rings with the mobile (their
	// status keeps their sleeping phone app out of calls): the offer ends
	// with the mobile. until is when the offer's ring time is over: before
	// that the agent gets no other offer, so a mobile that is busy or
	// declines is not dialled again and again.
	alone bool
	until time.Time
}

const (
	mobileTimer   = "mobile:"
	mobileKey     = "1"
	mobileConfirm = 10 * time.Second
	// mobileTone is what the mobile hears when the announcement cannot
	// play (no sound pack has it).
	mobileTone = "tone:!1075/1000"
)

// ringMobile dials the agent's mobile for an offer, when the queue rings
// mobiles and the agent's status rings theirs. It reports whether the
// mobile was dialled. alone says that no device rings with it.
func (m *Manager) ringMobile(cl *caller, ext string, alone bool) bool {
	if !cl.q.cfg.RingMobiles || m.opts.Mobile == nil {
		return false
	}
	d, ok := m.opts.Mobile(cl.call, ext)
	if !ok {
		return false
	}
	mo := &mobileOffer{d: d, alone: alone, until: m.eng.Now().Add(cl.q.cfg.Ring)}
	if !m.dialMobile(cl.call, mo) {
		if alone {
			// A call limit or no line: not asked again before the offer's
			// time is over
			m.holdBack(ext, mo.until)
		}
		return false
	}
	cl.mobiles[ext] = mo
	return true
}

// mobileEnded ends the offer of an agent whose mobile rang alone and will
// not take the call, and gives them no other before its ring time is over.
func (m *Manager) mobileEnded(cl *caller, ext string, mo *mobileOffer, result engine.LegResult) {
	if !mo.alone || cl.ringers[ext] == nil {
		return
	}
	m.holdBack(ext, mo.until)
	m.offerEnded(cl, ext, result)
}

// dialMobile dials the next usable trunk of the mobile's decision.
func (m *Manager) dialMobile(c *engine.Call, mo *mobileOffer) bool {
	mo.d.Trunks = c.Servers(mo.d.Trunks)
	for mo.next < len(mo.d.Trunks) {
		choice := mo.d.Trunks[mo.next]
		mo.next++
		if choice.Skipped != "" || c.LineUnusable(choice) != "" {
			continue
		}
		leg, err := c.DialTrunk(choice, false)
		if errors.Is(err, engine.ErrLimited) {
			// The call limits hold for the mobile too: the devices ring
			// without it
			return false
		}
		if err != nil {
			continue
		}
		mo.leg = leg
		c.LeaveSilent(leg, mo.d.Trunks[mo.next:])
		return true
	}
	return false
}

// dropMobile ends the mobile leg of the agent's offer, if it has one.
func (m *Manager) dropMobile(c *engine.Call, cl *caller, ext string, result engine.LegResult) {
	mo := cl.mobiles[ext]
	if mo == nil {
		return
	}
	delete(cl.mobiles, ext)
	if c == nil {
		return
	}
	c.Cancel(mobileTimer + ext)
	stopPrompt(c, mo.playback)
	if mo.leg != nil && !mo.leg.Gone {
		c.Hangup(mo.leg, asterisk.CauseNormal, result)
	}
}

// dropMobiles ends every mobile leg of the caller's offers.
func (m *Manager) dropMobiles(c *engine.Call, cl *caller, result engine.LegResult) {
	for ext := range cl.mobiles {
		m.dropMobile(c, cl, ext, result)
	}
}

// mobileOf finds the offer whose mobile leg leg is.
func (cl *caller) mobileOf(leg *engine.Leg) (string, *mobileOffer) {
	for ext, mo := range cl.mobiles {
		if mo.leg == leg {
			return ext, mo
		}
	}
	return "", nil
}

// mobileEvent follows a mobile leg: a leg that fails before it answers
// tries the next trunk; one that answers hears the announcement and takes
// the call with the key.
func (a *waitApp) mobileEvent(c *engine.Call, ext string, mo *mobileOffer, leg *engine.Leg, ev asterisk.Event) {
	m, cl := a.m, a.cl
	if leg.Gone {
		mo.leg = nil
		if again, ok := c.DialOwnNumber(leg); ok {
			mo.leg = again
			return
		}
		if leg.State != engine.LegUp && leg.Failover() && m.dialMobile(c, mo) {
			return
		}
		delete(cl.mobiles, ext)
		c.Cancel(mobileTimer + ext)
		result := leg.Result
		if leg.State == engine.LegUp {
			// It answered and hung up without the key
			result = engine.LegNoAnswer
		}
		m.mobileEnded(cl, ext, mo, result)
		return
	}
	if leg.State != engine.LegUp {
		if leg.DialStatus.Final() && leg.DialStatus != asterisk.DialAnswer {
			c.Hangup(leg, asterisk.CauseNormal, "")
		}
		return
	}
	if !mo.confirming {
		mo.confirming = true
		id, err := m.opts.Announcer.Play(c, leg, cl.q.cfg.Language,
			cl.q.cfg.says(Prompt{ID: PromptMobileOffer, Vars: map[string]int64{"queue": queueNumber(cl.q.cfg.Number)}, Key: mobileKey}))
		if err != nil {
			id, _ = c.Play(leg, mobileTone)
		}
		mo.playback = id
		c.After(mobileTimer+ext, mobileConfirm)
		return
	}
	d, ok := ev.(asterisk.ChannelDTMF)
	if !ok || d.Digit != mobileKey {
		return
	}
	// The agent takes the call on the mobile: the devices stop as answered
	// elsewhere
	delete(cl.mobiles, ext)
	c.Cancel(mobileTimer + ext)
	stopPrompt(c, mo.playback)
	if r := cl.ringers[ext]; r != nil {
		r.Stop(c, leg, asterisk.CauseAnsweredElsewhere, engine.LegAnsweredElsewhere)
		delete(cl.ringers, ext)
	}
	c.Cancel(offerTimer + ext)
	if ag := m.agents[ext]; ag != nil && ag.offer == cl {
		ag.offer = nil
	}
	m.answered(cl, ext, leg)
}

// queueNumber is the queue's number as the announcement says it.
func queueNumber(number string) int64 {
	n, _ := strconv.ParseInt(number, 10, 64)
	return n
}
