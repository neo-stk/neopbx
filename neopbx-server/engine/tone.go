package engine

import (
	"context"
	"errors"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// tone has a caller hear the ringing tone from now on, or no more. Asterisk is asked beside the
// loop (soon). While it has not answered it is asked nothing else about the tone, and its answer
// is followed by what holds then: a tone that comes late never goes on over a conversation.
func (c *Call) tone(l *Leg, on bool) {
	l.toneOn, l.toneUp = on, l.State == LegUp
	if l.toneOut {
		return
	}
	id, op := l.Channel, "stop ringing caller"
	if on {
		op = "ring caller"
	}
	l.toneOut = !c.e.soon(func(ctx context.Context, p asterisk.Port) error {
		if on {
			return p.Ring(ctx, id)
		}
		return p.StopRing(ctx, id)
	}, func(err error, late bool) {
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			c.Logger().Warn("Asterisk command failed", "op", op, "err", err)
		}
		if !late {
			return
		}
		l.toneOut = false
		if l.Gone || l.call == nil || l.call.ended {
			return
		}
		if on && l.toneOn && l.State == LegUp && !l.toneUp {
			// The answer to the caller ends the tone by itself, and it came before the tone
			l.toneOn = false
		}
		if l.toneOn != on {
			l.call.tone(l, l.toneOn)
		}
	})
}
