package engine

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Outcome is how a call ended.
type Outcome string

// The outcomes.
const (
	// OutcomeAnswered: someone answered; the call ended after talking.
	OutcomeAnswered Outcome = "answered"
	// OutcomeCancelled: the caller hung up before anyone answered.
	OutcomeCancelled Outcome = "cancelled"
	// OutcomeNoAnswer: nobody answered within the ring time.
	OutcomeNoAnswer Outcome = "no_answer"
	// OutcomeBusy: every device that could take the call was busy or
	// declined.
	OutcomeBusy Outcome = "busy"
	// OutcomeUnavailable: the callee has no device that could ring.
	OutcomeUnavailable Outcome = "unavailable"
	// OutcomeUnknownNumber: the dialled number leads nowhere.
	OutcomeUnknownNumber Outcome = "unknown_number"
	// OutcomeBridgeRefused: the number exists, but a call over the bridge
	// it came in on does not reach it (Trunk.reaches).
	OutcomeBridgeRefused Outcome = "bridge_refused"
	// OutcomeSelfCall: the caller dialled their own extension.
	OutcomeSelfCall Outcome = "self_call"
	// OutcomeNoRoute: the engine has no way to handle this kind of call
	// yet.
	OutcomeNoRoute Outcome = "no_route"
	// OutcomeCannotHide: the call was to go out with the number hidden,
	// and no line that would take it can hide it (DecideCannotHide).
	OutcomeCannotHide Outcome = "cannot_hide"
	// OutcomeFailed: Asterisk refused or the engine could not go on.
	OutcomeFailed Outcome = "failed"
	// OutcomeBlocked: the number is on a block list, or an outside number
	// lies in a refused range.
	OutcomeBlocked Outcome = "blocked"
	// OutcomeBarred: the extension may not call such numbers.
	OutcomeBarred Outcome = "barred"
	// OutcomeTrunksFailed: every trunk the call could take failed or was
	// full.
	OutcomeTrunksFailed Outcome = "trunks_failed"
	// OutcomeFeature: the caller dialled a feature code, such as a status
	// change, and the feature ran.
	OutcomeFeature Outcome = "feature"
	// OutcomeNothingToPickUp: a pickup code found no call ringing where it
	// looked.
	OutcomeNothingToPickUp Outcome = "nothing_to_pick_up"
	// OutcomePickupRefused: a pickup code named an extension whose calls
	// the caller may not pick up.
	OutcomePickupRefused Outcome = "pickup_refused"
	// OutcomeFailsafe: the engine had no directory or routing data and
	// handed the call to Asterisk's failsafe, which passes emergency
	// numbers and refuses the rest.
	OutcomeFailsafe Outcome = "failsafe"
	// OutcomeInterrupted: the server stopped while the call ran; the
	// record ends where it last knew the call (#1470).
	OutcomeInterrupted Outcome = "interrupted"
)

// Direction says where a call comes from and goes to.
type Direction string

// The directions.
const (
	DirectionInternal  Direction = "internal"
	DirectionInbound   Direction = "inbound"
	DirectionOutbound  Direction = "outbound"
	DirectionEmergency Direction = "emergency"
)

// EndedBy says who ended a call.
type EndedBy string

// Who ends calls.
const (
	EndedByCaller EndedBy = "caller"
	EndedByCallee EndedBy = "callee"
	EndedBySystem EndedBy = "system"
)

// LegResult is how one leg ended.
type LegResult string

// The leg results.
const (
	LegAnswered          LegResult = "answered"
	LegAnsweredElsewhere LegResult = "answered_elsewhere"
	// LegDeclinedElsewhere: another device of the same person declined the
	// call, which declines it for all of them (docs/own-devices.md).
	LegDeclinedElsewhere LegResult = "declined_elsewhere"
	LegBusy              LegResult = "busy"
	LegRejected          LegResult = "rejected"
	LegNoAnswer          LegResult = "no_answer"
	LegUnavailable       LegResult = "unavailable"
	LegCancelled         LegResult = "cancelled"
	LegFailed            LegResult = "failed"
	LegHungUp            LegResult = "hung_up"
	// LegLineLost: the other side of an answered call over a line did not
	// answer any more, or knew no such call: it was gone without ending the
	// call (#2959).
	LegLineLost LegResult = "line_lost"
	// LegTransferUnsupported: the leg's phone transferred the call, which
	// the engine does not do yet; the call ended there.
	LegTransferUnsupported LegResult = "transfer_unsupported"
	// LegFailsafe: the engine could not route the call and handed the
	// channel to Asterisk's failsafe dialplan.
	LegFailsafe LegResult = "failsafe"
)

// Party is one side of a call in the journal.
type Party struct {
	ExtensionID string `json:"extension_id,omitempty"`
	Extension   string `json:"extension,omitempty"`
	Name        string `json:"name,omitempty"`
	DeviceID    string `json:"device_id,omitempty"`
	// Number is the number as shown (caller) or dialled (callee).
	Number string `json:"number,omitempty"`
	// TrunkID is the trunk an outside party is reached through.
	TrunkID string `json:"trunk_id,omitempty"`
}

// CallRecord is one call as the journal keeps it. The engine saves it
// when the call starts, at each change and when it ends.
type CallRecord struct {
	ID        string
	Direction Direction
	// DepartmentID scopes who may read the call: the caller's extension's
	// department, or the DID's for an inbound call.
	DepartmentID string
	// TrunkID is the trunk the call came in on, else the one it went out
	// on; DID is the number it came in on, OutboundRuleID the rule that
	// sent it out.
	TrunkID        string
	DID            string
	OutboundRuleID string
	// InboundRuleID is the inbound rule that picked where the call from
	// outside went; empty when the number's own destination or the trunk's
	// default did (#538).
	InboundRuleID string
	// CallerIDReceived is the caller's number as the provider sent it;
	// CallerIDPresented what the call presented to the provider. Anonymous
	// is set when the caller's number was hidden.
	CallerIDReceived  string
	CallerIDPresented string
	Anonymous         bool
	Emergency         bool
	// HelpLine is set for a call to a help line of the country (decision
	// P86): the dialled number is stored nowhere, To has none.
	HelpLine   bool
	From       Party
	To         Party
	AnsweredBy *Party
	StartedAt  time.Time
	AnsweredAt time.Time // zero while nobody answered
	EndedAt    time.Time // zero while the call goes on
	Outcome    Outcome   // empty while the call goes on
	EndedBy    EndedBy
	Cause      asterisk.Cause
	Legs       []LegRecord
	Segments   []Segment
	// Trace is what the engine decided about the call since this server
	// has it (trace.go). It is in no webhook and no list: only the call's
	// own trace answers it.
	Trace []TraceStep
	// OutsideFor is who the call's outside legs count for in the call
	// limits against toll fraud: the extension's id, or "department:<id>"
	// for a DID or rule that points outside, or OutsideNobody without a
	// department; OutsideNumber is the outside number (E.164). Empty for a
	// call that never went out (#461).
	OutsideFor    string
	OutsideNumber string
	// EmergencyTime is how long the answered call talked with the
	// emergency service: all of its talk for a dialled emergency number,
	// the stretch after a transfer, join or merge to one until the service
	// left. The daily minutes leave it out.
	EmergencyTime time.Duration
	// Continued: a server before this one had the call too, and what the journal
	// said of it then is not in Legs and Segments. The journal puts it before
	// them (CallHistory.With).
	Continued bool
}

// LegRecord is one channel of a call.
type LegRecord struct {
	Channel     asterisk.ChannelID
	Role        LegRole
	ExtensionID string
	DeviceID    string
	TrunkID     string
	Number      string
	StartedAt   time.Time
	RingingAt   time.Time
	AnsweredAt  time.Time
	EndedAt     time.Time
	Result      LegResult
	Cause       asterisk.Cause
	// OutsideFor is set for an outside leg that counts by itself in the
	// call limits, beside the call's own OutsideFor: one a party added or
	// merged into the call (#2669). OutsideNumber is its number (E.164)
	// and OutsideTime how long it was in the call, zero until it left.
	OutsideFor    string
	OutsideNumber string
	OutsideTime   time.Duration
}

// Segment is one stretch of a call: ringing an extension, talking to a device,
// and later waiting in a queue or listening to a menu.
type Segment struct {
	Kind        string // ring, talk, dial (an outside number), hours, ivr, queue, queue_offer
	ExtensionID string
	DeviceID    string
	TrunkID     string
	StartedAt   time.Time
	EndedAt     time.Time
	Result      string
	// Target is what the segment was about, such as the IVR menu or the
	// office hours a call went through; empty for ring and talk.
	Target Ref
	// Detail is what happened there in a word the kind defines, such as
	// the keys a caller pressed in a menu.
	Detail string
	// RecordingID names the recording of a "recording" segment (a span
	// recorded to one file) and of a "recording_paused" segment in it.
	RecordingID string
}

// Ended reports whether the call is over.
func (r CallRecord) Ended() bool { return !r.EndedAt.IsZero() }

// RingDuration is how long the caller waited: from the start to the
// answer, or to the end when nobody answered.
func (r CallRecord) RingDuration() time.Duration {
	switch {
	case !r.AnsweredAt.IsZero():
		return r.AnsweredAt.Sub(r.StartedAt)
	case !r.EndedAt.IsZero():
		return r.EndedAt.Sub(r.StartedAt)
	}
	return 0
}

// TalkDuration is how long the call was answered.
func (r CallRecord) TalkDuration() time.Duration {
	if r.AnsweredAt.IsZero() || r.EndedAt.IsZero() {
		return 0
	}
	return r.EndedAt.Sub(r.AnsweredAt)
}

// clone returns a deep copy.
func (r CallRecord) clone() CallRecord {
	c := r
	if r.AnsweredBy != nil {
		p := *r.AnsweredBy
		c.AnsweredBy = &p
	}
	c.Legs = append([]LegRecord(nil), r.Legs...)
	c.Segments = append([]Segment(nil), r.Segments...)
	c.Trace = append([]TraceStep(nil), r.Trace...)
	return c
}

// FormatTime writes a time the way NeoPBX writes every timestamp: RFC
// 3339 in UTC with milliseconds and Z. The zero time gives "".
func FormatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

type callJSON struct {
	ID                string        `json:"id"`
	Direction         Direction     `json:"direction"`
	DepartmentID      string        `json:"department_id"`
	TrunkID           string        `json:"trunk_id"`
	DID               string        `json:"did"`
	OutboundRuleID    string        `json:"outbound_rule_id"`
	CallerIDReceived  string        `json:"caller_id_received"`
	CallerIDPresented string        `json:"caller_id_presented"`
	Anonymous         bool          `json:"anonymous"`
	Emergency         bool          `json:"emergency"`
	HelpLine          bool          `json:"help_line"`
	From              Party         `json:"from"`
	To                Party         `json:"to"`
	AnsweredBy        *Party        `json:"answered_by"`
	StartedAt         string        `json:"started_at"`
	AnsweredAt        *string       `json:"answered_at"`
	EndedAt           *string       `json:"ended_at"`
	RingMS            int64         `json:"ring_ms"`
	TalkMS            int64         `json:"talk_ms"`
	Outcome           *Outcome      `json:"outcome"`
	EndedBy           *EndedBy      `json:"ended_by"`
	Cause             int           `json:"cause"`
	Legs              []legJSON     `json:"legs"`
	Segments          []segmentJSON `json:"segments"`
}

type legJSON struct {
	Channel     string  `json:"channel_id"`
	Role        string  `json:"role"`
	ExtensionID string  `json:"extension_id,omitempty"`
	DeviceID    string  `json:"device_id,omitempty"`
	TrunkID     string  `json:"trunk_id,omitempty"`
	Number      string  `json:"number,omitempty"`
	StartedAt   string  `json:"started_at"`
	RingingAt   *string `json:"ringing_at"`
	AnsweredAt  *string `json:"answered_at"`
	EndedAt     *string `json:"ended_at"`
	Result      string  `json:"result,omitempty"`
	Cause       int     `json:"cause"`
}

type segmentJSON struct {
	Kind        string  `json:"kind"`
	ExtensionID string  `json:"extension_id,omitempty"`
	DeviceID    string  `json:"device_id,omitempty"`
	TrunkID     string  `json:"trunk_id,omitempty"`
	TargetKind  string  `json:"target_kind,omitempty"`
	TargetID    string  `json:"target_id,omitempty"`
	StartedAt   string  `json:"started_at"`
	EndedAt     *string `json:"ended_at"`
	Result      string  `json:"result,omitempty"`
	Detail      string  `json:"detail,omitempty"`
	RecordingID string  `json:"recording_id,omitempty"`
}

func optTime(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := FormatTime(t)
	return &s
}

// MarshalJSON writes the record with NeoPBX's formats: snake_case names,
// timestamps from FormatTime, null for what has not happened, durations
// in whole milliseconds.
func (r CallRecord) MarshalJSON() ([]byte, error) {
	j := callJSON{
		ID:                r.ID,
		Direction:         r.Direction,
		DepartmentID:      r.DepartmentID,
		TrunkID:           r.TrunkID,
		DID:               r.DID,
		OutboundRuleID:    r.OutboundRuleID,
		CallerIDReceived:  r.CallerIDReceived,
		CallerIDPresented: r.CallerIDPresented,
		Anonymous:         r.Anonymous,
		Emergency:         r.Emergency,
		HelpLine:          r.HelpLine,
		From:              r.From,
		To:                r.To,
		AnsweredBy:        r.AnsweredBy,
		StartedAt:         FormatTime(r.StartedAt),
		AnsweredAt:        optTime(r.AnsweredAt),
		EndedAt:           optTime(r.EndedAt),
		RingMS:            r.RingDuration().Milliseconds(),
		TalkMS:            r.TalkDuration().Milliseconds(),
		Cause:             int(r.Cause),
		Legs:              []legJSON{},
		Segments:          []segmentJSON{},
	}
	if r.Outcome != "" {
		o := r.Outcome
		j.Outcome = &o
	}
	if r.EndedBy != "" {
		e := r.EndedBy
		j.EndedBy = &e
	}
	for _, l := range r.Legs {
		j.Legs = append(j.Legs, legJSON{
			Channel: string(l.Channel), Role: string(l.Role), ExtensionID: l.ExtensionID, DeviceID: l.DeviceID,
			TrunkID: l.TrunkID, Number: l.Number,
			StartedAt: FormatTime(l.StartedAt), RingingAt: optTime(l.RingingAt),
			AnsweredAt: optTime(l.AnsweredAt), EndedAt: optTime(l.EndedAt),
			Result: string(l.Result), Cause: int(l.Cause),
		})
	}
	for _, s := range r.Segments {
		j.Segments = append(j.Segments, segmentJSON{
			Kind: s.Kind, ExtensionID: s.ExtensionID, DeviceID: s.DeviceID, TrunkID: s.TrunkID,
			TargetKind: string(s.Target.Kind), TargetID: s.Target.ID,
			StartedAt: FormatTime(s.StartedAt), EndedAt: optTime(s.EndedAt), Result: s.Result, Detail: s.Detail, RecordingID: s.RecordingID,
		})
	}
	return json.Marshal(j)
}

// Journal keeps the call records. Save is called from the engine's loop
// with the whole current record each time; it replaces the earlier
// version of the same call. It must be quick.
type Journal interface {
	Save(ctx context.Context, rec CallRecord) error
}

// JournalFlusher is a Journal whose Save only queues the record: Flush waits
// until every queued one is stored.
type JournalFlusher interface {
	Flush(ctx context.Context) error
}

// MemoryJournal is a Journal in memory. It is safe for use from several
// goroutines.
type MemoryJournal struct {
	mu    sync.Mutex
	order []string
	calls map[string]CallRecord
	saves int
}

// NewMemoryJournal returns an empty journal.
func NewMemoryJournal() *MemoryJournal {
	return &MemoryJournal{calls: map[string]CallRecord{}}
}

var _ Journal = (*MemoryJournal)(nil)

// Save stores a copy of the record.
func (j *MemoryJournal) Save(_ context.Context, rec CallRecord) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	old, ok := j.calls[rec.ID]
	if !ok {
		j.order = append(j.order, rec.ID)
	}
	rec = rec.clone()
	if rec.Continued {
		rec.Legs, rec.Segments = CallHistory{old.Legs, old.Segments}.With(rec.Legs, rec.Segments)
	}
	j.calls[rec.ID] = rec
	j.saves++
	return nil
}

// History gives back a call's legs and segments (JournalReader).
func (j *MemoryJournal) History(_ context.Context, id string) ([]LegRecord, []Segment, bool, error) {
	rec, ok := j.Get(id)
	if !ok {
		return nil, nil, false, nil
	}
	return slices.Clone(rec.Legs), slices.Clone(rec.Segments), true, nil
}

// Get returns the latest version of a call.
func (j *MemoryJournal) Get(id string) (CallRecord, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	r, ok := j.calls[id]
	return r.clone(), ok
}

// All returns every call in the order they started.
func (j *MemoryJournal) All() []CallRecord {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]CallRecord, 0, len(j.order))
	for _, id := range j.order {
		out = append(out, j.calls[id].clone())
	}
	return out
}
