package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// A dial Asterisk did not answer in time says nothing about the phone it was for:
// Asterisk stood still, and somebody waits for that phone. So the leg waits and the
// dial is tried again, for dialAgainFor at most, before the application hears that
// the phone cannot be reached (#2995). Each try has a channel of its own; the one
// before is hung up should Asterisk still make it (ari.Client.Originate). An
// emergency call never waits: it goes to its next line at once.

const (
	// dialAgainWait is the pause before each try.
	dialAgainWait = time.Second
	// dialAgainFor is how long after the first try the last one begins.
	dialAgainFor = 30 * time.Second
)

// errHungUp says that a leg was hung up before Asterisk answered its dial.
var errHungUp = errors.New("engine: hung up before Asterisk answered")

// unanswered reports whether a request failed because Asterisk gave no answer:
// it was not refused, and may still be carried out.
func unanswered(err error) bool {
	var a *asterisk.Error
	if errors.As(err, &a) && a.Status != 0 {
		return false
	}
	return errors.Is(err, asterisk.ErrUnavailable) || errors.Is(err, context.DeadlineExceeded)
}

// place sends the dial of a leg to Asterisk beside the loop (soon). Its answer is here in a
// moment and returned, as if the loop had asked. Without one the leg waits (out): it is not
// made yet, its events wait too, and dialled goes on with the answer. until is how long a dial
// that gets none is tried again then.
func (c *Call) place(l *Leg, req asterisk.OriginateRequest, until time.Time) (out bool, err error) {
	if c.e.soon(func(ctx context.Context, p asterisk.Port) error {
		_, err := p.Originate(ctx, req)
		return err
	}, func(e error, late bool) {
		if e != nil {
			c.Logger().Warn("Asterisk command failed", "op", "originate", "err", e)
		}
		if late {
			c.dialled(l, req, until, e)
			return
		}
		err = e
	}) {
		return false, err
	}
	c.held++
	l.unmade, l.asking = true, true
	return true, nil
}

// notDialled ends a leg Asterisk made no channel for.
func (c *Call) notDialled(l *Leg) {
	l.Result = LegUnavailable
	l.gone(c.e.now())
	l.Destroyed = true
	c.syncLeg(l)
}

// dialAgain has a leg wait for its next try. The call's ring time begins once no
// dial waits any more (AfterDials).
func (c *Call) dialAgain(l *Leg, req asterisk.OriginateRequest) {
	c.held++
	l.unmade = true
	req.ID = c.renameLeg(l)
	c.Logger().Warn("Asterisk did not answer a dial in time; it is tried again", "device", l.Device.ID)
	until := c.e.now().Add(dialAgainFor)
	c.e.after(dialAgainWait, func() { c.tryDial(l, req, until) })
}

// dialBeside dials a leg without the loop waiting for Asterisk at all, not even
// for the first try (CallRequest.Notice).
func (c *Call) dialBeside(l *Leg, req asterisk.OriginateRequest) {
	c.held++
	l.unmade = true
	c.tryDial(l, req, c.e.now().Add(dialAgainFor))
}

// reachable asks whether a device can be dialled, as endpointState does, beside
// the loop. waits says that it may have a contact Asterisk has not checked yet
// (waitsForQualify).
func reachable(ctx context.Context, p asterisk.Port, resource string, waits bool) error {
	ep, err := p.Endpoint(ctx, "PJSIP", resource)
	if errors.Is(err, asterisk.ErrNotFound) || err == nil && ep.State == asterisk.EndpointOffline && !waits {
		return ErrNotRegistered
	}
	return nil // any other error: the dial decides
}

// renameLeg gives a leg the name of its next channel. Asterisk may still make the
// one before, whose events and end are not the leg's any more.
func (c *Call) renameLeg(l *Leg) asterisk.ChannelID {
	c.seq++
	delete(c.e.legs, l.Channel)
	l.Channel = asterisk.ChannelID(fmt.Sprintf("%s-%d", c.ID, c.seq))
	c.e.legs[l.Channel] = l
	c.syncLeg(l)
	return l.Channel
}

// tryDial asks Asterisk beside the loop, so no other call waits for the answer.
func (c *Call) tryDial(l *Leg, req asterisk.OriginateRequest, until time.Time) {
	e := c.e
	if c.ended || l.Gone {
		c.dialWent()
		return
	}
	l.asking = true
	port, parent, timeout := e.port, e.runCtx, e.cfg.CommandTimeout
	answer := e.later(func(handle func()) { handle() })
	ask, resource, waits := c.notice, l.Device.Resource(), e.waitsForQualify(l.Device.Resource())
	go func() {
		ctx, cancel := context.WithTimeout(parent, timeout)
		var err error
		if ask {
			err = reachable(ctx, port, resource, waits)
		}
		if err == nil {
			_, err = port.Originate(ctx, req)
		}
		cancel()
		answer(func() { c.dialled(l, req, until, err) })
	}()
}

// dialled takes the answer to a try.
func (c *Call) dialled(l *Leg, req asterisk.OriginateRequest, until time.Time, err error) {
	over, early := c.ended || l.Gone, l.early
	l.asking, l.early = false, nil
	switch {
	case err == nil && over:
		c.dialWent()
		c.e.lateChannel(req.ID, "leg")
		if l.answered != nil && !c.ended {
			l.answered(errHungUp)
		}
	case err == nil:
		l.unmade = false
		c.dialWent()
		if l.word != nil {
			// The provider's time to say something begins now
			c.e.cancel(l.word)
			c.LeaveSilent(l, l.rest)
		}
		if answered := l.answered; answered != nil {
			l.answered = nil
			answered(nil)
		}
		for _, ev := range early {
			c.e.dispatch(l, ev)
		}
	case !over && unanswered(err) && c.e.now().Before(until):
		req.ID = c.renameLeg(l)
		c.e.after(dialAgainWait, func() { c.tryDial(l, req, until) })
	case !over && l.instead != nil && !unanswered(err):
		req, l.instead = l.instead(), nil
		req.ID = c.renameLeg(l)
		c.tryDial(l, req, until)
	default:
		c.dialWent()
		if over {
			if l.answered != nil && !c.ended {
				l.answered(err)
			}
			return
		}
		if answered := l.answered; answered != nil {
			l.answered = nil
			c.notDialled(l)
			answered(err)
			break
		}
		cause := asterisk.CauseSubscriberAbsent
		switch {
		case l.Trunk != "":
			cause = asterisk.CauseCongestion // the next line has its turn
			c.Logger().Warn("Asterisk did not make a channel on a line", "trunk", l.Trunk, "err", err)
		case !errors.Is(err, ErrNotRegistered):
			c.Logger().Warn("Asterisk did not make a channel; its phone counts as out of reach", "device", l.Device.ID, "err", err)
		}
		l.Result = LegUnavailable
		c.e.dispatch(l, asterisk.ChannelDestroyed{At: asterisk.At{At: c.e.now()}, Channel: asterisk.Channel{ID: l.Channel}, Cause: cause})
	}
	if c.dirty && !c.ended {
		c.save()
	}
}

// noChannelSince reports whether Asterisk made no channel for any leg the call
// dialled since it had n, and there is one.
func (c *Call) noChannelSince(n int) bool {
	legs := c.legs[min(n, len(c.legs)):]
	return len(legs) > 0 && !slices.ContainsFunc(legs, func(l *Leg) bool { return !l.unmade })
}
