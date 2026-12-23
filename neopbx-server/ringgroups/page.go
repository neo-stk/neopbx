package ringgroups

import (
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// mayPage reports whether the caller may page the group. A caller from
// outside (no extension) may page only a group open to everyone.
func mayPage(c *engine.Call, g PagingGroup) bool {
	from := c.From()
	switch g.Senders {
	case SendersEveryone:
		// In multi-company mode everyone means everyone of the group's
		// company, and callers from outside on its own DIDs.
		return c.MayReach(engine.Ref{Kind: KindPagingGroup, ID: idText(g.ID)})
	case SendersListed:
		return from.ExtensionID != "" && slices.ContainsFunc(g.SenderList, func(m Member) bool { return idText(m.ExtensionID) == from.ExtensionID })
	}
	if from.ExtensionID == "" {
		return false
	}
	ctx, cancel := quick()
	defer cancel()
	u, err := c.Directory().Extension(ctx, from.ExtensionID)
	return err == nil && u.DepartmentID == idText(g.DepartmentID)
}

// pageApp pages a paging group: it dials every registered device of every
// member with the auto-answer headers of the device's vendor, and puts
// each device that answers into the call's bridge listen-only, so the
// caller's voice goes one way to all of them. A device in a call is left
// out unless the group includes busy devices; a member in an emergency
// call is never paged. The page ends when the caller hangs up, when every
// paged device hung up, or after the group's longest page.
type pageApp struct {
	rt *Runtime
	g  PagingGroup

	legs     []*engine.Leg
	joined   map[*engine.Leg]bool
	answered int
	started  bool
}

func (p *pageApp) Name() string { return "page" }

func (p *pageApp) Enter(c *engine.Call) {
	c.NameCallee(p.g.Name)
	if !mayPage(c, p.g) {
		p.live(c, "refused")
		c.End(engine.OutcomeBarred, engine.EndedBySystem, asterisk.CauseRejected)
		return
	}
	caller := c.From().ExtensionID
	wait := p.rt.pageAnswer()
	for _, m := range p.g.Members {
		id := idText(m.ExtensionID)
		if id == caller || c.ExtensionInEmergencyCall(id) || !c.MayReach(engine.Ref{Kind: engine.DestinationExtension, ID: id}) {
			continue
		}
		_, online, err := devicesOf(c, id, c.Directory().Devices)
		if err != nil {
			c.Logger().Error("could not list a member's devices", "extension", id, "err", err)
			continue
		}
		for _, dev := range online {
			if !p.g.IncludeBusy && c.DeviceInCall(dev.ID) {
				continue
			}
			leg, err := c.DialWith(dev, wait, AutoAnswerVariables(p.rt.vendor(dev.ID)))
			if err == nil {
				p.legs = append(p.legs, leg)
			}
		}
	}
	if len(p.legs) == 0 {
		p.live(c, "unavailable")
		c.End(engine.OutcomeUnavailable, engine.EndedBySystem, asterisk.CauseSubscriberAbsent)
		return
	}
	ringCaller(c)
	c.SetRinging("")
	c.After("answer", wait)
	p.live(c, "dialling")
}

func (p *pageApp) owns(l *engine.Leg) bool { return slices.Contains(p.legs, l) }

func (p *pageApp) alive() int {
	n := 0
	for _, l := range p.legs {
		if !l.Gone {
			n++
		}
	}
	return n
}

func (p *pageApp) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	if leg == c.Caller() {
		if leg.Gone {
			p.end(c, engine.EndedByCaller)
		}
		return
	}
	if leg == nil || !p.owns(leg) {
		return
	}
	if leg.State == engine.LegUp && !leg.Gone && !p.joined[leg] {
		p.join(c, leg)
		return
	}
	if !leg.Gone && leg.DialStatus.Final() && leg.DialStatus != asterisk.DialAnswer {
		c.Hangup(leg, asterisk.CauseNormal, "")
	}
	if leg.Gone && p.alive() == 0 {
		if p.started {
			p.end(c, engine.EndedByCallee)
			return
		}
		p.live(c, "no_answer")
		c.End(engine.OutcomeNoAnswer, engine.EndedBySystem, asterisk.CauseNoAnswer)
	}
}

// join puts a device that answered into the page.
func (p *pageApp) join(c *engine.Call, leg *engine.Leg) {
	if p.joined == nil {
		p.joined = map[*engine.Leg]bool{}
	}
	p.joined[leg] = true
	if !p.started {
		// A caller who is up already heard the ringing tone inside the
		// call: it stops before the page starts (#2588)
		c.StopRingingCaller()
		if err := c.Join(c.Caller(), false); err != nil {
			c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
			return
		}
		p.started = true
		c.MarkAnswered(leg, segmentPage)
		// The journal names the paging group the call went through (#317)
		c.SetSegmentTarget(engine.Ref{Kind: engine.DestinationKind(KindPagingGroup), ID: idText(p.g.ID)}, "")
		if p.g.MaxSeconds > 0 {
			c.After("max", time.Duration(p.g.MaxSeconds)*time.Second)
		}
	}
	if err := c.Join(leg, true); err != nil {
		c.Hangup(leg, asterisk.CauseFailure, engine.LegFailed)
		return
	}
	p.answered++
}

func (p *pageApp) end(c *engine.Call, by engine.EndedBy) {
	if p.started {
		p.live(c, "ended")
		c.End(engine.OutcomeAnswered, by, asterisk.CauseNormal)
		return
	}
	p.live(c, "cancelled")
	c.End(engine.OutcomeCancelled, by, asterisk.CauseNormal)
}

func (p *pageApp) Timer(c *engine.Call, name string) {
	switch name {
	case "answer":
		// Devices that did not answer by themselves by now never will.
		for _, l := range p.legs {
			if l.State != engine.LegUp {
				c.Hangup(l, asterisk.CauseNormal, engine.LegNoAnswer)
			}
		}
		if !p.started {
			p.live(c, "no_answer")
			c.End(engine.OutcomeNoAnswer, engine.EndedBySystem, asterisk.CauseNoAnswer)
		}
	case "max":
		p.live(c, "ended")
		c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
	}
}

func (p *pageApp) Leave(c *engine.Call) { c.StopRingingCaller() }

func (p *pageApp) live(c *engine.Call, state string) {
	p.rt.publish(EventPagingCall, map[string]string{"paging_group_id": idText(p.g.ID), "department_id": idText(p.g.DepartmentID),
		"call_id": c.ID, "state": state, "devices": strconv.Itoa(len(p.legs)), "answered": strconv.Itoa(p.answered)})
}
