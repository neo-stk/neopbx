package engine

import (
	"context"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// RingExtension rings every device of an extension at once. The caller hears ringing.
// The first device to answer wins: the others stop ringing and the call
// is connected. When nobody answers within Timeout, when every device is
// busy or fails, or when the extension has no device that can be dialled, the
// application gives up (Call.GiveUp) with no_answer, busy or unavailable.
type RingExtension struct {
	Extension Extension
	Timeout   time.Duration

	legs   []*Leg
	wake   bool
	winner *Leg
	// declined is set when one device declined the call: the others stop
	// as declined elsewhere.
	declined bool
	// leaveResult is what the legs that still ring get when the
	// application leaves without a winner.
	leaveResult LegResult
	// tones is set when the caller was answered before the ringing (an
	// IVR menu answered it): Asterisk then plays the ringing tone into the
	// call, which must stop when the application leaves.
	tones bool
	// ends is when the ring time runs out, for the adoption snapshot.
	ends time.Time
}

// NewRingExtension returns the application that rings u's devices for timeout.
func NewRingExtension(u Extension, timeout time.Duration) *RingExtension {
	return &RingExtension{Extension: u, Timeout: timeout, leaveResult: LegCancelled}
}

// RingingLegs reports the devices that ring (RingTakeover).
func (r *RingExtension) RingingLegs() ([]*Leg, time.Time, bool, bool) {
	if r.winner != nil || r.declined {
		return nil, time.Time{}, false, false
	}
	return r.legs, r.ends, r.tones, true
}

// TakeOver goes on with devices that ring already (RingTakeover).
func (r *RingExtension) TakeOver(c *Call, legs []*Leg, ends time.Time, tones bool) {
	r.legs, r.ends, r.tones = append([]*Leg(nil), legs...), ends, tones
	for _, l := range legs {
		if l.State == LegUp && !l.Gone {
			r.winner = l
			c.Connect(l)
			return
		}
	}
	c.After("ring", max(ends.Sub(c.e.now()), 0))
}

// Name returns "ring_extension".
func (r *RingExtension) Name() string { return "ring_extension" }

// KeepsBridgeMusic: the caller waits here with the music (BridgeMusicKeeper).
func (r *RingExtension) KeepsBridgeMusic() bool { return true }

// TimedRing is an application that rings for a time its caller may set
// before it enters: a blind transfer's target rings for
// Features.TransferRingTimeout, whichever application rings the
// extension (the engine's RingExtension or one a destination kind
// registers, such as the statuses' and forwarding's).
type TimedRing interface {
	SetRingTimeout(d time.Duration)
}

// SetRingTimeout implements TimedRing.
func (r *RingExtension) SetRingTimeout(d time.Duration) { r.Timeout = d }

// Enter dials every device of the extension that Asterisk knows.
func (r *RingExtension) Enter(c *Call) {
	ctx, cancel := c.e.command()
	devices, err := c.Directory().Devices(ctx, r.Extension.ID)
	cancel()
	if err != nil {
		c.Logger().Error("could not list the extension's devices", "extension", r.Extension.ID, "err", err)
		c.GiveUp(OutcomeFailed, asterisk.CauseFailure)
		return
	}
	for _, dev := range devices {
		known, on := endpointState(c, dev)
		if !known {
			continue
		}
		leg, err := c.Dial(dev, r.Timeout)
		if err != nil && !on {
			// Not registered: Asterisk has no contact to dial. Such a
			// device never rang, so the record does not list it.
			c.dropLeg(leg)
			r.wake = c.OfferWake(dev) || r.wake
			continue
		}
		r.legs = append(r.legs, leg)
		r.wake = c.OfferSilentWake(dev) || r.wake
	}
	if r.alive() == 0 && !r.wake {
		c.GiveUp(OutcomeUnavailable, asterisk.CauseSubscriberAbsent)
		return
	}
	if !c.bridgeMOH {
		// A party that waits for a transfer target hears music instead.
		caller := c.Caller().Channel
		// A caller an IVR menu answered hears the ringing tone inside
		// the call; it must stop when the application leaves.
		r.tones = c.Caller().State == LegUp
		c.Do("ring caller", func(ctx context.Context, p asterisk.Port) error {
			return p.Ring(ctx, caller)
		})
	}
	c.SetRinging(r.Extension.ID)
	r.ends = c.e.now().Add(r.Timeout)
	c.AfterDials("ring", r.Timeout)
}

// endpointState asks Asterisk about a device's endpoint. known is false
// when Asterisk does not know the endpoint; such a device is not dialled.
// on is false when Asterisk reports it offline.
//
// An offline device is dialled only while it has a contact Asterisk has
// not checked yet: Asterisk 24 reports a device that just registered as
// offline until the first OPTIONS to it is answered (#125), and dials its
// contact anyway. Dial refuses one without such a contact before Asterisk
// would log an error for it (#255). Any other error counts as online, so
// the dial decides.
func endpointState(c *Call, dev Device) (known, on bool) {
	var ep asterisk.Endpoint
	err := c.Do("get endpoint", func(ctx context.Context, p asterisk.Port) error {
		var err error
		ep, err = p.Endpoint(ctx, "PJSIP", dev.Resource())
		return err
	})
	c.e.offlineChecked = ""
	switch {
	case errors.Is(err, asterisk.ErrNotFound):
		return false, false
	case err != nil:
		return true, true
	}
	if ep.State == asterisk.EndpointOffline {
		c.e.offlineChecked = dev.Resource()
	}
	return true, ep.State != asterisk.EndpointOffline
}

// noteContact keeps the contacts of PJSIP endpoints from the
// ContactStatusChange events.
func (e *Engine) noteContact(ev asterisk.ContactStatusChange) {
	res := ev.Endpoint.Resource
	if ev.Contact.Status == asterisk.ContactRemoved {
		delete(e.contacts[res], ev.Contact.URI)
		return
	}
	if e.contacts == nil {
		e.contacts = map[string]map[string]asterisk.ContactStatus{}
	}
	if e.contacts[res] == nil {
		e.contacts[res] = map[string]asterisk.ContactStatus{}
	}
	e.contacts[res][ev.Contact.URI] = ev.Contact.Status
}

// waitsForQualify reports whether an endpoint has a contact Asterisk has
// not checked yet (a new registration before the first OPTIONS answer, or
// one that is never checked): Asterisk dials it although it reports the
// endpoint offline (#125). A contact that is unreachable or removed does
// not count.
func (e *Engine) waitsForQualify(resource string) bool {
	for _, st := range e.contacts[resource] {
		if st != asterisk.ContactReachable && st != asterisk.ContactUnreachable {
			return true
		}
	}
	return false
}

func (r *RingExtension) alive() int {
	n := 0
	for _, l := range r.legs {
		if !l.Gone {
			n++
		}
	}
	return n
}

func (r *RingExtension) owns(l *Leg) bool {
	for _, m := range r.legs {
		if m == l {
			return true
		}
	}
	return false
}

// Event reacts to the caller giving up and to the devices.
func (r *RingExtension) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if leg == c.Caller() {
		if leg.Gone {
			c.End(OutcomeCancelled, EndedByCaller, asterisk.CauseNormal)
		}
		return
	}
	if !r.owns(leg) {
		return
	}
	if r.winner == nil && !r.declined && c.TakeRedirect(leg, r.Extension) {
		return
	}
	if leg.State == LegUp && !leg.Gone && r.winner == nil {
		r.winner = leg
		c.Connect(leg)
		return
	}
	if !leg.Gone && leg.DialStatus.Final() && leg.DialStatus != asterisk.DialAnswer {
		c.Hangup(leg, asterisk.CauseNormal, resultFor(leg))
	}
	if leg.Gone {
		if leg.Result == LegUnavailable && r.winner == nil && !r.declined && c.OfferWake(leg.Device) {
			// The device went away between the choice and the dial, such as
			// a phone app that unregistered to sleep: it gets a wake (#903).
			r.wake = true
			c.publish(LiveCallChanged)
		}
		if leg.Result == LegRejected && r.winner == nil && !r.declined {
			// The person declined on one device: declined for all of them.
			r.declined = true
			r.wake = false
			c.DeclineWake(r.Extension.ID)
			DeclineElsewhere(c, r.legs)
		}
		r.check(c)
		return
	}
	if _, ok := ev.(asterisk.ChannelStateChange); ok && leg.State == LegRinging {
		c.SetRinging(r.Extension.ID)
	}
}

// DeclineElsewhere stops the legs that still ring after one device of the
// same person declined the call. They end as answered elsewhere (cause
// 26), which Asterisk sends as a CANCEL with "Reason: SIP;cause=200", so
// the phones show no missed call; the journal marks them declined
// elsewhere.
func DeclineElsewhere(c *Call, legs []*Leg) {
	for _, l := range legs {
		if !l.Gone && l.State != LegUp {
			c.Hangup(l, asterisk.CauseAnsweredElsewhere, LegDeclinedElsewhere)
		}
	}
}

// check gives up when no device rings any more.
func (r *RingExtension) check(c *Call) {
	if r.alive() > 0 || r.winner != nil || r.wake {
		return
	}
	busy, noAnswer := false, false
	for _, l := range r.legs {
		switch l.Result {
		case LegBusy, LegRejected:
			busy = true
		case LegNoAnswer:
			noAnswer = true
		}
	}
	switch {
	case busy:
		c.GiveUp(OutcomeBusy, asterisk.CauseBusy)
	case noAnswer:
		c.GiveUp(OutcomeNoAnswer, asterisk.CauseNoAnswer)
	default:
		c.GiveUp(OutcomeUnavailable, asterisk.CauseSubscriberAbsent)
	}
}

// Timer ends the ringing when the ring time is up.
func (r *RingExtension) Timer(c *Call, name string) {
	if name != "ring" {
		return
	}
	r.leaveResult = LegNoAnswer
	c.GiveUp(OutcomeNoAnswer, asterisk.CauseNoAnswer)
}

// Leave stops the devices that still ring.
func (r *RingExtension) Leave(c *Call) {
	if r.tones && !c.Caller().Gone {
		caller := c.Caller().Channel
		c.Do("stop ringing caller", func(ctx context.Context, p asterisk.Port) error {
			return p.StopRing(ctx, caller)
		})
	}
	for _, l := range r.legs {
		if l == r.winner || l.Gone {
			continue
		}
		if r.winner != nil || c.pickedUp {
			c.Hangup(l, asterisk.CauseAnsweredElsewhere, LegAnsweredElsewhere)
		} else {
			c.Hangup(l, asterisk.CauseNormal, r.leaveResult)
		}
	}
}

var _ RingTakeover = (*RingExtension)(nil)
