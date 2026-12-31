package engine

import (
	"net/netip"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// The routing trace of a call (#537): each decision the engine took about
// where the call goes, with the rule, the line or the destination it took,
// so an administrator sees why the call went where it went.
//
// A step can hold a time, words this file lists and the row id of a rule,
// a line, a schedule or a destination, and nothing else: no number, no
// name, no digits a caller pressed, no address of a webhook. The one
// exception is the IP address of a call that came from a blocked one. What is not in
// the lists is left out (CleanTrace), here and again by the store before it
// writes, so a code, a PIN, a password or a number cannot get into a trace
// by any path. The names are read when somebody looks, with their rights.

// TraceKind is what a step of a trace decided on.
type TraceKind string

// The kinds of a step.
const (
	// TraceNumber: which number of whose line an incoming call is for.
	TraceNumber TraceKind = "number"
	// TraceIncomingLine: whether the line it came in on takes it.
	TraceIncomingLine TraceKind = "incoming_line"
	// TraceCallerBlock: the caller is on a block list.
	TraceCallerBlock TraceKind = "caller_block"
	// TraceInboundRule: an inbound rule that matched the caller.
	TraceInboundRule TraceKind = "inbound_rule"
	// TraceHours: a check of office hours; the result is their state.
	TraceHours TraceKind = "hours"
	// TraceDestination: where the call was sent.
	TraceDestination TraceKind = "destination"
	// TraceDialled: what a dialled number is (DecisionKind).
	TraceDialled TraceKind = "dialled"
	// TraceOutboundRule: an outbound rule that matched the number.
	TraceOutboundRule TraceKind = "outbound_rule"
	// TraceLine: an outside line the call tried, or passed over.
	TraceLine TraceKind = "line"
	// TraceCallLimit: a limit for outside calls refused the call.
	TraceCallLimit TraceKind = "call_limit"
	// TraceBlockedAddress: the call came from a blocked address (TargetAddress),
	// from where only emergency calls go through.
	TraceBlockedAddress TraceKind = "blocked_address"
	// TraceForward: a forward, and why it was not taken.
	TraceForward TraceKind = "forward"
	// TraceCut: steps followed that the trace does not hold
	// (maxTraceSteps).
	TraceCut TraceKind = "cut"
)

// The results of a step that are no DecisionKind, HoursState, LegResult or
// Skip word.
const (
	TraceKnown        = "known"
	TraceUnknown      = "unknown"
	TraceOtherCompany = "other_company"
	// TraceOtherLine: the number of a call that came in on the line is
	// another one's at the same provider, which sends it on.
	TraceOtherLine    = "other_line"
	TraceUsed         = "used"
	TraceClosedNext   = "closed_next"
	TraceNoLine       = "no_line"
	TraceTried        = "tried"
	TraceSecondServer = "second_server"
	TraceOff          = "off"
	TraceTaken        = "taken"
	TraceDialFailed   = "dial_failed"
	// TraceOwnNumber: the line did not take the caller's number on a
	// forwarded call, and was dialled again with its own (#3188).
	TraceOwnNumber = "own_number"
)

// TraceStep is one decision about a call.
type TraceStep struct {
	At     time.Time
	Kind   TraceKind
	Target Ref
	Result string
	// Cause is the Q.850 cause a line's call ended with, 0 for none.
	Cause int
}

// maxTraceSteps bounds a trace, per run of the server: a call flow may go in
// circles for hours. One step more says that it was cut (TraceCut).
const maxTraceSteps = 200

var traceKinds = set(TraceNumber, TraceIncomingLine, TraceCallerBlock, TraceInboundRule, TraceHours, TraceDestination,
	TraceDialled, TraceOutboundRule, TraceLine, TraceCallLimit, TraceBlockedAddress, TraceForward, TraceCut)

// The kinds of a step's target. rowTargets have a row id; of the others
// (an outside number, a person's mobile, a dial code) only the kind is
// kept, since what stands in place of the id is a number or a code.
const (
	TargetTrunk        DestinationKind = "trunk"
	TargetInboundRule  DestinationKind = "inbound_rule"
	TargetOutboundRule DestinationKind = "outbound_rule"
	// TargetAddress has an IP address in place of the row id.
	TargetAddress DestinationKind = "address"
)

var (
	rowTargets = set(TargetTrunk, TargetInboundRule, TargetOutboundRule, DestinationSchedule, DestinationExtension,
		DestinationConferenceRoom, DestinationFax, "ring_group", "queue", "ivr_menu", "call_flow", "voicemail", "route_point")
	otherTargets = set[DestinationKind]("external_number", "my_mobile", "number", DestinationParkSlot, DestinationParkCode,
		DestinationRetrieveCode, DestinationDiscordChannel, "queue_agent_code", "schedule_override", "voicemail_menu",
		"voicemail_greeting", "meeting_dial_in", "hotdesk")
)

var traceWords = set(
	TraceKnown, TraceUnknown, TraceOtherCompany, TraceOtherLine, TraceUsed, TraceClosedNext, TraceNoLine, TraceTried, TraceSecondServer, TraceOff,
	TraceTaken, TraceDialFailed, TraceOwnNumber,
	string(HoursOpen), string(HoursClosed), string(HoursBreak), string(HoursHoliday),
	string(DecideInternal), string(DecideOutbound), string(DecideEmergency), string(DecideBlocked), string(DecideRefused),
	string(DecideBarred), string(DecideNoRoute), string(DecideCannotHide), string(DecideUnknown), string(DecideCountry),
	SkipDisabled, SkipOutboundOff, SkipNotAssigned, SkipUnknown, SkipCannotHide, SkipHelpLine,
	"call_limit", "department_call_limit", "not_registered", "loop",
	string(LegAnswered), string(LegBusy), string(LegRejected), string(LegNoAnswer), string(LegUnavailable), string(LegCancelled),
	string(LegFailed), string(LegHungUp),
	ForwardLoop, ForwardLimit, ForwardRefused,
)

func set[T comparable](xs ...T) map[T]bool {
	m := make(map[T]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// CleanTrace is steps with only what a trace may hold: words of the lists
// above and row ids. On a call to a help line no step names a rule, since
// a rule may be there for that one number (decision P86).
func CleanTrace(steps []TraceStep, helpLine bool) []TraceStep {
	out := make([]TraceStep, 0, len(steps))
	for _, s := range steps {
		if !traceKinds[s.Kind] {
			continue
		}
		if s.Result != "" && !traceWords[s.Result] {
			s.Result = ""
		}
		switch {
		case s.Target.Kind == "":
			s.Target = Ref{}
		case s.Target.Kind == TargetAddress && s.Kind == TraceBlockedAddress:
			if _, err := netip.ParseAddr(s.Target.ID); err != nil {
				s.Target.ID = ""
			}
		case rowTargets[s.Target.Kind]:
		case otherTargets[s.Target.Kind]:
			s.Target.ID = ""
		default:
			s.Target = Ref{}
		}
		if helpLine && s.Target.Kind == TargetOutboundRule {
			s.Target.ID = ""
		}
		out = append(out, s)
	}
	return out
}

// Trace adds a decision to the call's trace.
func (c *Call) Trace(kind TraceKind, target Ref, result string) { c.trace(kind, target, result, 0) }

func (c *Call) trace(kind TraceKind, target Ref, result string, cause asterisk.Cause) {
	switch {
	case len(c.rec.Trace) > maxTraceSteps:
		return
	case len(c.rec.Trace) == maxTraceSteps:
		kind, target, result, cause = TraceCut, Ref{}, "", 0
	}
	c.rec.Trace = append(c.rec.Trace, TraceStep{At: c.e.now(), Kind: kind, Target: target, Result: result, Cause: int(cause)})
	c.dirty = true
}

func trunkRef(id string) Ref { return Ref{Kind: TargetTrunk, ID: id} }

// traceDecision writes down what a dialled number came to: the rules that
// matched and could not take it, the one that did, and the lines it
// passes over.
func (c *Call) traceDecision(d Decision) {
	c.Trace(TraceDialled, Ref{}, string(d.Kind))
	skipped := func(ts []TrunkChoice) {
		for _, t := range ts {
			if t.Skipped != "" {
				c.Trace(TraceLine, trunkRef(t.TrunkID), t.Skipped)
			}
		}
	}
	for _, p := range d.PassedRules {
		c.Trace(TraceOutboundRule, Ref{Kind: TargetOutboundRule, ID: p.RuleID}, TraceNoLine)
		skipped(p.Trunks)
	}
	if d.RuleID != "" {
		result := TraceUsed
		switch d.Kind {
		case DecideOutbound:
		case DecideNoRoute, DecideCannotHide:
			result = TraceNoLine
		default:
			result = string(d.Kind)
		}
		c.Trace(TraceOutboundRule, Ref{Kind: TargetOutboundRule, ID: d.RuleID}, result)
	}
	skipped(d.Trunks)
}

// traceLineEnd writes down why a call on an outside line did not come
// about. An answered one needs no step: the call says so.
func (c *Call) traceLineEnd(leg *Leg) {
	if leg.Result == LegAnswered || leg.Result == LegHungUp && !leg.AnsweredAt.IsZero() {
		return
	}
	c.trace(TraceLine, trunkRef(leg.Trunk), string(leg.Result), leg.Cause)
}
