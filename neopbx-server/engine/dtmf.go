package engine

import (
	"context"
	"errors"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// ErrDigits is returned for DTMF digits that are not 0-9, A-D, * or #.
var ErrDigits = errors.New("engine: digits must be 0-9, A-D, * or #, at most 40")

// SendDTMF plays digits into an answered call for an extension's party:
// the other parties hear them, as when the extension's phone sends them
// (a menu of a system at the far end, a door opener). It is the call
// control API's DTMF request.
func (e *Engine) SendDTMF(ctx context.Context, callID, extensionID, digits string, opts ...ControlOption) error {
	digits = strings.ToUpper(digits)
	if digits == "" || len(digits) > 40 || strings.Trim(digits, "0123456789ABCD*#") != "" {
		return ErrDigits
	}
	return e.control(ctx, callID, extensionID, func(c *Call, l *Leg) error {
		if c.state != CallTalking {
			return ErrNotAnswered
		}
		if station, _ := c.doorOf(c.parties); station != nil && station != l {
			// Tones to a door station are its code: OpenDoor alone sends it
			return ErrNotPossibleForThisCall
		}
		for _, p := range c.parties {
			if p == l || p.Gone {
				continue
			}
			ch := p.Channel
			if err := c.Do("send dtmf", func(ctx context.Context, port asterisk.Port) error {
				return port.SendDTMF(ctx, ch, asterisk.DTMF{Digits: digits})
			}); err != nil {
				return err
			}
		}
		return nil
	}, opts...)
}
