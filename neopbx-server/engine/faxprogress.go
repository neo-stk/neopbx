package engine

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// How a fax call shows while it runs (docs/fax.md, Progress).
//
// A fax call carries a FaxCall: the box, the direction and how far the fax
// got. While res_fax runs on the channel the engine reads the fax's state
// once every FaxPollInterval through Config.FaxSessions (AMI's FAXSession
// action) and reports every change to the spec's Progress function and as
// the live event LiveCallFax. What Asterisk reports while a fax runs, and why the engine
// reads it this way, is measured in docs/fax.md.

// FaxStage is how far a fax call got.
type FaxStage string

// The stages of a fax call.
const (
	// FaxDialling: a sent fax's call is placed and rings.
	FaxDialling FaxStage = "dialling"
	// FaxConnected: the call is answered and the fax machines negotiate.
	FaxConnected FaxStage = "connected"
	// FaxTransferring: pages go over the line.
	FaxTransferring FaxStage = "transferring"
	// FaxEnded: the fax call ended; the result says how.
	FaxEnded FaxStage = "ended"
)

// The directions of a fax call.
const (
	FaxIn  = "in"
	FaxOut = "out"
)

// FaxCall is what a fax call is and how far it got.
type FaxCall struct {
	// BoxID is the fax box the fax goes into or comes from.
	BoxID     string
	Direction string
	Stage     FaxStage
	// Page is the page going over the line now, 1 for the first; 0 before
	// the first page. PagesDone are the pages that went over whole.
	Page, PagesDone int
	// PageCount is the number of pages of a sent fax; 0 for a received one,
	// whose page count is known only once it ended.
	PageCount int
	// RateBPS is the speed the machines agreed on, 0 before they did.
	RateBPS int
	// T38 is set once the fax runs over T.38.
	T38 bool
	// Pace is how far the page is and how long it takes (faxpace.go).
	Pace FaxPace
}

// FaxProgress is a change of a fax call's FaxCall.
type FaxProgress struct {
	CallID string
	At     time.Time
	FaxCall
}

// FaxPollInterval is how often the engine reads a running fax's state.
const FaxPollInterval = time.Second

// LiveCallFax carries a fax call whose progress changed: a page, the
// speed, the stage. It is the call's snapshot like every call event.
const LiveCallFax LiveEventType = "call.fax"

// markFax makes c a fax call of box in direction dir: its companions end (a
// recording that runs is dropped, docs/fax.md), no companion starts again,
// the calls that listen in on it end, and the listening stops.
func (c *Call) markFax(box, dir string) {
	if c.faxCall == nil {
		c.faxCall = &FaxCall{BoxID: box, Direction: dir, Stage: FaxConnected}
		if dir == FaxOut {
			c.faxCall.Stage = FaxDialling
		}
	} else if box != "" {
		c.faxCall.BoxID = box
	}
	if c.fax {
		return
	}
	c.fax = true
	c.stopListening(FaxNotHeard)
	if len(c.companions) > 0 {
		c.endCompanions()
		c.companions = nil
	}
	c.companionsAsked = true
	c.companionsDue = false
	for _, o := range c.e.order {
		if m := o.MonitorOf(); m != nil && m.CallID == c.ID && !o.ended {
			o.End(OutcomeAnswered, EndedBySystem, 0)
		}
	}
	c.dirty = true
}

// FaxState returns the call's FaxCall, nil for a call that is no fax.
func (c *Call) FaxState() *FaxCall {
	if c.faxCall == nil {
		return nil
	}
	f := *c.faxCall
	return &f
}

// faxProgress follows one fax on a channel: the polls and where changes go.
type faxProgress struct {
	leg *Leg
	// name is the channel's name, which AMI knows it by.
	name   string
	report func(FaxProgress)
	timer  *timer
	busy   bool
	// done stops the polls once the fax ended.
	done bool
}

// setFaxStage changes the fax call's stage and reports it.
func (c *Call) setFaxStage(stage FaxStage, report func(FaxProgress)) {
	f := c.faxCall
	if f == nil || f.Stage == stage {
		return
	}
	f.Stage = stage
	c.faxChanged(report)
}

// faxChanged publishes the fax call's state and hands it to report.
func (c *Call) faxChanged(report func(FaxProgress)) {
	if c.faxCall == nil {
		return
	}
	if !c.ended {
		c.publish(LiveCallFax)
	}
	if report != nil {
		report(FaxProgress{CallID: c.ID, At: c.e.now(), FaxCall: *c.faxCall})
	}
}

// startFaxPolls reads the fax's state from leg's channel once every
// FaxPollInterval until stopFaxPolls.
func (c *Call) startFaxPolls(leg *Leg, report func(FaxProgress)) *faxProgress {
	p := &faxProgress{leg: leg, report: report}
	c.scheduleFaxPoll(p)
	return p
}

func (c *Call) scheduleFaxPoll(p *faxProgress) {
	p.timer = c.e.after(FaxPollInterval, func() {
		p.timer = nil
		if p.done || c.ended || p.leg.Gone {
			return
		}
		c.pollFax(p)
		c.scheduleFaxPoll(p)
	})
}

func (c *Call) stopFaxPolls(p *faxProgress) {
	if p == nil || p.done {
		return
	}
	p.done = true
	c.e.cancel(p.timer)
	p.timer = nil
	if f, ok := c.e.cfg.FaxSessions.(FaxSessionForgetter); ok && p.name != "" {
		f.ForgetFaxSession(p.name)
	}
}

// FaxSessionForgetter is a FaxSessionReader that remembers something per
// channel (the server's keeps each channel's session number) and is told
// when the fax on a channel ended, so a channel name that comes again
// later never reads an old session.
type FaxSessionForgetter interface {
	ForgetFaxSession(channel string)
}

// FaxSessionState is what Asterisk says of a running fax: the page going
// over now, the pages that went over whole and the speed. Negotiated is
// set once the machines agreed on how to send.
type FaxSessionState struct {
	Page, PagesDone, RateBPS int
	Negotiated               bool
	// ECM is set once the machines agreed on error correction, T38 while
	// the fax runs over T.38.
	ECM, T38 bool
}

// FaxSessionReader reads the state of the fax res_fax runs on a channel,
// by the channel's name. The server's is AMI's FAXSession action
// (asterisk/ami, FaxSessions): res_fax answers it while the fax runs,
// unlike FAXOPT(pages), which says 0 until the fax ended (docs/fax.md).
type FaxSessionReader interface {
	FaxSession(ctx context.Context, channel string) (FaxSessionState, error)
}

// pollFax reads the fax's state outside the loop. A poll that is still on
// its way skips the next.
func (c *Call) pollFax(p *faxProgress) {
	reader := c.e.cfg.FaxSessions
	if p.busy || reader == nil {
		return
	}
	p.busy = true
	port, id, name := c.e.cfg.Asterisk, p.leg.Channel, p.name
	var st FaxSessionState
	c.Background(c.e.cfg.CommandTimeout, func(ctx context.Context) error {
		if name == "" {
			ch, err := port.Channel(ctx, id)
			if err != nil {
				return err
			}
			name = ch.Name
		}
		var err error
		st, err = reader.FaxSession(ctx, name)
		return err
	}, func(c *Call, err error) {
		p.busy = false
		p.name = name
		if p.done {
			return
		}
		if err != nil {
			c.Logger().Debug("could not read the fax's state", "err", err)
			return
		}
		c.noteFaxSession(st, p.report)
	})
}

// faxNextPageAfter is how long after a received page ended the next page
// is named: after the last page Asterisk names a page that never comes
// for about two seconds, while the machines say goodbye (docs/fax.md).
const faxNextPageAfter = 3 * time.Second

// FaxFollower turns what the polls of one fax read into its FaxCall. The
// engine follows its calls with one, and the fax service a fax that ran on
// in Asterisk while the server restarted.
type FaxFollower struct {
	// Resumed is set for a fax that ran before anyone followed it: when
	// its page began is not known.
	Resumed bool

	pacer faxPacer
	// ended is when the last page ended; began is set once the machines
	// agreed how to send, so the first page began (FaxResult.PageStarted).
	ended time.Time
	began bool
}

// Note returns f with what a poll read at now. Until the machines agreed
// the fax negotiates; from then on a page goes over. A sent fax's page
// never goes past its page count; a received fax, whose count nobody
// knows, names its next page faxNextPageAfter after a page ended. bits are
// the sizes of a sent fax's pages, nil while nobody knows them.
func (w *FaxFollower) Note(now time.Time, f FaxCall, st FaxSessionState, bits []FaxPageBits) FaxCall {
	if st.PagesDone > f.PagesDone {
		f.PagesDone = st.PagesDone
		// The pages of a fax that ran on ended before anyone looked
		if !w.Resumed {
			w.ended = now
		}
	}
	if !st.Negotiated {
		return f
	}
	w.began = true
	f.Stage = FaxTransferring
	if st.RateBPS > 0 {
		f.RateBPS = st.RateBPS
	}
	f.Page = max(st.Page, f.PagesDone+1)
	if f.PageCount > 0 && f.Page > f.PageCount {
		f.Page = f.PageCount
	}
	if f.Direction == FaxIn && f.PagesDone > 0 && now.Sub(w.ended) < faxNextPageAfter {
		f.Page = f.PagesDone
	}
	// A page began when the one before it ended, the first one now
	began, running := now, f.Page
	if f.PagesDone > 0 && !w.ended.IsZero() {
		began = w.ended
	}
	if f.Page <= f.PagesDone {
		running = 0
	}
	w.pacer.in = f.Direction == FaxIn
	f.Pace = w.pacer.next(now, began, running, f.PageCount, f.RateBPS, st.ECM, !w.Resumed, bits)
	if running > 0 {
		w.Resumed = false
	}
	return f
}

// noteFaxSession takes what a poll read.
func (c *Call) noteFaxSession(st FaxSessionState, report func(FaxProgress)) {
	f := c.faxCall
	if f == nil || f.Stage == FaxEnded || f.Stage == FaxDialling {
		return
	}
	var bits []FaxPageBits
	if c.faxPageBits != nil {
		bits = c.faxPageBits()
	}
	next := c.faxFollow.Note(c.e.now(), *f, st, bits)
	if next == *f {
		return
	}
	*f = next
	c.faxChanged(report)
}

// noteFaxMode takes res_fax's FAXMODE, which it sets when the fax switches
// to T.38.
func (c *Call) noteFaxMode(ev asterisk.Event, report func(FaxProgress)) {
	v, ok := ev.(asterisk.ChannelVarset)
	if !ok || v.Variable != faxModeVar || c.faxCall == nil || c.faxCall.Stage == FaxEnded {
		return
	}
	t38 := strings.EqualFold(v.Value, "T38")
	if t38 == c.faxCall.T38 {
		return
	}
	c.faxCall.T38 = t38
	c.faxChanged(report)
}

// faxModeVar is the variable res_fax keeps the fax's transport in.
const faxModeVar = "FAXMODE"

// endFax marks the fax call's FaxCall as ended with what the result says.
func (c *Call) endFax(r FaxResult, report func(FaxProgress)) {
	f := c.faxCall
	if f == nil || f.Stage == FaxEnded {
		return
	}
	if r.Pages > f.PagesDone {
		f.PagesDone = r.Pages
	}
	if r.RateBPS > 0 {
		f.RateBPS = r.RateBPS
	}
	f.T38 = f.T38 || r.T38
	f.Page, f.Pace = 0, FaxPace{}
	f.Stage = FaxEnded
	c.faxChanged(report)
}

// ErrNotAFaxCall refuses CancelFax on a call that is no fax being sent.
var ErrNotAFaxCall = errors.New("engine: the call is no fax being sent")

// CancelFax ends a fax the server sends, at any step: while it dials the
// call is cancelled, once answered it is hung up, so the far end keeps the
// pages that went over whole. The result comes through the request's Done
// as for every fax, with Cancelled set.
func (e *Engine) CancelFax(ctx context.Context, callID string) error {
	out := make(chan error, 1)
	if !e.post(func() {
		err := e.cancelFax(callID)
		e.saveDirty()
		out <- err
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

func (e *Engine) cancelFax(callID string) error {
	c, ok := e.calls[callID]
	if !ok || c.ended {
		return ErrCallNotFound
	}
	a, ok := c.app.(*faxSend)
	if !ok {
		return ErrNotAFaxCall
	}
	a.cancel(c)
	return nil
}

// faxReturned reads the result of a fax that came back to an engine that
// does not know its call, hands it to Config.FaxReturned and hangs the
// channel up. The previous server's call ended with it; the new engine
// makes no call of it.
func (e *Engine) faxReturned(ch asterisk.Channel) {
	port, done, timeout := e.cfg.Asterisk, e.cfg.FaxReturned, e.cfg.CommandTimeout
	log := e.log.With("channel", ch.ID)
	log.Info("a fax came back after a restart")
	go func() {
		ctx, cancel := context.WithTimeout(e.runCtx, 2*timeout)
		defer cancel()
		vals := map[string]string{}
		for _, name := range append([]string{astconf.FaxVarFile}, astconf.FaxResultVars...) {
			if v, err := port.Variable(ctx, ch.ID, name); err == nil {
				vals[name] = v
			}
		}
		if err := port.Hangup(ctx, ch.ID, asterisk.CauseNormal); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			log.Warn("could not hang up the fax that came back", "err", err)
		}
		if done == nil || vals[astconf.FaxVarFile] == "" {
			return
		}
		s := faxSession{vars: vals}
		s.parse()
		s.result.Outcome = OutcomeAnswered
		done(vals[astconf.FaxVarFile], s.result)
	}()
}
