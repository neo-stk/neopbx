package engine

import (
	"errors"
	"slices"
	"time"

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
//     party have no number and no name, OutsideNumber is empty, and no
//     outbound rule is named (one may be there for that number alone), so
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
// of the server's country or of the site country of one of devs (#2477).
// Without routing data it asks the plans of the last routing data the
// engine read, so a call the failsafe takes is judged the same way.
func (e *Engine) isHelpLine(number string, devs ...Device) bool {
	r := e.lastRouting()
	if r == nil {
		return false
	}
	for _, p := range r.helpLinePlans(devs...) {
		if _, ok := p.HelpLine(number); ok {
			return true
		}
	}
	return false
}

// helpLinePlans are the plans whose help lines count for a call of devs:
// the server's and the country of each device's site.
func (r *Routing) helpLinePlans(devs ...Device) []*numbering.Plan {
	plans := []*numbering.Plan{r.Plan}
	for _, d := range devs {
		if !r.siteCountry(d) {
			continue
		}
		if p, err := numbering.Get(d.Country); err == nil && !slices.Contains(plans, p) {
			plans = append(plans, p)
		}
	}
	return plans
}

// plansInUse are the plans of the server's country and of every
// department's own, the server's first.
func (r *Routing) plansInUse() []*numbering.Plan {
	plans := []*numbering.Plan{r.Plan}
	countries := make([]string, 0, len(r.DepartmentCountry))
	for _, c := range r.DepartmentCountry {
		if c != r.Plan.Country && !slices.Contains(countries, c) {
			countries = append(countries, c)
		}
	}
	slices.Sort(countries)
	for _, c := range countries {
		if p, err := numbering.Get(c); err == nil {
			plans = append(plans, p)
		}
	}
	return plans
}

// lastRouting returns the current routing data, else the last read; nil
// when none with a number plan was ever read.
func (e *Engine) lastRouting() *Routing {
	ctx, cancel := e.command()
	defer cancel()
	if r, err := e.routing(ctx); err == nil && r != nil && r.Plan != nil {
		e.seen.Store(r)
		return r
	}
	return e.seen.Load()
}

// failsafeReading reads a dialled number as the failsafe does on a
// server with these routing data: the plans of the server's country and
// of the departments' own, every company's outside lines (P153a) and the
// codes of every country before the number (numbering.EmergencyReadingOf,
// which the failsafe's codes come from too).
func failsafeReading(r *Routing) func(string) (string, bool) {
	return numbering.EmergencyReadingOf(r.plansInUse(), AllOutsideLines(r.Outbound))
}

// judgeFailsafe sets in rec what the failsafe made of the number a call
// handed to it dialled, with routing data r (#329): an emergency call
// with the number that went out, a help line without its number, else
// the number as dialled. It reports whether it is a help line.
func judgeFailsafe(rec *CallRecord, number string, r *Routing) (helpLine bool) {
	to := number
	if n, ok := failsafeReading(r)(number); ok {
		// The failsafe passes it out as an emergency call: the journal
		// says so, as for one the engine placed
		rec.Emergency, rec.Direction, rec.Anonymous = true, DirectionEmergency, false
		to = n
	}
	// A help line is one as dialled or as it goes out ("9147", P86), of
	// any country in use: the failsafe does not know where the phone is
	// (#2477)
	for _, p := range r.plansInUse() {
		for _, n := range []string{number, to} {
			if _, ok := p.HelpLine(n); ok {
				rec.HelpLine, rec.To = true, Party{}
				return true
			}
		}
	}
	rec.To = Party{Number: to}
	return false
}

// unjudgedRetry is how often the engine looks for routing data to judge
// the calls it holds back.
const unjudgedRetry = time.Second

// holdUnjudged holds back the record of a call handed to the failsafe
// before any routing data was read: the journal keeps the call open,
// without a number, until judgeHeld judges it (#329). Every save of the
// call meanwhile waits too.
func (e *Engine) holdUnjudged(c *Call) {
	if !slices.Contains(e.unjudged, c) {
		e.unjudged = append(e.unjudged, c)
	}
	if e.judgeTimer == nil {
		e.judgeTimer = e.after(unjudgedRetry, e.judgeHeld)
	}
}

// judgeHeld judges and saves the calls holdUnjudged holds back once
// routing data is there, and looks again later while it is not.
func (e *Engine) judgeHeld() {
	e.judgeTimer = nil
	r := e.lastRouting()
	if r == nil {
		e.judgeTimer = e.after(unjudgedRetry, e.judgeHeld)
		return
	}
	held := e.unjudged
	e.unjudged = nil
	for _, c := range held {
		number := c.judgeLater
		c.judgeLater = ""
		if judgeFailsafe(&c.rec, number, r) {
			// Its record leaves out the number, as for every call to a
			// help line (scrubHelpLine)
			c.helpLine = true
		}
		if c.rec.Emergency {
			e.noteUnshown(e.now())
			c.Logger().Warn("emergency call taken by the failsafe", "number", e.loggable(c.rec.To.Number))
		}
		c.save()
	}
}

// loggable is number as the engine's log may write it: "help_line" for a
// help line of any country in use (#2477).
func (e *Engine) loggable(number string) string {
	if number == "" {
		return number
	}
	if r := e.lastRouting(); r != nil {
		for _, p := range r.plansInUse() {
			if _, ok := p.HelpLine(number); ok {
				return helpLineLog
			}
		}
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
			if l.outside != nil {
				l.outside.Number = ""
			}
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
	// A rule may be there for that one number, and its name say so
	r.OutboundRuleID, r.Trace = "", CleanTrace(r.Trace, true)
	if a := r.AnsweredBy; a != nil && a.ExtensionID == "" {
		a.Number, a.Name = "", ""
	}
	for i := range r.Legs {
		if r.Legs[i].ExtensionID == "" && (c.caller == nil || r.Legs[i].Channel != c.caller.Channel) {
			r.Legs[i].Number, r.Legs[i].OutsideNumber = "", ""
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
