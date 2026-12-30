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
// call, so also for the person a caller hands the meeting on to.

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

	languages []string
	callID    string
	asked     bool // whether a recording runs was asked for
	resumed   bool // the server before knew who is muted
	playing   asterisk.PlaybackID
	to        asterisk.ChannelID
	since     time.Time
	missed    bool // they had the call on hold for a part of the notice
	tries     map[asterisk.ChannelID]int
	stuck     bool // somebody stays muted, and the organisers were told
}

func (r *roomCall) Name() string { return "meeting" }

// Companions gives a call into a meeting's room its companion. A call taken
// over from the server before gets an empty one, which Resume fills.
func (d *DialIn) Companions(c *engine.Call) []engine.Companion {
	if r, ok := c.Value(valueRoom).(*roomCall); ok {
		return []engine.Companion{r}
	}
	if c.Adopted() {
		return []engine.Companion{&roomCall{d: d}}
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

// Changed runs once the call is answered, when its people change and when it
// comes off hold.
func (r *roomCall) Changed(c *engine.Call) {
	if r.Meeting == 0 {
		return
	}
	if r.callID == "" {
		r.callID = c.ID
		r.seat(func(*roomSeat) {})
	}
	if !r.asked {
		// Nobody is heard in the room before it is known
		r.asked = true
		for _, l := range people(c) {
			if !r.resumed && (r.Heard[l.Channel] == "" || r.Heard[l.Channel] != r.Recording) {
				_ = r.mute(c, l) // recorded sees to one that failed
			}
		}
		r.d.look(r.Meeting, r.callID)
		return
	}
	r.next(c)
}

// look asks the store whether a recording of the meeting runs and tells the
// call, outside the engine's loop.
func (d *DialIn) look(meeting int64, callID string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		rec, err := d.Service.recordingNow(ctx, meeting)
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
				return r.recorded(c, rec, false)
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

// recorded says which recording runs, or begins. Whoever did not hear of it is
// muted when it returns. When Asterisk does not mute somebody, one that begins
// is refused with the error, and nothing changes in the call.
func (r *roomCall) recorded(c *engine.Call, rec string, begins bool) error {
	if r.Recording != rec {
		r.Recording, r.tries = rec, nil
	}
	var failed error
	if rec != "" {
		for _, l := range people(c) {
			if r.Heard[l.Channel] != rec {
				if err := r.mute(c, l); err != nil {
					failed = errors.Join(failed, err)
				}
			}
		}
	}
	if failed != nil && begins {
		r.Recording = ""
	}
	r.next(c)
	return failed
}

// next plays the notice to the next person who has not heard it, and lets
// everybody else speak.
func (r *roomCall) next(c *engine.Call) {
	if r.playing != "" && c.Now().Sub(r.since) < noticeWait {
		return
	}
	r.playing = ""
	waits := false
	for _, l := range people(c) {
		if r.Recording == "" || r.Heard[l.Channel] == r.Recording {
			r.unmute(c, l.Channel)
			continue
		}
		if r.mute(c, l) != nil {
			// Neither can they be told nor kept out of the recording
			c.Logger().Error("a caller of a recorded meeting could not be muted; their call ends", "meeting", r.Meeting)
			c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
			return
		}
		if c.Holding() != nil || r.tries[l.Channel] >= noticeTries {
			waits = true
			continue
		}
		if r.playing == "" && !r.play(c, l) {
			waits = true
		}
	}
	// A person who left this call for another one speaks there
	for id := range r.Muted {
		if !slices.ContainsFunc(people(c), func(l *engine.Leg) bool { return l.Channel == id }) {
			r.unmute(c, id)
		}
	}
	if waits != r.stuck {
		r.stuck = waits
		r.seat(func(s *roomSeat) { s.unheard = waits })
		r.d.Service.participantsChanged(r.Meeting)
	}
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

func (r *roomCall) End(c *engine.Call) {
	if r.Meeting == 0 {
		return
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
	r.resumed = true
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
	for _, p := range list {
		if p.Via != ViaPhone || p.State != StateAdmitted {
			continue
		}
		known, err := false, error(nil)
		if d != nil {
			known, err = d.out(ctx, p.ID, rec)
		}
		if !known && p.InRoom {
			// No call of this server's: one that an older server left behind
			err = s.muteSources(ctx, RoomName(m.id, m.session), p, []string{SourceMicrophone})
		}
		if err != nil {
			s.log.Warn("a meeting is not recorded: a caller could not be told", "meeting", m.ID, "participant", p.ID, "err", err)
			return ErrCallersUntold
		}
	}
	return nil
}

// out tells a participant's call that a recording begins; known is false when
// this server has no call of the participant. An error is a caller who could not
// be muted. A call that is not answered yet asks for itself.
func (d *DialIn) out(ctx context.Context, participant, rec string) (known bool, err error) {
	d.mu.Lock()
	seat, known := d.rooms[participant]
	call := ""
	if known {
		call = seat.call
	}
	d.mu.Unlock()
	if !known || call == "" {
		return known, nil
	}
	e := d.engine()
	if e == nil {
		return true, engine.ErrStopped
	}
	err = e.WithCall(ctx, call, func(c *engine.Call) error {
		r, ok := c.Companion("meeting").(*roomCall)
		if !ok {
			return errors.New("the call has no meeting any more")
		}
		return r.recorded(c, rec, true)
	})
	if errors.Is(err, engine.ErrCallNotFound) {
		err = nil // they hung up
	}
	return true, err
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
