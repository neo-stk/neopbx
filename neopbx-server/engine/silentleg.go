package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// A leg to an outside number that is not OutboundDial's, such as a mobile beside an
// extension's phones or a fax, goes on to its next line in the same way (#3390): when the
// provider's server sent nothing back at all, not even 100 Trying, for serverSilence, or
// connectSilence over TCP and TLS, and another line can take it now. The leg then ends as
// one Asterisk gave up after 32 seconds, and whoever dialled it tries the next line.

// LeaveSilent has a leg left when nothing comes back from its line. rest are the lines
// whoever dialled it still has to try. An emergency call has rules of its own.
func (c *Call) LeaveSilent(l *Leg, rest []TrunkChoice) {
	if l == nil || l.Gone || c.rec.Emergency || !slices.ContainsFunc(rest, func(ch TrunkChoice) bool { return ch.Skipped == "" }) {
		return
	}
	l.rest = rest
	l.word = c.e.after(c.e.firstWord(l.Trunk), func() { c.hearLeg(l) })
}

// another reports whether one of a leg's other lines can take a call now.
func (c *Call) another(l *Leg) bool {
	return slices.ContainsFunc(l.rest, func(ch TrunkChoice) bool {
		return ch.Skipped == "" && c.e.trunkUnusable(c, ch.TrunkID, false) == ""
	})
}

// hearLeg asks Asterisk beside the loop whether anything came back, and leaves the leg if
// not. While Asterisk cannot say it asks again.
func (c *Call) hearLeg(l *Leg) {
	l.word = nil
	if l.awaitsPlace {
		l.word = c.e.after(time.Second, func() { c.hearLeg(l) }) // not dialled yet
		return
	}
	quiet := func() bool {
		return !c.ended && !l.Gone && !l.asking && !l.unmade && l.State == LegNew && !l.progress
	}
	if !quiet() || !c.another(l) {
		return
	}
	said := false
	c.e.beside(func(ctx context.Context, p asterisk.Port) (err error) {
		said, err = lineSaid(ctx, p, l.Channel)
		return err
	}, func(err error) {
		// An answer whose event is here counts, whatever was told
		c.e.handleWaiting()
		switch {
		case !quiet() || err == nil && said:
		case err != nil:
			l.word = c.e.after(time.Second, func() { c.hearLeg(l) })
		default:
			c.leaveLeg(l)
		}
	})
}

// leaveLeg hangs the leg up beside the loop. What the line does meanwhile waits for
// Asterisk's answer: once it is hung up nobody hears a late answer, and when it could not
// be, the answer counts and no other line is dialled.
func (c *Call) leaveLeg(l *Leg) {
	c.Logger().Info("a call to an outside number goes on: nothing came back from the provider's server", "trunk", l.Trunk)
	l.asking = true
	c.e.beside(func(ctx context.Context, p asterisk.Port) error {
		return p.Hangup(ctx, l.Channel, asterisk.CauseNormal)
	}, func(err error) {
		early := l.early
		l.asking, l.early = false, nil
		if err != nil {
			// It was not hung up, or it went by itself a moment before
			for _, ev := range early {
				c.e.dispatch(l, ev)
			}
			early = nil
		}
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			if !c.ended && !l.Gone && l.State == LegNew {
				l.word = c.e.after(time.Second, func() { c.hearLeg(l) })
			}
			return
		}
		if !l.Gone && !c.ended {
			// As when Asterisk gives a silent server up (408)
			l.leftSilent, l.Result, l.DialStatus = true, LegUnavailable, ""
			c.hungUp(l, asterisk.CauseNoUserResponse, nil)
			c.e.dispatch(l, asterisk.StasisEnd{At: asterisk.At{At: c.e.now()}, Channel: asterisk.Channel{ID: l.Channel}})
		}
		for _, ev := range early {
			if _, over := ev.(asterisk.ChannelDestroyed); over {
				c.e.dispatch(l, ev)
			}
		}
	})
}

// lineSaid reports whether the provider answered anything to a leg, also with 100 Trying,
// or whether it is up. Asterisk is asked once more after readsOn: it may have stood still
// and not read yet what came. An error says that nobody knows.
func lineSaid(ctx context.Context, p asterisk.Port, id asterisk.ChannelID) (said bool, err error) {
	ask := func() error {
		heard, err := p.Variable(ctx, id, "HANGUPCAUSE_KEYS()")
		if said = heard != ""; err != nil || said {
			return err
		}
		ch, err := p.Channel(ctx, id)
		said = ch.State == asterisk.StateUp
		return err
	}
	if err := ask(); err != nil || said {
		return said, err
	}
	select {
	case <-time.After(readsOn):
	case <-ctx.Done():
		return false, ctx.Err()
	}
	began := time.Now()
	err = ask()
	if err == nil && !said && time.Since(began) > readsOn {
		err = context.DeadlineExceeded // it stood still again
	}
	return said, err
}
