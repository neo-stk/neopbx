package meetings

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
)

// Everybody in a recorded meeting knows that it is (#3545, docs/meetings.md,
// Recording). Browsers show it. A caller by phone hears it, and their sound
// reaches the room, and so the recording, only once they did: until then
// Asterisk mutes them. That goes for whoever talks on the phone's side of the
// call, so also for the person a caller hands the meeting on to. Before somebody
// new joins such a call, the room hears nothing of it until they are muted.
//
// A call with the emergency service or a help line is left alone: nobody in it
// is muted or told anything, and nothing ends it. As those people do not know,
// the recording ends instead, and none starts while they are in the room. It
// ends too when Asterisk does not mute a caller.

// PromptRecorded tells a caller that the meeting is being recorded.
// PromptRecordedOld stands in where the installed sound packs lack it.
const (
	PromptRecorded    = "meeting.recorded"
	PromptRecordedOld = "recording.started"
)

const (
	// noticeTries is how often the notice is played to a person before they
	// stay muted for the rest of the recording.
	noticeTries = 3
	// noticeWait is how long a notice may play: an end that Asterisk did not
	// report by then never comes.
	noticeWait = 30 * time.Second
	// expectWait is how long a call into a room may take until it is answered.
	expectWait = 10 * time.Minute
	// unknownRecording stands for a recording while the store cannot say
	// whether one runs: the caller is told so rather than not.
	unknownRecording = "?"
)

// valueRoom keeps a call's roomCall among its values until it is answered.
const valueRoom = "meetings.room"

// roomCall is the companion of a call that has a meeting's room as one of its
// legs. The engine's loop runs its methods.
type roomCall struct {
	d *DialIn
	// Meeting, Participant and Department are ids; Meeting is 0 for a call that
	// is no meeting's.
	Meeting     int64  `json:"meeting"`
	Participant string `json:"participant"`
	Department  int64  `json:"department"`
	// Recording is the meeting's running recording, "" for none.
	Recording string `json:"recording,omitempty"`
	// Heard is the recording each person's leg heard the notice of, Muted the
	// legs that are muted for it.
	Heard map[asterisk.ChannelID]string `json:"heard,omitempty"`
	Muted map[asterisk.ChannelID]bool   `json:"muted,omitempty"`
	// Closed are the legs into the room that carry nothing there now.
	Closed map[asterisk.ChannelID]bool `json:"closed,omitempty"`

	languages []string
	callID    string
	asked     bool  // whether a recording runs was asked for
	known     bool  // and answered
	order     int64 // the number of the newest answer (DialIn.asks)
	urgent    bool  // an emergency joins, or the call goes to one
	ending    string
	playing   asterisk.PlaybackID
	to        asterisk.ChannelID
	since     time.Time
	missed    bool // they had the call on hold for a part of the notice
	tries     map[asterisk.ChannelID]int
	stuck     bool // somebody stays muted, and the organisers were told
	// adopted: the call is from a server before, which may have muted somebody
	// and stopped before it noted that. cleared are the legs that were unmuted
	// once for it, whatever Muted and Closed say.
	adopted bool
	cleared map[asterisk.ChannelID]bool
}

func (r *roomCall) Name() string { return "meeting" }

// Companions gives a call into a meeting's room its companion. A call taken
// over from the server before gets an empty one, which Resume fills.
func (d *DialIn) Companions(c *engine.Call) []engine.Companion {
	if r, ok := c.Value(valueRoom).(*roomCall); ok {
		return []engine.Companion{r}
	}
	if c.Adopted() {
		return []engine.Companion{&roomCall{d: d, adopted: true, cleared: map[asterisk.ChannelID]bool{}}}
	}
	return nil
}

// room makes the companion of a participant's call and has StartRecording know
// of the call from here on.
func (d *DialIn) room(m *Meeting, participant string, languages []string) *roomCall {
	r := &roomCall{d: d, Meeting: m.id, Participant: participant, Department: m.department, languages: languages}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.rooms == nil {
		d.rooms = map[string]*roomSeat{}
	}
	now := time.Now()
	maps.DeleteFunc(d.rooms, func(_ string, s *roomSeat) bool { return s.call == "" && now.Sub(s.since) > expectWait })
	d.rooms[participant] = &roomSeat{since: now, meeting: m.id}
	return r
}

// roomSeat is a participant's call as StartRecording finds it. call is "" until
// it is answered: then the companion asks for itself whether a recording runs.
type roomSeat struct {
	meeting int64
	call    string
	since   time.Time
	unheard bool
}

func (r *roomCall) seat(change func(*roomSeat)) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if r.d.rooms == nil {
		r.d.rooms = map[string]*roomSeat{}
	}
	s := r.d.rooms[r.Participant]
	if s == nil {
		s = &roomSeat{since: time.Now()}
		r.d.rooms[r.Participant] = s
	}
	s.meeting, s.call = r.Meeting, r.callID
	change(s)
}

// people are the legs on the phone's side of the call.
func people(c *engine.Call) []*engine.Leg {
	return slices.DeleteFunc(c.Parties(), func(l *engine.Leg) bool { return l.Gone || l.ToEndpoint() })
}

// standsBack reports whether the call is none to touch: the emergency service
// or a help line is on it or is about to be, or a second room.
func (r *roomCall) standsBack(c *engine.Call) bool {
	rec := c.Record()
	return r.urgent || rec.Emergency || rec.Direction == engine.DirectionEmergency || c.HelpLine() || beyond(c)
}

// beyond reports whether the call leads into another room besides: nobody can
// tell the people there.
func beyond(c *engine.Call) bool {
	rooms := 0
	for _, l := range c.Parties() {
		if l.ToEndpoint() && !l.Gone {
			rooms++
		}
	}
	return rooms > 1
}

// beforeAnswer mutes the person on the phone's side before the room hears them
// for the first time, unless they may be heard already.
func (r *roomCall) beforeAnswer(c *engine.Call, leg *engine.Leg) {
	if r.standsBack(c) {
		return
	}
	for _, l := range []*engine.Leg{c.Caller(), leg} {
		if l != nil && !l.Gone && !l.ToEndpoint() && !r.told(l) {
			// What Asterisk does not do now Changed asks for again
			_ = r.mute(c, l)
		}
	}
}

// standBack gives back whatever the notice took from the call, and has the
// recording end that would take the sound of people who do not know of it.
func (r *roomCall) standBack(c *engine.Call) {
	for id := range r.Muted {
		r.unmute(c, id)
	}
	r.open(c)
	if r.playing != "" {
		_ = c.StopPlaybackFor(r.playing)
		r.playing = ""
	}
	r.shown(false)
	r.endRecording(c)
}

// endRecording ends the recording that runs, once for each time it is known to.
func (r *roomCall) endRecording(c *engine.Call) {
	if r.Recording == "" || r.ending == r.Recording {
		return
	}
	r.ending = r.Recording
	c.Logger().Warn("a meeting's recording ends: somebody in this call cannot be told of it", "meeting", r.Meeting)
	r.d.Service.endUntold(r.Meeting)
}

var _ engine.PartyGuard = (*roomCall)(nil)

// BeforePartyChange keeps the call out of the room before somebody joins it, as
// Changed can mute them only once they are in it. It never refuses. An
// emergency is left alone here too; Changed gives back what was muted, after
// the engine's own commands for the emergency.
func (r *roomCall) BeforePartyChange(c *engine.Call, change engine.PartyChange) bool {
	if r.Meeting == 0 {
		return true
	}
	if change.Emergency {
		r.urgent = true
		r.endRecording(c)
		return true
	}
	if r.Recording != "" || !r.known {
		r.close(c)
	}
	return true
}

var _ engine.LegFollower = (*roomCall)(nil)

// Follow goes with the room into the call its leg moves to, as when somebody
// who talks to a colleague calls a meeting and joins the two.
func (r *roomCall) Follow(from, to *engine.Call, leg *engine.Leg) engine.Companion {
	if r.Meeting == 0 || !leg.ToEndpoint() {
		return nil
	}
	next := *r
	r.Meeting = 0 // this one's End leaves everything as it is
	next.callID, next.urgent = to.ID, false
	// Its end comes to the call that is left: whoever did not hear it to the
	// end hears it anew in this one
	if next.playing != "" {
		_ = from.StopPlaybackFor(next.playing)
		next.playing, next.tries = "", nil
	}
	if have, ok := to.Companion("meeting").(*roomCall); ok && have.Meeting != 0 {
		// Two rooms in one call: nothing records the people of either without
		// their knowing, so nobody is muted for it. Without its seat no
		// recording of this one's meeting starts (callersOut)
		have.endRecording(to)
		next.standBack(to)
		r.d.mu.Lock()
		delete(r.d.rooms, r.Participant)
		r.d.mu.Unlock()
		return nil
	}
	next.seat(func(*roomSeat) {})
	return &next
}

// Changed runs once the call is answered, when its people change and when it
// comes off hold.
func (r *roomCall) Changed(c *engine.Call) {
	if r.Meeting == 0 {
		r.clear(c)
		return
	}
	r.urgent = false
	if r.callID == "" {
		r.callID = c.ID
		r.seat(func(*roomSeat) {})
	}
	r.next(c)
	if !r.asked {
		r.asked = true
		r.d.look(r.Meeting, r.callID)
	}
}

// look asks the store whether a recording of the meeting runs and tells the
// call, outside the engine's loop.
func (d *DialIn) look(meeting int64, callID string) {
	// Numbered before it is read: whatever is read after a newer number was
	// given may be older than that one's answer, never newer
	order := d.asks.Add(1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		read := d.Service.recordingNow
		if d.Service.running != nil {
			read = d.Service.running
		}
		rec, err := read(ctx, meeting)
		if err != nil {
			d.Service.log.Warn("could not read whether a meeting is recorded; its caller is told so", "meeting", meeting, "err", err)
			rec = unknownRecording
		}
		if e := d.engine(); e != nil {
			_ = e.WithCall(ctx, callID, func(c *engine.Call) error {
				r, ok := c.Companion("meeting").(*roomCall)
				if !ok {
					return nil
				}
				return r.recorded(c, rec, order, false)
			})
		}
	}()
}

// recordingNow is the id of the recording that runs in a meeting, "" for none.
func (s *Service) recordingNow(ctx context.Context, meeting int64) (string, error) {
	list, err := runningRecordings(ctx, s.db, meeting)
	if err != nil || len(list) == 0 {
		return "", err
	}
	return list[len(list)-1].ID, nil
}

// errStandsBack refuses a recording that begins: the emergency service or a help
// line is on a call into the room.
var errStandsBack = errors.New("somebody in the call cannot be told that they are recorded")

// recorded says which recording runs, or begins. order is the number of the
// answer; an older one than the last changes nothing. Whoever did not hear of
// the recording is muted when it returns. When Asterisk does not mute somebody,
// or the call is none to touch, one that begins is refused with the error.
func (r *roomCall) recorded(c *engine.Call, rec string, order int64, begins bool) error {
	if order < r.order {
		return nil
	}
	if begins && r.standsBack(c) {
		return errStandsBack
	}
	r.order, r.known, r.ending = order, true, ""
	if r.Recording != rec {
		r.Recording, r.tries = rec, nil
	}
	if begins {
		if err := r.muteUntold(c); err != nil {
			r.Recording = ""
			r.next(c)
			return err
		}
	}
	r.next(c)
	return nil
}

// told reports whether a person may be heard in the room. Nobody is before it
// is known whether a recording runs.
func (r *roomCall) told(l *engine.Leg) bool {
	if r.Recording == "" {
		return r.known
	}
	return r.Heard[l.Channel] == r.Recording
}

// muteUntold mutes the people who have not heard of the recording. The error
// is one Asterisk did not mute.
func (r *roomCall) muteUntold(c *engine.Call) error {
	var failed error
	for _, l := range people(c) {
		if !r.told(l) {
			failed = errors.Join(failed, r.mute(c, l))
		}
	}
	return failed
}

// clear unmutes, once each, the legs of a call from a server before that are not
// muted now: next has muted whoever may not be heard. One nobody knows the meeting of is as a call of an older server: its
// people are heard, and no recording starts with them (callersOut).
func (r *roomCall) clear(c *engine.Call) {
	room := func(l *engine.Leg) bool { return l.ToEndpoint() && !l.Gone }
	if !r.adopted || !slices.ContainsFunc(c.Parties(), room) {
		return // no call into a room is none of a meeting's
	}
	for _, l := range c.Parties() {
		if l.Gone || r.cleared[l.Channel] || r.Muted[l.Channel] {
			continue
		}
		way := asterisk.DirectionIn
		if l.ToEndpoint() {
			way = asterisk.DirectionOut
		}
		id := l.Channel
		err := c.Do("unmute after a takeover", func(ctx context.Context, p asterisk.Port) error { return p.Unmute(ctx, id, way) })
		r.cleared[id] = err == nil || errors.Is(err, asterisk.ErrNotFound)
	}
}

// next brings the call to where it should be: who has not heard of the
// recording is muted, the others are not, and the notice plays to the next one.
func (r *roomCall) next(c *engine.Call) {
	// Who is muted and who heard is for the next server too
	defer c.SnapshotChanged()
	if r.standsBack(c) {
		r.standBack(c)
		r.clear(c)
		return
	}
	if r.muteUntold(c) != nil {
		// Their call goes on, the recording does not
		r.endRecording(c)
	}
	here := people(c)
	for id := range r.Muted {
		// Who left this call for another one speaks there
		if !slices.ContainsFunc(here, func(l *engine.Leg) bool { return l.Channel == id && !r.told(l) }) {
			r.unmute(c, id)
		}
	}
	r.open(c)
	r.clear(c)
	if !r.known || r.playing != "" && c.Now().Sub(r.since) < noticeWait {
		return
	}
	r.playing = ""
	waits := false
	for _, l := range here {
		if r.told(l) {
			continue
		}
		if c.Holding() != nil || r.tries[l.Channel] >= noticeTries {
			waits = true
			continue
		}
		if r.playing == "" && !r.play(c, l) {
			waits = true
		}
	}
	r.shown(waits)
}

// shown tells the organisers whether somebody in the call stays muted.
func (r *roomCall) shown(waits bool) {
	if waits == r.stuck {
		return
	}
	r.stuck = waits
	r.seat(func(s *roomSeat) { s.unheard = waits })
	r.d.Service.participantsChanged(r.Meeting)
}

func (r *roomCall) play(c *engine.Call, l *engine.Leg) bool {
	if r.tries == nil {
		r.tries = map[asterisk.ChannelID]int{}
	}
	r.tries[l.Channel]++
	media := r.d.recordedNotice(r.languages, r.Department)
	if len(media) == 0 {
		c.Logger().Warn("no sound pack has the notice that a meeting is recorded; its caller stays muted", "meeting", r.Meeting)
		r.tries[l.Channel] = noticeTries
		return false
	}
	id, err := c.PlayFor(r, l, media...)
	if err != nil {
		return false
	}
	r.playing, r.to, r.since, r.missed = id, l.Channel, c.Now(), false
	return true
}

// recordedNotice is the notice in the meeting's language, that of its
// department.
func (d *DialIn) recordedNotice(languages []string, department int64) []string {
	if d.Speaker == nil {
		return nil
	}
	for _, p := range []string{PromptRecorded, PromptRecordedOld} {
		media, err := d.Speaker.Media(languages, []ivr.Item{{Prompt: p, Department: strconv.FormatInt(department, 10)}})
		if err == nil && len(media) > 0 {
			return media
		}
	}
	return nil
}

func (r *roomCall) mute(c *engine.Call, l *engine.Leg) error {
	if r.Muted[l.Channel] {
		return nil
	}
	err := c.Do("mute until the notice", func(ctx context.Context, p asterisk.Port) error {
		return p.Mute(ctx, l.Channel, asterisk.DirectionIn)
	})
	if errors.Is(err, asterisk.ErrNotFound) {
		return nil // they hung up
	}
	if err != nil {
		return err
	}
	if r.Muted == nil {
		r.Muted = map[asterisk.ChannelID]bool{}
	}
	r.Muted[l.Channel] = true
	return nil
}

func (r *roomCall) unmute(c *engine.Call, id asterisk.ChannelID) {
	if !r.Muted[id] {
		return
	}
	err := c.Do("unmute after the notice", func(ctx context.Context, p asterisk.Port) error {
		return p.Unmute(ctx, id, asterisk.DirectionIn)
	})
	if err == nil || errors.Is(err, asterisk.ErrNotFound) {
		delete(r.Muted, id)
	}
}

// close keeps what the call sends out of the room. A recording ends when
// Asterisk does not do it.
func (r *roomCall) close(c *engine.Call) {
	for _, l := range c.Parties() {
		if !l.ToEndpoint() || l.Gone || r.Closed[l.Channel] {
			continue
		}
		err := c.Do("keep a call out of a recorded room", func(ctx context.Context, p asterisk.Port) error {
			return p.Mute(ctx, l.Channel, asterisk.DirectionOut)
		})
		if errors.Is(err, asterisk.ErrNotFound) {
			continue
		}
		if err != nil {
			r.endRecording(c)
			continue
		}
		if r.Closed == nil {
			r.Closed = map[asterisk.ChannelID]bool{}
		}
		r.Closed[l.Channel] = true
	}
}

// open has the room hear the call again.
func (r *roomCall) open(c *engine.Call) {
	for id := range r.Closed {
		err := c.Do("let a call into its room again", func(ctx context.Context, p asterisk.Port) error {
			return p.Unmute(ctx, id, asterisk.DirectionOut)
		})
		if err == nil || errors.Is(err, asterisk.ErrNotFound) {
			delete(r.Closed, id)
		}
	}
}

// Event follows the notice. Whoever has the call on hold hears nothing of it.
func (r *roomCall) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	switch ev := ev.(type) {
	case asterisk.ChannelHold:
		if leg != nil && leg.Channel == r.to {
			r.missed = true
		}
	case asterisk.PlaybackFinished:
		if ev.Playback.ID != r.playing || r.playing == "" {
			return
		}
		r.playing = ""
		if ev.Playback.State != asterisk.PlaybackFailed && !r.missed && c.Holding() == nil {
			r.heard(r.to)
		}
		r.next(c)
	}
}

func (r *roomCall) heard(id asterisk.ChannelID) {
	if r.Heard == nil {
		r.Heard = map[asterisk.ChannelID]string{}
	}
	r.Heard[id] = r.Recording
}

// End leaves nobody muted: a help line that joins ends the companions of a call
// that goes on.
func (r *roomCall) End(c *engine.Call) {
	if r.Meeting == 0 {
		return
	}
	if !c.Ended() {
		r.standBack(c)
	}
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if s := r.d.rooms[r.Participant]; s != nil && s.call == r.callID {
		delete(r.d.rooms, r.Participant)
	}
}

// TakeoverSnapshot keeps who heard and who is muted for the next server.
func (r *roomCall) TakeoverSnapshot(*engine.Call) (json.RawMessage, bool) {
	if r.Meeting == 0 {
		return nil, false
	}
	b, err := json.Marshal(r)
	return b, err == nil
}

// Resume goes on in a call of the server before. A notice that played then
// plays again.
func (r *roomCall) Resume(c *engine.Call, state json.RawMessage) {
	if json.Unmarshal(state, r) != nil {
		r.Meeting = 0
		return
	}
	r.known = true // what the server before knew; the store is asked again
}

// MarkUnheard marks the participants who stay muted, as they have not heard yet
// that the meeting is recorded.
func (s *Service) MarkUnheard(list []*Participant) {
	s.mu.Lock()
	d, _ := s.dialer.(*DialIn)
	s.mu.Unlock()
	for _, p := range list {
		p.RecordingUnheard = d != nil && p.Via == ViaPhone && p.State == StateAdmitted && d.unheard(p.ID)
	}
}

// callersOut mutes the callers of a meeting before its recording begins, and
// has each hear that it does. It returns once nobody who does not know can be
// heard in the room.
func (s *Service) callersOut(ctx context.Context, m *Meeting, rec string) error {
	list, err := Participants(ctx, s.db, m)
	if err != nil {
		return err
	}
	s.mu.Lock()
	d, _ := s.dialer.(*DialIn)
	s.mu.Unlock()
	var calls []string
	if d != nil {
		calls = d.callsInto(m.id)
	}
	for _, p := range list {
		if p.Via == ViaPhone && p.State == StateAdmitted && p.InRoom && !slices.Contains(calls, p.ID) {
			// No call this server can tell anything: one of an older server's,
			// or one a help line is on
			s.log.Warn("a meeting is not recorded: a caller could not be told", "meeting", m.ID, "participant", p.ID)
			return ErrCallersUntold
		}
	}
	for _, participant := range calls {
		if err := d.out(ctx, participant, rec); err != nil {
			s.log.Warn("a meeting is not recorded: a caller could not be told", "meeting", m.ID, "participant", participant, "err", err)
			return ErrCallersUntold
		}
	}
	return nil
}

// callsInto are the participants whose calls go into a meeting's room now, also
// one whose own call ended while the room went on in another.
func (d *DialIn) callsInto(meeting int64) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for participant, seat := range d.rooms {
		if seat.meeting == meeting {
			out = append(out, participant)
		}
	}
	slices.Sort(out)
	return out
}

// out tells a participant's call that a recording begins. An error is a caller
// who could not be muted, or a call that is none to touch. A call that is not
// answered yet asks for itself.
func (d *DialIn) out(ctx context.Context, participant, rec string) error {
	d.mu.Lock()
	seat, known := d.rooms[participant]
	call := ""
	if known {
		call = seat.call
	}
	d.mu.Unlock()
	if call == "" {
		return nil
	}
	e := d.engine()
	if e == nil {
		return engine.ErrStopped
	}
	order := d.asks.Add(1) // after the recording's row, which look reads
	err := e.WithCall(ctx, call, func(c *engine.Call) error {
		r, ok := c.Companion("meeting").(*roomCall)
		if !ok {
			return errors.New("the call has no meeting any more")
		}
		return r.recorded(c, rec, order, true)
	})
	if errors.Is(err, engine.ErrCallNotFound) {
		return nil // they hung up
	}
	return err
}

// unheard reports whether a participant by phone stays muted as they have not
// heard yet that the meeting is recorded.
func (d *DialIn) unheard(participant string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.rooms[participant]
	return s != nil && s.unheard
}

// recordingChanged has the calls of a meeting look again: a recording ended, so
// whoever is still muted for it may speak. 0 is every meeting.
func (s *Service) recordingChanged(meeting int64) {
	s.mu.Lock()
	d, _ := s.dialer.(*DialIn)
	s.mu.Unlock()
	if d == nil {
		return
	}
	d.mu.Lock()
	calls := map[string]int64{}
	for _, seat := range d.rooms {
		if seat.call != "" && (meeting == 0 || seat.meeting == meeting) {
			calls[seat.call] = seat.meeting
		}
	}
	d.mu.Unlock()
	for call, m := range calls {
		d.look(m, call)
	}
}

// participantsChanged tells a meeting's room, outside the engine's loop, that
// its list of people reads differently.
func (s *Service) participantsChanged(meeting int64) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if m, err := Get(ctx, s.db, meeting); err == nil {
			s.notify(ctx, m, Update{Kind: UpdateParticipants})
		}
	}()
}

// endUntold ends the recording of a meeting in which somebody can be heard who
// cannot be told of it, outside the engine's loop. WatchRunning tries again what
// the egress does not take.
func (s *Service) endUntold(meeting int64) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		list, err := runningRecordings(ctx, s.db, meeting)
		for _, r := range list {
			if r.EndedAt.IsZero() {
				err = errors.Join(err, s.stopFor(ctx, r, ErrorUntold, true))
			}
		}
		if err != nil {
			s.log.Warn("a recording did not end although a caller cannot be told of it; it is tried again", "meeting", meeting, "err", err)
		}
	}()
}
