package recording

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// CompanionName is the name of the recorder among a call's companions.
const CompanionName = "recording"

// NamePrefix starts the name of every recording NeoPBX asks Asterisk for:
// npr-<recording id>-<track>, where track is m for a mixed recording of
// the bridge and 1, 2 for the parties of a stereo one.
const NamePrefix = "npr-"

// Errors of the recording controls.
var (
	ErrNotAllowed     = errors.New("recording: the rules do not let this extension control the recording")
	ErrNotRecording   = errors.New("recording: the call is not being recorded")
	ErrAlreadyRunning = errors.New("recording: the call is being recorded already")
	ErrStorageFull    = errors.New("recording: the recording storage is full")
	ErrAnnouncing     = errors.New("recording: the announcement is still playing")
	ErrNoRecorder     = errors.New("recording: the call has no recorder")
	// ErrStopFailed says Asterisk did not stop the recording. The span
	// ends in the journal all the same and its file ends at the moment the
	// stop was asked for; the recorder tries again before anyone else
	// joins the call.
	ErrStopFailed = errors.New("recording: the recording could not be stopped")
)

// Actions of the recording controls.
const (
	ActionStart  = "start"
	ActionStop   = "stop"
	ActionPause  = "pause"
	ActionResume = "resume"
)

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// trackState is one Asterisk recording of a span: the mixed bridge, or
// one party in a stereo span. A party that moves to another device goes
// on in a new piece (an Asterisk recording of its own on a snoop channel
// on the new leg); the file puts the pieces into the party's channel at
// their times.
type trackState struct {
	name    string
	snoop   asterisk.ChannelID // the snoop channel of a stereo track
	leg     *engine.Leg
	started time.Time // RecordingStarted's time; zero until then
	asked   bool      // Record was asked for
	done    bool
	// earlier are the pieces before the party's last move, part counts
	// them.
	earlier []piece
	part    int
}

// piece is a finished piece of a stereo track.
type piece struct {
	name    string
	started time.Time
}

// span is one recorded stretch of a call: one file.
type span struct {
	id       string
	segment  int
	pauseSeg int
	paused   bool
	pausedAt time.Time
	pauses   []Pause
	start    time.Time
	tracks   []*trackState
	key      string
	stereo   bool
}

// pendingStart waits for an announcement before a span starts.
type pendingStart struct {
	parties   string
	reason    string
	by        string
	account   int64
	playback  asterisk.PlaybackID
	objection string
}

// recorder is the companion that records one call.
type recorder struct {
	svc        *Service
	decision   Decision
	span       *span
	pending    *pendingStart
	announced  bool
	continuing bool
	objected   bool
	// stuck are the Asterisk recordings whose stop failed: their spans
	// ended and their files are cut, but Asterisk may still be writing.
	// They are tried again before anyone else joins (BeforePartyChange).
	stuck []string
	// stopped is set when someone stopped the recording, so a change of
	// parties does not start it again.
	stopped   bool
	autoTried bool
	// flowTried is set once the recording a call flow asked for began
	flowTried bool
	reason    string
	ruleID    string
	by        string
	account   int64
	digits    map[asterisk.ChannelID]*dtmfBuffer
}

type dtmfBuffer struct {
	keys string
	last time.Time
}

func (r *recorder) Name() string { return CompanionName }

// partyKey names the set of parties, to see when it changed. A party that
// moved to another device of its person keeps its seat, so the span goes
// on (engine.Leg.Seat).
func partyKey(c *engine.Call) string {
	var ids []string
	for _, l := range c.Parties() {
		if !l.Gone {
			ids = append(ids, l.Seat())
		}
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

// bargeAllowed reports whether the call may be recorded with the
// supervisors who barge into it (P139): only when each one's own rule
// records them without asking. Neither the rules of the other parties nor
// a caller's yes cover them.
func (r *recorder) bargeAllowed(c *engine.Call) bool {
	rec := c.Record()
	for _, ext := range c.Barging() {
		p := Party{ExtensionID: ext}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		if x, err := c.Directory().Extension(ctx, ext); err == nil {
			p.DepartmentID = x.DepartmentID
		}
		cancel()
		own := Decide(r.svc.rules(), Facts{Direction: string(rec.Direction), Emergency: rec.Emergency, TrunkID: rec.TrunkID,
			DepartmentID: rec.DepartmentID, Parties: []Party{p}})
		if !own.Auto {
			return false
		}
	}
	return true
}

// facts collects what the rules look at.
func (r *recorder) facts(c *engine.Call) Facts {
	rec := c.Record()
	f := Facts{Direction: string(rec.Direction), Emergency: rec.Emergency, TrunkID: rec.TrunkID, DepartmentID: rec.DepartmentID}
	if r.svc.queuesOf != nil {
		f.QueueIDs = r.svc.queuesOf(rec)
	}
	seen := map[string]bool{}
	for _, l := range c.Parties() {
		if l.Gone {
			continue
		}
		if l.Trunk != "" && f.TrunkID == "" {
			f.TrunkID = l.Trunk
		}
		ext := l.Device.ExtensionID
		if ext == "" || seen[ext] {
			continue
		}
		seen[ext] = true
		p := Party{ExtensionID: ext}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		if x, err := c.Directory().Extension(ctx, ext); err == nil {
			p.DepartmentID = x.DepartmentID
		}
		cancel()
		f.Parties = append(f.Parties, p)
	}
	return f
}

var _ engine.PartyGuard = (*recorder)(nil)

// BeforePartyChange ends the recording of the parties so far before anyone
// else joins (engine.PartyGuard), and stops a notice that still plays for
// them. Changed then decides about the new parties, who hear the notice
// again. A recording whose stop failed, now or before, is tried once
// more; when it still runs, the change is refused and the call hears why,
// except for an emergency call, which the engine never refuses.
func (r *recorder) BeforePartyChange(c *engine.Call, emergency bool) bool {
	r.announced = false
	if r.pending != nil {
		playback := r.pending.playback
		r.pending = nil
		_ = c.StopPlaybackFor(playback)
		r.continuing = true
	}
	if r.span != nil {
		_ = r.endSpan(c, "parties_changed")
		r.continuing = true
	}
	r.retryStuck(c)
	if len(r.stuck) == 0 {
		return true
	}
	c.Logger().Error("a recording could not be stopped before another party joins the call", "tracks", r.stuck, "emergency", emergency)
	if !emergency {
		r.play(c, "recording.not_stopped")
	}
	return false
}

// retryStuck asks Asterisk once more to stop the recordings whose stop
// failed.
func (r *recorder) retryStuck(c *engine.Call) {
	left := r.stuck[:0]
	for _, name := range r.stuck {
		if err := c.StopRecordingFor(name); err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			left = append(left, name)
		}
	}
	r.stuck = left
}

// unstuck forgets a recording Asterisk reported finished.
func (r *recorder) unstuck(name string) {
	r.stuck = slices.DeleteFunc(r.stuck, func(n string) bool { return n == name })
}

func (r *recorder) Changed(c *engine.Call) {
	r.decision = Decide(r.svc.rules(), r.facts(c))
	if r.pending != nil && r.pending.parties != partyKey(c) {
		playback := r.pending.playback
		r.pending = nil
		_ = c.StopPlaybackFor(playback)
		r.autoTried, r.flowTried = false, false
	}
	if len(c.Parties()) < 2 {
		r.endSpan(c, "parties_changed")
		r.autoTried, r.flowTried, r.announced = false, false, false
		return
	}
	if r.span != nil || r.continuing {
		r.continuing = false
		if r.span != nil && partyKey(c) == r.span.key && (r.reason != ReasonFlow || (r.decision.MayStart("") && consentCovers(c))) {
			return
		}
		if r.endSpan(c, "parties_changed") != nil || refused(c) {
			return
		}
		// The new parties are recorded only when the rules still ask for it
		// (or still let whoever started it on demand go on), and they hear
		// the announcement first, as the first parties did.
		reason, by, account, ruleID := r.reason, r.by, r.account, r.ruleID
		switch {
		case reason == ReasonRule:
			if !r.decision.Auto {
				r.autoTried = false
				return
			}
			if r.decision.Rule != nil {
				ruleID = r.decision.Rule.ID
			}
		case reason == ReasonFlow && (!r.decision.MayStart("") || !consentCovers(c)):
			// The yes does not cover the new parties: only a rule that
			// records them without asking does
			r.flowTried = false
			if !r.decision.Auto || r.decision.Rule == nil {
				return
			}
			reason, ruleID = ReasonRule, r.decision.Rule.ID
			r.autoTried = true
		case !r.decision.MayStart(by):
			return
		}
		r.announced = false
		r.begin(c, reason, by, account, ruleID)
		return
	}
	if r.pending != nil || r.stopped || r.objected {
		return
	}
	// What the caller said in a call flow wins over the rules
	if refused(c) {
		return
	}
	if c.StringValue(engine.ValueRecording) == "yes" {
		markAsked(c)
		if consentCovers(c) {
			if !r.flowTried && r.decision.MayStart("") {
				r.flowTried = true
				if !r.svc.MayRecord() {
					r.svc.storageFullHit()
					return
				}
				r.begin(c, ReasonFlow, "", 0, "")
			}
			return
		}
		// Someone the yes does not cover is on the call: the rules
		// decide, as on a call without one
	}
	if !r.autoTried && r.decision.Auto {
		r.autoTried = true
		ruleID := ""
		if r.decision.Rule != nil {
			ruleID = r.decision.Rule.ID
		}
		r.begin(c, ReasonRule, "", 0, ruleID)
	}
}

// begin plays the announcement the rules ask for, or starts the span at
// once. While a supervisor barges in whom no rule of their own records,
// nothing starts; the recorder decides again when the barge ends.
func (r *recorder) begin(c *engine.Call, reason, by string, account int64, ruleID string) {
	r.reason, r.by, r.account = reason, by, account
	r.ruleID = ruleID
	if !r.bargeAllowed(c) {
		r.continuing = true
		return
	}
	key := ""
	switch {
	case r.decision.Announcement == AnnounceNoticeKey && !r.announced:
		key = "recording.notice_key"
	case r.decision.Announcement == AnnounceNotice && !r.announced:
		key = "recording.notice"
	case reason == ReasonOnDemand:
		key = "recording.started"
	}
	if key == "" {
		r.startSpan(c)
		return
	}
	media, err := r.svc.notice(key, r.decision.ObjectionKey)
	if err != nil || len(media) == 0 {
		if key == "recording.started" {
			r.startSpan(c)
			return
		}
		// A notice the law asks for that cannot play: no recording.
		c.Logger().Warn("the recording notice did not resolve; the call is not recorded", "prompt", key, "err", err)
		c.AddSpan(engine.Segment{Kind: "recording", Result: "notice_failed", EndedAt: c.Now()})
		return
	}
	id, err := c.PlayFor(r, nil, media...)
	if err != nil {
		c.AddSpan(engine.Segment{Kind: "recording", Result: "notice_failed", EndedAt: c.Now()})
		return
	}
	r.pending = &pendingStart{reason: reason, by: by, account: account, playback: id, parties: partyKey(c)}
	if key == "recording.notice_key" {
		r.pending.objection = r.decision.ObjectionKey
	}
}

func (r *recorder) startSpan(c *engine.Call) {
	if !r.svc.MayRecord() {
		c.AddSpan(engine.Segment{Kind: "recording", Result: "storage_full", ExtensionID: r.by, EndedAt: c.Now()})
		r.svc.storageFullHit()
		return
	}
	parties := []*engine.Leg{}
	for _, l := range c.Parties() {
		if !l.Gone {
			parties = append(parties, l)
		}
	}
	if len(parties) < 2 || c.Bridge() == "" {
		return
	}
	now := c.Now()
	sp := &span{id: newID(), start: now, pauseSeg: -1, key: partyKey(c)}
	sp.segment = c.AddSpan(engine.Segment{Kind: "recording", RecordingID: sp.id, ExtensionID: r.by, StartedAt: now})
	settings := r.svc.settings()
	if settings.Stereo && len(parties) == 2 {
		ok := true
		for i, l := range parties {
			t := &trackState{name: fmt.Sprintf("%s%s-%d", NamePrefix, sp.id, i+1), leg: l,
				snoop: asterisk.ChannelID(fmt.Sprintf("%s%s-s%d", NamePrefix, sp.id, i+1))}
			if err := c.SnoopFor(r, l, t.snoop, asterisk.DirectionIn); err != nil {
				c.Logger().Warn("could not snoop on a party; recording the call mixed", "err", err)
				ok = false
				break
			}
			sp.tracks = append(sp.tracks, t)
		}
		if ok {
			sp.stereo = true
		} else {
			for _, t := range sp.tracks {
				c.HangupSnoop(t.snoop)
			}
			sp.tracks = nil
		}
	}
	if !sp.stereo {
		t := &trackState{name: fmt.Sprintf("%s%s-m", NamePrefix, sp.id), asked: true}
		if err := c.RecordFor(r, asterisk.RecordRequest{Name: t.name, Format: "wav"}); err != nil {
			c.Logger().Warn("could not record the call", "err", err)
			c.UpdateSpan(sp.segment, func(s *engine.Segment) { s.EndedAt, s.Result = c.Now(), "failed" })
			return
		}
		sp.tracks = []*trackState{t}
	}
	r.span = sp
	rec := c.Record()
	m := started{ID: sp.id, CallID: c.ID, DepartmentID: rec.DepartmentID, Direction: string(rec.Direction),
		Emergency: rec.Emergency, TrunkID: rec.TrunkID, Reason: r.reason, RuleID: r.ruleID, StartedBy: r.by,
		AccountID: r.account, At: now, Stereo: sp.stereo, RetentionDays: r.retention(),
		From: CallParty{Number: rec.From.Number, Name: rec.From.Name, ExtensionID: rec.From.ExtensionID},
		To:   CallParty{Number: rec.To.Number, Name: rec.To.Name, ExtensionID: rec.To.ExtensionID}}
	if rec.AnsweredBy != nil && rec.AnsweredBy.ExtensionID != "" && m.To.ExtensionID == "" {
		m.To.ExtensionID = rec.AnsweredBy.ExtensionID
	}
	for _, t := range sp.tracks {
		m.Tracks = append(m.Tracks, t.name)
	}
	for _, l := range parties {
		if l.Device.ExtensionID != "" {
			m.Extensions = append(m.Extensions, l.Device.ExtensionID)
		}
	}
	r.svc.enqueue(m)
	r.svc.publish(c, "recording.started", sp.id)
}

// retention is the days the recording is kept, 0 for the setting.
func (r *recorder) retention() int {
	if r.reason == ReasonRule && r.decision.Rule != nil {
		return r.decision.Rule.RetentionDays
	}
	if w := r.decision.Winners[r.by]; w != nil {
		return w.RetentionDays
	}
	return 0
}

func (r *recorder) trackByName(name string) *trackState {
	if r.span == nil {
		return nil
	}
	for _, t := range r.span.tracks {
		if t.name == name {
			return t
		}
	}
	return nil
}

func (r *recorder) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	switch e := ev.(type) {
	case asterisk.ChannelDTMF:
		if leg != nil {
			r.dtmf(c, leg, e)
		}
	case asterisk.PlaybackFinished:
		if r.pending != nil && e.Playback.ID == r.pending.playback {
			p := r.pending
			r.pending = nil
			if r.objected || p.parties != partyKey(c) || (p.reason == ReasonFlow && !r.decision.MayStart("")) {
				return
			}
			r.announced = r.announced || p.reason == ReasonRule || r.decision.Announcement != AnnounceNone
			if c.State() == engine.CallTalking && !c.Ended() {
				r.startSpan(c)
			}
		}
	case asterisk.StasisStart:
		if r.span == nil {
			return
		}
		for _, t := range r.span.tracks {
			if t.snoop == e.Channel.ID && !t.asked {
				t.asked = true
				if err := c.RecordFor(r, asterisk.RecordRequest{Name: t.name, Channel: t.snoop, Format: "wav"}); err != nil {
					c.Logger().Warn("could not record a party", "err", err)
				}
			}
		}
	case asterisk.RecordingStarted:
		t := r.trackByName(e.Recording.Name)
		if t == nil {
			return
		}
		if t.started.IsZero() {
			t.started = e.At.At
		}
		if r.span.paused {
			r.svc.mute(t.name, true)
		}
	case asterisk.RecordingFinished:
		r.unstuck(e.Recording.Name)
		r.svc.trackDone(e.Recording.Name, e.Recording.State == asterisk.RecordingStateFailed)
		if t := r.trackByName(e.Recording.Name); t != nil {
			t.done = true
		}
	case asterisk.RecordingFailed:
		r.unstuck(e.Recording.Name)
		r.svc.trackDone(e.Recording.Name, true)
		if t := r.trackByName(e.Recording.Name); t != nil {
			t.done = true
			c.Logger().Warn("a recording failed", "recording", e.Recording.Name, "cause", e.Recording.Cause)
		}
	}
}

// dtmf collects digits of a party and runs the recording's dial codes.
func (r *recorder) dtmf(c *engine.Call, leg *engine.Leg, e asterisk.ChannelDTMF) {
	if r.digits == nil {
		r.digits = map[asterisk.ChannelID]*dtmfBuffer{}
	}
	b := r.digits[leg.Channel]
	if b == nil {
		b = &dtmfBuffer{}
		r.digits[leg.Channel] = b
	}
	at := e.At.At
	if !b.last.IsZero() && at.Sub(b.last) > 3*time.Second {
		b.keys = ""
	}
	b.last = at
	if r.pending != nil && r.pending.objection != "" && e.Digit == r.pending.objection {
		r.object(c, leg)
		return
	}
	b.keys += e.Digit
	if len(b.keys) > 8 {
		b.keys = b.keys[len(b.keys)-8:]
	}
	s := r.svc.settings()
	ext := leg.Device.ExtensionID
	switch {
	case strings.HasSuffix(b.keys, s.ToggleCode):
		b.keys = ""
		if ext == "" {
			return
		}
		if r.span != nil {
			_ = r.control(c, ActionStop, ext, 0)
		} else {
			_ = r.control(c, ActionStart, ext, 0)
		}
	case strings.HasSuffix(b.keys, s.PauseCode):
		b.keys = ""
		if ext == "" || r.span == nil {
			return
		}
		if r.span.paused {
			_ = r.control(c, ActionResume, ext, 0)
		} else {
			_ = r.control(c, ActionPause, ext, 0)
		}
	}
}

// object ends the announcement after a party objected: nothing is
// recorded on this call.
func (r *recorder) object(c *engine.Call, leg *engine.Leg) {
	p := r.pending
	r.pending = nil
	r.objected = true
	_ = c.StopPlaybackFor(p.playback)
	c.AddSpan(engine.Segment{Kind: "recording", Result: "objected", ExtensionID: leg.Device.ExtensionID,
		TrunkID: leg.Trunk, EndedAt: c.Now()})
	if media, err := r.svc.notice("recording.objected", ""); err == nil && len(media) > 0 {
		_, _ = c.PlayFor(r, nil, media...)
	}
	r.svc.publish(c, "recording.objected", "")
}

// control runs a recording action for an extension ("" for someone
// outside the call with call.control).
func (r *recorder) control(c *engine.Call, action, ext string, account int64) error {
	switch action {
	case ActionStart:
		if r.span != nil {
			return ErrAlreadyRunning
		}
		if r.pending != nil {
			return ErrAnnouncing
		}
		if !r.decision.MayStart(ext) || refused(c) || !r.bargeAllowed(c) {
			return ErrNotAllowed
		}
		if !r.svc.MayRecord() {
			r.svc.storageFullHit()
			return ErrStorageFull
		}
		r.stopped = false
		r.objected = false
		r.begin(c, ReasonOnDemand, ext, account, "")
		return nil
	case ActionStop, ActionPause, ActionResume:
		if r.span == nil {
			return ErrNotRecording
		}
		if !r.decision.MayStart(ext) && ext != r.by {
			return ErrNotAllowed
		}
	default:
		return fmt.Errorf("recording: unknown action %q", action)
	}
	switch action {
	case ActionStop:
		r.stopped = true
		if err := r.endSpan(c, "stopped"); err != nil {
			r.play(c, "recording.not_stopped")
			return fmt.Errorf("%w: %v", ErrStopFailed, err)
		}
		r.play(c, "recording.stopped")
	case ActionPause:
		if r.span.paused {
			return nil
		}
		r.span.paused, r.span.pausedAt = true, c.Now()
		for _, t := range r.span.tracks {
			if !t.started.IsZero() {
				r.svc.mute(t.name, true)
			}
		}
		r.span.pauseSeg = c.AddSpan(engine.Segment{Kind: "recording_paused", RecordingID: r.span.id, ExtensionID: ext})
		r.play(c, "recording.paused")
		r.svc.publish(c, "recording.paused", r.span.id)
	case ActionResume:
		if !r.span.paused {
			return nil
		}
		r.resume(c)
		r.play(c, "recording.resumed")
		r.svc.publish(c, "recording.resumed", r.span.id)
	}
	return nil
}

func (r *recorder) resume(c *engine.Call) {
	sp := r.span
	now := c.Now()
	for _, t := range sp.tracks {
		if !t.started.IsZero() {
			r.svc.mute(t.name, false)
		}
	}
	sp.pauses = append(sp.pauses, Pause{FromMS: sp.pausedAt.Sub(sp.start).Milliseconds(), ToMS: now.Sub(sp.start).Milliseconds()})
	c.UpdateSpan(sp.pauseSeg, func(s *engine.Segment) { s.EndedAt, s.Result = now, "resumed" })
	sp.paused, sp.pauseSeg = false, -1
}

func (r *recorder) play(c *engine.Call, key string) {
	if c.Bridge() == "" {
		return
	}
	if media, err := r.svc.notice(key, ""); err == nil && len(media) > 0 {
		_, _ = c.PlayFor(r, nil, media...)
	}
}

// stopTrack asks Asterisk to stop a recording, twice if the first answer
// is an error. A recording Asterisk does not know any more has stopped.
func stopTrack(c *engine.Call, name string) error {
	var err error
	for range 2 {
		err = c.StopRecordingFor(name)
		if err == nil || errors.Is(err, asterisk.ErrNotFound) {
			return nil
		}
	}
	return err
}

// endSpan stops the span's recordings and hands the span to the service.
// A recording whose stop fails goes on the stuck list, and the error says
// so; the call itself goes on in any case. The span ends in the journal
// now, and its file is cut at this moment, measured from when the file
// started (the first RecordingStarted), so nothing Asterisk writes after
// the stop was asked for is kept. A track that never reported its start
// has no place in the file and is left out.
func (r *recorder) endSpan(c *engine.Call, result string) error {
	sp := r.span
	if sp == nil {
		return nil
	}
	r.span = nil
	now := c.Now()
	if sp.paused {
		sp.pauses = append(sp.pauses, Pause{FromMS: sp.pausedAt.Sub(sp.start).Milliseconds(), ToMS: now.Sub(sp.start).Milliseconds()})
		c.UpdateSpan(sp.pauseSeg, func(s *engine.Segment) { s.EndedAt, s.Result = now, result })
	}
	var first time.Time
	early := func(at time.Time) {
		if !at.IsZero() && (first.IsZero() || at.Before(first)) {
			first = at
		}
	}
	for _, t := range sp.tracks {
		early(t.started)
		for _, p := range t.earlier {
			early(p.started)
		}
	}
	e := ended{ID: sp.id, At: now, Pauses: sp.pauses, Result: result}
	var stopErr error
	for i, t := range sp.tracks {
		if t.asked && !t.done {
			if err := stopTrack(c, t.name); err != nil {
				stopErr = errors.Join(stopErr, err)
				r.stuck = append(r.stuck, t.name)
			}
		}
		if t.snoop != "" {
			c.HangupSnoop(t.snoop)
		}
		channel := 0
		if len(t.earlier) > 0 {
			channel = i + 1
		}
		for _, p := range t.earlier {
			if !p.started.IsZero() {
				e.Tracks = append(e.Tracks, trackInfo{Name: p.name, OffsetMS: p.started.Sub(first).Milliseconds(), Channel: channel})
			}
		}
		if t.started.IsZero() {
			continue
		}
		e.Tracks = append(e.Tracks, trackInfo{Name: t.name, OffsetMS: t.started.Sub(first).Milliseconds(), Channel: channel})
	}
	if result == ResultFax && !first.IsZero() {
		// Nothing of the fax goes into the file, also when Asterisk
		// stops the tracks late (a slow or lost stop command).
		e.LimitMS = (now.Sub(first) + faxCutSlack).Milliseconds()
	} else if (result == "parties_changed" || result == "stopped" || stopErr != nil) && !first.IsZero() {
		e.LimitMS = max(1, now.Sub(first).Milliseconds())
	}
	c.UpdateSpan(sp.segment, func(s *engine.Segment) { s.EndedAt, s.Result = now, result })
	r.svc.enqueue(e)
	r.svc.publish(c, "recording.stopped", sp.id)
	if stopErr != nil {
		c.Logger().Error("a recording could not be stopped; its file ends now", "recording", sp.id, "result", result, "err", stopErr)
	}
	return stopErr
}

// Moved follows a party to its new device (engine.Mover). A recording a
// caller's yes started does not follow a move to a phone number: whoever
// answers there is a new party for the consent. A mixed
// recording of the bridge goes on by itself; a stereo track ends its
// piece on the old leg and starts the next on the new one, so the file
// has the party in its channel before and after, with silence only for
// the moment the move took.
func (r *recorder) Moved(c *engine.Call, from, to *engine.Leg) {
	if to.Trunk != "" {
		// A call moved to a phone number: whoever answers there was not
		// asked, also when the person who moved it was (P139). Changed
		// then decides about the recording as for a new party.
		asked, _ := c.Value(engine.ValueRecordingAsked).([]string)
		c.SetValue(engine.ValueRecordingAsked, slices.DeleteFunc(slices.Clone(asked), func(s string) bool { return s == from.Seat() }))
	}
	sp := r.span
	if sp == nil || !sp.stereo {
		return
	}
	for i, t := range sp.tracks {
		if t.leg != from {
			continue
		}
		if t.asked && !t.done {
			_ = c.StopRecordingFor(t.name)
		}
		if t.snoop != "" {
			c.HangupSnoop(t.snoop)
		}
		t.earlier = append(t.earlier, piece{name: t.name, started: t.started})
		t.part++
		t.name = fmt.Sprintf("%s%s-%dm%d", NamePrefix, sp.id, i+1, t.part)
		t.snoop = asterisk.ChannelID(fmt.Sprintf("%s%s-s%dm%d", NamePrefix, sp.id, i+1, t.part))
		t.leg, t.started, t.asked, t.done = to, time.Time{}, false, false
		if err := c.SnoopFor(r, to, t.snoop, asterisk.DirectionIn); err != nil {
			c.Logger().Warn("could not follow a party that moved; its side of the recording stops", "err", err)
			t.snoop = ""
		}
	}
}

func (r *recorder) End(c *engine.Call) {
	if r.pending != nil {
		r.pending = nil
	}
	if c.FaxCall() {
		// The call became a fax (decision P106): the recording stops now,
		// before the engine hands the call to the fax helper, and what was
		// recorded before is kept like any recording of the rule. Nothing
		// of the fax is in it.
		r.endSpan(c, ResultFax)
		return
	}
	r.endSpan(c, "call_ended")
}

// ResultFax ends the span of a call that became a fax: it stops at that
// moment and is kept, with its file and, when the rule asks for one, its
// transcript.
const ResultFax = "fax"

// faxCutSlack is how much the file of a span that ended with ResultFax may
// run past the moment it stopped: Asterisk's and the server's clocks may
// differ that much, and the end of the conversation stays whole.
const faxCutSlack = time.Second

// State is what the API says about a call's recording.
type State struct {
	Recording    bool   `json:"recording"`
	Paused       bool   `json:"paused"`
	RecordingID  string `json:"recording_id"`
	Announcing   bool   `json:"announcing"`
	Objected     bool   `json:"objected"`
	MayControl   bool   `json:"may_control"`
	Announcement string `json:"announcement"`
}

func (r *recorder) state(c *engine.Call, ext string) State {
	s := State{Announcing: r.pending != nil, Objected: r.objected, MayControl: r.decision.MayStart(ext) && !refused(c),
		Announcement: r.decision.Announcement}
	if s.Announcement == "" {
		s.Announcement = AnnounceNone
	}
	if r.span != nil {
		s.Recording, s.Paused, s.RecordingID = true, r.span.paused, r.span.id
		if ext != "" && ext == r.by {
			s.MayControl = true
		}
	}
	return s
}

// markAsked notes, the first time the recorder sees a caller's yes, who it
// covers: the people on the call when it was given. In a call flow that is
// the caller; the answering party is not asked, and the rules decide about
// them as about every person of the phone system.
func markAsked(c *engine.Call) {
	if _, ok := c.Value(engine.ValueRecordingAsked).([]string); ok {
		return
	}
	if l := c.Caller(); l != nil {
		c.SetValue(engine.ValueRecordingAsked, []string{l.Seat()})
	}
}

// consentCovers reports whether a caller's yes covers everyone on the call
// (P139): a person of the phone system on one of their own devices is
// covered by the rules, everyone else only by a yes they gave themselves
// (ValueRecordingAsked).
func consentCovers(c *engine.Call) bool {
	asked, _ := c.Value(engine.ValueRecordingAsked).([]string)
	for _, l := range c.Parties() {
		if l.Gone {
			continue
		}
		if l.Trunk == "" && l.Device.ExtensionID != "" {
			continue
		}
		if !slices.Contains(asked, l.Seat()) {
			return false
		}
	}
	return true
}

// refused reports whether the caller said no to recording in a call flow
// (engine.ValueRecording): then nothing on the call is recorded, by a rule
// or on demand.
func refused(c *engine.Call) bool { return c.StringValue(engine.ValueRecording) == "no" }
