package engine

import (
	"context"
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
	if r := e.lastRouting(); r != nil {
		return r.Plan
	}
	return nil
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
	return numbering.EmergencyReadingOf(plans, AllOutsideLines(r.Outbound))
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
	// A help line is one as dialled or as it goes out ("9147", P86)
	for _, n := range []string{number, to} {
		if _, ok := r.Plan.HelpLine(n); ok {
			rec.HelpLine, rec.To = true, Party{}
			return true
		}
	}
	rec.To = Party{Number: to}
	return false
}

// unjudged is the record of a call the engine handed to the failsafe
// before it had any routing data, with the number it dialled.
type unjudged struct {
	rec    CallRecord
	number string
}

// unjudgedRetry is how often the engine looks for routing data to judge
// the records it holds.
const unjudgedRetry = time.Second

// holdUnjudged keeps the final record of a call handed to the failsafe
// before any routing data was read: the journal keeps the call open,
// without a number, until judgeHeld can judge it (#329).
func (e *Engine) holdUnjudged(rec CallRecord, number string) {
	e.unjudged = append(e.unjudged, unjudged{rec: rec, number: number})
	if e.judgeTimer == nil {
		e.judgeTimer = e.after(unjudgedRetry, e.judgeHeld)
	}
}

// judgeHeld judges and saves the records holdUnjudged keeps once routing
// data is there, and looks again later while it is not.
func (e *Engine) judgeHeld() {
	e.judgeTimer = nil
	r := e.lastRouting()
	if r == nil {
		e.judgeTimer = e.after(unjudgedRetry, e.judgeHeld)
		return
	}
	held := e.unjudged
	e.unjudged = nil
	for _, u := range held {
		rec := u.rec
		if judgeFailsafe(&rec, u.number, r) {
			for i := range rec.Legs {
				if rec.Legs[i].ExtensionID == "" && i > 0 {
					rec.Legs[i].Number = ""
				}
			}
		}
		if rec.Emergency {
			e.log.Warn("emergency call taken by the failsafe", "call", rec.ID, "number", e.loggable(rec.To.Number))
		}
		ctx, cancel := context.WithTimeout(e.runCtx, e.cfg.CommandTimeout)
		if err := e.cfg.Journal.Save(ctx, rec); err != nil {
			e.log.Error("could not save the call record", "call", rec.ID, "err", err)
		}
		cancel()
	}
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
