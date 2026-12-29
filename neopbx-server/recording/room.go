package recording

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Recording a conference room (docs/conferences.md).
//
// The room's recorder records the room's bridge, mixed, into one file per
// stretch, by the room's own rule (DecideRoom): from the moment two people
// talk, or when a moderator starts it. Nobody is recorded before they heard
// the announcement the rules ask for: the room hears it before a recording
// starts, and whoever comes later hears it before they enter. Whoever had
// the room on hold meanwhile hears it as they come back. Someone who
// keeps the room from being recorded (they object, said no before, or a
// rule protects them) enters only once the recording has stopped.
//
// The recording belongs to the room's department: being in the room gives
// nobody access to it, so it lists no parties.

// ErrRoomQuiet: a moderator started a recording while fewer than two
// people talk in the room.
var ErrRoomQuiet = errors.New("recording: nobody talks in the conference room yet")

const (
	// maxTurns is how often one person comes back without having heard the
	// notice: the last time the recording goes on without them, for the rest of
	// the conference (#2895).
	maxTurns = 2
	// maxHalts is how often all of them together do: then the recording stops,
	// until a moderator records again (#2760, #2795).
	maxHalts = 6
	// holdCheck is how often the recorder makes sure that whoever missed the
	// notice still has the room on hold.
	holdCheck = 2 * time.Second
)

// ErrNoticeFailed: the announcement the rules ask for could not play, so
// the room is not recorded.
var ErrNoticeFailed = errors.New("recording: the announcement could not play")

// roomRecorder records one room while people are in it.
type roomRecorder struct {
	svc      *Service
	decision RoomDecision
	span     *roomSpan
	pending  *roomPending
	// waiting are the people held before the bridge, by their call.
	waiting map[string]*roomEntrant
	// objected are the calls of people who objected; they hold for as long
	// as the person is in the room.
	objected map[string]bool
	// missed are the calls of people who had the room on hold for a part
	// of the last announcement they should have heard. again says that one
	// of them may have come back while the server restarted or had no
	// connection to Asterisk.
	missed map[string]bool
	again  bool
	// turns counts how often each person (personKey) came back without having
	// heard the notice, halts how often the recording was held up for it. halted
	// says that this was too often. out are the people in no recording of this
	// conference any more, unless a moderator records again after a halt
	// (recordAgain). outNow are their calls in the room.
	turns  map[string]int
	halts  int
	halted bool
	out    map[string]bool
	outNow []string
	// told are the calls of those of them who heard that they are left out
	// (tellLeftOut).
	told map[string]bool
	// tell: a moderator recorded again after a halt. For the rest of the
	// conference nobody is recorded before they heard a notice, also where
	// the rules ask for none.
	tell bool
	// cut is where the last file of this conference that ended early ends;
	// last is the span that ended for the notice that plays or waits now,
	// and where its file ends.
	cut  engine.RecordingCut
	last engine.RecordingCut
	// back is when the first of those who come back now did (returned).
	back time.Time
	// stopped: a moderator stopped it, so it starts again only by hand.
	// failed: a start failed or the storage is full; it is not tried again
	// until the room empties or a moderator starts it.
	stopped bool
	failed  bool
	// stopping is the Asterisk recording whose stop was asked for; stuck
	// says that stop failed twice. No other recording starts next to it.
	stopping string
	tries    int
	stuck    bool
	// onStopped run once the stop is answered: people who wait before the
	// bridge, and API requests.
	onStopped []func(ok bool)
}

// roomTrack ends the name of a room's recording in Asterisk, so one found
// without anything else is known as a room's (adoptOrphans).
const roomTrack = "-r"

// roomSpan is one recorded stretch: one file.
type roomSpan struct {
	id string
	// row is what the span's row says, and saved that it is written; else the
	// queue writes it, or the server that takes the room over (#2855).
	row     started
	saved   *atomic.Bool
	track   string
	start   time.Time
	askedAt time.Time
	began   time.Time // RecordingStarted's time
	done    bool
	reason  string
	by      string
	account int64
	// rule started it, "" for a person. retention is the days it is kept, 0
	// for the setting.
	rule      string
	retention int
	level     int
	// segments are the journal segments of the people in the room, by call.
	segments map[string]int
	// never: someone in it may be the emergency service calling back.
	never bool
	// silent is the last moment at which whoever missed the notice surely
	// still had the room on hold, checked the time of the last check; zero
	// while nobody in the room missed it. The row keeps silent as the file's
	// end (limit_ms) in case nobody sees them come back.
	silent, checked time.Time
	watched         bool // checkHold runs
	// people: it holds only those who are not left out (LiveRoom.RecordPeople).
	people bool
	// lost is what the keys pressed so far took out of the file (keyLoss).
	lost time.Duration
}

// roomPending is a recording that waits for its announcement.
type roomPending struct {
	reason, by string
	account    int64
	// playback is "" while someone still hears a prompt of their own.
	playback  asterisk.PlaybackID
	objection string
	level     int
	// quiet: everybody it records heard the notice already.
	quiet bool
}

// roomEntrant is a person who hears the announcement before they enter.
type roomEntrant struct {
	call      *engine.Call
	playback  asterisk.PlaybackID
	objection string
	level     int
	enter     func()
	refuse    func(prompt string)
}

// Room is the engine's Conferences.Companion.
func (s *Service) Room() engine.ConferenceCompanion {
	return &roomRecorder{svc: s, waiting: map[string]*roomEntrant{}, objected: map[string]bool{}, missed: map[string]bool{},
		turns: map[string]int{}, out: map[string]bool{}, told: map[string]bool{}}
}

// person collects what the rules look at for a person's call.
func (r *roomRecorder) person(l *engine.LiveRoom, c *engine.Call) RoomPerson {
	rec := c.Record()
	p := RoomPerson{Refused: refused(c) || c.HelpLine() || r.objected[c.ID]}
	p.Facts = Facts{Direction: string(rec.Direction), Emergency: rec.Emergency, TrunkID: rec.TrunkID, DepartmentID: rec.DepartmentID}
	if r.svc.queuesOf != nil {
		p.Facts.QueueIDs = r.svc.queuesOf(rec)
	}
	leg := c.Caller()
	if leg == nil {
		return p
	}
	if leg.Trunk != "" {
		p.Facts.TrunkID = leg.Trunk
	}
	if ext := leg.Device.ExtensionID; ext != "" {
		party := Party{ExtensionID: ext}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		if x, err := l.Directory().Extension(ctx, ext); err == nil {
			party.DepartmentID = x.DepartmentID
		}
		cancel()
		p.Facts.Parties = []Party{party}
	}
	return p
}

// decide reads the rules for the people in the room and, with extra, for
// someone about to enter.
func (r *roomRecorder) decide(l *engine.LiveRoom, extra *engine.Call) RoomDecision {
	var people []RoomPerson
	for _, c := range l.Calls() {
		people = append(people, r.person(l, c))
	}
	if extra != nil {
		people = append(people, r.person(l, extra))
	}
	return DecideRoom(r.svc.rules(), l.Room().ID, people)
}

// active reports whether the room is recorded or about to be.
func (r *roomRecorder) active() bool { return r.span != nil || r.pending != nil }

// allowed reports whether a recording started for reason may go on.
func (d RoomDecision) allowed(reason string) bool {
	if reason == ReasonOnDemand {
		return d.OnDemand
	}
	return d.Auto
}

// Changed decides about the room as it is now.
func (r *roomRecorder) Changed(l *engine.LiveRoom) {
	before := r.State()
	if l.Unseen() {
		r.askAgain(l)
	}
	r.decision = r.decide(l, nil)
	r.outNow = nil
	for _, c := range l.Calls() {
		if r.leftOut(c) {
			r.outNow = append(r.outNow, c.ID)
		}
	}
	r.follow(l)
	r.watchHold(l)
	r.noteSegments(l)
	if r.span != nil && r.span.people {
		for _, c := range r.recorded(l) {
			l.AlsoRecord(c)
		}
	}
	r.tellLeftOut(l)
	if !r.State().Same(before) {
		l.StateChanged()
	}
}

// tellLeftOut tells whoever is in the room and not in its recording that they
// are not, once for as long as they stay: as they are left out, or as they come
// into a room that is recorded without them. Only they hear it, and neither the
// room nor the recording waits for it (#2931).
func (r *roomRecorder) tellLeftOut(l *engine.LiveRoom) {
	if r.span == nil {
		return
	}
	for _, c := range l.Calls() {
		if r.told[c.ID] || !r.leftOut(c) || l.OnHold(c) {
			continue
		}
		media, err := r.svc.notice(l.Room().DepartmentID, "recording.left_out", "")
		if err == nil && len(media) > 0 {
			if _, err := l.Play(c, media...); err != nil {
				continue // the next change in the room tries again
			}
		} else {
			l.Logger().Warn("a person could not hear that the conference is recorded without them", "call", c.ID, "err", err)
		}
		r.told[c.ID] = true
		l.StateChanged() // the next server need not say it again
	}
}

// personKey is a person across the calls they make into the room: their
// extension, else their number. Callers without a number are one person: each
// could be the one who called before.
func personKey(c *engine.Call) string {
	leg, number := c.Caller(), c.Record().From.Number
	if leg != nil && leg.Device.ExtensionID != "" {
		return "extension " + leg.Device.ExtensionID
	}
	if leg != nil && leg.Number != "" {
		number = leg.Number
	}
	if number != "" && !(c.Record().Anonymous && c.Record().Direction == engine.DirectionInbound) {
		return "number " + number
	}
	return "hidden"
}

// leftOut reports whether a person is in no recording of this conference.
func (r *roomRecorder) leftOut(c *engine.Call) bool { return len(r.out) > 0 && r.out[personKey(c)] }

// recorded are the people in the room a recording without those left out holds.
// Whoever missed the notice is not in it before they heard one.
func (r *roomRecorder) recorded(l *engine.LiveRoom) []*engine.Call {
	return slices.DeleteFunc(l.Calls(), func(c *engine.Call) bool { return r.missed[c.ID] || r.leftOut(c) })
}

// countTurn counts the people who came back without having heard the notice.
// Whoever did so maxTurns times is left out from now on. halted says that the
// recording was held up too often: it stops for the rest of the conference, and
// the room hears it. again says that somebody has to hear the notice before the
// recording goes on.
func (r *roomRecorder) countTurn(l *engine.LiveRoom) (halted, again bool) {
	var by *engine.Call
	again = r.again
	note := func(action string, c *engine.Call, missed int) {
		who := map[string]any{"call_id": c.ID, "missed": missed}
		if kind, id, ok := strings.Cut(personKey(c), " "); ok {
			who[map[string]string{"extension": "extension_id", "number": "number"}[kind]] = id
		}
		r.svc.enqueue(note{action: action, target: "conference_room", id: l.Room().ID, department: l.Room().DepartmentID, details: who})
	}
	for _, c := range l.Calls() {
		if !r.missed[c.ID] || l.OnHold(c) {
			continue
		}
		by = c
		key := personKey(c)
		if r.turns[key]++; r.turns[key] < maxTurns {
			again = true
			continue
		}
		delete(r.missed, c.ID)
		if !r.out[key] {
			r.out[key] = true
			r.outNow = append(r.outNow, c.ID)
			l.Logger().Warn("the same person missed the recording notice more than once; the conference is recorded without them", "call", c.ID)
			note("recording.left_out", c, r.turns[key])
		}
	}
	if by == nil {
		return false, again
	}
	if r.halts++; r.halts < maxHalts {
		return false, again
	}
	r.halted = true
	l.Logger().Warn("the recording notice was missed too often; the conference is not recorded any more", "call", by.ID)
	note("recording.halted", by, r.halts)
	if r.span == nil {
		// The file ended when the notice began again
		r.haltLast()
	}
	r.drop(l, "stopped")
	r.sayStopped(l, func(bool) {})
	return true, false
}

// haltLast says of the last file of this conference that it is the last one as
// the notice was missed too often.
func (r *roomRecorder) haltLast() {
	if r.last.Recording == "" {
		return
	}
	if r.cut.Recording != r.last.Recording {
		r.cut = r.last
	}
	r.cut.Reason = CutHalted
	r.svc.enqueue(roomHalted{ID: r.last.Recording, From: r.last.From})
}

// sayStopped tells the room, once Asterisk answered, whether its recording
// stopped.
func (r *roomRecorder) sayStopped(l *engine.LiveRoom, done func(ok bool)) {
	r.afterStop(l, func(ok bool) {
		key := "recording.stopped"
		if !ok {
			key = "recording.not_stopped"
		}
		if media, err := r.svc.notice(l.Room().DepartmentID, key, ""); err == nil && len(media) > 0 && len(l.Calls()) > 0 {
			_, _ = l.Play(nil, media...)
		}
		done(ok)
	})
}

// missedBySome reports whether someone in the room missed the notice.
func (r *roomRecorder) missedBySome(l *engine.LiveRoom) bool {
	return slices.ContainsFunc(l.Calls(), func(c *engine.Call) bool { return r.missed[c.ID] })
}

// watchHold keeps, while the room is recorded and someone in it missed the
// notice, the last moment they surely had the room on hold. A server that
// stops, or loses Asterisk, does not see them come back: the file then
// ends at that moment, whoever stops the recording (#2760).
func (r *roomRecorder) watchHold(l *engine.LiveRoom) {
	sp := r.span
	if sp == nil {
		return
	}
	if !r.missedBySome(l) {
		if !sp.silent.IsZero() && !r.again {
			sp.silent, sp.checked = time.Time{}, time.Time{}
			r.keepLimit(l, sp, 0)
		}
		return
	}
	r.holdFrom(l)
}

// holdFrom keeps this moment as the last one at which whoever missed the
// notice surely has the room on hold, unless there is one. Where nothing keeps
// it, neither Asterisk nor the database, the recording ends here (#2896).
func (r *roomRecorder) holdFrom(l *engine.LiveRoom) {
	sp := r.span
	if sp == nil || !sp.silent.IsZero() {
		return
	}
	now := l.Now()
	sp.silent, sp.checked = now, now
	if !r.keepLimit(l, sp, sp.limit(now)) {
		l.Logger().Error("nothing keeps where the recording is clean, and someone in the conference missed the notice; it stops", "recording", sp.id)
		r.failed = true
		r.endSpan(l, "failed")
		r.sayStopped(l, func(bool) {})
		return
	}
	if !sp.watched {
		sp.watched = true
		r.checkHold(l, sp)
	}
}

// keepLimit keeps where the file ends should nobody end it: Asterisk has it,
// or when it does not take it the database, before anything else runs. It
// reports false when neither does.
func (r *roomRecorder) keepLimit(l *engine.LiveRoom, sp *roomSpan, ms int64) bool {
	sp.row.LimitMS = ms
	kept := r.svc.keepSpan(l, sp.row, nil) || r.svc.saveLimit(roomLimit{sp.id, ms})
	r.svc.enqueue(roomLimit{sp.id, ms})
	return kept
}

// checkHold moves the moment on. An event may still be on its way, so each
// check vouches for the time of the one before. Only one of it runs at a
// time (watched), or that would be no whole holdCheck ago.
func (r *roomRecorder) checkHold(l *engine.LiveRoom, sp *roomSpan) {
	l.After(holdCheck, func() {
		if r.span != sp || sp.silent.IsZero() {
			sp.watched = false
			return
		}
		if l.Reachable() {
			sp.silent, sp.checked = sp.checked, l.Now()
			r.keepLimit(l, sp, sp.limit(sp.silent))
		}
		r.checkHold(l, sp)
	})
}

// moment is where the span's file ends when it is cut at a moment: not before
// Asterisk began it.
func (sp *roomSpan) moment(at time.Time) time.Time {
	if at = at.Add(-sp.lost); at.Before(sp.began) {
		return sp.began
	}
	return at
}

// clock is the moment at which limit is ms.
func (sp *roomSpan) clock(ms int64) time.Time {
	return sp.began.Add(time.Duration(ms)*time.Millisecond + sp.lost)
}

// limit is the length of the file up to a moment, at least 1: 0 is no
// limit.
func (sp *roomSpan) limit(at time.Time) int64 {
	if sp.began.IsZero() {
		return 1
	}
	return max(1, (at.Sub(sp.began) - sp.lost).Milliseconds())
}

// askAgain plays the announcement again to the people at the door after the
// connection to Asterisk was lost: it may have ended unseen, and they
// would wait for ever.
func (r *roomRecorder) askAgain(l *engine.LiveRoom) {
	for _, x := range slices.Collect(maps.Values(r.waiting)) {
		if id := x.playback; id != "" && r.waiting[x.call.ID] == x {
			l.StopPlayback(id)
			delete(r.waiting, x.call.ID)
			r.missed[x.call.ID] = true
			r.admit(l, x)
		}
	}
}

// returned notes who has the room on hold while an announcement plays, and
// reports whether someone who missed one hears the room again.
func (r *roomRecorder) returned(l *engine.LiveRoom) bool {
	for id, x := range r.waiting {
		if x.playback != "" && l.OnHold(x.call) {
			r.missed[id] = true
		}
	}
	if l.Unseen() && (len(r.missed) > 0 || r.pending != nil && r.pending.playback != "") {
		// Its announcement may have ended unseen too: it plays again
		r.again = true
	}
	again := r.again
	r.back = time.Time{}
	for _, c := range l.Calls() {
		switch {
		case !l.OnHold(c):
			if r.missed[c.ID] {
				again = true
				if at := l.OffHoldAt(c); !at.IsZero() && (r.back.IsZero() || at.Before(r.back)) {
					r.back = at
				}
			}
		case r.pending != nil && r.pending.playback != "" && !r.leftOut(c):
			r.missed[c.ID] = true
		}
	}
	return again
}

func (r *roomRecorder) follow(l *engine.LiveRoom) {
	d, returned := r.decision, r.returned(l)
	if !l.Talks() {
		r.drop(l, "parties_changed")
		return
	}
	level := announceLevel(d.Announcement)
	switch {
	case r.span != nil:
		if !d.allowed(r.span.reason) {
			r.endSpan(l, "rule_changed")
			return
		}
		if level <= r.span.level && !returned {
			return
		}
		// Someone's rules ask for more than the room has heard, or someone
		// comes back from hold who missed it: the room hears the
		// announcement before the recording goes on
		halted, again := false, true
		if returned {
			if halted, again = r.countTurn(l); halted {
				return
			}
		}
		was := r.span
		r.endSpan(l, "parties_changed")
		r.pending = &roomPending{reason: was.reason, by: was.by, account: was.account, quiet: !again && level <= was.level, level: was.level}
	case r.pending != nil:
		if !d.allowed(r.pending.reason) {
			r.drop(l, "rule_changed")
			return
		}
		if r.pending.playback != "" {
			again := false
			if returned {
				halted := false
				if halted, again = r.countTurn(l); halted {
					return
				}
			}
			if level > r.pending.level || again {
				l.StopPlayback(r.pending.playback)
				r.pending.playback = ""
				break
			}
			return
		}
	case d.Auto && !r.stopped && !r.failed && !r.halted && r.anyone(l):
		r.pending, r.last = &roomPending{reason: ReasonRule}, engine.RecordingCut{}
	default:
		return
	}
	r.announce(l)
}

// anyone reports whether a recording would hold somebody: not when everybody
// has the room on hold or is left out.
func (r *roomRecorder) anyone(l *engine.LiveRoom) bool {
	return len(r.out) == 0 || slices.ContainsFunc(l.Calls(), func(c *engine.Call) bool { return !r.leftOut(c) && !l.OnHold(c) })
}

// announce plays the pending recording's announcement into the room once
// everybody can hear it and no older recording runs, or starts at once
// when the rules ask for none.
func (r *roomRecorder) announce(l *engine.LiveRoom) {
	p := r.pending
	if p == nil || p.playback != "" || r.stopping != "" || l.Prompted() {
		// The answer of the stop or the end of the prompt brings it back
		return
	}
	d := r.decision
	if p.quiet && !r.again && announceLevel(d.Announcement) <= p.level {
		r.startSpan(l)
		return
	}
	p.level, p.objection = announceLevel(d.Announcement), ""
	r.again = false
	for _, c := range l.Calls() {
		delete(r.missed, c.ID) // not of the people at the door
	}
	key := noticeKey(d.Announcement)
	if key == "" && (p.reason == ReasonOnDemand || r.tell) {
		key = "recording.started"
	}
	if key == "" {
		r.startSpan(l)
		return
	}
	media, err := r.svc.notice(l.Room().DepartmentID, key, d.ObjectionKey)
	var id asterisk.PlaybackID
	if err == nil && len(media) > 0 {
		id, err = l.Play(nil, media...)
	}
	if err != nil || id == "" {
		if key == "recording.started" && !r.tell {
			r.startSpan(l)
			return
		}
		// A notice the rules ask for that cannot play: no recording
		l.Logger().Warn("the recording notice did not play; the conference is not recorded", "prompt", key, "err", err)
		r.pending, r.failed = nil, true
		return
	}
	p.playback = id
	for _, c := range l.Calls() {
		if l.OnHold(c) && !r.leftOut(c) {
			r.missed[c.ID] = true
		}
	}
	if key == "recording.notice_key" {
		p.objection = d.ObjectionKey
	}
}

func noticeKey(announcement string) string {
	switch announcement {
	case AnnounceNotice:
		return "recording.notice"
	case AnnounceNoticeKey:
		return "recording.notice_key"
	}
	return ""
}

func (r *roomRecorder) startSpan(l *engine.LiveRoom) {
	p := r.pending
	r.pending = nil
	if p == nil {
		return
	}
	if !r.svc.MayRecord() {
		r.failed = true
		r.svc.storageFullHit()
		return
	}
	now := l.Now()
	sp := &roomSpan{id: newID(), saved: new(atomic.Bool), start: now, askedAt: now, reason: p.reason, by: p.by, account: p.account, level: p.level, segments: map[string]int{}}
	if rule := r.decision.Rule; rule != nil {
		sp.retention = rule.RetentionDays
		if sp.reason == ReasonRule {
			sp.rule = rule.ID
		}
	}
	sp.track = NamePrefix + sp.id + roomTrack
	who := r.recorded(l)
	if sp.people = len(r.out) > 0; sp.people && len(who) == 0 {
		return // nobody to record: the next change in the room decides again
	}
	sp.never = slices.ContainsFunc(l.Calls(), neverTranscribed)
	sp.row = startedRoom(l, sp)
	missed := r.missedBySome(l)
	if missed {
		sp.row.LimitMS = sp.limit(now)
	}
	// Before Asterisk records anything: whatever it writes has an entry
	kept := r.svc.keepSpan(l, sp.row, nil)
	if missed && !kept {
		// Without a moment the file would be kept whole if everybody leaves
		// while the server is down
		l.Logger().Warn("someone in the conference missed the notice and Asterisk does not keep the moment; it is not recorded")
		r.failed = true
		return
	}
	var err error
	if sp.people {
		err = l.RecordPeople(sp.track, who)
	} else {
		err = l.Record(sp.track)
	}
	if err != nil {
		l.Logger().Warn("could not record the conference", "err", err)
		for _, c := range l.Calls() {
			if !r.leftOut(c) {
				// As in a call: it never ran (neverRan)
				c.AddSpan(engine.Segment{Kind: "recording", RecordingID: sp.id, StartedAt: now, EndedAt: now, Result: "failed"})
				c.SaveNow()
			}
		}
		if kept {
			r.svc.enqueue(notRecorded{sp.id})
		}
		r.failed = true
		return
	}
	if !kept {
		r.svc.saveStart(&sp.row)
	}
	r.span = sp
	r.svc.enqueue(sp.row)
	r.watchHold(l)
	r.noteSegments(l)
	l.Logger().Info("recording the conference", "recording", sp.id, "reason", sp.reason)
}

// live is the cut of a recording as its room's live state says it.
func (c Cut) live(id string) engine.RecordingCut {
	return engine.RecordingCut{Recording: id, Reason: c.Reason, From: c.From, To: c.To, LeftOut: c.LeftOut}
}

// startedRoom is what the recording's row says of a span and its room.
func startedRoom(l *engine.LiveRoom, sp *roomSpan) started {
	room := l.Room()
	return started{ID: sp.id, row: sp.saved, DepartmentID: room.DepartmentID, Direction: DirectionInternal, Reason: sp.reason, RuleID: sp.rule, StartedBy: sp.by,
		AccountID: sp.account, At: sp.start, Tracks: []string{sp.track}, From: CallParty{Number: room.Number, Name: room.Name}, RoomID: room.ID,
		RetentionDays: sp.retention, NoTranscript: sp.never, LeftOut: sp.people}
}

// noteSegments gives everyone in the room a recording segment in their
// call's journal while the room is recorded.
func (r *roomRecorder) noteSegments(l *engine.LiveRoom) {
	if r.span == nil {
		return
	}
	for _, c := range l.Calls() {
		if !r.span.never && neverTranscribed(c) {
			// On the row at once: the next server may not see them in the room
			r.span.never, r.span.row.NoTranscript = true, true
			r.svc.keepSpan(l, r.span.row, nil)
			r.svc.enqueue(roomNever{r.span.id})
		}
		if _, ok := r.span.segments[c.ID]; !ok && !r.leftOut(c) {
			r.span.segments[c.ID] = c.AddSpan(engine.Segment{Kind: "recording", RecordingID: r.span.id})
		}
	}
}

// drop ends the recording, or the start that waits.
func (r *roomRecorder) drop(l *engine.LiveRoom, result string) {
	if p := r.pending; p != nil {
		r.pending = nil
		if p.playback != "" {
			l.StopPlayback(p.playback)
		}
	}
	r.endSpan(l, result)
}

// endSpan asks Asterisk to stop the recording and cuts its file at this
// moment, as recorder.endSpan does for a call.
func (r *roomRecorder) endSpan(l *engine.LiveRoom, result string) {
	sp := r.span
	if sp == nil {
		return
	}
	r.span = nil
	now := l.Now()
	end := now
	if !r.back.IsZero() && r.back.Before(end) && r.back.After(sp.start) {
		// Not when the engine heard of it: it may be behind with its events
		end = r.back
	}
	e := ended{ID: sp.id, At: now, Result: result}
	if r.halted {
		e.Cut = Cut{Reason: CutHalted, From: sp.moment(end)}
	}
	if (r.again || l.Blind()) && !sp.silent.IsZero() {
		// Someone who missed the notice may have come back unseen
		end = sp.silent
		l.Logger().Warn("the recording ends where someone who missed the notice was surely on hold; the rest is cut", "recording", sp.id, "cut", now.Sub(end))
		r.svc.enqueue(noteCut(sp.id, l.Room().DepartmentID, sp.limit(end)))
		e.Cut.From, e.Cut.To = sp.moment(end), now
		if !r.halted {
			e.Cut.Reason = CutNoticeMissed
		}
	}
	gaveUp := sp.began.IsZero() && l.GaveUp(sp.track)
	if e.Empty = gaveUp || heldNothing(sp.began, sp.start, now, result); e.Empty {
		// The file before it is the last one of this conference
		e.Tracks = []trackInfo{{Name: sp.track}}
		if r.halted {
			r.haltLast()
		}
	} else {
		e.Cut.LeftOut = sp.people
		if sp.people && e.Cut.Reason == "" {
			e.Cut.Reason, e.Cut.From = CutLeftOut, sp.start
		} else if e.Cut.Reason != "" {
			r.cut = e.Cut.live(sp.id)
		}
		r.last = engine.RecordingCut{Recording: sp.id, From: sp.moment(end), LeftOut: sp.people}
		if !sp.began.IsZero() {
			e.Tracks = []trackInfo{{Name: sp.track}}
			e.LimitMS, e.Began, e.Lost = sp.limit(end), sp.began, sp.lost
		}
	}
	for _, c := range l.Calls() {
		if i, ok := sp.segments[c.ID]; ok {
			c.UpdateSpan(i, func(s *engine.Segment) {
				if s.EndedAt, s.Result = now, result; gaveUp {
					s.EndedAt = s.StartedAt
				}
			})
		}
	}
	e.NoTranscript = sp.never
	r.svc.keepEnd(l, sp.row, &e, false)
	r.svc.enqueue(e)
	if !sp.done {
		r.stop(l, sp.track)
	}
	if sp.people {
		l.EndPeople()
	}
}

// stop asks Asterisk to stop a recording; it is asked twice at most. When
// both fail the file is cut all the same, and nothing else is recorded in
// the room until a stop works.
func (r *roomRecorder) stop(l *engine.LiveRoom, track string) {
	r.stopping, r.stuck = track, false
	r.tries++
	l.StopRecordingLater(track, func(err error) {
		if err == nil || errors.Is(err, asterisk.ErrNotFound) {
			r.svc.trackDone(track, false)
		}
		if r.stopping != track {
			return
		}
		if err != nil && !errors.Is(err, asterisk.ErrNotFound) {
			if r.tries < 2 {
				r.stop(l, track)
				return
			}
			l.Logger().Error("the recording of a conference could not be stopped; its file ends where the stop was asked for",
				"recording", track, "err", err)
			r.stuck = true
			r.answered(l, false)
			return
		}
		r.stopping, r.tries, r.stuck = "", 0, false
		r.answered(l, true)
	})
}

// answered goes on with what waited for a stop.
func (r *roomRecorder) answered(l *engine.LiveRoom, ok bool) {
	r.tries = 0
	waiting := r.onStopped
	r.onStopped = nil
	for _, fn := range waiting {
		fn(ok)
	}
	if ok {
		r.Changed(l)
	}
	l.StateChanged()
}

// afterStop runs fn once no recording runs in Asterisk any more: at once,
// or with the answer to the stop. One whose stop failed is asked again.
func (r *roomRecorder) afterStop(l *engine.LiveRoom, fn func(ok bool)) {
	if r.stopping == "" {
		fn(true)
		return
	}
	r.onStopped = append(r.onStopped, fn)
	if r.stuck {
		r.stop(l, r.stopping)
	}
}

// Entering lets a person into a room that is not recorded at once. In one
// that is, they hear the announcement first; someone who keeps the room
// from being recorded comes in once the recording has stopped.
func (r *roomRecorder) Entering(l *engine.LiveRoom, c *engine.Call, enter func(), refuse func(prompt string)) {
	r.admit(l, &roomEntrant{call: c, enter: enter, refuse: refuse})
}

// admit decides about a person at the door as the room and the rules are
// now. One who already heard an announcement hears the next one only when
// the rules ask for more by now, or when they had it on hold and are back.
func (r *roomRecorder) admit(l *engine.LiveRoom, x *roomEntrant) {
	c, enter := x.call, x.enter
	heard := x.playback != "" && (!r.missed[c.ID] || l.OnHold(c))
	if !r.active() && r.stopping == "" {
		enter()
		return
	}
	d := r.decide(l, c)
	if d.Blocked || !r.active() {
		r.letInUnrecorded(l, x)
		return
	}
	if r.leftOut(c) {
		enter()
		return
	}
	key := noticeKey(d.Announcement)
	if heard && announceLevel(d.Announcement) <= x.level {
		if r.missed[c.ID] {
			r.holdFrom(l) // before they are in the room
		}
		enter()
		return
	}
	if key == "" && (r.tell || r.span != nil && r.span.reason == ReasonOnDemand || r.pending != nil && r.pending.reason == ReasonOnDemand) {
		key = "recording.started"
	}
	if key == "" {
		enter()
		return
	}
	x.playback, x.objection, x.level = "", "", announceLevel(d.Announcement)
	media, err := r.svc.notice(l.Room().DepartmentID, key, d.ObjectionKey)
	if err == nil && len(media) > 0 {
		x.playback, err = l.Play(c, media...)
	}
	if err != nil || x.playback == "" {
		if key == "recording.started" && !r.tell {
			enter()
			return
		}
		l.Logger().Warn("a person joining a recorded conference could not hear the notice; the recording stops", "err", err)
		r.failed = true
		r.letInUnrecorded(l, x)
		return
	}
	if key == "recording.notice_key" {
		x.objection = d.ObjectionKey
	}
	r.waiting[c.ID] = x
	delete(r.missed, c.ID)
	if l.OnHold(c) {
		r.missed[c.ID] = true
	}
}

// letInUnrecorded stops the recording and lets a person in once Asterisk
// has stopped it. When it does not stop, they do not come in.
func (r *roomRecorder) letInUnrecorded(l *engine.LiveRoom, x *roomEntrant) {
	r.waiting[x.call.ID] = x
	r.drop(l, "parties_changed")
	r.afterStop(l, func(ok bool) {
		if r.waiting[x.call.ID] != x {
			return
		}
		delete(r.waiting, x.call.ID)
		if !ok {
			x.refuse("recording.not_stopped")
			return
		}
		x.enter()
	})
	l.StateChanged()
}

// Moving stops the recording before the phone number a person moves to can
// be heard (decision P138a (8)). Once it is in the room, everybody hears
// the announcement and the recording goes on, as the rules then say.
func (r *roomRecorder) Moving(l *engine.LiveRoom, _ *engine.Call, done func(ok bool)) {
	var again *roomPending
	if sp := r.span; sp != nil {
		again = &roomPending{reason: sp.reason, by: sp.by, account: sp.account}
	} else if p := r.pending; p != nil {
		again = &roomPending{reason: p.reason, by: p.by, account: p.account}
	}
	r.drop(l, "parties_changed")
	r.afterStop(l, func(ok bool) {
		done(ok)
		if ok && r.span == nil && r.pending == nil && !r.halted {
			r.pending = again
		}
	})
	l.StateChanged()
}

// Left forgets a person and ends their recording segment.
func (r *roomRecorder) Left(l *engine.LiveRoom, c *engine.Call) {
	delete(r.waiting, c.ID)
	delete(r.told, c.ID)
	if r.objected[c.ID] {
		delete(r.objected, c.ID)
		dropWord(c, roomWordPrefix)
	}
	if r.missed[c.ID] && l.Blind() && r.span != nil {
		// They may have come back, and spoken, before they left
		r.again = true
	}
	delete(r.missed, c.ID)
	if sp := r.span; sp != nil {
		if i, ok := sp.segments[c.ID]; ok {
			now := l.Now()
			c.UpdateSpan(i, func(s *engine.Segment) { s.EndedAt, s.Result = now, "left" })
			delete(sp.segments, c.ID)
		}
	}
}

// Key takes the objection key while the announcement plays: nothing is
// recorded while the person who pressed it is in the room.
func (r *roomRecorder) Key(l *engine.LiveRoom, c *engine.Call, digit string, pressed time.Duration) bool {
	if sp := r.span; sp != nil {
		if lost := r.svc.keyLoss(pressed); lost > 0 {
			sp.lost += lost
			l.StateChanged()
		}
	}
	if x := r.waiting[c.ID]; x != nil {
		if x.playback == "" || x.objection == "" || digit != x.objection {
			return true
		}
		l.StopPlayback(x.playback)
		x.playback = ""
		r.object(c)
		r.letInUnrecorded(l, x)
		return true
	}
	p := r.pending
	if p == nil || p.playback == "" || p.objection == "" || digit != p.objection {
		return false
	}
	r.object(c)
	r.drop(l, "objected")
	r.decision = r.decide(l, nil) // no moderator is offered a start now
	if media, err := r.svc.notice(l.Room().DepartmentID, "recording.objected", ""); err == nil && len(media) > 0 {
		_, _ = l.Play(nil, media...)
	}
	l.StateChanged()
	return true
}

func (r *roomRecorder) object(c *engine.Call) {
	r.objected[c.ID] = true
	ext := ""
	if leg := c.Caller(); leg != nil {
		ext = leg.Device.ExtensionID
	}
	c.AddSpan(engine.Segment{Kind: "recording", Result: "objected", ExtensionID: ext, EndedAt: c.Now()})
	if !r.svc.keepWord(c, roomWordPrefix, word{At: c.Now(), Objected: true}) {
		r.svc.saveCall(c)
	}
}

// Event follows the announcements and the recording.
func (r *roomRecorder) Event(l *engine.LiveRoom, ev asterisk.Event) {
	switch e := ev.(type) {
	case asterisk.PlaybackFinished:
		if p := r.pending; p != nil && p.playback == e.Playback.ID {
			r.decision = r.decide(l, nil)
			if !l.Talks() || !r.decision.allowed(p.reason) {
				r.pending = nil
				r.Changed(l)
				return
			}
			if announceLevel(r.decision.Announcement) > p.level {
				p.playback = ""
				r.announce(l)
				return
			}
			r.startSpan(l)
			r.tellLeftOut(l)
			l.StateChanged()
			return
		}
		for id, x := range r.waiting {
			if x.playback != "" && x.playback == e.Playback.ID {
				// Who is in the room and the rules may have changed meanwhile
				delete(r.waiting, id)
				r.admit(l, x)
				return
			}
		}
	case asterisk.RecordingStarted:
		if sp := r.span; sp != nil && sp.track == e.Recording.Name && sp.began.IsZero() {
			sp.began = e.At.At
			l.StateChanged()
		}
	case asterisk.RecordingFinished:
		r.trackDone(l, e.Recording.Name)
	case asterisk.RecordingFailed:
		l.Logger().Warn("the recording of a conference failed", "recording", e.Recording.Name, "cause", e.Recording.Cause)
		r.trackDone(l, e.Recording.Name)
	}
}

// trackDone follows a recording Asterisk ended, also one it ended itself.
func (r *roomRecorder) trackDone(l *engine.LiveRoom, name string) {
	r.svc.trackDone(name, true) // the engine may know it from no event of Asterisk
	if sp := r.span; sp != nil && sp.track == name {
		sp.done, r.failed = true, true
		r.endSpan(l, "failed")
		l.StateChanged()
	}
	if r.stopping == name && r.stuck {
		r.stopping, r.stuck = "", false
		r.answered(l, true)
	}
}

// Closed ends the recording of a room everyone left.
func (r *roomRecorder) Closed(l *engine.LiveRoom) { r.drop(l, "call_ended") }

// State says how the room is recorded.
func (r *roomRecorder) State() engine.ConferenceRecording {
	s := engine.ConferenceRecording{Recording: r.span != nil, Announcing: r.pending != nil}
	s.MayStop = (r.active() || r.stuck) && r.decision.OnDemand
	s.MayStart = !r.active() && r.stopping == "" && (r.decision.OnDemand || r.mayAgain())
	s.Halted, s.Cut, s.LeftOut = r.halted, r.cut, slices.Clone(r.outNow)
	return s
}

// mayAgain reports whether a moderator may let the room be recorded again
// after it was ended for someone who kept missing the notice, or once more
// when the notice could not play then: also where a rule records it and
// nobody may stop that (#2795).
func (r *roomRecorder) mayAgain() bool { return r.ended() && r.decision.Auto }

func (r *roomRecorder) ended() bool { return r.halted || r.tell && r.failed }

// control runs a moderator's start or stop. done is called once, with the
// answer to a stop.
func (r *roomRecorder) control(l *engine.LiveRoom, action, ext string, account int64, done func(error)) {
	r.decision = r.decide(l, nil)
	if !r.decision.OnDemand && !(action == ActionStop && r.stuck) && !(action == ActionStart && r.mayAgain()) {
		done(ErrNotAllowed)
		return
	}
	switch action {
	case ActionStart:
		switch {
		case r.span != nil:
			done(ErrAlreadyRunning)
		case r.pending != nil:
			done(ErrAnnouncing)
		case r.stopping != "":
			done(ErrStopFailed)
		case !l.Talks():
			done(ErrRoomQuiet)
		case !r.svc.MayRecord():
			r.svc.storageFullHit()
			done(ErrStorageFull)
		default:
			again := r.ended()
			r.stopped, r.failed = false, false
			r.pending, r.last = &roomPending{reason: ReasonOnDemand, by: ext, account: account}, engine.RecordingCut{}
			if again {
				r.recordAgain()
			}
			r.announce(l)
			l.StateChanged()
			if r.failed {
				done(ErrNoticeFailed)
				return
			}
			done(nil)
		}
	case ActionStop:
		if !r.active() && r.stopping == "" {
			done(ErrNotRecording)
			return
		}
		r.stopped = true
		r.drop(l, "stopped")
		r.sayStopped(l, func(ok bool) {
			if !ok {
				done(ErrStopFailed)
				return
			}
			done(nil)
		})
		l.StateChanged()
	default:
		done(errors.New("recording: unknown action"))
	}
}

// recordAgain lets the room be recorded after it was ended for someone who
// kept missing the notice: everybody hears it from the start before
// anything is recorded, also whoever hears an older one at the door. So whoever
// was left out is in the recording again once they heard it. Nobody's own count
// starts anew, only the room's: who misses it once more is left out at once.
func (r *roomRecorder) recordAgain() {
	r.halted = false
	r.out, r.outNow, r.told = map[string]bool{}, nil, map[string]bool{}
	r.halts = 0
	r.tell = true
	if !r.decision.OnDemand {
		r.pending.reason, r.pending.by, r.pending.account = ReasonRule, "", 0
	}
	for id, x := range r.waiting {
		if x.playback != "" {
			r.missed[id] = true
		}
	}
}

// Rooms is what the routes need of the engine's conference rooms.
type Rooms interface {
	WithConference(ctx context.Context, roomID string, fn func(r *engine.LiveRoom, comp engine.ConferenceCompanion) error) error
}

// ControlRoom runs a moderator's start or stop of a room's recording. ext
// is their extension, "" for none. A stop answers once Asterisk stopped it.
func (s *Service) ControlRoom(ctx context.Context, rooms Rooms, roomID, action, ext string, account int64) error {
	out := make(chan error, 1)
	if err := rooms.WithConference(ctx, roomID, func(l *engine.LiveRoom, comp engine.ConferenceCompanion) error {
		r, ok := comp.(*roomRecorder)
		if !ok {
			return ErrNoRecorder
		}
		r.control(l, action, ext, account, func(err error) { out <- err })
		return nil
	}); err != nil {
		return err
	}
	select {
	case err := <-out:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SetRooms sets what hears that the rules changed: the engine's rooms
// (engine.Engine.ConferencesChanged).
func (s *Service) SetRooms(changed func()) { s.rooms.Store(&changed) }

func (s *Service) roomsChanged() {
	if fn := s.rooms.Load(); fn != nil && *fn != nil {
		(*fn)()
	}
}

// roomTakeover is the recorder's state for a fresh server.
type roomTakeover struct {
	Span     *roomSpanState `json:"span,omitempty"`
	Pending  *roomPendState `json:"pending,omitempty"`
	Objected []string       `json:"objected,omitempty"`
	Missed   []string       `json:"missed,omitempty"`
	Turns    map[string]int `json:"restarts,omitempty"`
	Halts    int            `json:"halts,omitempty"`
	Out      []string       `json:"out,omitempty"`
	Told     []string       `json:"told,omitempty"`
	Halted   bool           `json:"halted,omitempty"`
	Stopped  bool           `json:"stopped,omitempty"`
	Failed   bool           `json:"failed,omitempty"`
	Stopping string         `json:"stopping,omitempty"`
	Tell     bool           `json:"tell,omitempty"`

	Cut  engine.RecordingCut `json:"cut,omitzero"`
	Last engine.RecordingCut `json:"last,omitzero"`
}

type roomPendState struct {
	Reason  string `json:"reason"`
	By      string `json:"by,omitempty"`
	Account int64  `json:"account,omitempty"`
}

type roomSpanState struct {
	ID      string    `json:"id"`
	Track   string    `json:"track,omitempty"`
	Start   time.Time `json:"start"`
	AskedAt time.Time `json:"asked_at"`
	Began   time.Time `json:"began,omitzero"`
	Reason  string    `json:"reason"`
	By      string    `json:"by,omitempty"`
	Account int64     `json:"account,omitempty"`
	Rule    string    `json:"rule,omitempty"`
	// Retention are the days it is kept, 0 for the setting.
	Retention int            `json:"retention,omitempty"`
	Unsaved   bool           `json:"unsaved,omitempty"`
	Level     int            `json:"level,omitempty"`
	Segments  map[string]int `json:"segments,omitempty"`
	Never     bool           `json:"never,omitempty"`
	People    bool           `json:"people,omitempty"`
	Lost      time.Duration  `json:"lost,omitempty"`
}

// TakeoverSnapshot is what a fresh server needs to go on with the
// recording: Asterisk keeps writing the same file across the restart.
func (r *roomRecorder) TakeoverSnapshot() json.RawMessage {
	s := roomTakeover{Stopped: r.stopped, Failed: r.failed, Stopping: r.stopping, Turns: r.turns, Halts: r.halts, Halted: r.halted,
		Last: r.last, Tell: r.tell, Cut: r.cut}
	for id := range r.objected {
		s.Objected = append(s.Objected, id)
	}
	slices.Sort(s.Objected)
	for id := range r.missed {
		s.Missed = append(s.Missed, id)
	}
	slices.Sort(s.Missed)
	s.Out, s.Told = slices.Sorted(maps.Keys(r.out)), slices.Sorted(maps.Keys(r.told))
	if p := r.pending; p != nil {
		s.Pending = &roomPendState{Reason: p.reason, By: p.by, Account: p.account}
	}
	if sp := r.span; sp != nil {
		s.Span = &roomSpanState{ID: sp.id, Track: sp.track, Start: sp.start, AskedAt: sp.askedAt, Began: sp.began, Reason: sp.reason, By: sp.by,
			Account: sp.account, Rule: sp.rule, Retention: sp.retention, Unsaved: !sp.saved.Load(), Level: sp.level, Segments: sp.segments, Never: sp.never, People: sp.people, Lost: sp.lost}
	}
	b, err := json.Marshal(s)
	if err != nil {
		return nil
	}
	return b
}

// Resume takes the recording over. A notice that was playing plays again.
func (r *roomRecorder) Resume(l *engine.LiveRoom, state json.RawMessage) {
	var s roomTakeover
	if json.Unmarshal(state, &s) != nil {
		return
	}
	r.stopped, r.failed, r.halted, r.tell, r.cut = s.Stopped, s.Failed, s.Halted, s.Tell, s.Cut
	if validSpanID(s.Last.Recording) {
		r.last = s.Last
	}
	for key, n := range s.Turns {
		r.turns[key] = n
	}
	r.halts = s.Halts
	for _, key := range s.Out {
		r.out[key] = true
	}
	for _, id := range s.Told {
		r.told[id] = true
	}
	for _, id := range s.Objected {
		r.objected[id] = true
	}
	// The calls' journals and words may be newer than the snapshot (#2878)
	why := ""
	for _, c := range l.Calls() {
		if w := readWord(c, roomWordPrefix); w != nil && w.Objected {
			r.objected[c.ID] = true
		}
		for _, seg := range c.Record().Segments {
			if seg.Kind == "recording" && seg.Result == "objected" {
				r.objected[c.ID] = true
			}
			if s.Span != nil && seg.RecordingID == s.Span.ID && seg.Result != string(engine.OutcomeInterrupted) {
				why = seg.Result
			}
		}
	}
	// Nobody saw a phone come back while the server was down
	r.again = len(s.Missed) > 0
	r.decision = r.decide(l, nil)
	if p := s.Pending; p != nil {
		r.pending = &roomPending{reason: p.Reason, by: p.By, account: p.Account}
	}
	if s.Stopping != "" && strings.HasPrefix(s.Stopping, NamePrefix) {
		r.stop(l, s.Stopping)
	}
	ts := s.Span
	if ts == nil {
		return
	}
	track := NamePrefix + ts.ID + roomTrack
	if ts.Track != track {
		track = NamePrefix + ts.ID + "-m" // from an earlier version
	}
	var w *spanWord
	if validSpanID(ts.ID) {
		w = readSpan(l, ts.ID)
	}
	is, row := r.svc.verdictOf(ts.ID, "", l.Room().ID, ts.Unsaved, w)
	limit := row.limitMS
	if w != nil {
		limit = w.Start.LimitMS // newer than the row
	}
	if is == spanEnded {
		r.svc.enqueue(adopted{started: w.Start})
		r.svc.enqueue(*w.End)
		if why == "" {
			why = w.End.Result
		}
		if w.End.Cut.Reason == CutHalted {
			r.halted, r.cut = true, w.End.Cut.live(ts.ID)
		}
	}
	if is != spanRuns && is != spanAsked {
		l.Logger().Warn("the recording in the room's snapshot is not the room's, or was to stop; it is not taken over")
		if why == "" || why == "stopped" {
			// A moderator's stop holds; so does one nobody gave a reason for
			r.stopped = true
		}
		if validSpanID(ts.ID) {
			// Else it would go on without a notice to whoever comes in, and
			// nobody could stop it
			r.stop(l, track)
		}
		// The snapshot is from before the recording was ended for someone who
		// kept missing the notice: that holds
		if row.cut.Reason == CutHalted && is == spanOver {
			r.halted, r.cut = true, row.cut.live(ts.ID)
		}
		return
	}
	if is == spanAsked {
		// Nothing says for sure that it goes on: the database is asked beside the
		// step. Without a word of it in Asterisk it ends when the database does
		// not answer either.
		// Once the service has the recording: an answer that comes before it is
		// lost, and the recording would never be listed (#2977).
		answer := l.Later()
		defer r.svc.ask(look{span: ts.ID, room: l.Room().ID, unsaved: ts.Unsaved, answer: func(f lookedUp) {
			answer(func() { r.checked(l, ts.ID, w == nil, f) })
		}})
	}
	if ts.People {
		r.endPeople(l, ts, track, w, is == spanAsked)
		return
	}
	sp := &roomSpan{id: ts.ID, track: track, start: ts.Start, askedAt: ts.AskedAt, began: ts.Began,
		reason: ts.Reason, by: ts.By, account: ts.Account, rule: ts.Rule, retention: ts.Retention, saved: new(atomic.Bool), level: ts.Level,
		segments: map[string]int{}, never: ts.Never, lost: ts.Lost}
	sp.saved.Store(!ts.Unsaved)
	if sp.began.IsZero() {
		sp.began = sp.askedAt
	}
	if limit > 0 {
		sp.silent = sp.clock(limit)
		sp.checked = sp.silent
	} else if slices.ContainsFunc(s.Missed, func(id string) bool { _, in := ts.Segments[id]; return in }) {
		// Someone in the room missed the notice and no moment was kept:
		// nothing says which part of the file is clean
		sp.silent, sp.checked = sp.began, sp.began
	}
	l.AdoptRecording(sp.track)
	for _, c := range l.Calls() {
		segs := c.Record().Segments
		if i, ok := ts.Segments[c.ID]; ok && i >= 0 && i < len(segs) && segs[i].Kind == "recording" && segs[i].RecordingID == sp.id {
			sp.segments[c.ID] = i
			c.UpdateSpan(i, func(s *engine.Segment) { s.EndedAt, s.Result = time.Time{}, "" })
		}
	}
	r.span = sp
	sp.row = startedRoom(l, sp)
	if w != nil {
		sp.never = sp.never || w.Start.NoTranscript
		sp.row.NoTranscript = sp.never
	}
	sp.row.saved = true
	r.svc.enqueue(adopted{started: sp.row, asked: is == spanAsked})
	if !sp.silent.IsZero() {
		// The row may not have it
		r.keepLimit(l, sp, sp.limit(sp.silent))
	}
	r.noteSegments(l)
	l.Logger().Info("took over the running recording of the conference", "recording", sp.id)
}

// checked takes the database's answer about a recording that was taken over
// before it said whether it goes on.
func (r *roomRecorder) checked(l *engine.LiveRoom, id string, wordless bool, f lookedUp) {
	if f.err == nil && f.runs || f.err != nil && !wordless {
		if sp := r.span; wordless && sp != nil && sp.id == id && f.row.limitMS > 0 && sp.silent.IsZero() {
			sp.silent = sp.clock(f.row.limitMS)
			sp.checked = sp.silent
			r.keepLimit(l, sp, f.row.limitMS)
		}
		return
	}
	l.Logger().Warn("the recording of the conference that was taken over was to stop or is deleted, or nobody knows; it ends", "recording", id, "err", f.err)
	if sp := r.span; sp != nil && sp.id == id {
		// Its row has its end
		r.span = nil
		for _, c := range l.Calls() {
			if i, ok := sp.segments[c.ID]; ok {
				c.UpdateSpan(i, func(s *engine.Segment) { s.EndedAt, s.Result = l.Now(), string(engine.OutcomeInterrupted) })
			}
		}
		r.stop(l, sp.track)
	}
	r.svc.enqueue(checked{ID: id})
	// A stop holds, also one nobody gave a reason for
	r.stopped = true
	r.drop(l, "stopped")
	if f.row.cut.Reason == CutHalted {
		r.halted, r.cut = true, f.row.cut.live(id)
	}
	l.StateChanged()
}

// endPeople ends a recording that leaves somebody out, which no server takes
// over: the channels it listens with are gone soon. It holds only people who
// heard the notice, also from while no server ran. The next one begins once
// everybody else heard it again.
func (r *roomRecorder) endPeople(l *engine.LiveRoom, ts *roomSpanState, track string, w *spanWord, asked bool) {
	sp := &roomSpan{id: ts.ID, track: track, start: ts.Start, began: ts.Began, reason: ts.Reason, by: ts.By, account: ts.Account, rule: ts.Rule,
		retention: ts.Retention, never: ts.Never, saved: new(atomic.Bool), people: true, segments: map[string]int{}, lost: ts.Lost}
	if sp.began.IsZero() {
		sp.began = ts.AskedAt
	}
	for _, c := range l.Calls() {
		if i, ok := ts.Segments[c.ID]; ok && i >= 0 && i < len(c.Record().Segments) && c.Record().Segments[i].RecordingID == sp.id {
			sp.segments[c.ID] = i
		}
	}
	sp.row = startedRoom(l, sp)
	if w != nil {
		sp.row = w.Start
	}
	r.svc.enqueue(adopted{started: sp.row, asked: asked})
	again := r.again
	r.span, r.again, r.back = sp, false, time.Time{}
	r.endSpan(l, "parties_changed")
	r.again = again
	r.pending = &roomPending{reason: sp.reason, by: sp.by, account: sp.account}
}

// roomLimit is the message that a running recording of a room ends at
// LimitMS should nobody end it, 0 for no such end.
type roomLimit struct {
	ID      string
	LimitMS int64
}

// saveLimit writes a limit in the engine's step when Asterisk did not take it,
// so it holds whenever the server stops. The queue writes it once more: an
// older one may wait there.
func (s *Service) saveLimit(m roomLimit) bool {
	err := s.writeInStep(func(ctx context.Context) error { return writeLimit(ctx, s.o.Store, m) })
	if err != nil {
		s.log.Warn("could not save the limit of a room's recording; the queue tries again", "recording", m.ID, "err", err)
	}
	return err == nil
}

// roomNever is the message that a running recording of a room gets no
// transcript, whoever is in the room at its end.
type roomNever struct{ ID string }

// writeNever says so on the recording's row.
func writeNever(ctx context.Context, q store.Querier, id string) error {
	_, err := q.Exec(ctx, `UPDATE recordings SET no_transcript = 1 WHERE id = ?`, id)
	return err
}

// roomHalted is the message that a room's recording that ended before was
// the last one: the notice after it was missed too often.
type roomHalted struct {
	ID string
	// From is where its file ends.
	From time.Time
}

// endsFor is the reason a row gets whose file ends early after all: it goes on
// saying that somebody is not in it. Its values are CutLeftOut, the reason with
// andLeftOut and the reason alone.
const endsFor = `CASE WHEN cut_reason LIKE '%' || ? THEN ? ELSE ? END`

// writeHalted says so on the recording's row.
func writeHalted(ctx context.Context, q store.Querier, m roomHalted) error {
	_, err := q.Exec(ctx, `UPDATE recordings SET cut_from = CASE WHEN cut_reason = ? OR cut_from IS NULL THEN ? ELSE cut_from END, cut_reason = `+endsFor+` WHERE id = ?`,
		CutLeftOut, store.TimeValue(m.From), CutLeftOut, CutHalted+andLeftOut, CutHalted, m.ID)
	return err
}

// note is an entry for the audit log about what the recorder of a room did
// by itself.
type note struct {
	action, target, id, department string
	details                        map[string]any
}

// noteCut says that a file ends after keptMS because someone who missed the
// notice may have been heard after that.
func noteCut(id, department string, keptMS int64) note {
	return note{action: "recording.cut", target: "recording", id: id, department: department,
		details: map[string]any{"reason": "notice_missed", "kept_ms": keptMS}}
}

func (s *Service) writeNote(ctx context.Context, n note) {
	dept, _ := strconv.ParseInt(n.department, 10, 64)
	if err := s.o.Store.InTx(ctx, func(tx *store.Tx) error {
		return auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: n.action, TargetType: n.target,
			TargetID: n.id, DepartmentID: dept, Details: n.details})
	}); err != nil {
		s.log.Error("could not write the audit log", "action", n.action, "target", n.id, "err", err)
	}
}

// writeLimit leaves a recording that ended alone: its end has its limit.
func writeLimit(ctx context.Context, q store.Querier, m roomLimit) error {
	res, err := q.Exec(ctx, `UPDATE recordings SET limit_ms = ? WHERE id = ? AND state = ?`, m.LimitMS, m.ID, StateRecording)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrRecordingNotFound)
	}
	return nil
}
