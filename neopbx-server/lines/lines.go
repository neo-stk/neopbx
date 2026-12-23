// Package lines answers what state a line to a provider (a trunk) is in,
// in the words the console uses: up (registered, or reached when it does
// not register), off, down with the reason, or not known yet, each with
// since when and its calls now. A trunk's status, the Lines pages and the
// admin home read it from here, so they say the same thing; GET
// /api/incoming-paths calls a number's line off by RefusesIncoming.
// docs/lines.md describes the words.
package lines

import (
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The states of a line.
const (
	// StateUp: the provider took the line's sign-in, or, for a line that
	// does not sign in, answers or is not checked.
	StateUp = "up"
	// StateDown: the sign-in failed or the provider does not answer.
	StateDown = "down"
	// StateOff: the line is turned off; it carries no calls.
	StateOff = "off"
	// StateWaiting: the phone engine has said nothing about the line yet.
	StateWaiting = "waiting"
	// StateNoEngine: the phone engine is off or not connected, so nothing
	// is known.
	StateNoEngine = "no_engine"
	// StateTesting: a connection test of the line runs; the line still
	// carries calls.
	StateTesting = "testing"
)

// The reasons of a state.
const (
	// Up
	ReasonRegistered = "registered"
	ReasonReached    = "reached"
	// ReasonNotChecked: the line does not sign in and its provider's
	// template turns Asterisk's checks (OPTIONS) off, so nothing says
	// whether the provider answers (#2568).
	ReasonNotChecked = "not_checked"
	// Down
	ReasonRejected      = "rejected"
	ReasonNotRegistered = "not_registered"
	ReasonUnreachable   = "unreachable"
	// ReasonHostIsLocal: the line's host name now leads to the server
	// itself, so the last apply left the line out of Asterisk (#112).
	ReasonHostIsLocal = "host_is_local"
	// No engine
	ReasonEngineOff  = "engine_off"
	ReasonEngineLost = "engine_lost"
)

// State is a line's state now.
type State struct {
	TrunkID string `json:"trunk_id"`
	State   string `json:"state"`
	Reason  string `json:"reason"`
	// Since is when the line's state began, nil for off, waiting, testing
	// and no engine: when the server saw it change, or, for the state it
	// found at its start, when the event log says it began. SinceAtLeast
	// is true when nothing tells that time: Since is then when the server
	// first saw the state, which began then or earlier.
	Since        *httpx.Time `json:"since"`
	SinceAtLeast bool        `json:"since_at_least"`
	// CallsUp counts the live calls on the line.
	CallsUp int `json:"calls_up"`
	// Server is the server a line with a second server is on, "first" or
	// "second", and ServerSince when it moved there, nil when it has not
	// moved since the server started; "" and nil for a line without a
	// second server, or one that is off (#213).
	Server      string      `json:"server"`
	ServerSince *httpx.Time `json:"server_since"`
}

// Engine is how the phone engine stands.
type Engine int

const (
	EngineConnected Engine = iota
	// EngineOff: NEOPBX_ASTERISK is off.
	EngineOff
	// EngineLost: the link to Asterisk is down.
	EngineLost
)

// Decide works out a line's state from whether it is on, how the engine
// stands and what the live state knows of it (known is false when Asterisk
// said nothing yet).
func Decide(trunkID string, enabled bool, eng Engine, lt live.Trunk, known bool) State {
	s := State{TrunkID: trunkID}
	if known {
		s.CallsUp = lt.CallsUp
	}
	switch {
	case !enabled:
		s.State = StateOff
		return s
	case eng == EngineOff:
		s.State, s.Reason = StateNoEngine, ReasonEngineOff
		return s
	case eng == EngineLost:
		s.State, s.Reason = StateNoEngine, ReasonEngineLost
		return s
	case known && lt.Testing:
		s.State = StateTesting
		return s
	case !known || lt.State == live.TrunkUnknown:
		s.State = StateWaiting
		return s
	}
	s.Since, s.SinceAtLeast = lt.Since, lt.SinceAtLeast
	switch lt.State {
	case live.TrunkUp:
		s.State, s.Reason = StateUp, ReasonReached
		if lt.Registration == "Registered" {
			s.Reason = ReasonRegistered
		}
	default:
		s.State, s.Reason = StateDown, DownReason(lt.Registration, lt.Reachable)
	}
	return s
}

// DownReason says why a line is down from Asterisk's word for its sign-in
// and whether the provider answers Asterisk's checks (nil when not known).
// Asterisk says Rejected also when it gave up on a provider that never
// answered or whose name does not resolve, so a provider that does not
// answer the line's checks is unreachable first. The line's state and its
// history use it.
func DownReason(registration string, reachable *bool) string {
	switch {
	case reachable != nil && !*reachable:
		return ReasonUnreachable
	case registration == "Rejected":
		return ReasonRejected
	case registration == "Unregistered":
		return ReasonNotRegistered
	}
	return ReasonUnreachable
}

// Reader reads the states of lines from the running server.
type Reader struct {
	// PBX is nil when the phone engine is off.
	PBX  *pbx.Service
	Live *live.Hub
}

// Engine says how the phone engine stands.
func (r Reader) Engine() Engine {
	if r.PBX == nil {
		return EngineOff
	}
	if !r.PBX.Connected() {
		return EngineLost
	}
	return EngineConnected
}

// Of returns a trunk's state.
func (r Reader) Of(t calling.Trunk) State {
	return r.of(t, r.Engine())
}

// All returns the states of trunks, in their order.
func (r Reader) All(trunks []calling.Trunk) []State {
	eng := r.Engine()
	out := make([]State, 0, len(trunks))
	for _, t := range trunks {
		out = append(out, r.of(t, eng))
	}
	return out
}

func (r Reader) of(t calling.Trunk, eng Engine) State {
	id := strconv.FormatInt(t.ID, 10)
	lt, known := r.Live.TrunkOf(id)
	s := Decide(id, t.Enabled, eng, lt, known)
	if unchecked(t) {
		s = notChecked(s)
	}
	if r.PBX != nil && s.State != StateOff && s.State != StateNoEngine {
		if _, out := r.PBX.LeftOut()[id]; out {
			s.State, s.Reason, s.Since, s.SinceAtLeast = StateDown, ReasonHostIsLocal, nil, false
		}
		var since time.Time
		if s.Server, since = r.PBX.ServerOf(id); !since.IsZero() {
			at := httpx.TimeOf(since)
			s.ServerSince = &at
		}
	}
	return s
}

// notChecked is the state of a line that is unchecked: what Asterisk says of
// its endpoint, offline after a start and online after a reload, is no word
// from the provider (#510).
func notChecked(s State) State {
	switch s.State {
	case StateWaiting, StateUp, StateDown:
		s.State, s.Reason, s.Since, s.SinceAtLeast = StateUp, ReasonNotChecked, nil, false
	}
	return s
}

// unchecked reports a line nothing says a state of: it does not sign in and
// Asterisk sends its provider no checks.
func unchecked(t calling.Trunk) bool {
	// Any password: a template may ask for one
	at, _, err := calling.TrunkConfig(t, "state-check", nil)
	return err == nil && at.Mode == astconf.TrunkAddress && at.QualifySeconds < 0
}

// RefusesIncoming says whether the numbers of a line refuse their calls
// because of the line: it is gone, off or carries no incoming calls.
// GET /api/incoming-paths shows such a number as "line off".
func RefusesIncoming(t engine.Trunk, ok bool) bool {
	return !ok || !t.Enabled || !t.Inbound
}
