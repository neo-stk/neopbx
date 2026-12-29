package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Calling people into a conference room (docs/conferences.md): an
// extension, or a number outside.
//
// A number goes out as a call of the person who asks for it: their
// extension's outbound rules, refused ranges, allowed countries, call
// limits and caller ID decide, and it counts for them. An emergency number
// and a help line are never called into a room. Whoever answers outside
// hears that they are called into a conference and presses a key to join,
// so a mailbox that takes the call never talks to the room.

// The errors of calling a number into a room.
var (
	// ErrConferenceNumber: only a person or an outside number can be
	// called into a room.
	ErrConferenceNumber = errors.New("engine: this number cannot be called into a conference")
	// ErrConferenceNoRoute: the outbound rules do not allow the number, or
	// no line can take the call.
	ErrConferenceNoRoute = errors.New("engine: the rules do not allow this number")
	// ErrConferenceNotOpen: the room is not open now, so nobody is called.
	ErrConferenceNotOpen = errors.New("engine: the conference is not open")
	// ErrConferenceLimited: a call limit refuses the call.
	ErrConferenceLimited = errors.New("engine: a call limit refuses the call")
)

// ConferenceCalling is the state of a person who is called into a room and
// is not in it.
type ConferenceCalling string

// The states. A person who answered and joined is a member instead.
const (
	ConferenceRinging     ConferenceCalling = "ringing"
	ConferenceNoAnswer    ConferenceCalling = "no_answer"
	ConferenceBusy        ConferenceCalling = "busy"
	ConferenceDeclined    ConferenceCalling = "declined"
	ConferenceUnavailable ConferenceCalling = "unavailable"
	// ConferenceLeft: they were in the room and hung up.
	ConferenceLeft ConferenceCalling = "left"
	// ConferenceRefused and ConferenceLimited: a schedule could not call
	// them, because the rules of whoever set it up do not allow it or a
	// limit was reached.
	ConferenceRefused ConferenceCalling = "refused"
	ConferenceLimited ConferenceCalling = "limited"
)

// conferenceCalleeShown is how long a room shows someone who did not come
// in, or left.
const conferenceCalleeShown = 10 * time.Minute

// The key a person called from outside joins with, and how often and how
// long they are asked.
const (
	conferenceJoinKey   = "1"
	conferenceJoinWait  = 8 * time.Second
	conferenceJoinTries = 3
)

// ConferenceCallee is a person called into a room who is not in it.
type ConferenceCallee struct {
	CallID string
	Party  Party
	Role   ConferenceRole
	State  ConferenceCalling
}

// ConferenceCall asks for a person in a room: an extension, or a number
// called with the rights of another extension.
type ConferenceCall struct {
	ExtensionID string
	Number      string
	// AsExtensionID is whose rules, limits and caller ID the number goes
	// out with.
	AsExtensionID string
	// Name is what the room shows for a number, "" for the number.
	Name string
	Role ConferenceRole
	// Scheduled: a schedule asks, so nobody hears why someone was not
	// called: the room shows them with the reason.
	Scheduled bool
}

// confCallee is a person called into a room, from the call until the room
// forgets them.
type confCallee struct {
	ConferenceCallee
	joined bool
	forget *timer
}

// ConferenceCallIn calls a person into a room and returns the call's id
// once they ring.
func (e *Engine) ConferenceCallIn(ctx context.Context, roomID string, req ConferenceCall) (string, error) {
	return inLoop(ctx, e, func() (string, error) {
		if e.cfg.Conferences == nil {
			return "", ErrUnknown
		}
		room, err := e.conferenceRoom(roomID)
		if err != nil {
			return "", err
		}
		if req.Role == "" {
			req.Role = ConferenceParticipant
		}
		if !room.open(e.now()) {
			return "", ErrConferenceNotOpen
		}
		if e.confTaken(room.ID) >= room.size() {
			if req.Scheduled {
				e.confNotCalled(room, req, ErrConferenceFull)
			}
			return "", ErrConferenceFull
		}
		var id string
		if req.ExtensionID != "" {
			id, err = e.inviteCall(room, req.ExtensionID, req.Role)
		} else {
			id, err = e.callNumberIn(room, req)
		}
		if err != nil && req.Scheduled {
			e.confNotCalled(room, req, err)
		}
		return id, err
	})
}

// confNotCalled shows a person a schedule could not call.
func (e *Engine) confNotCalled(room ConferenceRoom, req ConferenceCall, err error) {
	state := ConferenceRefused
	switch {
	case errors.Is(err, ErrNoDevice):
		state = ConferenceUnavailable
	case errors.Is(err, ErrConferenceLimited), errors.Is(err, ErrConferenceFull):
		state = ConferenceLimited
	case errors.Is(err, ErrConferenceNumber):
		// Nothing keeps the number of a help line (decision P86)
		return
	}
	party := Party{Number: req.Number, Name: req.Name}
	if req.ExtensionID != "" {
		ctx, cancel := e.command()
		defer cancel()
		x, xerr := e.cfg.Directory.Extension(ctx, req.ExtensionID)
		if xerr != nil {
			return
		}
		party = Party{ExtensionID: x.ID, Extension: x.Number, Name: x.Name, Number: x.Number}
	}
	p := e.confShowCallee(room, ConferenceCallee{CallID: e.cfg.NewID(), Party: party, Role: req.Role, State: state})
	e.confForget(room, p)
	e.confPublishRoom(room)
}

// confTaken counts the people in a room and those who ring for it.
func (e *Engine) confTaken(roomID string) int {
	n := 0
	if r := e.confs().rooms[roomID]; r != nil {
		n = len(r.members)
	}
	for _, p := range e.confs().callees[roomID] {
		if p.State == ConferenceRinging && !p.joined {
			n++
		}
	}
	return n
}

// callNumberIn calls a number into a room for req.AsExtensionID.
func (e *Engine) callNumberIn(room ConferenceRoom, req ConferenceCall) (string, error) {
	ctx, cancel := e.command()
	defer cancel()
	u, err := e.cfg.Directory.Extension(ctx, req.AsExtensionID)
	if err != nil {
		return "", err
	}
	routing, err := e.routing(ctx)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrConferenceNoRoute, err)
	}
	d, err := e.decideCallIn(ctx, routing, u, req.Number)
	switch {
	case errors.Is(err, ErrConferenceNumber):
		return "", err
	case err != nil:
		return "", fmt.Errorf("%w: %v", ErrConferenceNoRoute, err)
	case d.Kind == DecideInternal:
		if d.Destination.Kind != DestinationExtension {
			return "", ErrConferenceNumber
		}
		return e.inviteCall(room, d.Destination.Extension.ID, req.Role)
	case d.Kind != DecideOutbound:
		return "", ErrConferenceNoRoute
	}
	if id := e.confRingingFor(room.ID, Party{Number: d.Number}); id != "" {
		return id, nil
	}
	c := &Call{ID: e.cfg.NewID(), e: e, state: CallRinging, timers: map[string]*timer{}, segment: -1}
	c.rec = CallRecord{ID: c.ID, StartedAt: e.now(), Direction: DirectionOutbound, DepartmentID: u.DepartmentID,
		From: Party{ExtensionID: u.ID, Extension: u.Number, Name: u.Name}, To: Party{Number: d.Number, Name: req.Name}}
	c.precall = true
	// The room places this call, not the person's phone
	c.handedOn = true
	if why := c.outsideRefusal(u, d.Number, nil); why != "" {
		return "", fmt.Errorf("%w: %s", ErrConferenceLimited, why)
	}
	app := &confDial{room: room, role: req.Role, number: true, trunks: d.Trunks, anonymous: d.Anonymous, tones: d.Tones}
	e.calls[c.ID] = c
	e.order = append(e.order, c)
	c.app = app
	if err := app.dialNext(c); err != nil {
		if c.caller == nil {
			delete(e.calls, c.ID)
			e.order = e.order[:len(e.order)-1]
		} else {
			c.End(OutcomeTrunksFailed, EndedBySystem, asterisk.CauseCongestion)
		}
		return "", err
	}
	c.openSegment("ring", "", "")
	c.publish(LiveCallStarted)
	c.save()
	e.confCalled(room, c, Party{Number: d.Number, Name: req.Name}, req.Role)
	return c.ID, nil
}

// RouteCallIn is Route for a number that is called into a conference room
// or a meeting for an extension; ErrConferenceNumber for an emergency
// number or a help line, which never are.
func (e *Engine) RouteCallIn(ctx context.Context, extensionID, number string) (Decision, error) {
	u, err := e.cfg.Directory.Extension(ctx, extensionID)
	if err != nil {
		return Decision{}, fmt.Errorf("engine: %w", err)
	}
	r, err := e.routing(ctx)
	if err != nil {
		return Decision{}, err
	}
	return e.decideCallIn(ctx, r, u, number)
}

// decideCallIn is Decide for a number called into a conference for u. The
// person's phones may stand in other countries: a number that calls the
// emergency service or a help line from any of them answers
// ErrConferenceNumber.
func (e *Engine) decideCallIn(ctx context.Context, r *Routing, u Extension, number string) (Decision, error) {
	devices, err := e.cfg.Directory.Devices(ctx, u.ID)
	if err != nil {
		return Decision{}, err
	}
	if r == nil || r.Plan == nil {
		// Nothing says which numbers are help lines
		return Decision{Kind: DecideUnknown}, nil
	}
	for _, p := range r.helpLinePlans(devices...) {
		if _, ok := p.HelpLine(number); ok {
			return Decision{}, ErrConferenceNumber
		}
	}
	var d Decision
	for _, dev := range append(slices.Clone(devices), Device{}) {
		if d, err = Decide(ctx, e.cfg.Directory, r, u, dev, number, false); err != nil {
			return Decision{}, err
		}
		if d.Kind == DecideEmergency || d.HelpLine || r.helpLineAhead(d.Dialled, dev, u.DepartmentID) {
			return Decision{}, ErrConferenceNumber
		}
	}
	// The last one is without a phone: the room places the call
	return d, nil
}

// dialNext rings the number through the next line that can take the call.
func (d *confDial) dialNext(c *Call) error {
	d.trunks = c.Servers(d.trunks)
	for d.next < len(d.trunks) {
		choice := d.trunks[d.next]
		d.next++
		if choice.Skipped != "" || c.LineUnusable(choice) != "" {
			continue
		}
		leg, err := c.DialTrunk(choice, d.anonymous)
		if errors.Is(err, ErrLimited) {
			return fmt.Errorf("%w: %v", ErrConferenceLimited, err)
		}
		if c.caller == nil || c.caller.Gone {
			c.caller = leg
		}
		if err != nil {
			continue
		}
		c.rec.TrunkID, c.rec.CallerIDPresented = choice.TrunkID, choice.CallerIDE164
		if d.anonymous {
			c.rec.CallerIDPresented = "anonymous"
		}
		d.legs = append(d.legs, leg)
		c.LeaveSilent(leg, d.trunks[d.next:])
		c.dirty = true
		return nil
	}
	return ErrConferenceNoRoute
}

// confCalled shows a person as ringing for a room.
func (e *Engine) confCalled(room ConferenceRoom, c *Call, party Party, role ConferenceRole) {
	p := e.confShowCallee(room, ConferenceCallee{CallID: c.ID, Party: party, Role: role, State: ConferenceRinging})
	c.OnEnd(func(c *Call) { e.confCalleeEnded(room, p, c.Record()) })
	e.confPublishRoom(room)
}

// confShowCallee adds a person to those a room called. One who was called
// before and did not come in is shown once.
func (e *Engine) confShowCallee(room ConferenceRoom, who ConferenceCallee) *confCallee {
	st := e.confs()
	if st.callees == nil {
		st.callees = map[string][]*confCallee{}
	}
	st.callees[room.ID] = slices.DeleteFunc(st.callees[room.ID], func(p *confCallee) bool {
		again := p.State != ConferenceRinging && !p.joined && p.Party.ExtensionID == who.Party.ExtensionID && p.Party.Number == who.Party.Number
		if again {
			e.cancel(p.forget)
		}
		return again
	})
	p := &confCallee{ConferenceCallee: who}
	st.callees[room.ID] = append(st.callees[room.ID], p)
	return p
}

// confDrop takes a person off those a room called.
func (e *Engine) confDrop(room ConferenceRoom, p *confCallee) {
	e.confForgetNow(room, p)
	e.confPublishRoom(room)
}

func (e *Engine) confForgetNow(room ConferenceRoom, p *confCallee) {
	st := e.confs()
	e.cancel(p.forget)
	st.callees[room.ID] = slices.DeleteFunc(st.callees[room.ID], func(x *confCallee) bool { return x == p })
	if len(st.callees[room.ID]) == 0 {
		delete(st.callees, room.ID)
	}
}

// confForget drops a person who is not in the room after a while.
func (e *Engine) confForget(room ConferenceRoom, p *confCallee) {
	p.forget = e.after(conferenceCalleeShown, func() { e.confDrop(room, p) })
}

// confCalleeOf finds the person a call was made for.
func (e *Engine) confCalleeOf(roomID, callID string) *confCallee {
	for _, p := range e.confs().callees[roomID] {
		if p.CallID == callID {
			return p
		}
	}
	return nil
}

// confCalleeEnded says why a person who was called did not come in, or
// that they left, for a while.
func (e *Engine) confCalleeEnded(room ConferenceRoom, p *confCallee, rec CallRecord) {
	if p.joined && (e.confs().rooms[room.ID] == nil || rec.EndedBy == EndedBySystem) || !p.joined && rec.Outcome == OutcomeCancelled {
		// The conference is over, a moderator took them out or stopped the
		// call
		e.confDrop(room, p)
		return
	}
	p.State = ConferenceNoAnswer
	switch {
	case p.joined:
		p.State = ConferenceLeft
	case rec.Outcome == OutcomeUnavailable, rec.Outcome == OutcomeTrunksFailed, rec.Outcome == OutcomeFailed:
		p.State = ConferenceUnavailable
	default:
		for _, l := range rec.Legs {
			switch l.Result {
			case LegRejected:
				p.State = ConferenceDeclined
			case LegBusy:
				p.State = ConferenceBusy
			}
		}
	}
	p.joined = false
	e.confForget(room, p)
	e.confPublishRoom(room)
}

// confJoinedCallee marks a called person as in the room.
func (e *Engine) confJoinedCallee(roomID, callID string) {
	if p := e.confCalleeOf(roomID, callID); p != nil {
		p.joined = true
	}
}

// confRingingFor is the call that rings a person for a room already, "" for
// none: they are not called twice at once.
func (e *Engine) confRingingFor(roomID string, who Party) string {
	for _, p := range e.confs().callees[roomID] {
		if p.State == ConferenceRinging && !p.joined && p.Party.ExtensionID == who.ExtensionID && p.Party.Number == who.Number {
			return p.CallID
		}
	}
	return ""
}

// confCallees are the people called into a room who are not in it.
func (e *Engine) confCallees(roomID string) []ConferenceCallee {
	var out []ConferenceCallee
	for _, p := range e.confs().callees[roomID] {
		if !p.joined {
			out = append(out, p.ConferenceCallee)
		}
	}
	return out
}

// confStateOf is a room's state, also while nobody is in it.
func (e *Engine) confStateOf(room ConferenceRoom) ConferenceState {
	if r := e.confs().rooms[room.ID]; r != nil {
		return e.confRoomState(r)
	}
	return ConferenceState{RoomID: room.ID, DepartmentID: room.DepartmentID, Calling: e.confCallees(room.ID)}
}

func (e *Engine) confPublishRoom(room ConferenceRoom) {
	if cf := e.cfg.Conferences; cf != nil && cf.OnChange != nil {
		cf.OnChange(e.confStateOf(room))
	}
}
