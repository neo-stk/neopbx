package forwarding

import (
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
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
