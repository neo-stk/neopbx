package engine

import (
	"slices"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// CallState is where a live call is.
type CallState string

// The call states.
const (
	// CallRouting: the engine works out where the call goes.
	CallRouting CallState = "routing"
	// CallRinging: devices ring and the caller hears ringing.
	CallRinging CallState = "ringing"
	// CallTalking: the call is answered and bridged.
	CallTalking CallState = "talking"
	// CallEnded: the call is over.
	CallEnded CallState = "ended"
)

// CallSnapshot is a live call as the live call list and the event sink
// see it.
type CallSnapshot struct {
	ID           string
	State        CallState
	Direction    Direction
	DepartmentID string
	TrunkID      string
	Emergency    bool
	// HelpLine is set for a call to a help line: To has no number.
	HelpLine   bool
	From       Party
	To         Party
	AnsweredBy *Party
	// Ringing lists the ids of the devices that ring now.
	Ringing []string
	// OnCallIDs are the extensions with a leg up in the call while it is
	// not talking: whoever stays on the line while it rings again (a
	// transfer, a ring-back, a queue, a flow). While it talks, Parties say
	// who is on it.
	OnCallIDs []string
	// RingingForIDs are the extensions whose devices ring for the call now.
	RingingForIDs []string
	// WakeDevices lists the sleeping devices offered this ring attempt.
	WakeDevices []string
	// DeclinedWake lists sleeping devices whose extension declined this call on another device.
	DeclinedWake []string
	// WakeCaller is who a woken device shows: the caller, or while someone
	// rings to join the call, the person who adds them.
	WakeCaller asterisk.Party
	// CallBack is set while the emergency service may be on the call,
	// calling back (Call.MayBeCallBack): a status with push off keeps
	// nobody out of it, and it can be handed to a person in do not disturb.
	CallBack bool
	// Parties are who talk in the answered call now: two, or three in a
	// conference of three. A transfer changes them.
	Parties []Party
	// Held is set while a party holds the call, from its phone or through
	// the API; HeldBy names that party.
	Held   bool
	HeldBy *Party
	// Adding is who rings to join the answered call, and for a moment why
	// nobody did (AddParty); nil otherwise.
	Adding     *AddState
	StartedAt  time.Time
	AnsweredAt time.Time
	EndedAt    time.Time
	Outcome    Outcome
	// EndedBy says who ended the call, once it ended.
	EndedBy EndedBy
	// Monitor is set for a call that listens to another call (listen,
	// whisper, barge).
	Monitor *Monitor
	// Queues are the ids of the queues the call went through, newest last.
	Queues []string
	// Fax is set for a fax call: the box, the direction and how far the
	// fax got (faxprogress.go).
	Fax *FaxCall
	// FaxDiverted is set once fax detection took the call from phones
	// that rang for it; MissedAsFax once such a call ended without a
	// received page, so it is a missed call for them (docs/fax.md).
	// Notifications of a ringing call keep waiting through the answer of
	// a diverted call and say "missed" only for MissedAsFax.
	FaxDiverted bool
	MissedAsFax bool
	// CallerIDPresented is the number an outside call shows on the line
	// it went out on (E.164, "anonymous" for a hidden one), once a line
	// took it; "" before and for other calls.
	CallerIDPresented string
	// Video is set while the call may carry video (#396): it talks, is not
	// held, and its two parties are on devices that may (Device.Video).
	// An emergency call, a fax, a monitor, a third party or a party on a
	// line or a desk phone clears it, and the web caller drops to audio.
	Video bool
	// joined are the parts extensions have in the call, with when each
	// began (person.go).
	joined []joined
}

// OnCall lists the extensions that are in the call now: its caller until
// it is answered, then those with a leg up in it. An extension that handed
// the call on is no longer one of them; the one that stays on the line
// while the call rings again is.
func (c CallSnapshot) OnCall() []string {
	if c.AnsweredBy == nil {
		return compact([]string{c.From.ExtensionID}, c.OnCallIDs...)
	}
	out := make([]string, 0, len(c.Parties)+len(c.OnCallIDs))
	for _, p := range c.Parties {
		out = append(out, p.ExtensionID)
	}
	return compact(out, c.OnCallIDs...)
}

// RingsFor lists the extensions the call rings for or is sent to now: its
// callee until it is answered, and every extension whose devices ring.
func (c CallSnapshot) RingsFor() []string {
	if c.AnsweredBy == nil {
		return compact([]string{c.To.ExtensionID}, c.RingingForIDs...)
	}
	return compact(c.RingingForIDs)
}

// PresentExtensions lists the extensions that may end the call as their
// own (POST /api/calls/{id}/hangup): its two sides until it is answered,
// then those on it now. Whoever else the call rings for declines only
// their part (Engine.HangUpRinging); every other view and control route
// finds the call by Audience.
func (c CallSnapshot) PresentExtensions() []string {
	if c.AnsweredBy == nil {
		return compact([]string{c.From.ExtensionID, c.To.ExtensionID}, c.OnCallIDs...)
	}
	return c.OnCall()
}

// Audience lists the extensions that see the call as their own, in every
// view and on every channel: those on it now and those it rings for
// (decision P144). Whoever may see calls of its department sees it too.
func (c CallSnapshot) Audience() []string {
	return compact(c.OnCall(), c.RingsFor()...)
}

// compact joins the lists without "" and without repeats, in order.
func compact(lists []string, more ...string) []string {
	out := make([]string, 0, len(lists)+len(more))
	for _, id := range append(append([]string{}, lists...), more...) {
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// LiveEventType names a live event.
type LiveEventType string

// The live events.
const (
	LiveCallStarted  LiveEventType = "call.started"
	LiveCallRinging  LiveEventType = "call.ringing"
	LiveCallAnswered LiveEventType = "call.answered"
	LiveCallEnded    LiveEventType = "call.ended"
	// LiveCallHeld and LiveCallResumed follow hold; LiveCallChanged says
	// the parties changed (a transfer, a merge, a party that left a
	// conference).
	LiveCallHeld    LiveEventType = "call.held"
	LiveCallResumed LiveEventType = "call.resumed"
	LiveCallChanged LiveEventType = "call.changed"
	// LiveCallTransferred: Asterisk carried out a phone's transfer itself
	// (a leg without the engine's transfer handling), so call.ended
	// follows at once.
	LiveCallTransferred LiveEventType = "call.transferred"
	// LiveCallMove carries a move to another device of a party
	// (LiveEvent.Move, move.go): it rings, it is done, or it failed.
	LiveCallMove LiveEventType = "call.move"
	// LiveAsteriskLost and LiveAsteriskRestored carry no call.
	LiveAsteriskLost     LiveEventType = "asterisk.lost"
	LiveAsteriskRestored LiveEventType = "asterisk.restored"
)

// LiveEvent is one change of live state.
type LiveEvent struct {
	Type LiveEventType
	At   time.Time
	Call *CallSnapshot
	// Move is set for LiveCallMove only, which has no Call.
	Move *MoveState
}

// Sink receives live state changes, for the event bus and the browsers.
// The engine calls Publish from its loop: it must not block.
type Sink interface {
	Publish(LiveEvent)
}

// MemorySink keeps every live event. It is safe for use from several
// goroutines.
type MemorySink struct {
	mu     sync.Mutex
	events []LiveEvent
}

var _ Sink = (*MemorySink)(nil)

// Publish stores the event.
func (s *MemorySink) Publish(ev LiveEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, ev)
}

// Events returns the events so far.
func (s *MemorySink) Events() []LiveEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]LiveEvent(nil), s.events...)
}

// Types returns the types of the events so far, optionally only for one
// call.
func (s *MemorySink) Types(callID string) []LiveEventType {
	var out []LiveEventType
	for _, ev := range s.Events() {
		if callID == "" || (ev.Call != nil && ev.Call.ID == callID) {
			out = append(out, ev.Type)
		}
	}
	return out
}

type discardSink struct{}

func (discardSink) Publish(LiveEvent) {}
