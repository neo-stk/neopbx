package engine

import (
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// CallGuard holds the limits against toll fraud for calls to the outside
// world (docs/security.md): which countries an extension may call, how
// many outside calls it may have at once, how many minutes a day it may
// spend on each kind of number and how long an answered outside call may
// last; and how long any other answered call may last (#406). Emergency
// calls never meet it. Routing.Guard carries it, so the
// engine and the dry runs of the API ask the same guard; nil allows every
// call.
//
// Every method runs in the engine's loop and must answer from memory,
// without waiting for the database.
type CallGuard interface {
	// CountryAllowed reports whether u may call the outside number e164
	// at all.
	CountryAllowed(u Extension, e164 string) bool
	// Admit says why u may not place a call to e164 now, or "" when it
	// may. live are the outside calls u has up or ringing, without this
	// one and without emergency calls: they count against the calls at
	// once, and their talk so far against the minutes of the day, which
	// the journal holds only for calls that ended (#407).
	Admit(u Extension, e164 string, live []LiveOutside) string
	// OutsideEnded tells the guard of an answered outside call that just
	// ended, before the journal gets it: from here on it is in no live
	// list, and its minutes must not go missing until the journal is read
	// again (#2582). key is who it counted for, as u.ID in Admit.
	OutsideEnded(callID, key string, call LiveOutside)
	// MaxDuration is how long an answered outside call of u may last; 0
	// is no limit.
	MaxDuration(u Extension) time.Duration
	// MaxInternalDuration is how long an answered call that is no outside
	// call may last: an internal call, or one that came in from a trunk,
	// by the department of the extension that placed it or of its DID; 0
	// is no limit.
	MaxInternalDuration(u Extension) time.Duration
}

// CallerLimits are the limits a caller has of its own, beside those of its
// department and the server.
type CallerLimits struct {
	// Calls is how many outside calls it may have at once, instead of the
	// department's or the server's number; 0 takes theirs.
	Calls int
	// DailyMinutes is how many minutes of answered outside calls it may have a
	// day, whatever the kind of number; 0 for no limit of its own.
	DailyMinutes int
}

// LiveOutside is an outside call that is up or ringing, as the call
// guard counts it.
type LiveOutside struct {
	// Number is the outside number in E.164; "" for a help line, which
	// counts toward no minutes.
	Number string
	// StartedAt is when the call started: the minutes of a day count the
	// calls that started that day, as the journal's sum does.
	StartedAt time.Time
	// Talk is how long the call has been answered, without the talk with
	// an emergency service; 0 while it rings.
	Talk time.Duration
}

// DecideCountry: the number lies in a country the extension may not call.
const DecideCountry DecisionKind = "country_refused"

// The reasons Admit gives, also the outcome detail of a refused call.
const (
	// GuardTooManyCalls: the extension has as many outside calls as it
	// may have at once.
	GuardTooManyCalls = "too_many_calls"
	// GuardDailyMinutes: the extension spent its minutes of the day for
	// this kind of number.
	GuardDailyMinutes = "daily_minutes"
)

// OutcomeLimited: a call limit against toll fraud refused the call
// (CallGuard.Admit).
const OutcomeLimited Outcome = "limited"

// SegmentMaxDuration closes the talk segment of a call the guard's
// maximum duration ended.
const SegmentMaxDuration = "max_duration"

// startDurationLimit ends an answered call once the guard's maximum
// duration has passed: an outside call's (AdmitOutside), else that of the
// other calls. The timer belongs to the call, not to its application, so
// a transfer keeps it. An emergency call never gets one.
func (c *Call) startDurationLimit() {
	if c.limit != nil || c.rec.Emergency {
		return
	}
	// The longest internal call never applies to an outside call or a
	// call to a help line: those have only the outside call's limit.
	if c.limitFor <= 0 && !c.countsOutside() && !c.helpLine {
		if c.MayBeCallBack() {
			// It may be the emergency service calling back (#2581)
			c.limitWaits = c.e.emergenciesUnread
			c.Logger().Info("an incoming call within an hour of an emergency call has no longest duration")
			return
		}
		c.limitFor = c.internalLimit()
	}
	if c.limitFor <= 0 {
		return
	}
	c.limitEnds = c.e.now().Add(c.limitFor)
	c.limit = c.e.after(c.limitFor, func() {
		c.limit = nil
		c.limitEnds = time.Time{}
		if c.ended {
			return
		}
		c.e.log.Info("call reached its maximum duration", "call", c.ID, "max", c.limitFor)
		c.closeSegment(SegmentMaxDuration)
		c.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal)
	})
}

// internalLimit is the guard's longest duration of a call that is no
// outside call, for the department the call belongs to.
func (c *Call) internalLimit() time.Duration {
	r, _ := c.Routing()
	if r == nil || r.Guard == nil {
		return 0
	}
	return r.Guard.MaxInternalDuration(Extension{ID: c.rec.From.ExtensionID, DepartmentID: c.rec.DepartmentID})
}

// stopDurationLimit stops the timer of startDurationLimit.
func (c *Call) stopDurationLimit() {
	if c.limit != nil {
		c.e.cancel(c.limit)
		c.limit = nil
		c.limitEnds = time.Time{}
	}
}

// becomeEmergency makes the call an emergency call (P138b): a dialled
// emergency number, a transfer to one, or a join or merge with an
// emergency call. Its maximum duration stops, and the call limits, the
// recording rules for ordinary calls and the monitoring leave it alone
// while the emergency service is on it.
func (c *Call) becomeEmergency() {
	if c.rec.Emergency {
		return
	}
	c.rec.Emergency = true
	c.emergencyFrom = c.e.now()
	// Its dials never wait for a device's move to another SIP keeper (#2319)
	c.e.releaseHeld(c)
	c.stopDurationLimit()
	c.markEmergency()
	c.dirty = true
	for _, fn := range c.e.emergencyWatchers {
		fn(c)
	}
}

// closeEmergencyTime adds the talk with the emergency service up to now
// to the record's EmergencyTime, when the call is an emergency call: at
// its end, or when the service left.
func (c *Call) closeEmergencyTime(now time.Time) {
	from := c.emergencyFrom
	c.emergencyFrom = time.Time{}
	if !c.rec.Emergency || c.rec.AnsweredAt.IsZero() {
		return
	}
	if from.IsZero() || from.Before(c.rec.AnsweredAt) {
		from = c.rec.AnsweredAt
	}
	if now.After(from) {
		c.rec.EmergencyTime += now.Sub(from)
	}
}

// emergencyLegLeft runs when a leg to an emergency number goes. Once the
// emergency service that answered has left and people stay on the call (a
// merge of three), it is an ordinary call again from now on (P138b): the
// recording rules and the call limits apply, and a maximum duration counts
// from now. A call whose emergency leg never answered, or that ends with
// it, stays an emergency call in its record.
func (c *Call) emergencyLegLeft(l *Leg) {
	if c.ended || !c.rec.Emergency || l.AnsweredAt.IsZero() {
		return
	}
	people := 0
	for _, p := range c.legs {
		if p.Gone || p == l {
			continue
		}
		if p.emergency {
			return
		}
		if slices.Contains(c.parties, p) {
			people++
		}
	}
	if people < 2 {
		return
	}
	c.closeEmergencyTime(c.e.now())
	c.rec.Emergency = false
	c.dirty = true
	c.Logger().Warn("the emergency service left; an ordinary call again", "call", c.ID)
	if c.state == CallTalking {
		c.startDurationLimit()
	}
	c.partiesChanged()
}
