package forwarding

import (
	"context"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Options are what the engine side needs.
type Options struct {
	// Source gives the state of each extension. Required.
	Source Source
	// RingTimeout is the ring time of an extension without one of its own
	// and a status without a no-answer time. Zero means 30 seconds.
	RingTimeout time.Duration
	// ConfirmTimeout is how long the mobile has to accept a call with 1.
	// Zero means 15 seconds.
	ConfirmTimeout time.Duration
}

type options struct {
	src         Source
	ringTimeout time.Duration
	confirmTime time.Duration
}

// DefaultRingTimeout is how long an extension's devices ring when neither
// the status nor the extension sets a time.
const DefaultRingTimeout = 30 * time.Second

// ringTime is how long an extension's devices ring in a status.
func (o *options) ringTime(p Profile, u engine.Extension) time.Duration {
	return RingTime(p, u, o.ringTimeout)
}

// RingTime is how long a status rings an extension: the status's own
// no-answer time, else the extension's ring time, else def.
func RingTime(p Profile, u engine.Extension, def time.Duration) time.Duration {
	switch {
	case p.NoAnswerSeconds > 0:
		return time.Duration(p.NoAnswerSeconds) * time.Second
	case u.RingTimeout > 0:
		return u.RingTimeout
	}
	return def
}

// keyForwardedBy is the call value that names the extension whose rule
// forwarded the call last (an engine.Extension): its barring, department and
// outbound rules apply to a forward to an outside number.
const keyForwardedBy = "forwarding.by"

// Register adds the destination kinds of this package to the engine's
// registry: extension (replacing the plain ring: an extension now rings by
// its status and rules), external_number and my_mobile.
func Register(dests *engine.Destinations, o Options) {
	opts := &options{src: o.Source, ringTimeout: o.RingTimeout, confirmTime: o.ConfirmTimeout}
	if opts.ringTimeout <= 0 {
		opts.ringTimeout = DefaultRingTimeout
	}
	if opts.confirmTime <= 0 {
		opts.confirmTime = 15 * time.Second
	}
	dests.Register(engine.DestinationExtension, engine.ResolverFunc(opts.extension))
	dests.Register(KindExternal, engine.ResolverFunc(opts.external))
	dests.Register(KindMyMobile, engine.ResolverFunc(opts.myMobile))
}

func lookupContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Second)
}

func (o *options) state(c *engine.Call, id string) (engine.Extension, State, error) {
	ctx, cancel := lookupContext()
	defer cancel()
	u, err := c.Directory().Extension(ctx, id)
	if err != nil {
		return u, State{}, err
	}
	st, err := o.src.State(ctx, id)
	if err != nil {
		return u, State{}, err
	}
	return u, st, nil
}

// extension rings an extension by its status.
func (o *options) extension(c *engine.Call, ref engine.Ref) (engine.Application, error) {
	u, st, err := o.state(c, ref.ID)
	if err != nil {
		return nil, err
	}
	return &ringer{o: o, ext: u, self: ref, st: st}, nil
}

// myMobile rings the mobile number of an extension.
func (o *options) myMobile(c *engine.Call, ref engine.Ref) (engine.Application, error) {
	u, st, err := o.state(c, ref.ID)
	if err != nil {
		return nil, err
	}
	if st.MobileNumber == "" {
		return refused(engine.OutcomeUnavailable, "no_mobile"), nil
	}
	d, why := decideOutside(c, u, st.MobileNumber)
	if why != "" {
		return refusedFor(why), nil
	}
	prof := st.Now(c.Now())
	return &ringer{o: o, ext: u, self: ref, st: st, prof: prof, mobileOnly: true, mobile: &d, timeout: o.ringTime(prof, u)}, nil
}

// external places the call to an outside number as the extension whose
// rule forwarded it would dial it. A DID or rule that points at an outside
// number dials it as its department, without an extension's barring.
func (o *options) external(c *engine.Call, ref engine.Ref) (engine.Application, error) {
	if !numbering.ValidE164(ref.ID) {
		return nil, errors.New("forwarding: an external number must be E.164")
	}
	d, why := decideOutside(c, SentBy(c), ref.ID)
	if why != "" {
		return refusedFor(why), nil
	}
	return engine.NewForwardDial(d), nil
}

// SentBy is who a call to an outside number goes out for: the extension
// whose rule forwarded it last, else the call's department.
func SentBy(c *engine.Call) engine.Extension {
	if by, ok := c.Value(keyForwardedBy).(engine.Extension); ok {
		return by
	}
	return engine.Extension{DepartmentID: c.Record().DepartmentID, OutboundCalls: engine.OutboundAll}
}

// OutsideNumber says what the call would dial now if it went on to an outside
// number (the destination external_number): the number that goes out in E.164,
// or why the rules refuse it. It changes nothing and counts nothing.
func OutsideNumber(c *engine.Call, e164 string) (number, why string) {
	d, why := routeOutside(c, SentBy(c), e164)
	return d.Number, why
}

// decideOutside works out how a forward reaches an outside number (E.164):
// as if the extension by dialled it, with its barring, the block lists,
// the refused ranges and the outbound rules and trunks of its department.
// A call that came from an extension must be allowed to reach the number
// too, so a forward never opens what barring or a block closes. A forward
// never makes an emergency call. It returns the reason when the number
// may not be called: a decision kind, "emergency" or "no_routing".
func decideOutside(c *engine.Call, by engine.Extension, e164 string) (engine.Decision, string) {
	d, why := routeOutside(c, by, e164)
	if routing, err := c.Routing(); why == "" && err == nil {
		c.ShowCaller(routing, &d, by)
	}
	return d, why
}

func routeOutside(c *engine.Call, by engine.Extension, e164 string) (engine.Decision, string) {
	routing, err := c.Routing()
	if err != nil || routing == nil || routing.Plan == nil {
		return engine.Decision{}, "no_routing"
	}
	plan := routing.Plan
	dialled := plan.Format(e164, numbering.FormatNational)
	if _, ok := plan.Emergency(dialled); ok || numbering.EmergencyAbroad(e164) {
		return engine.Decision{}, "emergency"
	}
	ctx, cancel := lookupContext()
	defer cancel()
	d, err := engine.Decide(ctx, c.Directory(), routing, by, engine.Device{}, dialled, false)
	if err != nil {
		return d, "no_routing"
	}
	if d.Kind != engine.DecideOutbound {
		return d, string(d.Kind)
	}
	// The party on the line, who would talk to the outside number; with
	// none of the phone system there and no caller from outside, the
	// extension the call was placed for (a meeting's dial-out)
	caller := c.LineExtensionID()
	if caller == "" && c.Caller().Trunk == "" {
		caller = c.CallerExtensionID()
	}
	if caller != "" && caller != by.ID {
		if from, err := c.Directory().Extension(ctx, caller); err == nil {
			if k := routing.Screen(d.Number, from); k != "" {
				return d, string(k)
			}
		}
	}
	return d, ""
}

// refusedFor ends a forward that may not go out with the matching outcome.
func refusedFor(why string) engine.Application {
	switch why {
	case string(engine.DecideBarred), "emergency":
		return refused(engine.OutcomeBarred, why)
	case string(engine.DecideBlocked), string(engine.DecideRefused):
		return refused(engine.OutcomeBlocked, why)
	}
	return refused(engine.OutcomeNoRoute, why)
}

// refused is an application that ends the call at once.
func refused(outcome engine.Outcome, why string) engine.Application {
	return &endApp{outcome: outcome, why: why}
}

type endApp struct {
	outcome engine.Outcome
	why     string
}

func (a *endApp) Name() string { return "forward_refused" }
func (a *endApp) Enter(c *engine.Call) {
	c.Logger().Info("forward refused", "reason", a.why)
	if c.Rebound(a.outcome) {
		return
	}
	c.End(a.outcome, engine.EndedBySystem, asterisk.CauseRejected)
}
func (a *endApp) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (a *endApp) Timer(*engine.Call, string)                      {}
func (a *endApp) Leave(*engine.Call)                              {}
