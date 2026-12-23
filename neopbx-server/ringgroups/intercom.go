package ringgroups

import (
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// intercomApp calls one extension over intercom: its registered devices
// that are not in a call get the auto-answer headers of their vendor, and
// the first that answers talks with the caller both ways. The server's
// intercom scope says who may call whom: nobody (off), callers of the
// same department, or every extension. Calls from outside never reach
// intercom. An extension in an emergency call is never reached: the
// caller hears busy.
type intercomApp struct {
	rt     *Runtime
	target engine.Extension
	scope  string

	legs   []*engine.Leg
	winner *engine.Leg
}

func (a *intercomApp) Name() string { return "intercom" }

// KeepsBridgeMusic: the caller waits here with the music (BridgeMusicKeeper).
func (a *intercomApp) KeepsBridgeMusic() bool { return true }

func (a *intercomApp) allowed(c *engine.Call) bool {
	from := c.From().ExtensionID
	switch {
	case from == "" || a.scope == IntercomOff:
		return false
	case a.scope == IntercomEveryone:
		// In multi-company mode everyone means everyone of the
		// target's company.
		return c.MayReach(engine.Ref{Kind: engine.DestinationExtension, ID: a.target.ID})
	}
	ctx, cancel := quick()
	defer cancel()
	u, err := c.Directory().Extension(ctx, from)
	return err == nil && u.DepartmentID == a.target.DepartmentID
}

func (a *intercomApp) Enter(c *engine.Call) {
	c.NameCallee(a.target.Name)
	if c.From().ExtensionID == a.target.ID {
		c.End(engine.OutcomeSelfCall, engine.EndedBySystem, asterisk.CauseBusy)
		return
	}
	if !a.allowed(c) {
		a.live(c, "refused")
		c.End(engine.OutcomeBarred, engine.EndedBySystem, asterisk.CauseRejected)
		return
	}
	if c.ExtensionInEmergencyCall(a.target.ID) {
		a.live(c, "busy")
		c.End(engine.OutcomeBusy, engine.EndedBySystem, asterisk.CauseBusy)
		return
	}
	_, online, err := devicesOf(c, a.target.ID, c.Directory().Devices)
	if err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	busy := false
	for _, dev := range online {
		if c.DeviceInCall(dev.ID) {
			busy = true
			continue
		}
		leg, err := c.DialWith(dev, a.rt.intercomWait(), AutoAnswerVariables(a.rt.vendor(dev.ID)))
		if err == nil {
			a.legs = append(a.legs, leg)
		}
	}
	if len(a.legs) == 0 {
		if busy {
			a.live(c, "busy")
			c.GiveUp(engine.OutcomeBusy, asterisk.CauseBusy)
			return
		}
		a.live(c, "unavailable")
		c.GiveUp(engine.OutcomeUnavailable, asterisk.CauseSubscriberAbsent)
		return
	}
	ringCaller(c)
	c.SetRinging(a.target.ID)
	c.After("answer", a.rt.intercomWait())
	a.live(c, "dialling")
}

func (a *intercomApp) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	if leg == c.Caller() {
		if leg.Gone {
			c.End(engine.OutcomeCancelled, engine.EndedByCaller, asterisk.CauseNormal)
		}
		return
	}
	if leg == nil || !slices.Contains(a.legs, leg) {
		return
	}
	if leg.State == engine.LegUp && !leg.Gone && a.winner == nil {
		a.winner = leg
		a.live(c, "answered")
		c.Connect(leg)
		return
	}
	if !leg.Gone && leg.DialStatus.Final() && leg.DialStatus != asterisk.DialAnswer {
		c.Hangup(leg, asterisk.CauseNormal, "")
	}
	for _, l := range a.legs {
		if !l.Gone {
			return
		}
	}
	c.GiveUp(engine.OutcomeNoAnswer, asterisk.CauseNoAnswer)
}

func (a *intercomApp) Timer(c *engine.Call, name string) {
	if name == "answer" {
		for _, l := range a.legs {
			c.Hangup(l, asterisk.CauseNormal, engine.LegNoAnswer)
		}
		c.GiveUp(engine.OutcomeNoAnswer, asterisk.CauseNoAnswer)
	}
}

func (a *intercomApp) Leave(c *engine.Call) {
	c.StopRingingCaller()
	for _, l := range a.legs {
		if l == a.winner || l.Gone {
			continue
		}
		if a.winner != nil {
			c.Hangup(l, asterisk.CauseAnsweredElsewhere, engine.LegAnsweredElsewhere)
		} else {
			c.Hangup(l, asterisk.CauseNormal, engine.LegCancelled)
		}
	}
}

func (a *intercomApp) live(c *engine.Call, state string) {
	a.rt.publish(EventIntercomCall, map[string]string{"extension_id": a.target.ID, "call_id": c.ID, "state": state})
}
