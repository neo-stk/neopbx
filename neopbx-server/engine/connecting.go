package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// connecting is the application of a call somebody answered while Asterisk gave
// no answer to one of the requests that connect the two (Connect). It may have
// carried the request out, so what is there is looked at and only what is missing
// is asked for, beside the loop, for connectFor at most: until then nobody is hung
// up (#3015).
//
// The adoption snapshot from before the answer stays meanwhile: a server that
// starts finds a leg that is up in a call that rings, and connects it.
type connecting struct {
	leg *Leg
	// stopTone: the ringing tone of an emergency call stops once it is connected.
	stopTone bool
	until    time.Time
	// then runs once the two are connected (whenConnected).
	then []func()
}

// connectFor is how long after the answer the last try to connect the two begins.
const connectFor = 30 * time.Second

func (*connecting) Name() string { return "connecting" }

// KeepsBridgeMusic: a try stops it (BridgeMusicKeeper).
func (*connecting) KeepsBridgeMusic() bool { return true }

func (*connecting) Enter(*Call) {}

// Event ends the call when one of the two hangs up: it was answered, as when
// they do so in the moment of the answer.
func (a *connecting) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if leg == a.leg && c.lineCut(leg, ev) {
		return
	}
	if leg != nil && leg.Gone && (leg == a.leg || leg == c.caller) {
		c.endAnswered(a.leg, leg)
	}
}

// leftTimer ends a call as failed when one of the two left the application and did not
// hang up (notConnected).
const leftTimer = "left"

func (*connecting) Timer(c *Call, name string) {
	if name == leftTimer {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
	}
}

// Leave does nothing: the end of the call and a fax, the only ways out before the
// two are connected, hang up whoever answered.
func (*connecting) Leave(*Call) {}

// connecting reports whether somebody answered the call and Asterisk has not
// connected them yet.
func (c *Call) connecting() bool {
	_, ok := c.app.(*connecting)
	return ok
}

// whenConnected runs fn once the two that Connect connects are: now, unless
// Asterisk has not answered yet. It does not run when the call ends before.
func (c *Call) whenConnected(fn func()) {
	if a, ok := c.app.(*connecting); ok {
		a.then = append(a.then, fn)
	} else if !c.ended {
		fn()
	}
}

// endAnswered ends a call whose one party hung up as the other had just answered.
func (c *Call) endAnswered(leg, gone *Leg) {
	by := EndedByCallee
	if gone == c.caller {
		by = EndedByCaller
	}
	c.markAnswered(leg, c.e.now())
	c.End(OutcomeAnswered, by, asterisk.CauseNormal)
}

// connectAgain goes on with a connection Asterisk did not answer about.
func (c *Call) connectAgain(leg *Leg, stopTone bool) {
	c.Logger().Warn("Asterisk did not answer in time as a call was answered; the two are still being connected")
	a := &connecting{leg: leg, stopTone: stopTone, until: c.e.now().Add(connectFor)}
	c.app = a
	a.try(c)
}

// seat is a leg's place in the call's bridge.
type seat struct {
	leg *Leg
	ch  asterisk.ChannelID
	// absorb keeps its tones out of the bridge; again: it sits there with the
	// other setting, and Asterisk decides about that as it enters.
	absorb, again bool
}

// try asks Asterisk once for all that is missing.
func (a *connecting) try(c *Call) {
	id := asterisk.BridgeID(c.ID)
	if c.bridgeAlive {
		id = c.bridge
	}
	req := c.bridgeRequest(id, false)
	music, caller, upAlready := c.bridgeAlive, c.caller, c.caller.State == LegUp
	name := c.ownName(a.leg)
	quiet := c.exposedIn(id)
	_, door := c.e.door(a.leg.Device.ExtensionID)
	var others []seat // sit there already
	for _, l := range c.legs {
		if l != a.leg && l != caller && !l.Gone && l.bridge != "" && l.bridge == id {
			absorb := door || c.deafDoor(l)
			others = append(others, seat{leg: l, ch: l.Channel, absorb: absorb, again: absorb != l.absorbed})
		}
	}
	answered := seat{leg: a.leg, ch: a.leg.Channel, absorb: c.deafDoor(a.leg), again: a.leg.bridge == id && a.leg.absorbed != c.deafDoor(a.leg)}
	calling := seat{leg: caller, ch: caller.Channel, absorb: c.deafDoor(caller), again: caller.bridge == id && caller.absorbed != c.deafDoor(caller)}

	// What the requests below write is read once their answer is in the loop
	made, created, up := false, false, false
	var seated []seat
	c.e.beside(func(ctx context.Context, p asterisk.Port) error {
		br, err := p.Bridge(ctx, id)
		if errors.Is(err, asterisk.ErrNotFound) {
			if br, err = p.CreateBridge(ctx, req); errors.Is(err, asterisk.ErrConflict) {
				err = nil // the first request, a moment ago
			}
			created = err == nil
		}
		if err != nil {
			return err
		}
		made = true
		put := func(s seat) error {
			in := slices.Contains(br.Channels, s.ch)
			if in && s.again {
				if err := p.RemoveFromBridge(ctx, id, s.ch); err != nil && !errors.Is(err, asterisk.ErrInvalidState) {
					return err
				}
				in = false
			}
			if !in {
				if err := p.AddToBridge(ctx, id, s.ch, asterisk.BridgeOptions{AbsorbDTMF: s.absorb, KeepNames: quiet}); err != nil {
					return err
				}
			}
			seated = append(seated, s)
			return nil
		}
		if music {
			if err := p.StopBridgeMOH(ctx, id); unanswered(err) {
				return err
			}
		}
		if name != "" {
			if err := p.SetVariable(ctx, answered.ch, "CALLERID(all)", name); unanswered(err) {
				return err
			}
		}
		for _, s := range append(others, answered) {
			if err := put(s); err != nil {
				return err
			}
		}
		if !upAlready {
			if err := p.Answer(ctx, calling.ch); err != nil {
				return err
			}
			up = true
		}
		return put(calling)
	}, func(err error) {
		if c.ended {
			if created || unanswered(err) {
				// The clean-up came before what was asked for
				c.e.lateBridge(id)
			}
			return
		}
		if made && !c.bridgeAlive {
			c.bridgeMade(id)
		}
		if c.app != Application(a) {
			return
		}
		for _, s := range seated {
			s.leg.bridge, s.leg.absorbed = id, s.absorb
		}
		if up {
			c.caller.up(c.e.now())
			c.syncLeg(c.caller)
		}
		switch {
		case err == nil:
			c.Logger().Info("a call was connected once Asterisk answered")
			c.connected(a.leg, a.stopTone)
			if !c.ended {
				for _, fn := range a.then {
					fn()
				}
			}
		case unanswered(err) && c.e.now().Before(a.until):
			c.keepForAdoption()
			c.e.after(dialAgainWait, func() {
				if !c.ended && c.app == Application(a) {
					a.try(c)
				}
			})
		default:
			c.notConnected(a.leg, err)
		}
	})
}

// exposedIn reports whether Asterisk has the number of somebody who hides it, in
// the call or its bridge (seatedQuietly).
func (c *Call) exposedIn(bridge asterisk.BridgeID) bool {
	for _, l := range c.e.legs {
		if l.exposed && !l.Gone && (l.call == c || l.bridge != "" && l.bridge == bridge) {
			return true
		}
	}
	return false
}
