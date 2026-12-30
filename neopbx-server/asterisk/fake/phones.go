package fake

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Behaviour scripts how a phone answers calls the engine sends it.
// The zero value rings until the call ends or the test calls Answer.
type Behaviour struct {
	// RespondAfter is how long the phone takes to start ringing or to
	// say it is busy.
	RespondAfter time.Duration
	// AnswerAfter makes the phone answer after ringing this long.
	AnswerAfter time.Duration
	// Busy makes the phone refuse every call as busy (SIP 486).
	Busy bool
	// BusyInBand makes the far end signal busy in-band, as the dialplan
	// application Busy() does: a final Dial event with BUSY, and the
	// channel stays until someone hangs it up.
	BusyInBand bool
	// Unreachable makes the phone never respond: no ringing, and after
	// UnreachableAfter (32 seconds by default, SIP timer B) the dial
	// fails as unavailable.
	Unreachable      bool
	UnreachableAfter time.Duration
	// Hears says when the far end takes a packet, nil for always: a call reaches it
	// with the first INVITE, or one of those SIP repeats after 0.5, 1.5, 3.5, 7.5,
	// 15.5 and 31.5 seconds. Without one the dial fails as with Unreachable.
	Hears func(at time.Time) bool
	// FirstWordAfter is how long the far end sends nothing back at all once a call has
	// reached it, not even 100 Trying. RespondAfter counts from then.
	FirstWordAfter time.Duration
	// Progress makes the phone send a session progress (SIP 183) and never
	// say that it rings. AnswerAfter counts from then. Its sound arrives, except with NoSound.
	Progress, NoSound bool
	// HangUpAfter makes the phone hang up this long after the call is up.
	HangUpAfter time.Duration
	// DTMF is sent DTMFAfter after the call is up.
	DTMF      string
	DTMFAfter time.Duration
	// Unqualified keeps the phone's endpoint offline while the phone is
	// registered and can be dialled, as Asterisk reports a new
	// registration until the first OPTIONS to it is answered.
	Unqualified bool
	// FailCause makes the far end refuse every call with this hangup
	// cause after RespondAfter, the way a provider answers with an error
	// (34 for SIP 503, 38 for 500, 18 for 408, 17 for 486).
	FailCause asterisk.Cause
	// FailSIP is the SIP status that comes with FailCause, and FailRings
	// makes the far end ring before it refuses.
	FailSIP   int
	FailRings bool
	// Redirect makes the phone answer every call with a redirect (SIP
	// 302) to this number after RespondAfter, as a phone's forward key
	// does: a final Dial event with CANCEL and the number as Forward, then
	// the hang-up with cause 23. Asterisk follows none (#282).
	Redirect string
	// RedirectHangupFirst sends the redirect's hang-up request before its
	// Dial event, as Asterisk does at times.
	RedirectHangupFirst bool
}

// Phone is a SIP phone registered at an endpoint of the fake.
type Phone struct {
	f         *Fake
	resource  string
	callerID  asterisk.Party
	behaviour Behaviour
	online    bool
	channels  []asterisk.ChannelID
	received  string
	// A trunk (an endpoint trk-<id>) dials numbers: numbers holds the
	// behaviour of each one, dials what the engine sent.
	numbers map[string]Behaviour
	dials   []Dialled
	// transferStates is what the engine reported about the phone's
	// transfers.
	transferStates []asterisk.TransferState
	// redirectedTo is where the engine sent the phone's calls (Redirect).
	redirectedTo []string
}

// RedirectedTo lists where the phone's calls were redirected (SIP 302), in
// order: an endpoint such as "dev-ab12" or a SIP address.
func (p *Phone) RedirectedTo() []string {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	return append([]string(nil), p.redirectedTo...)
}

// Dialled is one call the engine sent through a trunk.
type Dialled struct {
	Number    string
	CallerID  asterisk.Party
	Variables map[string]string
}

// AddPhone registers a phone at the PJSIP endpoint named resource (for
// example "dev-ab12", decision P8). It is online and shows callerID when
// it calls. It panics when the endpoint has a phone already.
func (f *Fake) AddPhone(resource string, callerID asterisk.Party, b Behaviour) *Phone {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.phones[resource]; ok {
		panic("fake: phone " + resource + " exists")
	}
	ph := &Phone{f: f, resource: resource, callerID: callerID, behaviour: b, online: true}
	f.phones[resource] = ph
	if b.Unqualified {
		// A new registration that Asterisk has not checked yet.
		f.emitLocked(asterisk.ContactStatusChange{At: f.at(), Endpoint: ph.endpointLocked(), Contact: asterisk.Contact{
			URI: fmt.Sprintf("sip:%s@203.0.113.10:5060", resource), AOR: resource, Status: asterisk.ContactUnknown,
		}})
	}
	return ph
}

// Phone returns the phone at an endpoint, or nil.
func (f *Fake) Phone(resource string) *Phone {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.phones[resource]
}

// phoneForLocked finds the phone behind a dial string such as
// PJSIP/dev-ab12, or the trunk behind PJSIP/+493023125000@trk-1.
func (f *Fake) phoneForLocked(endpoint string) *Phone {
	tech, resource, ok := strings.Cut(endpoint, "/")
	if !ok || tech != "PJSIP" {
		return nil
	}
	if name, _, ok := strings.Cut(resource, "/"); ok && f.phones[name] != nil {
		return f.phones[name] // a line by its address
	}
	if _, trunk, ok := strings.Cut(resource, "@"); ok {
		return f.phones[trunk]
	}
	return f.phones[resource]
}

// SetNumber sets how a trunk's far end answers calls to one number. A
// number without its own behaviour gets the phone's.
func (p *Phone) SetNumber(number string, b Behaviour) {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	if p.numbers == nil {
		p.numbers = map[string]Behaviour{}
	}
	p.numbers[number] = b
}

// Dials lists the calls the engine sent through this trunk, in order.
func (p *Phone) Dials() []Dialled {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	return append([]Dialled(nil), p.dials...)
}

// CallIn is a provider's call coming in on a trunk: the channel enters
// the application as a call from a trunk (StasisStart with the argument
// "trunk", in the context neopbx-trunks) with the called number as the
// extension and the caller as Asterisk read it. headers are the SIP
// headers the engine may read (PJSIP_HEADER(read,<name>)). It returns the
// channel's id.
//
// The engine reads the call as soon as it is announced: what a test wants
// the call to have goes into CallInWith, or FailNextCallsVariables, not
// into a change after CallIn.
func (p *Phone) CallIn(called string, caller asterisk.Party, headers map[string]string) asterisk.ChannelID {
	return p.CallInWith(called, caller, headers, nil)
}

// CallInWith is CallIn with channel variables the call has before it is
// announced, such as what Asterisk read about the caller's privacy
// (CALLERID(num-pres)).
func (p *Phone) CallInWith(called string, caller asterisk.Party, headers, vars map[string]string) asterisk.ChannelID {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := &channel{
		Channel: asterisk.Channel{
			ID:        f.newIDLocked(),
			Name:      f.channelNameLocked(p.endpoint()),
			State:     asterisk.StateRing,
			Caller:    caller,
			Dialplan:  asterisk.DialplanLocation{Context: "neopbx-trunks", Extension: called, Priority: 1},
			Language:  "en",
			CreatedAt: f.clock.Now(),
		},
		inApp: f.connected,
		phone: p,
		vars:  map[string]string{},
	}
	for name, v := range headers {
		c.vars["PJSIP_HEADER(read,"+name+")"] = v
	}
	maps.Copy(c.vars, vars)
	f.channels[c.ID] = c
	p.channels = append(p.channels, c.ID)
	if f.nextFailVars > 0 {
		if f.failVars == nil {
			f.failVars = map[asterisk.ChannelID]int{}
		}
		f.failVars[c.ID], f.nextFailVars = f.nextFailVars, 0
	}
	if f.nextFailWrites > 0 {
		if f.failWrites == nil {
			f.failWrites = map[asterisk.ChannelID]int{}
		}
		f.failWrites[c.ID], f.nextFailWrites = f.nextFailWrites, 0
	}
	if !c.inApp && !f.endpointWatchedLocked(c) {
		f.quiet[c.ID] = true
	}
	if c.inApp {
		c.subs = 1
		f.emitLocked(asterisk.StasisStart{At: f.at(), Channel: c.Channel, Args: []string{"trunk"}})
	}
	return c.ID
}

func (p *Phone) endpoint() string { return "PJSIP/" + p.resource }

func (p *Phone) endpointLocked() asterisk.Endpoint {
	e := asterisk.Endpoint{Tech: "PJSIP", Resource: p.resource, State: asterisk.EndpointOffline}
	if p.online && !p.behaviour.Unqualified {
		e.State = asterisk.EndpointOnline
	}
	e.Channels = append(e.Channels, p.channels...)
	return e
}

func (p *Phone) dropLocked(id asterisk.ChannelID) {
	for i, c := range p.channels {
		if c == id {
			p.channels = append(p.channels[:i:i], p.channels[i+1:]...)
			return
		}
	}
}

// Endpoint returns the phone's endpoint, such as PJSIP/dev-ab12.
func (p *Phone) Endpoint() string { return p.endpoint() }

// SetBehaviour changes how the phone answers the next calls.
func (p *Phone) SetBehaviour(b Behaviour) {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	p.behaviour = b
}

// SetOnline registers or unregisters the phone. The stream gets
// ContactStatusChange and EndpointStateChange.
func (p *Phone) SetOnline(online bool) {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	if p.online == online {
		return
	}
	p.online = online
	status := asterisk.ContactReachable
	if !online {
		status = asterisk.ContactRemoved
	}
	ep := p.endpointLocked()
	f.emitLocked(asterisk.ContactStatusChange{At: f.at(), Endpoint: ep, Contact: asterisk.Contact{
		URI:    fmt.Sprintf("sip:%s@203.0.113.10:5060", p.resource),
		AOR:    p.resource,
		Status: status,
	}})
	f.emitLocked(asterisk.EndpointStateChange{At: f.at(), Endpoint: ep})
}

// Dial makes the phone call number. The call enters the application as
// a call from a device (StasisStart with the argument "device", in the
// context neopbx-devices). While the connection is down the call cannot
// enter the application and stays outside it, as Asterisk's failsafe
// dialplan would take it. It returns the new channel's id.
func (p *Phone) Dial(number string) asterisk.ChannelID {
	return p.DialFrom("neopbx-devices", number, "device")
}

// SIPCallID is the Call-ID of the INVITE behind a call a phone made
// (DialFrom).
func SIPCallID(id asterisk.ChannelID) string { return "fake-" + string(id) + "@phone.example" }

// NextSIPCallID is the Call-ID the INVITE of the next call a phone makes
// will have.
func (f *Fake) NextSIPCallID() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.newIDLocked()
	f.seq--
	return SIPCallID(id)
}

// DialFrom is Dial from another dialplan context with other arguments of
// the application, such as a website visitor's call ("neopbx-guests",
// "guest").
func (p *Phone) DialFrom(context, number string, args ...string) asterisk.ChannelID {
	return p.dialFrom(context, number, nil, args...)
}

// DialHeaders is Dial with SIP headers on the INVITE that the engine may
// read (PJSIP_HEADER(read,<name>)), such as the web caller's choice of the
// number to show (X-NeoPBX-Caller-ID).
func (p *Phone) DialHeaders(number string, headers map[string]string) asterisk.ChannelID {
	return p.dialFrom("neopbx-devices", number, headers, "device")
}

func (p *Phone) dialFrom(context, number string, headers map[string]string, args ...string) asterisk.ChannelID {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := &channel{
		Channel: asterisk.Channel{
			ID:        f.newIDLocked(),
			Name:      f.channelNameLocked(p.endpoint()),
			State:     asterisk.StateRing,
			Caller:    p.callerID,
			Dialplan:  asterisk.DialplanLocation{Context: context, Extension: number, Priority: 2},
			Language:  "en",
			CreatedAt: f.clock.Now(),
		},
		inApp: f.connected,
		phone: p,
	}
	// Every INVITE has a Call-ID; Asterisk gives it as CHANNEL(pjsip,call-id).
	c.vars = map[string]string{"CHANNEL(pjsip,call-id)": SIPCallID(c.ID)}
	for name, v := range headers {
		c.vars["PJSIP_HEADER(read,"+name+")"] = v
	}
	f.channels[c.ID] = c
	p.channels = append(p.channels, c.ID)
	if !c.inApp && !f.endpointWatchedLocked(c) {
		f.quiet[c.ID] = true
	}
	if c.inApp {
		c.subs = 1
		start := asterisk.StasisStart{At: f.at(), Channel: c.Channel, Args: append([]string(nil), args...)}
		if d := f.phoneStartDelay; d > 0 {
			f.afterLocked(c, d, func() {
				start.At = f.at()
				f.emitLocked(start)
			})
		} else {
			f.emitLocked(start)
		}
	}
	return c.ID
}

// SetPhoneStartDelay holds back the StasisStart of each new phone call by
// d while its channel is already in the application.
func (f *Fake) SetPhoneStartDelay(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.phoneStartDelay = d
}

// current returns the phone's newest channel.
func (p *Phone) currentLocked() *channel {
	if len(p.channels) == 0 {
		return nil
	}
	return p.f.channels[p.channels[len(p.channels)-1]]
}

// Answer picks up the phone's ringing call. It reports false when nothing
// rings.
func (p *Phone) Answer() bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range p.channels {
		c := f.channels[id]
		if c != nil && c.outgoing && c.State == asterisk.StateRinging {
			f.answerByPhoneLocked(c)
			return true
		}
	}
	return false
}

// AnswerNewest picks up the phone's newest ringing call, where Answer
// picks up the oldest. It reports false when nothing rings.
func (p *Phone) AnswerNewest() bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(p.channels) - 1; i >= 0; i-- {
		c := f.channels[p.channels[i]]
		if c != nil && c.outgoing && c.State == asterisk.StateRinging {
			f.answerByPhoneLocked(c)
			return true
		}
	}
	return false
}

// HangUp hangs up the phone's newest call, the way a phone sends BYE or
// CANCEL. A call that rings and is not answered yet is declined (SIP 603,
// cause 21). It reports false when the phone has no call.
func (p *Phone) HangUp() bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := p.currentLocked()
	if c == nil {
		return false
	}
	cause := asterisk.CauseNormal
	if c.dialing {
		cause = asterisk.CauseRejected
	}
	f.hangupLocked(c, cause, false)
	return true
}

// Refuse ends the phone's newest call with a hangup cause of its own, as a
// provider that rang and then gave up does (19 for SIP 480). It reports false
// when the phone has no call.
func (p *Phone) Refuse(cause asterisk.Cause) bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := p.currentLocked()
	if c == nil {
		return false
	}
	f.hangupLocked(c, cause, false)
	return true
}

// IsGone ends the phone's newest call as Asterisk does when its other side
// is gone: sip is 408 when a request of the call got no answer, 481 when the
// answer was that there is no such call. It reports false when the phone has
// no call.
func (p *Phone) IsGone(sip int) bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := p.currentLocked()
	if c == nil {
		return false
	}
	c.sipCause = sip
	cause := asterisk.CauseNoUserResponse
	if sip != 408 {
		cause = asterisk.CauseInterworking
	}
	f.hangupLocked(c, cause, false)
	return true
}

// SendDTMF sends digits on the phone's newest call.
func (p *Phone) SendDTMF(digits string) bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := p.currentLocked()
	if c == nil {
		return false
	}
	f.sendDigitsLocked(c, digits)
	return true
}

// Hold puts the phone's newest call on hold from the phone's side. As with
// a real phone and Asterisk 24, the phone stops sending audio and gets
// none, and the bridge passes the hold on to the other channels, which
// then hear music on hold from Asterisk.
func (p *Phone) Hold() bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := p.currentLocked()
	if c == nil {
		return false
	}
	c.phoneHeld = true
	if peer := f.peerLocked(c); peer != nil {
		peer.musicCut = false
	}
	f.emitLocked(asterisk.ChannelHold{At: f.at(), Channel: c.Channel})
	return true
}

// Resume takes the phone's newest call off hold from the phone's side.
func (p *Phone) Resume() bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := p.currentLocked()
	if c == nil || !c.phoneHeld {
		return false
	}
	c.phoneHeld = false
	f.emitLocked(asterisk.ChannelUnhold{At: f.at(), Channel: c.Channel})
	return true
}

// Talk makes the phone start or stop talking on its newest call. When the
// engine turned talk detection on for the channel (asterisk.TalkDetectVar),
// the fake sends ChannelTalkingStarted or ChannelTalkingFinished, as
// Asterisk's TALK_DETECT does. It reports false when the phone has no call
// or talk detection is off.
func (p *Phone) Talk(on bool) bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := p.currentLocked()
	if c == nil {
		return false
	}
	if _, ok := c.vars[asterisk.TalkDetectVar]; !ok {
		return false
	}
	if on {
		f.emitLocked(asterisk.ChannelTalkingStarted{At: f.at(), Channel: c.Channel})
	} else {
		f.emitLocked(asterisk.ChannelTalkingFinished{At: f.at(), Channel: c.Channel, Duration: time.Second})
	}
	return true
}

// Muted says in which direction the phone's newest call is muted: "" when
// it is not.
func (p *Phone) Muted() asterisk.Direction {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := p.currentLocked()
	if c == nil {
		return ""
	}
	return f.mutedLocked(c)
}

// Ringing reports whether the phone rings.
func (p *Phone) Ringing() bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range p.channels {
		if c := f.channels[id]; c != nil && c.outgoing && c.State == asterisk.StateRinging {
			return true
		}
	}
	return false
}

// Calls returns the number of calls the phone has.
func (p *Phone) Calls() int {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	return len(p.channels)
}

// ShownCaller returns the caller id the phone shows for its newest call.
func (p *Phone) ShownCaller() asterisk.Party {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	if c := p.currentLocked(); c != nil {
		return c.Caller
	}
	return asterisk.Party{}
}

// ReceivedDTMF returns the digits the engine sent to the phone.
func (p *Phone) ReceivedDTMF() string {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	return p.received
}

// Hears says what the phone's newest call hears: "ringback" while the
// engine sends ringing, "moh" for music on hold, the other phone's
// endpoint when the two talk, or "silence".
func (p *Phone) Hears() string {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := p.currentLocked()
	if c == nil {
		return "silence"
	}
	switch {
	case c.moh != "":
		return "moh"
	case c.ringing:
		return "ringback"
	case c.phoneHeld:
		return "silence"
	}
	if c.bridge != "" {
		if b := f.bridges[c.bridge]; b != nil && b.moh != "" {
			return "moh"
		}
		if peer := f.peerLocked(c); peer != nil && peer.phoneHeld {
			if c.musicCut {
				return "silence"
			}
			return "moh"
		}
		if peer := f.peerLocked(c); peer != nil && peer.phone != nil {
			if hasDir(f.mutedLocked(peer), asterisk.DirectionIn) {
				return "silence"
			}
			return peer.phone.endpoint()
		}
	}
	return "silence"
}

// TalksTo reports whether the phones have a call with audio both ways:
// both channels are up, in the same mixing bridge, not muted and not on
// hold.
func (p *Phone) TalksTo(other *Phone) bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, a := range p.channels {
		ca := f.channels[a]
		if ca == nil || !f.talkingLocked(ca) {
			continue
		}
		b := f.bridges[ca.bridge]
		if b == nil || b.Type != asterisk.BridgeMixing || b.moh != "" {
			continue
		}
		for _, id := range b.Channels {
			cb := f.channels[id]
			if cb != nil && cb != ca && cb.phone == other && f.talkingLocked(cb) {
				return true
			}
		}
	}
	return false
}

func (f *Fake) talkingLocked(c *channel) bool {
	return c.State == asterisk.StateUp && c.bridge != "" && f.mutedLocked(c) == "" && !c.held && !c.phoneHeld && c.moh == ""
}

// peerLocked returns the one other channel in c's bridge, or nil.
func (f *Fake) peerLocked(c *channel) *channel {
	b := f.bridges[c.bridge]
	if b == nil || len(b.Channels) != 2 {
		return nil
	}
	for _, id := range b.Channels {
		if id != c.ID {
			return f.channels[id]
		}
	}
	return nil
}

// LeaveApplication takes the phone's newest call out of the application
// by itself, without the engine asking: StasisEnd, and nothing more
// about the channel unless it is watched otherwise (see the package
// comment). Asterisk does this when a channel moves from a bridge of the
// application into another bridge. The channel goes on outside the
// application until the phone hangs up. It reports false when the
// phone's newest call is not in the application.
func (p *Phone) LeaveApplication() bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := p.currentLocked()
	if c == nil || !c.inApp {
		return false
	}
	if c.bridge != "" {
		f.leaveBridgeLocked(c)
	}
	f.leaveAppLocked(c)
	return true
}

// Transfer makes the phone transfer its newest call, which must be up and
// in a bridge, to number with a blind transfer (SIP REFER).
//
// When the channel's PJSIP_TRANSFER_HANDLING() is "ari-only", as the
// engine sets it, Asterisk only sends ChannelTransfer with the number and
// waits for the application (TransferStates lists what it reported).
// Otherwise it carries the transfer out itself, the way Asterisk 24 does
// it for a channel in a bridge of the application:
//
//  1. A Local channel pair is made for number in the context
//     neopbx-devices. Its ";2" half runs the dialplan there and enters the
//     application as a call from a device (StasisStart with "device").
//  2. Its ";1" half enters the application with no arguments and with the
//     phone's channel as Replaced, and takes that channel's place in the
//     bridge. The application loses its subscription to the phone's
//     channel.
//
// The two Local channels end together, and send nothing after their
// StasisEnd. The phone keeps its own channel until it or the engine hangs
// up. Transfer reports false when the phone has no call in a bridge.
func (p *Phone) Transfer(number string) bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	c := p.currentLocked()
	if c == nil || c.bridge == "" || !c.inApp {
		return false
	}
	if c.vars[asterisk.TransferHandlingVar] == asterisk.TransferHandlingARI {
		f.emitLocked(asterisk.ChannelTransfer{At: f.at(), Channel: c.Channel, Peer: f.snapshotPeerLocked(c), Destination: number})
		return true
	}
	target := "Local/" + number + "@neopbx-devices"
	one, two := f.localPairLocked(target, asterisk.StateDown, asterisk.StateRing)
	two.dialplan = asterisk.DialplanTarget{Context: "neopbx-devices", Extension: number, Priority: 1}
	two.Dialplan = asterisk.DialplanLocation{Context: "neopbx-devices", Extension: number, Priority: 1}
	f.emitLocked(asterisk.StasisStart{At: f.at(), Channel: two.Channel, Args: []string{"device"}})
	f.replaceLocked(c, one)
	return true
}

// AttendedTransfer makes the phone join the far ends of its two newest
// calls, both up and in bridges (SIP REFER with Replaces). With "ari-only"
// transfer handling on the older call's channel Asterisk sends
// ChannelTransfer with the newer call's channel as Replaced. Otherwise it
// carries the transfer out the way Asterisk 24 does it for channels in
// bridges of the application: a Local
// channel pair "Local/_attended@transfer" whose ";1" half takes the place
// of the phone's older channel and whose ";2" half takes the place of the
// newer one. Both enter the application with no arguments and with the
// channel they replace as Replaced. It reports false unless the phone has
// two calls in bridges.
func (p *Phone) AttendedTransfer() bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	var held []*channel
	for _, id := range p.channels {
		if c := f.channels[id]; c != nil && c.bridge != "" && c.inApp {
			held = append(held, c)
		}
	}
	if len(held) < 2 {
		return false
	}
	first, consult := held[len(held)-2], held[len(held)-1]
	if first.vars[asterisk.TransferHandlingVar] == asterisk.TransferHandlingARI {
		ref := consult.Channel
		f.emitLocked(asterisk.ChannelTransfer{At: f.at(), Channel: first.Channel, Peer: f.snapshotPeerLocked(first),
			ReplacesCallID: "call-" + string(consult.ID), Replaced: &ref, ReplacedPeer: f.snapshotPeerLocked(consult)})
		return true
	}
	one, two := f.localPairLocked("Local/_attended@transfer", asterisk.StateDown, asterisk.StateUp)
	f.replaceLocked(consult, two)
	f.replaceLocked(first, one)
	return true
}

// Replaces is what a phone's REFER with Replaces names, for
// ReferReplacing.
type Replaces struct {
	// Destination is the user part of Refer-To, which Asterisk passes on
	// as the transfer's destination: baresip, Linphone and desk phones put
	// the target's number there ("203", "+493023125203", a number with a
	// prefix), also in a URI of another domain, whose host Asterisk drops.
	Destination string
	// Channel is the channel of the dialog Replaces names. Empty means the
	// phone's newest call, which may still ring (an early dialog).
	Channel asterisk.ChannelID
	// Unknown says Asterisk found no dialog for Replaces: it reports the
	// Call-ID without a channel.
	Unknown bool
}

// ReferReplacing makes the phone send REFER with Replaces on its oldest
// call that is up and in a bridge, the way phones that name the target in
// Refer-To do. It needs "ari-only" transfer handling on that call's
// channel, as the engine sets it: Asterisk then sends ChannelTransfer with
// the destination, the Call-ID of Replaces and, when it knows that dialog,
// its channel as Replaced. It reports false when the phone has no such
// call or the dialog named is missing or is that call's own.
func (p *Phone) ReferReplacing(r Replaces) bool {
	f := p.f
	f.mu.Lock()
	defer f.mu.Unlock()
	var first *channel
	for _, id := range p.channels {
		if c := f.channels[id]; c != nil && c.bridge != "" && c.inApp {
			first = c
			break
		}
	}
	if first == nil || first.vars[asterisk.TransferHandlingVar] != asterisk.TransferHandlingARI {
		return false
	}
	id := r.Channel
	if id == "" && len(p.channels) > 0 {
		id = p.channels[len(p.channels)-1]
	}
	consult := f.channels[id]
	if consult == nil || consult == first {
		return false
	}
	ev := asterisk.ChannelTransfer{At: f.at(), Channel: first.Channel, Peer: f.snapshotPeerLocked(first),
		Destination: r.Destination, ReplacesCallID: "call-" + string(consult.ID),
		Params: map[string]string{"from": "tag-" + string(consult.ID), "to": "tag-" + string(first.ID)}}
	if !r.Unknown {
		ref := consult.Channel
		ev.Replaced, ev.ReplacedPeer = &ref, f.snapshotPeerLocked(consult)
	}
	f.emitLocked(ev)
	return true
}

// localPairLocked makes the two halves of a Local channel, both in the
// application.
func (f *Fake) localPairLocked(base string, s1, s2 asterisk.ChannelState) (*channel, *channel) {
	f.seq++
	name := fmt.Sprintf("%s-%08x", base, f.seq)
	mk := func(half string, st asterisk.ChannelState) *channel {
		c := &channel{
			Channel: asterisk.Channel{
				ID:        f.newIDLocked(),
				Name:      name + half,
				State:     st,
				Language:  "en",
				CreatedAt: f.clock.Now(),
			},
			inApp: true,
			subs:  1,
			vars:  map[string]string{},
		}
		f.channels[c.ID] = c
		return c
	}
	one, two := mk(";1", s1), mk(";2", s2)
	one.localPeer, two.localPeer = two, one
	return one, two
}

// replaceLocked puts local into old's place in its bridge, as a transfer
// does: StasisStart with Replaced, the application stops watching old,
// old leaves the bridge and local enters it.
func (f *Fake) replaceLocked(old, local *channel) {
	snap := old.Channel
	f.emitLocked(asterisk.StasisStart{At: f.at(), Channel: local.Channel, Replaced: &snap})
	f.unsubscribeLocked(old)
	b := old.bridge
	f.leaveBridgeLocked(old)
	if br := f.bridges[b]; br != nil {
		br.Channels = append(br.Channels, local.ID)
		local.bridge = b
		f.emitLocked(asterisk.ChannelEnteredBridge{At: f.at(), Bridge: br.snapshot(), Channel: local.Channel})
	}
}

// snapshotPeerLocked returns the one other channel in c's bridge, or nil.
func (f *Fake) snapshotPeerLocked(c *channel) *asterisk.Channel {
	if peer := f.peerLocked(c); peer != nil {
		ch := peer.Channel
		return &ch
	}
	return nil
}

// TransferStates lists what the engine reported about the phone's
// transfers (Port.TransferProgress), oldest first.
func (p *Phone) TransferStates() []asterisk.TransferState {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	return append([]asterisk.TransferState(nil), p.transferStates...)
}

// LetAsteriskTransfer sets the transfer handling of the phone's calls back
// to Asterisk's own ("core"), as on a channel the engine could not set it
// for: the next Transfer or AttendedTransfer brings Local channels into
// the application.
func (p *Phone) LetAsteriskTransfer() {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	for _, id := range p.channels {
		if c := p.f.channels[id]; c != nil {
			c.vars[asterisk.TransferHandlingVar] = "core"
		}
	}
}

// CallerChannel returns the channel the dial of the phone's newest call names
// as its caller, "" for none. Asterisk shows the phone who is on that channel,
// whatever ShownCaller says.
func (p *Phone) CallerChannel() asterisk.ChannelID {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	if c := p.currentLocked(); c != nil {
		return c.caller
	}
	return ""
}

// ConnectedLine returns who the phone's newest call shows as the other
// side after the engine updated it (CONNECTEDLINE), as Asterisk would send
// it: "\"Name\" <number>". It is "" while nothing was sent.
func (p *Phone) ConnectedLine() string {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	if c := p.currentLocked(); c != nil {
		return c.vars["CONNECTEDLINE(all)"]
	}
	return ""
}

// Holds reports whether the phone's newest call is on hold from the
// phone's side.
func (p *Phone) Holds() bool {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	if c := p.currentLocked(); c != nil {
		return c.phoneHeld
	}
	return false
}

// Variables returns the channel variables the engine set when it dialled
// the phone's newest call (the SIP headers among them), nil without a call.
func (p *Phone) Variables() map[string]string {
	p.f.mu.Lock()
	defer p.f.mu.Unlock()
	c := p.currentLocked()
	if c == nil {
		return nil
	}
	out := make(map[string]string, len(c.vars))
	for k, v := range c.vars {
		out[k] = v
	}
	return out
}
