package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Parking: shared parking slots on the call's own bridge.
//
// A slot is an internal number of the number space. What happens when a
// device reaches it depends on how:
//
//   - A blind transfer to the slot's number (a phone's REFER, a park key,
//     the API's park request) parks the other party: it stays in the
//     call's mixing bridge and hears the slot's music on hold, and the
//     transferring extension is the parker.
//   - Dialling the slot's number retrieves the call that has waited
//     longest there: the device's channel joins the parked call, as a
//     pickup does.
//
// Two codes do the same without a slot's number: ParkCode (*00* by
// default) followed by a slot's number, or alone for the first free slot,
// parks by blind transfer; dialled alone it rings until the phone turns
// its consultation call into an attended transfer, which the engine
// carries out as a blind transfer to the code. RetrieveCode (*10*) followed
// by a slot's number retrieves from that slot, followed by a slot's
// number, a star and an extension's number retrieves the call that
// extension parked there, and alone retrieves the call that has waited
// longest on any slot the caller may use.
//
// A call parked longer than the slot's timeout comes back: it rings the
// parker (or the slot's return destination) with the parked party's
// caller ID; when nobody answers, Config.Next decides, as for any call
// nobody answered.
//
// Each slot has a device state, Stasis:ext-<number>, for BLF keys: in use
// while a call waits there, not in use otherwise.

// The destination kinds of parking.
const (
	// DestinationParkSlot is a slot's number: a blind transfer parks, a
	// dialled call retrieves. Ref.ID is the slot's id.
	DestinationParkSlot DestinationKind = "park_slot"
	// DestinationParkCode is the park code: Ref.ID is a slot's id, or ""
	// for the first free slot.
	DestinationParkCode DestinationKind = "park"
	// DestinationRetrieveCode is the retrieve code: Ref.ID is a slot's id
	// or "", optionally followed by "/" and the number of the extension
	// that parked the call.
	DestinationRetrieveCode DestinationKind = "unpark"
)

// RoleRetrieve is a device's channel that took a parked call.
const RoleRetrieve LegRole = "retrieve"

// The errors of parking.
var (
	ErrParkFull       = errors.New("engine: the parking slot is full")
	ErrParkNotAllowed = errors.New("engine: the extension may not use this parking slot")
	ErrNotParked      = errors.New("engine: no call is parked there")
)

// DefaultParkTimeout is how long a call stays parked when its slot has
// no timeout of its own.
const DefaultParkTimeout = 3 * time.Minute

// ParkSlot is a shared parking slot.
type ParkSlot struct {
	ID           string
	Number       string
	Name         string
	DepartmentID string
	// Timeout is how long a call stays parked before it comes back. Zero
	// means DefaultParkTimeout.
	Timeout time.Duration
	// Capacity is how many calls the slot holds at once; zero means one.
	Capacity int
	// MusicClass is the music on hold class parked callers hear: the
	// slot's own or its department's; "" is the class of the call handling
	// settings.
	MusicClass string
	// Return is where a call goes when its time is up. The zero Ref rings
	// the parker.
	Return Ref
	// ReturnRing is how long the parker's devices ring for a call that
	// comes back; zero is the extension's own ring time.
	ReturnRing time.Duration
}

func (s ParkSlot) capacity() int {
	if s.Capacity <= 0 {
		return 1
	}
	return s.Capacity
}

func (s ParkSlot) timeout() time.Duration {
	if s.Timeout <= 0 {
		return DefaultParkTimeout
	}
	return s.Timeout
}

// ParkSource gives the slots. The engine asks it from its loop, so it
// must answer from memory.
type ParkSource interface {
	ParkSlots(ctx context.Context) ([]ParkSlot, error)
}

// StaticParkSlots is a ParkSource with a fixed list.
type StaticParkSlots []ParkSlot

// ParkSlots returns the list.
func (s StaticParkSlots) ParkSlots(context.Context) ([]ParkSlot, error) { return s, nil }

// Parking sets up shared parking. A nil *Parking in Config turns it off.
type Parking struct {
	Source ParkSource
	// MaxParked limits the calls parked on the whole server at once; zero
	// is no limit.
	MaxParked func() int
	// MayUse says whether an extension may park on and retrieve from a
	// slot. Nil allows the slot's own department, and every extension for
	// a slot without one.
	MayUse func(x Extension, s ParkSlot) bool
	// Speak plays the prompts (park.parked, park.empty); nil plays none.
	Speak Speaker
	// OnChange runs in the engine's loop after a call was parked or left
	// its slot, with the slot's calls now. It must not block.
	OnChange func(slot ParkSlot, calls []ParkedCall)
}

// ParkedCall is a call that waits on a slot.
type ParkedCall struct {
	CallID string
	SlotID string
	// Party is who waits; Parker the extension that parked the call.
	Party    Party
	Parker   Party
	ParkedAt time.Time
	// ReturnsAt is when the call comes back.
	ReturnsAt time.Time
}

// parkState is the engine's parking: the calls on each slot, oldest
// first.
type parkState struct {
	bySlot map[string][]*parkApp
}

func (p *Parking) mayUse(x Extension, s ParkSlot) bool {
	if p.MayUse != nil {
		return p.MayUse(x, s)
	}
	return s.DepartmentID == "" || s.DepartmentID == x.DepartmentID
}

func (e *Engine) parking() *parkState {
	if e.park == nil {
		e.park = &parkState{bySlot: map[string][]*parkApp{}}
	}
	return e.park
}

// slots returns the slots, sorted by number.
func (e *Engine) parkSlots() []ParkSlot {
	p := e.cfg.Parking
	if p == nil || p.Source == nil {
		return nil
	}
	ctx, cancel := e.command()
	defer cancel()
	list, err := p.Source.ParkSlots(ctx)
	if err != nil {
		e.log.Warn("could not read the parking slots", "err", err)
		return nil
	}
	out := append([]ParkSlot(nil), list...)
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out
}

func (e *Engine) parkSlot(id string) (ParkSlot, bool) {
	for _, s := range e.parkSlots() {
		if s.ID == id {
			return s, true
		}
	}
	return ParkSlot{}, false
}

func (e *Engine) parkedCount() int {
	n := 0
	for _, l := range e.parking().bySlot {
		n += len(l)
	}
	return n
}

// registerParking adds the destination kinds of parking to the registry.
func (e *Engine) registerParking() {
	if e.cfg.Parking == nil {
		return
	}
	for _, kind := range []DestinationKind{DestinationParkSlot, DestinationParkCode, DestinationRetrieveCode} {
		e.dests.Register(kind, ResolverFunc(e.resolvePark))
	}
}

// inTransfer reports whether a destination is being resolved for a blind
// transfer of an answered call of two (Call.blindTransfer resolves before
// it lets the transferring party go).
func (c *Call) inTransfer() bool {
	return !c.ended && c.state == CallTalking && len(c.parties) == 2
}

// freshDeviceCall reports whether the call is a device's own call that
// has not been answered: someone dialled the number.
func (c *Call) freshDeviceCall() bool {
	return !c.ended && c.rec.AnsweredAt.IsZero() && c.caller != nil && c.caller.Device.ID != "" && len(c.legs) == 1
}

func (e *Engine) resolvePark(c *Call, ref Ref) (Application, error) {
	switch {
	case c.TakingOver() && ref.Kind == DestinationParkSlot:
		// A call parked at a restart goes back on its slot (#2016). Slots
		// that cannot be read yet make the takeover wait.
		ctx, cancel := e.command()
		_, err := e.cfg.Parking.Source.ParkSlots(ctx)
		cancel()
		if err != nil {
			return nil, ErrNotReady
		}
		s, ok := e.parkSlot(ref.ID)
		if !ok || !c.bridgeAlive {
			return nil, ErrUnknown
		}
		return &parkApp{slot: s}, nil
	case c.inTransfer() && ref.Kind != DestinationRetrieveCode:
		return e.parkFor(c, ref)
	case c.freshDeviceCall() && ref.Kind == DestinationParkCode:
		// A consultation call to the park code: it rings until the
		// phone completes the attended transfer, which the engine turns
		// into a blind transfer to the code.
		return &parkWait{}, nil
	case c.freshDeviceCall():
		slotID, by, _ := strings.Cut(ref.ID, "/")
		return &retrieveApp{slotID: slotID, by: by}, nil
	}
	return nil, ErrParkNotAllowed
}

// parkFor picks the slot a transfer parks on: the one ref names, or the
// first slot with room the parties may use. It refuses the transfer when
// there is none, so the phone keeps its call.
func (e *Engine) parkFor(c *Call, ref Ref) (Application, error) {
	p := e.cfg.Parking
	if max := 0; p.MaxParked != nil {
		if max = p.MaxParked(); max > 0 && e.parkedCount() >= max {
			return nil, ErrParkFull
		}
	}
	exts := c.partyExtensions()
	allowed := func(s ParkSlot) bool {
		for _, x := range exts {
			if p.mayUse(x, s) {
				return true
			}
		}
		return false
	}
	room := func(s ParkSlot) bool { return len(e.parking().bySlot[s.ID]) < s.capacity() }
	if ref.ID != "" {
		s, ok := e.parkSlot(ref.ID)
		switch {
		case !ok:
			return nil, ErrUnknown
		case !allowed(s):
			return nil, ErrParkNotAllowed
		case !room(s):
			return nil, ErrParkFull
		}
		return &parkApp{slot: s}, nil
	}
	for _, s := range e.parkSlots() {
		if allowed(s) && room(s) {
			return &parkApp{slot: s}, nil
		}
	}
	return nil, ErrParkFull
}

// partyExtensions returns the extensions of the call's parties.
func (c *Call) partyExtensions() []Extension {
	var out []Extension
	ctx, cancel := c.e.command()
	defer cancel()
	for _, l := range c.parties {
		if l.Device.ExtensionID == "" {
			continue
		}
		if x, err := c.Directory().Extension(ctx, l.Device.ExtensionID); err == nil {
			out = append(out, x)
		}
	}
	return out
}

// parkApp is a parked call: the waiting party in the call's bridge with
// music on hold, until someone retrieves it or its time is up.
type parkApp struct {
	slot     ParkSlot
	parker   Extension
	parkedAt time.Time
	// returnsAt is when the call comes back.
	returnsAt time.Time
	call      *Call
	gone      bool
	// legs is how many legs the call had as it left the slot.
	legs int
	// unreached is when the call first came back and no phone could be reached,
	// zero before: it waits on its slot from then on, unreachedFor at most.
	unreached time.Time
}

// While no phone of whoever a parked call comes back to can be reached, it stays on
// its slot and comes back every unreachedEvery, for unreachedFor at most (#3014).
const (
	unreachedEvery = time.Minute
	unreachedFor   = 10 * time.Minute
)

// parkAgain is how long a call waits on its slot again after Asterisk made no
// channel for its return.
const parkAgain = 10 * time.Second

func (a *parkApp) Name() string { return "park" }

// KeepsBridgeMusic: the caller waits here with the music (BridgeMusicKeeper).
func (a *parkApp) KeepsBridgeMusic() bool { return true }

func (a *parkApp) Enter(c *Call) {
	a.call = c
	first := a.parkedAt.IsZero()
	if first {
		a.parkedAt = c.e.now()
		a.returnsAt = a.parkedAt.Add(a.slot.timeout())
	}
	// The transferring leg left with the result "transferred": that
	// extension parked the call.
	for i := len(c.legs) - 1; i >= 0; i-- {
		l := c.legs[i]
		if l.Result == LegTransferred && l.Device.ExtensionID != "" {
			ctx, cancel := c.e.command()
			if x, err := c.Directory().Extension(ctx, l.Device.ExtensionID); err == nil {
				a.parker = x
			} else {
				a.parker = Extension{ID: l.Device.ExtensionID}
			}
			cancel()
			break
		}
	}
	// A parked call that comes back does not also ring the parker as a
	// transfer that was not answered.
	c.afterGiveUp, c.rebounds, c.offSlot = nil, nil, nil
	c.state = CallRouting
	// The transfer started the call handling's music; a slot with a class
	// of its own (its department's music) switches to it.
	switch {
	case !first && c.bridgeMOH:
		// Back on its slot: the music has played on
	case a.slot.MusicClass != "":
		c.musicInBridge(a.slot.MusicClass)
	case !c.bridgeMOH:
		c.startBridgeMOH()
	}
	if first || !c.reopenPark(a.parker.ID) {
		c.openSegment("park", a.parker.ID, "")
	}
	st := c.e.parking()
	st.bySlot[a.slot.ID] = append(st.bySlot[a.slot.ID], a)
	slices.SortStableFunc(st.bySlot[a.slot.ID], func(x, y *parkApp) int { return x.parkedAt.Compare(y.parkedAt) })
	c.After("park", a.returnsAt.Sub(c.e.now()))
	c.Logger().Info("parked", "slot", a.slot.Number, "parker", a.parker.Number)
	c.e.parkChanged(a.slot)
	c.publish(LiveCallChanged)
}

func (a *parkApp) Event(c *Call, leg *Leg, ev asterisk.Event) {}

// Timer brings the call back when its time is up.
func (a *parkApp) Timer(c *Call, name string) {
	if name != "park" {
		return
	}
	c.closeSegment("timeout")
	var app Application
	ret := a.slot.Return
	if !ret.IsZero() && !c.MayReachFrom(a.slot.DepartmentID, Ref{Kind: ret.Kind, ID: ret.ID}) {
		// The slot's return lies in another company (#1783): the call
		// rings the parker instead, as a slot without one does.
		c.Logger().Warn("the park slot's return lies in another company", "slot", a.slot.Number, "kind", ret.Kind, "id", ret.ID)
		ret = Ref{}
	}
	if !ret.IsZero() {
		dest := Destination{Kind: ret.Kind, ID: ret.ID}
		if dest.Kind == DestinationExtension {
			ctx, cancel := c.e.command()
			if x, err := c.Directory().Extension(ctx, dest.ID); err == nil {
				dest.Extension, dest.Number = x, x.Number
			}
			cancel()
		}
		c.dest = dest
		app = c.e.cfg.Route(c, dest)
	} else if a.parker.ID != "" {
		ring := a.slot.ReturnRing
		if ring <= 0 {
			ring = a.parker.RingTimeout
		}
		if ring <= 0 {
			ring = c.e.cfg.RingTimeout
		}
		c.dest = Destination{Kind: DestinationExtension, ID: a.parker.ID, Number: a.parker.Number, Extension: a.parker}
		app = NewRingExtension(a.parker, ring)
	}
	if app == nil {
		c.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal)
		return
	}
	c.Logger().Info("a parked call comes back", "slot", a.slot.Number, "to", c.dest.Kind, "id", c.dest.ID)
	a.rings(c, app)
}

// rings takes the call off its slot into app, which rings somebody. A call that is
// back in the same step never left, for the slot's lamp and the lists.
func (a *parkApp) rings(c *Call, app Application) {
	c.offSlot, a.legs = a, len(c.legs)
	c.e.parkLater = map[string]ParkSlot{}
	c.Enter(app)
	changed := c.e.parkLater
	c.e.parkLater = nil
	for _, s := range changed {
		c.e.parkChanged(s)
	}
}

// reopenPark goes on with the park segment that was closed in this moment, when the
// call is back on its slot and nobody rang.
func (c *Call) reopenPark(parker string) bool {
	i := len(c.rec.Segments) - 1
	if i < 0 || c.segment >= 0 {
		return false
	}
	s := &c.rec.Segments[i]
	if s.Kind != "park" || s.ExtensionID != parker || !s.EndedAt.Equal(c.e.now()) {
		return false
	}
	s.EndedAt, s.Result = time.Time{}, ""
	c.segment, c.dirty = i, true
	return true
}

// back puts the call on its slot again when the ringing that took it off could
// not be made: Asterisk made no channel, or the phones could not be read. Whoever
// waits keeps hearing the music, and the return is tried again (#2995). It reports
// false when a phone was dialled: then nobody took the call.
func (a *parkApp) back(c *Call, outcome Outcome) bool {
	c.offSlot = nil
	if !c.noChannelSince(a.legs) && !(outcome == OutcomeFailed && len(c.legs) == a.legs) {
		return false
	}
	c.Logger().Warn("a parked call could not come back; it waits on its slot again", "slot", a.slot.Number, "outcome", outcome)
	a.again(c, c.e.now().Add(parkAgain), a.unreached)
	return true
}

// again puts the call on its slot once more until returnsAt.
func (a *parkApp) again(c *Call, returnsAt, unreached time.Time) {
	c.dest = Destination{Kind: DestinationParkSlot, ID: a.slot.ID, Number: a.slot.Number}
	c.Enter(&parkApp{slot: a.slot, parker: a.parker, parkedAt: a.parkedAt, returnsAt: returnsAt, unreached: unreached})
}

// stays puts the call on its slot again when no phone could be reached and nothing
// else, such as voicemail, takes it. It reports false when a phone rang, and once the
// call has come back for unreachedFor.
func (a *parkApp) stays(c *Call, outcome Outcome) bool {
	now := c.e.now()
	rang := slices.ContainsFunc(c.legs[min(a.legs, len(c.legs)):], func(l *Leg) bool { return !l.RingingAt.IsZero() || !l.AnsweredAt.IsZero() })
	since := a.unreached
	if since.IsZero() {
		since = now
	}
	if outcome != OutcomeUnavailable || rang || !c.bridgeAlive || c.caller == nil || c.caller.Gone || now.Sub(since) >= unreachedFor {
		return false
	}
	if !c.backToMusic() {
		return false
	}
	if a.returnsAt.After(now) {
		// Somebody was to take it before its time was up
		a.again(c, a.returnsAt, a.unreached)
		return true
	}
	c.Logger().Warn("a parked call came back and no phone can be reached; it stays on its slot", "slot", a.slot.Number, "since", since)
	a.again(c, now.Add(unreachedEvery), since)
	return true
}

// Leave takes the call off its slot.
func (a *parkApp) Leave(c *Call) {
	if a.gone {
		return
	}
	a.gone = true
	st := c.e.parking()
	list := st.bySlot[a.slot.ID]
	for i, p := range list {
		if p == a {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(st.bySlot, a.slot.ID)
	} else {
		st.bySlot[a.slot.ID] = list
	}
	if c.caller != nil && c.caller.Gone {
		c.closeSegment("hung_up")
	}
	c.e.parkChanged(a.slot)
}

// backToMusic has the caller in the call's bridge, where the music plays: the way
// back may have taken them out of it. After a restart the engine does not know, and
// asks: Asterisk ends the music for somebody who is added to the bridge they are in.
func (c *Call) backToMusic() bool {
	if c.caller.bridge == c.bridge {
		return true
	}
	ctx, cancel := c.e.command()
	br, err := c.e.port.Bridge(ctx, c.bridge)
	cancel()
	if err == nil && slices.Contains(br.Channels, c.caller.Channel) {
		c.caller.bridge = c.bridge
		return true
	}
	if err != nil || c.addToBridge(c.caller) != nil {
		return false
	}
	c.stopBridgeMOH() // it begins again as the call is on its slot (Enter)
	return true
}

// parkTakeover is a parked call's part of the adoption snapshot.
type parkTakeover struct {
	Parker   string    `json:"parker,omitempty"`
	ParkedAt time.Time `json:"parked_at"`
	// ReturnsAt and Unreached are parkApp's, of a call that came back and is on
	// its slot again.
	ReturnsAt time.Time `json:"returns_at,omitzero"`
	Unreached time.Time `json:"unreached,omitzero"`
}

// TakeoverSnapshot hands a parked call over a restart (AppTakeover): the
// caller waits in the call's bridge, where Asterisk keeps playing the
// slot's music.
func (a *parkApp) TakeoverSnapshot() (Ref, []byte, []*Leg, bool) {
	c := a.call
	if a.gone || c == nil || !c.bridgeAlive {
		return Ref{}, nil, nil, false
	}
	b, err := json.Marshal(parkTakeover{Parker: a.parker.ID, ParkedAt: a.parkedAt, ReturnsAt: a.returnsAt, Unreached: a.unreached})
	if err != nil {
		return Ref{}, nil, nil, false
	}
	return Ref{Kind: DestinationParkSlot, ID: a.slot.ID}, b, nil, true
}

// Resume puts a call that was parked at a restart back on its slot. Its
// time runs on from when it was parked, and when it is up the call comes
// back as it would have: to the slot's return, or ringing the parker.
func (a *parkApp) Resume(c *Call, state []byte, _ []*Leg) {
	var st parkTakeover
	if json.Unmarshal(state, &st) != nil || st.ParkedAt.IsZero() {
		st.ParkedAt = c.e.now()
	}
	a.call, a.parkedAt = c, st.ParkedAt
	a.unreached, a.returnsAt = st.Unreached, a.parkedAt.Add(a.slot.timeout())
	if st.ReturnsAt.After(a.returnsAt) {
		a.returnsAt = st.ReturnsAt
	}
	if st.Parker != "" {
		ctx, cancel := c.e.command()
		if x, err := c.Directory().Extension(ctx, st.Parker); err == nil {
			a.parker = x
		} else {
			a.parker = Extension{ID: st.Parker}
		}
		cancel()
	}
	c.afterGiveUp, c.rebounds = nil, nil
	c.state = CallRouting
	// The music plays on in the call's bridge
	c.bridgeMOH = true
	if c.SegmentKind() != "park" {
		c.openSegment("park", a.parker.ID, "")
	}
	ps := c.e.parking()
	ps.bySlot[a.slot.ID] = append(ps.bySlot[a.slot.ID], a)
	list := ps.bySlot[a.slot.ID]
	slices.SortStableFunc(list, func(x, y *parkApp) int { return x.parkedAt.Compare(y.parkedAt) })
	c.After("park", max(a.returnsAt.Sub(c.e.now()), 0))
	// A slot holds no more calls than it takes: the calls parked last
	// keep it, the earlier ones come back now as their time would
	for _, old := range list[:max(len(list)-a.slot.capacity(), 0)] {
		old.call.Logger().Warn("a parked call found its slot taken after a restart; it comes back", "slot", a.slot.Number)
		old.call.After("park", 0)
	}
	c.Logger().Info("a parked call is parked again after a restart", "slot", a.slot.Number, "parker", a.parker.Number)
	c.e.parkChanged(a.slot)
}

var _ AppTakeover = (*parkApp)(nil)

func (a *parkApp) parked() ParkedCall {
	c := a.call
	pc := ParkedCall{CallID: c.ID, SlotID: a.slot.ID, ParkedAt: a.parkedAt, ReturnsAt: a.returnsAt}
	// An outside caller who hid their number shows neither number nor
	// name: lists of parked calls reach more people than the phones that
	// rang, and the carrier's name of a hidden caller stays hidden too, as
	// in LineCaller
	if c.caller != nil && !c.caller.anonymous {
		pc.Party = c.partyOf(c.caller)
	}
	pc.Parker = Party{ExtensionID: a.parker.ID, Extension: a.parker.Number, Name: a.parker.Name}
	return pc
}

// musicInBridge plays music on hold of class into the call's bridge,
// switching from another class when one plays.
func (c *Call) musicInBridge(class string) {
	if !c.bridgeAlive {
		return
	}
	if c.bridgeMOH {
		c.stopBridgeMOH()
	}
	if err := c.Do("start music on hold", func(ctx context.Context, p asterisk.Port) error {
		return p.StartBridgeMOH(ctx, c.bridge, class)
	}); err == nil {
		c.bridgeMOH = true
	}
}

// parkChanged sets the slot's lamp and tells OnChange.
func (e *Engine) parkChanged(s ParkSlot) {
	if e.parkLater != nil {
		e.parkLater[s.ID] = s
		return
	}
	list := e.parking().bySlot[s.ID]
	state := asterisk.DeviceNotInUse
	if len(list) > 0 {
		state = asterisk.DeviceInUse
	}
	e.setDeviceState(ParkLamp(s.Number), state)
	if p := e.cfg.Parking; p != nil && p.OnChange != nil {
		calls := make([]ParkedCall, 0, len(list))
		for _, a := range list {
			calls = append(calls, a.parked())
		}
		p.OnChange(s, calls)
	}
}

// ParkLamp is the name of a slot's device state without Asterisk's
// "Stasis:" prefix: the same name a hint of the slot's number follows
// (astconf.CustomStateName).
func ParkLamp(number string) string { return "ext-" + number }

// syncParkLamps sets every slot's lamp, after a connect.
func (e *Engine) syncParkLamps() {
	if e.cfg.Parking == nil {
		return
	}
	for _, s := range e.parkSlots() {
		state := asterisk.DeviceNotInUse
		if len(e.parking().bySlot[s.ID]) > 0 {
			state = asterisk.DeviceInUse
		}
		e.setDeviceState(ParkLamp(s.Number), state)
	}
}

// parkWait is a call to the park code alone: it rings while the phone
// holds its other call, so the phone can complete an attended transfer
// to the code. The engine carries that out as a blind transfer to the
// number this call rang, which parks the other call.
type parkWait struct{}

func (w *parkWait) Name() string { return "park_wait" }

// KeepsBridgeMusic: the caller waits here with the music (BridgeMusicKeeper).
func (w *parkWait) KeepsBridgeMusic() bool { return true }
func (w *parkWait) Enter(c *Call) {
	caller := c.caller.Channel
	c.Do("ring caller", func(ctx context.Context, p asterisk.Port) error { return p.Ring(ctx, caller) })
	c.After("park_wait", 30*time.Second)
}
func (w *parkWait) Event(c *Call, leg *Leg, ev asterisk.Event) {}
func (w *parkWait) Timer(c *Call, name string) {
	c.End(OutcomeNothingToPickUp, EndedBySystem, asterisk.CauseNormal)
}
func (w *parkWait) Leave(c *Call) {}

// retrieveApp is a device's call to a slot's number or the retrieve code:
// its channel takes the parked call, or it hears that nothing waits.
type retrieveApp struct {
	slotID   string
	by       string
	playback asterisk.PlaybackID
}

func (r *retrieveApp) Name() string { return "retrieve" }

// KeepsBridgeMusic: the caller waits here with the music (BridgeMusicKeeper).
func (r *retrieveApp) KeepsBridgeMusic() bool { return true }

func (r *retrieveApp) Enter(c *Call) {
	e := c.e
	ctx, cancel := e.command()
	from, err := c.Directory().Extension(ctx, c.caller.Device.ExtensionID)
	cancel()
	if err != nil {
		from = Extension{ID: c.caller.Device.ExtensionID}
	}
	target, refused := e.findParked(from, r.slotID, r.by)
	if target == nil {
		outcome := OutcomeNothingToPickUp
		if refused {
			outcome = OutcomePickupRefused
		}
		r.empty(c, outcome)
		return
	}
	if !e.retrieve(c, target) {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
	}
}

// empty tells the caller that nothing waits, then ends the call.
func (r *retrieveApp) empty(c *Call, outcome Outcome) {
	p := c.e.cfg.Parking
	if p != nil && p.Speak != nil && c.Answer() == nil {
		if r.playback = c.speak(p.Speak, c.caller, Say{Key: "park.empty"}); r.playback != "" {
			c.rec.Outcome = outcome
			return
		}
	}
	c.End(outcome, EndedBySystem, asterisk.CauseUnallocated)
}

func (r *retrieveApp) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if f, ok := ev.(asterisk.PlaybackFinished); ok && f.Playback.ID == r.playback && r.playback != "" {
		c.End(c.rec.Outcome, EndedBySystem, asterisk.CauseNormal)
	}
}
func (r *retrieveApp) Timer(c *Call, name string) {}
func (r *retrieveApp) Leave(c *Call)              {}

// findParked finds the parked call an extension retrieves: on slotID (or
// any slot it may use when empty), parked by the extension numbered by
// (or any), the one that has waited longest. refused is set when a call
// waits there but the extension may not take it.
func (e *Engine) findParked(from Extension, slotID, by string) (*parkApp, bool) {
	p := e.cfg.Parking
	var best *parkApp
	refused := false
	for _, s := range e.parkSlots() {
		if slotID != "" && s.ID != slotID {
			continue
		}
		// A slot the caller may not use refuses whether or not a call
		// waits there, so the refusal says nothing about the slot (#352);
		// a retrieval of any slot passes over it
		if !p.mayUse(from, s) {
			refused = refused || slotID != ""
			continue
		}
		for _, a := range e.parking().bySlot[s.ID] {
			if by != "" && a.parker.Number != by {
				continue
			}
			if best == nil || a.parkedAt.Before(best.parkedAt) {
				best = a
			}
		}
	}
	return best, best == nil && refused
}

// retrieve moves the caller's channel of c into the parked call and
// connects it there. c was never published, so it disappears. It reports
// false when the channel could not be answered.
func (e *Engine) retrieve(c *Call, a *parkApp) bool {
	t := a.call
	if !e.takeChannel(c, t, RoleRetrieve) {
		return false
	}
	leg := t.legs[len(t.legs)-1]
	t.closeSegment("retrieved")
	t.Logger().Info("retrieved from a parking slot", "slot", a.slot.Number, "device", leg.Device.ID)
	t.Connect(leg)
	return true
}

// takeChannel answers c's caller channel and moves it into t with role.
// c ends without a record of its own.
func (e *Engine) takeChannel(c, t *Call, role LegRole) bool {
	leg := c.caller
	if err := c.Do("answer", func(ctx context.Context, p asterisk.Port) error {
		return p.Answer(ctx, leg.Channel)
	}); err != nil {
		return false
	}
	if c.app != nil {
		old := c.app
		c.app = nil
		old.Leave(c)
	}
	c.cancelTimers()
	delete(e.calls, c.ID)
	for i, oc := range e.order {
		if oc == c {
			e.order = append(e.order[:i:i], e.order[i+1:]...)
			break
		}
	}
	c.ended = true
	leg.Role = role
	leg.State = LegNew
	t.addLeg(leg)
	leg.up(e.now())
	t.syncLeg(leg)
	return true
}

// Parked lists the calls parked now, by slot id, oldest first.
func (e *Engine) Parked(ctx context.Context) (map[string][]ParkedCall, error) {
	out := make(chan map[string][]ParkedCall, 1)
	if !e.post(func() {
		m := map[string][]ParkedCall{}
		for id, list := range e.parking().bySlot {
			for _, a := range list {
				m[id] = append(m[id], a.parked())
			}
		}
		out <- m
	}) {
		return nil, ErrStopped
	}
	select {
	case m := <-out:
		return m, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-e.done:
		return nil, ErrStopped
	}
}

// Park parks the other party of an extension's call on a slot (slotID "",
// the first free slot it may use) by a blind transfer to the slot's
// number, and returns where it waits.
func (e *Engine) Park(ctx context.Context, callID, extensionID, slotID string, opts ...ControlOption) (ParkedCall, error) {
	var parked ParkedCall
	err := e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error {
		if e.cfg.Parking == nil {
			return ErrParkNotAllowed
		}
		if err := c.mayControl(l); err != nil {
			return err
		}
		app, err := e.parkFor(c, Ref{Kind: DestinationParkCode, ID: slotID})
		if err != nil {
			return err
		}
		slot := app.(*parkApp).slot
		if err := c.blindTransfer(l, slot.Number, false); err != nil {
			return err
		}
		if pa, ok := c.app.(*parkApp); ok {
			parked = pa.parked()
			return nil
		}
		return ErrParkFull
	}, opts...)
	return parked, err
}

// RetrieveParked hands a parked call to an extension: its devices ring
// with the parked party's caller ID, and the first to answer talks with
// it. This is the API's retrieve, for a person whose phone does not dial
// the slot (the web caller, a click in the console).
func (e *Engine) RetrieveParked(ctx context.Context, extensionID, callID string) error {
	out := make(chan error, 1)
	if !e.post(func() {
		out <- e.retrieveTo(extensionID, callID)
		e.saveDirty()
	}) {
		return ErrStopped
	}
	select {
	case err := <-out:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-e.done:
		return ErrStopped
	}
}

func (e *Engine) retrieveTo(extensionID, callID string) error {
	var target *parkApp
	for _, list := range e.parking().bySlot {
		for _, a := range list {
			if a.call.ID == callID {
				target = a
			}
		}
	}
	if target == nil || e.cfg.Parking == nil {
		return ErrNotParked
	}
	ctx, cancel := e.command()
	x, err := e.cfg.Directory.Extension(ctx, extensionID)
	cancel()
	if err != nil {
		return err
	}
	if !e.cfg.Parking.mayUse(x, target.slot) {
		return ErrParkNotAllowed
	}
	t := target.call
	ring := x.RingTimeout
	if ring <= 0 {
		ring = e.cfg.RingTimeout
	}
	t.closeSegment("retrieved")
	t.dest = Destination{Kind: DestinationExtension, ID: x.ID, Number: x.Number, Extension: x}
	t.Logger().Info("a parked call rings an extension that retrieves it", "slot", target.slot.Number, "extension", x.Number)
	target.rings(t, NewRingExtension(x, ring))
	return nil
}

// ParkCodes are the dial codes of parking. Empty turns a code off.
type ParkCodes struct {
	// Park followed by a slot's number parks on that slot, alone on the
	// first free one (by blind transfer).
	Park string
	// Retrieve followed by a slot's number retrieves from it, followed by
	// a slot's number, "*" and an extension's number retrieves the call
	// that extension parked, alone the call that waited longest.
	Retrieve string
}

// DefaultParkCodes are 3CX's codes in NeoPBX's form.
var DefaultParkCodes = ParkCodes{Park: "*00*", Retrieve: "*10*"}

// ResolveParkNumber says which parking destination a dialled number is:
// a slot's number, or one of the codes with what follows it. A code with
// a slot number no slot has is no destination.
func ResolveParkNumber(number string, codes ParkCodes, slots []ParkSlot) (Ref, bool) {
	slotID := func(n string) (string, bool) {
		for _, s := range slots {
			if s.Number == n {
				return s.ID, true
			}
		}
		return "", false
	}
	if id, ok := slotID(number); ok {
		return Ref{Kind: DestinationParkSlot, ID: id}, true
	}
	if codes.Park != "" && strings.HasPrefix(number, codes.Park) {
		rest := number[len(codes.Park):]
		if rest == "" {
			return Ref{Kind: DestinationParkCode}, true
		}
		if id, ok := slotID(rest); ok {
			return Ref{Kind: DestinationParkCode, ID: id}, true
		}
		return Ref{}, false
	}
	if codes.Retrieve != "" && strings.HasPrefix(number, codes.Retrieve) {
		rest := number[len(codes.Retrieve):]
		if rest == "" {
			return Ref{Kind: DestinationRetrieveCode}, true
		}
		slot, by, _ := strings.Cut(rest, "*")
		id, ok := slotID(slot)
		if !ok {
			return Ref{}, false
		}
		if by != "" {
			id += "/" + by
		}
		return Ref{Kind: DestinationRetrieveCode, ID: id}, true
	}
	return Ref{}, false
}
