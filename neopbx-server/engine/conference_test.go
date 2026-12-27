package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// roomSource is a ConferenceSource in memory with plain PINs.
type roomSource struct {
	mu        sync.Mutex
	rooms     map[string]ConferenceRoom
	pins      map[string][2]string // participant, moderator
	pinChecks int
	// failing makes the rooms unreadable, as a database that does not
	// answer.
	failing bool
}

func (s *roomSource) ConferenceRoom(_ context.Context, id string) (ConferenceRoom, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failing {
		return ConferenceRoom{}, false, errors.New("the database does not answer")
	}
	r, ok := s.rooms[id]
	return r, ok, nil
}

func (s *roomSource) CheckPIN(roomID, pin string) ConferenceRole {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pinChecks++
	p := s.pins[roomID]
	switch {
	case p[1] != "" && pin == p[1]:
		return ConferenceModerator
	case pin == p[0]:
		return ConferenceParticipant
	}
	return ""
}

type confWorld struct {
	*threeUsers
	src    *roomSource
	mu     sync.Mutex
	states []ConferenceState
	spoken []string
	d1     *fake.Phone // dave, 204
}

func newConfWorld(t *testing.T, room ConferenceRoom, pins [2]string, speak bool) *confWorld {
	t.Helper()
	w := &confWorld{src: &roomSource{rooms: map[string]ConferenceRoom{room.ID: room}, pins: map[string][2]string{room.ID: pins}}}
	cf := &Conferences{Source: w.src, OnChange: func(s ConferenceState) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.states = append(w.states, s)
	}}
	if speak {
		cf.Speak = func(c *Call, items ...Say) ([]string, error) {
			var media []string
			w.mu.Lock()
			defer w.mu.Unlock()
			for _, it := range items {
				w.spoken = append(w.spoken, it.Key)
				media = append(media, "sound:"+it.Key)
				for _, m := range it.Media {
					media = append(media, m)
				}
			}
			return media, nil
		}
	}
	h := newHarness(t, func(c *Config) {
		c.Features = StaticFeatures{F: DefaultFeatures()}
		c.Conferences = cf
		inner := c.Directory
		c.Directory = extraNumbers{Directory: inner, resolve: func(n string) (Ref, bool) {
			if n == room.Number {
				return Ref{Kind: DestinationConferenceRoom, ID: room.ID}, true
			}
			return Ref{}, false
		}}
	})
	s := &threeUsers{harness: h}
	s.alice = h.user("alice", "201", "Alice Example")
	s.bob = h.user("bob", "202", "Bob Example")
	s.carol = h.user("carol", "203", "Carol Example")
	dave := h.user("dave", "204", "Dave Example")
	s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = h.device(s.bob, "b1", fake.Behaviour{})
	s.c1 = h.device(s.carol, "c1", fake.Behaviour{})
	w.d1 = h.device(dave, "d1", fake.Behaviour{})
	w.threeUsers = s
	return w
}

func (w *confWorld) last() ConferenceState {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.states) == 0 {
		return ConferenceState{}
	}
	return w.states[len(w.states)-1]
}

func (w *confWorld) said() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(w.spoken, " ")
}

func (w *confWorld) room(id string) ConferenceState {
	w.t.Helper()
	s, err := w.eng.Conference(context.Background(), id)
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

func member(s ConferenceState, extension string) (ConferenceMember, bool) {
	for _, m := range s.Members {
		if m.Party.Extension == extension {
			return m, true
		}
	}
	return ConferenceMember{}, false
}

func openRoom() ConferenceRoom {
	return ConferenceRoom{ID: "r1", Number: "800", Name: "Weekly call", MusicWhenAlone: true}
}

func TestCallersOfARoomTalkWithEachOtherAndTheRoomCloses(t *testing.T) {
	w := newConfWorld(t, openRoom(), [2]string{}, false)
	w.a1.Dial("800")
	w.settle()
	if got := w.a1.Hears(); got != "moh" {
		t.Fatalf("alice alone hears %q, want music", got)
	}
	w.b1.Dial("800")
	w.settle()
	w.c1.Dial("800")
	w.settle()
	if !w.a1.TalksTo(w.b1) || !w.b1.TalksTo(w.c1) || !w.c1.TalksTo(w.a1) {
		t.Fatal("the three do not talk with each other")
	}
	if !w.ast.Did("bridge-stop-moh conf-r1-1") {
		t.Errorf("the music did not stop: %v", w.ast.Actions())
	}
	s := w.room("r1")
	if len(s.Members) != 3 || s.Members[0].Role != ConferenceParticipant {
		t.Fatalf("room %+v", s)
	}
	if n := strings.Count(strings.Join(w.ast.Actions(), "\n"), asterisk.TalkDetectVar+"="); n != 3 {
		t.Errorf("talk detection set %d times, want 3", n)
	}
	w.c1.HangUp()
	w.settle()
	if got := len(w.room("r1").Members); got != 2 {
		t.Errorf("%d left after carol hung up", got)
	}
	w.a1.HangUp()
	w.b1.HangUp()
	w.settle()
	if got := len(w.room("r1").Members); got != 0 {
		t.Errorf("%d in the empty room", got)
	}
	rec := w.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.AnsweredAt.IsZero() || rec.To.Name != "Weekly call" {
		t.Errorf("record %+v", rec)
	}
	wantSegments(t, rec, "conference_room:alice:left")
	w.assertClean()
}

func TestThePINDecidesTheRoleAndThreeWrongPINsEndTheCall(t *testing.T) {
	room := openRoom()
	room.AskPIN = true
	w := newConfWorld(t, room, [2]string{"1234", "9999"}, true)
	w.a1.Dial("800")
	w.settle()
	w.a1.SendDTMF("1234#")
	w.settle()
	w.b1.Dial("800")
	w.settle()
	w.b1.SendDTMF("9999#")
	w.settle()
	s := w.room("r1")
	a, _ := member(s, "201")
	b, _ := member(s, "202")
	if a.Role != ConferenceParticipant || b.Role != ConferenceModerator {
		t.Fatalf("roles %q and %q", a.Role, b.Role)
	}
	w.c1.Dial("800")
	w.settle()
	for i := 0; i < 3; i++ {
		w.c1.SendDTMF("1111#")
		w.advance(time.Second)
	}
	w.advance(5 * time.Second)
	if w.c1.Calls() != 0 {
		t.Fatal("carol is still on the line after three wrong PINs")
	}
	if rec := w.call("c3"); rec.Outcome != OutcomeConferenceRefused {
		t.Errorf("carol's call ended with %s", rec.Outcome)
	}
	if !strings.Contains(w.said(), "conference.wrong_pin") {
		t.Errorf("said %q", w.said())
	}
	if _, in := member(w.room("r1"), "203"); in {
		t.Error("carol got in")
	}
}

func TestACallerWithTooManyWrongPINsIsRefusedWithoutBeingAsked(t *testing.T) {
	room := openRoom()
	room.AskPIN = true
	w := newConfWorld(t, room, [2]string{"1234", ""}, false)
	for call := 0; call < 4; call++ {
		w.c1.Dial("800")
		w.settle()
		for i := 0; i < 3 && w.c1.Calls() > 0; i++ {
			w.c1.SendDTMF("0000#")
			w.settle()
		}
		w.advance(time.Second)
	}
	checks := w.src.pinChecks
	w.c1.Dial("800")
	w.settle()
	w.c1.SendDTMF("1234#")
	w.advance(time.Second)
	if w.src.pinChecks != checks {
		t.Errorf("the PIN was checked again during the lockout")
	}
	if _, in := member(w.room("r1"), "203"); in {
		t.Fatal("a locked out caller got in with the right PIN")
	}
	// Another caller is not locked out.
	w.a1.Dial("800")
	w.settle()
	w.a1.SendDTMF("1234#")
	w.settle()
	if _, in := member(w.room("r1"), "201"); !in {
		t.Fatal("another caller was locked out too")
	}
	// The lockout ends after its window.
	w.advance(16 * time.Minute)
	w.c1.Dial("800")
	w.settle()
	w.c1.SendDTMF("1234#")
	w.settle()
	if _, in := member(w.room("r1"), "203"); !in {
		t.Fatal("the lockout did not end")
	}
}

// A caller from outside chooses the number it sends, so a new number per
// call would start a fresh count. The room counts the wrong PINs of all
// callers too: once they reach the room's limit, nobody is asked for the
// PIN until the window has passed, and the lockout is reported once (#483).
func TestWrongPINsFromManyCallersHoldTheRoomsPINPrompt(t *testing.T) {
	room := openRoom()
	room.AskPIN = true
	room.Moderators = []string{"bob"}
	w := newConfWorld(t, room, [2]string{"1234", ""}, false)
	var lockouts []int
	w.eng.cfg.Conferences.OnPINLockout = func(r ConferenceRoom, failures int) {
		if r.ID != "r1" {
			t.Errorf("lockout of room %q", r.ID)
		}
		lockouts = append(lockouts, failures)
	}
	wrong := func(p *fake.Phone, calls int) {
		for call := 0; call < calls; call++ {
			p.Dial("800")
			w.settle()
			for i := 0; i < 3 && p.Calls() > 0; i++ {
				p.SendDTMF("0000#")
				w.settle()
			}
			w.advance(time.Second)
		}
	}
	// Three callers stay under the limit of one caller (10): 3 x 6 = 18.
	wrong(w.c1, 2)
	wrong(w.d1, 2)
	wrong(w.a1, 2)
	if len(lockouts) != 0 {
		t.Fatalf("the room locked after %d wrong PINs", lockouts[0])
	}
	// Two more reach the room's limit of 20.
	w.c1.Dial("800")
	w.settle()
	w.c1.SendDTMF("0000#")
	w.settle()
	w.c1.SendDTMF("0000#")
	w.advance(time.Second)
	if len(lockouts) != 1 || lockouts[0] != conferenceRoomPINFailures {
		t.Fatalf("lockouts %v, want one at %d", lockouts, conferenceRoomPINFailures)
	}
	w.c1.HangUp()
	w.settle()
	// Alice gave 6 wrong PINs, under her own limit, and is still not asked.
	checks := w.src.pinChecks
	w.a1.Dial("800")
	w.settle()
	w.a1.SendDTMF("1234#")
	w.advance(time.Second)
	if w.src.pinChecks != checks {
		t.Error("the PIN was checked while the room's prompt is held")
	}
	if _, in := member(w.room("r1"), "201"); in {
		t.Fatal("a caller got in while the room's PIN prompt is held")
	}
	// A moderator the room knows by the extension still gets in.
	w.b1.Dial("800")
	w.settle()
	if m, in := member(w.room("r1"), "202"); !in || m.Role != ConferenceModerator {
		t.Fatal("the room's moderator was held out too")
	}
	// After the window the prompt comes back.
	w.advance(16 * time.Minute)
	w.a1.Dial("800")
	w.settle()
	w.a1.SendDTMF("1234#")
	w.settle()
	if _, in := member(w.room("r1"), "201"); !in {
		t.Fatal("the room's lockout did not end")
	}
	if len(lockouts) != 1 {
		t.Errorf("lockouts %v, want one", lockouts)
	}
}

func TestParticipantsWaitWithMusicUntilAModeratorJoins(t *testing.T) {
	room := openRoom()
	room.MusicWhenAlone = false
	room.WaitForModerator = true
	room.Moderators = []string{"carol"}
	w := newConfWorld(t, room, [2]string{}, true)
	w.a1.Dial("800")
	w.b1.Dial("800")
	w.settle()
	if w.a1.Hears() != "moh" || w.a1.TalksTo(w.b1) {
		t.Fatalf("participants hear %q before the moderator", w.a1.Hears())
	}
	if !strings.Contains(w.said(), "conference.wait_for_host") {
		t.Errorf("said %q", w.said())
	}
	w.c1.Dial("800")
	w.settle()
	if !w.a1.TalksTo(w.b1) || !w.a1.TalksTo(w.c1) {
		t.Fatal("no conference once the moderator joined")
	}
	if m, _ := member(w.room("r1"), "203"); m.Role != ConferenceModerator {
		t.Errorf("carol is %q", m.Role)
	}
}

func TestAModeratorMutesLocksRemovesAndEnds(t *testing.T) {
	w := newConfWorld(t, openRoom(), [2]string{}, false)
	ctx := context.Background()
	w.a1.Dial("800")
	w.b1.Dial("800")
	w.c1.Dial("800")
	w.settle()
	if err := w.eng.ConferenceMuteAll(ctx, "r1", true); err != nil {
		t.Fatal(err)
	}
	w.settle()
	for _, p := range []*fake.Phone{w.a1, w.b1, w.c1} {
		if p.Muted() != asterisk.DirectionIn {
			t.Errorf("%s is not muted", p.Endpoint())
		}
	}
	// A person a moderator muted cannot unmute with the key.
	w.a1.SendDTMF("1")
	w.settle()
	if w.a1.Muted() != asterisk.DirectionIn {
		t.Error("alice unmuted herself after a moderator muted her")
	}
	b, _ := member(w.room("r1"), "202")
	if err := w.eng.ConferenceMute(ctx, "r1", b.CallID, false); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if w.b1.Muted() != "" {
		t.Error("bob is still muted")
	}
	if err := w.eng.ConferenceLock(ctx, "r1", true); err != nil {
		t.Fatal(err)
	}
	w.d1.Dial("800")
	w.settle()
	if _, in := member(w.room("r1"), "204"); in || w.d1.Calls() != 0 {
		t.Fatal("dave got into a locked room")
	}
	if !w.last().Locked {
		t.Error("the live state does not say locked")
	}
	c, _ := member(w.room("r1"), "203")
	if err := w.eng.ConferenceKick(ctx, "r1", c.CallID); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if w.c1.Calls() != 0 {
		t.Fatal("carol is still in the room")
	}
	if err := w.eng.ConferenceKick(ctx, "r1", c.CallID); !errors.Is(err, ErrConferenceParticipant) {
		t.Errorf("a second kick answered %v", err)
	}
	if err := w.eng.ConferenceEnd(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if w.a1.Calls() != 0 || w.b1.Calls() != 0 {
		t.Fatal("people are still in the ended conference")
	}
	if err := w.eng.ConferenceLock(ctx, "r1", false); !errors.Is(err, ErrConferenceNotFound) {
		t.Errorf("locking an empty room answered %v", err)
	}
	w.assertClean()
}

func TestKeysMuteOneselfAndLetAModeratorLockTheRoom(t *testing.T) {
	room := openRoom()
	room.Moderators = []string{"bob"}
	w := newConfWorld(t, room, [2]string{}, false)
	w.a1.Dial("800")
	w.b1.Dial("800")
	w.settle()
	w.a1.SendDTMF("1")
	w.settle()
	if w.a1.Muted() != asterisk.DirectionIn {
		t.Fatal("1 did not mute alice")
	}
	w.a1.SendDTMF("1")
	w.settle()
	if w.a1.Muted() != "" {
		t.Fatal("1 did not unmute alice")
	}
	w.a1.SendDTMF("2")
	w.settle()
	if w.last().Locked {
		t.Fatal("a participant locked the room")
	}
	w.b1.SendDTMF("2")
	w.settle()
	if !w.last().Locked {
		t.Fatal("the moderator's 2 did not lock the room")
	}
	w.b1.SendDTMF("3")
	w.settle()
	if w.a1.Muted() != asterisk.DirectionIn || w.b1.Muted() != "" {
		t.Fatalf("after 3: alice %q, bob %q", w.a1.Muted(), w.b1.Muted())
	}
}

func TestKeysPassToTheOthersWhenTheRoomSaysSo(t *testing.T) {
	room := openRoom()
	room.DTMFPassthrough = true
	w := newConfWorld(t, room, [2]string{}, false)
	w.a1.Dial("800")
	w.b1.Dial("800")
	w.settle()
	w.a1.SendDTMF("1")
	w.settle()
	if w.a1.Muted() != "" {
		t.Fatal("a key muted alice although the room passes keys on")
	}
}

// In a room that passes keys on, none reaches a door station, whoever came
// first; once it left, they pass again (#2768).
func TestKeysInARoomNeverReachADoorStation(t *testing.T) {
	room := openRoom()
	room.DTMFPassthrough = true
	w := newConfWorld(t, room, [2]string{}, false)
	w.eng.cfg.Doors = func(ext string) (Door, bool) {
		return Door{ExtensionID: "carol", Code: "7391", Key: "#", People: map[string]bool{"alice": true}}, ext == "carol"
	}
	press := func(p *fake.Phone, digits string) {
		p.SendDTMF(digits)
		w.settle()
	}
	w.a1.Dial("800")
	w.b1.Dial("800")
	w.settle()
	press(w.a1, "5")
	if got := w.b1.ReceivedDTMF(); got != "5" {
		t.Fatalf("without a door Bob got %q", got)
	}
	w.c1.Dial("800")
	w.settle()
	w.d1.Dial("800")
	w.settle()
	if !w.a1.TalksTo(w.c1) || !w.a1.TalksTo(w.b1) {
		t.Fatal("the room lost somebody as the door came in")
	}
	press(w.a1, "7391#")
	press(w.d1, "7391#")
	if got := w.c1.ReceivedDTMF(); got != "" {
		t.Fatalf("keys pressed in the room reached the door station: %q", got)
	}
	w.c1.HangUp()
	w.settle()
	press(w.a1, "6")
	if got := w.b1.ReceivedDTMF(); got != "56" {
		t.Errorf("after the door left Bob got %q", got)
	}
}

func TestTheLiveStateSaysWhoSpeaks(t *testing.T) {
	w := newConfWorld(t, openRoom(), [2]string{}, false)
	w.a1.Dial("800")
	w.b1.Dial("800")
	w.settle()
	if !w.a1.Talk(true) {
		t.Fatal("talk detection is off on alice's channel")
	}
	w.settle()
	if m, _ := member(w.last(), "201"); !m.Talking {
		t.Fatalf("alice does not show as talking: %+v", w.last())
	}
	w.a1.Talk(false)
	w.settle()
	if m, _ := member(w.last(), "201"); m.Talking {
		t.Fatal("alice still shows as talking")
	}
}

func TestTheLastModeratorLeavingEndsTheConference(t *testing.T) {
	room := openRoom()
	room.Moderators = []string{"bob"}
	room.EndWithModerator = true
	w := newConfWorld(t, room, [2]string{}, true)
	w.a1.Dial("800")
	w.c1.Dial("800")
	w.b1.Dial("800")
	w.settle()
	w.b1.HangUp()
	w.advance(5 * time.Second)
	if w.a1.Calls() != 0 || w.c1.Calls() != 0 {
		t.Fatal("the conference went on without its moderator")
	}
	if !strings.Contains(w.said(), "conference.ended") {
		t.Errorf("said %q", w.said())
	}
	w.assertClean()
}

func TestAnInvitedExtensionJoinsWhenItAnswers(t *testing.T) {
	w := newConfWorld(t, openRoom(), [2]string{}, false)
	ctx := context.Background()
	w.a1.Dial("800")
	w.settle()
	id, err := w.eng.ConferenceInvite(ctx, "r1", "carol", ConferenceModerator)
	if err != nil {
		t.Fatal(err)
	}
	w.settle()
	if !w.c1.Ringing() {
		t.Fatal("carol does not ring")
	}
	if got := w.c1.ShownCaller(); got.Number != "800" || got.Name != "Weekly call" {
		t.Errorf("carol sees %+v", got)
	}
	w.c1.Answer()
	w.settle()
	if !w.c1.TalksTo(w.a1) {
		t.Fatal("carol is not in the room")
	}
	if m, _ := member(w.room("r1"), "203"); m.Role != ConferenceModerator || m.CallID != id {
		t.Errorf("carol is %+v", m)
	}
	if _, err := w.eng.ConferenceInvite(ctx, "r9", "carol", ""); err == nil {
		t.Error("an unknown room took an invitation")
	}
}

func TestARoomAnnouncesNamesItRecorded(t *testing.T) {
	room := openRoom()
	room.Announce = AnnounceNames
	w := newConfWorld(t, room, [2]string{}, true)
	w.a1.Dial("800")
	w.advance(5 * time.Second)
	if !w.ast.Did("record neopbx-conference/r1-") {
		t.Fatalf("no name recorded: %v", w.ast.Actions())
	}
	// The beep before it is the catalogue's: Asterisk's own is not in
	// NeoPBX's image (#1021)
	if !strings.Contains(w.said(), "tone.beep") {
		t.Errorf("no beep said before the name: %q", w.said())
	}
	for _, act := range w.ast.Actions() {
		if strings.HasPrefix(act, "record ") && strings.Contains(act, "beep") {
			t.Errorf("the recording asks Asterisk for its beep: %s", act)
		}
	}
	w.b1.Dial("800")
	w.advance(10 * time.Second)
	if !strings.Contains(w.said(), "conference.person_joined") {
		t.Errorf("said %q", w.said())
	}
	if !w.a1.TalksTo(w.b1) {
		t.Fatal("alice and bob do not talk")
	}
}

func TestAScheduledRoomTakesNobodyOutsideItsTimes(t *testing.T) {
	room := openRoom()
	room.Opens = start.Add(time.Hour)
	room.Closes = start.Add(2 * time.Hour)
	w := newConfWorld(t, room, [2]string{}, true)
	w.a1.Dial("800")
	w.advance(5 * time.Second)
	if w.a1.Calls() != 0 {
		t.Fatal("a caller got into a room before it opened")
	}
	if rec := w.call("c1"); rec.Outcome != OutcomeConferenceRefused {
		t.Errorf("outcome %s", rec.Outcome)
	}
	if !strings.Contains(w.said(), "conference.not_open") {
		t.Errorf("said %q", w.said())
	}
	w.advance(time.Hour)
	w.a1.Dial("800")
	w.settle()
	if _, in := member(w.room("r1"), "201"); !in {
		t.Fatal("the open room took nobody")
	}
}

func TestAFullRoomRefusesTheNextCaller(t *testing.T) {
	room := openRoom()
	room.MaxParticipants = 2
	w := newConfWorld(t, room, [2]string{}, false)
	w.a1.Dial("800")
	w.b1.Dial("800")
	w.c1.Dial("800")
	w.settle()
	if _, in := member(w.room("r1"), "203"); in || w.c1.Calls() != 0 {
		t.Fatal("a third caller got into a room for two")
	}
	if _, err := w.eng.ConferenceInvite(context.Background(), "r1", "dave", ""); !errors.Is(err, ErrConferenceFull) {
		t.Errorf("inviting into a full room answered %v", err)
	}
}

// A conference goes on across a server restart (#2016): the three still
// talk in the room's bridge, the room keeps its lock, its start and who is
// muted, the live state shows them again, and a person who leaves after
// the restart leaves the others in the room.
func TestAConferenceGoesOnAcrossARestart(t *testing.T) {
	w := newConfWorld(t, openRoom(), [2]string{}, false)
	ctx := context.Background()
	w.a1.Dial("800")
	w.b1.Dial("800")
	w.c1.Dial("800")
	w.settle()
	b, _ := member(w.room("r1"), "202")
	if err := w.eng.ConferenceMute(ctx, "r1", b.CallID, true); err != nil {
		t.Fatal(err)
	}
	if err := w.eng.ConferenceLock(ctx, "r1", true); err != nil {
		t.Fatal(err)
	}
	w.settle()
	before := w.room("r1")

	w.stopEngine()
	w.startEngine()
	w.ast.Disconnect()
	w.ast.Reconnect()
	w.settle()
	w.advance(5 * time.Second)
	if !w.a1.TalksTo(w.c1) || !w.c1.TalksTo(w.a1) {
		t.Fatalf("the room does not talk after the restart: %v", w.ast.Leftovers())
	}
	s := w.room("r1")
	if len(s.Members) != 3 || !s.Locked || !s.StartedAt.Equal(before.StartedAt) {
		t.Fatalf("room after the restart %+v, before %+v", s, before)
	}
	for i, m := range s.Members {
		if m.CallID != before.Members[i].CallID || !m.JoinedAt.Equal(before.Members[i].JoinedAt) || m.Muted != before.Members[i].Muted {
			t.Errorf("member %d after the restart %+v, before %+v", i, m, before.Members[i])
		}
	}
	if !w.last().Locked || len(w.last().Members) != 3 {
		t.Errorf("the live state after the restart %+v", w.last())
	}
	w.d1.Dial("800")
	w.settle()
	if w.d1.Calls() != 0 {
		t.Error("dave got into the locked room after the restart")
	}
	w.c1.HangUp()
	w.settle()
	if got := len(w.room("r1").Members); got != 2 {
		t.Errorf("%d left after carol hung up", got)
	}
	w.a1.HangUp()
	w.b1.HangUp()
	w.settle()
	if got := len(w.room("r1").Members); got != 0 {
		t.Errorf("%d in the empty room", got)
	}
	wantSegments(t, w.call("c3"), "conference_room:carol:left")
	w.assertClean()
}

// A mute by a moderator holds over a restart, also for somebody who had
// muted themselves before.
func TestAModeratorsMuteOfAMutedPersonHoldsAcrossARestart(t *testing.T) {
	w := newConfWorld(t, openRoom(), [2]string{}, false)
	w.a1.Dial("800")
	w.b1.Dial("800")
	w.settle()
	w.b1.SendDTMF("1")
	w.settle()
	w.advance(time.Second)
	b, _ := member(w.room("r1"), "202")
	if err := w.eng.ConferenceMute(context.Background(), "r1", b.CallID, true); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.restart()
	w.advance(2 * time.Second)
	w.b1.SendDTMF("1")
	w.settle()
	if w.b1.Muted() != asterisk.DirectionIn {
		t.Error("bob ended the moderator's mute")
	}
}

// restart stops the engine and starts a fresh one that connects.
func (w *confWorld) restart(during ...func()) {
	w.t.Helper()
	w.stopEngine()
	for _, fn := range during {
		fn()
	}
	w.startEngine()
	w.ast.Disconnect()
	w.ast.Reconnect()
	w.settle()
}

// A conference its moderator ended stays ended when the server restarts
// while "conference ended" plays (#2016).
func TestAnEndedConferenceStaysEndedAcrossARestart(t *testing.T) {
	w := newConfWorld(t, openRoom(), [2]string{}, true)
	w.a1.Dial("800")
	w.b1.Dial("800")
	w.advance(10 * time.Second)
	if err := w.eng.ConferenceEnd(context.Background(), "r1"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.restart()
	w.advance(5 * time.Second)
	if s := w.room("r1"); len(s.Members) != 0 || w.a1.TalksTo(w.b1) {
		t.Fatalf("an ended conference is back after the restart: %d people", len(s.Members))
	}
	w.advance(time.Minute)
	w.assertClean()
}

// A person invited into the room, here as its moderator, stays in it
// across a restart (#2016).
func TestAnInvitedModeratorStaysInTheRoomAcrossARestart(t *testing.T) {
	w := newConfWorld(t, openRoom(), [2]string{}, false)
	ctx := context.Background()
	w.a1.Dial("800")
	w.settle()
	id, err := w.eng.ConferenceInvite(ctx, "r1", "carol", ConferenceModerator)
	if err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.c1.Answer()
	w.advance(time.Second)
	w.restart()
	w.advance(3 * time.Second)
	if m, ok := member(w.room("r1"), "203"); !ok || m.Role != ConferenceModerator || m.CallID != id {
		t.Fatalf("carol after the restart %+v %v: %v", m, ok, w.ast.Leftovers())
	}
	if !w.c1.TalksTo(w.a1) || !w.a1.TalksTo(w.c1) {
		t.Fatal("carol and alice do not talk after the restart")
	}
	if err := w.eng.ConferenceEnd(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	w.advance(time.Minute)
	w.assertClean()
}

// A person left alone by someone who hung up during the restart hears the
// room's music when alone (#2016).
func TestAPersonLeftAloneDuringARestartHearsTheMusic(t *testing.T) {
	w := newConfWorld(t, openRoom(), [2]string{}, false)
	w.a1.Dial("800")
	w.b1.Dial("800")
	w.advance(2 * time.Second)
	if w.a1.Hears() == "moh" {
		t.Fatal("alice hears music with bob in the room")
	}
	w.restart(func() { w.b1.HangUp() })
	w.advance(3 * time.Second)
	if got := w.a1.Hears(); got != "moh" {
		t.Fatalf("alice alone after the restart hears %q, want the music", got)
	}
	w.a1.HangUp()
	w.advance(time.Minute)
	w.assertClean()
}

// A room that ends with its moderator ends when the moderator hung up
// during the restart (#2016).
func TestARoomEndsWhenItsModeratorLeftDuringARestart(t *testing.T) {
	room := openRoom()
	room.EndWithModerator = true
	room.Moderators = []string{"alice"}
	w := newConfWorld(t, room, [2]string{}, false)
	w.a1.Dial("800")
	w.b1.Dial("800")
	w.c1.Dial("800")
	w.advance(2 * time.Second)
	w.restart(func() { w.a1.HangUp() })
	w.advance(10 * time.Second)
	if w.b1.Calls() != 0 || w.c1.Calls() != 0 {
		t.Fatalf("the room goes on without its moderator: %v", w.ast.Leftovers())
	}
	w.advance(time.Minute)
	w.assertClean()
}

// Rooms that cannot be read when the new engine connects make the
// takeover wait and try again, so nobody is hung up (#2016).
func TestAConferenceWaitsForRoomsThatCannotBeReadAtTheStart(t *testing.T) {
	w := newConfWorld(t, openRoom(), [2]string{}, false)
	w.a1.Dial("800")
	w.b1.Dial("800")
	w.advance(2 * time.Second)
	w.restart(func() { w.src.mu.Lock(); w.src.failing = true; w.src.mu.Unlock() })
	w.advance(6 * time.Second)
	if w.a1.Calls() != 1 || w.b1.Calls() != 1 {
		t.Fatalf("people were hung up while the rooms could not be read: %v", w.ast.Leftovers())
	}
	w.src.mu.Lock()
	w.src.failing = false
	w.src.mu.Unlock()
	w.advance(3 * time.Second)
	if s := w.room("r1"); len(s.Members) != 2 || !w.a1.TalksTo(w.b1) {
		t.Fatalf("room after the rooms could be read %+v", s)
	}
	w.a1.HangUp()
	w.b1.HangUp()
	w.advance(time.Minute)
	w.assertClean()
}

// What people may do holds across a restart (#2016): a muted person stays
// muted, also when an unmute reached Asterisk but not the snapshot; a room
// that asks for a PIN lets nobody in without it; a removed person is not
// back.
func TestRightsInARoomHoldAcrossARestart(t *testing.T) {
	room := openRoom()
	room.AskPIN = true
	w := newConfWorld(t, room, [2]string{"1234", ""}, false)
	ctx := context.Background()
	for _, p := range []*fake.Phone{w.a1, w.b1, w.c1} {
		p.Dial("800")
		w.settle()
		p.SendDTMF("1234#")
		w.settle()
	}
	w.advance(time.Second)
	if n := len(w.room("r1").Members); n != 3 {
		t.Fatalf("%d in the room", n)
	}
	b, _ := member(w.room("r1"), "202")
	c, _ := member(w.room("r1"), "203")
	if err := w.eng.ConferenceMute(ctx, "r1", b.CallID, true); err != nil {
		t.Fatal(err)
	}
	if err := w.eng.ConferenceKick(ctx, "r1", c.CallID); err != nil {
		t.Fatal(err)
	}
	w.advance(time.Second)
	w.restart(func() {
		// An unmute reaches Asterisk, the snapshot does not hear of it
		app, _ := w.ast.Application(ctx)
		for _, id := range app.Channels {
			_ = w.ast.Unmute(ctx, id, asterisk.DirectionIn)
		}
	})
	w.advance(2 * time.Second)
	if w.b1.Muted() != asterisk.DirectionIn {
		t.Error("bob is not muted after the restart")
	}
	if m, ok := member(w.room("r1"), "202"); !ok || !m.Muted {
		t.Errorf("bob after the restart %+v", m)
	}
	if _, ok := member(w.room("r1"), "203"); ok || w.c1.Calls() != 0 {
		t.Error("carol, who was removed, is back")
	}
	w.d1.Dial("800")
	w.settle()
	if _, ok := member(w.room("r1"), "204"); ok {
		t.Fatal("dave got in without the PIN after the restart")
	}
	w.d1.SendDTMF("1234#")
	w.settle()
	if _, ok := member(w.room("r1"), "204"); !ok {
		t.Error("dave did not get in with the PIN")
	}
	if err := w.eng.ConferenceEnd(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	w.advance(time.Minute)
	w.assertClean()
}
