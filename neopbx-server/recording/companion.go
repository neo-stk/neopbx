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
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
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
	// stop was asked for. Another stop (the dial code or the API) asks
	// again, and so does the recorder before anyone else joins the call;
	// no new recording starts while the old one runs.
	ErrStopFailed = errors.New("recording: the recording could not be stopped")
	// ErrPauseFailed says Asterisk did not silence the recording, so it was
	// stopped (#2889).
	ErrPauseFailed = errors.New("recording: the recording could not be paused and was stopped")
	// ErrResumeFailed says Asterisk did not let a paused recording go on, so it
	// was stopped (#2899).
	ErrResumeFailed = errors.New("recording: the recording could not go on and was stopped")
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
	// askedAt is when Record was asked for: Asterisk starts writing within
	// milliseconds, so a server that takes the call over before
	// RecordingStarted reached the old one starts the track there (#2140).
	askedAt time.Time
	done    bool
	// ended is when Asterisk reported its end while the span went on.
	ended time.Time
	// muted: Asterisk silenced it before its start was reported (silence).
	muted bool
	// earlier are the pieces before the party's last move, part counts
	// them.
	earlier []piece
	part    int
}

// piece is a finished piece of a stereo track.
type piece struct {
	name           string
	started, ended time.Time
}

// span is one recorded stretch of a call: one file.
type span struct {
	// row is what the span's row says, and saved that it is written; else the
	// queue writes it, or the server that takes the call over (#2836).
	row      started
	saved    *atomic.Bool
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
	// retention is the days the rules kept the recording for when it
	// started; a later change of the rules does not change it.
	retention int
	// lost is what the keys pressed so far took out of a mixed file (keyLoss).
	lost time.Duration
}

// consentPause follows the question for the caller's key: three seconds of
// silence in which the key still counts.
const consentPause = "tone:!0/3000"

// pendingStart waits for an announcement before a span starts.
type pendingStart struct {
	parties   string
	reason    string
	by        string
	account   int64
	playback  asterisk.PlaybackID
	objection string
	// consent is the key the caller agrees with (AnnounceNoticeOptIn):
	// the span starts only once they pressed it during the question.
	consent string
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
	// secret: a door's code goes out, the tracks are silent (SecretTones)
	secret bool
	// tellResumed: somebody resumed the recording meanwhile, and the call hears
	// it once the recording is heard again.
	tellResumed bool
	// calledBack is the channel of the person a queue's callback called
	// back: on such a call only their key agrees to the recording (#416).
	calledBack asterisk.ChannelID
	// stopping are the Asterisk recordings whose stop was asked for and
	// not answered yet (engine.Call.StopRecordingLater). stuck are those
	// whose stop failed: their spans ended and their files are cut, but
	// Asterisk may still be writing. They are asked again by the next stop
	// and before anyone else joins (BeforePartyChange). finished are the
	// recordings Asterisk reported done.
	stopping map[string]bool
	tries    map[string]int
	stuck    []string
	finished map[string]bool
	// manualStop: someone stopped the recording and hears how it went
	// once every stop is answered; stopWaiters are the API requests
	// waiting for that (Service.Control).
	manualStop  bool
	stopWaiters []chan struct{}
	// restart: Changed ended the span for new parties and starts the
	// next one once the stops are answered, unless one of them failed.
	restart *restartAfterStop
	// carryPause: the last span was paused when the parties changed, so
	// the next one waits in held until someone resumes it (P138a).
	carryPause bool
	held       *heldStart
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
	// refused is the recording of the snapshot this server did not take
	// over. caughtUp is set once catchUp ran.
	refused  string
	caughtUp bool
	// left is a recording of the snapshot that a former server ended, by what
	// Asterisk kept of it.
	left *spanWord
	// word is what a former server kept in Asterisk, worded that there is
	// something to remove at the end of the call.
	word             *word
	wordRead, worded bool
	// quiet is until when a door's code may go out.
	quiet time.Time
	// unsure is the span that was taken over before the database said whether it
	// goes on, unsaved that its row was not written by the snapshot, wordless that
	// Asterisk has no word of it, before what the journal said of it. checking: nothing begins before the answer is there. tookOver
	// is when it was asked.
	unsure                      string
	unsaved, wordless, checking bool
	before                      engine.Segment
	// known are the recordings of a former server that were seen to: their rows
	// may say for a while that they run.
	known    []string
	tookOver time.Time
	// urgent: an emergency number is dialled once the span ended.
	urgent bool
}

// restartAfterStop is a start Changed put off until the stops are answered.
// anew decides then as at an answer; else the recording that ended goes on.
type restartAfterStop struct{ failed, anew bool }

// heldStart is a recording that goes on paused after a change of parties:
// nothing runs in Asterisk until someone resumes it.
type heldStart struct {
	reason, by, ruleID string
	account            int64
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
	if rec.Direction == engine.DirectionEmergency && !rec.Emergency {
		// An emergency call the emergency service left while people stay
		// on it is an ordinary call again (P138b): outbound when someone
		// outside is on it, internal otherwise
		f.Direction = string(engine.DirectionInternal)
		for _, l := range c.Parties() {
			if !l.Gone && l.Trunk != "" {
				f.Direction = string(engine.DirectionOutbound)
			}
		}
	}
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
// again. The stops go out without waiting (the engine holds the change
// until they are answered and asks again with change.Again); a recording
// whose stop failed before is asked once more on the first ask. When one
// still runs after the answers, the change is refused and the call hears
// why. An emergency never waits and is never refused: its file is cut at
// this moment whatever Asterisk answers.
func (r *recorder) BeforePartyChange(c *engine.Call, change engine.PartyChange) bool {
	r.announced = false
	if r.pending != nil {
		playback := r.pending.playback
		r.pending = nil
		_ = c.StopPlaybackFor(playback)
		r.continuing = true
	}
	if r.span != nil {
		r.urgent = change.Emergency
		r.endSpan(c, "parties_changed")
		r.urgent, r.continuing = false, true
	}
	if !change.Again {
		r.retryStuck(c)
	}
	if change.Emergency || len(r.stopping) > 0 || len(r.stuck) == 0 {
		return true
	}
	c.Logger().Error("a recording could not be stopped before another party joins the call", "tracks", r.stuck)
	if !change.Quiet {
		r.play(c, "recording.not_stopped")
	}
	return false
}

var _ engine.MoveGuard = (*recorder)(nil)

// BeforeMove ends a recording a caller's yes started before a move to a
// phone number bridges whoever answers there (engine.MoveGuard): they were
// not asked (P139), so nothing of them may be recorded on that yes. It
// answers as BeforePartyChange: the move waits for the stop, and a stop
// that fails refuses it. A recording by a rule or on demand goes on across
// the move and changes nothing here.
func (r *recorder) BeforeMove(c *engine.Call, from, to *engine.Leg, change engine.PartyChange) bool {
	flow := (r.span != nil && r.reason == ReasonFlow) || (r.pending != nil && r.pending.reason == ReasonFlow)
	if !flow && !change.Again {
		return true
	}
	return r.BeforePartyChange(c, change)
}

// stopLater asks Asterisk to stop a recording without waiting for the
// answer, which stopAnswered handles; a stop that fails is asked once
// more the same way.
func (r *recorder) stopLater(c *engine.Call, name string) {
	if r.stopping == nil {
		r.stopping, r.tries = map[string]bool{}, map[string]int{}
	}
	if r.stopping[name] {
		return
	}
	r.stopping[name] = true
	r.tries[name]++
	c.StopRecordingLater(name, func(err error) { r.stopAnswered(c, name, err) })
}

// stopTrack ends a track. One that Asterisk has not begun is no part of the
// file: should it still begin, nothing of it stays.
func (r *recorder) stopTrack(c *engine.Call, t *trackState) {
	if !t.asked || t.done {
		return
	}
	r.stopLater(c, t.name)
	if t.started.IsZero() {
		c.GiveUpRecording(t.name, t.snoop)
	}
}

// stopAnswered takes Asterisk's answer to a stop. Once every stop is
// answered, a person who stopped the recording hears whether it stopped,
// the API requests waiting for it go on, and a start Changed put off
// happens unless a stop failed. The answer also says that the recording is over:
// Asterisk may not report the end of one whose call is over (#2951).
func (r *recorder) stopAnswered(c *engine.Call, name string, err error) {
	delete(r.stopping, name)
	over := err == nil || errors.Is(err, asterisk.ErrNotFound)
	if over {
		r.svc.trackDone(name, false)
	}
	if c.Ended() {
		if !over && !r.finished[name] && r.tries[name] < 2 {
			r.stopLater(c, name)
		}
		return
	}
	defer c.SnapshotChanged()
	if err != nil && !errors.Is(err, asterisk.ErrNotFound) && !r.finished[name] {
		if r.tries[name] < 2 {
			r.stopLater(c, name)
			return
		}
		if !slices.Contains(r.stuck, name) {
			r.stuck = append(r.stuck, name)
		}
		if r.restart != nil {
			r.restart.failed = true
		}
		c.Logger().Error("a recording could not be stopped; its file ends where the stop was asked for", "recording", name, "err", err)
	} else {
		r.unstuck(name)
	}
	if len(r.stopping) > 0 {
		return
	}
	if r.manualStop {
		r.manualStop = false
		if len(r.stuck) > 0 {
			r.play(c, "recording.not_stopped")
		} else {
			r.play(c, "recording.stopped")
		}
	}
	for _, w := range r.stopWaiters {
		close(w)
	}
	r.stopWaiters = nil
	if rs := r.restart; rs != nil {
		r.restart = nil
		if !rs.failed && !c.Ended() {
			r.continuing = !rs.anew
			r.Changed(c)
		}
	}
}

// busyStopping reports whether a stop is out or has failed: no new
// recording starts then.
func (r *recorder) busyStopping() bool { return len(r.stopping) > 0 || len(r.stuck) > 0 }

// retryStuck asks Asterisk once more to stop the recordings whose stop
// failed.
func (r *recorder) retryStuck(c *engine.Call) {
	stuck := r.stuck
	r.stuck = nil
	for _, name := range stuck {
		r.tries[name] = 0
		r.stopLater(c, name)
	}
}

// unstuck forgets a recording whose stop worked or which Asterisk
// reported finished.
func (r *recorder) unstuck(name string) {
	r.stuck = slices.DeleteFunc(r.stuck, func(n string) bool { return n == name })
}

func (r *recorder) Changed(c *engine.Call) {
	r.noteCalledBack(c)
	r.decision = Decide(r.svc.rules(), r.facts(c))
	r.catchUp(c)
	if r.checking {
		return // the answer brings it back
	}
	if r.pending != nil && r.pending.parties != partyKey(c) {
		playback := r.pending.playback
		r.pending = nil
		_ = c.StopPlaybackFor(playback)
		r.autoTried, r.flowTried = false, false
	}
	if len(c.Parties()) < 2 {
		r.endSpan(c, "parties_changed")
		r.autoTried, r.flowTried, r.announced = false, false, false
		r.restart = nil
		return
	}
	if r.span != nil || r.continuing {
		r.continuing = false
		if r.span != nil && partyKey(c) == r.span.key && (r.reason != ReasonFlow || (r.decision.MayStart("") && consentCovers(c))) {
			return
		}
		r.endSpan(c, "parties_changed")
		if refused(c) {
			return
		}
		if len(r.stopping) > 0 {
			// The new parties are recorded once the old recording has
			// stopped, never next to it.
			r.restart = &restartAfterStop{}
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
	if r.pending != nil || r.stopped || r.objected || r.busyStopping() {
		// No new recording next to one whose stop is out or failed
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
					r.storageFull(c, "")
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
	if r.carryPause {
		// Paused stays paused through a change of parties: nothing is
		// recorded until someone resumes.
		r.held = &heldStart{reason: reason, by: by, account: account, ruleID: ruleID}
		return
	}
	if !r.bargeAllowed(c) {
		r.continuing = true
		return
	}
	key := ""
	switch {
	case r.decision.Announcement == AnnounceNoticeOptIn && !r.announced:
		// Also when someone starts it by hand: the caller is asked again
		key = "recording.ask_key"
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
	media, err := r.svc.notice(c.DepartmentID(), key, r.decision.ObjectionKey)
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
	if key == "recording.ask_key" {
		// A moment after the question for the key: it counts until the
		// playback ends
		media = append(media, consentPause)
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
	if key == "recording.ask_key" {
		r.pending.consent = r.decision.ObjectionKey
	}
}

// storageFull says in the journal that the call goes on unrecorded because the
// storage has no room; by is the extension that started it, "" for none.
func (r *recorder) storageFull(c *engine.Call, by string) {
	c.AddSpan(engine.Segment{Kind: "recording", Result: "storage_full", ExtensionID: by, EndedAt: c.Now()})
	r.svc.storageFullHit()
}

func (r *recorder) startSpan(c *engine.Call) {
	if !r.svc.MayRecord() {
		r.storageFull(c, r.by)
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
	sp := &span{id: newID(), saved: new(atomic.Bool), start: now, pauseSeg: -1, key: partyKey(c), retention: r.retention()}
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
		sp.tracks = []*trackState{{name: fmt.Sprintf("%s%s-m", NamePrefix, sp.id), asked: true, askedAt: now}}
	}
	// Before Asterisk records anything: whatever it writes has an entry
	sp.row = r.startedSpan(c, sp, parties)
	kept := r.svc.keepSpan(c, sp.row, nil)
	if !sp.stereo {
		if err := c.RecordFor(r, asterisk.RecordRequest{Name: sp.tracks[0].name, Format: "wav"}); err != nil {
			c.Logger().Warn("could not record the call", "err", err)
			// No entry, and an end at its start: it never ran (neverRan)
			c.UpdateSpan(sp.segment, func(s *engine.Segment) { s.EndedAt, s.Result = sp.start, "failed" })
			if kept {
				r.svc.enqueue(notRecorded{sp.id})
			}
			return
		}
	}
	if !kept && !sp.row.Emergency {
		r.svc.saveStart(&sp.row)
	}
	r.span = sp
	if r.secret || r.worded {
		r.keepWord(c)
	}
	r.svc.enqueue(sp.row)
	r.svc.publish(c, "recording.started", sp.id)
}

// neverTranscribed reports whether the recordings of a call get no
// transcript as it is now: an emergency call, a call to a help line, and one
// that may be the emergency service calling back.
func neverTranscribed(c *engine.Call) bool {
	rec := c.Record()
	return rec.Emergency || rec.Direction == engine.DirectionEmergency || c.HelpLine() || c.MayBeCallBack()
}

// startedSpan is what the recording's row says of a span and its call.
func (r *recorder) startedSpan(c *engine.Call, sp *span, parties []*engine.Leg) started {
	rec := c.Record()
	m := started{ID: sp.id, row: sp.saved, CallID: c.ID, DepartmentID: rec.DepartmentID, Direction: string(rec.Direction),
		Emergency: rec.Emergency, TrunkID: rec.TrunkID, Reason: r.reason, RuleID: r.ruleID, StartedBy: r.by,
		AccountID: r.account, At: sp.start, Stereo: sp.stereo, RetentionDays: sp.retention,
		QueueIDs: r.svc.queuesOf(rec), NoTranscript: neverTranscribed(c),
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
	if r.reason == ReasonFlow {
		m.ConsentNumbers = consentNumbers(c, parties)
	}
	return m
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
			if sp := r.span; sp != nil && !sp.stereo {
				if lost := r.svc.keyLoss(e.Duration); lost > 0 {
					sp.lost += lost
					c.SnapshotChanged()
				}
			}
			r.dtmf(c, leg, e)
		}
	case asterisk.PlaybackFinished:
		if r.pending != nil && e.Playback.ID == r.pending.playback {
			p := r.pending
			r.pending = nil
			if p.consent != "" {
				// The question ended without the caller's key: nothing is
				// recorded unless someone asks them again
				r.objected = true
				c.AddSpan(engine.Segment{Kind: "recording", Result: "not_agreed", EndedAt: c.Now()})
				return
			}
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
				r.recordSnoop(c, t)
			}
		}
	case asterisk.RecordingStarted:
		t := r.trackByName(e.Recording.Name)
		if t == nil {
			return
		}
		if !t.started.IsZero() {
			return // taken over, and silent already if it has to be
		}
		t.started = e.At.At
		c.SnapshotChanged()
		if (r.span.paused || r.secret) && !t.muted && !r.svc.mute(t.name, true) {
			r.stopNow(c)
		}
	case asterisk.RecordingFinished:
		r.finishedTrack(e.Recording.Name)
		r.svc.trackDone(e.Recording.Name, e.Recording.State == asterisk.RecordingStateFailed)
		if t := r.trackByName(e.Recording.Name); t != nil {
			t.done, t.ended = true, c.Now()
			c.SnapshotChanged()
		}
	case asterisk.RecordingFailed:
		r.finishedTrack(e.Recording.Name)
		r.svc.trackDone(e.Recording.Name, true)
		if t := r.trackByName(e.Recording.Name); t != nil {
			t.done, t.ended = true, c.Now()
			c.SnapshotChanged()
			c.Logger().Warn("a recording failed", "recording", e.Recording.Name, "cause", e.Recording.Cause)
		}
	}
}

// maxTones is longer than the longest code of a door takes.
const maxTones = 4 * time.Second

// SecretTones implements engine.ToneGuard: while the code of a door goes
// out, the recording holds silence. Its length and time line stay, and a
// recording that is paused stays muted after it. One that Asterisk does not
// silence stops, before the code is sent, and so does one it does not let be
// heard again after it.
func (r *recorder) SecretTones(c *engine.Call, sending bool) {
	before := r.secret
	if before == sending && !sending {
		return
	}
	r.secret, r.quiet = sending, time.Time{}
	if sending {
		r.quiet = c.Now().Add(maxTones)
	}
	if r.span != nil {
		r.keepWord(c)
	}
	if before == sending {
		return // silent already
	}
	c.SnapshotChanged()
	if r.span == nil || r.span.paused {
		return
	}
	for _, t := range r.span.tracks {
		if sending && !r.silence(c, t) || !sending && !r.unsilence(t) {
			r.tellResumed = false
			r.stopNow(c)
			return
		}
	}
	if r.tellResumed && !sending {
		r.tellResumed = false
		r.play(c, "recording.resumed")
		r.svc.publish(c, "recording.resumed", r.span.id)
	}
}

// silence mutes a track, also one whose start Asterisk has not reported: it may
// run already, and what is said or dialled until the server knows would be in
// the file. One that has not begun is silenced at its start. It reports false
// when Asterisk does not do it.
func (r *recorder) silence(c *engine.Call, t *trackState) bool {
	switch {
	case t.done, t.muted, !t.asked:
		return true
	case !t.started.IsZero():
		return r.svc.mute(t.name, true)
	}
	err := r.svc.setMute(t.name, true)
	t.muted = err == nil
	c.AskRecording(t.name)
	// A recording that waits in Asterisk is refused with a conflict
	return err == nil || errors.Is(err, asterisk.ErrNotFound) || errors.Is(err, asterisk.ErrConflict)
}

// unsilence lets a track be heard again.
func (r *recorder) unsilence(t *trackState) bool {
	if t.done || t.started.IsZero() && !t.muted {
		return true
	}
	t.muted = false
	return r.svc.mute(t.name, false)
}

// recordSnoop asks for the recording of a stereo track's snoop channel.
func (r *recorder) recordSnoop(c *engine.Call, t *trackState) {
	t.asked, t.askedAt = true, c.Now()
	c.SnapshotChanged()
	if err := c.RecordLateFor(r, asterisk.RecordRequest{Name: t.name, Channel: t.snoop, Format: "wav"}); err != nil {
		// A snoop channel not in the application yet gets it at its
		// StasisStart
		t.asked, t.askedAt = false, time.Time{}
		c.Logger().Warn("could not record a party", "err", err)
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
	// Only the person who came through the queue agrees for themselves (#416)
	if r.pending != nil && r.pending.consent != "" && e.Digit == r.pending.consent && r.mayAgree(c, leg) {
		r.agree(c, leg)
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
		if r.span != nil || r.held != nil || r.busyStopping() {
			// A recording whose stop failed is asked to stop again,
			// never joined by a second one.
			_ = r.control(c, ActionStop, ext, 0)
		} else {
			_ = r.control(c, ActionStart, ext, 0)
		}
	case strings.HasSuffix(b.keys, s.PauseCode):
		b.keys = ""
		if ext == "" || (r.span == nil && r.held == nil) {
			return
		}
		if r.held != nil || r.span.paused {
			_ = r.control(c, ActionResume, ext, 0)
		} else {
			_ = r.control(c, ActionPause, ext, 0)
		}
	}
}

// agree ends the question after the caller pressed the key: the journal
// says they agreed, and the recording starts.
func (r *recorder) agree(c *engine.Call, leg *engine.Leg) {
	p := r.pending
	r.pending = nil
	_ = c.StopPlaybackFor(p.playback)
	c.AddSpan(engine.Segment{Kind: "recording", Result: "agreed", ExtensionID: leg.Device.ExtensionID,
		TrunkID: leg.Trunk, EndedAt: c.Now()})
	if p.parties != partyKey(c) {
		return
	}
	r.announced = true
	if c.State() == engine.CallTalking && !c.Ended() {
		r.startSpan(c)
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
	if !r.keepWord(c) {
		r.svc.saveCall(c)
	}
	if media, err := r.svc.notice(c.DepartmentID(), "recording.objected", ""); err == nil && len(media) > 0 {
		_, _ = c.PlayFor(r, nil, media...)
	}
	r.svc.publish(c, "recording.objected", "")
}

// control runs a recording action for an extension ("" for someone
// outside the call with call.control). A stop goes out without waiting:
// the call hears how it went once Asterisk answered (stopAnswered).
func (r *recorder) control(c *engine.Call, action, ext string, account int64) error {
	switch action {
	case ActionStart:
		if r.span != nil || r.held != nil {
			return ErrAlreadyRunning
		}
		if r.pending != nil {
			return ErrAnnouncing
		}
		if !r.decision.MayStart(ext) || refused(c) || !r.bargeAllowed(c) {
			return ErrNotAllowed
		}
		if r.busyStopping() || r.checking {
			// The last recording has not stopped: no second one next to it
			return ErrStopFailed
		}
		if !r.svc.MayRecord() {
			r.storageFull(c, ext)
			return ErrStorageFull
		}
		r.stopped = false
		r.objected = false
		r.carryPause = false
		if r.worded {
			r.keepWord(c)
		}
		r.begin(c, ReasonOnDemand, ext, account, "")
		return nil
	case ActionStop:
		if r.span == nil && r.held == nil && !r.busyStopping() {
			return ErrNotRecording
		}
	case ActionPause, ActionResume:
		if r.span == nil && r.held == nil {
			return ErrNotRecording
		}
	default:
		return fmt.Errorf("recording: unknown action %q", action)
	}
	if !r.decision.MayStart(ext) && ext != r.by {
		return ErrNotAllowed
	}
	if r.held != nil {
		return r.controlHeld(c, action)
	}
	switch action {
	case ActionStop:
		r.stopNow(c)
	case ActionPause:
		if r.span.paused {
			return nil
		}
		r.tellResumed = false
		r.span.paused, r.span.pausedAt = true, c.Now()
		kept := r.keepWord(c)
		for _, t := range r.span.tracks {
			if !r.secret && !r.silence(c, t) { // silent already while a door's code goes out
				// Paused is what Asterisk silenced, not what somebody asked
				// for: the person who hears that it is paused says what
				// nobody may keep
				r.span.paused, r.span.pausedAt = false, time.Time{}
				r.stopNow(c)
				return ErrPauseFailed
			}
		}
		r.span.pauseSeg = c.AddSpan(engine.Segment{Kind: "recording_paused", RecordingID: r.span.id, ExtensionID: ext, StartedAt: r.span.pausedAt})
		if !kept {
			r.svc.saveCall(c)
		}
		r.play(c, "recording.paused")
		r.svc.publish(c, "recording.paused", r.span.id)
	case ActionResume:
		if !r.span.paused {
			return nil
		}
		if !r.resume(c) {
			r.stopNow(c)
			return ErrResumeFailed
		}
		if r.tellResumed = r.secret; !r.tellResumed {
			r.play(c, "recording.resumed")
			r.svc.publish(c, "recording.resumed", r.span.id)
		}
	}
	return nil
}

// stopNow stops the recording for good, as a person who stops it does: the
// file ends here, the rules start no other one, and the call hears that it
// stopped, or that it did not, once Asterisk answered.
func (r *recorder) stopNow(c *engine.Call) {
	r.stopped = true
	r.carryPause = false
	kept := r.keepWord(c)
	r.endSpan(c, "stopped")
	if !kept {
		r.svc.saveCall(c)
	}
	r.retryStuck(c)
	if len(r.stopping) == 0 && len(r.stuck) == 0 {
		r.play(c, "recording.stopped")
		return
	}
	r.manualStop = true
}

// controlHeld runs an action on a recording that waits paused after a
// change of parties: a resume starts it, as the rules, the caller's yes or
// the person who started it allow for the parties now on the call; a stop
// drops it.
func (r *recorder) controlHeld(c *engine.Call, action string) error {
	h := r.held
	switch action {
	case ActionStop:
		r.held, r.carryPause, r.stopped = nil, false, true
		if !r.keepWord(c) {
			r.svc.saveCall(c)
		}
		r.play(c, "recording.stopped")
	case ActionResume:
		r.held, r.carryPause = nil, false
		if !r.mayGoOn(c, h.reason, h.by) {
			return ErrNotAllowed
		}
		if !r.svc.MayRecord() {
			r.storageFull(c, h.by)
			return ErrStorageFull
		}
		r.begin(c, h.reason, h.by, h.account, h.ruleID)
		switch {
		case r.span != nil:
			r.play(c, "recording.resumed")
			r.svc.publish(c, "recording.resumed", r.span.id)
		case r.pending == nil && !r.continuing:
			r.stopNow(c)
			return ErrResumeFailed
		}
	}
	return nil
}

// mayGoOn reports whether a recording of reason, started by by, may go on
// with the parties now on the call, as Changed decides after a change.
func (r *recorder) mayGoOn(c *engine.Call, reason, by string) bool {
	if refused(c) || len(c.Parties()) < 2 {
		return false
	}
	switch reason {
	case ReasonRule:
		return r.decision.Auto
	case ReasonFlow:
		return r.decision.MayStart("")
	}
	return r.decision.MayStart(by)
}

// resume ends a pause, and reports whether Asterisk lets the recording go on;
// when it does not the pause holds. The word says so before the tracks are
// heard again: a server that stops in between leaves them silent, and the next
// one unmutes them (Resume), so one that is paused for the journal is silent for
// sure.
func (r *recorder) resume(c *engine.Call) bool {
	sp, seg := r.span, r.span.pauseSeg
	now := c.Now()
	sp.pauses = append(sp.pauses, Pause{FromMS: sp.pausedAt.Sub(sp.start).Milliseconds(), ToMS: now.Sub(sp.start).Milliseconds()})
	c.UpdateSpan(sp.pauseSeg, func(s *engine.Segment) { s.EndedAt, s.Result = now, "resumed" })
	sp.paused, sp.pauseSeg = false, -1
	if !r.keepWord(c) {
		r.svc.saveCall(c)
	}
	if r.heardAgain(sp) {
		return true
	}
	sp.paused, sp.pauseSeg, sp.pauses = true, seg, sp.pauses[:len(sp.pauses)-1]
	c.UpdateSpan(seg, func(s *engine.Segment) { s.EndedAt, s.Result = time.Time{}, "" })
	return false
}

// heardAgain unmutes the tracks of a span, those that are silent for a door's
// code once it is out (SecretTones). It reports false when one stays silent or
// Asterisk records none any more.
func (r *recorder) heardAgain(sp *span) bool {
	runs := false
	for _, t := range sp.tracks {
		if t.done {
			continue
		}
		if runs = true; r.secret || t.started.IsZero() && !t.muted {
			continue
		}
		if r.svc.setMute(t.name, false) != nil {
			return false
		}
		t.muted = false
	}
	return runs
}

func (r *recorder) play(c *engine.Call, key string) {
	if c.Bridge() == "" {
		return
	}
	if media, err := r.svc.notice(c.DepartmentID(), key, ""); err == nil && len(media) > 0 {
		_, _ = c.PlayFor(r, nil, media...)
	}
}

// endSpan asks Asterisk to stop the span's recordings and hands the span
// to the service. The stops go out without waiting (stopLater); one that
// fails goes on the stuck list and the call goes on in any case. The span
// ends in the journal now, and its file is cut at this moment, measured
// from when the file started (the first RecordingStarted), so nothing
// Asterisk writes after the stop was asked for is kept. A track that never
// reported its start has no place in the file and is left out. A span
// paused when the parties changed leaves the next one paused
// (carryPause).
func (r *recorder) endSpan(c *engine.Call, result string) {
	sp := r.span
	if sp == nil {
		return
	}
	r.span, r.tellResumed = nil, false
	r.carryPause = result == "parties_changed" && sp.paused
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
	e := ended{ID: sp.id, At: now, Pauses: sp.pauses, Missing: sp.missingSides(first, now), Result: result, NoTranscript: neverTranscribed(c)}
	for i, t := range sp.tracks {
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
	refused := slices.ContainsFunc(sp.tracks, func(t *trackState) bool { return t.done && t.started.IsZero() })
	if e.Empty = !refused && heldNothing(first, sp.start, now, result); e.Empty {
		for _, t := range sp.tracks {
			for _, p := range t.earlier {
				e.Tracks = append(e.Tracks, trackInfo{Name: p.name})
			}
			e.Tracks = append(e.Tracks, trackInfo{Name: t.name})
		}
	}
	switch {
	case first.IsZero():
	case result == ResultFax:
		// Nothing of the fax goes into the file, also when Asterisk
		// stops the tracks late (a slow or lost stop command).
		e.LimitMS = max(1, (now.Sub(first) + faxCutSlack - sp.lost).Milliseconds())
	case result != "call_ended":
		// The call goes on: the file ends where the stop was asked for,
		// however late Asterisk stops (or never does).
		e.LimitMS = max(1, (now.Sub(first) - sp.lost).Milliseconds())
	}
	if e.LimitMS > 0 {
		e.Began, e.Lost = first, sp.lost
	}
	// The next server knows of the cut before anything else runs (P138b)
	r.svc.keepEnd(c, sp.row, &e, r.urgent || c.Record().Emergency)
	for _, t := range sp.tracks {
		r.stopTrack(c, t)
		if t.snoop != "" {
			c.HangupSnoop(t.snoop)
		}
	}
	c.UpdateSpan(sp.segment, func(s *engine.Segment) { s.EndedAt, s.Result = now, result })
	r.svc.enqueue(e)
	r.svc.publish(c, "recording.stopped", sp.id)
}

// finishedTrack notes a recording Asterisk reported done.
func (r *recorder) finishedTrack(name string) {
	if r.finished == nil {
		r.finished = map[string]bool{}
	}
	r.finished[name] = true
	r.unstuck(name)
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
		r.stopTrack(c, t)
		if t.snoop != "" {
			c.HangupSnoop(t.snoop)
		}
		if t.ended.IsZero() {
			t.ended = c.Now()
		}
		t.earlier = append(t.earlier, piece{name: t.name, started: t.started, ended: t.ended})
		t.part++
		t.name = fmt.Sprintf("%s%s-%dm%d", NamePrefix, sp.id, i+1, t.part)
		t.snoop = asterisk.ChannelID(fmt.Sprintf("%s%s-s%dm%d", NamePrefix, sp.id, i+1, t.part))
		t.leg, t.started, t.ended, t.asked, t.done, t.muted = to, time.Time{}, time.Time{}, false, false, false
		if err := c.SnoopFor(r, to, t.snoop, asterisk.DirectionIn); err != nil {
			c.Logger().Warn("could not follow a party that moved; its side of the recording stops", "err", err)
			t.snoop = ""
		}
	}
}

func (r *recorder) End(c *engine.Call) {
	if r.worded {
		dropWord(c, wordPrefix)
	}
	if r.pending != nil {
		r.pending = nil
	}
	r.held = nil
	for _, w := range r.stopWaiters {
		close(w)
	}
	r.stopWaiters = nil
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
	} else if r.held != nil {
		s.Recording, s.Paused = true, true
	}
	if (s.Recording || r.busyStopping()) && ext != "" && ext == r.by {
		s.MayControl = true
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

// consentNumbers are the numbers of the parties whose yes covers a
// recording a call flow started: each party outside the server that said
// yes (engine.ValueRecordingAsked), once, "anonymous" for one without a
// number (#1770).
func consentNumbers(c *engine.Call, parties []*engine.Leg) []string {
	asked, _ := c.Value(engine.ValueRecordingAsked).([]string)
	var out []string
	for _, l := range parties {
		if l.Gone || l.Trunk == "" && l.Device.ExtensionID != "" || !slices.Contains(asked, l.Seat()) {
			continue
		}
		n := l.Number
		if n == "" {
			n = numbering.Anonymous
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// refused reports whether the caller said no to recording in a call flow
// (engine.ValueRecording): then nothing on the call is recorded, by a rule
// or on demand.
func refused(c *engine.Call) bool { return c.StringValue(engine.ValueRecording) == "no" }

// queueCallback is the journal segment of a call a queue placed to call a
// caller back (queues.SegmentCallback).
const queueCallback = "queue_callback"

// callbackAgent reports whether the call is a queue's callback and which
// extension it rang: the engine placed it from that agent's phone, so the
// agent's leg is the call's caller.
func callbackAgent(c *engine.Call) (string, bool) {
	for _, sg := range c.Record().Segments {
		if sg.Kind == queueCallback {
			return sg.ExtensionID, true
		}
	}
	return "", false
}

// noteCalledBack keeps the channel of the person a queue's callback
// called back, once the agent and they are the call's only parties. No
// one else can be on it before then; a colleague the call is transferred
// to later is never them.
func (r *recorder) noteCalledBack(c *engine.Call) {
	if r.calledBack != "" {
		return
	}
	agent, callback := callbackAgent(c)
	if !callback {
		return
	}
	var live []*engine.Leg
	for _, l := range c.Parties() {
		if !l.Gone {
			live = append(live, l)
		}
	}
	if len(live) != 2 {
		return
	}
	for _, l := range live {
		if l != c.Caller() && (l.Trunk != "" || l.Device.ExtensionID != agent) {
			r.calledBack = l.Channel
		}
	}
}

// mayAgree reports whether leg's key agrees to the recording: only the
// person who came through the queue agrees for themselves, never the
// agent or a colleague (#416). That is the caller, and on a queue's
// callback the person it called back.
func (r *recorder) mayAgree(c *engine.Call, leg *engine.Leg) bool {
	if leg == nil || leg.Gone {
		return false
	}
	if _, callback := callbackAgent(c); callback {
		return r.calledBack != "" && leg.Channel == r.calledBack
	}
	return leg == c.Caller()
}
