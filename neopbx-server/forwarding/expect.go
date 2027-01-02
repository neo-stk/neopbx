package forwarding

import (
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Expectation is what the extension's status does with a call from the
// outside world, the exceptions aside: whether anything rings and for how
// long, and which rule takes the call when nobody answers. The console
// shows it on a number's path (package incoming).
type Expectation struct {
	// Rings is false when nothing rings: the rule of Condition takes the
	// call at once.
	Rings    bool
	RingTime time.Duration
	// Condition is the rule that takes the call nobody answered:
	// NoAnswer, or Unregistered when the devices should ring and none is
	// online.
	Condition Condition
	// Target is where the rule sends an outside caller; nil when it
	// sends them nowhere, and the call ends or goes to voicemail.
	Target *Target
}

// Expect answers what the status at now does with an outside call, as
// the ringer of this package does it: do not disturb and a status that
// rings no device take the no-answer rule at once, devices that should
// ring with none online take the rule for that, and otherwise the devices
// (and the mobile) ring for the status's ring time. online says whether
// a device of the extension is registered; def is the ring time when
// neither the status nor the extension sets one.
func (s State) Expect(u engine.Extension, online bool, now time.Time, def time.Duration) Expectation {
	status := s.Current(now)
	prof := s.Profile(status)
	if t, on := s.forward(CaseAll); on {
		return Expectation{Condition: NoAnswer, Target: &t}
	}
	devices := prof.RingDevices && status != DND
	mobile := prof.RingMobile && status != DND && s.MobileNumber != ""
	e := Expectation{Condition: NoAnswer}
	switch {
	case !devices && !mobile:
	case devices && !online && !mobile:
		e.Condition = Unregistered
	default:
		e.Rings, e.RingTime = true, RingTime(prof, u, def)
	}
	e.Target = s.rule(prof, e.Condition, External)
	return e
}

// ExpectExceptions answers what the exceptions do with calls from the outside
// world to a DID, before any device rings, as the ringer reads them. every is
// the one that takes all of them at any time; nil when none does. some reports
// that others take calls of some callers or at some times, which a number's path
// cannot tell. A forward of all calls comes before the exceptions, so with one
// neither counts.
func (s State) ExpectExceptions(plan *numbering.Plan, did string) (every *Exception, some bool) {
	if _, on := s.forward(CaseAll); on {
		return nil, false
	}
	for i, x := range s.Exceptions {
		switch {
		case !x.forNumber(did) || !x.fromOutside(plan):
		case (x.CallerPattern == "" || x.CallerPattern == "*") && x.Hours.always():
			return &s.Exceptions[i], some
		default:
			some = true
		}
	}
	return nil, some
}

// fromOutside reports whether the caller pattern can match a call from the
// outside world, whose number is in E.164 or withheld. One that names an
// extension cannot.
func (x Exception) fromOutside(plan *numbering.Plan) bool {
	p := x.CallerPattern
	return p == "" || p == numbering.Anonymous || strings.HasPrefix(p, "*") || strings.HasPrefix(p, "+") ||
		plan != nil && strings.HasPrefix(plan.PatternE164(p), "+")
}

// always reports whether the hours hold at any time.
func (h Hours) always() bool {
	return h.When == "" && len(h.Days) == 0 && h.From == "" && h.To == "" && !h.SkipHolidays
}
