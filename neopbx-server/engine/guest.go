package engine

import (
	"context"
	"strings"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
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
	// ID names the guest's slot; GuestEnded gets it back.
	ID string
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
	src := e.cfg.Guests
	c.OnEnd(func(*Call) { src.GuestEnded(g.ID) })
	c.rec.Direction = DirectionInbound
	c.rec.DepartmentID = g.DepartmentID
	c.rec.From = Party{Name: g.Name}
	c.limitFor = g.MaxDuration
	c.publish(LiveCallStarted)
	c.sendTo(g.Destination)
}
