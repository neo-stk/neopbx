package engine

import (
	"errors"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Calls to help lines (decision P86).
//
// A help line is a number of the country's number plan
// (numbering.Plan.HelpLine): 116 123, the TelefonSeelsorge, the Swiss 143
// and the like. A call to one is placed like any other call, by every
// rule; an emergency number that is also a help line (the Swiss 147) keeps
// the emergency route. But nobody at the company may learn which help line
// someone called, so the call's record keeps its place, its times, who
// called and the trunk, and never the number:
//
//   - the record has HelpLine set; To, the trunk's leg and the answering
//     party have no number and no name, and OutsideNumber is empty, so
//     the journal, its exports, reports, webhooks and the live board have
//     nothing to show but "Help line";
//   - the trunk's leg is dialled with the number, which Asterisk needs,
//     but the leg keeps none; the click-to-call phone is shown none;
//   - the engine's log names "help_line" instead of the number;
//   - the call is never recorded (no companions, StartRecording,
//     RecordFor and SnoopFor refuse) and nobody can listen in, whisper or
//     barge (ErrNotPossibleForThisCall); a call that becomes one by a
//     transfer ends its companions and the calls that listen to it.

// ErrNotPossibleForThisCall refuses recording, listening in, whispering
// and barging on a call to a help line, without saying why.
var ErrNotPossibleForThisCall = errors.New("engine: not possible for this call")

// helpLineLog is what the engine's log writes in place of a help line's
// number.
const helpLineLog = "help_line"

// HelpLine reports whether the call went to a help line.
func (c *Call) HelpLine() bool { return c.helpLine }

// isHelpLine reports whether number, as dialled or in E.164, is a help line
// of the server's country. Without routing data it asks the plan of the
// last routing data the engine read, so a call the failsafe takes is
// judged the same way.
func (e *Engine) isHelpLine(number string) bool {
	plan := e.lastPlan()
	if plan == nil {
		return false
	}
	_, ok := plan.HelpLine(number)
	return ok
}

// lastPlan returns the number plan of the current routing data, else of
// the last routing data read.
func (e *Engine) lastPlan() *numbering.Plan {
	ctx, cancel := e.command()
	defer cancel()
	if r, err := e.routing(ctx); err == nil && r != nil && r.Plan != nil {
		e.plan.Store(r.Plan)
		return r.Plan
	}
	return e.plan.Load()
}

// loggable is number as the engine's log may write it: "help_line" for a
// help line.
func (e *Engine) loggable(number string) string {
	if number != "" && e.isHelpLine(number) {
		return helpLineLog
	}
	return number
}

// markHelpLine makes c a call to a help line: it takes the number out of
// everything the call keeps, stops recording and ends the calls that
// listen to it.
func (c *Call) markHelpLine() {
	if c.helpLine {
		return
	}
	c.helpLine = true
	c.rec.HelpLine = true
	c.shownNumber = ""
	for _, l := range c.legs {
		if l != c.caller && l.Device.ExtensionID == "" {
			l.Number = ""
			c.syncLeg(l)
		}
	}
	c.scrubHelpLine(&c.rec)
	if len(c.companions) > 0 {
		c.endCompanions()
		c.companions = nil
	}
	c.companionsAsked = true
	for _, o := range c.e.order {
		if m := o.MonitorOf(); m != nil && m.CallID == c.ID && !o.ended {
			o.End(OutcomeAnswered, EndedBySystem, 0)
		}
	}
	c.dirty = true
}

// scrubHelpLine takes the number of a help line out of a record of c.
func (c *Call) scrubHelpLine(r *CallRecord) {
	if !c.helpLine {
		return
	}
	r.HelpLine = true
	if r.To.ExtensionID == "" {
		r.To.Number, r.To.Name = "", ""
	}
	r.OutsideNumber = ""
	if a := r.AnsweredBy; a != nil && a.ExtensionID == "" {
		a.Number, a.Name = "", ""
	}
	for i := range r.Legs {
		if r.Legs[i].ExtensionID == "" && (c.caller == nil || r.Legs[i].Channel != c.caller.Channel) {
			r.Legs[i].Number = ""
		}
	}
}

// refuseOnHelpLine answers ErrNotPossibleForThisCall for a call to a help
// line.
func (c *Call) refuseOnHelpLine() error {
	if c.helpLine {
		return ErrNotPossibleForThisCall
	}
	return nil
}

// helpLineFor marks c when d goes to a help line.
func (c *Call) helpLineFor(d Decision) {
	if d.HelpLine {
		c.markHelpLine()
	}
}
