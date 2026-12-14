package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Companion runs next to a call's application once the call is answered,
// for as long as the call lasts: call recording now, listening in later.
// The application decides where the call goes; a companion only watches
// and adds media of its own (recordings, snoop channels, playbacks into
// the bridge). The engine calls its methods from its loop, one at a time.
type Companion interface {
	// Name is a short lowercase name, unique among a call's companions.
	Name() string
	// Changed runs after the call was answered and after each change of
	// its parties (a transfer, a merge, a party that left, the end of a
	// hold), once the step that changed them is complete.
	Changed(c *Call)
	// Event gets every event about the call's legs (leg is set), and
	// about the playbacks, recordings and snoop channels the companion
	// started (leg is nil). It runs after the application's Event.
	Event(c *Call, leg *Leg, ev asterisk.Event)
	// End runs when the call ends, before its legs hang up and before the
	// last journal record is saved.
	End(c *Call)
}

// PartyGuard is an optional part of a Companion. The engine calls
// BeforePartyChange before anyone else joins an answered call (a blind
// transfer, parking, an attended transfer, a merge), before the bridge
// changes, so the companion can finish what belongs to the parties who
// talked so far: the recorder ends the recording there. An answer of false
// refuses the change and the call goes on with the parties it has; the
// engine never asks it to refuse for an emergency call or a transfer to an
// emergency number (emergency is true then, and the answer is ignored).
type PartyGuard interface {
	BeforePartyChange(c *Call, emergency bool) bool
}

// Companions picks the companions of a call. The engine asks it once, when
// the call is answered for the first time; nil or an empty list means
// none.
type Companions func(c *Call) []Companion

// snoopRef ties a snoop channel to its call and companion.
type snoopRef struct {
	call *Call
	comp Companion
	gone bool
}

// Attach adds a companion to the call; one with the same name is replaced.
// Changed runs for it after the current step.
func (c *Call) Attach(comp Companion) {
	if c.helpLine {
		// A call to a help line has no companions: no recording.
		return
	}
	for i, have := range c.companions {
		if have.Name() == comp.Name() {
			c.companions[i] = comp
			c.companionsDue = true
			return
		}
	}
	c.companions = append(c.companions, comp)
	c.companionsDue = true
}

// Companion returns the call's companion of that name, or nil.
func (c *Call) Companion(name string) Companion {
	for _, comp := range c.companions {
		if comp.Name() == name {
			return comp
		}
	}
	return nil
}

// Parties returns the legs that talk in the answered call: two, or three in
// a conference of three. It is empty before the call is answered.
func (c *Call) Parties() []*Leg { return append([]*Leg(nil), c.parties...) }

// Bridge returns the id of the call's mixing bridge, "" while it has none.
func (c *Call) Bridge() asterisk.BridgeID {
	if !c.bridgeAlive {
		return ""
	}
	return c.bridge
}

// Engine-side bookkeeping of companions.

// partiesChanged marks the call's companions for a Changed call after the
// current step.
func (c *Call) partiesChanged() { c.companionsDue = true }

// beforePartyChange asks the call's PartyGuards before another party
// joins. It answers ErrRecordingNotStopped when one of them refuses; an
// emergency call, or a transfer to an emergency number (emergency), is
// never refused.
func (c *Call) beforePartyChange(emergency bool) error {
	emergency = emergency || c.rec.Emergency
	ok := true
	for _, companion := range c.companions {
		if guard, is := companion.(PartyGuard); is && !guard.BeforePartyChange(c, emergency) {
			ok = false
		}
	}
	if c.ended {
		return ErrCallNotFound
	}
	if !ok && !emergency {
		return ErrRecordingNotStopped
	}
	return nil
}

// stepDone runs after every event, timer and request the loop handled: it
// attaches the companions of calls answered for the first time and tells
// companions about changed parties.
func (e *Engine) stepDone() {
	for _, c := range e.order {
		if c.listen != nil {
			c.listenAnswered()
		}
		if c.ended || !c.companionsDue || c.state != CallTalking {
			continue
		}
		c.companionsDue = false
		if !c.companionsAsked {
			c.companionsAsked = true
			if e.cfg.Companions != nil {
				for _, comp := range e.cfg.Companions(c) {
					c.Attach(comp)
				}
				c.companionsDue = false
			}
		}
		c.notifyCompanions()
		if !c.ended && c.dirty {
			c.save()
		}
	}
}

func (c *Call) notifyCompanions() {
	for _, comp := range append([]Companion(nil), c.companions...) {
		if c.ended {
			break
		}
		comp.Changed(c)
	}
}

// companionEvent hands a leg's event to the call's companions.
func (c *Call) companionEvent(leg *Leg, ev asterisk.Event) {
	for _, comp := range append([]Companion(nil), c.companions...) {
		if c.ended {
			return
		}
		comp.Event(c, leg, ev)
	}
}

// endCompanions runs End of every companion of a call that ends.
func (c *Call) endCompanions() {
	comps := c.companions
	for _, comp := range comps {
		comp.End(c)
	}
}

// PlayFor plays media for a companion to a leg, or into the call's bridge
// when leg is nil. Its PlaybackStarted and PlaybackFinished go to the
// companion's Event.
func (c *Call) PlayFor(comp Companion, leg *Leg, media ...string) (asterisk.PlaybackID, error) {
	c.seq++
	id := asterisk.PlaybackID(fmt.Sprintf("%s-p%d", c.ID, c.seq))
	req := asterisk.PlayRequest{ID: id, Media: media}
	if leg != nil {
		req.Channel = leg.Channel
	} else {
		if !c.bridgeAlive {
			return "", errors.New("engine: the call has no bridge")
		}
		req.Bridge = c.bridge
	}
	key := playbackKey(id)
	c.e.media[key] = &mediaRef{call: c, leg: leg, comp: comp}
	err := c.Do("play", func(ctx context.Context, p asterisk.Port) error { return p.Play(ctx, req) })
	if err != nil {
		delete(c.e.media, key)
		return "", err
	}
	return id, nil
}

// StopPlaybackFor stops a playback a companion started.
func (c *Call) StopPlaybackFor(id asterisk.PlaybackID) error {
	return c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
}

// RecordFor starts a recording for a companion: of the call's bridge when
// req names neither a channel nor a bridge, else of what it names (a snoop
// channel the companion made). RecordingStarted and then
// RecordingFinished or RecordingFailed go to the companion's Event.
func (c *Call) RecordFor(comp Companion, req asterisk.RecordRequest) error {
	if err := c.refuseOnHelpLine(); err != nil {
		return err
	}
	if req.Channel == "" && req.Bridge == "" {
		if !c.bridgeAlive {
			return errors.New("engine: the call has no bridge")
		}
		req.Bridge = c.bridge
	}
	key := recordingKey(req.Name)
	c.e.media[key] = &mediaRef{call: c, comp: comp}
	err := c.Do("record", func(ctx context.Context, p asterisk.Port) error { return p.Record(ctx, req) })
	if err != nil {
		delete(c.e.media, key)
	}
	return err
}

// StopRecordingFor ends a recording a companion started and keeps the
// file.
func (c *Call) StopRecordingFor(name string) error {
	return c.Do("stop recording", func(ctx context.Context, p asterisk.Port) error { return p.StopRecording(ctx, name) })
}

// SnoopFor makes a snoop channel for a companion on a leg: it hears what
// spy says (in: what the leg's party says). The snoop channel's events
// (StasisStart first) go to the companion's Event with leg nil; it ends
// with the leg it snoops on, or when the call ends.
func (c *Call) SnoopFor(comp Companion, leg *Leg, id asterisk.ChannelID, spy asterisk.Direction) error {
	if err := c.refuseOnHelpLine(); err != nil {
		return err
	}
	if leg == nil || leg.Gone {
		return errors.New("engine: no leg to snoop on")
	}
	c.e.snoops[id] = &snoopRef{call: c, comp: comp}
	_, err := func() (asterisk.Channel, error) {
		var ch asterisk.Channel
		err := c.Do("snoop", func(ctx context.Context, p asterisk.Port) error {
			var err error
			ch, err = p.Snoop(ctx, asterisk.SnoopRequest{ID: id, Channel: leg.Channel, Spy: spy, Whisper: asterisk.DirectionNone, AppArgs: []string{"snoop", c.ID}})
			return err
		})
		return ch, err
	}()
	if err != nil {
		delete(c.e.snoops, id)
	}
	return err
}

// HangupSnoop ends a snoop channel a companion made.
func (c *Call) HangupSnoop(id asterisk.ChannelID) {
	ref, ok := c.e.snoops[id]
	if !ok || ref.gone {
		return
	}
	err := c.Do("hang up snoop", func(ctx context.Context, p asterisk.Port) error { return p.Hangup(ctx, id, asterisk.CauseNormal) })
	if err == nil || errors.Is(err, asterisk.ErrNotFound) {
		ref.gone = true
	}
}

// snoopEvent hands an event about a snoop channel to its companion. It
// reports false when the channel is no snoop channel the engine made.
func (e *Engine) snoopEvent(id asterisk.ChannelID, ev asterisk.Event) bool {
	ref, ok := e.snoops[id]
	if !ok {
		return false
	}
	switch ev.(type) {
	case asterisk.ChannelDestroyed:
		delete(e.snoops, id)
	case asterisk.StasisEnd, asterisk.ChannelHangupRequest:
		ref.gone = true
	}
	c := ref.call
	if _, known := e.calls[c.ID]; known {
		ref.comp.Event(c, nil, ev)
		if c.dirty {
			c.save()
		}
	}
	return true
}

// cleanupSnoops hangs up the snoop channels of an ended call.
func (c *Call) cleanupSnoops() {
	for id, ref := range c.e.snoops {
		if ref.call == c && !ref.gone {
			c.HangupSnoop(id)
		}
	}
}

// forgetSnoops drops the snoop channels of a call the engine forgets.
func (e *Engine) forgetSnoops(c *Call) {
	for id, ref := range e.snoops {
		if ref.call == c {
			delete(e.snoops, id)
		}
	}
}

// AddSpan adds a stretch to the call's journal that runs next to the
// others, such as a recorded span, and returns its index for
// UpdateSpan. It does not close the open segment.
func (c *Call) AddSpan(s Segment) int {
	if s.StartedAt.IsZero() {
		s.StartedAt = c.e.now()
	}
	c.rec.Segments = append(c.rec.Segments, s)
	c.dirty = true
	return len(c.rec.Segments) - 1
}

// UpdateSpan changes a segment AddSpan added.
func (c *Call) UpdateSpan(i int, fn func(s *Segment)) {
	if i < 0 || i >= len(c.rec.Segments) {
		return
	}
	fn(&c.rec.Segments[i])
	c.dirty = true
}

// WithCall runs fn on a live call in the engine's loop and returns its
// error; ErrCallNotFound when no live call has the id. The API's call
// control uses it for companions (recording on demand).
func (e *Engine) WithCall(ctx context.Context, callID string, fn func(c *Call) error) error {
	out := make(chan error, 1)
	if !e.post(func() {
		c, ok := e.calls[callID]
		if !ok || c.ended {
			out <- ErrCallNotFound
			return
		}
		err := fn(c)
		if !c.ended && c.dirty {
			c.save()
		}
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
