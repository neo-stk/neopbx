package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// A call outlives the server process: Asterisk keeps its channels and
// bridge while the server restarts or updates. A fresh engine adopts the
// calls it can rebuild instead of ending them as orphans (#2016).
//
// While a call talks between two parties in its bridge, the engine keeps
// what a fresh engine needs on both channels (AdoptVar). At its first
// connect a fresh engine reads it back, checks the channels and the bridge
// are still as written, and takes the call over. A channel it cannot match
// stays an orphan as before.
//
// Emergency calls are never ended as orphans (rule of #2016): their legs
// carry EmergencyVar from the moment the call becomes one, the adoption
// takes them first, and the orphan clean-up leaves any channel that carries
// it, and its bridge, alone.

// AdoptVar is the channel variable that holds a talking call's adoption
// snapshot.
const AdoptVar = "NEOPBX_ADOPT"

// EmergencyVar marks a channel of an emergency call ("1").
const EmergencyVar = "NEOPBX_EMERGENCY"

// adoptVersion is the snapshot's format; a fresh engine skips other ones.
const adoptVersion = 1

// adoptSnapshot is what a fresh engine needs to take a talking call over.
type adoptSnapshot struct {
	V      int         `json:"v"`
	Call   string      `json:"call"`
	Bridge string      `json:"bridge"`
	Rec    adoptRecord `json:"rec"`
	Seg    int         `json:"seg"`
	// Seq and Holds are the call's counters of channel, playback and
	// holding bridge ids, so new ones do not take a name in use.
	Seq    int           `json:"seq"`
	Holds  int           `json:"holds"`
	Legs   []adoptLeg    `json:"legs"`
	Callee string        `json:"callee"`
	Flags  adoptFlags    `json:"flags"`
	Limit  time.Duration `json:"limit,omitempty"`
	// LimitEnds is when the call's maximum duration ends, zero for none.
	LimitEnds time.Time `json:"limit_ends,omitzero"`
	EmergFrom time.Time `json:"emergency_from,omitzero"`
}

// adoptRecord is the call record in Go's plain JSON form: CallRecord's
// own MarshalJSON writes the API's form, which does not read back.
type adoptRecord CallRecord

type adoptFlags struct {
	Personal    bool   `json:"personal,omitempty"`
	HandedOn    bool   `json:"handed_on,omitempty"`
	HelpLine    bool   `json:"help_line,omitempty"`
	NameShown   bool   `json:"name_shown,omitempty"`
	CallerFor   string `json:"caller_for,omitempty"`
	ShownNumber string `json:"shown_number,omitempty"`
}

type adoptLeg struct {
	Channel   string    `json:"channel"`
	Role      LegRole   `json:"role"`
	DeviceID  string    `json:"device,omitempty"`
	Trunk     string    `json:"trunk,omitempty"`
	Number    string    `json:"number,omitempty"`
	E164      string    `json:"e164,omitempty"`
	Anonymous bool      `json:"anonymous,omitempty"`
	Emergency bool      `json:"emergency,omitempty"`
	OnTrunk   bool      `json:"on_trunk,omitempty"`
	TrunkDept string    `json:"trunk_dept,omitempty"`
	Seat      string    `json:"seat,omitempty"`
	Started   time.Time `json:"started"`
	Ringing   time.Time `json:"ringing,omitzero"`
	Answered  time.Time `json:"answered"`
}

// adoptable says whether the call is in the one shape a fresh engine
// takes over: answered, two parties up in the call's own bridge, nothing
// else going on.
func (c *Call) adoptable() bool {
	if c.ended || c.state != CallTalking || len(c.parties) != 2 || !c.bridgeAlive || c.holdBridgeAlive || c.leavingHold != "" {
		return false
	}
	if _, talk := c.app.(*Talk); !talk {
		return false
	}
	for _, l := range c.parties {
		if l.Gone || l.State != LegUp || l.bridge != c.bridge || l.bargeInto != "" || l.heldBack || l.expectLeave {
			return false
		}
	}
	return true
}

// keepForAdoption writes the call's snapshot on its two channels when it
// changed since the last write. It runs with every save.
func (c *Call) keepForAdoption() {
	if !c.adoptable() {
		// A snapshot left on the channels does no harm: a fresh engine
		// takes a call over only while its bridge holds exactly the two
		// channels, both up.
		return
	}
	s := adoptSnapshot{
		V: adoptVersion, Call: c.ID, Bridge: string(c.bridge), Seg: c.segment, Seq: c.seq, Holds: c.holds,
		Flags: adoptFlags{Personal: c.personal, HandedOn: c.handedOn, HelpLine: c.helpLine, NameShown: c.nameShown,
			CallerFor: c.callerFor, ShownNumber: c.shownNumber},
		Limit: c.limitFor, LimitEnds: c.limitEnds, EmergFrom: c.emergencyFrom,
	}
	rec := c.rec.clone()
	c.scrubHelpLine(&rec)
	s.Rec = adoptRecord(rec)
	for _, l := range c.parties {
		s.Legs = append(s.Legs, adoptLeg{
			Channel: string(l.Channel), Role: l.Role, DeviceID: l.Device.ID, Trunk: l.Trunk,
			Number: l.Number, E164: l.e164, Anonymous: l.anonymous, Emergency: l.emergency, OnTrunk: l.onTrunk,
			TrunkDept: l.trunkDept, Seat: l.seat, Started: l.StartedAt, Ringing: l.RingingAt, Answered: l.AnsweredAt,
		})
		if t, ok := c.app.(*Talk); ok && t.Callee == l {
			s.Callee = string(l.Channel)
		}
	}
	b, err := json.Marshal(s)
	if err != nil {
		c.Logger().Warn("could not write the adoption snapshot", "err", err)
		return
	}
	if string(b) == c.adoptWritten {
		return
	}
	c.adoptWritten = string(b)
	for _, l := range c.parties {
		id := l.Channel
		_ = c.Do("write the adoption snapshot", func(ctx context.Context, p asterisk.Port) error {
			return p.SetVariable(ctx, id, AdoptVar, string(b))
		})
	}
}

// markEmergency puts EmergencyVar on the call's channels, so no orphan
// clean-up ends them (rule of #2016). Legs dialled later carry it from
// their originate.
func (c *Call) markEmergency() {
	for _, l := range c.legs {
		if !l.Gone {
			id := l.Channel
			_ = c.Do("mark an emergency channel", func(ctx context.Context, p asterisk.Port) error {
				return p.SetVariable(ctx, id, EmergencyVar, "1")
			})
		}
	}
}

// isEmergencyChannel reports whether a channel carries EmergencyVar. A
// channel it cannot ask about counts as one: an orphan clean-up that is
// not sure leaves it.
func (e *Engine) isEmergencyChannel(id asterisk.ChannelID) bool {
	ctx, cancel := e.command()
	v, err := e.port.Variable(ctx, id, EmergencyVar)
	cancel()
	if errors.Is(err, asterisk.ErrNotFound) {
		return false
	}
	return err != nil || v == "1"
}

// adopt takes over the calls a former engine left talking in Asterisk. It
// runs once, at the engine's first connect, before the orphan clean-up.
func (e *Engine) adopt() {
	ctx, cancel := e.command()
	app, err := e.port.Application(ctx)
	cancel()
	if err != nil {
		e.log.Warn("could not list the application's channels to adopt calls", "err", err)
		return
	}
	var found []adoptSnapshot
	seen := map[string]bool{}
	for _, id := range app.Channels {
		if !e.unknownChannel(id) {
			continue
		}
		ctx, cancel := e.command()
		v, err := e.port.Variable(ctx, id, AdoptVar)
		cancel()
		if err != nil || v == "" {
			continue
		}
		var s adoptSnapshot
		if json.Unmarshal([]byte(v), &s) != nil || s.V != adoptVersion || seen[s.Call] {
			continue
		}
		seen[s.Call] = true
		found = append(found, s)
	}
	// Emergency calls first (rule of #2016), then by start.
	slices.SortStableFunc(found, func(a, b adoptSnapshot) int {
		switch {
		case a.Rec.Emergency && !b.Rec.Emergency:
			return -1
		case !a.Rec.Emergency && b.Rec.Emergency:
			return 1
		}
		return a.Rec.StartedAt.Compare(b.Rec.StartedAt)
	})
	for _, s := range found {
		if why := e.adoptCall(s, app); why != "" {
			e.log.Warn("could not adopt a call that was up at the start", "call", s.Call, "why", why, "emergency", s.Rec.Emergency)
		}
	}
}

// adoptCall rebuilds one call from its snapshot; it returns why it could
// not, "" once the call is the engine's.
func (e *Engine) adoptCall(s adoptSnapshot, app asterisk.Application) string {
	if _, taken := e.calls[s.Call]; taken {
		return "the call id is taken"
	}
	if len(s.Legs) != 2 || s.Callee == "" {
		return "not two parties"
	}
	if !slices.Contains(app.Bridges, asterisk.BridgeID(s.Bridge)) {
		return "the bridge is gone"
	}
	ctx, cancel := e.command()
	br, err := e.port.Bridge(ctx, asterisk.BridgeID(s.Bridge))
	cancel()
	if err != nil {
		return "the bridge cannot be read"
	}
	want := []asterisk.ChannelID{asterisk.ChannelID(s.Legs[0].Channel), asterisk.ChannelID(s.Legs[1].Channel)}
	got := slices.Clone(br.Channels)
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(want, got) {
		return "the bridge holds other channels"
	}
	legs := make([]*Leg, 0, 2)
	for _, sl := range s.Legs {
		id := asterisk.ChannelID(sl.Channel)
		if !e.unknownChannel(id) {
			return "a channel belongs to another call"
		}
		ctx, cancel := e.command()
		ch, err := e.port.Channel(ctx, id)
		cancel()
		if err != nil || ch.State != asterisk.StateUp {
			return "a channel is gone or not up"
		}
		l := &Leg{
			Channel: id, Role: sl.Role, Trunk: sl.Trunk, Number: sl.Number, State: LegUp,
			StartedAt: sl.Started, RingingAt: sl.Ringing, AnsweredAt: sl.Answered,
			e164: sl.E164, anonymous: sl.Anonymous, emergency: sl.Emergency, onTrunk: sl.OnTrunk, trunkDept: sl.TrunkDept,
			seat: sl.Seat, bridge: asterisk.BridgeID(s.Bridge),
		}
		if sl.DeviceID != "" {
			ctx, cancel := e.command()
			dev, err := e.cfg.Directory.DeviceByResource(ctx, EndpointPrefix+sl.DeviceID)
			cancel()
			if err != nil || dev.ID != sl.DeviceID {
				return "a device is no longer known"
			}
			l.Device = dev
		}
		legs = append(legs, l)
	}

	c := &Call{ID: s.Call, e: e, state: CallTalking, timers: map[string]*timer{}, segment: s.Seg, seq: s.Seq, holds: s.Holds,
		bridge: asterisk.BridgeID(s.Bridge), bridgeAlive: true, rec: CallRecord(s.Rec),
		personal: s.Flags.Personal, handedOn: s.Flags.HandedOn, helpLine: s.Flags.HelpLine, nameShown: s.Flags.NameShown,
		callerFor: s.Flags.CallerFor, shownNumber: s.Flags.ShownNumber, limitFor: s.Limit, emergencyFrom: s.EmergFrom}
	if s.Seg >= len(c.rec.Segments) {
		c.segment = -1
	}
	for _, l := range legs {
		l.call = c
		l.index = slices.IndexFunc(c.rec.Legs, func(r LegRecord) bool { return r.Channel == l.Channel })
		if l.index < 0 {
			l.index = len(c.rec.Legs)
			c.rec.Legs = append(c.rec.Legs, LegRecord{})
		}
		c.legs = append(c.legs, l)
		e.legs[l.Channel] = l
		c.syncLeg(l)
		if l.Role == RoleCaller {
			c.caller = l
		}
	}
	if c.caller == nil {
		c.caller = legs[0]
	}
	callee := legs[1]
	if string(legs[0].Channel) == s.Callee {
		callee = legs[0]
	}
	c.parties = []*Leg{c.caller, callee}
	if c.caller == callee {
		c.parties = legs
	}
	c.app = &Talk{Callee: callee}
	// The recording rules and other companions look at the call again,
	// as at an answer.
	c.companionsDue = true
	e.calls[c.ID] = c
	e.order = append(e.order, c)
	e.bridges[c.bridge] = c
	if c.rec.Emergency {
		c.markEmergency()
	} else if !s.LimitEnds.IsZero() && s.Limit > 0 {
		if left := s.LimitEnds.Sub(e.now()); left > 0 {
			c.limitFor = left
			c.startDurationLimit()
			c.limitFor = s.Limit
			c.limitEnds = s.LimitEnds
		} else {
			c.closeSegment(SegmentMaxDuration)
			c.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal)
			return ""
		}
	}
	c.Logger().Info("adopted a call that was up at the start", "legs", len(legs), "emergency", c.rec.Emergency)
	c.dirty = true
	c.publish(LiveCallChanged)
	c.save()
	return ""
}

// adoptBridgeKept reports whether the orphan clean-up must leave a bridge:
// one that holds a channel of an emergency call.
func (e *Engine) adoptBridgeKept(ctx context.Context, id asterisk.BridgeID) bool {
	br, err := e.port.Bridge(ctx, id)
	if errors.Is(err, asterisk.ErrNotFound) {
		return false
	}
	if err != nil {
		return true
	}
	for _, ch := range br.Channels {
		if e.isEmergencyChannel(ch) {
			return true
		}
	}
	return false
}
