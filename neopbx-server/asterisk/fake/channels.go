package fake

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Originate makes an outgoing channel. The channel enters the application
// at once; then it dials. A PJSIP endpoint that is a phone of the fake
// rings, answers or fails as its Behaviour says. An endpoint that is not
// a phone, or a phone that is offline, fails like Asterisk does: the
// request returns an error with status 500 and no channel is made.
func (f *Fake) Originate(ctx context.Context, req asterisk.OriginateRequest) (asterisk.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "originate"
	if err := f.checkLocked(ctx, op); err != nil {
		return asterisk.Channel{}, err
	}
	if req.ID == "" || req.Endpoint == "" {
		return asterisk.Channel{}, &asterisk.Error{Op: op, Kind: asterisk.ErrInvalid, Status: 400, Message: "id and endpoint are required"}
	}
	if _, ok := f.channels[req.ID]; ok {
		return asterisk.Channel{}, &asterisk.Error{Op: op, Kind: asterisk.ErrConflict, Status: 409, Message: "Channel with given unique ID already exists"}
	}
	f.recordLocked("originate %s %s", req.ID, req.Endpoint)
	ph := f.phoneForLocked(req.Endpoint)
	name, address, byAddress := strings.Cut(strings.TrimPrefix(req.Endpoint, "PJSIP/"), "/")
	byAddress = byAddress && f.phones[name] != nil
	if ph == nil || !ph.online && !byAddress {
		return asterisk.Channel{}, &asterisk.Error{Op: op, Kind: asterisk.ErrFailed, Status: 500, Message: "Allocation failed"}
	}
	if f.lost[op] > 0 {
		// As the ARI client does it: the channel is hung up once Asterisk made it
		late := asterisk.Channel{ID: req.ID, Name: f.channelNameLocked(req.Endpoint), State: asterisk.StateDown}
		f.emitLocked(asterisk.StasisStart{At: f.at(), Channel: late, Args: req.AppArgs})
		f.emitLocked(asterisk.ChannelDestroyed{At: f.at(), Channel: late, Cause: asterisk.CauseFailure})
		return asterisk.Channel{}, f.loseAnswerLocked(ctx, op)
	}
	c := &channel{
		Channel: asterisk.Channel{
			ID:        req.ID,
			Name:      f.channelNameLocked(req.Endpoint),
			State:     asterisk.StateDown,
			Caller:    req.CallerID,
			Dialplan:  asterisk.DialplanLocation{Context: "default", Extension: "s", Priority: 1},
			Language:  "en",
			CreatedAt: f.clock.Now(),
		},
		inApp:    req.Dialplan == nil,
		subs:     2,
		phone:    ph,
		outgoing: true,
		caller:   req.Caller,
		vars:     map[string]string{},
	}
	if byAddress {
		c.Name = f.channelNameLocked("PJSIP/" + name)
	}
	if strings.Contains(req.Endpoint, "@") {
		vars := map[string]string{}
		for k, v := range req.Variables {
			vars[k] = v
		}
		c.number = strings.TrimSuffix(strings.TrimPrefix(req.Endpoint, "PJSIP/"), "@"+ph.resource)
		if byAddress {
			c.number, _, _ = strings.Cut(strings.TrimPrefix(address, "sip:"), "@")
		}
		ph.dials = append(ph.dials, Dialled{Number: c.number, CallerID: req.CallerID, Variables: vars})
	}
	for k, v := range req.Variables {
		c.vars[k] = v
		switch k {
		case "CALLERID(num)":
			c.Caller.Number = v
		case "CALLERID(name)":
			c.Caller.Name = v
		}
	}
	if caller := f.channels[req.Caller]; caller != nil {
		c.Connected = caller.Caller
	}
	f.channels[c.ID] = c
	ph.channels = append(ph.channels, c.ID)
	if d := req.Dialplan; d != nil {
		// A channel Asterisk dials itself: no StasisStart, its events come
		// through the endpoint subscription, and once answered it is in the
		// dialplan (InDialplan) until the test brings it back.
		c.subs = 0
		c.dialplan = *d
		if !f.endpointWatchedLocked(c) {
			f.quiet[c.ID] = true
		}
		snap := c.Channel
		f.dialLocked(c, req.Timeout)
		return snap, nil
	}
	f.emitLocked(asterisk.StasisStart{At: f.at(), Channel: c.Channel, Args: append([]string(nil), req.AppArgs...)})
	snap := c.Channel
	f.dialLocked(c, req.Timeout)
	return snap, nil
}

// dialLocked rings the phone behind an outgoing channel.
func (f *Fake) dialLocked(c *channel, timeout time.Duration) {
	ph := c.phone
	c.dialing = true
	f.emitLocked(asterisk.Dial{At: f.at(), Caller: f.snapshotLocked(c.caller), Peer: c.Channel, Status: asterisk.DialStarted, DialString: strings.TrimPrefix(ph.endpoint(), "PJSIP/")})
	b := ph.behaviour
	if nb, ok := ph.numbers[c.number]; ok && c.number != "" {
		b = nb
	}
	c.behaviour = &b
	if b.Hears != nil && !b.Hears(f.clock.Now()) {
		c.behaviour.Unreachable = true
		f.repeatInviteLocked(c, 500*time.Millisecond, 0)
	} else {
		f.reachedLocked(c, b)
	}
	// Asterisk ends a dial that timed out with a soft hangup, like an ARI
	// hangup; ChannelDestroyed carries cause 19.
	if timeout > 0 {
		f.afterLocked(c, timeout, func() {
			if c.dialing {
				f.hangupLocked(c, asterisk.CauseNoAnswer, true)
			}
		})
	}
}

// repeatInviteLocked sends the INVITE of a dial again to a far end that has not heard
// it (Behaviour.Hears), after wait and then after twice that each time; out is how long
// ago the dial began.
func (f *Fake) repeatInviteLocked(c *channel, wait, out time.Duration) {
	const timerB = 32 * time.Second
	if out+wait > timerB {
		f.afterLocked(c, timerB-out, func() { f.hangupLocked(c, asterisk.CauseNoUserResponse, false) })
		return
	}
	f.afterLocked(c, wait, func() {
		if !c.behaviour.Hears(f.clock.Now()) {
			f.repeatInviteLocked(c, 2*wait, out+wait)
			return
		}
		c.behaviour.Unreachable = false
		f.reachedLocked(c, *c.behaviour)
	})
}

// reachedLocked is a call that has reached the far end, which may take its time to say
// anything (Behaviour.FirstWordAfter).
func (f *Fake) reachedLocked(c *channel, b Behaviour) {
	if b.FirstWordAfter <= 0 {
		f.respondLocked(c, b)
		return
	}
	c.behaviour.Unreachable = true
	f.afterLocked(c, b.FirstWordAfter, func() {
		c.behaviour.Unreachable = b.Unreachable
		f.respondLocked(c, b)
	})
}

// respondLocked is what the far end does with a call that reached it.
func (f *Fake) respondLocked(c *channel, b Behaviour) {
	switch {
	case b.FailCause != 0:
		if b.FailRings {
			f.setStateLocked(c, asterisk.StateRinging)
		}
		f.afterLocked(c, b.RespondAfter, func() { c.sipCause = b.FailSIP; f.hangupLocked(c, b.FailCause, false) })
		return
	case b.Busy:
		f.afterLocked(c, b.RespondAfter, func() { f.hangupLocked(c, asterisk.CauseBusy, false) })
		return
	case b.Redirect != "":
		f.afterLocked(c, b.RespondAfter, func() {
			c.dialing = false
			if b.RedirectHangupFirst {
				f.emitLocked(asterisk.ChannelHangupRequest{At: f.at(), Channel: c.Channel, Cause: asterisk.CauseRedirected})
				c.hangupSent = true
			}
			f.emitLocked(asterisk.Dial{At: f.at(), Caller: f.snapshotLocked(c.caller), Peer: c.Channel, Status: asterisk.DialCancel, Forward: b.Redirect})
			f.hangupLocked(c, asterisk.CauseRedirected, false)
		})
		return
	case b.BusyInBand:
		f.afterLocked(c, b.RespondAfter, func() {
			c.dialing = false
			f.emitLocked(asterisk.Dial{At: f.at(), Caller: f.snapshotLocked(c.caller), Peer: c.Channel, Status: asterisk.DialBusy})
		})
		return
	case b.Unreachable:
		wait := b.UnreachableAfter
		if wait <= 0 {
			wait = 32 * time.Second
		}
		f.afterLocked(c, wait, func() { f.hangupLocked(c, asterisk.CauseNoUserResponse, false) })
	case b.Progress:
		f.afterLocked(c, b.RespondAfter, func() {
			f.emitLocked(asterisk.Dial{At: f.at(), Caller: f.snapshotLocked(c.caller), Peer: c.Channel, Status: asterisk.DialProgress})
			if b.AnswerAfter > 0 {
				f.afterLocked(c, b.AnswerAfter, func() { f.answerByPhoneLocked(c) })
			}
		})
	default:
		f.afterLocked(c, b.RespondAfter, func() {
			f.setStateLocked(c, asterisk.StateRinging)
			f.emitLocked(asterisk.Dial{At: f.at(), Caller: f.snapshotLocked(c.caller), Peer: c.Channel, Status: asterisk.DialRinging})
			if b.AnswerAfter > 0 {
				f.afterLocked(c, b.AnswerAfter, func() { f.answerByPhoneLocked(c) })
			}
		})
	}
}

// answerByPhoneLocked is the far end of an outgoing channel picking up.
func (f *Fake) answerByPhoneLocked(c *channel) {
	if c.destroyed || c.State == asterisk.StateUp {
		return
	}
	c.dialing = false
	f.setStateLocked(c, asterisk.StateUp)
	f.emitLocked(asterisk.Dial{At: f.at(), Caller: f.snapshotLocked(c.caller), Peer: c.Channel, Status: asterisk.DialAnswer})
	if !c.inApp {
		// Answered into the dialplan target it was dialled with: a fax
		// helper plays its fax.
		f.maybePlayFaxLocked(c)
	}
	if c.behaviour != nil {
		f.afterAnswerLocked(c, *c.behaviour)
	} else if c.phone != nil {
		f.afterAnswerLocked(c, c.phone.behaviour)
	}
}

// afterAnswerLocked starts what a phone does once its call is up.
func (f *Fake) afterAnswerLocked(c *channel, b Behaviour) {
	if b.DTMF != "" {
		f.afterLocked(c, b.DTMFAfter, func() { f.sendDigitsLocked(c, b.DTMF) })
	}
	if b.HangUpAfter > 0 {
		f.afterLocked(c, b.HangUpAfter, func() { f.hangupLocked(c, asterisk.CauseNormal, false) })
	}
}

func (f *Fake) sendDigitsLocked(c *channel, digits string) {
	for _, d := range digits {
		f.emitLocked(asterisk.ChannelDTMF{At: f.at(), Channel: c.Channel, Digit: string(d), Duration: 100 * time.Millisecond})
	}
	if b, ok := f.bridges[c.bridge]; ok && b.Type != asterisk.BridgeHolding && !c.bridgeDeaf {
		for _, id := range b.Channels {
			if o, ok := f.channels[id]; ok && o != c && o.phone != nil {
				o.phone.received += digits
			}
		}
	}
}

// Channels lists every channel.
func (f *Fake) Channels(ctx context.Context) ([]asterisk.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkLocked(ctx, "list channels"); err != nil {
		return nil, err
	}
	var out []asterisk.Channel
	for _, c := range f.channels {
		out = append(out, c.Channel)
	}
	return out, nil
}

// Channel returns a channel.
func (f *Fake) Channel(ctx context.Context, id asterisk.ChannelID) (asterisk.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkLocked(ctx, "get channel"); err != nil {
		return asterisk.Channel{}, err
	}
	if f.failReads[id] > 0 {
		f.failReads[id]--
		return asterisk.Channel{}, &asterisk.Error{Op: "get channel", Kind: asterisk.ErrFailed, Status: 500, Message: "Internal Server Error"}
	}
	c, ok := f.channels[id]
	if !ok {
		return asterisk.Channel{}, &asterisk.Error{Op: "get channel", Kind: asterisk.ErrNotFound, Status: 404, Message: "Channel not found"}
	}
	return c.Channel, nil
}

// FailVariableReads makes the next n reads of a channel's variables fail
// with an error that is not "not found".
func (f *Fake) FailVariableReads(id asterisk.ChannelID, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failVars == nil {
		f.failVars = map[asterisk.ChannelID]int{}
	}
	f.failVars[id] = n
}

// FailVariableWrites makes the next n writes of a channel's variables fail
// with an error that is not "not found".
func (f *Fake) FailVariableWrites(id asterisk.ChannelID, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failWrites == nil {
		f.failWrites = map[asterisk.ChannelID]int{}
	}
	f.failWrites[id] = n
}

// FailNextCallsVariables makes reads and writes of the variables of the next
// call that comes in fail, as FailVariableReads and FailVariableWrites do
// for a channel that is there. The call has them before it is announced, so
// no reader is faster than the test.
func (f *Fake) FailNextCallsVariables(reads, writes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextFailVars, f.nextFailWrites = reads, writes
}

// FailChannelReads makes the next n reads of a channel fail with an error
// that is not "not found", as a busy Asterisk answers.
func (f *Fake) FailChannelReads(id asterisk.ChannelID, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failReads == nil {
		f.failReads = map[asterisk.ChannelID]int{}
	}
	f.failReads[id] = n
}

// Answer answers a channel.
func (f *Fake) Answer(ctx context.Context, id asterisk.ChannelID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.controlLocked(ctx, "answer channel", id)
	if err != nil {
		return err
	}
	f.recordLocked("answer %s", id)
	c.ringing = false
	f.setStateLocked(c, asterisk.StateUp)
	return f.loseAnswerLocked(ctx, "answer channel")
}

// Ring sends ringing to a channel's far end.
func (f *Fake) Ring(ctx context.Context, id asterisk.ChannelID) error {
	return f.channelOp(ctx, "ring channel", id, "ring %s", func(c *channel) { c.ringing = true })
}

// StopRing stops ringing. As in Asterisk it also ends the music on hold the
// other side's hold plays to the channel, until the next hold.
func (f *Fake) StopRing(ctx context.Context, id asterisk.ChannelID) error {
	return f.channelOp(ctx, "stop ringing channel", id, "stop-ring %s", func(c *channel) {
		c.ringing = false
		if peer := f.peerLocked(c); peer != nil && peer.phoneHeld {
			c.musicCut = true
		}
	})
}

// Progress sends call progress.
func (f *Fake) Progress(ctx context.Context, id asterisk.ChannelID) error {
	return f.channelOp(ctx, "send progress", id, "progress %s", func(*channel) {})
}

// TransferProgress records what the engine told a phone about its
// transfer; Phone.TransferStates lists it.
func (f *Fake) TransferProgress(ctx context.Context, id asterisk.ChannelID, state asterisk.TransferState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.controlLocked(ctx, "transfer progress", id)
	if err != nil {
		return err
	}
	f.recordLocked("transfer progress %s %s", id, state)
	if c.phone != nil {
		c.phone.transferStates = append(c.phone.transferStates, state)
	}
	return nil
}

// Hold puts the far end on hold.
func (f *Fake) Hold(ctx context.Context, id asterisk.ChannelID) error {
	return f.channelOp(ctx, "hold channel", id, "hold %s", func(c *channel) { c.held = true })
}

// Unhold takes the far end off hold.
func (f *Fake) Unhold(ctx context.Context, id asterisk.ChannelID) error {
	return f.channelOp(ctx, "unhold channel", id, "unhold %s", func(c *channel) { c.held = false })
}

// StopMOH stops music on hold on a channel.
func (f *Fake) StopMOH(ctx context.Context, id asterisk.ChannelID) error {
	return f.channelOp(ctx, "stop music on hold", id, "stop-moh %s", func(c *channel) { c.moh = "" })
}

func (f *Fake) channelOp(ctx context.Context, op string, id asterisk.ChannelID, format string, fn func(*channel)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.controlLocked(ctx, op, id)
	if err != nil {
		return err
	}
	f.recordLocked(format, id)
	fn(c)
	return nil
}

// Hangup hangs a channel up.
// GhostChannel puts a channel into the application without ever emitting
// its StasisStart. The engine never hears of it; the orphan scan is what
// ends it. Reading it gives no creation time; the scan does not need one.
func (f *Fake) GhostChannel(id string) asterisk.ChannelID {
	f.mu.Lock()
	defer f.mu.Unlock()
	cid := asterisk.ChannelID(id)
	f.channels[cid] = &channel{
		Channel: asterisk.Channel{ID: cid, State: asterisk.StateRing},
		inApp:   true,
	}
	return cid
}

func (f *Fake) Hangup(ctx context.Context, id asterisk.ChannelID, cause asterisk.Cause) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "hang up channel"
	if err := f.checkLocked(ctx, op); err != nil {
		return err
	}
	c, ok := f.channels[id]
	if !ok {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 404, Message: "Channel not found"}
	}
	f.recordLocked("hangup %s %s", id, cause)
	f.hangupLocked(c, cause, true)
	return nil
}

// Mute mutes a channel.
func (f *Fake) Mute(ctx context.Context, id asterisk.ChannelID, dir asterisk.Direction) error {
	return f.channelOp(ctx, "mute channel", id, "mute %s "+string(dir), func(c *channel) { c.muted = dir })
}

// Unmute unmutes a channel.
func (f *Fake) Unmute(ctx context.Context, id asterisk.ChannelID, dir asterisk.Direction) error {
	return f.channelOp(ctx, "unmute channel", id, "unmute %s "+string(dir), func(c *channel) { c.muted = "" })
}

// SendDTMF sends digits to a channel's phone.
func (f *Fake) SendDTMF(ctx context.Context, id asterisk.ChannelID, dtmf asterisk.DTMF) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.controlLocked(ctx, "send dtmf", id)
	if err != nil {
		return err
	}
	if dtmf.Digits == "" {
		return &asterisk.Error{Op: "send dtmf", Kind: asterisk.ErrInvalid, Status: 400, Message: "DTMF is required"}
	}
	f.recordLocked("dtmf %s %s", id, dtmf.Digits)
	if c.phone != nil {
		c.phone.received += dtmf.Digits
	}
	return nil
}

// Variable reads a channel variable.
func (f *Fake) Variable(ctx context.Context, id asterisk.ChannelID, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.channels[id]; c != nil && name == "HANGUPCAUSE_KEYS()" && f.checkLocked(ctx, "get channel variable") == nil {
		// Who answered the call anything, for a channel anywhere in Asterisk:
		// a phone out of reach did not (Behaviour.Unreachable)
		if c.behaviour != nil && !c.behaviour.Unreachable {
			return c.Name, nil
		}
		return "", nil
	}
	c, err := f.controlLocked(ctx, "get channel variable", id)
	if err != nil {
		return "", err
	}
	if f.failVars[id] > 0 {
		f.failVars[id]--
		return "", &asterisk.Error{Op: "get channel variable", Kind: asterisk.ErrFailed, Status: 500, Message: "Internal Server Error"}
	}
	v, ok := c.vars[name]
	if !ok && name == "CALLERID(num-pres)" {
		return "allowed_not_screened", nil
	}
	if !ok {
		return "", &asterisk.Error{Op: "get channel variable", Kind: asterisk.ErrNotFound, Status: 404, Message: "Provided variable was not found"}
	}
	return v, nil
}

// SetVariable sets a channel variable.
func (f *Fake) SetVariable(ctx context.Context, id asterisk.ChannelID, name, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.controlLocked(ctx, "set channel variable", id)
	if err != nil {
		return err
	}
	if f.failWrites[id] > 0 {
		f.failWrites[id]--
		return &asterisk.Error{Op: "set channel variable", Kind: asterisk.ErrFailed, Status: 500, Message: "Internal Server Error"}
	}
	f.recordLocked("set %s %s=%s", id, name, value)
	c.vars[name] = value
	return nil
}

// GlobalVariable reads a global variable; "" when it is not set.
func (f *Fake) GlobalVariable(ctx context.Context, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkLocked(ctx, "get global variable"); err != nil {
		return "", err
	}
	f.recordLocked("get-global %s", name)
	return f.globals[name], nil
}

// SetGlobalVariable sets a global variable; "" removes it.
func (f *Fake) SetGlobalVariable(ctx context.Context, name, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkLocked(ctx, "set global variable"); err != nil {
		return err
	}
	f.recordLocked("set-global %s=%s", name, value)
	if f.globals == nil {
		f.globals = map[string]string{}
	}
	if value == "" {
		delete(f.globals, name)
		return nil
	}
	f.globals[name] = value
	return nil
}

// Globals returns the global variables whose names start with prefix.
func (f *Fake) Globals(prefix string) map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for k, v := range f.globals {
		if strings.HasPrefix(k, prefix) {
			out[k] = v
		}
	}
	return out
}

// Redirect answers a phone's call that was not answered yet with SIP 302:
// the phone is sent to endpoint (Phone.RedirectedTo) and its channel ends
// with cause 23. As with Asterisk 24, a channel that dials or rings is
// refused, and the request succeeds and changes nothing when the channel is
// up already or the endpoint is unknown or not registered
// (TestRealRedirectIsWhatTheFakeDoes in package ari).
func (f *Fake) Redirect(ctx context.Context, id asterisk.ChannelID, endpoint string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "redirect channel"
	c, err := f.controlLocked(ctx, op, id)
	if err != nil {
		return err
	}
	if c.State == asterisk.StateDown || c.State == asterisk.StateRinging {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrInvalidState, Status: 412, Message: "Channel in invalid state"}
	}
	if endpoint == "" {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrInvalid, Status: 400, Message: "Required parameter 'endpoint' not provided."}
	}
	refused := func(message string) error {
		return &asterisk.Error{Op: op, Kind: asterisk.ErrInvalid, Status: 422, Message: message}
	}
	tech, resource, ok := strings.Cut(endpoint, "/")
	if !ok || tech == "" {
		return refused("Endpoint parameter '" + endpoint + "' does not contain tech/resource")
	}
	if resource == "" {
		return refused("No resource provided in endpoint parameter '" + endpoint + "'")
	}
	have, _, _ := strings.Cut(c.Name, "/")
	if !strings.EqualFold(tech, have) {
		return refused("Endpoint technology '" + tech + "' does not match channel technology '" + have + "'")
	}
	f.recordLocked("redirect %s %s", id, endpoint)
	if c.phone == nil || c.State == asterisk.StateUp {
		return nil
	}
	if !strings.HasPrefix(resource, "sip:") && !strings.HasPrefix(resource, "sips:") {
		if ph := f.phones[resource]; ph == nil || !ph.online {
			return nil
		}
	}
	c.phone.redirectedTo = append(c.phone.redirectedTo, resource)
	f.hangupLocked(c, asterisk.CauseRedirected, false)
	return nil
}

// Continue sends the channel out of the application. The fake has no
// dialplan: the channel stays alive outside the application until its
// phone hangs up.
func (f *Fake) Continue(ctx context.Context, id asterisk.ChannelID, to asterisk.DialplanTarget) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.controlLocked(ctx, "continue in dialplan", id)
	if err != nil {
		return err
	}
	f.recordLocked("continue %s %s,%s,%d", id, to.Context, to.Extension, to.Priority)
	if c.bridge != "" {
		f.leaveBridgeLocked(c)
	}
	c.dialplan = to
	f.leaveAppLocked(c)
	f.maybePlayFaxLocked(c)
	return nil
}

// StartMOH plays music on hold to a channel.
func (f *Fake) StartMOH(ctx context.Context, id asterisk.ChannelID, class string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, err := f.controlLocked(ctx, "start music on hold", id)
	if err != nil {
		return err
	}
	if class == "" {
		class = "default"
	}
	f.recordLocked("moh %s %s", id, class)
	c.moh = class
	return nil
}

// Snoop makes a snoop channel on another channel.
func (f *Fake) Snoop(ctx context.Context, req asterisk.SnoopRequest) (asterisk.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "snoop channel"
	if err := f.checkLocked(ctx, op); err != nil {
		return asterisk.Channel{}, err
	}
	target, ok := f.channels[req.Channel]
	if !ok {
		return asterisk.Channel{}, &asterisk.Error{Op: op, Kind: asterisk.ErrNotFound, Status: 404, Message: "Channel not found"}
	}
	if req.ID == "" {
		req.ID = f.newIDLocked()
	}
	if _, ok := f.channels[req.ID]; ok {
		return asterisk.Channel{}, &asterisk.Error{Op: op, Kind: asterisk.ErrConflict, Status: 409, Message: "Channel with given unique ID already exists"}
	}
	f.recordLocked("snoop %s on %s spy=%s whisper=%s", req.ID, req.Channel, req.Spy, req.Whisper)
	c := &channel{
		Channel: asterisk.Channel{
			ID:        req.ID,
			Name:      f.channelNameLocked("Snoop/" + string(target.ID)),
			State:     asterisk.StateUp,
			CreatedAt: f.clock.Now(),
			Language:  "en",
		},
		inApp:   f.snoopEnterDelay <= 0,
		subs:    1,
		snoopOf: target.ID,
		spy:     req.Spy,
		whisper: req.Whisper,
		vars:    map[string]string{},
	}
	f.channels[c.ID] = c
	args := append([]string(nil), req.AppArgs...)
	f.afterLocked(c, f.snoopEnterDelay, func() {
		c.inApp = true
		f.emitLocked(asterisk.StasisStart{At: f.at(), Channel: c.Channel, Args: args})
	})
	return c.Channel, nil
}

// ExternalMedia makes a channel that stands for an outside program's
// audio: it is up at once, enters the application without arguments, and
// in a mixing bridge its voice is "external:<host>" (Audible) while it
// hears the bridge's other channels (ExternalHears).
func (f *Fake) ExternalMedia(ctx context.Context, req asterisk.ExternalMediaRequest) (asterisk.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "external media"
	if err := f.checkLocked(ctx, op); err != nil {
		return asterisk.Channel{}, err
	}
	if req.Host == "" || req.Format == "" {
		return asterisk.Channel{}, &asterisk.Error{Op: op, Kind: asterisk.ErrInvalid, Status: 400, Message: "external_host and format are required"}
	}
	if req.ID == "" {
		req.ID = f.newIDLocked()
	}
	if _, ok := f.channels[req.ID]; ok {
		return asterisk.Channel{}, &asterisk.Error{Op: op, Kind: asterisk.ErrConflict, Status: 409, Message: "Channel with given unique ID already exists"}
	}
	f.recordLocked("external media %s to %s as %s", req.ID, req.Host, req.Format)
	c := &channel{
		Channel: asterisk.Channel{
			ID:        req.ID,
			Name:      f.channelNameLocked("UnicastRTP/" + req.Host),
			State:     asterisk.StateUp,
			CreatedAt: f.clock.Now(),
			Language:  "en",
		},
		inApp:    f.externalEnterDelay <= 0,
		subs:     1,
		external: req.Host,
		format:   req.Format,
		vars:     map[string]string{},
	}
	create := func() {
		f.channels[c.ID] = c
		f.afterLocked(c, f.externalEnterDelay, func() {
			c.inApp = true
			f.emitLocked(asterisk.StasisStart{At: f.at(), Channel: c.Channel})
		})
	}
	if d := f.externalLate; d > 0 {
		// Asterisk gets to the request late: the answer does not come in
		// time and the channel appears d later.
		f.externalLate = 0
		f.clock.AfterFunc(d, func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			if _, ok := f.channels[c.ID]; !ok {
				c.CreatedAt = f.clock.Now()
				create()
			}
		})
		f.recordLocked("lost the answer to %s", op)
		f.mu.Unlock()
		<-ctx.Done()
		f.mu.Lock()
		return asterisk.Channel{}, &asterisk.Error{Op: op, Kind: asterisk.ErrUnavailable, Err: ctx.Err()}
	}
	create()
	if err := f.loseAnswerLocked(ctx, op); err != nil {
		return asterisk.Channel{}, err
	}
	return c.Channel, nil
}

// MakeExternalLate makes the next ExternalMedia request lose its answer
// and its channel appear only d later (on the fake's clock), as when
// Asterisk gets to a request after the caller gave up on it.
func (f *Fake) MakeExternalLate(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.externalLate = d
}

// SetExternalEnterDelay changes Options.ExternalEnterDelay for the
// external media channels made from now on.
func (f *Fake) SetExternalEnterDelay(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.externalEnterDelay = d
}

// ExternalHears lists the phones an external media channel hears through
// its bridge, sorted; nil when there is no such channel.
func (f *Fake) ExternalHears(id asterisk.ChannelID) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.channels[id]
	if c == nil || c.external == "" {
		return nil
	}
	set := f.heardLocked(c, 0)
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ExternalChannels lists the external media channels that exist, by id,
// with their host and format.
func (f *Fake) ExternalChannels() map[asterisk.ChannelID][2]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[asterisk.ChannelID][2]string{}
	for id, c := range f.channels {
		if c.external != "" && !c.destroyed {
			out[id] = [2]string{c.external, c.format}
		}
	}
	return out
}
