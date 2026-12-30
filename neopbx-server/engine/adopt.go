package engine

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// A call outlives the server process: Asterisk keeps its channels and
// bridge while the server restarts or updates. A fresh engine adopts the
// calls it can rebuild instead of ending them as orphans (#2016).
//
// While a call talks between two parties in its bridge, the engine keeps
// what a fresh engine needs on both channels (AdoptVar): the record's
// fixed fields, the live legs, the open segment and the counters. The
// history (every leg and segment so far) comes back from the journal by
// the call's id, so the snapshot does not grow with the call. At its first
// connect a fresh engine reads the snapshots, checks the channels, their
// endpoints and the bridge are still as written, and takes the call over. A
// channel it cannot match stays an orphan as before.
//
// Emergency calls are never ended as orphans and never left stuck (rule of
// #2016). Their channels carry EmergencyVar ("<call id>:<role>") from the
// moment the call becomes one, and an emergency call keeps a snapshot while
// it rings too. The adoption takes them first: a talking one as any call,
// one whose line still rings as a ringing call that connects when the line
// answers, also without a snapshot by pairing the marked channels of one
// call. A marked channel the engine cannot pair within emergencyPairWait
// after the start is ended, so the caller can dial again; the orphan check
// and the orphan scan leave marked channels to that. A call Asterisk gave no
// answer about is asked about again instead (doubtEmergency).

// AdoptVar is the channel variable that held a call's adoption snapshot
// up to 0.0.531. A started engine still reads it for one release, so an
// update from such a version keeps its calls; it writes the global
// variables of snapstore.go.
const AdoptVar = "NPBX_ADOPT"

// EmergencyVar marks a channel of an emergency call: "<call id>:<role>".
const EmergencyVar = "NPBX_EMERGENCY"

// CallerVar marks the caller of an emergency call who was up before a line answered, as
// after a menu or a transfer: callerWaits until they are connected, callerConnected from
// then on. Of any other caller Asterisk says it: who is up was connected.
const CallerVar = "NPBX_EMERGENCY_CALLER"

const (
	callerWaits     = "waits"
	callerConnected = "connected"
)

// adoptVersion is the snapshot's format; a fresh engine skips other ones.
const adoptVersion = 2

// emergencyPairWait is how long after the start a marked channel may stay
// without a partner the engine can pair it with before it is ended.
const emergencyPairWait = 10 * time.Second

// The states a snapshot is written in.
const (
	adoptTalking = "talking"
	adoptRinging = "ringing"
	// adoptApp is a call in an application that hands itself over
	// (AppTakeover), such as a caller waiting in a queue.
	adoptApp = "app"
)

// JournalReader is a Journal that can give back a call's legs and segments
// so far; the adoption reads the history from it. ok is false when the
// journal has no record of the call.
type JournalReader interface {
	History(ctx context.Context, callID string) (legs []LegRecord, segments []Segment, ok bool, err error)
}

// CallHistory is what a call did so far, by the journal.
type CallHistory struct {
	Legs     []LegRecord
	Segments []Segment
}

// With is the history of a call that went on: what it did so far, with the legs
// and segments of now in place of the same ones and after the others. A leg is
// its channel, a segment what began at that moment.
func (h CallHistory) With(legs []LegRecord, segments []Segment) ([]LegRecord, []Segment) {
	outLegs := slices.Clone(h.Legs)
	for _, l := range legs {
		if i := slices.IndexFunc(outLegs, func(o LegRecord) bool { return o.Channel == l.Channel }); i >= 0 {
			outLegs[i] = l
		} else {
			outLegs = append(outLegs, l)
		}
	}
	out := slices.Clone(h.Segments)
	taken := make([]bool, len(out))
	for _, s := range segments {
		i := slices.IndexFunc(out[:len(taken)], s.same)
		for i >= 0 && taken[i] {
			next := slices.IndexFunc(out[i+1:len(taken)], s.same)
			if next < 0 {
				i = -1
				break
			}
			i += 1 + next
		}
		if i >= 0 {
			out[i], taken[i] = s, true
		} else {
			out = append(out, s)
		}
	}
	return outLegs, out
}

// same reports whether a segment is the one the journal has as o: the database
// keeps milliseconds, and a step of a call flow gets its recording as it ends.
func (s Segment) same(o Segment) bool {
	switch {
	case s.Kind != o.Kind, s.RecordingID != o.RecordingID && (o.RecordingID != "" || s.Kind == "recording"):
		return false
	case s.Kind == "recording" && s.RecordingID != "":
		return true
	}
	return s.StartedAt.UnixMilli() == o.StartedAt.UnixMilli() && s.ExtensionID == o.ExtensionID && s.Target == o.Target
}

// JournalHistories is a JournalReader that gives back every call at once that
// was up when the server before stopped. The engine asks it before it takes the
// calls over, so none of them waits for the database (#2922).
type JournalHistories interface {
	OpenHistories(ctx context.Context) (map[string]CallHistory, error)
}

// adoptSnapshot is what a fresh engine needs to take a call over. Its size
// does not grow with the call.
type adoptSnapshot struct {
	V      int    `json:"v"`
	Call   string `json:"call"`
	State  string `json:"state"`
	Bridge string `json:"bridge,omitempty"`
	// Head is the call record without its legs and segments.
	Head    adoptRecord `json:"head"`
	Seg     int         `json:"seg"`
	OpenSeg *Segment    `json:"open_seg,omitempty"`
	// Seq and Holds are the call's counters of channel, playback and
	// holding bridge ids, so new ones do not take a name in use.
	Seq    int        `json:"seq"`
	Holds  int        `json:"holds"`
	Legs   []adoptLeg `json:"legs"`
	Callee string     `json:"callee,omitempty"`
	// Holder is the channel of the party who holds a talking call through
	// the API, out of its bridge; MOH says the bridge plays music on hold
	// (that hold, or a blind transfer whose target rings).
	Holder string `json:"holder,omitempty"`
	MOH    bool   `json:"moh,omitempty"`
	// Plain: the call rings through the engine's own ringer, not the
	// destination's (a parked call that comes back, the ring-back after a
	// blind transfer), and is rebuilt so. RingBack is the extension a blind
	// transfer rings again when its target does not answer; Shown is who
	// the transferred party shows as on phones dialled later.
	Plain    bool   `json:"plain,omitempty"`
	RingBack string `json:"ring_back,omitempty"`
	// Rebounds are the extensions the call goes back to when nobody takes
	// it where an exception sent it (AddRebound).
	Rebounds  []rebound       `json:"rebounds,omitempty"`
	Shown     *asterisk.Party `json:"shown,omitempty"`
	LineNames lineNames       `json:"line_names,omitzero"`
	Flags     adoptFlags      `json:"flags"`
	Limit     time.Duration   `json:"limit,omitempty"`
	LimitEnds time.Time       `json:"limit_ends,omitzero"`
	// Dest is where a ringing call goes, and RingEnds when its ring time
	// runs out: a call nobody answered goes on as it would have (to
	// voicemail).
	Dest *Destination `json:"dest,omitempty"`
	// Rings is whose devices ring, when a rule sent the call on from Dest.
	Rings    *Ref      `json:"rings,omitempty"`
	RingEnds time.Time `json:"ring_ends,omitzero"`
	// OffSlot is the parking slot a ringing call came from.
	OffSlot *parkRings `json:"off_slot,omitempty"`
	// App names the application of an AppTakeover call and AppState what
	// it needs to go on; HoldBridge is the holding bridge the caller waits
	// in, CallState the call's state.
	App        *Ref            `json:"app,omitempty"`
	AppState   json.RawMessage `json:"app_state,omitempty"`
	HoldBridge string          `json:"hold_bridge,omitempty"`
	CallState  CallState       `json:"call_state,omitempty"`
	// Tones is the call's ringingTone: the caller hears the ringing tone
	// inside the call (a menu answered it), so it stops when the ringing
	// does.
	Tones     bool      `json:"tones,omitempty"`
	EmergFrom time.Time `json:"emergency_from,omitzero"`
	// Bridges are other bridges the legs are in, such as a conference
	// room's: a takeover that waits keeps them from the orphan clean-up.
	Bridges []string `json:"bridges,omitempty"`
	// Comps is what the companions that go on across a restart need
	// (CompanionTakeover), by name.
	Comps map[string]json.RawMessage `json:"comps,omitempty"`
	// Recording and Asked are the call's ValueRecording and
	// ValueRecordingAsked: what the caller said about recording in a call
	// flow, and whom a yes covers. They hold after a takeover in every
	// state, so a "no" keeps every later recording off.
	Recording string   `json:"recording,omitempty"`
	Asked     []string `json:"asked,omitempty"`
	// Dial is where a ringing emergency call is in its route (#2358), and where one
	// goes on that talks on a line with HangupAt (unsureLine). An older server
	// reads it in a ringing call only.
	Dial *adoptDial `json:"dial,omitempty"`
	// paired: made from emergency marks without a snapshot (pairEmergency).
	paired bool
	// cut: its line went after they had talked (afterLineCut).
	cut bool
	// untold: paired, for Asterisk did not tell the call's state.
	untold bool
	// unsaved: paired, for nothing was saved of the call, and its caller was never
	// connected (neverSaved).
	unsaved bool
	// callerRings: paired, and nobody was connected to the caller: Asterisk said that
	// they are not up, or their mark that they wait (CallerVar).
	callerRings bool
}

// adoptDial is where a ringing emergency call's dial is in its route: the
// lines whose hops it started (the ringing hop's line last), whether the
// ringing hop is the line's second server, the line's other server still
// to try ("first", "second" or ""), and when the hop's time runs out.
type adoptDial struct {
	// EmergencyDial: the emergency dial itself wrote the place, the only
	// one that does (a dial to an outside number on an emergency call
	// writes none).
	EmergencyDial bool      `json:"emergency_dial"`
	Reached       []string  `json:"reached"`
	Second        bool      `json:"second,omitempty"`
	Other         string    `json:"other,omitempty"`
	Ends          time.Time `json:"ends,omitzero"`
	// Extension, Device and Number are whom the route was built for and
	// the emergency number, so the fresh engine builds the same route.
	Extension string `json:"extension,omitempty"`
	Device    string `json:"device,omitempty"`
	Number    string `json:"number,omitempty"`
	// Left are the hops the dial left at the ring time, and those Asterisk
	// refused to dial (adoptHop.Refused), Again those of
	// the round over them still to dial, and Pass the rounds after the
	// first (#2264). A snapshot from before has none.
	Left  []adoptHop `json:"left,omitempty"`
	Again []adoptHop `json:"again,omitempty"`
	Pass  int        `json:"pass,omitempty"`
	// Location says that the ringing hop carries the caller's location (#2696).
	Location bool `json:"location,omitempty"`
	// TimeLeft is for how many seconds more the call goes from line to line
	// (OutboundDial.overdue), in steps of timeLeftEvery, and not until when: the next server
	// may have another clock. An older server ignores it, and a snapshot from before has
	// none: that time is new then.
	TimeLeft *int `json:"time_left,omitempty"`
	// Addressed are the hops that had their try by address.
	Addressed []adoptHop `json:"addressed,omitempty"`
}

// adoptHop is a hop of an emergency call's route: a line, at its second
// server or its first.
type adoptHop struct {
	Line   string `json:"line"`
	Second bool   `json:"second,omitempty"`
	// NoLocation says the call comes back to the line without the caller's
	// location (#2696).
	NoLocation bool `json:"no_location,omitempty"`
	// Refused says that Asterisk refused to dial the hop: it is checked before
	// the call goes back to it (#3224). An older server just goes back to it.
	Refused bool `json:"refused,omitempty"`
	// Waited says that the hop has its turn with its whole ring time to come, after the
	// short first round (#3262): it said nothing there, or with Refused was not dialled
	// at all. An older server just goes back to it, or checks it first.
	Waited bool `json:"waited,omitempty"`
}

// CompanionTakeover is an optional part of a Companion whose work goes on
// across a server restart (#2016): the recorder's running recording.
type CompanionTakeover interface {
	// TakeoverSnapshot returns what the same companion of a fresh engine
	// needs to go on. It runs with every save of a talking call a
	// snapshot is kept of, so it must not grow with the call. ok false
	// leaves it out: the fresh engine's companion starts anew.
	TakeoverSnapshot(c *Call) (state json.RawMessage, ok bool)
	// Resume takes the state over in a fresh engine that adopted the
	// call, before the companion's first Changed. It claims the media
	// that runs on in Asterisk with AdoptRecordingFor and AdoptSnoopFor.
	Resume(c *Call, state json.RawMessage)
}

// AdoptRecordingFor claims a recording that runs on in Asterisk for a
// companion of an adopted call (CompanionTakeover.Resume): its events go
// to the companion as those of RecordFor do.
func (c *Call) AdoptRecordingFor(comp Companion, name string) {
	c.e.media[recordingKey(name)] = &mediaRef{call: c, comp: comp}
}

// AdoptSnoopFor claims a snoop channel a companion of an adopted call made
// before the restart, as SnoopFor does for a new one. It reports false
// when the channel is gone; only Resume may call it.
func (c *Call) AdoptSnoopFor(comp Companion, id asterisk.ChannelID) bool {
	if c.adoptChannels == nil || !slices.Contains(c.adoptChannels, id) {
		return false
	}
	c.e.snoops[id] = &snoopRef{call: c, comp: comp}
	return true
}

// adoptRecord is the call record in Go's plain JSON form: CallRecord's
// own MarshalJSON writes the API's form, which does not read back.
type adoptRecord CallRecord

type adoptFlags struct {
	Personal    bool   `json:"personal,omitempty"`
	HandedOn    bool   `json:"handed_on,omitempty"`
	HelpLine    bool   `json:"help_line,omitempty"`
	FromBlocked bool   `json:"from_blocked,omitempty"`
	NameShown   bool   `json:"name_shown,omitempty"`
	CallerFor   string `json:"caller_for,omitempty"`
	ShownNumber string `json:"shown_number,omitempty"`
	// CallBack is what a server before adoptLeg.CallBack wrote: the
	// caller may be the emergency service calling back.
	CallBack bool `json:"call_back,omitempty"`
	Steered  bool `json:"steered,omitempty"`
	// CalledBackAt and CalledFor are Call.calledBackAt and Call.calledFor:
	// whom a call back of the emergency service rings, and for which
	// extension (#2900).
	CalledBackAt map[string]string `json:"called_back_at,omitempty"`
	CalledFor    map[string]string `json:"called_for,omitempty"`
}

type adoptLeg struct {
	Channel   string  `json:"channel"`
	Role      LegRole `json:"role"`
	Index     int     `json:"index"`
	DeviceID  string  `json:"device,omitempty"`
	Extension string  `json:"extension,omitempty"` // whose device it was: a shared phone may be someone else's by now
	Trunk     string  `json:"trunk,omitempty"`
	Number    string  `json:"number,omitempty"`
	E164      string  `json:"e164,omitempty"`
	// Joined: the call started with another leg (Leg.joined)
	Joined    bool `json:"joined,omitempty"`
	Anonymous bool `json:"anonymous,omitempty"`
	Exposed   bool `json:"exposed,omitempty"` // Call.hide
	Emergency bool `json:"emergency,omitempty"`
	CallBack  bool `json:"call_back,omitempty"`
	// Placed: a phone the server rang that was in no bridge yet (Leg.placed)
	Placed    bool           `json:"placed,omitempty"`
	OnTrunk   bool           `json:"on_trunk,omitempty"`
	CameOn    string         `json:"came_on,omitempty"`
	TrunkDept string         `json:"trunk_dept,omitempty"`
	Seat      string         `json:"seat,omitempty"`
	Held      bool           `json:"held,omitempty"`
	State     LegState       `json:"state"`
	Result    LegResult      `json:"result,omitempty"`
	Cause     asterisk.Cause `json:"cause,omitempty"`
	Started   time.Time      `json:"started"`
	Ringing   time.Time      `json:"ringing,omitzero"`
	Answered  time.Time      `json:"answered,omitzero"`
	Outside   *legOutside    `json:"outside,omitempty"`
	// Waits: the leg has no channel yet, its dial waits for an app (kept.go)
	Waits bool `json:"waits,omitempty"`
	// HangupAt: a hang-up of an emergency call's line is out, and Asterisk has not
	// answered it. For hangupReadFor from then on it may carry it out, after the
	// line's answer too (Leg.hangupAt).
	HangupAt time.Time `json:"hangup_at,omitzero"`
}

// adoptable says whether the call is in the one shape a fresh engine
// takes over while it talks: answered, two parties up in the call's own
// bridge, nothing else going on.
func (c *Call) adoptable() bool {
	if c.ended || c.state != CallTalking || len(c.parties) != 2 || !c.bridgeAlive || c.holdBridgeAlive || c.leavingHold != "" {
		return false
	}
	if _, talk := c.app.(*Talk); !talk {
		return false
	}
	for _, l := range c.parties {
		if l.Gone || l.State != LegUp || l.bargeInto != "" || l.heldBack || l.expectLeave {
			return false
		}
		// The party who holds the call through the API is out of the
		// bridge, which plays music to the other (Engine.Hold)
		if l == c.holder {
			if l.bridge != "" {
				return false
			}
			continue
		}
		if l.bridge != c.bridge {
			return false
		}
	}
	return true
}

// snapshotLegs returns the legs a snapshot holds and its state, nil when
// the call is in no shape a fresh engine takes over: a talking call of two
// parties, or an emergency call that rings on its lines.
func (c *Call) snapshotLegs() ([]*Leg, string) {
	if c.adoptable() {
		return c.parties, adoptTalking
	}
	if c.ended || c.caller == nil || c.caller.Gone {
		return nil, ""
	}
	legs := []*Leg{c.caller}
	if t, ok := c.app.(AppTakeover); ok && !c.rec.Emergency {
		_, _, others, ok := t.TakeoverSnapshot()
		if !ok {
			return nil, ""
		}
		for _, l := range others {
			if !l.Gone {
				legs = append(legs, l)
			}
		}
		return legs, adoptApp
	}
	if c.state == CallTalking {
		return nil, ""
	}
	if r, ok := c.app.(RingTakeover); ok && !c.rec.Emergency {
		// A call that rings an extension's devices, as it came or after a
		// menu or a flow (#2016)
		ringing, _, ok := r.RingingLegs()
		if !ok || c.state != CallRinging || c.precall {
			return nil, ""
		}
		for _, l := range ringing {
			if !l.Gone {
				legs = append(legs, l)
			}
		}
	} else if c.rec.Emergency {
		for _, l := range c.legs {
			if l != c.caller && !l.Gone && l.Role == RoleCallee {
				legs = append(legs, l)
			}
		}
	}
	o, ok := c.app.(*OutboundDial)
	if ok && o.emergency {
		// The dial's place is that of the first line leg
		if i := slices.Index(legs, o.leg); i > 1 {
			legs = slices.Insert(slices.Delete(legs, i, i+1), 1, o.leg)
		}
	}
	if len(legs) < 2 && !(ok && o.emergency) {
		// Without a line leg only an emergency dial, which has a line still to
		// try then: a fresh engine finds it in the dial's place
		return nil, ""
	}
	return legs, adoptRinging
}

// keepForAdoption writes the call's snapshot on its live channels when it
// changed since the last write. It runs with every save. A write that
// fails clears the snapshot on every channel, so a fresh engine never
// adopts an old one, and the next save tries again.
func (c *Call) keepForAdoption() {
	if c.connecting() {
		// The last one says that the call rings, which takes it over
		if c.adopted && c.adoptOn == nil {
			for _, l := range c.legs {
				c.adoptOn = append(c.adoptOn, l.Channel)
			}
		}
		if c.adoptWritten == "" && c.adoptRang != "" {
			// Asterisk did not take it (snapStore.failed)
			c.adoptWritten = c.adoptRang
			for _, id := range c.adoptOn {
				c.e.snaps.put(c, id, c.adoptRang)
			}
			c.e.snaps.next()
		}
		return
	}
	legs, state := c.snapshotLegs()
	if legs == nil {
		// The call left the state its last snapshot describes (a parked
		// call that comes back, a talking call put on hold): a fresh
		// engine must not take it over as it was
		c.clearSnapshot()
		return
	}
	if state == adoptRinging {
		c.markCaller(callerWaits)
	}
	head := c.rec.clone()
	c.scrubHelpLine(&head)
	head.Legs, head.Segments = nil, nil
	s := adoptSnapshot{
		V: adoptVersion, Call: c.ID, State: state, Head: adoptRecord(head), Seg: c.segment, Seq: c.seq, Holds: c.holds,
		Flags: adoptFlags{Personal: c.personal, HandedOn: c.handedOn, HelpLine: c.helpLine, FromBlocked: c.fromBlocked, NameShown: c.nameShown,
			CallerFor: c.callerFor, ShownNumber: c.shownNumber, Steered: c.steered,
			CalledBackAt: c.calledBackAt, CalledFor: c.calledFor},
		Limit: c.limitFor, LimitEnds: c.limitEnds, EmergFrom: c.emergencyFrom,
		Recording: c.StringValue(ValueRecording), LineNames: c.lineNames,
	}
	s.Asked, _ = c.Value(ValueRecordingAsked).([]string)
	if state != adoptTalking {
		s.Rebounds = c.rebounds
	}
	if c.bridgeAlive {
		s.Bridge = string(c.bridge)
	}
	s.MOH, s.Tones = c.bridgeMOH, c.ringingTone
	if c.segment >= 0 && c.segment < len(c.rec.Segments) {
		seg := c.rec.Segments[c.segment]
		s.OpenSeg = &seg
	}
	if t, ok := c.app.(AppTakeover); ok && state == adoptApp {
		ref, st, _, _ := t.TakeoverSnapshot()
		s.App, s.AppState, s.CallState = &ref, st, c.state
		if c.holdBridgeAlive {
			s.HoldBridge = string(c.holdBridge)
		}
	}
	dial, _ := c.app.(*OutboundDial)
	if dial != nil && dial.emergency && state == adoptRinging {
		s.Dial = dial.place(c)
	} else if u := c.unsure; u != nil && !u.untold && state == adoptTalking {
		// Of an untold one nobody knows that a hang-up is out: only this server,
		// which sees the line go, goes on without it
		s.Dial = u.where(c)
	}
	if r, ok := c.app.(RingTakeover); ok && state == adoptRinging {
		_, ends, _ := r.RingingLegs()
		dest := c.dest
		s.Dest, s.RingEnds = &dest, ends
		s.OffSlot = c.slotSnapshot()
		if f, ok := r.(RingsFor); ok {
			ref := f.RingsFor()
			s.Rings = &ref
		}
		_, s.Plain = r.(*RingExtension)
		if c.afterGiveUp != nil {
			s.RingBack = c.ringBackTo
		}
		s.Shown = c.shown
	}
	if state == adoptTalking {
		for _, comp := range c.companions {
			if t, ok := comp.(CompanionTakeover); ok {
				if st, ok := t.TakeoverSnapshot(c); ok {
					if s.Comps == nil {
						s.Comps = map[string]json.RawMessage{}
					}
					s.Comps[comp.Name()] = st
				}
			}
		}
	}
	for _, l := range legs {
		if l.bridge != "" && l.bridge != c.bridge && l.bridge != c.holdBridge && !slices.Contains(s.Bridges, string(l.bridge)) {
			s.Bridges = append(s.Bridges, string(l.bridge))
		}
		legState := l.State
		if s.Dial != nil && state == adoptRinging && l != c.caller && legState == LegUp {
			// It answered while it was left: it is the ringing hop still, and
			// whoever takes the call over sees in Asterisk that it is up
			legState = LegRinging
		}
		var hangupAt time.Time
		if s.Dial != nil && (l.hangupLost || dial.hangsUp(l)) {
			hangupAt = l.hangupAt
		}
		s.Legs = append(s.Legs, adoptLeg{
			Channel: string(l.Channel), Role: l.Role, Index: l.index, DeviceID: l.Device.ID, Extension: l.Device.ExtensionID, Trunk: l.Trunk,
			Number: l.Number, E164: l.e164, Joined: !c.startedBy(l), Anonymous: l.anonymous, Exposed: l.exposed, Emergency: l.emergency, CallBack: l.calledBack, Placed: l.placed, OnTrunk: l.onTrunk, CameOn: l.cameOn,
			TrunkDept: l.trunkDept, Seat: l.seat, Held: l.held, State: legState, Result: l.Result, Cause: l.Cause,
			Started: l.StartedAt, Ringing: l.RingingAt, Answered: l.AnsweredAt, Outside: l.outside,
			Waits: l.unmade && c.waitsForApp(l.Device.ID), HangupAt: hangupAt,
		})
		if t, ok := c.app.(*Talk); ok && t.Callee == l {
			s.Callee = string(l.Channel)
		}
		if l == c.holder && state == adoptTalking {
			s.Holder = string(l.Channel)
		}
	}
	if state == adoptTalking && s.Callee == "" {
		// Whoever the call was connected to left a call of three
		callee := legs[1]
		if callee == c.caller {
			callee = legs[0]
		}
		s.Callee = string(callee.Channel)
	}
	b, err := json.Marshal(s)
	if err != nil {
		c.Logger().Warn("could not make the adoption snapshot", "err", err)
		return
	}
	c.adoptRang = ""
	if state == adoptRinging {
		c.adoptRang = string(b)
	}
	if string(b) == c.adoptWritten {
		return
	}
	c.adoptWritten = string(b)
	old := c.adoptOn
	c.adoptOn = make([]asterisk.ChannelID, 0, len(legs))
	for _, l := range legs {
		c.adoptOn = append(c.adoptOn, l.Channel)
	}
	// A channel the last snapshot named and this one does not loses it
	for _, id := range old {
		if !slices.Contains(c.adoptOn, id) {
			c.e.snaps.put(c, id, "")
		}
	}
	for _, id := range c.adoptOn {
		c.e.snaps.put(c, id, string(b))
	}
	c.e.snaps.next()
}

// clearSnapshot takes the last snapshot off the channels it was written
// for, also those that are gone: a global variable outlives its channel.
func (c *Call) clearSnapshot() {
	c.adoptRang = ""
	if len(c.adoptOn) == 0 {
		c.adoptWritten = ""
		return
	}
	c.adoptWritten = ""
	for _, id := range c.adoptOn {
		c.e.snaps.put(c, id, "")
	}
	c.adoptOn = nil
	c.e.snaps.next()
}

// markCaller writes CallerVar for a caller who is up while the call rings, or who had it
// as somebody has them now. It goes out beside the loop, and again until Asterisk
// answers: no call waits for it.
func (c *Call) markCaller(mark string) {
	l := c.caller
	if l == nil || !c.rec.Emergency || l.State != LegUp || l.Gone || l.mark == mark {
		return
	}
	l.mark = mark
	var ask func()
	ask = func() {
		if l.mark != mark || l.Gone || c.ended {
			return
		}
		c.e.beside(func(ctx context.Context, p asterisk.Port) error {
			return p.SetVariable(ctx, l.Channel, CallerVar, mark)
		}, func(err error) {
			if unanswered(err) {
				c.e.after(dialAgainWait, ask)
			}
		})
	}
	ask()
}

// callerMark reads CallerVar, "" when it is not there or Asterisk does not tell.
func (e *Engine) callerMark(id asterisk.ChannelID) string {
	ctx, cancel := e.command()
	defer cancel()
	v, err := e.port.Variable(ctx, id, CallerVar)
	if err != nil {
		return ""
	}
	return v
}

// wasConnected reports whether the caller of a ringing emergency call was connected
// since its state was saved, when they were as before says. The line that had them is
// gone: the emergency service hung up.
func (e *Engine) wasConnected(caller *Leg, before LegState) bool {
	if caller.State != LegUp || caller.unread {
		return false
	}
	switch e.callerMark(caller.Channel) {
	case callerWaits:
		return false
	case callerConnected:
		return true
	}
	return before != LegUp
}

// emergencyMark is a leg's EmergencyVar value.
func emergencyMark(callID string, role LegRole) string { return callID + ":" + string(role) }

// markEmergency puts EmergencyVar on the call's channels, so no orphan
// clean-up ends them (rule of #2016). Legs dialled later carry it from
// their originate.
func (c *Call) markEmergency() {
	for _, l := range c.legs {
		if !l.Gone {
			id, mark := l.Channel, emergencyMark(c.ID, l.Role)
			_ = c.Do("mark an emergency channel", func(ctx context.Context, p asterisk.Port) error {
				return p.SetVariable(ctx, id, EmergencyVar, mark)
			})
			c.lineStays(l)
		}
	}
}

// lineStays keeps Asterisk from ending a leg's call for silence, when the leg
// is on a line (#2959).
func (c *Call) lineStays(l *Leg) {
	if l.Trunk == "" || l.Gone {
		return
	}
	_ = c.Do("keep a line's silent call", func(ctx context.Context, p asterisk.Port) error {
		return p.SetVariable(ctx, l.Channel, astconf.LineStaysVar, "1")
	})
}

// emergencyMarkOf reads a channel's EmergencyVar: the call id and the role,
// ok false for a channel without one. A channel it cannot ask about counts
// as marked with no call: an orphan clean-up that is not sure leaves it.
func (e *Engine) emergencyMarkOf(id asterisk.ChannelID) (callID string, role LegRole, ok bool) {
	return e.emergencyMarkWithin(e.command, id)
}

// emergencyMarkWithin is emergencyMarkOf with the time each question gets: command in
// the loop, besideLoop beside it.
func (e *Engine) emergencyMarkWithin(within questionTime, id asterisk.ChannelID) (callID string, role LegRole, ok bool) {
	ctx, cancel := within()
	v, err := e.port.Variable(ctx, id, EmergencyVar)
	cancel()
	switch {
	case errors.Is(err, asterisk.ErrNotFound):
		return "", "", false
	case err != nil:
		return "", "", true
	case v == "":
		return "", "", false
	}
	call, r, _ := strings.Cut(v, ":")
	return call, LegRole(r), true
}

// isEmergencyChannel reports whether a channel carries EmergencyVar.
func (e *Engine) isEmergencyChannel(id asterisk.ChannelID) bool {
	_, _, ok := e.emergencyMarkOf(id)
	return ok
}

// adopt takes over the calls a former engine left in Asterisk. It runs at the
// engine's first connect, before the orphan clean-up, and again for what is
// left once Asterisk answered the doubts in about. It reports false when
// Asterisk did not say what is there: then nothing was done, and those doubts
// stand. While the other channels may be another client's (theirs), only what
// the doubts are about is taken over.
func (e *Engine) adopt(about ...*doubt) bool {
	e.silences = new(int)
	defer func() { e.silences = nil }()
	ctx, cancel := e.command()
	app, err := e.port.Application(ctx)
	cancel()
	if err != nil {
		e.log.Warn("could not list the application's channels to adopt calls", "err", err)
		return false
	}
	kept := map[string]adoptSnapshot{} // the snapshots that were read before
	for _, d := range about {
		if d.known != nil {
			kept[d.call] = *d.known
		}
		e.settle(d)
	}
	e.snaps.begin()
	var found []adoptSnapshot
	seen := map[string]bool{}
	var unread []asterisk.ChannelID // channels whose snapshot Asterisk did not tell
	snapshotOf := func(id asterisk.ChannelID) {
		v, err := e.snaps.read(id)
		if err != nil {
			unread = append(unread, id)
			return
		}
		if v == "" {
			return
		}
		var s adoptSnapshot
		if json.Unmarshal([]byte(v), &s) != nil || s.V != adoptVersion || seen[s.Call] {
			return
		}
		// A snapshot counts only for a channel it names
		if !slices.ContainsFunc(s.Legs, func(l adoptLeg) bool { return asterisk.ChannelID(l.Channel) == id }) {
			return
		}
		seen[s.Call] = true
		found = append(found, s)
	}
	// The emergency calls' channels first (rule of #2016): their marks are
	// channel variables, read per channel; only then the other snapshots
	// and the index
	marked := map[string][]asterisk.ChannelID{}
	var markedAll, others []asterisk.ChannelID
	callOf, roleOf := map[asterisk.ChannelID]string{}, map[asterisk.ChannelID]LegRole{}
	for _, id := range app.Channels {
		if !e.unknownChannel(id) {
			continue
		}
		call, role, ok := e.emergencyMarkOf(id)
		if !ok {
			others = append(others, id)
			continue
		}
		markedAll = append(markedAll, id)
		if call != "" {
			marked[call] = append(marked[call], id)
			callOf[id], roleOf[id] = call, role
		}
	}
	if e.theirs {
		asked, calls := map[asterisk.ChannelID]bool{}, map[string]bool{}
		for _, d := range about {
			calls[d.call] = true
			for _, id := range d.chans {
				asked[id], calls[callOf[id]] = true, true
			}
		}
		delete(calls, "")
		others = slices.DeleteFunc(others, func(id asterisk.ChannelID) bool { return !asked[id] })
		markedAll = slices.DeleteFunc(markedAll, func(id asterisk.ChannelID) bool { return !asked[id] && !calls[callOf[id]] })
		maps.DeleteFunc(marked, func(call string, _ []asterisk.ChannelID) bool { return !calls[call] })
	}
	for _, id := range markedAll {
		snapshotOf(id)
	}
	for call, s := range kept {
		// Known still, when Asterisk does not tell it once more: without it the
		// call would lose its other lines, or its caller
		if !seen[call] && slices.ContainsFunc(s.channels(), func(id asterisk.ChannelID) bool { return slices.Contains(unread, id) }) {
			seen[call] = true
			found = append(found, s)
		}
	}
	// Emergency calls first (rule of #2016), then by start.
	slices.SortStableFunc(found, func(a, b adoptSnapshot) int {
		switch {
		case a.Head.Emergency && !b.Head.Emergency:
			return -1
		case !a.Head.Emergency && b.Head.Emergency:
			return 1
		}
		return a.Head.StartedAt.Compare(b.Head.StartedAt)
	})
	// Every emergency call is taken over, or handed to the clean-up of
	// unpaired ones, before any other call (rule P163): the takeovers of
	// other calls ring agents and devices.
	rest := found[:0:0]
	snapOf, inDoubt := map[string]adoptSnapshot{}, map[string]bool{}
	takeEmergency := func(s adoptSnapshot) {
		if e.lineCut(s, app) {
			s = s.afterLineCut()
		}
		snapOf[s.Call] = s
		why := e.adoptCall(s, app)
		if why == whyLineLeft {
			// It went since Asterisk was asked what is there. Nothing is dialled
			// beside it
			line, without := asterisk.ChannelID(s.Legs[s.unsureLeg()].Channel), app
			e.beside(func(ctx context.Context, p asterisk.Port) error { return p.Hangup(ctx, line, asterisk.CauseNormal) }, func(error) {})
			without.Channels = slices.DeleteFunc(slices.Clone(app.Channels), func(id asterisk.ChannelID) bool { return id == line })
			s = s.afterLineCut()
			snapOf[s.Call] = s
			why = e.adoptCall(s, without)
		}
		if why == whyNoAnswer && s.bridgeOptional() && e.waited(s.Call) {
			// Only its bridge stays untold: both parties are there
			if p, ok, silent := e.pairEmergency(s.Call, marked[s.Call], roleOf, app); ok && !silent {
				if why = e.adoptCall(p, app); why == "" {
					e.calls[s.Call].lineUnsure(s)
				}
			}
		}
		switch why {
		case "":
		case whyNoAnswer:
			// It goes on as it is until Asterisk answers: never ended below
			inDoubt[s.Call] = true
			e.doubtEmergency(s, true, marked[s.Call])
		default:
			e.log.Warn("could not adopt a call that was up at the start", "call", s.Call, "why", why, "emergency", true)
		}
	}
	for _, s := range found {
		if !s.Head.Emergency {
			rest = append(rest, s)
			continue
		}
		takeEmergency(s)
	}
	// Emergency calls without a snapshot that could be taken: pair the
	// marked channels of one call. That loses the call's other lines, so a
	// snapshot Asterisk said nothing about is waited for first, unless a line
	// answered already: then the caller is connected at once.
	for call, ids := range marked {
		if _, done := e.calls[call]; done || inDoubt[call] {
			continue
		}
		s, ok, silent := e.pairEmergency(call, ids, roleOf, app)
		known, has := snapOf[call]
		untold := !has && slices.ContainsFunc(ids, func(id asterisk.ChannelID) bool { return slices.Contains(unread, id) })
		if ok && (!untold || e.waited(call) || slices.ContainsFunc(s.Legs[1:], func(l adoptLeg) bool { return l.State == LegUp })) {
			s.untold, s.unsaved = untold, !has && !untold && s.neverSaved()
			if s.unsaved && s.Legs[1].Trunk != "" && !slices.ContainsFunc(s.Legs[1:], func(l adoptLeg) bool { return l.State != LegNew }) {
				// Its server stopped as it dialled the first line, maybe before Asterisk
				// was asked to: the call goes on as a dial, which leaves a line that
				// says nothing (#3216)
				s.paired, s.Dial = false, &adoptDial{EmergencyDial: true}
			}
			switch why := e.adoptCall(s, app); why {
			case "":
			case whyNoAnswer:
				e.doubtEmergency(s, false, ids)
			default:
				e.log.Warn("could not take over an emergency call that was up at the start", "call", call, "why", why)
			}
			continue
		}
		// Its line may be the channel whose mark Asterisk did not tell
		silent = silent || slices.ContainsFunc(markedAll, func(id asterisk.ChannelID) bool { return callOf[id] == "" })
		if !ok && !has && !untold && (!silent || e.waited(call)) && len(ids) == 1 && len(s.Legs) == 1 && s.neverSaved() && !e.theirs {
			// Its line is gone, or was never dialled: the route begins
			s.paired, s.Dial = false, &adoptDial{EmergencyDial: true}
			if why := e.adoptCall(s, app); why == "" {
				continue
			}
		}
		// A caller without a line may have lines to try yet, which only the
		// snapshot tells: that nobody could read it is no reason to end the call
		waits := adoptSnapshot{Call: call}
		if len(ids) == 1 && untold && roleOf[ids[0]] == RoleCaller {
			waits.Legs = []adoptLeg{{Channel: string(ids[0]), Role: RoleCaller}}
		}
		if len(waits.Legs) > 0 || (silent || untold) && !e.waited(call) && !(has && known.left(app)) {
			e.doubtEmergency(waits, false, ids)
		}
	}
	var unpaired []unpairedChannel
	for _, id := range markedAll {
		if e.unknownChannel(id) && !e.unmarked[id] {
			if callOf[id] == "" {
				if e.unmarked == nil {
					e.unmarked = map[asterisk.ChannelID]bool{}
				}
				e.unmarked[id] = true
			}
			u := unpairedChannel{id: id, found: e.connects}
			if bridge := asterisk.BridgeID(callOf[id]); bridge != "" && slices.Contains(app.Bridges, bridge) {
				u.bridge = bridge
			}
			unpaired = append(unpaired, u)
		}
	}
	if e.pairFor != e.connects {
		e.pairFor, e.pairUntil = e.connects, e.now().Add(emergencyPairWait)
	}
	if len(unpaired) > 0 {
		e.after(max(0, e.pairUntil.Sub(e.now())), func() { e.endUnpaired(unpaired) })
	}
	// Then the other calls: the index (the snapshots of channels that ended
	// while no engine ran go), and their snapshots
	e.snaps.loadShards(app.Channels)
	var later []adoptSnapshot
	from := len(found)
	for _, id := range others {
		n, silent := len(found), len(unread)
		snapshotOf(id)
		// Without a call to the emergency service that may be this caller's
		if len(found) == n && len(unread) == silent && len(unpaired) == 0 && len(e.doubts) == 0 && !e.theirs {
			e.enterAgain(id)
		}
	}
	later = append(later, found[from:]...)
	slices.SortStableFunc(later, func(a, b adoptSnapshot) int { return a.Head.StartedAt.Compare(b.Head.StartedAt) })
	for _, s := range later {
		if s.Head.Emergency {
			// A snapshot of an emergency call found on an unmarked channel
			takeEmergency(s)
			continue
		}
		rest = append(rest, s)
	}
	silent := 0
	for _, s := range rest {
		if s.State == adoptApp && s.App != nil && e.dests != nil && e.dests.waits(s.App.Kind) {
			e.hold(s, false)
			continue
		}
		why := whyNoAnswer
		if silent < silentMax {
			why = e.adoptCall(s, app)
		}
		switch {
		case why == whyNoAnswer:
			silent++
			e.doubtCall(s)
		case why == whyNotReady:
			e.hold(s, true)
		case why != "":
			e.log.Warn("could not adopt a call that was up at the start", "call", s.Call, "why", why, "emergency", false)
		}
	}
	// One that is or may be an emergency call's is left to the pairing
	unread = slices.DeleteFunc(unread, func(id asterisk.ChannelID) bool { return slices.Contains(markedAll, id) || !e.unknownChannel(id) })
	if len(unread) > 0 {
		e.log.Warn("Asterisk did not say which calls some channels belong to that were up at the start; it is asked again", "channels", len(unread))
		e.doubt(&doubt{chans: unread, ask: func(ctx context.Context, p asterisk.Port) error {
			_, err := p.GlobalVariable(ctx, SnapshotVar(unread[0]))
			return err
		}})
	}
	maps.DeleteFunc(e.answeredHeld, func(id asterisk.ChannelID, _ bool) bool { return !e.heldChans[id] && !e.unmarked[id] })
	maps.DeleteFunc(e.waits, func(call string, _ time.Time) bool { return e.doubtOf(call) == nil })
	// What no call took over loses its snapshot
	if !e.theirs {
		e.snaps.sweep()
	}
	if len(e.held) > 0 && e.heldTimer == nil {
		e.heldTimer = e.after(adoptHoldMax, func() {
			e.heldTimer = nil
			e.adoptHeld(true, false)
		})
	}
	return true
}

// enterAgain has a caller nobody marked or saved anything of enter once more when they
// dialled an emergency number: their server stopped before it had marked the call, and it
// marks the caller before it dials, so nobody dialled for them (#3216). Any other call the
// orphan clean-up ends. It asks beside the loop.
func (e *Engine) enterAgain(id asterisk.ChannelID) {
	var ch asterisk.Channel
	e.beside(func(ctx context.Context, p asterisk.Port) (err error) {
		ch, err = p.Channel(ctx, id)
		return err
	}, func(err error) {
		resource, device := strings.CutPrefix(ch.Endpoint(), "PJSIP/"+EndpointPrefix)
		if err != nil || !device || ch.State != asterisk.StateRing || !e.unknownChannel(id) || e.isLeaving() {
			return
		}
		ctx, cancel := e.command()
		defer cancel()
		resource = EndpointPrefix + resource
		dev, err := e.cfg.Directory.DeviceByResource(ctx, resource)
		caller := dev.ExtensionID
		if errors.Is(err, ErrUnknown) {
			dev, caller, _ = e.emergencyOnly(resource)
		}
		from, _ := e.cfg.Directory.Extension(ctx, caller)
		if !e.emergencyNumber(ctx, ch.Dialplan.Extension, from.DepartmentID, dev) {
			return
		}
		e.log.Warn("placing an emergency call that came in as the server before stopped", "channel", id)
		e.newCall(asterisk.StasisStart{At: asterisk.At{At: e.now()}, Channel: ch, Args: []string{"device"}})
	})
}

// whyNoAnswer is adoptCall's answer when Asterisk said nothing to one of its
// questions: the call may well talk on.
const whyNoAnswer = "Asterisk did not answer a question about it"

// whyLineLeft is its answer when the line of an emergency call that a hang-up may
// still end (unsureLeg) went between two of its questions: the call goes on without
// it (afterLineCut).
const whyLineLeft = "its line is gone"

// doubt is a takeover Asterisk gave no answer about.
type doubt struct {
	// call is the emergency call it is about, "" for any other
	call    string
	chans   []asterisk.ChannelID
	bridges []asterisk.BridgeID
	// known is the emergency call's snapshot, once it could be read, until another
	// client had the application
	known *adoptSnapshot
	// saved is any other call's snapshot, as known is an emergency call's
	saved *adoptSnapshot
	// ask is what Asterisk has to answer before the takeover is tried again
	ask func(ctx context.Context, p asterisk.Port) error
	// due asks at once when an emergency call waited long enough
	due *timer
	// asked counts the rounds of questions: only the last one goes on
	asked int
}

// doubtCall keeps a call whose takeover Asterisk gave no answer about.
func (e *Engine) doubtCall(s adoptSnapshot) {
	if s.Head.Emergency {
		e.doubtEmergency(s, true, nil)
		return
	}
	e.logDoubt(s.Call, false)
	d := &doubt{chans: s.channels(), bridges: s.bridges(), saved: &s}
	first := asterisk.BridgeID("")
	if len(d.bridges) > 0 {
		first = d.bridges[0]
	}
	d.ask = askAbout(d.chans, first)
	e.doubt(d)
}

func (e *Engine) logDoubt(call string, emergency bool) {
	e.log.Warn("Asterisk did not answer a question about a call that was up at the start; it is asked again", "call", call, "emergency", emergency)
}

// doubtEmergency keeps an emergency call whose takeover Asterisk gave no
// answer about, with every channel marked as the call's. known says that its
// snapshot could be read; else s names the caller when nobody else is there, or
// the two that could be paired. The doubt is over once Asterisk answered about all
// of it, or lists no longer who has to be there: a channel it says nothing
// about but does not list is gone. A call that may still ring waits for
// emergencyPairWait at most, for the caller has nobody yet: it is then taken
// over with what Asterisk does not tell left open (adoptLegOf). One that talks
// needs nobody and is only given up on an answer; when no more than its bridge
// stays untold, its two channels are paired after that wait. A caller without a
// line whose snapshot nobody could read waits for the snapshot. One lost answer
// costs nothing: the first question goes out at once, beside the loop.
func (e *Engine) doubtEmergency(s adoptSnapshot, known bool, marked []asterisk.ChannelID) {
	e.logDoubt(s.Call, true)
	d := &doubt{call: s.Call, chans: s.channels(), bridges: s.bridges()}
	for _, id := range marked {
		if !slices.Contains(d.chans, id) {
			d.chans = append(d.chans, id)
		}
	}
	if id := asterisk.BridgeID(s.Call); !slices.Contains(d.bridges, id) {
		d.bridges = append(d.bridges, id)
	}
	if e.waits == nil {
		e.waits = map[string]time.Time{}
	}
	_, again := e.waits[s.Call]
	if !again {
		e.waits[s.Call] = e.now().Add(emergencyPairWait)
	}
	if known {
		d.known = &s
	}
	until, clock := e.waits[s.Call], e.clock
	d.ask = func(ctx context.Context, p asterisk.Port) error {
		app, err := p.Application(ctx)
		if err != nil {
			return err
		}
		there := slices.DeleteFunc(slices.Clone(marked), func(id asterisk.ChannelID) bool { return !slices.Contains(app.Channels, id) })
		over := !clock.Now().Before(until)
		switch {
		case known && s.left(app), !known && len(there) == 0:
			return nil
		case over && (known && s.State == adoptRinging || !known && len(s.Legs) != 1):
			return nil
		}
		if known {
			bridge := asterisk.BridgeID(s.Bridge)
			if s.bridgeOptional() && !clock.Now().Before(until) {
				bridge = ""
			}
			return askAbout(s.channels(), bridge)(ctx, p)
		}
		up := false
		for _, id := range marked {
			if over {
				break // only the snapshot is missing
			}
			ch, err := p.Channel(ctx, id)
			if silence(err) {
				return err
			}
			up = up || ch.State == asterisk.StateUp
		}
		if up {
			return nil // a line that answered does not wait for the snapshot
		}
		for _, id := range marked {
			if _, err := p.GlobalVariable(ctx, SnapshotVar(id)); silence(err) {
				return err
			}
		}
		return nil
	}
	e.doubt(d)
	if !again {
		e.askNow(d)
	}
	if wait := until.Sub(e.now()); wait > 0 {
		d.due = e.after(wait, func() {
			d.due = nil
			if !known && len(s.Legs) == 1 {
				e.log.Warn("an emergency caller waits without a line: Asterisk does not tell the call's state, which says whether lines are left to try", "call", s.Call)
			}
			e.askNow(d)
		})
	}
}

// waited reports whether an emergency call was in doubt for emergencyPairWait.
func (e *Engine) waited(call string) bool {
	until, ok := e.waits[call]
	return ok && !e.now().Before(until)
}

// doubt keeps the channels and bridges of a former engine's call from the
// orphan clean-up, and looks for calls to take over again once Asterisk answers
// what the doubt asks: only an answer gives a call up (#3022). Each doubt asks
// for itself, so a channel Asterisk stays silent about holds up no other call.
func (e *Engine) doubt(d *doubt) {
	if e.heldChans == nil {
		e.heldChans, e.heldBridges = map[asterisk.ChannelID]bool{}, map[asterisk.BridgeID]bool{}
	}
	for _, id := range d.chans {
		e.heldChans[id] = true
	}
	for _, id := range d.bridges {
		e.heldBridges[id] = true
	}
	if e.doubts == nil {
		e.doubts = map[*doubt]struct{}{}
	}
	e.doubts[d] = struct{}{}
	e.askDoubt(d)
}

// askDoubt asks a doubt's question until it is answered or the connection goes;
// the next connect asks again (takeStock).
func (e *Engine) askDoubt(d *doubt) {
	d.asked++
	n := d.asked
	stands := func() bool { _, ok := e.doubts[d]; return ok && d.asked == n }
	e.onceAnswered(stands, d.ask, func() {
		if stands() {
			e.takeOverAgain(d)
		}
	})
}

// settle ends a doubt: its channels and bridges are the takeover's again.
func (e *Engine) settle(d *doubt) {
	if _, ok := e.doubts[d]; !ok {
		return
	}
	delete(e.doubts, d)
	e.cancel(d.due)
	for _, id := range d.chans {
		delete(e.heldChans, id)
	}
	for _, id := range d.bridges {
		delete(e.heldBridges, id)
	}
}

// doubtOf is the doubt about an emergency call, nil for none.
func (e *Engine) doubtOf(call string) *doubt {
	for d := range e.doubts {
		if d.call == call && call != "" {
			return d
		}
	}
	return nil
}

// doubtEvent asks at once about an emergency call in doubt when one of its
// channels is answered or gone. That a channel was answered is kept, for Asterisk
// may still not tell it when it is asked (adoptLegOf).
func (e *Engine) doubtEvent(id asterisk.ChannelID, ev asterisk.Event) {
	if !e.heldChans[id] && !e.unmarked[id] {
		return
	}
	switch ev := ev.(type) {
	case asterisk.ChannelStateChange:
		if ev.Channel.State != asterisk.StateUp {
			return
		}
		if e.answeredHeld == nil {
			e.answeredHeld = map[asterisk.ChannelID]bool{}
		}
		e.answeredHeld[id] = true
	case asterisk.ChannelDestroyed, asterisk.StasisEnd:
		delete(e.answeredHeld, id)
	default:
		return
	}
	for d := range e.doubts {
		if d.call != "" && slices.Contains(d.chans, id) {
			e.askNow(d)
		}
	}
}

// askNow asks a doubt's question once, besides the regular ones (askDoubt).
func (e *Engine) askNow(d *doubt) {
	if _, stands := e.doubts[d]; !stands || !e.connected {
		return
	}
	n := e.connects
	e.beside(d.ask, func(err error) {
		if _, stands := e.doubts[d]; stands && e.connected && e.connects == n && (err == nil || errors.Is(err, asterisk.ErrNotFound)) {
			e.takeOverAgain(d)
		}
	})
}

// takeOverAgain looks for calls to take over again, those that are left
// besides the other ones in doubt. While Asterisk does not even say what is
// there, the doubt stands.
func (e *Engine) takeOverAgain(d *doubt) {
	if !e.adopt(d) {
		e.doubt(d)
		return
	}
	e.findOrphans(d)
}

// adoptHoldMax is how long a takeover waits for its destination's
// configuration (Destinations.Wait, or a resolver that answers
// ErrNotReady) before it is tried as things are.
const adoptHoldMax = 30 * time.Second

// adoptRetry is how often a takeover whose resolver could not read its
// configuration is tried again.
const adoptRetry = 2 * time.Second

// ErrNotReady is a resolver's answer when it cannot read its
// configuration right now (a database that does not answer): a takeover
// waits and tries again, up to adoptHoldMax.
var ErrNotReady = errors.New("engine: the destination's configuration cannot be read yet")

// whyNotReady is adoptCall's answer for ErrNotReady.
const whyNotReady = "the destination's configuration cannot be read yet"

// hold keeps a takeover until its destination's configuration is there:
// its channels and bridges are no orphans meanwhile.
func (e *Engine) hold(s adoptSnapshot, retry bool) {
	if retry {
		if e.retrying == nil {
			e.retrying = map[string]bool{}
		}
		e.retrying[s.Call] = true
		if e.retryTimer == nil {
			e.retryTimer = e.after(adoptRetry, func() {
				e.retryTimer = nil
				e.adoptHeld(false, true)
			})
		}
	}
	if e.heldChans == nil {
		e.heldChans, e.heldBridges = map[asterisk.ChannelID]bool{}, map[asterisk.BridgeID]bool{}
	}
	for _, l := range s.Legs {
		e.heldChans[asterisk.ChannelID(l.Channel)] = true
	}
	for _, b := range append([]string{s.Bridge, s.HoldBridge}, s.Bridges...) {
		if b != "" {
			e.heldBridges[asterisk.BridgeID(b)] = true
		}
	}
	e.held = append(e.held, s)
	e.log.Info("a call waits for its destination's configuration before it is taken over", "call", s.Call, "kind", s.App.Kind)
}

// adoptHeld takes over the held calls whose destination is ready, or all
// of them when the wait is over. One that cannot be taken over is ended,
// as the orphan clean-up would have.
func (e *Engine) adoptHeld(all, retries bool) {
	var due, keep []adoptSnapshot
	for _, s := range e.held {
		if all || (retries && e.retrying[s.Call]) || (!e.retrying[s.Call] && !e.dests.waits(s.App.Kind)) {
			due = append(due, s)
		} else {
			keep = append(keep, s)
		}
	}
	if len(due) == 0 {
		return
	}
	e.held = keep
	if len(keep) == 0 && e.heldTimer != nil {
		e.cancel(e.heldTimer)
		e.heldTimer = nil
	}
	if len(keep) == 0 && e.retryTimer != nil {
		e.cancel(e.retryTimer)
		e.retryTimer = nil
	}
	for _, s := range due {
		for _, l := range s.Legs {
			delete(e.heldChans, asterisk.ChannelID(l.Channel))
		}
		for _, b := range append([]string{s.Bridge, s.HoldBridge}, s.Bridges...) {
			delete(e.heldBridges, asterisk.BridgeID(b))
		}
	}
	ctx, cancel := e.command()
	app, err := e.port.Application(ctx)
	cancel()
	for _, s := range due {
		delete(e.retrying, s.Call)
		why := whyNoAnswer
		if err == nil {
			why = e.adoptCall(s, app)
		}
		if why == "" {
			continue
		}
		if why == whyNoAnswer {
			e.doubtCall(s)
			continue
		}
		if why == whyNotReady && !all {
			e.hold(s, true)
			continue
		}
		e.log.Warn("could not adopt a call that waited for its destination", "call", s.Call, "why", why)
		e.endHeld(s)
	}
}

// endHeld ends what a held takeover kept, now that no call took it.
func (e *Engine) endHeld(s adoptSnapshot) {
	for _, l := range s.Legs {
		id := asterisk.ChannelID(l.Channel)
		if !e.unknownChannel(id) {
			continue
		}
		e.snaps.put(nil, id, "")
		e.snaps.next()
		if e.isEmergencyChannel(id) {
			continue
		}
		ctx, cancel := e.command()
		err := e.port.Hangup(ctx, id, asterisk.CauseNormal)
		cancel()
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			e.log.Warn("could not hang up a channel no call knows", "channel", id, "err", err)
		}
	}
	for _, b := range []string{s.Bridge, s.HoldBridge} {
		id := asterisk.BridgeID(b)
		if b == "" {
			continue
		}
		if _, ok := e.bridges[id]; ok {
			continue
		}
		ctx, cancel := e.command()
		err := e.port.DestroyBridge(ctx, id)
		cancel()
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			e.log.Warn("could not destroy a bridge no call knows", "bridge", id, "err", err)
		}
	}
}

// TakingOver reports whether the call's application is being made again
// for a takeover after a restart (AppTakeover), not for a new entry: a
// destination's checks on entries (a queue's count of queues the call
// went through) do not apply.
func (c *Call) TakingOver() bool { return c.takingOver }

// Adopted reports whether a former engine began the call. Its journal may say
// more than its snapshot, which goes to Asterisk after the journal is saved.
func (c *Call) Adopted() bool { return c.adopted }

// adoptSeqGap is how far an adopted call's numbering of its channels and
// playbacks moves on from its snapshot. The snapshot can be older than the
// last id the former server handed out (a question that still plays, a
// channel it dialled since), and Asterisk refuses a second channel or
// playback of the same id.
const adoptSeqGap = 1000

// SnapshotChanged tells the engine that the application's or a
// companion's takeover state changed outside a save: the call's adoption
// snapshot is written again.
func (c *Call) SnapshotChanged() {
	if !c.ended {
		c.keepForAdoption()
	}
}

// unpairedChannel is a marked channel the adoption could not pair, with its call's
// bridge when that is there, and the connect it was found at (Engine.connects).
type unpairedChannel struct {
	id     asterisk.ChannelID
	bridge asterisk.BridgeID
	found  int
}

// endUnpaired ends the marked channels the adoption could not pair, so
// their callers can dial again (rule of #2016), and removes their calls'
// bridges that no call took. The journal closed their call's record at
// its start. A channel that still talks to another one of its call is left
// alone and asked about again (#2625). The bridge stays as long as one of its
// channels does. While the server is not connected it waits: commands reach
// Asterisk then too, but another client may have the application and the call.
//
// One whose mark could not be read at the takeover goes back to it once its
// mark can be read: it is an ordinary call's (#3028), or one of an emergency
// call no takeover knew of (#3230).
func (e *Engine) endUnpaired(chans []unpairedChannel) {
	if e.isLeaving() {
		return // the next server looks for them itself
	}
	if !e.connected {
		e.after(recheckEvery, func() { e.endUnpaired(chans) })
		return
	}
	var back []asterisk.ChannelID
	var joined []*doubt
	stays := map[asterisk.BridgeID]bool{}
	defer func() {
		for _, d := range joined {
			if _, stands := e.doubts[d]; stands {
				// Now that one more channel is known: the wait may have been for it
				e.takeOverAgain(d)
			}
		}
		if len(back) > 0 {
			e.takeOverAgain(&doubt{chans: back, ask: askApplication})
		}
	}()
	talks := map[asterisk.BridgeID][]unpairedChannel{}
	defer func() {
		for id, talking := range talks {
			e.watchUnpaired(id, talking)
		}
		for _, u := range chans {
			id := u.bridge
			if _, ok := e.bridges[id]; ok || id == "" || stays[id] || e.heldBridges[id] {
				continue
			}
			stays[id] = true // once
			if e.isLeaving() {
				return
			}
			ctx, cancel := e.command()
			err := e.port.DestroyBridge(ctx, id)
			cancel()
			if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
				e.log.Warn("could not remove the bridge of an emergency call that could not be taken over", "bridge", id, "err", err)
			}
		}
	}()
	for _, u := range chans {
		id := u.id
		doubted := e.unmarked[id]
		delete(e.unmarked, id)
		if !e.unknownChannel(id) {
			continue
		}
		again := func() {
			stays[u.bridge] = true
			e.after(recheckEvery, func() { e.endUnpaired([]unpairedChannel{u}) })
		}
		if !doubted {
			if taken, told := e.takenSince(u.found, id); !told {
				again()
				continue
			} else if taken {
				stays[u.bridge] = true
				continue
			}
		}
		call, role, ok := e.emergencyMarkOf(id)
		if d := e.doubtOf(call); d != nil {
			// Its call's takeover decides
			d.chans = append(d.chans, id)
			e.heldChans[id] = true
			stays[asterisk.BridgeID(call)] = true
			// Its question does not know the channel
			d.ask = askApplication
			joined = append(joined, d)
			continue
		}
		// A channel that may be a line leg of an emergency call the engine
		// has is never ended here (#2358): one whose mark cannot be read
		// is asked about again, as is one of such a call that cannot be read
		// itself, and a line leg of such a call joins it
		took, told := false, true
		if ok && role == RoleCallee && e.calls[call] != nil {
			took, told = e.lateLineLeg(e.calls[call], id)
		}
		switch {
		case ok && call == "", !told:
			if doubted && call == "" {
				e.unmarked[id] = true
			}
			again()
			continue
		case took:
			continue
		case doubted:
			back = append(back, id)
			stays[asterisk.BridgeID(call)] = true
			continue
		case ok && e.talksUnpaired(e.command, call, id):
			stays[asterisk.BridgeID(call)] = true
			u.bridge = asterisk.BridgeID(call)
			talks[u.bridge] = append(talks[u.bridge], u)
			continue
		}
		if e.isLeaving() {
			return // began while Asterisk was asked
		}
		ctx, cancel := e.command()
		err := e.port.Hangup(ctx, id, asterisk.CauseNormal)
		cancel()
		if err == nil {
			e.log.Warn("ended a channel of an emergency call that could not be taken over, so the caller can dial again", "channel", id)
		} else if !errors.Is(err, asterisk.ErrNotFound) {
			e.log.Warn("could not end an unpaired channel of an emergency call", "channel", id, "err", err)
		}
	}
}

// watchUnpaired looks every recheckEvery whether channels of a call no takeover
// took still talk, and has endUnpaired decide once they do not, or once the call
// is the engine's or in doubt. It asks beside the loop: while Asterisk does not
// tell about their bridge, every look takes as long as a command may.
func (e *Engine) watchUnpaired(bridge asterisk.BridgeID, chans []unpairedChannel) {
	call := string(bridge)
	e.after(recheckEvery, func() {
		talk := true
		e.beside(func(context.Context, asterisk.Port) error {
			for _, u := range chans {
				talk = talk && e.talksUnpaired(e.besideLoop, call, u.id)
			}
			return nil
		}, func(error) {
			if talk && e.calls[call] == nil && e.doubtOf(call) == nil && !e.leaving.Load() {
				e.watchUnpaired(bridge, chans)
				return
			}
			e.endUnpaired(chans)
		})
	})
}

// talksUnpaired reports whether a marked channel no call took is in its
// call's bridge with another marked channel of the call: an emergency call
// that goes on without the engine. A mark that cannot be read counts as one.
// When the bridge cannot be read, another channel of the application counts,
// unless both are on lines and one of them only rings: those are hops of a dial
// whose caller is gone. It only asks Asterisk, so it may run beside the loop, then
// within besideLoop.
func (e *Engine) talksUnpaired(within questionTime, call string, id asterisk.ChannelID) bool {
	ctx, cancel := within()
	br, err := e.port.Bridge(ctx, asterisk.BridgeID(call))
	cancel()
	if errors.Is(err, asterisk.ErrNotFound) {
		return false
	}
	in, untold := br.Channels, err != nil
	onLine, rings := false, false
	if untold {
		onLine, rings = e.lineRings(within, id)
		ctx, cancel := within()
		app, err := e.port.Application(ctx)
		cancel()
		if err != nil {
			return true
		}
		in = app.Channels
	}
	return slices.Contains(in, id) && slices.ContainsFunc(in, func(other asterisk.ChannelID) bool {
		if other == id {
			return false
		}
		if of, _, ok := e.emergencyMarkWithin(within, other); !ok || of != call && of != "" {
			return false
		}
		if !onLine {
			return true
		}
		otherOnLine, otherRings := e.lineRings(within, other)
		return !otherOnLine || !rings && !otherRings
	})
}

// lineRings reports whether a channel is on a line, and whether it only rings
// there. One that cannot be read is neither.
func (e *Engine) lineRings(within questionTime, id asterisk.ChannelID) (onLine, rings bool) {
	ctx, cancel := within()
	ch, err := e.port.Channel(ctx, id)
	cancel()
	onLine = err == nil && trunkOfEndpoint(ch.Endpoint()) != ""
	return onLine, onLine && ch.State != asterisk.StateUp
}

// pairEmergency makes a snapshot for an emergency call whose channels
// carry no usable one: its caller's channel and the line legs still up,
// read from Asterisk. ok is false when there is no caller and line leg to
// pair. silent says that Asterisk said nothing about a channel; once the call
// waited for it long enough, that channel is paired from its mark alone.
func (e *Engine) pairEmergency(call string, ids []asterisk.ChannelID, roles map[asterisk.ChannelID]LegRole, app asterisk.Application) (_ adoptSnapshot, ok, silent bool) {
	s := adoptSnapshot{V: adoptVersion, Call: call, State: adoptRinging, Seg: -1, Holds: 100, paired: true}
	s.Head = adoptRecord{ID: call, Direction: DirectionOutbound, Emergency: true, StartedAt: e.now()}
	var caller *asterisk.Channel
	for _, id := range ids {
		ctx, cancel := e.command()
		ch, err := e.port.Channel(ctx, id)
		cancel()
		silent = silent || silence(err)
		if err != nil && !(silence(err) && e.waited(call)) {
			continue
		}
		role := roles[id]
		if n, err := strconv.Atoi(strings.TrimPrefix(string(id), call+"-")); err == nil && n > s.Seq {
			s.Seq = n
		}
		l := adoptLeg{Channel: string(id), Role: role, Index: len(s.Legs), State: LegRinging, Started: e.now(), Emergency: role == RoleCallee}
		if at := ch.CreatedAt; !at.IsZero() && at.Before(l.Started) {
			l.Started = at
		}
		switch {
		case ch.State == asterisk.StateUp || err != nil && e.answeredHeld[id]:
			l.State, l.Answered = LegUp, e.now()
		case err == nil && ch.State == asterisk.StateDown:
			l.State = LegNew // nothing rings there, and maybe nobody dialled it
		}
		ep := strings.TrimPrefix(ch.Endpoint(), "PJSIP/")
		if trunk := trunkOfEndpoint(ep); trunk != "" {
			// A leg to the line's second server is the line's (#213)
			l.Trunk = trunk
		} else if strings.HasPrefix(ep, EndpointPrefix) {
			l.DeviceID = strings.TrimPrefix(ep, EndpointPrefix)
		}
		if role == RoleCaller {
			if caller != nil {
				return s, false, silent
			}
			c := ch
			caller = &c
			s.Head.From = Party{Number: ch.Caller.Number, Name: ch.Caller.Name, DeviceID: l.DeviceID}
			s.callerRings = err == nil && (l.State != LegUp || e.callerMark(id) == callerWaits)
			s.Legs = append([]adoptLeg{l}, s.Legs...)
			continue
		}
		l.Role = RoleCallee
		l.OnTrunk = l.Trunk != "" || err != nil
		s.Legs = append(s.Legs, l)
	}
	if caller == nil || len(s.Legs) < 2 {
		return s, false, silent
	}
	for i := range s.Legs {
		s.Legs[i].Index = i
	}
	if slices.Contains(app.Bridges, asterisk.BridgeID(call)) {
		s.Bridge = call
	}
	return s, true, silent
}

// neverSaved reports whether a paired call without a snapshot is one whose server
// stopped before it saved the first: Asterisk says that its caller is not up, so
// nobody has talked to them. A caller who is up may have been connected, and the
// service that hung up then is not called again.
func (s adoptSnapshot) neverSaved() bool {
	return s.Legs[0].Role == RoleCaller && s.callerRings
}

// channels are the channels a snapshot names.
func (s adoptSnapshot) channels() []asterisk.ChannelID {
	var ids []asterisk.ChannelID
	for _, l := range s.Legs {
		ids = append(ids, asterisk.ChannelID(l.Channel))
	}
	return ids
}

// bridges are the bridges a snapshot names.
func (s adoptSnapshot) bridges() []asterisk.BridgeID {
	var ids []asterisk.BridgeID
	for _, b := range append([]string{s.Bridge, s.HoldBridge}, s.Bridges...) {
		if b != "" {
			ids = append(ids, asterisk.BridgeID(b))
		}
	}
	return ids
}

// bridgeOptional reports whether a talk can be taken over without a look at its
// bridge: nobody is out of it to hold the call.
func (s adoptSnapshot) bridgeOptional() bool { return s.State == adoptTalking && s.Holder == "" }

// left reports whether the application no longer has somebody the call cannot
// go on without: the caller, or either party of a talk.
func (s adoptSnapshot) left(app asterisk.Application) bool {
	for i, id := range s.channels() {
		if (i == 0 || s.State == adoptTalking) && !slices.Contains(app.Channels, id) {
			return true
		}
	}
	return false
}

// unsureLeg is the leg of a talking emergency call's snapshot that a hang-up from
// before its answer may still end (unsureLine), -1 for none.
func (s adoptSnapshot) unsureLeg() int {
	if s.State != adoptTalking || !s.Head.Emergency || s.Dial == nil {
		return -1
	}
	return slices.IndexFunc(s.Legs, func(l adoptLeg) bool { return !l.HangupAt.IsZero() && l.Role == RoleCallee && l.Trunk != "" })
}

// lineCut reports whether the hang-up may have ended the line while no server ran,
// and the caller is there (mayHaveCut). Else its end is one as always.
func (e *Engine) lineCut(s adoptSnapshot, app asterisk.Application) bool {
	i := s.unsureLeg()
	return i >= 0 && len(s.Legs) == 2 && !slices.Contains(app.Channels, asterisk.ChannelID(s.Legs[i].Channel)) &&
		slices.Contains(app.Channels, asterisk.ChannelID(s.Legs[1-i].Channel)) && e.mayHaveCut(s.Legs[i].HangupAt)
}

// mayHaveCut reports whether Asterisk may have carried out a hang-up from this time while
// no server ran: when this server began within hangupReadFor of it. Nobody saw the line go
// before that, however long Asterisk then takes to tell the state. Another client may have
// written the state since; then now counts. A time that is further ahead than a clock
// steps back is of no use, and neither is none.
func (e *Engine) mayHaveCut(at time.Time) bool {
	seen := e.began
	if at.After(seen) {
		seen = e.now()
	}
	return !at.IsZero() && seen.Sub(at).Abs() < hangupReadFor
}

// afterLineCut is the snapshot of a call whose line went that way: one that rings,
// whose dial goes on as in Call.lineCut. The line did answer, so the call comes back
// to it.
func (s adoptSnapshot) afterLineCut() adoptSnapshot {
	i := s.unsureLeg()
	line, dial := s.Legs[i], *s.Dial
	line.State = LegRinging
	if !slices.ContainsFunc(dial.Left, func(h adoptHop) bool { return h.Line == line.Trunk && h.Second == dial.Second }) {
		dial.Left = append(slices.Clone(dial.Left), adoptHop{Line: line.Trunk, Second: dial.Second, NoLocation: true})
	}
	s.Legs, s.Dial = []adoptLeg{s.Legs[1-i], line}, &dial
	s.State, s.Callee, s.Holder, s.cut = adoptRinging, "", "", true
	return s
}

// adoptCall rebuilds one call from its snapshot; it returns why it could
// not, "" once the call is the engine's.
func (e *Engine) adoptCall(s adoptSnapshot, app asterisk.Application) string {
	if _, taken := e.calls[s.Call]; taken {
		return "the call id is taken"
	}
	// A ringing or app snapshot names the caller first, whatever its
	// role: a callee whose caller left by a transfer is the caller now
	if s.State == adoptApp && (len(s.Legs) < 1 || s.App == nil) {
		return "no caller or application"
	}
	if checking := s.State == adoptRinging && s.Dial != nil && len(s.Legs) == 1; s.State != adoptApp && len(s.Legs) < 2 && !checking {
		return "no caller and callee"
	}
	if s.State == adoptTalking {
		if len(s.Legs) != 2 || s.Callee == "" || !slices.Contains(app.Bridges, asterisk.BridgeID(s.Bridge)) {
			return "not two parties in a bridge"
		}
		ctx, cancel := e.command()
		br, err := e.port.Bridge(ctx, asterisk.BridgeID(s.Bridge))
		cancel()
		if silence(err) {
			if s.Head.Emergency && s.left(app) {
				return "a channel is gone"
			}
			return whyNoAnswer
		}
		if err != nil {
			return "the bridge cannot be read"
		}
		var want []asterisk.ChannelID
		for _, sl := range s.Legs {
			if sl.Channel != s.Holder {
				want = append(want, asterisk.ChannelID(sl.Channel))
			}
		}
		if i := s.unsureLeg(); i >= 0 {
			line := asterisk.ChannelID(s.Legs[i].Channel)
			if slices.Contains(app.Channels, line) && !slices.Contains(br.Channels, line) {
				return whyLineLeft
			}
		}
		got := slices.Clone(br.Channels)
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(want, got) {
			return "the bridge holds other channels"
		}
	}
	legs := make([]*Leg, 0, len(s.Legs))
	var waited []adoptLeg
	for i, sl := range s.Legs {
		if s.cut && i > 0 {
			continue // the line that went
		}
		if i > 0 && sl.OnTrunk && sl.Trunk == "" && s.State == adoptRinging && s.Head.Emergency && resumesAsDial(s) {
			// A line leg an older server could not read either: the dial's
			// takeover finds it by its mark, with its line and start
			continue
		}
		if sl.Waits && i > 0 && s.State == adoptRinging && s.Dest != nil && !s.Head.Emergency {
			waited = append(waited, sl)
			continue
		}
		// The application's list tells of an emergency call's channel Asterisk
		// says nothing about: one that is not in it is gone, and one that is
		// may be taken over unread once the call waited
		listed := slices.Contains(app.Channels, asterisk.ChannelID(sl.Channel))
		l, why := e.adoptLegOf(sl, s.State, s.Head.Emergency && s.State == adoptRinging && listed && e.waited(s.Call))
		if why == whyNoAnswer && s.Head.Emergency && !listed {
			why = "a channel is gone"
		}
		if why == "a channel is gone" && i == s.unsureLeg() {
			return whyLineLeft
		}
		if why != "" {
			if why == whyNoAnswer && (!s.Head.Emergency || s.State == adoptRinging) {
				return why
			}
			if (s.State == adoptRinging || s.State == adoptApp) && i > 0 {
				continue // a leg that is gone; the others may still answer
			}
			return why
		}
		legs = append(legs, l)
	}
	// An emergency call whose ringing line left during the restart goes
	// on with its next line (#2358)
	if len(legs) < 2 && s.State != adoptApp && len(waited) == 0 && !(s.State == adoptRinging && s.Head.Emergency) {
		return "no line leg left"
	}

	c := &Call{ID: s.Call, e: e, adopted: true, state: CallTalking, timers: map[string]*timer{}, segment: s.Seg, seq: s.Seq + adoptSeqGap, holds: s.Holds,
		personal: s.Flags.Personal, handedOn: s.Flags.HandedOn, helpLine: s.Flags.HelpLine, fromBlocked: s.Flags.FromBlocked, nameShown: s.Flags.NameShown,
		callerFor: s.Flags.CallerFor, shownNumber: s.Flags.ShownNumber, steered: s.Flags.Steered, calledBackAt: s.Flags.CalledBackAt, calledFor: s.Flags.CalledFor, limitFor: s.Limit, emergencyFrom: s.EmergFrom, lineNames: s.LineNames}
	if s.Bridge != "" && slices.Contains(app.Bridges, asterisk.BridgeID(s.Bridge)) {
		c.bridge, c.bridgeAlive = asterisk.BridgeID(s.Bridge), true
	} else if s.Bridge != "" && s.State == adoptApp && !s.Head.Emergency {
		// The bridge of a talk before the caller was handed on is empty.
		// Asterisk does not list it for the application, so no clean-up
		// would find it
		ctx, cancel := e.command()
		err := e.port.DestroyBridge(ctx, asterisk.BridgeID(s.Bridge))
		cancel()
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			e.log.Warn("could not destroy the empty bridge of a call taken over", "bridge", s.Bridge, "err", err)
		}
	}
	c.rec, c.segment = e.adoptRecordOf(s, legs)
	if s.Recording != "" {
		c.SetValue(ValueRecording, s.Recording)
	}
	if s.Asked != nil {
		c.SetValue(ValueRecordingAsked, s.Asked)
	}
	for _, l := range legs {
		l.call = c
		c.legs = append(c.legs, l)
		e.legs[l.Channel] = l
		c.syncLeg(l)
		l.busyChanged()
		if l.Role == RoleCaller && c.caller == nil {
			c.caller = l
		}
	}
	if c.caller == nil || s.State != adoptTalking {
		c.caller = legs[0]
	}
	if s.Flags.CallBack {
		c.caller.calledBack = true
	}
	e.calls[c.ID] = c
	delete(e.waits, c.ID)
	e.order = append(e.order, c)
	if c.bridgeAlive {
		e.bridges[c.bridge] = c
	}
	if c.rec.Emergency {
		c.markEmergency()
		for _, l := range c.legs {
			c.learnLine(l)
		}
	}

	c.rebounds = s.Rebounds
	if s.State == adoptApp {
		if why := e.adoptApp(c, s, legs, app); why != "" {
			// Not the engine's after all: the orphan clean-up decides
			e.unadopt(c)
			return why
		}
		return ""
	}
	// The music a hold or a blind transfer plays into the bridge
	c.bridgeMOH = s.MOH && c.bridgeAlive
	if s.State == adoptRinging {
		c.state = CallRinging
		// A caller who is up hears the ringing tone inside the call unless
		// music plays, also where an older server's snapshot does not say
		// so: whoever rings on stops it when they leave (#2491)
		c.ringingTone = s.Tones || c.caller.State == LegUp && !c.bridgeMOH
		if e.connectedAlready(c, app) && !(c.rec.Emergency && s.Tones) {
			// An emergency call keeps the stop: a tone over the talk is worse
			// than the end of a hold's music
			c.ringingTone = false
		}
		c.resumeSlot(s.OffSlot)
		if s.Dest != nil {
			c.dest = *s.Dest
			// The destination's own ringer takes the ringing legs over, so
			// a decline, the ring time and what follows no answer (the
			// status rules, voicemail) go as without the restart
			c.shown = s.Shown
			if s.RingBack != "" {
				// The transferrer is rung again when the target does not
				// answer, as without the restart
				ctx, cancel := e.lookup()
				u, err := c.Directory().Extension(ctx, s.RingBack)
				cancel()
				if err == nil {
					r := c.caller
					c.ringBackTo = u.ID
					c.afterGiveUp = func(Outcome) Application { return c.ringBack(u, r) }
				}
			}
			var ringer, resolved RingTakeover
			switch {
			case s.Plain:
				// The engine's own ringer, as before the restart: not the
				// extension's status rules
				t := c.dest.Extension.RingTimeout
				if t <= 0 {
					t = e.cfg.RingTimeout
				}
				ringer = NewRingExtension(c.dest.Extension, t)
			default:
				if s.Rings != nil && e.dests != nil {
					// Whose devices ring: their rules say what follows, not
					// those of who sent the call on (#2705)
					app, _ := e.dests.Application(c, *s.Rings)
					resolved, _ = app.(RingTakeover)
					ringer = resolved
				}
				if ringer == nil && e.cfg.Route != nil {
					ringer, _ = e.cfg.Route(c, c.dest).(RingTakeover)
				}
			}
			if len(waited) > 0 {
				if s.Rings != nil && resolved == nil {
					ringer = nil // not the rules of who sent the call on
				}
				e.adoptWaiting(c, s, ringer, legs, waited)
				return ""
			}
			if !c.rec.Emergency && ringer != nil {
				r := ringer
				c.app = r
				c.Logger().Info("took over a call that rang at the start", "legs", len(legs)-1, "app", r.Name())
				r.TakeOver(c, legs[1:], s.RingEnds)
				if !c.ended {
					c.dirty = true
					c.publish(LiveCallChanged)
					c.save()
				}
				return ""
			}
		}
		if c.rec.Emergency && e.resumeEmergencyDial(c, s, legs, app) {
			if !c.ended {
				c.dirty = true
				c.publish(LiveCallChanged)
				c.save()
			}
			return ""
		}
		ring := &adoptedRing{untold: s.untold, unsaved: s.unsaved}
		c.app = ring
		if s.Dest != nil {
			ring.extension = s.Dest.Extension.ID
		}
		c.Logger().Info("took over a call that rang at the start", "legs", len(legs)-1, "emergency", c.rec.Emergency)
		if l := c.answeredLeg(legs[1:]); l != nil {
			ring.connect(c, l)
		}
		if !c.ended && c.app == ring && slices.ContainsFunc(legs[1:], func(l *Leg) bool { return l.unread }) {
			c.After(recheckTimer, recheckEvery)
		}
		if !c.ended && c.app == ring && !s.RingEnds.IsZero() {
			left := s.RingEnds.Sub(e.now())
			if left < 0 {
				left = 0
			}
			c.After("ring", left)
		}
		if !c.ended {
			c.dirty = true
			c.publish(LiveCallChanged)
			c.save()
		}
		return ""
	}

	callee := legs[1]
	if string(legs[0].Channel) == s.Callee {
		callee = legs[0]
	}
	c.parties = []*Leg{c.caller, callee}
	if c.caller == callee {
		c.parties = legs
	}
	c.app = &Talk{Callee: callee}
	if s.Holder != "" {
		// Held through the API: the holder is out of the bridge, which
		// plays music to the other party
		for _, l := range c.parties {
			if string(l.Channel) == s.Holder {
				c.holder, l.bridge = l, ""
			}
		}
	}
	// The companions come now, and those that went on across the restart
	// (a running recording) take their state over before the rules look
	// at the call again, as at an answer.
	c.companionsDue = true
	c.takeCompanions(s, app)
	if !c.rec.Emergency && !s.LimitEnds.IsZero() && s.Limit > 0 {
		if left := s.LimitEnds.Sub(e.now()); left > 0 {
			c.limitFor = left
			c.startDurationLimit()
			c.limitFor = s.Limit
			c.limitEnds = s.LimitEnds
		} else {
			c.closeSegment(SegmentMaxDuration)
			c.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal)
			return ""
		}
	}
	c.Logger().Info("adopted a call that was up at the start", "legs", len(legs), "emergency", c.rec.Emergency)
	c.lineUnsure(s)
	c.dirty = true
	c.publish(LiveCallChanged)
	c.save()
	return ""
}

// takeCompanions gives the call its companions with what the former engine's had to
// hand over.
func (c *Call) takeCompanions(s adoptSnapshot, app asterisk.Application) {
	if c.e.cfg.Companions == nil || c.helpLine {
		return
	}
	c.companionsAsked = true
	c.adoptChannels = app.Channels
	for _, comp := range c.e.cfg.Companions(c) {
		c.Attach(comp)
		if t, ok := comp.(CompanionTakeover); ok && s.Comps[comp.Name()] != nil {
			t.Resume(c, s.Comps[comp.Name()])
		}
	}
	c.adoptChannels = nil
}

// adoptWaiting goes on with a ringing call that waited for apps when the server
// stopped (kept.go): their dials had no channel, so they are dialled again, beside
// the devices that ring on, for what is left of the ring time. When none of them
// can be dialled any more, r rings from the start and its rules say what follows.
// Without r, whose devices rang is gone, and nobody is there.
func (e *Engine) adoptWaiting(c *Call, s adoptSnapshot, r RingTakeover, legs []*Leg, waited []adoptLeg) {
	defer func() {
		if !c.ended {
			c.dirty = true
			c.publish(LiveCallChanged)
			c.save()
		}
	}()
	if r == nil {
		for _, l := range legs[1:] {
			c.Hangup(l, asterisk.CauseNormal, LegCancelled)
		}
		c.GiveUp(OutcomeUnavailable, asterisk.CauseSubscriberAbsent)
		return
	}
	c.app = r
	rings := slices.Clone(legs[1:])
	for _, sl := range waited {
		ctx, cancel := e.lookup()
		dev, err := e.deviceOf(ctx, EndpointPrefix+sl.DeviceID)
		cancel()
		if err != nil || dev.ID != sl.DeviceID {
			continue
		}
		if sl.Extension != "" {
			dev.ExtensionID = sl.Extension
		}
		endpointState(c, dev)
		l, err := c.Dial(dev, max(s.RingEnds.Sub(e.now()), time.Second))
		if err != nil {
			c.dropLeg(l)
			continue
		}
		rings = append(rings, l)
		c.OfferSilentWake(dev)
	}
	c.Logger().Info("took over a call that waited for an app at the start", "legs", len(rings), "app", r.Name())
	if len(rings) == 0 {
		c.app = nil
		c.Enter(r)
		return
	}
	r.TakeOver(c, rings, s.RingEnds)
}

// connectedAlready reports whether the former engine had connected a call
// whose last snapshot still says it rings: the caller is in the call's
// bridge with a leg that answered. That engine stopped the ringing tone
// before it bridged them, and another stop would end the music a phone's
// hold plays to the caller since. The call takes that bridge and its legs
// over, also one that only the answered leg or nobody had entered: Asterisk
// refuses a second bridge of that id, and the refusal would end the call.
// Asterisk does not list a bridge nobody is in as the application's, so it is
// asked for that one once a leg is up.
//
// An emergency call takes its bridge in any case, also one that cannot be
// read (#2625).
func (e *Engine) connectedAlready(c *Call, app asterisk.Application) bool {
	id := asterisk.BridgeID(c.ID)
	if c.bridgeAlive {
		id = c.bridge
	}
	listed := slices.Contains(app.Bridges, id)
	if !listed && c.answeredLeg(c.legs[1:]) == nil {
		return false
	}
	if c.rec.Emergency && listed {
		c.takeBridge(id)
		return c.caller.bridge == id && slices.ContainsFunc(c.legs, func(l *Leg) bool { return l != c.caller && l.bridge == id })
	}
	ctx, cancel := e.command()
	br, err := e.port.Bridge(ctx, id)
	cancel()
	if err != nil {
		return false
	}
	if c.rec.Emergency {
		c.takeBridge(id)
		return false
	}
	var in []*Leg
	for _, l := range c.legs {
		if l != c.caller && l.State == LegUp && slices.Contains(br.Channels, l.Channel) {
			in = append(in, l)
		}
	}
	c.bridge, c.bridgeAlive = id, true
	e.bridges[id] = c
	for _, l := range in {
		l.bridge = id
	}
	if !slices.Contains(br.Channels, c.caller.Channel) {
		// The former engine stopped before the caller entered: Connect
		// puts them in (#2652)
		return false
	}
	c.caller.bridge = id
	return len(in) > 0
}

// takeBridge makes a bridge the former engine left the emergency call's,
// with those of its legs that are in it. A leg is put there only once it
// answered, so one Asterisk could not tell about is up. bridgeUnread says
// that the bridge could not be read: Connect then adds both sides again,
// and a refusal of that does not end the call (addToBridge).
func (c *Call) takeBridge(id asterisk.BridgeID) {
	c.bridge, c.bridgeAlive = id, true
	c.e.bridges[id] = c
	ctx, cancel := c.e.command()
	br, err := c.e.port.Bridge(ctx, id)
	cancel()
	c.bridgeUnread = err != nil
	for _, l := range c.legs {
		if err != nil || l.Gone || !slices.Contains(br.Channels, l.Channel) {
			continue
		}
		l.bridge = id
		if l.State != LegUp {
			l.State, l.unread = LegUp, false
			if l.AnsweredAt.IsZero() {
				l.AnsweredAt = c.e.now()
			}
			c.syncLeg(l)
		}
	}
}

// answeredLeg is the leg a takeover connects the caller to: the one that is
// in the call's bridge already, else the first that is up; nil for none.
func (c *Call) answeredLeg(legs []*Leg) *Leg {
	var up *Leg
	for _, l := range legs {
		switch {
		case l.State != LegUp || l.Gone:
		case c.bridgeAlive && l.bridge == c.bridge:
			return l
		case up == nil:
			up = l
		}
	}
	return up
}

// adoptLegOf rebuilds a leg from its snapshot after checking its channel:
// it is there, in the state the snapshot needs, and its endpoint is the
// device or line the snapshot names. With late a channel Asterisk says nothing
// about is taken over all the same, unread.
func (e *Engine) adoptLegOf(sl adoptLeg, state string, late bool) (*Leg, string) {
	id := asterisk.ChannelID(sl.Channel)
	if !e.unknownChannel(id) {
		return nil, "a channel belongs to another call"
	}
	ctx, cancel := e.command()
	ch, err := e.port.Channel(ctx, id)
	cancel()
	unread := err != nil
	switch {
	case err == nil:
	case !errors.Is(err, asterisk.ErrNotFound) && state == adoptRinging && sl.Emergency && sl.Trunk != "":
		// An emergency call's line leg Asterisk could not tell about
		// is not taken for gone: the takeover asks again and never
		// dials past a hop that may still ring (#2358)
	case silence(err) && late:
	case silence(err):
		return nil, whyNoAnswer
	default:
		return nil, "a channel is gone"
	}
	if state == adoptTalking && ch.State != asterisk.StateUp {
		return nil, "a channel is not up"
	}
	ep := ch.Endpoint()
	switch {
	case unread:
	case sl.DeviceID != "":
		if ep != "PJSIP/"+EndpointPrefix+sl.DeviceID {
			return nil, "a channel is not the device's"
		}
	case sl.Trunk != "":
		on := sl.Trunk
		if sl.CameOn != "" {
			on = sl.CameOn
		}
		if trunkOfEndpoint(ep) != on {
			return nil, "a channel is not the line's"
		}
	}
	l := legOfSnapshot(sl)
	up := ch.State == asterisk.StateUp || unread && e.answeredHeld[id]
	l.unread = unread && !up
	l.hopRead(ep)
	if up && l.State != LegUp {
		l.State = LegUp
		if l.AnsweredAt.IsZero() {
			l.AnsweredAt = e.now()
		}
	}
	if sl.DeviceID != "" {
		ctx, cancel := e.lookup()
		dev, err := e.deviceOf(ctx, EndpointPrefix+sl.DeviceID)
		cancel()
		if err != nil || dev.ID != sl.DeviceID {
			return nil, "a device is no longer known"
		}
		l.Device = dev
		if sl.Extension != "" {
			l.Device.ExtensionID = sl.Extension
		}
	}
	return l, ""
}

// legOfSnapshot is the leg a snapshot describes, before it is checked
// against its channel.
func legOfSnapshot(sl adoptLeg) *Leg {
	return &Leg{
		Channel: asterisk.ChannelID(sl.Channel), Role: sl.Role, Trunk: sl.Trunk, Number: sl.Number, State: sl.State, Result: sl.Result, Cause: sl.Cause,
		StartedAt: sl.Started, RingingAt: sl.Ringing, AnsweredAt: sl.Answered, outside: sl.Outside,
		e164: sl.E164, joined: sl.Joined, anonymous: sl.Anonymous, exposed: sl.Exposed, emergency: sl.Emergency, calledBack: sl.CallBack, placed: sl.Placed, onTrunk: sl.OnTrunk, cameOn: sl.CameOn, trunkDept: sl.TrunkDept,
		seat: sl.Seat, held: sl.Held, index: sl.Index, hangupLost: !sl.HangupAt.IsZero(), hangupAt: sl.HangupAt,
	}
}

// adoptRecordOf rebuilds the call's record: the snapshot's fixed fields,
// the history from the journal, and the live legs and the open segment as
// the snapshot has them (the journal may have closed them at its start).
// It sets each leg's index and the call's bridge on the talking legs.
func (e *Engine) adoptRecordOf(s adoptSnapshot, legs []*Leg) (CallRecord, int) {
	rec := CallRecord(s.Head)
	rec.EndedAt, rec.Outcome, rec.EndedBy, rec.Cause = time.Time{}, "", "", 0
	rec.Legs, rec.Segments, rec.Continued = nil, nil, false
	if h, ok := e.histories[s.Call]; ok {
		rec.Legs, rec.Segments = slices.Clone(h.Legs), slices.Clone(h.Segments)
	} else if e.noHistory {
		rec.Continued = true
	} else if r, ok := e.cfg.Journal.(JournalReader); ok {
		ctx, cancel := e.lookup()
		hl, hs, found, err := r.History(ctx, s.Call)
		cancel()
		if err != nil {
			e.noHistory = true // the next call does not wait for it too
			rec.Continued = true
			e.log.Warn("could not read the history of an adopted call; the journal adds it later", "call", s.Call, "err", err)
		} else if found {
			rec.Legs, rec.Segments = hl, hs
		}
	}
	for _, l := range legs {
		l.index = slices.IndexFunc(rec.Legs, func(r LegRecord) bool { return r.Channel == l.Channel })
		if l.index < 0 {
			l.index = len(rec.Legs)
			rec.Legs = append(rec.Legs, LegRecord{})
		}
		if s.State == adoptTalking {
			l.bridge = asterisk.BridgeID(s.Bridge)
		}
	}
	if s.OpenSeg != nil {
		if s.Seg >= 0 && s.Seg < len(rec.Segments) && rec.Segments[s.Seg].Kind == s.OpenSeg.Kind &&
			rec.Segments[s.Seg].StartedAt.Equal(s.OpenSeg.StartedAt) {
			rec.Segments[s.Seg] = *s.OpenSeg
		} else {
			rec.Segments = append(rec.Segments, *s.OpenSeg)
			s.Seg = len(rec.Segments) - 1
		}
	} else if s.Seg >= len(rec.Segments) {
		s.Seg = -1
	}
	return rec, s.Seg
}

// AppTakeover is an application that can hand a call over a restart
// (#2016): a caller waiting in a queue. TakeoverSnapshot returns the
// destination that makes the application again, the little it needs to go
// on and the legs besides the caller that belong to it; ok is false while
// it cannot be handed over. Resume makes a fresh application of that
// destination go on with the caller (waiting in its holding bridge where it
// had one) and those legs.
type AppTakeover interface {
	Application
	TakeoverSnapshot() (ref Ref, state []byte, legs []*Leg, ok bool)
	Resume(c *Call, state []byte, legs []*Leg)
}

// adoptApp gives a call back to its application (AppTakeover). The caller
// may wait in a holding bridge, which must hold it still.
func (e *Engine) adoptApp(c *Call, s adoptSnapshot, legs []*Leg, app asterisk.Application) string {
	if s.HoldBridge != "" {
		id := asterisk.BridgeID(s.HoldBridge)
		if !slices.Contains(app.Bridges, id) {
			return "the holding bridge is gone"
		}
		ctx, cancel := e.command()
		br, err := e.port.Bridge(ctx, id)
		cancel()
		if silence(err) {
			return whyNoAnswer
		}
		if err != nil || !slices.Contains(br.Channels, c.caller.Channel) {
			return "the caller is not in the holding bridge"
		}
		c.holdBridge, c.holdBridgeAlive = id, true
		e.bridges[id] = c
	}
	if e.dests == nil {
		return "no destinations"
	}
	c.takingOver = true
	a, err := e.dests.Application(c, *s.App)
	c.takingOver = false
	if errors.Is(err, ErrNotReady) {
		return whyNotReady
	}
	if err != nil || a == nil {
		return "the application cannot be made again"
	}
	t, ok := a.(AppTakeover)
	if !ok {
		return "the application cannot take the call over"
	}
	if s.CallState != "" {
		c.state = s.CallState
	}
	c.app = t
	c.Logger().Info("took over a call in its application at the start", "app", t.Name(), "legs", len(legs)-1)
	t.Resume(c, s.AppState, legs[1:])
	if !c.ended {
		c.dirty = true
		c.publish(LiveCallChanged)
		c.save()
	}
	return ""
}

// unadopt forgets a call whose adoption failed half way.
func (e *Engine) unadopt(c *Call) {
	delete(e.calls, c.ID)
	e.order = slices.DeleteFunc(e.order, func(o *Call) bool { return o == c })
	for _, l := range c.legs {
		if e.legs[l.Channel] == l {
			delete(e.legs, l.Channel)
		}
	}
	for id, o := range e.bridges {
		if o == c {
			delete(e.bridges, id)
		}
	}
}

// RingTakeover is an application that rings an extension's devices and can
// hand its ringing over a restart (#2016): RingExtension, and the status
// ringer of package forwarding.
type RingTakeover interface {
	Application
	// RingingLegs returns the legs that ring and when the ring time ends;
	// ok is false outside the plain ringing of devices (a winner, a
	// decline, a mobile, an announcement).
	RingingLegs() (legs []*Leg, ends time.Time, ok bool)
	// TakeOver makes a fresh application of the same destination go on
	// with legs that ring already, as if it had dialled them, until ends: a
	// leg that is up wins at once. Its Leave ends the ringing tone the
	// caller may hear (StopRingingCaller).
	TakeOver(c *Call, legs []*Leg, ends time.Time)
}

// RingsFor is a RingTakeover a destination makes, which says which one.
type RingsFor interface {
	RingsFor() Ref
}

// adoptedRing is the application of a call that rang at the start: an
// extension's devices, or an emergency call's lines. The first leg that
// answers is connected and the others stop as answered elsewhere; the
// caller's hang-up ends the call. An extension's call whose ring time runs
// out, or whose devices all fail, goes on as one nobody answered (to the
// voicemail box where there is one); an emergency call whose lines all
// fail ends, so the caller can dial again, unless others may be left (untold,
// unsaved).
type adoptedRing struct {
	extension string
	winner    *Leg
	noAnswer  bool
	// untold is an emergency call whose state Asterisk did not tell: its lines, and
	// whether a hang-up of the one it is on is out (#3334).
	untold bool
	// unsaved is one nothing was saved of: when its lines fail, others may be left.
	unsaved bool
}

// connect connects the caller to the line that answered. When nobody could tell
// whether a hang-up of it is out, it counts as out from now on.
func (a *adoptedRing) connect(c *Call, leg *Leg) {
	a.winner = leg
	if !a.untold || !leg.onTrunk {
		c.Connect(leg)
		return
	}
	leg.hangupLost, leg.hangupAt = true, c.e.now()
	c.connectUnsure(&unsureLine{leg: leg, place: &adoptDial{EmergencyDial: true}, untold: true})
}

func (*adoptedRing) Name() string { return "adopted_ring" }

func (*adoptedRing) Enter(*Call) {}

func (a *adoptedRing) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if leg == nil {
		return
	}
	if leg == c.caller {
		if leg.Gone {
			c.End(OutcomeCancelled, EndedByCaller, asterisk.CauseNormal)
		}
		return
	}
	if leg.State == LegUp && !leg.Gone && a.winner == nil {
		a.connect(c, leg)
		return
	}
	if !leg.Gone {
		if _, ok := ev.(asterisk.ChannelStateChange); ok && leg.State == LegRinging && a.extension != "" {
			c.SetRinging(a.extension)
		}
		return
	}
	for _, l := range c.legs {
		if l != c.caller && !l.Gone {
			return
		}
	}
	if !c.rec.Emergency {
		c.GiveUp(OutcomeNoAnswer, asterisk.CauseNoAnswer)
		return
	}
	if a.untold || a.unsaved {
		// Its route is built anew: the caller may have lines left
		if o := c.e.dialAgainAt(c, &adoptDial{EmergencyDial: true}, leg); o.leg != nil || len(o.d.Trunks) > 0 {
			o.cut = leg
			c.Enter(o)
			return
		}
	}
	cause := leg.Cause
	if cause == 0 {
		cause = asterisk.CauseNormal
	}
	c.End(OutcomeFailed, EndedBySystem, cause)
}

func (a *adoptedRing) Timer(c *Call, name string) {
	if name == recheckTimer {
		others := slices.DeleteFunc(slices.Clone(c.legs), func(l *Leg) bool { return l == c.caller })
		c.askAgain(others, func() bool { return c.app == Application(a) && a.winner == nil }, func(l *Leg) { a.Event(c, l, nil) }, func(silent bool) {
			if silent {
				c.After(recheckTimer, recheckEvery)
			}
		})
		return
	}
	if name != "ring" {
		return
	}
	a.noAnswer = true
	c.GiveUp(OutcomeNoAnswer, asterisk.CauseNoAnswer)
}

// Leave stops the ringing tone and the legs that still ring.
func (a *adoptedRing) Leave(c *Call) {
	c.StopRingingCaller()
	for _, l := range c.legs {
		if l == c.caller || l == a.winner || l.Gone {
			continue
		}
		switch {
		case a.winner != nil:
			c.Hangup(l, asterisk.CauseAnsweredElsewhere, LegAnsweredElsewhere)
		case a.noAnswer:
			c.Hangup(l, asterisk.CauseNormal, LegNoAnswer)
		default:
			c.Hangup(l, asterisk.CauseNormal, LegCancelled)
		}
	}
}

// adoptBridgeKept reports whether the orphan clean-up must leave a bridge:
// one that holds a channel of an emergency call or of a takeover that waits.
func (e *Engine) adoptBridgeKept(ctx context.Context, id asterisk.BridgeID) bool {
	br, err := e.port.Bridge(ctx, id)
	if errors.Is(err, asterisk.ErrNotFound) {
		return false
	}
	if err != nil {
		return true
	}
	for _, ch := range br.Channels {
		if e.heldChans[ch] || e.unmarked[ch] || e.isEmergencyChannel(ch) {
			return true
		}
	}
	return false
}
