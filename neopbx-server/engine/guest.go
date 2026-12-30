package engine

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// A guest is a caller without an extension: a visitor on a company's
// website who presses the call button of a live chat widget
// (docs/live-chat.md). Its channel enters the application with the
// argument "guest" from a PJSIP endpoint "gst-..." that only the server
// reaches, and it may call exactly one destination: the one its grant
// names. The number it dials does not choose anything; the dialplan lets
// only GuestTarget through.

// GuestEndpointPrefix starts the PJSIP endpoint of every guest slot.
const GuestEndpointPrefix = "gst-"

// GuestTarget is the only extension a guest dials.
const GuestTarget = "call"

// Guest is a caller a GuestSource admitted.
type Guest struct {
	// ID names the guest's call; GuestEnded gets it back, and HangUpGuest
	// takes it.
	ID string
	// Back says that the guest calls into the call they have: their page was
	// loaded again.
	Back bool
	// Name is shown to the people the call rings.
	Name string
	// DepartmentID is the department the call counts in.
	DepartmentID string
	// Destination is the one place the call may go.
	Destination Ref
	// MaxDuration ends the answered call after this long; zero is no
	// limit.
	MaxDuration time.Duration
}

// GuestSource admits guests. ClaimGuest is asked once per call, from the
// engine's loop, and must not block; a slot without a grant, or one whose
// grant was used for a call already, answers false. GuestEnded is told
// when the call ends, also from the loop.
type GuestSource interface {
	ClaimGuest(ctx context.Context, resource string) (Guest, bool)
	GuestEnded(id string)
}

// routeGuestCall places a guest's call to the destination of its grant,
// or refuses it.
func (e *Engine) routeGuestCall(c *Call, ch asterisk.Channel) {
	resource := strings.TrimPrefix(ch.Endpoint(), "PJSIP/")
	if e.cfg.Guests == nil || !strings.HasPrefix(resource, GuestEndpointPrefix) || ch.Dialplan.Extension != GuestTarget {
		e.log.Warn("guest call refused", "call", c.ID, "endpoint", ch.Endpoint(), "extension", ch.Dialplan.Extension)
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseRejected)
		return
	}
	ctx, cancel := e.command()
	g, ok := e.cfg.Guests.ClaimGuest(ctx, resource)
	cancel()
	if !ok || g.Destination.IsZero() {
		e.log.Warn("guest call without a grant refused", "call", c.ID, "endpoint", resource)
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseRejected)
		return
	}
	if e.cfg.GuestText != nil {
		g.Name = e.cfg.GuestText(g.Name)
	}
	if g.Back {
		e.guestBack(c, g)
		return
	}
	src := e.cfg.Guests
	c.guest = g.ID
	c.OnEnd(func(*Call) { src.GuestEnded(g.ID) })
	c.rec.Direction = DirectionInbound
	c.rec.DepartmentID = g.DepartmentID
	c.rec.From = Party{Name: g.Name}
	c.limitFor = g.MaxDuration
	c.nameGuest(c.caller, g.Name)
	c.shownNumber = guestNumber
	c.publish(LiveCallStarted)
	c.sendTo(g.Destination)
}

// guestNumber stands where a phone shows a caller's number: a guest has
// none. Without anything there Asterisk calls them "anonymous", hides their
// name too, and a phone that refuses anonymous callers would not ring.
const guestNumber = "website"

// nameGuest puts the guest's name on their channel, where Asterisk takes it
// from for the phones that ring. The records keep no number.
func (c *Call) nameGuest(l *Leg, name string) {
	id := l.Channel
	for _, v := range [][2]string{{"CALLERID(num)", guestNumber}, {"CALLERID(name)", name}, {"CALLERID(pres)", "allowed"}} {
		_ = c.Do("name the guest", func(ctx context.Context, p asterisk.Port) error {
			return p.SetVariable(ctx, id, v[0], v[1])
		})
	}
}

// guestCall is the guest's call that is up, with their leg.
func (e *Engine) guestCall(id string) (*Call, *Leg) {
	for _, c := range e.calls {
		if id != "" && c.guest == id && !c.ended && c.caller != nil && !c.caller.Gone {
			return c, c.caller
		}
	}
	return nil, nil
}

// guestBack puts the channel of c, a guest whose page was loaded again, in
// the place of the one they had in their call: while they talk, and while
// they wait with music. The others hear no more than the moment without
// sound. Anywhere else, such as in a voicemail box, only the old channel
// hears what plays, so the new one is refused.
func (e *Engine) guestBack(c *Call, g Guest) {
	t, x := e.guestCall(g.ID)
	if t == nil || x.State != LegUp || x.bridge == "" || t.move != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseRejected)
		return
	}
	nl, ok := e.joinCall(c, t, RoleCaller)
	if !ok {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	t.nameGuest(nl, g.Name)
	err := error(nil)
	if x.bridge == t.bridge {
		err = t.addToBridge(nl)
	} else {
		bridge := x.bridge
		if err = t.Do("add to holding bridge", func(ctx context.Context, p asterisk.Port) error {
			return p.AddToBridge(ctx, bridge, nl.Channel, asterisk.BridgeOptions{Role: "participant"})
		}); err == nil {
			nl.bridge = bridge
		}
	}
	if err != nil {
		t.Logger().Warn("a guest who came back could not join their call", "err", err)
		t.Hangup(nl, asterisk.CauseNormal, LegFailed)
		t.save()
		return
	}
	nl.seat = x.Seat()
	t.caller = nl
	for i, p := range t.parties {
		if p == x {
			t.parties[i] = nl
		}
	}
	for _, fn := range e.moveWatchers {
		fn(t, x, nl)
	}
	for _, comp := range append([]Companion(nil), t.companions...) {
		if mv, ok := comp.(Mover); ok {
			mv.Moved(t, x, nl)
		}
	}
	t.partiesChanged()
	t.Hangup(x, asterisk.CauseNormal, LegMoved)
	t.Logger().Info("a guest came back into their call", "from", x.Channel, "to", nl.Channel)
	t.publish(LiveCallChanged)
	t.save()
}

// HangUpGuest ends the call of a guest whose browser is gone, as if they had
// hung up, and reports whether it was up. The browser can no longer send its
// BYE or CANCEL: a phone would go on ringing, a queue would keep the guest's
// place, and Asterisk ends an answered call only once it heard no audio for
// 45 seconds.
func (e *Engine) HangUpGuest(ctx context.Context, id string) (bool, error) {
	return inLoop(ctx, e, func() (bool, error) {
		c, l := e.guestCall(id)
		if c == nil {
			return false, nil
		}
		err := c.Do("hang up", func(ctx context.Context, p asterisk.Port) error {
			return p.Hangup(ctx, l.Channel, asterisk.CauseNormal)
		})
		if errors.Is(err, asterisk.ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	})
}
