package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// An attended transfer with a code (Features.TransferCode, docs/transfers.md, #3269).
//
// A person whose extension was called presses the code, dials a number and talks to who
// answers. The caller waits in a holding bridge with music meanwhile, and the person and the
// other one use the call's own bridge. When the person hangs up, the caller comes back into
// it and talks with the other one; while the number still rings the call goes there as a
// blind transfer. The key *, a number that does not answer or cannot be dialled, and the end
// of the other one bring the caller back.
//
// The keys of such a person stay out of the bridge (takesKeys), so nobody hears the code. The
// engine sends on what is not part of it. Without a code no key is taken out of a call.
//
// A recording takes each party's channel for itself. It holds silence from the code until the
// caller is back or connected (ToneGuard): nobody asked the other one whether they agree.

const (
	// codePause is how long the next key of a longer code may take. The keys before are
	// sent on then.
	codePause = 1500 * time.Millisecond
	// consultFirst is how long the dial tone waits for a first key, consultPause how long
	// for the next one: the number is whole then, as with # at its end.
	consultFirst = 10 * time.Second
	consultPause = 3 * time.Second
	// consultTone is how long somebody hears that a number cannot be dialled or that the
	// caller has hung up.
	consultTone = 1500 * time.Millisecond
	// returnAgain is the pause between two tries to bring the caller back while Asterisk
	// does not answer, returnTries how many there are before the call ends.
	returnAgain = time.Second
	returnTries = 15
	// consultBackKey brings the caller back.
	consultBackKey = "*"
)

type consultPhase int

const (
	consultDials   consultPhase = iota // the person dials
	consultRings                       // the number rings
	consultTalks                       // the two talk
	consultRefused                     // the person hears that it did not work
	consultReturns                     // the caller is on the way back into the call
	consultOver                        // the caller has hung up, the others hear it
)

// consult is a transfer with the code that goes on.
type consult struct {
	// x is the person's leg, r the caller's, y the one of who answered.
	x, r, y *Leg
	phase   consultPhase
	digits  string
	// plan is the transfer to the number, checked before it rang.
	plan  *plannedTransfer
	tone  asterisk.PlaybackID
	timer *timer
	// then goes on once the caller is back in the call's bridge; tries counts how often
	// that was tried.
	then  func()
	tries int
	// joins: the one the person asked stays for the caller.
	joins bool
	// asks: the engine itself changes the call now, which nobody else may (mayControl).
	asks bool
}

// codeKeys are the keys of a leg that may become the code, with how long each was pressed.
type codeKeys struct {
	held  []asterisk.ChannelDTMF
	timer *timer
}

func (b *codeKeys) keys() string {
	var s strings.Builder
	for _, k := range b.held {
		s.WriteString(k.Digit)
	}
	return s.String()
}

// takesKeys says whether the keys of leg l stay out of the bridge since they may be the
// code: l is an extension's device, which did not start the call. A supervisor's phone started
// the call that listens to another one, so it has none.
func (c *Call) takesKeys(l *Leg) bool {
	return l.Device.ExtensionID != "" && l.Trunk == "" && !c.startedBy(l) && !c.rec.Emergency && !c.MayBeCallBack() && c.e.features().TransferCode != ""
}

// deaf says whether leg l's tones stay out of the call's bridge.
func (c *Call) deaf(l *Leg) bool { return c.deafDoor(l) || c.takesKeys(l) }

// keyPressed takes a key of leg l and says whether it belongs to a transfer with the code, so
// nothing else hears of it.
func (c *Call) keyPressed(l *Leg, key asterisk.ChannelDTMF) bool {
	if k := c.consult; k != nil && l == k.x {
		c.consultKey(k, key)
		return true
	}
	if !l.absorbed || c.deafDoor(l) {
		return false // the bridge has it, or a door station that gets none
	}
	code := ""
	if c.mayConsult(l) {
		code = c.e.features().TransferCode
	}
	b := &l.code
	c.cancelTimer(&b.timer)
	b.held = append(b.held, key)
	if code != "" && b.keys() == code {
		b.held = nil
		c.startConsult(l)
		return true
	}
	// The first keys go on as soon as the rest cannot become the code
	for len(b.held) > 0 && (code == "" || !strings.HasPrefix(code, b.keys())) {
		c.sendKey(l, b.held[0])
		b.held = b.held[1:]
	}
	if len(b.held) > 0 {
		b.timer = c.e.after(codePause, func() {
			b.timer = nil
			for _, key := range b.held {
				c.sendKey(l, key)
			}
			b.held = nil
		})
	}
	return false
}

// sendKey sends a key of leg l to the others in the call, as long as it was pressed, as the
// bridge would have.
func (c *Call) sendKey(l *Leg, key asterisk.ChannelDTMF) {
	if c.ended || l.bridge == "" || l.bridge != c.bridge {
		return
	}
	for _, p := range c.legs {
		if p == l || p.Gone || p.bridge != l.bridge {
			continue
		}
		if _, door := c.e.door(p.Device.ExtensionID); door {
			continue
		}
		ch := p.Channel
		_ = c.Do("send key", func(ctx context.Context, port asterisk.Port) error {
			return port.SendDTMF(ctx, ch, asterisk.DTMF{Digits: key.Digit, Duration: key.Duration})
		})
	}
}

// mayConsult says whether leg l may start a transfer with the code now.
func (c *Call) mayConsult(l *Leg) bool {
	if c.ended || c.consult != nil || c.mayControl(l) != nil || !c.takesKeys(l) {
		return false
	}
	if _, talking := c.app.(*Talk); !talking || c.adding != nil || c.move != nil || c.holder != nil {
		return false
	}
	r := c.other(l)
	return r != nil && !r.Gone && !r.held && !l.held && !c.fromBlocked && !c.helpLine
}

func (c *Call) startConsult(x *Leg) {
	k := &consult{x: x, r: c.other(x)}
	// Nobody else hears what the person asks: who listens to the call hears no more of it
	c.endListeners()
	c.secretTones(true)
	err := c.waitAside(k.r)
	c.consult = k
	c.holdChanged()
	if err != nil {
		// Asterisk may have moved the caller all the same
		c.Logger().Warn("a transfer with the code did not begin", "err", err)
		k.r.bridge = ""
		c.consultBack(k)
		c.saveIfDirty()
		return
	}
	c.Logger().Info("transfer with the code", "by", x.Channel)
	c.consultPlay(k, "tone:dial")
	c.consultAfter(k, consultFirst, func() { c.consultBack(k) })
	c.save()
}

// waitAside puts a party into a holding bridge with music.
func (c *Call) waitAside(l *Leg) error {
	if err := c.makeHoldBridge(); err != nil {
		return err
	}
	id, hold, class := l.Channel, c.holdBridge, c.e.features().MusicClass
	if err := c.Do("add to holding bridge", func(ctx context.Context, p asterisk.Port) error {
		return p.AddToBridge(ctx, hold, id, asterisk.BridgeOptions{Role: "participant"})
	}); err != nil {
		return err
	}
	l.bridge = hold
	_ = c.Do("start bridge music on hold", func(ctx context.Context, p asterisk.Port) error {
		return p.StartBridgeMOH(ctx, hold, class)
	})
	return nil
}

// comeBack brings the caller back into the call's bridge and goes on with then. While
// Asterisk does not answer it tries again; when that does not help the call ends, so nobody
// stays with the music.
func (c *Call) comeBack(k *consult, then func()) {
	k.phase, k.then = consultReturns, then
	switch err := c.seatBack(k); {
	case err == nil:
		c.ReleaseHold()
		c.consult = nil
		c.cancelTimer(&k.timer)
		k.then()
	case unanswered(err) && k.tries < returnTries:
		k.tries++
		c.consultAfter(k, returnAgain, func() { c.comeBack(k, k.then) })
	default:
		c.Logger().Error("the caller did not come back from a transfer with the code", "err", err)
		c.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal)
	}
}

// seatBack puts the caller into the call's bridge, once the one the person asked has left it
// and Asterisk has said where the caller is, when the engine does not know.
func (c *Call) seatBack(k *consult) error {
	if y := k.y; y != nil && !y.Gone && y.bridge == c.bridge && !k.joins {
		id := y.Channel
		if err := c.Do("remove from bridge", func(ctx context.Context, p asterisk.Port) error {
			return p.RemoveFromBridge(ctx, c.bridge, id)
		}); err != nil && !errors.Is(err, asterisk.ErrNotFound) && !errors.Is(err, asterisk.ErrInvalidState) {
			return err
		}
		y.bridge = ""
	}
	r := k.r
	if r.bridge == "" {
		var br asterisk.Bridge
		if err := c.Do("look for a party", func(ctx context.Context, p asterisk.Port) (err error) {
			br, err = p.Bridge(ctx, c.bridge)
			return err
		}); err != nil {
			return err
		}
		if slices.Contains(br.Channels, r.Channel) {
			r.bridge = c.bridge
			return nil
		}
	}
	err := c.addToBridge(r)
	if err != nil && unanswered(err) {
		r.bridge = "" // nobody knows
	}
	return err
}

func (c *Call) consultAfter(k *consult, d time.Duration, fn func()) {
	c.cancelTimer(&k.timer)
	k.timer = c.e.after(d, func() {
		k.timer = nil
		if c.consult == k && !c.ended {
			fn()
			c.saveIfDirty()
		}
	})
}

// consultPlay has the person hear a tone in place of the one before, "" for none.
func (c *Call) consultPlay(k *consult, media string) {
	if id := k.tone; id != "" {
		k.tone = ""
		_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
	}
	if media != "" && !k.x.Gone {
		k.tone = c.playTone(k.x, media)
	}
}

// playTone plays a tone to a leg, or to everybody in the call's bridge. Nobody hears of its
// end: the application would take that of a person who hung up for the end of the call.
func (c *Call) playTone(l *Leg, media string) asterisk.PlaybackID {
	id, err := c.Play(l, media)
	if err != nil {
		return ""
	}
	delete(c.e.media, playbackKey(id))
	return id
}

func (c *Call) consultKey(k *consult, pressed asterisk.ChannelDTMF) {
	key := pressed.Digit
	switch k.phase {
	case consultDials:
		switch {
		case key == consultBackKey && k.digits == "":
			c.consultBack(k)
			return
		case key == "#" && k.digits != "":
			c.consultDial(k)
			return
		}
		if k.digits == "" {
			c.consultPlay(k, "")
		}
		k.digits += key
		if c.consultEmergency(k) || len(k.digits) >= 32 {
			// An emergency number is called on its own: the person hears at once that
			// it was not dialled
			c.consultRefuse(k, ErrAddEmergency)
			return
		}
		c.consultAfter(k, consultPause, func() { c.consultDial(k) })
	case consultRings:
		if key == consultBackKey {
			c.consultBack(k)
		}
	case consultTalks:
		if key == consultBackKey {
			c.consultBack(k)
			return
		}
		c.sendKey(k.x, pressed) // a menu at the other end
	}
}

func (c *Call) consultEmergency(k *consult) bool {
	ctx, cancel := c.e.command()
	defer cancel()
	dev := c.e.asItIsNow(k.x.Device)
	x, _ := c.Directory().Extension(ctx, dev.ExtensionID)
	return c.e.emergencyNumber(ctx, k.digits, x.DepartmentID, dev)
}

// consultDial rings the number the person dialled. Somebody it cannot ring for a talk, such as
// a queue or a menu, does not ring: the person hears the ringing tone and hands the call on by
// hanging up.
func (c *Call) consultDial(k *consult) {
	c.cancelTimer(&k.timer)
	k.asks = true
	defer func() { k.asks = false }()
	plan, err := c.planTransfer(k.x, k.digits, nil)
	if err == nil && plan.d.Kind == DecideInternal && plan.d.Destination.Kind == DestinationExtension && plan.d.Destination.Extension.ID == k.r.Device.ExtensionID {
		err = ErrNotAddable // the caller
	}
	if err != nil {
		c.consultRefuse(k, err)
		return
	}
	k.plan, k.phase = plan, consultRings
	switch err := c.addParty(k.x, k.digits, controlRule{}); {
	case errors.Is(err, ErrNotAddable):
		wait := c.e.features().TransferRingTimeout
		if wait <= 0 {
			wait = c.e.cfg.RingTimeout
		}
		c.consultAfter(k, wait, func() { c.consultBack(k) })
	case err != nil:
		c.consultRefuse(k, err)
		return
	}
	c.consultPlay(k, "tone:ring")
}

// consultRefuse has the person hear that it did not work, and brings the caller back.
func (c *Call) consultRefuse(k *consult, why error) {
	c.Logger().Info("a transfer with the code did not ring anybody", "number", c.e.loggable(k.digits), "err", why)
	k.phase, k.plan = consultRefused, nil
	c.consultPlay(k, "tone:congestion")
	c.consultAfter(k, consultTone, func() { c.consultBack(k) })
}

// consultFailed is endAdd's word that the number did not answer.
func (c *Call) consultFailed(k *consult, reason string) {
	if k.phase != consultRings || k.x.Gone {
		return
	}
	if reason == AddNoAnswer {
		c.consultBack(k)
		return
	}
	c.consultRefuse(k, fmt.Errorf("engine: %s", reason))
}

// consultAnswered has the person talk to who answered.
func (c *Call) consultAnswered(k *consult, a *adding) error {
	y := a.winner
	c.helpLineFor(a.d)
	c.consultPlay(k, "")
	c.presentAs(y)
	if err := c.addToBridge(y); err != nil {
		c.endAdd(AddError)
		return nil
	}
	y.Result = LegAnswered
	c.startOutside(y, y.outside)
	c.syncLeg(y)
	c.adding = nil
	c.dropAddWakes(a)
	k.y, k.phase = y, consultTalks
	c.showTo(k.x, c.shownParty(y))
	if y.Trunk != "" {
		c.sendTones(y, a.d.Tones)
	}
	c.publish(LiveCallChanged)
	c.save()
	return nil
}

// stopConsult stops the tone, the timer and the ringing of a transfer with the code; the
// caller waits still.
func (c *Call) stopConsult(k *consult) {
	c.cancelTimer(&k.timer)
	if !c.ended {
		c.consultPlay(k, "")
	}
	k.phase = consultReturns
	c.endAdd("")
}

// consultBack brings the caller back to the person, or rings the person again when they have
// hung up.
func (c *Call) consultBack(k *consult) {
	c.stopConsult(k)
	k.joins = false
	c.comeBack(k, func() {
		if k.x.Gone {
			c.consultReturn(k)
			return
		}
		c.secretTones(false)
		c.showTo(k.x, c.shownParty(k.r))
		c.holdChanged()
		c.partiesChanged()
		c.dirty = true
	})
	if y := k.y; y != nil {
		c.stopOutside(y)
		c.Hangup(y, asterisk.CauseNormal, LegAnswered)
	}
}

// consultReturn rings the person who hung up without anybody for the caller to talk to, as a
// blind transfer nobody took.
func (c *Call) consultReturn(k *consult) {
	x, r := k.x, k.r
	ctx, cancel := c.e.command()
	u, err := c.Directory().Extension(ctx, x.Device.ExtensionID)
	cancel()
	if err != nil || !c.e.features().TransferRingBack {
		c.secretTones(false)
		c.closeSegment(string(LegTransferred))
		c.End(OutcomeAnswered, EndedByCallee, asterisk.CauseNormal)
		return
	}
	c.closeSegment(string(LegTransferred))
	c.letGo(x, LegTransferred)
	c.secretTones(false)
	c.caller, c.parties = r, nil
	shown := c.shownParty(r)
	c.shown = &shown
	c.startBridgeMOH()
	c.rebounds = nil
	c.transferredBy, c.ringBackTo = u.ID, u.ID
	c.publish(LiveCallChanged)
	c.Enter(c.ringBack(u, r))
}

// consultEvent follows the legs of a transfer with the code. It says whether the event is the
// transfer's alone.
func (c *Call) consultEvent(l *Leg) bool {
	k := c.consult
	if k == nil || !l.Gone {
		return k != nil && l == k.y
	}
	if k.phase == consultOver && l != k.x {
		return true // the call ends once the others heard the tone
	}
	if k.phase == consultReturns && l == k.x {
		return true // comeBack goes on without them
	}
	switch l {
	case k.y:
		if k.phase == consultTalks || k.joins {
			c.consultBack(k)
		}
	case k.r:
		c.consultLost(k)
	case k.x:
		c.consultHangup(k)
	default:
		return false
	}
	return true
}

// consultLost: the caller has hung up. The others hear a tone and the call ends.
func (c *Call) consultLost(k *consult) {
	c.cancelTimer(&k.timer)
	c.endAdd("")
	c.consultPlay(k, "")
	k.phase = consultOver
	if k.x.Gone {
		c.End(OutcomeAnswered, EndedByCaller, asterisk.CauseNormal)
		return
	}
	c.playTone(nil, "tone:busy")
	by := EndedByCallee
	if k.r == c.caller {
		by = EndedByCaller
	}
	c.consultAfter(k, consultTone, func() { c.End(OutcomeAnswered, by, asterisk.CauseNormal) })
}

// consultHangup: the person has hung up, which hands the caller on.
func (c *Call) consultHangup(k *consult) {
	switch k.phase {
	case consultTalks:
		c.consultConnect(k)
	case consultRings:
		c.consultBlind(k)
	case consultOver:
		c.End(OutcomeAnswered, EndedByCaller, asterisk.CauseNormal)
	default:
		c.consultBack(k)
	}
}

// consultBlind hands the caller on to the number that rings.
func (c *Call) consultBlind(k *consult) {
	t := k.plan
	t.left = true
	c.stopConsult(k)
	c.comeBack(k, func() {
		c.secretTones(false)
		c.e.guarded(context.Background(), func() error {
			if c.ended {
				return nil
			}
			return t.carryOut(false)
		}, func(err error) {
			if err != nil && !c.ended {
				c.Logger().Info("a transfer with the code was refused", "err", err)
				c.consultReturn(k)
			}
			c.saveIfDirty()
		})
	})
}

// consultConnect has the caller talk with who answered. It may wait for a recording to stop,
// as every change of parties.
func (c *Call) consultConnect(k *consult) {
	c.e.guarded(context.Background(), func() error {
		if c.ended || c.consult != k || k.y.Gone || k.r.Gone || k.phase != consultTalks {
			return nil
		}
		if err := c.beforePartyChange(false); err != nil {
			return err
		}
		k.joins = true
		c.stopConsult(k)
		c.comeBack(k, func() { c.consultConnected(k) })
		return nil
	}, func(err error) {
		if err == nil || c.ended || c.consult != k {
			return
		}
		c.Logger().Info("a transfer with the code was refused", "err", err)
		refusedChange(err, c)
		c.consultBack(k)
		c.saveIfDirty()
	})
}

// consultConnected goes on with the call of the caller and who answered.
func (c *Call) consultConnected(k *consult) {
	x, r, y := k.x, k.r, k.y
	c.closeSegment(string(LegTransferred))
	c.letGo(x, LegTransferred)
	c.caller, c.parties, c.app = r, []*Leg{r, y}, &Talk{Callee: y}
	c.handedOn = true
	c.secretTones(false)
	c.openTalk()
	c.holdChanged() // one of them may have the call on hold
	if y.Trunk != "" && c.limitFor > 0 && (c.limit == nil || c.e.now().Add(c.limitFor).Before(c.limitEnds)) {
		c.stopDurationLimit()
		c.startDurationLimit()
	}
	c.showEachOther()
	c.partiesChanged()
	c.Logger().Info("transfer with the code: connected", "party", r.Channel, "with", y.Channel)
	c.publish(LiveCallChanged)
	c.save()
}

// endListeners ends the calls that listen to this one.
func (c *Call) endListeners() {
	for _, o := range c.e.order {
		if m := o.MonitorOf(); m != nil && m.CallID == c.ID && !o.ended {
			o.End(OutcomeAnswered, EndedBySystem, 0)
		}
	}
}

// adoptConsult brings back the caller of a transfer with the code whose server stopped.
func (c *Call) adoptConsult(s adoptSnapshot) {
	r := c.holder
	c.holder = nil
	if r == nil {
		return
	}
	if s.HoldBridge != "" {
		c.holdBridge, c.holdBridgeAlive = asterisk.BridgeID(s.HoldBridge), true
		c.e.bridges[c.holdBridge] = c
	}
	k := &consult{x: c.other(r), r: r, tone: asterisk.PlaybackID(s.ConsultTone)}
	c.consult = k
	c.consultBack(k)
}
