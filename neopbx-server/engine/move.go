package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Moving a live call between the devices of one person
// (docs/own-devices.md).
//
// A person talks on one device and asks for the call on another one: one
// of their own devices ("send" from the device in the call, "take" from
// the other device), or their mobile number. The engine rings the new
// device as a new leg of the same call, with the other party's name and
// number. When it answers, the engine adds the new leg to the call's
// bridge (or the conference room's) and then hangs up the old one, so the
// other party hears at most a short gap and no music. The call keeps its
// id, its record, its recording and its companions; the journal closes the
// talk segment with "moved", adds a "move" segment naming both devices and
// opens a new one. When the new device does not answer in time, is busy,
// declines or cannot be reached, its leg ends and the call stays where it
// was.
//
// No client sends a REFER for this: the engine does it with ARI bridges
// alone, so it works for every kind of device and for calls over trunks.

// RoleMove is a leg that rang another device of a party to take the call
// over from it.
const RoleMove LegRole = "move"

// LegMoved: the leg handed its call to another device of the same person.
const LegMoved LegResult = "moved"

// SegmentMove is the journal segment of a move: ExtensionID and DeviceID
// (or TrunkID for the mobile) name where the call went, Detail the device
// it came from.
const SegmentMove = "move"

// TakeHeader is the SIP header the engine adds to the INVITE that rings a
// device for a take. Its value is the call's id; the web caller answers
// such a call by itself when it asked for exactly this call.
const TakeHeader = "X-NeoPBX-Take"

// CallHeader is the SIP header on every INVITE that rings a device. Its value
// is the call's id, so an app pairs the SIP call with its push wake and with
// the call in the API by id instead of by the caller's number.
const CallHeader = "X-NeoPBX-Call"

// CallBackHeader is the SIP header on an INVITE of a call that may be the
// emergency service calling back the person the device is of (callsBack). A
// device at a blocked address rings for such a call and no other
// (console/sipws).
const (
	CallBackHeader = "X-NeoPBX-Callback"
	CallBackRings  = "rings"
	// CallBackStays: the call also outlives the person's session on this device,
	// which placed the emergency call (OwnCall.Kept), so the web caller leaves it
	// up as they sign out.
	CallBackStays = "stays"
)

// The errors of a move.
var (
	ErrMoveInProgress = errors.New("engine: the call is moving already")
	ErrMoveSameDevice = errors.New("engine: the call is on this device already")
	ErrNotMovable     = errors.New("engine: this call cannot move")
	ErrMoveHeld       = errors.New("engine: the call is on hold from this device")
	ErrDeviceNotMine  = errors.New("engine: the device is not one of the extension's")
	ErrDeviceOffline  = errors.New("engine: the device is not registered")
	// ErrNotOnDevice: the call is on no device now: parked, waiting in a
	// queue or a menu.
	ErrNotOnDevice = errors.New("engine: the call is on no device")
)

// MoveRefused is the error of a move to a number the person may not call
// from here; Reason is a decision kind (barred, blocked, refused,
// no_route), "emergency" or "limited".
type MoveRefused struct{ Reason string }

func (e *MoveRefused) Error() string { return "engine: the number may not be called: " + e.Reason }

// MoveRequest asks to move the extension's part of a live call to one of
// its devices (DeviceID) or to an outside number (Number in E.164, the
// person's mobile).
type MoveRequest struct {
	CallID      string
	ExtensionID string
	DeviceID    string
	Number      string
	// Confirm makes the mobile press 1 before it takes the call, so a
	// mailbox that answers does not take it.
	Confirm bool
	// Take marks the dial with TakeHeader: the device asked for the call
	// and answers by itself.
	Take bool
	// Back asks for the call on the device it is on already: the page that had
	// it went (comeback.go). For any other device it says nothing.
	Back bool
	// Person, when set, is who asks: the part must be theirs.
	Person Person
	// Timeout is how long the new device rings; zero takes the
	// extension's ring time.
	Timeout time.Duration
}

// The states of a move.
const (
	MoveRinging = "ringing"
	MoveDone    = "moved"
	MoveFailed  = "failed"
)

// The reasons a move failed.
const (
	MoveNoAnswer     = "no_answer"
	MoveBusy         = "busy"
	MoveDeclined     = "declined"
	MoveUnavailable  = "unavailable"
	MoveCallEnded    = "call_ended"
	MoveNotConfirmed = "not_confirmed"
	MoveError        = "failed"
	// MoveRecordingNotStopped is the detail of a move segment a recording
	// refused: it did not stop (the live state says MoveError).
	MoveRecordingNotStopped = "recording_not_stopped"
)

// MoveState is a move as the API and the live events show it.
type MoveState struct {
	CallID       string
	ExtensionID  string
	DepartmentID string
	FromDeviceID string
	ToDeviceID   string
	ToNumber     string
	Take         bool
	State        string
	Reason       string
	StartedAt    time.Time
	At           time.Time
}

// moving is a move that rings.
type moving struct {
	req MoveRequest
	// who moves the call: their mobile is them (Leg.mobileOf).
	who     Extension
	from    *Leg
	leg     *Leg
	started time.Time
	ring    *timer
	// The mobile: the trunks to try, the next one, and its confirmation.
	trunks     []TrunkChoice
	next       int
	confirming bool
	confirm    *timer
	announce   asterisk.PlaybackID
	// awaiting: the new leg answered and the move waits for a recording
	// to stop; the old leg's hang-up then leaves the call to the move.
	awaiting bool
	// roomWaits: the new leg waits for the recording of a conference room
	// to stop; roomCleared once it has.
	roomWaits, roomCleared bool
	// back: the call comes back to its own device (comeback.go). The lost leg may
	// go meanwhile, the call waits for the new one.
	back bool
	// quiet puts the others on hold when that takes longer than a moment.
	quiet *timer
}

// moveTone is what the mobile hears until its person presses 1.
const moveTone = "tone:!2400/300,!0/700"

// confirmTimeout is how long the mobile has to press 1.
const confirmTimeout = 15 * time.Second

// MoveCall starts a move (see MoveRequest) and returns its state once the
// new device rings. The outcome follows as the live event call.move.
func (e *Engine) MoveCall(ctx context.Context, req MoveRequest) (MoveState, error) {
	return inLoop(ctx, e, func() (MoveState, error) {
		c, ok := e.calls[req.CallID]
		if !ok || c.ended {
			return MoveState{}, ErrCallNotFound
		}
		return c.startMove(req)
	})
}

// OnMove runs fn in the loop after each move that completed, once the new
// leg talks and before the old one hangs up: a call that listens to the
// old leg makes a new snoop channel on the new one (package monitor).
func (e *Engine) OnMove(fn func(c *Call, from, to *Leg)) {
	if e.started.Load() {
		e.post(func() { e.moveWatchers = append(e.moveWatchers, fn) })
		return
	}
	e.moveWatchers = append(e.moveWatchers, fn)
}

// OnEmergency adds fn to what runs in the loop when a call becomes an
// emergency call by a transfer, a join or a merge (P138b); the monitor
// ends its sessions on it.
func (e *Engine) OnEmergency(fn func(c *Call)) {
	e.emergencyWatchers = append(e.emergencyWatchers, fn)
}

// EachCall runs fn for every live call, oldest first. Loop only.
func (e *Engine) EachCall(fn func(c *Call)) {
	for _, c := range append([]*Call(nil), e.order...) {
		if !c.ended {
			fn(c)
		}
	}
}

// Mover is a companion that follows a party to its new device (a recorder
// that records each party on its own track).
type Mover interface {
	Moved(c *Call, from, to *Leg)
}

// moverLeg finds the leg through which an extension takes part in an
// answered call on one of its devices.
func (c *Call) moverLeg(extensionID string) (*Leg, error) {
	if c.ended {
		return nil, ErrCallNotFound
	}
	switch c.state {
	case CallTalking:
	case CallRinging:
		return nil, ErrNotAnswered
	default:
		return nil, ErrNotOnDevice
	}
	if c.MonitorOf() != nil {
		return nil, ErrNotMovable
	}
	switch c.app.(type) {
	case *Talk:
		if l := partyLegOf(c, extensionID); l != nil && l.Device.ID != "" {
			return l, nil
		}
	case *confApp:
		if l := c.caller; l != nil && !l.Gone && l.Device.ID != "" && l.Device.ExtensionID == extensionID {
			return l, nil
		}
	default:
		return nil, ErrNotMovable
	}
	return nil, ErrNotParty
}

func (c *Call) startMove(req MoveRequest) (MoveState, error) {
	if c.fromBlocked {
		return MoveState{}, ErrNotMovable
	}
	x, err := c.moverLeg(req.ExtensionID)
	if err != nil {
		return MoveState{}, err
	}
	if req.Person != nil && !req.Person.Had(req.ExtensionID, x.began()) {
		return MoveState{}, ErrNotParty
	}
	if !c.e.theirsNow(x) {
		// The extension's devices are the next person's (#2777)
		return MoveState{}, ErrNotMovable
	}
	back := req.Back && req.DeviceID != "" && req.DeviceID == x.Device.ID
	if back {
		c.comeBack(x)
	}
	if c.move != nil {
		return MoveState{}, ErrMoveInProgress
	}
	if c.holder == x && c.lost != x && !back {
		return MoveState{}, ErrMoveHeld
	}
	ctx, cancel := c.e.command()
	u, err := c.Directory().Extension(ctx, req.ExtensionID)
	cancel()
	if err != nil {
		return MoveState{}, err
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = u.RingTimeout
	}
	if timeout <= 0 {
		timeout = c.e.cfg.RingTimeout
	}
	if back {
		timeout = comeBackRing
	}
	m := &moving{req: req, who: u, from: x, started: c.e.now(), back: back}
	shown := c.moveShown(x)
	switch {
	case req.DeviceID != "" && req.Number == "":
		if req.DeviceID == x.Device.ID && !back {
			return MoveState{}, ErrMoveSameDevice
		}
		ctx, cancel := c.e.command()
		devices, err := c.Directory().Devices(ctx, req.ExtensionID)
		cancel()
		if err != nil {
			return MoveState{}, err
		}
		var dev *Device
		for i := range devices {
			if devices[i].ID == req.DeviceID {
				dev = &devices[i]
			}
		}
		if dev == nil {
			return MoveState{}, ErrDeviceNotMine
		}
		if known, _ := endpointState(c, *dev); !known {
			return MoveState{}, ErrDeviceOffline
		}
		var vars map[string]string
		if req.Take {
			vars = map[string]string{"PJSIP_HEADER(add," + TakeHeader + ")": c.ID}
		}
		leg, err := c.dialAs(*dev, timeout, vars, &shown)
		if err != nil {
			c.dropLeg(leg)
			return MoveState{}, ErrDeviceOffline
		}
		leg.Role = RoleMove
		c.syncLeg(leg)
		m.leg = leg
	case req.Number != "" && req.DeviceID == "":
		d, reason := c.decideMoveNumber(u, x.Device, req.Number)
		if reason != "" {
			return MoveState{}, &MoveRefused{Reason: reason}
		}
		m.trunks = d.Trunks
		c.move = m
		if reason := c.dialMoveTrunk(m); reason != "" {
			c.move = nil
			return MoveState{}, &MoveRefused{Reason: reason}
		}
	default:
		return MoveState{}, ErrDeviceNotMine
	}
	c.move = m
	m.ring = c.e.after(timeout, func() {
		m.ring = nil
		if c.move != m || c.ended {
			return
		}
		if m.leg != nil && !m.leg.Gone {
			c.Hangup(m.leg, asterisk.CauseNormal, LegNoAnswer)
		}
		c.failMove(MoveNoAnswer)
		c.saveIfDirty()
	})
	if back {
		c.comingBack(m)
	}
	st := c.moveState(m, MoveRinging, "")
	c.publishMove(st)
	c.Logger().Info("moving a call", "from", x.Device.ID, "to_device", req.DeviceID, "to_number", req.Number != "", "take", req.Take)
	return st, nil
}

// moveShown is how the new device shows the call: the other party, or the
// conference room.
func (c *Call) moveShown(x *Leg) asterisk.Party {
	if a, ok := c.app.(*confApp); ok {
		return asterisk.Party{Name: a.room.Name, Number: a.room.Number}
	}
	for _, l := range c.parties {
		if l != x && !l.Gone {
			return c.shownParty(l)
		}
	}
	return asterisk.Party{Name: c.rec.To.Name, Number: c.rec.To.Number}
}

// decideMoveNumber checks an outside number the way the person would dial
// it, with their barring, the block lists, the refused ranges and their
// outbound rules. An emergency number is refused: a move never makes an
// emergency call.
func (c *Call) decideMoveNumber(u Extension, dev Device, e164 string) (Decision, string) {
	ctx, cancel := c.e.command()
	defer cancel()
	routing, err := c.e.routing(ctx)
	if err != nil || routing == nil || routing.Plan == nil {
		return Decision{}, string(DecideNoRoute)
	}
	plan := routing.Plan
	dialled := plan.Format(e164, "national")
	if _, ok := plan.Emergency(dialled); ok {
		return Decision{}, "emergency"
	}
	if _, ok := plan.Emergency(e164); ok {
		return Decision{}, "emergency"
	}
	// Decide reads the emergency numbers of the device's site too, and
	// answers an emergency decision for them (P156a).
	d, err := Decide(ctx, c.Directory(), routing, u, dev, dialled, false)
	if err != nil {
		return d, string(DecideNoRoute)
	}
	if d.Kind != DecideOutbound {
		return d, string(d.Kind)
	}
	return d, ""
}

// dialMoveTrunk dials the mobile through the next usable trunk and
// returns why none took it ("" when one rings).
func (c *Call) dialMoveTrunk(m *moving) string {
	why := string(DecideNoRoute)
	for m.next < len(m.trunks) {
		choice := m.trunks[m.next]
		m.next++
		if choice.Skipped != "" {
			continue
		}
		if r := c.e.trunkUnusable(c, choice.TrunkID, false); r != "" {
			continue
		}
		choice.MobileOf = m.who
		leg, err := c.dialTrunk(choice, false, nil, nil)
		c.Cancel("outbound")
		if errors.Is(err, ErrLimited) {
			return "limited"
		}
		if err != nil {
			continue
		}
		leg.Role = RoleMove
		c.syncLeg(leg)
		m.leg = leg
		c.LeaveSilent(leg, m.trunks[m.next:])
		return ""
	}
	return why
}

// moveEvent follows the leg that rings for a move.
func (c *Call) moveEvent(leg *Leg, ev asterisk.Event) {
	m := c.move
	if leg.State == LegUp && !leg.Gone {
		if m.req.Number != "" && m.req.Confirm {
			if !m.confirming {
				m.confirming = true
				c.cancelTimer(&m.ring)
				m.announce, _ = c.Play(leg, moveTone)
				m.confirm = c.e.after(confirmTimeout, func() {
					m.confirm = nil
					if c.move != m || c.ended {
						return
					}
					c.Hangup(m.leg, asterisk.CauseNormal, LegNoAnswer)
					c.failMove(MoveNotConfirmed)
					c.saveIfDirty()
				})
				return
			}
			if d, ok := ev.(asterisk.ChannelDTMF); ok {
				if d.Digit != "1" {
					c.Hangup(leg, asterisk.CauseNormal, LegRejected)
					c.failMove(MoveNotConfirmed)
					return
				}
				if m.announce != "" {
					id := m.announce
					m.announce = ""
					c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
				}
				c.completeMove()
			}
			return
		}
		c.completeMove()
		return
	}
	if !leg.Gone && leg.DialStatus.Final() && leg.DialStatus != asterisk.DialAnswer {
		c.Hangup(leg, asterisk.CauseNormal, resultFor(leg))
	}
	if !leg.Gone {
		return
	}
	if m.req.Number != "" && leg.State != LegUp && leg.Failover() {
		if c.dialMoveTrunk(m) == "" {
			return
		}
	}
	reason := MoveUnavailable
	switch leg.Result {
	case LegBusy:
		reason = MoveBusy
	case LegRejected:
		reason = MoveDeclined
	case LegNoAnswer:
		reason = MoveNoAnswer
	}
	if m.confirming {
		reason = MoveNotConfirmed
	}
	c.failMove(reason)
}

// completeMove puts the new leg in the old one's place: into the bridge,
// into the parties, as the caller when the old one was, and hangs the old
// one up.
func (c *Call) completeMove() {
	m := c.move
	// The move may wait for a recording to stop; it then runs again
	// (guarded). A move a recording refuses fails, and the call stays
	// where it was.
	c.e.guarded(context.Background(), func() error {
		if c.move != m || m == nil {
			return nil
		}
		err := c.completeMoveNow()
		m.awaiting = errors.Is(err, errStopPending) || m.roomWaits
		return err
	}, func(err error) {
		if err == nil || c.move != m || m == nil {
			return
		}
		m.awaiting = false
		c.refuseMove(m, err)
	})
}

// moveRefusedHangup is how long the person at the new device hears the
// prompt of a refused move before the leg hangs up.
const moveRefusedHangup = 4 * time.Second

// refuseMove ends a move a recording refused (it did not stop): the
// person at the new device hears a neutral prompt and is hung up, the
// call's record carries the reason, and the call stays where it was. When
// the old device hung up meanwhile, the call ends as it would have.
func (c *Call) refuseMove(m *moving, err error) {
	c.Logger().Info("a move was refused", "err", err)
	nl, now := m.leg, c.e.now()
	c.rec.Segments = append(c.rec.Segments, Segment{Kind: SegmentMove, ExtensionID: m.req.ExtensionID, DeviceID: nl.Device.ID,
		TrunkID: nl.Trunk, StartedAt: now, EndedAt: now, Result: MoveFailed, Detail: MoveRecordingNotStopped})
	c.failMove(MoveError)
	c.turnAway(nl)
	c.endIfMoveLeftNobody(m)
	c.saveIfDirty()
}

// turnAway hangs up a leg that answered for a change a recording refused:
// it hears a neutral prompt first, when there is one.
func (c *Call) turnAway(nl *Leg) {
	if a := c.e.cfg.Announcements; a != nil && !nl.Gone {
		if media := a.Media(c, PromptTryLater); len(media) > 0 {
			if _, perr := c.Play(nl, media...); perr == nil {
				c.e.after(moveRefusedHangup, func() {
					if !nl.Gone {
						c.Hangup(nl, asterisk.CauseNormal, LegFailed)
						c.saveIfDirty()
					}
				})
				c.dirty = true
				return
			}
		}
	}
	c.Hangup(nl, asterisk.CauseNormal, LegFailed)
}

// endIfMoveLeftNobody ends the call when the old device hung up while the
// move waited and the move did not happen.
func (c *Call) endIfMoveLeftNobody(m *moving) {
	if c.ended || !m.from.Gone {
		return
	}
	by := EndedByCallee
	if m.from == c.caller {
		by = EndedByCaller
	}
	c.End(OutcomeAnswered, by, asterisk.CauseNormal)
}

// completeMoveNow bridges the answered new leg of a move.
func (c *Call) completeMoveNow() error {
	m := c.move
	x, nl := m.from, m.leg
	now := c.e.now()
	if c.ended || (x.Gone && !m.awaiting && !m.back) {
		c.Hangup(nl, asterisk.CauseNormal, LegCancelled)
		c.failMove(MoveCallEnded)
		return nil
	}
	conf, inRoom := c.app.(*confApp)
	var room *confRoom
	if inRoom {
		room = c.e.confs().rooms[conf.room.ID]
		if room == nil {
			c.Hangup(nl, asterisk.CauseNormal, LegFailed)
			c.failMove(MoveError)
			return nil
		}
		if nl.Trunk != "" && !m.roomCleared {
			if waits, err := c.clearRoomForMove(m, room); waits || err != nil {
				return err
			}
		}
		if err := c.seatInRoom(room, conf.room, nl); err != nil {
			c.Hangup(nl, asterisk.CauseNormal, LegFailed)
			c.failMove(MoveError)
			return nil
		}
		nl.bridge = room.bridge
		c.Do("talk detection", func(ctx context.Context, p asterisk.Port) error {
			return p.SetVariable(ctx, nl.Channel, asterisk.TalkDetectVar, "")
		})
		if conf.muted {
			id := nl.Channel
			c.Do("mute", func(ctx context.Context, p asterisk.Port) error { return p.Mute(ctx, id, asterisk.DirectionIn) })
		}
	} else {
		// A move to a phone number: what must not go on with the person
		// there ends before they are bridged (MoveGuard)
		if err := c.beforeMove(x, nl); err != nil {
			refusedChange(err, c)
			return err
		}
		c.presentAs(nl)
		if err := c.addToBridge(nl); err != nil {
			c.Hangup(nl, asterisk.CauseNormal, LegFailed)
			c.failMove(MoveError)
			return nil
		}
	}
	c.cancelMoveTimers(m)
	c.move = nil
	if c.lost == x || m.back {
		c.cameBack(x)
	}
	// The new leg takes the old one's place.
	nl.seat = x.Seat()
	nl.Result = LegAnswered
	c.syncLeg(nl)
	for i, p := range c.parties {
		if p == x {
			c.parties[i] = nl
		}
	}
	if c.caller == x {
		c.caller = nl
	}
	if c.builder == x {
		c.builder = nl
	}
	if c.adding != nil && c.adding.by == x {
		c.adding.by = nl
	}
	if c.rec.Emergency {
		// The next server finds the call by its marks
		c.markEmergency()
	}
	wasHeld := x.held
	from := x.Device.ID
	c.closeSegment(string(LegMoved))
	c.rec.Segments = append(c.rec.Segments, Segment{Kind: SegmentMove, ExtensionID: m.req.ExtensionID, DeviceID: nl.Device.ID,
		TrunkID: nl.Trunk, StartedAt: now, EndedAt: now, Result: string(LegMoved), Detail: from})
	if inRoom {
		c.openSegment("conference_room", nl.Device.ExtensionID, nl.Device.ID)
	} else {
		c.openTalk()
	}
	c.dirty = true
	for _, fn := range c.e.moveWatchers {
		fn(c, x, nl)
	}
	for _, comp := range append([]Companion(nil), c.companions...) {
		if mv, ok := comp.(Mover); ok {
			mv.Moved(c, x, nl)
		}
	}
	c.partiesChanged()
	x.Result = LegMoved
	c.syncLeg(x)
	c.Hangup(x, asterisk.CauseNormal, LegMoved)
	if wasHeld {
		// The old device held the call: Asterisk played music to the
		// others for it.
		for _, p := range c.parties {
			if p != nl {
				c.unholdFor(p)
			}
		}
	}
	c.Logger().Info("call moved", "from", from, "to_device", nl.Device.ID, "to_trunk", nl.Trunk)
	if inRoom {
		c.e.confChanged(room)
	}
	c.publish(LiveCallChanged)
	st := c.moveState(m, MoveDone, "")
	st.At = now
	c.publishMove(st)
	c.save()
	return nil
}

// clearRoomForMove stops the recording of a conference room before the
// phone number a person moves to can be heard in it, as beforeMove does for
// a call. It reports whether the move waits for that and goes on by itself.
func (c *Call) clearRoomForMove(m *moving, room *confRoom) (waits bool, err error) {
	if room.companion == nil {
		m.roomCleared = true
		return false, nil
	}
	now, cleared := true, false
	room.companion.Moving(c.e.liveRoom(room), c, func(ok bool) {
		if now {
			m.roomCleared, cleared = ok, true
			return
		}
		if c.move != m || c.ended {
			return
		}
		m.roomWaits, m.roomCleared = false, ok
		if ok {
			c.completeMove()
		} else {
			c.refuseMove(m, ErrRecordingNotStopped)
		}
		c.saveIfDirty()
	})
	now = false
	switch {
	case !cleared:
		m.roomWaits = true
		return true, nil
	case !m.roomCleared:
		return false, ErrRecordingNotStopped
	}
	return false, nil
}

// failMove ends a move that did not happen; the call stays where it was.
func (c *Call) failMove(reason string) {
	m := c.move
	if m == nil {
		return
	}
	c.cancelMoveTimers(m)
	c.move = nil
	c.Logger().Info("a move failed", "reason", reason)
	c.publishMove(c.moveState(m, MoveFailed, reason))
	c.dirty = true
	if m.back && reason != MoveCallEnded {
		c.notBack(m)
	}
}

// abortMove ends a move because the call ends; End hangs up its leg.
func (c *Call) abortMove() {
	if c.move != nil {
		c.failMove(MoveCallEnded)
	}
	c.cancelTimer(&c.lostEnd)
}

func (c *Call) cancelMoveTimers(m *moving) {
	c.cancelTimer(&m.ring)
	c.cancelTimer(&m.confirm)
	c.cancelTimer(&m.quiet)
}

func (c *Call) cancelTimer(t **timer) {
	if *t != nil {
		c.e.cancel(*t)
		*t = nil
	}
}

func (c *Call) saveIfDirty() {
	if !c.ended && c.dirty {
		c.save()
	}
}

func (c *Call) moveState(m *moving, state, reason string) MoveState {
	st := MoveState{
		CallID: c.ID, ExtensionID: m.req.ExtensionID, DepartmentID: c.rec.DepartmentID, FromDeviceID: m.from.Device.ID,
		ToDeviceID: m.req.DeviceID, ToNumber: m.req.Number, Take: m.req.Take, State: state, Reason: reason,
		StartedAt: m.started, At: c.e.now(),
	}
	return st
}

func (c *Call) publishMove(st MoveState) {
	c.e.sink.Publish(LiveEvent{Type: LiveCallMove, At: c.e.now(), Move: &st})
}

// Seat names the place a leg holds among the call's parties: its own
// channel, or for a leg that took a call over from another device the
// seat of that one. A recorder keeps its span while the seats stay.
func (l *Leg) Seat() string {
	if l.seat != "" {
		return l.seat
	}
	return string(l.Channel)
}

// OwnCall is a live call of an extension as the person sees it on all
// their devices: where it is, and whether it can move.
type OwnCall struct {
	Call CallSnapshot
	// ExtensionID is the extension the call is theirs with: the one they
	// have, or had when it began.
	ExtensionID string
	// DeviceID is the person's device in the call now; "" while the call
	// rings at their devices.
	DeviceID string
	// SIPCallID is the Call-ID of the INVITE the person's device sent,
	// for a call the device made; "" for a call the server rang it with
	// (that INVITE names the call in X-NeoPBX-Call).
	SIPCallID string
	// RingingDeviceIDs are the person's devices that ring for it.
	RingingDeviceIDs []string
	// CalledFor is the number of the extension the call came in for when it
	// is with the person at another one: the emergency service may be calling
	// back, and they called from there (#2881).
	CalledFor string
	// Kept says that the device in the call keeps it when the person's
	// session ends: an emergency call, or one that may be the emergency
	// service calling back this device (EmergencyDevices).
	Kept bool
	// Movable is set when the person may move it now (MoveCall).
	Movable bool
	// Move is the move that rings, nil when none does.
	Move *MoveState
	// DoorID is the door station on the call when the extension may open
	// it (door.go), also while it rings; DoorOpens says OpenDoor sends its
	// code now.
	DoorID    string
	DoorOpens bool
}

// OwnCalls returns the live calls a person takes part in on the devices of
// their extension, oldest first. One of an extension they had stays among
// them until it ends, but cannot move: the devices are someone else's. A list
// without a call says that the call is over. So one that is not taken over yet
// is listed as it was saved, and while a call may be up of which nothing is known
// the answer is ErrCallsUnknown.
func (e *Engine) OwnCalls(ctx context.Context, who Person) ([]OwnCall, error) {
	return inLoop(ctx, e, func() ([]OwnCall, error) {
		if e.callsUnknown() {
			return nil, ErrCallsUnknown
		}
		var out []OwnCall
		for _, c := range e.order {
			if c.ended || c.MonitorOf() != nil {
				continue
			}
			extensionID, now := "", true
			for _, l := range c.legs {
				if !l.Gone && who.Had(l.Device.ExtensionID, l.began()) {
					extensionID, now = l.Device.ExtensionID, e.theirsNow(l)
					break
				}
			}
			for _, d := range c.wakeDevices {
				if extensionID == "" && who.Had(d.ExtensionID, c.wokenAt) {
					extensionID = d.ExtensionID
				}
			}
			if extensionID == "" {
				continue
			}
			oc := OwnCall{ExtensionID: extensionID, CalledFor: c.calledFor[extensionID]}
			if l, err := c.moverLeg(extensionID); err == nil && who.Had(extensionID, l.began()) {
				oc.DeviceID = l.Device.ID
				oc.SIPCallID = l.SIPCallID
				oc.Movable = c.move == nil && c.holder != l && now
			} else if c.state != CallTalking && c.caller != nil && !c.caller.Gone && c.caller.Device.ExtensionID == extensionID {
				oc.DeviceID = c.caller.Device.ID
				oc.SIPCallID = c.caller.SIPCallID
			}
			if c.state != CallTalking {
				seen := map[string]bool{}
				for _, l := range c.legs {
					if l.Role == RoleCallee && !l.Gone && l.State != LegUp && l.Device.ExtensionID == extensionID {
						if !seen[l.Device.ID] {
							seen[l.Device.ID] = true
							oc.RingingDeviceIDs = append(oc.RingingDeviceIDs, l.Device.ID)
						}
					}
				}
				for _, id := range c.wakeSnapshot() {
					if dev, ok := c.wakeDevices[id]; ok && dev.ExtensionID == extensionID && !seen[id] {
						seen[id] = true
						oc.RingingDeviceIDs = append(oc.RingingDeviceIDs, id)
					}
				}
			}
			if oc.DeviceID == "" && len(oc.RingingDeviceIDs) == 0 {
				continue
			}
			if m := c.move; m != nil && m.req.ExtensionID == extensionID {
				st := c.moveState(m, MoveRinging, "")
				st.At = m.started
				oc.Move = &st
			}
			if d, ok := c.doorFor(extensionID); ok && now {
				oc.DoorID, oc.DoorOpens = d.ExtensionID, c.state == CallTalking && d.Code != "" && !slices.ContainsFunc(c.parties, func(l *Leg) bool {
					return !l.Gone && l.Device.ExtensionID == extensionID && c.onHold(l)
				})
			}
			if oc.DeviceID != "" {
				oc.Kept = c.rec.Emergency || c.calledForHelp(oc.DeviceID) && c.MayBeCallBack()
			}
			oc.Call = c.snapshot()
			out = append(out, oc)
		}
		if saved := e.savedOwnCalls(who); len(saved) > 0 {
			out = append(out, saved...)
			slices.SortStableFunc(out, func(a, b OwnCall) int { return a.Call.StartedAt.Compare(b.Call.StartedAt) })
		}
		return out, nil
	})
}

// String helps logs and tests.
func (m MoveState) String() string {
	return fmt.Sprintf("%s %s->%s%s %s %s", m.CallID, m.FromDeviceID, m.ToDeviceID, m.ToNumber, m.State, m.Reason)
}
