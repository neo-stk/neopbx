package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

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
// refuses the change and the call goes on with the parties it has.
//
// A recording is stopped with StopRecordingLater, so the loop never waits
// for Asterisk; while an answer is out, the engine holds the change back
// and asks again once every answer is in (change.Again). An emergency call
// or a transfer to an emergency number (change.Emergency) is never held
// back or refused: the answer is ignored.
type PartyGuard interface {
	BeforePartyChange(c *Call, change PartyChange) bool
}

// MoveGuard is an optional part of a Companion. The engine calls
// BeforeMove when a party's call moves to a phone number (to is a leg on
// a trunk), before the person who answered there is bridged, so what must
// not go on with them ends first. It answers as BeforePartyChange does,
// and is held back for stops the same way.
type MoveGuard interface {
	BeforeMove(c *Call, from, to *Leg, change PartyChange) bool
}

// LegFollower is an optional part of a Companion that belongs to one leg, such
// as a meeting's room. When that leg moves into another call (an attended
// transfer, a merge), before it is bridged there, the companion Follow answers
// joins that call; nil for a leg it does not follow.
type LegFollower interface {
	Follow(from, to *Call, leg *Leg) Companion
}

// followLeg has the companions of from go with a leg into c.
func (c *Call) followLeg(from *Call, leg *Leg) {
	for _, companion := range slices.Clone(from.companions) {
		if f, is := companion.(LegFollower); is {
			if next := f.Follow(from, c, leg); next != nil {
				c.Attach(next)
			}
		}
	}
}

// PartyChange is what BeforePartyChange is told about a change of parties.
type PartyChange struct {
	// Emergency: the call is an emergency call or goes to an emergency
	// number; the change goes ahead whatever the answer.
	Emergency bool
	// Again: the change was held back for the answers of stops the guard
	// asked for, and they are in now.
	Again bool
	// Quiet: the one who asked for the change hears about a refusal (a
	// supervisor who barges in); the call itself hears nothing.
	Quiet bool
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
	// mix is the recording of a conference room the channel listens for, in
	// room, to the channel of; it has no companion of the call.
	mix  *confMix
	of   asterisk.ChannelID
	room *confRoom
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
// joins. It answers errStopPending while a stop of a recording is out (the
// change runs again later, see guarded), and ErrRecordingNotStopped when a
// guard refuses. An emergency call, or a transfer to an emergency number
// (emergency), is never held back or refused.
func (c *Call) beforePartyChange(emergency bool) error {
	return c.guardParties(PartyChange{Emergency: emergency})
}

// guardParties is beforePartyChange with the whole change.
func (c *Call) guardParties(change PartyChange) error {
	emergency := change.Emergency || c.rec.Emergency
	ok := true
	change.Emergency, change.Again = emergency, c.e.guardAgain
	for _, companion := range c.companions {
		if guard, is := companion.(PartyGuard); is && !guard.BeforePartyChange(c, change) {
			ok = false
		}
	}
	if c.ended {
		return ErrCallNotFound
	}
	if emergency {
		return nil
	}
	if c.stopsOut > 0 {
		c.e.guardWaits = append(c.e.guardWaits, c)
		return errStopPending
	}
	if !ok {
		return ErrRecordingNotStopped
	}
	return nil
}

// beforeMove asks the call's MoveGuards before the new leg of a move to a
// phone number is bridged; it answers as beforePartyChange does.
func (c *Call) beforeMove(from, to *Leg) error {
	if to.Trunk == "" {
		return nil
	}
	emergency := c.rec.Emergency
	ok := true
	change := PartyChange{Emergency: emergency, Again: c.e.guardAgain}
	for _, companion := range c.companions {
		if guard, is := companion.(MoveGuard); is && !guard.BeforeMove(c, from, to, change) {
			ok = false
		}
	}
	if c.ended {
		return ErrCallNotFound
	}
	if emergency {
		return nil
	}
	if c.stopsOut > 0 {
		c.e.guardWaits = append(c.e.guardWaits, c)
		return errStopPending
	}
	if !ok {
		return ErrRecordingNotStopped
	}
	return nil
}

// refusedChange marks the calls a refused change of parties asked: their
// companions look at the parties again, which have stayed the same. A
// change that waits for a stop (errStopPending) marks nothing yet.
func refusedChange(err error, calls ...*Call) {
	if errors.Is(err, errStopPending) {
		return
	}
	for _, c := range calls {
		c.partiesChanged()
	}
}

// errStopPending: a change of parties waits for Asterisk's answer to the
// stop of a recording. guarded runs it again once the answer is in.
var errStopPending = errors.New("engine: a recording stop is still being answered")

// maxGuardRounds is how often guarded runs a change again for stops.
const maxGuardRounds = 3

// guarded runs op, a change of parties, and report with op's error. When
// op waits for a recording stop (errStopPending), it runs again once
// Asterisk answered every stop of the calls it waits for, without holding
// up the loop meanwhile; after maxGuardRounds the change is refused.
// The calls whose guards ended their recordings for a change that did not
// happen look at their parties again.
//
// The wait belongs to the request (P138b): once ctx ends, no round runs
// any more, nothing is carried out and report gets ctx's error.
func (e *Engine) guarded(ctx context.Context, op func() error, report func(error)) {
	e.guardRound(ctx, op, report, 0, nil)
}

func (e *Engine) guardRound(ctx context.Context, op func() error, report func(error), round int, asked []*Call) {
	// A change may start another one (a move makes a supervisor's
	// session follow): each keeps its own round.
	outerAgain, outerWaits := e.guardAgain, e.guardWaits
	e.guardAgain, e.guardWaits = round > 0, nil
	var err error
	if err = ctx.Err(); err == nil {
		err = op()
	}
	waits := e.guardWaits
	e.guardAgain, e.guardWaits = outerAgain, outerWaits
	for _, c := range waits {
		if !slices.Contains(asked, c) {
			asked = append(asked, c)
		}
	}
	if errors.Is(err, errStopPending) {
		if round < maxGuardRounds {
			e.afterStops(waits, func() { e.guardRound(ctx, op, report, round+1, asked) })
			return
		}
		err = ErrRecordingNotStopped
	}
	if err != nil {
		for _, c := range asked {
			if !c.ended {
				c.partiesChanged()
			}
		}
	}
	report(err)
}

// Guarded runs op, an application's change of another call's parties (a
// supervisor who barges in), as the engine runs its own (guarded): when a
// recording stop holds it back, op runs again once the stop is answered,
// and report gets op's last error. Loop only.
// The wait belongs to ctx: once it ends, nothing more is carried out.
func (c *Call) Guarded(ctx context.Context, op func() error, report func(error)) {
	c.e.guarded(ctx, op, report)
}

// afterStops runs fn in the loop once none of calls has a stop out.
func (e *Engine) afterStops(calls []*Call, fn func()) {
	left := 0
	once := func() {
		left--
		if left == 0 {
			fn()
		}
	}
	for _, c := range calls {
		if c.stopsOut > 0 {
			left++
			c.stopWaiters = append(c.stopWaiters, once)
		}
	}
	if left == 0 {
		e.post(fn)
	}
}

// StopRecordingLater asks Asterisk to stop a recording a companion
// started, outside the loop, so neither this call nor any other waits for
// Asterisk's answer. done runs in the loop with the answer, also after the
// call ended. Until every answer is in, a change of the call's
// parties waits (beforePartyChange), unless it is an emergency.
func (c *Call) StopRecordingLater(name string, done func(err error)) {
	e := c.e
	c.stopsOut++
	e.stopsOut.Add(1)
	port, parent, timeout := e.port, e.runCtx, e.cfg.CommandTimeout
	go func() {
		ctx, cancel := context.WithTimeout(parent, timeout)
		err := port.StopRecording(ctx, name)
		cancel()
		if !e.post(func() {
			defer e.stopsOut.Add(-1)
			c.stopsOut--
			if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
				c.Logger().Warn("Asterisk command failed", "op", "stop recording", "recording", name, "err", err)
			}
			done(err)
			if c.stopsOut == 0 {
				waiters := c.stopWaiters
				c.stopWaiters = nil
				for _, w := range waiters {
					w()
				}
			}
		}) {
			e.stopsOut.Add(-1)
		}
	}()
}

// Later is for something a companion asks beside the loop. What it returns runs
// the handling of an answer in the loop, unless the call ended meanwhile, and
// then has the companions look at the parties again.
func (c *Call) Later() (answer func(handle func())) {
	return c.e.later(func(handle func()) {
		if !c.ended {
			handle()
			c.partiesChanged()
		}
	})
}

// later gives run each answer in the loop. Sync waits for the first one.
func (e *Engine) later(run func(handle func())) (answer func(handle func())) {
	e.stopsOut.Add(1)
	var first sync.Once
	return func(handle func()) {
		answered := func() { first.Do(func() { e.stopsOut.Add(-1) }) }
		if !e.post(func() {
			defer answered()
			run(handle)
		}) {
			answered()
		}
	}
}

// stepDone runs after every event, timer and request the loop handled: it
// attaches the companions of calls answered for the first time and tells
// companions about changed parties.
func (e *Engine) stepDone() {
	defer e.busyChanged()
	defer e.confCompanions()
	if len(e.pickups) > 0 {
		e.endPickups()
	}
	if len(e.held) > 0 {
		// A destination whose configuration a takeover waited for may be
		// ready now (Destinations.Ready)
		e.adoptHeld(false, false)
	}
	for _, c := range e.order {
		if c.listen != nil {
			c.listenAnswered()
		}
		if c.ended || !c.companionsDue || c.state != CallTalking {
			continue
		}
		c.companionsDue = false
		if err := c.seatForDoor(nil); err != nil {
			c.Logger().Warn("could not let the parties' tones through after a door station left", "err", err)
		}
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
// RecordingFinished or RecordingFailed go to the companion's Event. After an
// error nothing is recorded (Engine.record).
func (c *Call) RecordFor(comp Companion, req asterisk.RecordRequest) error {
	return c.recordFor(comp, req, false)
}

// RecordLateFor is RecordFor for a companion that takes a recording whenever it
// begins: no answer of Asterisk is no error. When the companion ends it before
// RecordingStarted came, it calls GiveUpRecording.
func (c *Call) RecordLateFor(comp Companion, req asterisk.RecordRequest) error {
	return c.recordFor(comp, req, true)
}

func (c *Call) recordFor(comp Companion, req asterisk.RecordRequest, late bool) error {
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
	err := c.e.record(req, late)
	if err != nil {
		c.Logger().Warn("Asterisk command failed", "op", "record", "err", err)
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
	if ref.mix != nil {
		e.mixEvent(id, ref, ev)
		return true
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

// SaveNow saves the call's journal now instead of after the step, for what the
// people on the call are about to be told: it has to hold also when the server
// stops right after (#2878). stored waits until the database has it; it may
// run outside the engine's loop, and nothing else of the call may.
func (c *Call) SaveNow() (stored func(ctx context.Context) error) {
	c.save()
	if f, ok := c.e.cfg.Journal.(JournalFlusher); ok {
		return f.Flush
	}
	return func(context.Context) error { return nil }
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
