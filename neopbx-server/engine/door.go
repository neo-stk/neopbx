package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Door stations (#1197). A door station is an extension; during an answered
// call with it, a person the administrator listed for the door presses its
// key or asks through the API, and the engine sends the door's code to the
// station alone. In a call with a door nobody else's tones reach the
// station (AbsorbDTMF), so the code works from the engine only, whoever is
// on the call and whatever they know.

// Door is a door station as the engine needs it.
type Door struct {
	// ExtensionID is the station's extension.
	ExtensionID string
	// Code is what the station opens on, "" while none is set.
	Code string
	// Key is the key a person presses in the call: 0-9, * or #.
	Key string
	// People are the extensions whose people may open it.
	People map[string]bool
	// Outside lets the phone number a listed person's call goes on to
	// (their mobile, a transfer of theirs) open it with the key too.
	Outside bool
}

// DoorOpening is a code sent to a door by a key, for the audit log.
type DoorOpening struct {
	CallID string
	DoorID string
	// ExtensionID is who opened it; Outside says a phone number their
	// call went on to did it for them.
	ExtensionID, DeviceID string
	Outside               bool
	// Err is why it was not opened, nil when the code went out.
	Err error
}

// The refusals of an opening.
var (
	// ErrNoDoor: the extension's call is not an answered one with a door
	// station.
	ErrNoDoor = errors.New("engine: no door station is on this call")
	// ErrDoorOnHold: the person has the call on hold.
	ErrDoorOnHold = errors.New("engine: the call with the door is on hold")
	// ErrDoorNotAllowed: the extension is not listed for the door.
	ErrDoorNotAllowed = errors.New("engine: not listed for this door")
	// ErrDoorNoCode: the door has no code to send.
	ErrDoorNoCode = errors.New("engine: the door has no code")
	// ErrDoorTooFast: the door was opened a moment ago, or too often.
	ErrDoorTooFast = errors.New("engine: the door was opened too often just now")
)

// How often a code goes to a door: each person every doorPause and
// doorPerPerson times a minute, all together doorPerMinute times.
const (
	doorPause     = 3 * time.Second
	doorPerPerson = 6
	doorPerMinute = 20
)

// The tones of a code: door stations miss Asterisk's 100 ms.
const (
	doorTone    = 160 * time.Millisecond
	doorBetween = 120 * time.Millisecond
	// doorQuiet is how long a recording stays silent after the last tone.
	doorQuiet = 500 * time.Millisecond
)

// ToneGuard is an optional part of a Companion. The engine calls it before
// it sends a secret as tones into the call (sending true) and once they are
// over, so a recording holds silence meanwhile.
type ToneGuard interface {
	SecretTones(c *Call, sending bool)
}

// door returns the station an extension is, when it is one.
func (e *Engine) door(extensionID string) (Door, bool) {
	if e.cfg.Doors == nil || extensionID == "" {
		return Door{}, false
	}
	return e.cfg.Doors(extensionID)
}

// doorOf returns the door station among the legs that are not gone.
func (c *Call) doorOf(legs []*Leg) (*Leg, Door) {
	for _, l := range legs {
		if l.Gone {
			continue
		}
		if d, ok := c.e.door(l.Device.ExtensionID); ok {
			return l, d
		}
	}
	return nil, Door{}
}

// doorPerson is the extension a leg opens a door as: its device's, for a
// phone number the one whose own mobile it is, or else the one whose call
// went on to it. "" is nobody: a caller from outside wherever they were put
// through to, a leg to another phone system, and a number the call's
// outside number (CallRecord.OutsideFor) does not speak of, since the call
// may have tried several, each for another extension.
func (c *Call) doorPerson(l *Leg) (extension string, outside bool) {
	switch {
	case l.Device.ExtensionID != "":
		return l.Device.ExtensionID, false
	case l.Trunk == "" || l.Role == RoleCaller:
		return "", true
	case l.mobileOf.ID != "":
		return l.mobileOf.ID, true
	case l.e164 == "":
		return "", true
	case l.outside != nil && l.outside.Number == l.e164:
		return l.outside.For, true
	case l.outside == nil && c.rec.OutsideNumber == l.e164:
		return c.rec.OutsideFor, true
	}
	return "", true
}

// OpenDoor sends the code of the door on the call for an extension's party.
// Only the extension's own person asks for it: there is no opening a door
// for another, nor with an extension that is somebody else's by now: the
// door's list goes by who has it.
func (e *Engine) OpenDoor(ctx context.Context, callID, extensionID string, opts ...ControlOption) (doorID string, err error) {
	err = e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error {
		if c.state != CallTalking {
			return ErrNotAnswered
		}
		station, d := c.doorOf(c.parties)
		if station == nil || station == l {
			return ErrNoDoor
		}
		if c.onHold(l) {
			return ErrDoorOnHold
		}
		if !e.theirsNow(l) {
			return ErrDoorNotAllowed
		}
		doorID = d.ExtensionID
		return c.openDoor(station, d, extensionID)
	}, opts...)
	return doorID, err
}

// onHold says whether party l has the call on hold: they are not with the
// door then, whatever they press or ask for.
func (c *Call) onHold(l *Leg) bool { return l.held || c.holder == l }

// openDoor sends the code to the station for person.
func (c *Call) openDoor(station *Leg, d Door, person string) error {
	if !d.People[person] {
		return ErrDoorNotAllowed
	}
	if d.Code == "" {
		return ErrDoorNoCode
	}
	if !c.e.doorTime(d.ExtensionID, person) {
		return ErrDoorTooFast
	}
	ch, code := station.Channel, d.Code
	c.secretTones(true)
	err := c.Do("open the door", func(ctx context.Context, p asterisk.Port) error {
		return p.SendDTMF(ctx, ch, asterisk.DTMF{Digits: code, Duration: doorTone, Between: doorBetween})
	})
	c.TonesUntil(c.e.now().Add(time.Duration(len(code))*(doorTone+doorBetween) + doorQuiet))
	return err
}

// TonesUntil tells the companions at the time at that a secret's tones are
// over (ToneGuard), unless others still go out then. A companion that takes
// over a call whose former server sent some calls it for them.
func (c *Call) TonesUntil(at time.Time) {
	c.tonesOut++
	c.e.AfterFuncAt(at, func() {
		if c.tonesOut--; c.tonesOut == 0 && !c.ended {
			c.secretTones(false)
		}
	})
}

func (c *Call) secretTones(sending bool) {
	for _, comp := range c.companions {
		if g, ok := comp.(ToneGuard); ok {
			g.SecretTones(c, sending)
		}
	}
}

// doorTime counts an opening and says whether it is not too many.
func (e *Engine) doorTime(door, person string) bool {
	now := e.now()
	if e.doorTimes == nil {
		e.doorTimes = map[string][]doorUse{}
	}
	uses := slices.DeleteFunc(e.doorTimes[door], func(u doorUse) bool { return now.Sub(u.at) >= time.Minute })
	mine := 0
	ok := len(uses) < doorPerMinute
	for _, u := range uses {
		if u.person == person {
			mine++
			ok = ok && now.Sub(u.at) >= doorPause
		}
	}
	if ok = ok && mine < doorPerPerson; ok {
		uses = append(uses, doorUse{person: person, at: now})
	}
	e.doorTimes[door] = uses
	return ok
}

type doorUse struct {
	person string
	at     time.Time
}

// steer runs a request that sends the call on or brings somebody in. Made
// for the extension by somebody else (ForAnother), the number it leads to is
// not one the extension's person chose, so it opens no door for them.
func (c *Call) steer(opts []ControlOption, fn func() error) error {
	was := c.steered
	c.steered = was || controlRuleOf(opts).another
	err := fn()
	if err != nil && !errors.Is(err, errStopPending) {
		c.steered = was
	}
	return err
}

// doorKey opens the door when a party who may presses its key. Anybody
// else's key does nothing.
func (c *Call) doorKey(l *Leg, digit string) {
	if c.state != CallTalking || !slices.Contains(c.parties, l) || c.e.cfg.Doors == nil {
		return
	}
	station, d := c.doorOf(c.parties)
	if station == nil || station == l || d.Key == "" || digit != d.Key || c.onHold(l) {
		return
	}
	person, outside := c.doorPerson(l)
	if person == "" || !d.People[person] || outside && (!d.Outside || c.steered) {
		return
	}
	err := c.openDoor(station, d, person)
	if c.e.cfg.DoorOpened != nil {
		c.e.cfg.DoorOpened(DoorOpening{CallID: c.ID, DoorID: d.ExtensionID, ExtensionID: person, DeviceID: l.Device.ID, Outside: outside, Err: err})
	}
}

// deafDoor says whether leg l's tones stay out of the call's bridge: a door
// station is in it or comes in with an answer.
func (c *Call) deafDoor(l *Leg) bool {
	if c.e.cfg.Doors == nil {
		return false
	}
	in := make([]*Leg, 0, len(c.legs))
	for _, o := range c.legs {
		if o != l && (o == c.caller || o.State == LegUp || o.bridge != "" && o.bridge == c.bridge) {
			in = append(in, o)
		}
	}
	station, _ := c.doorOf(in)
	return station != nil
}

// seatForDoor takes the tones of the parties already in the bridge out of
// it before a door station joins them, and lets them through again once
// it left. Asterisk decides about a channel's tones as it joins, so each
// leaves the bridge for the moment.
func (c *Call) seatForDoor(joining *Leg) error {
	if c.e.cfg.Doors == nil || !c.bridgeAlive || c.bridge == "" {
		return nil
	}
	coming := false
	if joining != nil {
		_, coming = c.e.door(joining.Device.ExtensionID)
	}
	for _, l := range c.legs {
		if l == joining || l.Gone || l.bridge != c.bridge {
			continue
		}
		absorb := coming || c.deafDoor(l)
		if l.absorbed == absorb {
			continue
		}
		if err := c.reseat(l, c.bridge, absorb); err != nil {
			return err
		}
	}
	return nil
}

// reseat takes a leg out of the bridge it is in and puts it back with its
// tones in the bridge or out of it.
func (c *Call) reseat(l *Leg, bridge asterisk.BridgeID, absorb bool) error {
	ch := l.Channel
	if err := c.Do("take out for the door", func(ctx context.Context, p asterisk.Port) error {
		return p.RemoveFromBridge(ctx, bridge, ch)
	}); err != nil && !errors.Is(err, asterisk.ErrInvalidState) {
		return err
	}
	l.bridge = ""
	return c.seatIn(l, bridge, absorb)
}

// seatIn puts a leg into a bridge, its tones with it unless absorb.
func (c *Call) seatIn(l *Leg, bridge asterisk.BridgeID, absorb bool) error {
	id, quiet := l.Channel, c.seatedQuietly(bridge)
	err := c.Do("add to bridge", func(ctx context.Context, p asterisk.Port) error {
		return p.AddToBridge(ctx, bridge, id, asterisk.BridgeOptions{AbsorbDTMF: absorb, KeepNames: quiet})
	})
	if err == nil {
		l.bridge, l.absorbed = bridge, absorb
	}
	return err
}

// doorFor returns the door on the call when the extension is listed for it
// and is not the station itself.
func (c *Call) doorFor(extension string) (Door, bool) {
	legs := c.parties
	if c.state != CallTalking {
		legs = c.legs
	}
	station, d := c.doorOf(legs)
	return d, station != nil && d.ExtensionID != extension && d.People[extension]
}

// seatInRoom puts a leg into a conference room's bridge. In a room that
// passes tones on they stay out of the bridge while a door station is in it
// (#2768): its code comes from the engine alone, and the engine opens no
// door from a room.
func (c *Call) seatInRoom(r *confRoom, room ConferenceRoom, l *Leg) error {
	if err := c.e.roomForDoor(r, l); err != nil {
		return err
	}
	return c.seatIn(l, r.bridge, !room.DTMFPassthrough || c.e.doorInRoom(r, l))
}

// doorInRoom says whether a door station is in the room beside leg l.
func (e *Engine) doorInRoom(r *confRoom, l *Leg) bool {
	return slices.ContainsFunc(r.members, func(m *confApp) bool {
		o := m.call.caller
		if o == nil || o == l || o.Gone {
			return false
		}
		_, ok := e.door(o.Device.ExtensionID)
		return ok
	})
}

// roomForDoor is seatForDoor for a conference room that passes tones on.
func (e *Engine) roomForDoor(r *confRoom, joining *Leg) error {
	if e.cfg.Doors == nil {
		return nil
	}
	coming := false
	if joining != nil {
		_, coming = e.door(joining.Device.ExtensionID)
	}
	for _, m := range r.members {
		c, l := m.call, m.call.caller
		if l == nil || l == joining || l.Gone || l.bridge != r.bridge || !m.room.DTMFPassthrough {
			continue
		}
		absorb := coming || e.doorInRoom(r, l)
		if l.absorbed == absorb {
			continue
		}
		if err := c.reseat(l, r.bridge, absorb); err != nil {
			return err
		}
	}
	return nil
}
