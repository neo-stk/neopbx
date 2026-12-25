package recording

import (
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A recording that runs at a server restart goes on in Asterisk: the
// bridge or the snoop channels keep writing the same files. The recorder
// keeps what a fresh server needs to go on with it in the call's adoption
// snapshot (engine.CompanionTakeover), so the new server neither plays the
// notice again nor starts a second recording, and the one file covers the
// whole call (#2016). The snapshot goes to Asterisk after the recording's row
// and the call's journal are saved, so it may be older than they are: then
// they count, and before both what the people on the call were told (word, #2878).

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
	Lost      time.Duration   `json:"lost,omitempty"`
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
	Ended   time.Time       `json:"ended,omitzero"`
	Pieces  []takeoverPiece `json:"pieces,omitempty"`
	Part    int             `json:"part,omitempty"`
}

type takeoverPiece struct {
	Name    string    `json:"name"`
	Started time.Time `json:"started,omitzero"`
	Ended   time.Time `json:"ended,omitzero"`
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
			Start: sp.start, Key: sp.key, Stereo: sp.stereo, Retention: sp.retention, Unsaved: !sp.saved.Load(), Lost: sp.lost}
		for _, t := range sp.tracks {
			tt := takeoverTrack{Name: t.name, Snoop: string(t.snoop), Started: t.started, Asked: t.asked, AskedAt: t.askedAt,
				Done: t.done, Ended: t.ended, Part: t.part}
			if t.leg != nil {
				tt.Leg = string(t.leg.Channel)
			}
			for _, p := range t.earlier {
				tt.Pieces = append(tt.Pieces, takeoverPiece{Name: p.name, Started: p.started, Ended: p.ended})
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
	r.takeWord(c)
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
	is, w := spanForeign, (*spanWord)(nil)
	if spanNames(ts) {
		w = readSpan(c, ts.ID)
		is, _ = r.svc.verdictOf(ts.ID, c.ID, "", ts.Unsaved, w)
	}
	if (is == spanRuns || is == spanAsked) && r.word != nil && r.word.Stopped && r.word.Recording == ts.ID {
		is = spanEnded
	}
	switch is {
	case spanForeign:
		c.Logger().Warn("the recording in the call's snapshot is not the call's; it is not taken over")
		return
	case spanOver, spanEnded:
		c.Logger().Warn("the recording in the call's snapshot was to stop or is deleted; it is not taken over", "recording", ts.ID)
		if is == spanOver {
			r.refused = ts.ID
		} else if w != nil && w.End != nil {
			r.left = w
		}
		for _, tt := range ts.Tracks {
			if tt.Asked && !tt.Done {
				r.stopLater(c, tt.Name)
			}
			if tt.Snoop != "" && c.AdoptSnoopFor(r, asterisk.ChannelID(tt.Snoop)) {
				c.HangupSnoop(asterisk.ChannelID(tt.Snoop))
			}
		}
		return
	}
	sp := &span{id: ts.ID, segment: ts.Segment, start: ts.Start, key: ts.Key, stereo: ts.Stereo, retention: ts.Retention, saved: new(atomic.Bool), lost: ts.Lost}
	sp.saved.Store(!ts.Unsaved)
	silent := false
	sp.paused, sp.pausedAt, sp.pauseSeg, silent = r.pausedNow(c, ts)
	if w := r.word; w != nil && w.Quiet.After(c.Now()) {
		// A door's code may still go out: silent until it is over
		r.secret, r.quiet = true, w.Quiet
		c.TonesUntil(w.Quiet)
	}
	parties := c.Parties()
	for _, tt := range ts.Tracks {
		t := &trackState{name: tt.Name, snoop: asterisk.ChannelID(tt.Snoop), started: tt.Started, asked: tt.Asked, askedAt: tt.AskedAt,
			done: tt.Done, ended: tt.Ended, part: tt.Part}
		for _, p := range tt.Pieces {
			t.earlier = append(t.earlier, piece{name: p.Name, started: p.Started, ended: p.Ended})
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
	// failed: Asterisk did not silence a paused recording, or keeps one silent
	// that goes on. One nobody had silenced needs no unmute.
	failed, silenced := false, r.worded || ts.Paused || s.Secret
	for _, t := range sp.tracks {
		switch {
		case t.done:
		case t.asked && t.started.IsZero() && !t.askedAt.IsZero():
			// Silent already when the former server heard of the start
			err := r.svc.setMute(t.name, false)
			unmuted := err == nil || errors.Is(err, asterisk.ErrNotFound)
			if err != nil && c.Unconfirmed(t.name) {
				// It may still begin: RecordingStarted says when
				c.AwaitRecording(t.name, t.snoop)
				continue
			}
			t.started = t.askedAt
			if (sp.paused || r.secret) && (!unmuted || !r.svc.mute(t.name, true)) {
				failed = true
			}
		case t.asked && sp.paused && !silent && !r.secret:
			// The former server may have stopped right before the mute; one
			// that is muted twice is heard again, so not when the unmute failed
			if !r.svc.mute(t.name, false) || !r.svc.mute(t.name, true) {
				failed = true
			}
		case t.asked && !sp.paused && !r.secret:
			// Resumed since the snapshot, or silent for a door's code, which
			// is out by now
			if r.svc.setMute(t.name, false) != nil && silenced {
				failed = true
			}
		case !t.asked && t.snoop != "":
			// Its RecordingStarted comes to this server, which mutes it
			// when the span is paused.
			r.recordSnoop(c, t)
		}
	}
	// The journal's segments of the span: open again, or new when the
	// journal had no history of the call
	rec := c.Record()
	mine := func(i int, kind string) bool {
		return i >= 0 && i < len(rec.Segments) && rec.Segments[i].Kind == kind && rec.Segments[i].RecordingID == sp.id
	}
	if mine(sp.segment, "recording") {
		r.before = rec.Segments[sp.segment]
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
	sp.row = r.startedSpan(c, sp, c.Parties())
	if w != nil {
		sp.row = w.Start // as the span began
		sp.row.row = sp.saved
	}
	sp.row.RetentionDays, sp.row.saved = ts.Retention, true
	m := adopted{started: sp.row, asked: is == spanAsked}
	if is == spanAsked {
		// Nothing says for sure that it goes on: the database is asked beside
		// the step (catchUp). Without a word of it in Asterisk it ends when the
		// database does not answer either.
		r.unsure, r.unsaved, r.wordless = sp.id, ts.Unsaved, w == nil
		r.known = append(r.known, sp.id)
	}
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
	if failed {
		r.stopNow(c)
	}
}

// adopted is the message of a span a former server started and this one
// took over: the row is there or is made now, the service waits for its end. done are
// its tracks that finished before the restart.
type adopted struct {
	started
	done []string
	// asked: a checked message says whether it goes on.
	asked bool
}

// pauseResumed is the result of a pause somebody ended.
const pauseResumed = "resumed"

// lastPause is the last pause of a recording in the call's journal, -1 for
// none.
func lastPause(c *engine.Call, id string) (int, engine.Segment) {
	segs := c.Record().Segments
	for i := len(segs) - 1; i >= 0; i-- {
		if segs[i].Kind == "recording_paused" && segs[i].RecordingID == id {
			return i, segs[i]
		}
	}
	return -1, engine.Segment{}
}

// catchUp follows, once on a call a former server began, what that server
// saved after its last snapshot: somebody objected, a recording stopped, or
// one began that the snapshot does not name. Nobody could stop or pause that
// one, so it ends here, and the recording goes on in a new one as after a
// change of parties: everybody hears the announcement again.
func (r *recorder) catchUp(c *engine.Call) {
	if r.caughtUp || !c.Adopted() {
		return
	}
	r.caughtUp = true
	r.takeWord(c)
	var last engine.Segment
	for _, seg := range c.Record().Segments {
		if seg.Kind == "recording" {
			last = seg
		}
	}
	switch last.Result {
	case "objected", "not_agreed":
		r.objected = true
	case "stopped", "call_ended", ResultFax:
		r.stopped = r.stopped || r.span == nil
	case "failed":
		if last.EndedAt.Equal(last.StartedAt) {
			// It never ran, and the call said so: that holds until the parties change
			r.autoTried, r.flowTried = true, true
		}
	}
	var runs []started
	atStart := r.svc.atStart.Load()
	if atStart != nil {
		runs = slices.Clone(atStart.byCall[c.ID])
	}
	named := func(id string) bool { return slices.ContainsFunc(runs, func(m started) bool { return m.ID == id }) }
	if w := r.left; w != nil && !named(w.Start.ID) {
		runs = append(runs, w.Start) // its row was not written
	}
	q := look{span: r.unsure, call: c.ID, unsaved: r.unsaved, runs: atStart == nil}
	if id := last.RecordingID; r.span == nil && (last.Result == "" || last.Result == string(engine.OutcomeInterrupted)) && validSpanID(id) && !named(id) {
		// The journal does not say how it ended and its row does not run
		m := started{ID: id, At: last.StartedAt, Tracks: tracksOf(id)}
		w := readSpan(c, id)
		switch {
		case w != nil, last.StartedAt.IsZero(), id == r.refused:
			r.stopped = r.stopped || w == nil
			runs = append(runs, m)
		default:
			q.journal = id
			for _, name := range m.Tracks {
				r.stopLater(c, name)
			}
		}
	}
	if last.RecordingID == r.refused && last.Result == "parties_changed" {
		r.goOn(c, r.refused, restartAfterStop{})
	}
	r.endLeft(c, runs)
	if q.span == "" && q.journal == "" && !q.runs {
		return
	}
	// Nothing begins before it is known what runs, for a moment at most
	r.checking = r.span == nil
	r.tookOver = c.Now()
	answer, late := c.Later(), false
	q.answer = func(f lookedUp) {
		answer(func() {
			r.checked(c, q, f, late)
			late = f.err != nil
		})
	}
	r.svc.ask(q)
}

// tracksOf are the names the recordings of a span can have; Asterisk knows at
// most some of them.
func tracksOf(id string) []string {
	return []string{NamePrefix + id + "-m", NamePrefix + id + "-1", NamePrefix + id + "-2"}
}

// goOn has a recording that ended go on in a new one as after a change of
// parties.
func (r *recorder) goOn(c *engine.Call, id string, rs restartAfterStop) {
	r.announced, r.autoTried, r.flowTried = false, false, false
	if _, seg := lastPause(c, id); seg.RecordingID != "" && seg.Result != pauseResumed {
		r.carryPause = true
	}
	if len(r.stopping) > 0 {
		r.restart = &rs
	}
}

// checked takes the database's answer to what catchUp asked. late says that it
// did not answer at once.
func (r *recorder) checked(c *engine.Call, q look, f lookedUp, late bool) {
	r.checking = false
	taken := q.span != "" && r.span != nil && r.span.id == q.span
	switch {
	case f.err != nil:
		c.Logger().Error("the database does not say which recordings of the call run", "err", f.err)
		if taken && r.wordless {
			// Not recorded on without knowing
			r.giveUp(c)
		}
		r.stopped = r.stopped || q.journal != ""
		return
	case taken && !f.runs:
		r.giveUp(c)
	case taken:
		r.unsure = ""
	}
	if q.journal != "" && !late {
		if f.never {
			r.goOn(c, q.journal, restartAfterStop{anew: true})
		} else {
			r.stopped = true
		}
	}
	// Not one that began since
	r.endLeft(c, slices.DeleteFunc(f.running, func(m started) bool { return !m.At.Before(r.tookOver) }))
}

// giveUp ends a recording that was taken over and does not go on: it was
// stopped or deleted before, or nobody can say. Its row has its end.
func (r *recorder) giveUp(c *engine.Call) {
	sp := r.span
	c.Logger().Warn("the recording that was taken over was to stop or is deleted; it ends", "recording", sp.id)
	r.span, r.refused, r.unsure = nil, sp.id, ""
	for _, t := range sp.tracks {
		if t.asked && !t.done {
			r.stopLater(c, t.name)
		}
		if t.snoop != "" {
			c.HangupSnoop(t.snoop)
		}
	}
	before, now := r.before, c.Now()
	c.UpdateSpan(sp.segment, func(s *engine.Segment) {
		if s.EndedAt, s.Result = before.EndedAt, before.Result; before.EndedAt.IsZero() {
			s.EndedAt, s.Result = now, string(engine.OutcomeInterrupted)
		}
	})
	if sp.paused {
		c.UpdateSpan(sp.pauseSeg, func(s *engine.Segment) { s.EndedAt, s.Result = now, string(engine.OutcomeInterrupted) })
	}
	r.svc.enqueue(checked{ID: sp.id})
	if before.Result == "parties_changed" {
		r.goOn(c, sp.id, restartAfterStop{})
		return
	}
	r.stopped = true
}

// endLeft ends recordings of the call that run and that nobody could stop.
func (r *recorder) endLeft(c *engine.Call, runs []started) {
	for _, m := range runs {
		if r.span != nil && r.span.id == m.ID || m.ID == r.refused || slices.Contains(r.known, m.ID) {
			continue
		}
		r.known = append(r.known, m.ID)
		c.Logger().Warn("ended a recording of the call that began right before the restart", "recording", m.ID)
		at := c.Now()
		if w := r.word; w != nil && w.Stopped && w.Recording == m.ID {
			at = w.At
		}
		e := ended{ID: m.ID, At: at, Result: "parties_changed", LimitMS: max(1, at.Sub(m.At).Milliseconds())}
		for _, name := range m.Tracks {
			e.Tracks = append(e.Tracks, trackInfo{Name: name})
		}
		w := readSpan(c, m.ID)
		if w != nil {
			if w.End != nil {
				e = *w.End
			}
			if t := w.Start.Tracks; len(t) > 0 && !slices.ContainsFunc(t, func(name string) bool { return !c.Unconfirmed(name) }) {
				// The former server stopped before it knew that it began: the
				// engine removes it
				e.Empty = true
			}
			if e.Result == "stopped" {
				r.stopped = true
			}
			tracks := m.Tracks
			m = w.Start
			m.Tracks = tracks
			r.svc.enqueue(adopted{started: w.Start})
		}
		if m.Reason != "" {
			r.svc.keepEnd(c, m, &e, c.Record().Emergency)
			r.svc.enqueue(e)
		}
		for _, name := range m.Tracks {
			r.stopLater(c, name)
		}
		if r.span != nil || r.stopped || r.objected {
			continue
		}
		r.held, r.carryPause = nil, false
		if m.Reason != "" {
			r.reason, r.ruleID, r.by, r.account = m.Reason, m.RuleID, m.StartedBy, m.AccountID
		}
		r.goOn(c, m.ID, restartAfterStop{anew: m.Reason == ""})
	}
}
