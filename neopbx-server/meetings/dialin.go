package meetings

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// Kind is the destination kind of dial-in: a DID or a rule that points at
// {meeting_dial_in, <department id>} asks callers for a meeting number of
// that department and its passcode, and bridges them into the meeting.
const Kind engine.DestinationKind = "meeting_dial_in"

func init() {
	calling.RegisterDestinationKind(calling.DestinationKind{Name: string(Kind),
		Department: func(ctx context.Context, q store.Querier, id int64) (int64, error) {
			_, ok, err := access.GetDepartment(ctx, q, id)
			if err != nil {
				return 0, err
			}
			if !ok {
				return 0, calling.ErrDestinationInvalid
			}
			return id, nil
		},
		// Each department is its own dial-in, so the reach rule lets a
		// call reach only its own company's (#493).
		Departments: func(ctx context.Context, q store.Querier) (map[int64]int64, error) {
			list, _, err := access.ListDepartments(ctx, q, access.Scope{All: true}, 1000000, 0)
			if err != nil {
				return nil, err
			}
			out := make(map[int64]int64, len(list))
			for _, d := range list {
				out[d.ID] = d.ID
			}
			return out, nil
		}})
}

// The prompts dial-in plays (prompts/catalogue.json, group meeting).
const (
	PromptWelcome    = "meeting.welcome"
	PromptNumber     = "meeting.enter_number"
	PromptUnknown    = "meeting.unknown_number"
	PromptPasscode   = "meeting.enter_passcode"
	PromptWrongCode  = "meeting.wrong_passcode"
	PromptWaiting    = "meeting.waiting"
	PromptJoining    = "meeting.joining"
	PromptRefused    = "meeting.refused"
	PromptNotStarted = "meeting.unavailable"
	PromptGoodbye    = "meeting.goodbye"
)

// DialIn is the engine's side of meetings: the resolver of the dial-in
// destination and the Dialer of dial-out.
type DialIn struct {
	Service *Service
	// Speaker turns prompts into media (ivr.PromptSpeaker on the server).
	Speaker ivr.Speaker
	// Languages are the languages to speak in a department.
	Languages func(ctx context.Context, department int64) []string
	// Engine places dial-out calls; set once the engine runs.
	Engine func() *engine.Engine
	// DigitTimeout and InputTimeout are how long dial-in waits for the next
	// key and for the first one; zero means 4 and 10 seconds.
	DigitTimeout, InputTimeout time.Duration
	// Room names what Asterisk dials for a room, for tests; nil is LiveKit SIP.
	Room func(room string) string

	mu sync.Mutex
	// rooms are the calls into meetings' rooms by participant (notice.go).
	rooms map[string]*roomSeat
	// asks numbers what the calls are told of recordings (roomCall.order).
	asks atomic.Int64
}

// Endpoint is what Asterisk dials to put a call into a room.
func (d *DialIn) Endpoint(room string) string {
	if d.Room != nil {
		return d.Room(room)
	}
	return "PJSIP/" + astconf.MeetingsEndpoint + "/sip:" + room + "@" + net.JoinHostPort("127.0.0.1", strconv.Itoa(d.Service.settings.SIPPort))
}

// Resolve starts dial-in for a call that reached {meeting_dial_in, id}.
func (d *DialIn) Resolve(c *engine.Call, ref engine.Ref) (engine.Application, error) {
	dept, err := strconv.ParseInt(ref.ID, 10, 64)
	if err != nil {
		return nil, ErrNotFound
	}
	return &dialInApp{d: d, department: dept}, nil
}

// The steps of dial-in.
type dialStep int

const (
	stepNumber dialStep = iota
	stepPasscode
	stepWaiting
	stepJoining
	stepRecorded
	stepInRoom
	stepGoodbye
)

type dialInApp struct {
	d          *DialIn
	department int64
	languages  []string
	step       dialStep
	digits     string
	tries      int
	playback   asterisk.PlaybackID
	busy       bool
	meeting    *Meeting
	part       *Participant
	room       string
	leg        *engine.Leg
	// recording is the recording the caller was told of before the room.
	recording string
	// preset is the person whose own phone the meeting called (#939): no
	// number and no passcode are asked.
	preset *PhoneJoin
}

func (a *dialInApp) Name() string { return "meeting_dial_in" }

func (a *dialInApp) digitTimeout() time.Duration {
	if a.d.DigitTimeout > 0 {
		return a.d.DigitTimeout
	}
	return 4 * time.Second
}

func (a *dialInApp) inputTimeout() time.Duration {
	if a.d.InputTimeout > 0 {
		return a.d.InputTimeout
	}
	return 10 * time.Second
}

func (a *dialInApp) Enter(c *engine.Call) {
	if err := c.Answer(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	if a.d.Service.sfu == nil || !a.d.Service.settings.DialIn {
		a.goodbye(c, PromptNotStarted)
		return
	}
	c.SetValue("meeting_dial_in", a.department)
	a.busy = true
	type entry struct {
		languages []string
		state     string
	}
	background(c, func(ctx context.Context) any {
		e := entry{languages: []string{"en"}, state: a.d.Service.DialInState(ctx)}
		if a.d.Languages != nil {
			e.languages = a.d.Languages(ctx, a.department)
		}
		return e
	}, func(c *engine.Call, v any) {
		a.busy = false
		e, _ := v.(entry)
		a.languages = e.languages
		// LiveKit SIP or the bus down (a failed update or start): the caller
		// hears that meetings are unavailable instead of waiting for a join
		// that cannot come (#2257)
		if e.state != DialInOK {
			a.goodbye(c, PromptNotStarted)
			return
		}
		if a.preset != nil {
			// Someone who may only see the meeting is asked its passcode,
			// as the browser asks them.
			if a.meeting.HasPasscode && !a.preset.KnowsPasscode {
				a.step = stepPasscode
				a.ask(c, PromptPasscode)
				return
			}
			a.joinPreset(c)
			return
		}
		a.ask(c, PromptWelcome, PromptNumber)
	})
}

// say plays prompts to the caller; it reports false when nothing played.
func (a *dialInApp) say(c *engine.Call, prompts ...string) bool {
	if a.d.Speaker == nil {
		return false
	}
	items := make([]ivr.Item, 0, len(prompts))
	for _, p := range prompts {
		items = append(items, ivr.Item{Prompt: p, Department: strconv.FormatInt(a.department, 10)})
	}
	media, err := a.d.Speaker.Media(a.languages, items)
	if err != nil || len(media) == 0 {
		return false
	}
	id, err := c.Play(c.Caller(), media...)
	if err != nil {
		return false
	}
	a.playback = id
	return true
}

// ask plays prompts and waits for keys.
func (a *dialInApp) ask(c *engine.Call, prompts ...string) {
	a.digits = ""
	a.say(c, prompts...)
	c.After("input", a.inputTimeout())
}

func (a *dialInApp) stopPlayback(c *engine.Call) {
	if a.playback == "" {
		return
	}
	id := a.playback
	a.playback = ""
	_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
}

// goodbye plays a last prompt and hangs up when it ends.
func (a *dialInApp) goodbye(c *engine.Call, prompt string) {
	c.Cancel("input")
	c.Cancel("digit")
	a.step = stepGoodbye
	if !a.say(c, prompt) {
		c.End(engine.OutcomeNoAnswer, engine.EndedBySystem, asterisk.CauseNormal)
		return
	}
	// The goodbye says why: a listening number adds no announcement.
	c.SaidWhy()
	c.After("goodbye", 30*time.Second)
}

func (a *dialInApp) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	if a.leg != nil && leg == a.leg {
		switch {
		case leg.State == engine.LegUp && !leg.Gone:
			// The room answered: the caller talks to it from now on.
			if room, ok := c.Value(valueRoom).(*roomCall); ok {
				room.beforeAnswer(c, leg)
			}
			c.Connect(leg)
		case leg.Gone:
			a.left(c)
			c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		}
		return
	}
	switch ev := ev.(type) {
	case asterisk.PlaybackFinished:
		if ev.Playback.ID != a.playback {
			return
		}
		a.playback = ""
		switch a.step {
		case stepGoodbye:
			c.End(engine.OutcomeNoAnswer, engine.EndedBySystem, asterisk.CauseNormal)
		case stepJoining:
			a.recorded(c)
		case stepRecorded:
			// Heard to the end, unless Asterisk could not play it: then the
			// call's companion sees to it (notice.go)
			if ev.Playback.State == asterisk.PlaybackFailed {
				a.recording = ""
			}
			a.bridge(c)
		}
	case asterisk.ChannelDTMF:
		if leg != c.Caller() || a.busy || (a.step != stepNumber && a.step != stepPasscode) {
			return
		}
		a.stopPlayback(c)
		c.Cancel("input")
		if ev.Digit == "#" {
			a.submit(c)
			return
		}
		if ev.Digit < "0" || ev.Digit > "9" || len(ev.Digit) != 1 {
			return
		}
		a.digits += ev.Digit
		max := NumberDigits
		if a.step == stepPasscode {
			max = PasscodeMax
		}
		if len(a.digits) >= max {
			a.submit(c)
			return
		}
		c.After("digit", a.digitTimeout())
	}
}

// submit takes the keys typed so far.
func (a *dialInApp) submit(c *engine.Call) {
	c.Cancel("digit")
	digits := a.digits
	a.digits = ""
	svc := a.d.Service
	switch a.step {
	case stepNumber:
		a.busy = true
		background(c, func(ctx context.Context) any {
			m, err := ByNumber(ctx, svc.db, a.department, digits)
			if err != nil {
				return err
			}
			return m
		}, func(c *engine.Call, v any) {
			a.busy = false
			if err, failed := v.(error); failed && !errors.Is(err, ErrNotFound) {
				a.ask(c, PromptNumber) // unreadable just now: not a wrong number
				return
			}
			m, ok := v.(*Meeting)
			if !ok || m.Closed() {
				a.retry(c, PromptUnknown, PromptNumber)
				return
			}
			a.meeting, a.tries = m, 0
			if m.HasPasscode {
				a.step = stepPasscode
				a.ask(c, PromptPasscode)
				return
			}
			a.join(c)
		})
	case stepPasscode:
		// Wrong passcodes by phone count like those of browsers, per
		// calling number, so redialling does not give more tries (#580).
		from := "tel:" + c.From().Number
		if a.preset != nil {
			from = "tel:" + a.preset.Extension
		}
		if !svc.allowAttempt(a.meeting.Link, from, false) {
			a.goodbye(c, PromptGoodbye)
			return
		}
		if !sameCode(digits, svc.PasscodeOf(a.meeting)) {
			svc.allowAttempt(a.meeting.Link, from, true)
			a.retry(c, PromptWrongCode, PromptPasscode)
			return
		}
		if a.preset != nil {
			a.joinPreset(c)
			return
		}
		a.join(c)
	}
}

// retry asks again, three times at most.
func (a *dialInApp) retry(c *engine.Call, prompts ...string) {
	a.tries++
	if a.tries >= 3 {
		a.goodbye(c, PromptGoodbye)
		return
	}
	a.ask(c, prompts...)
}

// join adds the caller to the meeting as a participant.
func (a *dialInApp) join(c *engine.Call) {
	caller := c.From().Number
	svc := a.d.Service
	m := a.meeting
	a.enter(c, func(ctx context.Context) (*Participant, string, error) { return svc.JoinByPhone(ctx, m, caller) })
}

// joinPreset adds the person whose own phone answered (#939).
func (a *dialInApp) joinPreset(c *engine.Call) {
	svc, m, join := a.d.Service, a.meeting, *a.preset
	number := c.From().Extension
	a.enter(c, func(ctx context.Context) (*Participant, string, error) { return svc.joinAccount(ctx, m, join, number) })
}

// enter runs add and then waits in the lobby or bridges into the room.
func (a *dialInApp) enter(c *engine.Call, add func(ctx context.Context) (*Participant, string, error)) {
	a.busy = true
	var p *Participant
	var room string
	handled := false
	c.BackgroundSettled(10*time.Second, func(ctx context.Context) (err error) {
		p, room, err = add(ctx)
		return err
	}, func(c *engine.Call, err error) {
		a.busy, handled = false, true
		if err != nil {
			a.goodbye(c, PromptRefused)
			return
		}
		a.part, a.room = p, room
		c.SetValue("meeting_participant", a.part.ID)
		if a.part.State == StateWaiting {
			a.step = stepWaiting
			a.say(c, PromptWaiting)
			c.After("lobby", time.Second)
			return
		}
		a.step = stepJoining
		if !a.say(c, PromptJoining) {
			a.recorded(c)
		}
	}, func() {
		// The caller hung up while they were added.
		if !handled && p != nil {
			a.part = p
			a.left(c)
		}
	})
}

// recorded tells the caller that the meeting is being recorded, when it is,
// before they are in it.
func (a *dialInApp) recorded(c *engine.Call) {
	a.step = stepRecorded
	svc, meeting := a.d.Service, a.meeting.id
	background(c, func(ctx context.Context) any {
		rec, err := svc.recordingNow(ctx, meeting)
		if err != nil {
			return "" // the call's companion asks again (notice.go)
		}
		return rec
	}, func(c *engine.Call, v any) {
		a.recording, _ = v.(string)
		if a.recording != "" {
			if media := a.d.recordedNotice(a.languages, a.department); len(media) > 0 {
				if id, err := c.Play(c.Caller(), media...); err == nil {
					a.playback = id
					return
				}
			}
			a.recording = ""
		}
		a.bridge(c)
	})
}

// party is how the room names a caller: by their number, or where names are
// hidden by their place, with their id to tell two apart.
func (p *Participant) party() asterisk.Party {
	if p.place != "" {
		return asterisk.Party{Name: p.place, Number: p.ID}
	}
	return asterisk.Party{Name: p.Name, Number: p.PhoneNumber}
}

// bridge dials the room through LiveKit SIP and connects the caller to it.
func (a *dialInApp) bridge(c *engine.Call) {
	a.step = stepInRoom
	room := a.d.room(a.meeting, a.part.ID, a.languages)
	if a.recording != "" {
		room.Recording, room.Heard = a.recording, map[asterisk.ChannelID]string{c.Caller().Channel: a.recording}
	}
	c.SetValue(valueRoom, room)
	vars := map[string]string{"PJSIP_HEADER(add," + SIPHeaderParticipant + ")": a.part.ID}
	leg, err := c.DialEndpoint(a.d.Endpoint(a.room), "meeting", a.part.party(), 30*time.Second, vars)
	if err != nil {
		a.left(c)
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	a.leg = leg
}

// left tells the service the caller is gone.
func (a *dialInApp) left(c *engine.Call) {
	if a.part == nil {
		return
	}
	svc, m, p := a.d.Service, a.meeting, a.part
	a.part = nil
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := svc.PhoneLeft(ctx, m, p); err != nil {
			svc.log.Warn("a caller's leave was not saved", "meeting", m.ID, "err", err)
		}
	}()
}

func (a *dialInApp) Timer(c *engine.Call, name string) {
	switch name {
	case "input":
		if a.step == stepPasscode {
			a.retry(c, PromptPasscode)
		} else if a.step == stepNumber {
			a.retry(c, PromptNumber)
		}
	case "digit":
		a.submit(c)
	case "goodbye":
		c.End(engine.OutcomeNoAnswer, engine.EndedBySystem, asterisk.CauseNormal)
	case "lobby":
		svc, m, p := a.d.Service, a.meeting, a.part
		background(c, func(ctx context.Context) any {
			q, err := GetParticipant(ctx, svc.db, m.id, p.id)
			if errors.Is(err, ErrParticipantNotFound) {
				return ""
			}
			if err != nil {
				return p.State // unreadable just now: they wait on, and the next look tells
			}
			return q.State
		}, func(c *engine.Call, v any) {
			switch v {
			case StateAdmitted:
				a.stopPlayback(c)
				a.step = stepJoining
				if !a.say(c, PromptJoining) {
					a.recorded(c)
				}
			case StateWaiting:
				if a.playback == "" {
					a.say(c, PromptWaiting)
				}
				c.After("lobby", time.Second)
			default:
				a.part = nil
				a.goodbye(c, PromptRefused)
			}
		})
	}
}

// background runs work outside the engine's loop and hands its result to
// done in the loop, unless the call ended in between.
func background(c *engine.Call, work func(ctx context.Context) any, done func(c *engine.Call, v any)) {
	var v any
	c.Background(10*time.Second, func(ctx context.Context) error {
		v = work(ctx)
		return nil
	}, func(c *engine.Call, _ error) { done(c, v) })
}

func (a *dialInApp) Leave(c *engine.Call) {
	a.stopPlayback(c)
	// Once the room answered, its events say when the caller goes.
	if a.step != stepInRoom || a.leg != nil && a.leg.State != engine.LegUp {
		a.left(c)
	}
}

// JoinByPhone adds a caller to a meeting: in the lobby when it is on (or
// the meeting waits for an organiser who is not there), else admitted,
// and opens the room.
func (s *Service) JoinByPhone(ctx context.Context, m *Meeting, caller string) (*Participant, string, error) {
	if m.Closed() {
		return nil, "", ErrClosed
	}
	if m.Locked {
		return nil, "", ErrLocked
	}
	name := caller
	if name == "" {
		name = "phone"
	}
	p := &Participant{Name: name, Role: RoleParticipant, Via: ViaPhone, PhoneNumber: caller}
	now := s.now()
	s.admit.Lock()
	defer s.admit.Unlock()
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if m, err = Get(ctx, tx, m.id); err != nil {
			return err
		}
		state, err := s.entryState(ctx, tx, m, RoleParticipant)
		if err != nil {
			return err
		}
		p.State = state
		if err := insertParticipant(ctx, tx, m, p, "", now); err != nil {
			return err
		}
		details := map[string]any{"participant_id": p.ID, "name": p.Name, "via": ViaPhone}
		actor := auditlog.Actor{Name: p.Name, Via: auditlog.ViaSystem}
		if state == StateWaiting {
			return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.participant_waiting", TargetType: "meeting", TargetID: m.ID, DepartmentID: m.department, Details: details})
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.participant_joined", TargetType: "meeting", TargetID: m.ID, DepartmentID: m.department, Details: details})
	})
	if err != nil {
		return nil, "", err
	}
	if err := s.openRoom(ctx, m); err != nil {
		return nil, "", err
	}
	if p.State == StateWaiting {
		s.lobbyChanged(ctx, m, true)
	}
	if m.HideNames && !p.Organises() {
		if p.place, err = placeOf(ctx, s.db, m, p.id); err != nil {
			return nil, "", err
		}
	}
	return p, RoomName(m.id, m.session), nil
}

// PhoneLeft marks a caller as gone when the call ends.
func (s *Service) PhoneLeft(ctx context.Context, m *Meeting, p *Participant) error {
	cur, err := GetParticipant(ctx, s.db, m.id, p.id)
	if err != nil {
		if errors.Is(err, ErrParticipantNotFound) {
			return nil
		}
		return err
	}
	if cur.State != StateAdmitted && cur.State != StateWaiting {
		return nil
	}
	wasWaiting := cur.State == StateWaiting
	if err := setState(ctx, s.db, cur, StateLeft, s.now()); err != nil {
		return err
	}
	if wasWaiting {
		s.lobbyChanged(ctx, m, false)
	} else {
		s.notify(ctx, m, Update{Kind: UpdateParticipants})
	}
	return nil
}

// DialOut calls a phone number from a live meeting with the outbound
// rights of the account's extension and bridges the answer into the room.
func (s *Service) DialOut(ctx context.Context, m *Meeting, actor auditlog.Actor, accountID int64, number string) (*Participant, error) {
	s.mu.Lock()
	dialer, extOf := s.dialer, s.extOf
	s.mu.Unlock()
	if s.sfu == nil {
		return nil, ErrSFUOff
	}
	if !s.settings.DialIn || dialer == nil || extOf == nil {
		return nil, ErrDialOutOff
	}
	number = strings.TrimSpace(number)
	if number == "" || len(number) > 32 || strings.Trim(number, "+0123456789") != "" || strings.LastIndex(number, "+") > 0 {
		return nil, ErrNumberInvalid
	}
	ext, err := extOf(ctx, accountID)
	if err != nil || ext == "" {
		return nil, ErrDialOutRefused
	}
	if err := dialer.CheckDialOut(ctx, ext, number); err != nil {
		return nil, ErrDialOutRefused
	}
	if err := s.openRoom(ctx, m); err != nil {
		return nil, err
	}
	p := &Participant{Name: number, Role: RoleParticipant, Via: ViaPhone, PhoneNumber: number, State: StateAdmitted}
	s.admit.Lock()
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		n, err := countAdmitted(ctx, tx, m)
		if err != nil {
			return err
		}
		if n >= s.MaxParticipants(ctx) {
			return ErrFull
		}
		if err := insertParticipant(ctx, tx, m, p, "", s.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.dialled_out", TargetType: "meeting", TargetID: m.ID,
			DepartmentID: m.department, Details: map[string]any{"participant_id": p.ID, "number": number}})
	})
	s.admit.Unlock()
	if err != nil {
		return nil, err
	}
	if _, err := dialer.DialOut(ctx, ext, number, m, p); err != nil {
		// The entry above records the attempt; this one says the dialler
		// did not start the call, so the log does not count it as placed.
		_ = s.db.InTx(ctx, func(tx *store.Tx) error {
			if err := setState(ctx, tx, p, StateLeft, s.now()); err != nil {
				return err
			}
			return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.dial_out_failed", TargetType: "meeting", TargetID: m.ID,
				DepartmentID: m.department, Details: map[string]any{"participant_id": p.ID, "number": number}})
		})
		return nil, ErrDialOutRefused
	}
	s.notify(ctx, m, Update{Kind: UpdateParticipants})
	return p, nil
}

// CheckDialOut refuses a number an extension may not call from a meeting:
// emergency numbers and help lines, also those of the countries its phones
// stand in, and numbers its rules block, bar or cannot route. It runs
// before anything keeps the number, so a help line's is kept nowhere.
func (d *DialIn) CheckDialOut(ctx context.Context, extensionID, number string) error {
	e := d.engine()
	if e == nil {
		return ErrDialOutOff
	}
	dec, err := e.RouteCallIn(ctx, extensionID, number)
	if err != nil {
		return err
	}
	switch dec.Kind {
	case engine.DecideOutbound, engine.DecideInternal:
		return nil
	}
	return fmt.Errorf("meetings: the number may not be called from a meeting (%s)", dec.Kind)
}

func (d *DialIn) engine() *engine.Engine {
	if d.Engine == nil {
		return nil
	}
	return d.Engine()
}

// DialOut places the call: the room's leg first, then the number with the
// extension's rules.
func (d *DialIn) DialOut(ctx context.Context, extensionID, number string, m *Meeting, p *Participant) (string, error) {
	e := d.engine()
	if e == nil {
		return "", ErrDialOutOff
	}
	var languages []string
	if d.Languages != nil {
		languages = d.Languages(ctx, m.department)
	}
	room := d.room(m, p.ID, languages)
	return e.CallFromEndpoint(ctx, engine.EndpointCall{ExtensionID: extensionID, Number: number, Endpoint: d.Endpoint(RoomName(m.id, m.session)), Name: "meeting",
		Values: map[string]any{valueRoom: room}, BeforeAnswer: room.beforeAnswer,
		Variables: map[string]string{"PJSIP_HEADER(add," + SIPHeaderParticipant + ")": p.ID}})
}

// Part puts LiveKit SIP into Asterisk's configuration when meetings take
// phone calls, and keeps the loopback network local so Asterisk offers it
// its own address for the audio.
type Part struct{ Settings Settings }

// Fill implements pbx.Part.
func (p Part) Fill(ctx context.Context, m *pbx.Model) error {
	if !p.Settings.On || !p.Settings.DialIn {
		return nil
	}
	m.Asterisk.Meetings = &astconf.MeetingsSFU{Host: "127.0.0.1", Port: p.Settings.SIPPort}
	for _, n := range m.Asterisk.System.LocalNetworks {
		if n == "127.0.0.0/8" {
			return nil
		}
	}
	m.Asterisk.System.LocalNetworks = append(m.Asterisk.System.LocalNetworks, "127.0.0.0/8")
	return nil
}

// RingOwnPhone calls the person's own extension into a meeting they are
// invited to or may see (#939). Only their own extension rings; the phone
// that answers enters the lobby when the meeting has one, as a browser join
// does, and organisers come in at once.
func (s *Service) RingOwnPhone(ctx context.Context, v Viewer, id int64, actor auditlog.Actor, username string) error {
	s.mu.Lock()
	dialer, extOf := s.dialer, s.extOf
	s.mu.Unlock()
	m, err := Get(ctx, s.db, id)
	if err != nil {
		return err
	}
	invited, err := isInvitee(ctx, s.db, m, v.AccountID)
	if err != nil {
		return err
	}
	mayView := v.MayView(m)
	if !mayView && !invited {
		return ErrNotFound
	}
	if s.sfu == nil {
		return ErrSFUOff
	}
	ringer, ok := dialer.(OwnPhoneRinger)
	if !s.settings.DialIn || !ok || extOf == nil {
		return ErrDialOutOff
	}
	if m.Closed() {
		return ErrClosed
	}
	role, err := s.roleOf(ctx, m, v.AccountID, v.Grants)
	if err != nil {
		return err
	}
	if role == RoleParticipant && m.Locked {
		return ErrLocked
	}
	ext, err := extOf(ctx, v.AccountID)
	if err != nil || ext == "" {
		return ErrDialOutRefused
	}
	name, err := accountName(ctx, s.db, v.AccountID)
	if err != nil {
		return err
	}
	if name == "" {
		name = username
	}
	busy, err := s.phoneJoinBusy(ctx, m, v.AccountID)
	if err != nil {
		return err
	}
	if busy {
		return ErrPhoneJoinBusy
	}
	join := PhoneJoin{AccountID: v.AccountID, Role: role, Name: name, Extension: ext,
		KnowsPasscode: invited || role != RoleParticipant || v.MayEdit(m), ByInvite: !mayView}
	s.markRinging(m, v.AccountID)
	if err := ringer.RingOwnPhone(ctx, ext, m, join); err != nil {
		s.clearRinging(m, v.AccountID)
		if errors.Is(err, engine.ErrNoDevice) {
			return ErrNoPhoneOnline
		}
		return ErrDialOutRefused
	}
	return s.db.InTx(ctx, func(tx *store.Tx) error {
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.joined_by_phone", TargetType: "meeting", TargetID: m.ID,
			DepartmentID: m.department, Details: map[string]any{"role": role}})
	})
}

// phoneRingWindow is how long a join by phone counts as ringing: past
// any ring time, so a phone that never answers frees the person again.
const phoneRingWindow = 90 * time.Second

func phoneRingKey(m *Meeting, accountID int64) string { return fmt.Sprintf("%d:%d", m.id, accountID) }

func (s *Service) markRinging(m *Meeting, accountID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.phoneRings == nil {
		s.phoneRings = map[string]time.Time{}
	}
	now := s.now()
	for k, until := range s.phoneRings {
		if !now.Before(until) {
			delete(s.phoneRings, k)
		}
	}
	s.phoneRings[phoneRingKey(m, accountID)] = now.Add(phoneRingWindow)
}

func (s *Service) clearRinging(m *Meeting, accountID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.phoneRings, phoneRingKey(m, accountID))
}

// phoneJoinBusy: the person's phone rings for the meeting already, or they
// wait or take part in its current session by phone.
func (s *Service) phoneJoinBusy(ctx context.Context, m *Meeting, accountID int64) (bool, error) {
	s.mu.Lock()
	until, ringing := s.phoneRings[phoneRingKey(m, accountID)]
	s.mu.Unlock()
	if ringing && s.now().Before(until) {
		return true, nil
	}
	var n int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_participants WHERE meeting_id = ? AND session = ? AND account_id = ? AND via = ? AND state IN (?, ?)`,
		m.id, m.session, accountID, ViaPhone, StateWaiting, StateAdmitted).Scan(&n); err != nil {
		return false, fmt.Errorf("read phone participant: %w", err)
	}
	return n > 0, nil
}

func isInvitee(ctx context.Context, q store.Querier, m *Meeting, accountID int64) (bool, error) {
	if accountID == 0 {
		return false, nil
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_invitees WHERE meeting_id = ? AND account_id = ?`, m.id, accountID).Scan(&n); err != nil {
		return false, fmt.Errorf("read invitee: %w", err)
	}
	return n > 0, nil
}

func accountName(ctx context.Context, q store.Querier, accountID int64) (string, error) {
	var name string
	err := q.QueryRow(ctx, `SELECT TRIM(COALESCE(first_name, '') || ' ' || COALESCE(last_name, '')) FROM accounts WHERE id = ?`, accountID).Scan(&name)
	if err != nil {
		return "", fmt.Errorf("read account name: %w", err)
	}
	return name, nil
}

// joinAccount adds a person who answered their own phone to a meeting, in
// the state a browser join of their role starts in (#939).
func (s *Service) joinAccount(ctx context.Context, m *Meeting, join PhoneJoin, number string) (*Participant, string, error) {
	s.clearRinging(m, join.AccountID)
	p := &Participant{Name: join.Name, Role: join.Role, Via: ViaPhone, PhoneNumber: number, accountID: join.AccountID}
	now := s.now()
	s.admit.Lock()
	defer s.admit.Unlock()
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if m, err = Get(ctx, tx, m.id); err != nil {
			return err
		}
		if m.Closed() {
			return ErrClosed
		}
		// Locked or the invitation taken back while the phone rang.
		if join.Role == RoleParticipant && m.Locked {
			return ErrLocked
		}
		if join.ByInvite {
			invited, err := isInvitee(ctx, tx, m, join.AccountID)
			if err != nil {
				return err
			}
			if !invited {
				return ErrNotFound
			}
		}
		state, err := s.entryState(ctx, tx, m, join.Role)
		if err != nil {
			return err
		}
		p.State = state
		if err := insertParticipant(ctx, tx, m, p, "", now); err != nil {
			return err
		}
		details := map[string]any{"participant_id": p.ID, "name": p.Name, "role": p.Role, "via": ViaPhone}
		actor := auditlog.Actor{ID: join.AccountID, Name: p.Name, Via: auditlog.ViaSystem}
		action := "meeting.participant_joined"
		if state == StateWaiting {
			action = "meeting.participant_waiting"
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: action, TargetType: "meeting", TargetID: m.ID, DepartmentID: m.department, Details: details})
	})
	if err != nil {
		return nil, "", err
	}
	if err := s.openRoom(ctx, m); err != nil {
		return nil, "", err
	}
	if p.State == StateWaiting {
		s.lobbyChanged(ctx, m, true)
	} else {
		s.notify(ctx, m, Update{Kind: UpdateParticipants})
	}
	if m.HideNames && !p.Organises() {
		if p.place, err = placeOf(ctx, s.db, m, p.id); err != nil {
			return nil, "", err
		}
	}
	return p, RoomName(m.id, m.session), nil
}

// RingOwnPhone rings the extension's devices; the one that answers enters
// the meeting's dial-in app with the person already known.
func (d *DialIn) RingOwnPhone(ctx context.Context, extensionID string, m *Meeting, join PhoneJoin) error {
	e := d.engine()
	if e == nil {
		return ErrDialOutOff
	}
	_, err := e.MakeCall(ctx, engine.CallRequest{
		ExtensionID: extensionID,
		Number:      m.Number,
		Own:         true,
		Personal:    true,
		Then:        &dialInApp{d: d, department: m.department, meeting: m, preset: &join},
	})
	return err
}
