package recording

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A recording that runs at a server restart goes on in Asterisk: the
// bridge or the snoop channels keep writing the same files. The recorder
// keeps what a fresh server needs to go on with it in the call's adoption
// snapshot (engine.CompanionTakeover), so the new server neither plays the
// notice again nor starts a second recording, and the one file covers the
// whole call (#2016).

// takeoverState is the recorder's part of the adoption snapshot. It does
// not grow with the call: the pauses so far are read back from the
// journal's recording_paused segments.
type takeoverState struct {
	Span       *takeoverSpan `json:"span,omitempty"`
	Reason     string        `json:"reason,omitempty"`
	RuleID     string        `json:"rule,omitempty"`
	By         string        `json:"by,omitempty"`
	Account    int64         `json:"account,omitempty"`
	Announced  bool          `json:"announced,omitempty"`
	Stopped    bool          `json:"stopped,omitempty"`
	Objected   bool          `json:"objected,omitempty"`
	AutoTried  bool          `json:"auto_tried,omitempty"`
	FlowTried  bool          `json:"flow_tried,omitempty"`
	CarryPause bool          `json:"carry_pause,omitempty"`
	CalledBack string        `json:"called_back,omitempty"`
	Held       *heldState    `json:"held,omitempty"`
	// Stopping are the recordings whose stop is out or failed: the new
	// server asks again, as for a stuck one.
	Stopping []string `json:"stopping,omitempty"`
	// Restart: new parties wait for the old recording's stop.
	Restart bool `json:"restart,omitempty"`
	// Secret: the tracks are silent because a door's code goes out.
	Secret bool `json:"secret,omitempty"`
}

type heldState struct {
	Reason  string `json:"reason"`
	By      string `json:"by,omitempty"`
	RuleID  string `json:"rule,omitempty"`
	Account int64  `json:"account,omitempty"`
}

type takeoverSpan struct {
	ID        string          `json:"id"`
	Segment   int             `json:"seg"`
	PauseSeg  int             `json:"pause_seg"`
	Paused    bool            `json:"paused,omitempty"`
	PausedAt  time.Time       `json:"paused_at,omitzero"`
	Start     time.Time       `json:"start"`
	Key       string          `json:"key"`
	Stereo    bool            `json:"stereo,omitempty"`
	Retention int             `json:"retention,omitempty"`
	Unsaved   bool            `json:"unsaved,omitempty"`
	Tracks    []takeoverTrack `json:"tracks"`
}

type takeoverTrack struct {
	Name    string          `json:"name"`
	Snoop   string          `json:"snoop,omitempty"`
	Leg     string          `json:"leg,omitempty"` // the channel of the party a stereo track holds
	Started time.Time       `json:"started,omitzero"`
	Asked   bool            `json:"asked,omitempty"`
	AskedAt time.Time       `json:"asked_at,omitzero"`
	Done    bool            `json:"done,omitempty"`
	Pieces  []takeoverPiece `json:"pieces,omitempty"`
	Part    int             `json:"part,omitempty"`
}

type takeoverPiece struct {
	Name    string    `json:"name"`
	Started time.Time `json:"started,omitzero"`
}

var _ engine.CompanionTakeover = (*recorder)(nil)

// TakeoverSnapshot is the recorder's state for a fresh server. An
// announcement that plays is left out: the new server's recorder decides
// anew and plays it again.
func (r *recorder) TakeoverSnapshot(c *engine.Call) (json.RawMessage, bool) {
	if r.pending != nil {
		return nil, false
	}
	s := takeoverState{Reason: r.reason, RuleID: r.ruleID, By: r.by, Account: r.account, Announced: r.announced,
		Stopped: r.stopped, Objected: r.objected, AutoTried: r.autoTried, FlowTried: r.flowTried, CarryPause: r.carryPause,
		CalledBack: string(r.calledBack), Secret: r.secret}
	if r.restart != nil {
		// New parties wait for the old recording's stop: the new server
		// decides about them as at an answer
		s.AutoTried, s.FlowTried, s.Restart = false, false, true
	}
	if h := r.held; h != nil {
		s.Held = &heldState{Reason: h.reason, By: h.by, RuleID: h.ruleID, Account: h.account}
	}
	for name := range r.stopping {
		s.Stopping = append(s.Stopping, name)
	}
	s.Stopping = append(s.Stopping, r.stuck...)
	if sp := r.span; sp != nil {
		ts := &takeoverSpan{ID: sp.id, Segment: sp.segment, PauseSeg: sp.pauseSeg, Paused: sp.paused, PausedAt: sp.pausedAt,
			Start: sp.start, Key: sp.key, Stereo: sp.stereo, Retention: sp.retention, Unsaved: sp.unsaved}
		for _, t := range sp.tracks {
			tt := takeoverTrack{Name: t.name, Snoop: string(t.snoop), Started: t.started, Asked: t.asked, AskedAt: t.askedAt,
				Done: t.done, Part: t.part}
			if t.leg != nil {
				tt.Leg = string(t.leg.Channel)
			}
			for _, p := range t.earlier {
				tt.Pieces = append(tt.Pieces, takeoverPiece{Name: p.name, Started: p.started})
			}
			ts.Tracks = append(ts.Tracks, tt)
		}
		s.Span = ts
	}
	b, err := json.Marshal(s)
	if err != nil {
		return nil, false
	}
	return b, true
}

// Resume takes the recorder's state over on a call a fresh server adopted:
// the running recording goes on in its file, its segment in the journal is
// open again, and the service waits for its end as for its own.
func (r *recorder) Resume(c *engine.Call, state json.RawMessage) {
	var s takeoverState
	if json.Unmarshal(state, &s) != nil {
		return
	}
	r.reason, r.ruleID, r.by, r.account = s.Reason, s.RuleID, s.By, s.Account
	r.announced, r.stopped, r.objected = s.Announced, s.Stopped, s.Objected
	r.autoTried, r.flowTried, r.carryPause = s.AutoTried, s.FlowTried, s.CarryPause
	r.calledBack = asterisk.ChannelID(s.CalledBack)
	if h := s.Held; h != nil {
		r.held = &heldStart{reason: h.Reason, by: h.By, ruleID: h.RuleID, account: h.Account}
	}
	// A stop that was out at the restart is asked again; new parties
	// that waited for it are decided about once it is answered
	if s.Restart {
		r.restart = &restartAfterStop{}
	}
	if len(s.Stopping) > 0 {
		if r.stopping == nil {
			r.stopping, r.tries = map[string]bool{}, map[string]int{}
		}
		r.stuck = append(r.stuck, s.Stopping...)
		r.retryStuck(c)
	}
	if s.Span == nil {
		return
	}
	ts := s.Span
	if !r.svc.spanOfCall(ts, c.ID) {
		c.Logger().Warn("the recording in the call's snapshot is not the call's; it is not taken over")
		return
	}
	sp := &span{id: ts.ID, segment: ts.Segment, pauseSeg: ts.PauseSeg, paused: ts.Paused, pausedAt: ts.PausedAt,
		start: ts.Start, key: ts.Key, stereo: ts.Stereo, retention: ts.Retention, unsaved: ts.Unsaved}
	parties := c.Parties()
	for _, tt := range ts.Tracks {
		t := &trackState{name: tt.Name, snoop: asterisk.ChannelID(tt.Snoop), started: tt.Started, asked: tt.Asked, askedAt: tt.AskedAt,
			done: tt.Done, part: tt.Part}
		for _, p := range tt.Pieces {
			t.earlier = append(t.earlier, piece{name: p.Name, started: p.Started})
		}
		if tt.Leg != "" {
			for _, l := range parties {
				if string(l.Channel) == tt.Leg {
					t.leg = l
				}
			}
		}
		if t.snoop != "" && !c.AdoptSnoopFor(r, t.snoop) {
			// The snoop channel is gone and its recording with it
			t.snoop, t.done = "", true
		}
		if t.asked && !t.done {
			c.AdoptRecordingFor(r, t.name)
		}
		sp.tracks = append(sp.tracks, t)
	}
	// The window of a few milliseconds after a track was asked for, before
	// its RecordingStarted reached the old server (#2140): the track starts
	// when it was asked for, and a paused span mutes it as RecordingStarted
	// would have. A snoop channel whose StasisStart fell into the restart
	// gets its recording now.
	for _, t := range sp.tracks {
		switch {
		case t.done:
		case t.asked && t.started.IsZero() && !t.askedAt.IsZero():
			t.started = t.askedAt
			if sp.paused {
				r.svc.mute(t.name, true)
			}
		case !t.asked && t.snoop != "":
			// Its RecordingStarted comes to this server, which mutes it
			// when the span is paused.
			r.recordSnoop(c, t)
		case s.Secret && !sp.paused:
			// The server that sent a door's code is gone with the end of
			// its silence, and the code is out by now
			r.svc.mute(t.name, false)
		}
	}
	// The journal's segments of the span: open again, or new when the
	// journal had no history of the call
	rec := c.Record()
	mine := func(i int, kind string) bool {
		return i >= 0 && i < len(rec.Segments) && rec.Segments[i].Kind == kind && rec.Segments[i].RecordingID == sp.id
	}
	if mine(sp.segment, "recording") {
		c.UpdateSpan(sp.segment, func(s *engine.Segment) { s.EndedAt, s.Result = time.Time{}, "" })
	} else {
		sp.segment = c.AddSpan(engine.Segment{Kind: "recording", RecordingID: sp.id, ExtensionID: r.by, StartedAt: sp.start})
	}
	if sp.paused {
		if mine(sp.pauseSeg, "recording_paused") {
			c.UpdateSpan(sp.pauseSeg, func(s *engine.Segment) { s.EndedAt, s.Result = time.Time{}, "" })
		} else {
			sp.pauseSeg = c.AddSpan(engine.Segment{Kind: "recording_paused", RecordingID: sp.id, ExtensionID: r.by, StartedAt: sp.pausedAt})
		}
	}
	for i, seg := range c.Record().Segments {
		if i != sp.pauseSeg && seg.Kind == "recording_paused" && seg.RecordingID == sp.id && !seg.EndedAt.IsZero() {
			sp.pauses = append(sp.pauses, Pause{FromMS: seg.StartedAt.Sub(sp.start).Milliseconds(), ToMS: seg.EndedAt.Sub(sp.start).Milliseconds()})
		}
	}
	r.span = sp
	m := adopted{started: r.startedSpan(c, sp, c.Parties())}
	m.RetentionDays, m.saved = ts.Retention, true
	for _, t := range sp.tracks {
		if t.done {
			m.done = append(m.done, t.name)
		}
		for _, p := range t.earlier {
			m.done = append(m.done, p.name)
		}
	}
	r.svc.enqueue(m)
	c.Logger().Info("took over the call's running recording", "recording", sp.id, "tracks", len(sp.tracks))
}

// adopted is the message of a span a former server started and this one
// took over: the row is there or is made now, the service waits for its end. done are
// its tracks that finished before the restart.
type adopted struct {
	started
	done []string
}

// spanOfCall checks a span from a snapshot before the recorder takes it
// over: its id and names are the server's own, and its row is the call's, or
// missing when the server that started it could not write it.
func (s *Service) spanOfCall(ts *takeoverSpan, callID string) bool {
	if len(ts.ID) != 16 || strings.Trim(ts.ID, "0123456789abcdef") != "" {
		return false
	}
	own := NamePrefix + ts.ID + "-"
	for _, t := range ts.Tracks {
		if !strings.HasPrefix(t.Name, own) || (t.Snoop != "" && !strings.HasPrefix(t.Snoop, own)) {
			return false
		}
		for _, p := range t.Pieces {
			if !strings.HasPrefix(p.Name, own) {
				return false
			}
		}
	}
	if s.o.Store == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), rowWriteTimeout)
	defer cancel()
	var call string
	err := s.o.Store.QueryRow(ctx, `SELECT call_id FROM recordings WHERE id = ?`, ts.ID).Scan(&call)
	return err == nil && call == callID || ts.Unsaved && noRows(err) && s.neverWritten(ctx, ts.ID)
}
