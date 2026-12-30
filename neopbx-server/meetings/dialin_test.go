package meetings

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/meetingsfence"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The engine with dial-in on the fake Asterisk: a trunk brings calls to
// +49 30 23125100, which points at dial-in of the meeting's department;
// LiveKit SIP is a phone at 127.0.0.1:5070 that answers at once.

var dialTones = map[string]float64{PromptWelcome: 1100, PromptNumber: 1200, PromptUnknown: 1300, PromptPasscode: 1400,
	PromptWrongCode: 1500, PromptWaiting: 1600, PromptJoining: 1700, PromptRefused: 1800, PromptGoodbye: 1900, PromptNotStarted: 2000, PromptRecorded: 2100}

type dialHarness struct {
	*world
	t     *testing.T
	clk   *clock.Manual
	ast   *fake.Fake
	eng   *engine.Engine
	trunk *fake.Phone
	sfu   *fake.Phone
	bob   *fake.Phone
	dept  int64
	ids   int
	// restart crashes the server and starts the next one.
	restart func()
}

func newDialHarness(t *testing.T, opts ...func(*engine.Config, *engine.Routing)) *dialHarness {
	t.Helper()
	w := newWorld(t)
	h := &dialHarness{world: w, t: t}
	h.dept = w.department("Sales")
	h.clk = clock.NewManual(w.now)
	h.ast = fake.New(h.clk, fake.Options{MediaLength: 2 * time.Second})
	dir := engine.NewMemoryDirectory()
	dir.AddExtension(engine.Extension{ID: "bob", Number: "202", Name: "Bob", DepartmentID: fmt.Sprint(h.dept)})
	dir.AddDevice(engine.Device{ID: "b1", ExtensionID: "bob"})
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	routing := &engine.Routing{Plan: plan,
		Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true, Outbound: true,
			InboundFormat: numbering.FormatE164, InboundSource: "request_uri"}},
		DIDs: map[string]engine.DID{"+493023125100": {Number: "+493023125100", TrunkID: "1", DepartmentID: fmt.Sprint(h.dept),
			Destination: engine.Ref{Kind: Kind, ID: fmt.Sprint(h.dept)}}},
	}
	d := &DialIn{Service: w.svc, Speaker: ivr.ToneSpeaker{Dir: "/t", Tones: dialTones}, DigitTimeout: 3 * time.Second, InputTimeout: 8 * time.Second}
	dests := engine.NewDestinations(30 * time.Second)
	dests.Register(Kind, d)
	cfg := engine.Config{Companions: d.Companions, Asterisk: h.ast, Directory: dir, Journal: engine.NewMemoryJournal(), Clock: h.clk,
		Routing: engine.StaticRouting{R: routing}, Destinations: dests,
		Logger: slog.New(slog.NewTextHandler(logWriter{t}, &slog.HandlerOptions{Level: slog.LevelWarn})),
		NewID:  func() string { h.ids++; return fmt.Sprintf("c%d", h.ids) }}
	for _, o := range opts {
		o(&cfg, routing)
	}
	h.eng, err = engine.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	d.Engine = func() *engine.Engine { return h.eng }
	w.svc.SetDialer(d, func(context.Context, int64) (string, error) { return "bob", nil })
	run := func() (stop func()) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		eng := h.eng
		go func() { _ = eng.Run(ctx); close(done) }()
		return func() { cancel(); <-done }
	}
	stop := run()
	t.Cleanup(func() { stop() })
	h.restart = func() {
		t.Helper()
		stop()
		d.mu.Lock()
		d.rooms = nil
		d.mu.Unlock()
		if h.eng, err = engine.New(cfg); err != nil {
			t.Fatal(err)
		}
		stop = run()
		h.ast.Disconnect()
		h.ast.Reconnect()
		h.settle()
		h.advance(5 * time.Second)
	}
	h.trunk = h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	h.sfu = h.ast.AddPhone("127.0.0.1:5070", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Millisecond})
	h.bob = h.ast.AddPhone("dev-b1", asterisk.Party{Name: "Bob", Number: "202"}, fake.Behaviour{})
	return h
}

type logWriter struct{ t *testing.T }

func (w logWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

func (h *dialHarness) settle() {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.eng.Sync(ctx); err != nil {
		h.t.Fatal(err)
	}
}

func (h *dialHarness) advance(d time.Duration) {
	h.t.Helper()
	target := h.clk.Now().Add(d)
	for {
		h.settle()
		next, ok := h.clk.Next()
		if !ok || next.After(target) {
			break
		}
		h.clk.Set(next)
	}
	h.clk.Set(target)
	h.settle()
}

// until waits for a condition that work outside the engine's loop (the
// store) brings about, with a generous deadline.
func (h *dialHarness) until(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting: %s; actions %v", what, h.ast.Actions())
		}
		h.settle()
		time.Sleep(5 * time.Millisecond)
	}
}

// played reports whether a prompt's tone played.
func (h *dialHarness) played(prompt string) bool {
	tone := fmt.Sprintf("/t/%d", int(dialTones[prompt]))
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "play ") && strings.Contains(a, tone) {
			return true
		}
	}
	return false
}

func (h *dialHarness) call() {
	h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125017"}, nil)
	h.until("the number prompt", func() bool { return h.played(PromptNumber) })
}

func TestACallerEntersNumberAndPasscodeAndIsBridgedIntoTheRoom(t *testing.T) {
	h := newDialHarness(t)
	anna := h.person("anna", h.dept, "user")
	m := h.instant(anna, Input{Passcode: str("4711")})
	h.call()
	h.trunk.SendDTMF(m.Number + "#")
	h.until("the passcode prompt", func() bool { return h.played(PromptPasscode) })
	h.trunk.SendDTMF("4711#")
	h.until("the joining notice", func() bool { return h.played(PromptJoining) })
	if len(h.sfu.Dials()) != 0 {
		t.Fatal("the room was dialled before the notice ended")
	}
	h.until("the dial to the room", func() bool { h.advance(time.Second); return len(h.sfu.Dials()) == 1 })
	dial := h.sfu.Dials()[0]
	if !strings.HasPrefix(dial.Number, "meet-sfu/sip:"+RoomName(m.id, 1)) {
		t.Fatalf("dialled %q", dial.Number)
	}
	ps, _ := Participants(h.ctx, h.db, m)
	if len(ps) != 1 || ps[0].Via != ViaPhone || ps[0].State != StateAdmitted || ps[0].PhoneNumber != "+493023125017" {
		t.Fatalf("participants %+v", ps)
	}
	if dial.Variables["PJSIP_HEADER(add,"+SIPHeaderParticipant+")"] != ps[0].ID {
		t.Fatalf("the room leg does not carry the participant: %v", dial.Variables)
	}
	h.advance(time.Second)
	// Heard as soon as the store has said that nothing records the meeting
	h.until("the caller and the room hear each other", func() bool { return h.trunk.TalksTo(h.sfu) })
	if !h.world.sfu.HasRoom(RoomName(m.id, 1)) {
		t.Fatal("the room was not opened")
	}
	h.trunk.HangUp()
	h.settle()
	if h.sfu.Calls() != 0 {
		t.Error("the room leg stayed after the caller hung up")
	}
}

func TestAWrongPasscodeThreeTimesEndsTheCall(t *testing.T) {
	h := newDialHarness(t)
	anna := h.person("anna", h.dept, "user")
	m := h.instant(anna, Input{Passcode: str("4711")})
	h.call()
	h.trunk.SendDTMF(m.Number + "#")
	h.until("the passcode prompt", func() bool { return h.played(PromptPasscode) })
	for i := 0; i < 3; i++ {
		h.trunk.SendDTMF("1234#")
		h.settle()
	}
	h.until("the goodbye", func() bool { return h.played(PromptGoodbye) })
	h.advance(5 * time.Second)
	if h.trunk.Calls() != 0 || len(h.sfu.Dials()) != 0 {
		t.Fatalf("calls %d, room dials %d", h.trunk.Calls(), len(h.sfu.Dials()))
	}
	if !h.played(PromptWrongCode) {
		t.Error("no notice of the wrong passcode")
	}
}

// A dial-in number that listens for fax machines (every new number does,
// decision P104): the goodbye says why the call ends, and the caller hears
// no "nobody is available" after it.
func TestTheGoodbyeOfAListeningDialInNumberIsTheLastThingTheCallerHears(t *testing.T) {
	h := newDialHarness(t, func(c *engine.Config, r *engine.Routing) {
		c.Announcements = engine.AnnouncementsFunc(func(c *engine.Call, prompt string) []string { return []string{"sound:" + prompt} })
		did := r.DIDs["+493023125100"]
		did.FaxDetect = engine.Ref{Kind: engine.DestinationFax, ID: "box"}
		r.DIDs["+493023125100"] = did
	})
	anna := h.person("anna", h.dept, "user")
	m := h.instant(anna, Input{Passcode: str("4711")})
	h.call()
	h.trunk.SendDTMF(m.Number + "#")
	h.until("the passcode prompt", func() bool { return h.played(PromptPasscode) })
	for i := 0; i < 3; i++ {
		h.trunk.SendDTMF("1234#")
		h.settle()
	}
	h.until("the goodbye", func() bool { return h.played(PromptGoodbye) })
	h.advance(10 * time.Second)
	if h.trunk.Calls() != 0 {
		t.Fatal("the call did not end after the goodbye")
	}
	for _, a := range h.ast.Actions() {
		if strings.Contains(a, "sound:"+engine.PromptTryLater) || strings.Contains(a, "tone:congestion") {
			t.Fatalf("the caller heard more after the goodbye: %v", h.ast.Actions())
		}
	}
}

func TestAnUnknownNumberIsAskedAgainAndAnotherCompanysMeetingIsNotFound(t *testing.T) {
	h := newDialHarness(t)
	other := h.department("Other company")
	olaf := h.person("olaf", other, "user")
	theirs := h.instant(olaf, Input{})
	h.call()
	h.trunk.SendDTMF(theirs.Number + "#")
	h.until("the unknown number notice", func() bool { return h.played(PromptUnknown) })
	if len(h.sfu.Dials()) != 0 {
		t.Fatal("the caller reached a meeting of another department")
	}
}

// A meeting number that cannot be looked up for a moment is asked for again
// and does not count as a wrong one.
func TestTheNumberIsAskedAgainWhileTheDatabaseFails(t *testing.T) {
	h := newDialHarness(t)
	m := h.instant(h.person("anna", h.dept, "user"), Input{Passcode: str("4711")})
	asked := func() (n int) {
		for _, a := range h.ast.Actions() {
			if strings.HasPrefix(a, "play ") && strings.Contains(a, fmt.Sprintf("/t/%d", int(dialTones[PromptNumber]))) {
				n++
			}
		}
		return n
	}
	rename := func(from, to string) {
		if _, err := h.db.Exec(h.ctx, "ALTER TABLE "+from+" RENAME TO "+to); err != nil {
			t.Fatal(err)
		}
	}
	h.call()
	rename("meetings", "meetings_away")
	for range 3 {
		before := asked()
		h.trunk.SendDTMF(m.Number + "#")
		h.until("the number prompt again", func() bool { return asked() > before || h.played(PromptGoodbye) })
	}
	rename("meetings_away", "meetings")
	if h.played(PromptUnknown) || h.played(PromptGoodbye) {
		t.Fatal("the failed look-ups counted as wrong numbers")
	}
	h.trunk.SendDTMF(m.Number + "#")
	h.until("the passcode prompt", func() bool { return h.played(PromptPasscode) })
}

func TestACallerWaitsInTheLobbyUntilAdmitted(t *testing.T) {
	h := newDialHarness(t)
	anna := h.person("anna", h.dept, "user")
	m := h.instant(anna, Input{Lobby: yes()})
	h.call()
	h.trunk.SendDTMF(m.Number + "#")
	h.until("the waiting notice", func() bool { return h.played(PromptWaiting) })
	if len(h.sfu.Dials()) != 0 {
		t.Fatal("a waiting caller reached the room")
	}
	ps, _ := Participants(h.ctx, h.db, m)
	m, _ = Get(h.ctx, h.db, m.id)
	if _, err := h.svc.ActOnParticipant(h.ctx, m, actor(anna), 0, ps[0].id, ActionAdmit); err != nil {
		t.Fatal(err)
	}
	h.until("the dial after admission", func() bool { h.advance(time.Second); return len(h.sfu.Dials()) == 1 })
}

// A database that cannot be read for a moment does not turn a waiting
// caller away.
func TestACallerWaitsOnInTheLobbyWhileTheDatabaseFails(t *testing.T) {
	h := newDialHarness(t)
	anna := h.person("anna", h.dept, "user")
	m := h.instant(anna, Input{Lobby: yes()})
	notices := func() (n int) {
		for _, a := range h.ast.Actions() {
			if strings.HasPrefix(a, "play ") && strings.Contains(a, fmt.Sprintf("/t/%d", int(dialTones[PromptWaiting]))) {
				n++
			}
		}
		return n
	}
	h.call()
	h.trunk.SendDTMF(m.Number + "#")
	h.until("the waiting notice", func() bool { return notices() == 1 })
	rename := func(from, to string) {
		if _, err := h.db.Exec(h.ctx, "ALTER TABLE "+from+" RENAME TO "+to); err != nil {
			t.Fatal(err)
		}
	}
	rename("meeting_participants", "participants_away")
	h.until("a look at the lobby", func() bool { h.advance(time.Second); return notices() > 1 || h.played(PromptRefused) })
	rename("participants_away", "meeting_participants")
	if h.played(PromptRefused) {
		t.Fatal("the caller was turned away")
	}
	ps, _ := Participants(h.ctx, h.db, m)
	m, _ = Get(h.ctx, h.db, m.id)
	if _, err := h.svc.ActOnParticipant(h.ctx, m, actor(anna), 0, ps[0].id, ActionAdmit); err != nil {
		t.Fatal(err)
	}
	h.until("the dial after admission", func() bool { h.advance(time.Second); return len(h.sfu.Dials()) == 1 })
}

// A caller who hangs up before the room answered never joins it, so no event
// of the SFU says they are gone.
func TestACallerWhoHangsUpBeforeTheRoomAnswersHasLeft(t *testing.T) {
	left := func(h *dialHarness, m *Meeting) func() bool {
		return func() bool {
			ps, _ := Participants(h.ctx, h.db, m)
			return len(ps) == 1 && ps[0].State == StateLeft
		}
	}
	t.Run("while the room rings", func(t *testing.T) {
		h := newDialHarness(t)
		h.sfu.SetBehaviour(fake.Behaviour{})
		m := h.instant(h.person("anna", h.dept, "user"), Input{})
		h.call()
		h.trunk.SendDTMF(m.Number + "#")
		h.until("the dial to the room", func() bool { h.advance(time.Second); return h.sfu.Ringing() })
		h.trunk.HangUp()
		h.until("the caller has left", left(h, m))
	})
	t.Run("while they are added", func(t *testing.T) {
		h := newDialHarness(t)
		m := h.instant(h.person("anna", h.dept, "user"), Input{Passcode: str("4711")})
		h.call()
		h.trunk.SendDTMF(m.Number + "#")
		h.until("the passcode prompt", func() bool { return h.played(PromptPasscode) })
		h.svc.admit.Lock()
		h.trunk.SendDTMF("4711#")
		h.settle()
		h.trunk.HangUp()
		h.settle()
		h.svc.admit.Unlock()
		h.until("the caller has left", left(h, m))
	})
}

func TestDialOutCallsWithTheOrganisersRulesAndBridgesTheRoom(t *testing.T) {
	h := newDialHarness(t)
	anna := h.person("anna", h.dept, "user")
	m := h.instant(anna, Input{})
	if _, err := h.svc.DialOut(h.ctx, m, actor(anna), anna.AccountID, "112"); err != ErrDialOutRefused {
		t.Fatalf("an emergency number from a meeting: %v", err)
	}
	p, err := h.svc.DialOut(h.ctx, m, actor(anna), anna.AccountID, "202")
	if err != nil {
		t.Fatal(err)
	}
	h.until("the room leg", func() bool { return len(h.sfu.Dials()) == 1 })
	h.advance(time.Second)
	if !h.bob.Ringing() {
		t.Fatalf("bob does not ring; actions %v", h.ast.Actions())
	}
	h.bob.Answer()
	// Muted until it is known whether the meeting is recorded
	h.until("the room hears bob", func() bool { return h.sfu.TalksTo(h.bob) })
	if p.Via != ViaPhone || h.audit("meeting.dialled_out") != 1 || h.audit("meeting.dial_out_failed") != 0 {
		t.Error("the dial-out was not recorded")
	}
}

// An invitee joins by their own phone (#939): only their own extension
// rings, the answer waits in the lobby like a browser join, and someone
// neither invited nor allowed to see the meeting gets nothing.
func TestAnInviteeJoinsByTheirOwnPhoneThroughTheLobby(t *testing.T) {
	h := newDialHarness(t)
	anna := h.person("anna", h.dept, "user")
	other := h.department("Support")
	ben := h.person("ben", other, "user")
	carl := h.person("carl", other, "user")
	start := httpx.TimeOf(h.now.Add(time.Hour))
	end := httpx.TimeOf(h.now.Add(2 * time.Hour))
	inv := []InviteeInput{{Email: "ben@fernhill.example", Role: RoleParticipant}}
	m, err := h.svc.Create(h.ctx, anna, actor(anna), Input{Kind: str(KindScheduled), Title: str("Review"), StartsAt: &start, EndsAt: &end,
		Invitees: &inv, Lobby: yes(), TimeZone: str("Europe/Berlin")})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.svc.RingOwnPhone(h.ctx, carl, m.id, actor(carl), "carl"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("someone not invited: %v", err)
	}
	if h.bob.Ringing() || len(h.bob.Dials()) != 0 {
		t.Fatal("a refused join rang a phone")
	}
	if err := h.svc.RingOwnPhone(h.ctx, ben, m.id, actor(ben), "ben"); err != nil {
		t.Fatal(err)
	}
	h.until("ben's own phone rings", func() bool { return h.bob.Ringing() })
	h.bob.Answer()
	h.until("the waiting notice", func() bool { return h.played(PromptWaiting) })
	if h.played(PromptNumber) || h.played(PromptPasscode) {
		t.Error("the person whose phone the meeting called was asked for the number or the passcode")
	}
	if len(h.sfu.Dials()) != 0 {
		t.Fatal("a waiting invitee reached the room")
	}
	ps, _ := Participants(h.ctx, h.db, m)
	if len(ps) != 1 || ps[0].State != StateWaiting || ps[0].Name != "Ben Test" || ps[0].Via != ViaPhone {
		t.Fatalf("participant %+v", ps)
	}
	if h.audit("meeting.joined_by_phone") != 1 {
		t.Error("the join by phone was not recorded")
	}
	m, _ = Get(h.ctx, h.db, m.id)
	if _, err := h.svc.ActOnParticipant(h.ctx, m, actor(anna), 0, ps[0].id, ActionAdmit); err != nil {
		t.Fatal(err)
	}
	h.until("the room after admission", func() bool { h.advance(time.Second); return len(h.sfu.Dials()) == 1 })
}

func TestTheOrganiserJoinsByPhoneAtOnceAndALockedMeetingRefusesAnInvitee(t *testing.T) {
	h := newDialHarness(t)
	anna := h.person("anna", h.dept, "user")
	ben := h.person("ben", h.department("Support"), "user")
	start := httpx.TimeOf(h.now.Add(time.Hour))
	end := httpx.TimeOf(h.now.Add(2 * time.Hour))
	inv := []InviteeInput{{Email: "ben@fernhill.example", Role: RoleParticipant}}
	m, err := h.svc.Create(h.ctx, anna, actor(anna), Input{Kind: str(KindScheduled), Title: str("Review"), StartsAt: &start, EndsAt: &end,
		Invitees: &inv, Lobby: yes(), Locked: yes(), TimeZone: str("Europe/Berlin")})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.svc.RingOwnPhone(h.ctx, ben, m.id, actor(ben), "ben"); !errors.Is(err, ErrLocked) {
		t.Fatalf("an invitee of a locked meeting: %v", err)
	}
	if err := h.svc.RingOwnPhone(h.ctx, anna, m.id, actor(anna), "anna"); err != nil {
		t.Fatal(err)
	}
	h.until("anna's own phone rings", func() bool { return h.bob.Ringing() })
	h.bob.Answer()
	h.until("the room", func() bool { h.advance(time.Second); return len(h.sfu.Dials()) == 1 })
	if h.played(PromptWaiting) {
		t.Error("the organiser waited in the lobby")
	}
}

func scheduled(t *testing.T, h *dialHarness, organiser Viewer, in Input) *Meeting {
	t.Helper()
	start := httpx.TimeOf(h.now.Add(time.Hour))
	end := httpx.TimeOf(h.now.Add(2 * time.Hour))
	in.Kind, in.Title, in.StartsAt, in.EndsAt, in.TimeZone = str(KindScheduled), str("Review"), &start, &end, str("Europe/Berlin")
	m, err := h.svc.Create(h.ctx, organiser, actor(organiser), in)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func problemCode(err error) string {
	if p, ok := AsProblem(err); ok {
		return p.Code
	}
	return ""
}

// A join by phone asks what the browser asks: someone who may only see a
// meeting types its passcode on the phone.
func TestAJoinByPhoneAsksWhatTheBrowserAsks(t *testing.T) {
	h := newDialHarness(t)
	anna := h.person("anna", h.dept, "user")
	carl := h.person("carl", h.dept, "user")
	m := scheduled(t, h, anna, Input{Passcode: str("482915")})
	if err := h.svc.RingOwnPhone(h.ctx, carl, m.id, actor(carl), "carl"); err != nil {
		t.Fatal(err)
	}
	h.until("carl's own phone rings", func() bool { return h.bob.Ringing() })
	h.bob.Answer()
	h.until("the passcode prompt", func() bool { return h.played(PromptPasscode) })
	h.advance(2 * time.Second)
	if len(h.sfu.Dials()) != 0 {
		t.Fatal("the room was reached without the passcode")
	}
	h.bob.SendDTMF("111111#")
	h.until("the wrong code notice", func() bool { return h.played(PromptWrongCode) })
	if len(h.sfu.Dials()) != 0 {
		t.Fatal("a wrong passcode reached the room")
	}
	h.bob.SendDTMF("482915#")
	h.until("the room with the passcode", func() bool { h.advance(time.Second); return len(h.sfu.Dials()) == 1 })
}

// The lock and the invitation count when the phone answers, not only when
// it starts ringing.
func TestAJoinByPhoneIsCheckedAgainWhenThePhoneAnswers(t *testing.T) {
	for _, change := range []string{"locked", "uninvited"} {
		t.Run(change, func(t *testing.T) {
			h := newDialHarness(t)
			anna := h.person("anna", h.dept, "user")
			ben := h.person("ben", h.department("Support"), "user")
			inv := []InviteeInput{{Email: "ben@fernhill.example", Role: RoleParticipant}}
			m := scheduled(t, h, anna, Input{Invitees: &inv})
			if err := h.svc.RingOwnPhone(h.ctx, ben, m.id, actor(ben), "ben"); err != nil {
				t.Fatal(err)
			}
			h.until("ben's own phone rings", func() bool { return h.bob.Ringing() })
			in := Input{Locked: yes()}
			if change == "uninvited" {
				in = Input{Invitees: &[]InviteeInput{}}
			}
			if _, err := h.svc.Update(h.ctx, anna, actor(anna), m.id, in); err != nil {
				t.Fatal(err)
			}
			h.bob.Answer()
			h.until("the refusal", func() bool { return h.played(PromptRefused) })
			h.advance(2 * time.Second)
			if len(h.sfu.Dials()) != 0 {
				t.Fatal("the phone reached the room")
			}
			if ps, _ := Participants(h.ctx, h.db, m); len(ps) != 0 {
				t.Fatalf("participants %+v", ps)
			}
		})
	}
}

// One ring at a time per person and meeting, and none while they are in it
// by phone; nothing is audited when no phone rang.
func TestAJoinByPhoneRingsOnceAndAuditsOnlyWhatRang(t *testing.T) {
	h := newDialHarness(t)
	anna := h.person("anna", h.dept, "user")
	m := scheduled(t, h, anna, Input{})
	h.bob.SetOnline(false)
	h.settle()
	if err := h.svc.RingOwnPhone(h.ctx, anna, m.id, actor(anna), "anna"); problemCode(err) != "meeting_no_phone_online" {
		t.Fatalf("no phone online: %v", err)
	}
	if n := h.audit("meeting.joined_by_phone"); n != 0 {
		t.Fatalf("audited %d joins that rang nothing", n)
	}
	h.bob.SetOnline(true)
	h.settle()
	if err := h.svc.RingOwnPhone(h.ctx, anna, m.id, actor(anna), "anna"); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.RingOwnPhone(h.ctx, anna, m.id, actor(anna), "anna"); problemCode(err) != "meeting_phone_join_busy" {
		t.Fatalf("a second ring while the first rings: %v", err)
	}
	h.until("anna's own phone rings", func() bool { return h.bob.Ringing() })
	h.bob.Answer()
	h.until("the room", func() bool { h.advance(time.Second); return len(h.sfu.Dials()) == 1 })
	if err := h.svc.RingOwnPhone(h.ctx, anna, m.id, actor(anna), "anna"); problemCode(err) != "meeting_phone_join_busy" {
		t.Fatalf("a ring while in the meeting by phone: %v", err)
	}
	if n := h.audit("meeting.joined_by_phone"); n != 1 {
		t.Fatalf("audited %d joins, want 1", n)
	}
}

// Dial-in is offered only while LiveKit SIP takes a connection and LiveKit
// answers for SIP over the bus (#2257): the state says which is down, and
// a caller hears that meetings are unavailable meanwhile.
func TestDialInIsOfferedOnlyWhileLiveKitSIPAndTheBusAnswer(t *testing.T) {
	w := newWorld(t)
	state := func() string {
		w.now = w.now.Add(11 * time.Second) // past the kept answer
		return w.svc.DialInState(w.ctx)
	}
	if got := state(); got != DialInOK {
		t.Fatalf("with both up: %s", got)
	}
	// The Docker install's fence (#2407): without its mark LiveKit SIP's
	// RTP ports are not kept to this machine
	mark := filepath.Join(t.TempDir(), "ready")
	w.svc.settings.FenceMark = mark
	w.svc.settings.SIPRTPStart, w.svc.settings.SIPRTPEnd = 51000, 51199
	if got := state(); got != DialInFenceDown {
		t.Errorf("without the fence's mark: %s", got)
	}
	for _, c := range []struct {
		name, ports string
		age         time.Duration
		want        string
	}{
		{"for other ports", "52000-52199", 0, DialInFenceDown},
		{"half a minute old", "51000-51199", meetingsfence.MarkMaxAge + time.Second, DialInFenceDown},
		{"fresh, for its ports", "51000-51199", 0, DialInOK},
	} {
		if err := os.WriteFile(mark, []byte("neopbx_meetings_neopbx\niifname != \"lo\" udp dport "+c.ports+" drop\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-c.age)
		if err := os.Chtimes(mark, at, at); err != nil {
			t.Fatal(err)
		}
		if got := state(); got != c.want {
			t.Errorf("with a mark %s: %s", c.name, got)
		}
	}
	w.sfu.SetBusDown(true)
	if got := state(); got != DialInBusUnreachable {
		t.Errorf("with the bus down: %s", got)
	}
	w.sfu.SetBusDown(false)
	if got := state(); got != DialInOK {
		t.Errorf("with the bus back: %s", got)
	}
	w.now = w.now.Add(-5 * time.Second)
	w.sfu.SetBusDown(true)
	if got := w.svc.DialInState(w.ctx); got != DialInOK {
		t.Errorf("the answer is kept for ten seconds: %s", got)
	}
	w.sfu.SetBusDown(false)
	w.sfu.SetSIPDown()
	w.now = w.now.Add(5 * time.Second)
	if got := state(); got != DialInSIPUnreachable {
		t.Errorf("with LiveKit SIP down: %s", got)
	}
	st, err := w.svc.Status(w.ctx, access.Scope{All: true})
	if err != nil || st.DialInState != DialInSIPUnreachable || !st.DialIn {
		t.Errorf("the status: %+v %v", st, err)
	}
}

// With LiveKit SIP down, a caller to the dial-in number hears that meetings
// are unavailable and is not asked for a number (#2257).
func TestACallerHearsDialInIsUnavailableWhileLiveKitSIPIsDown(t *testing.T) {
	h := newDialHarness(t)
	h.world.sfu.SetSIPDown()
	h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125017"}, nil)
	h.until("the unavailable notice", func() bool { return h.played(PromptNotStarted) })
	if h.played(PromptNumber) {
		t.Fatal("the caller was asked for a meeting number")
	}
}

// failingDialer accepts every number and then cannot start the call.
type failingDialer struct{ Dialer }

func (failingDialer) CheckDialOut(context.Context, string, string) error { return nil }
func (failingDialer) DialOut(context.Context, string, string, *Meeting, *Participant) (string, error) {
	return "", errors.New("no channel")
}

// A dial-out the dialler cannot start is recorded as failed next to the
// attempt, and the phone participant leaves (#1605).
func TestAFailedDialOutIsAuditedAsFailed(t *testing.T) {
	h := newDialHarness(t)
	anna := h.person("anna", h.dept, "user")
	m := h.instant(anna, Input{})
	h.svc.SetDialer(failingDialer{}, func(context.Context, int64) (string, error) { return "bob", nil })
	if _, err := h.svc.DialOut(h.ctx, m, actor(anna), anna.AccountID, "202"); err != ErrDialOutRefused {
		t.Fatalf("a dial-out the dialler refused: %v", err)
	}
	if h.audit("meeting.dialled_out") != 1 || h.audit("meeting.dial_out_failed") != 1 {
		t.Fatalf("audit: %d attempts, %d failed; want one of each", h.audit("meeting.dialled_out"), h.audit("meeting.dial_out_failed"))
	}
	ps, _ := Participants(h.ctx, h.db, m)
	if len(ps) != 1 || ps[0].State != StateLeft {
		t.Fatalf("participants after a failed dial-out: %+v", ps)
	}
}

// A help line is not called into a meeting, however it is dialled: of the
// server's country or of one a phone of the organiser stands in. Nothing
// keeps its number.
func TestAHelpLineIsNotCalledIntoAMeeting(t *testing.T) {
	h := newDialHarness(t, func(c *engine.Config, r *engine.Routing) {
		c.Directory.(*engine.MemoryDirectory).AddDevice(engine.Device{ID: "b2", ExtensionID: "bob", AtSite: true, Country: "FR"})
		r.Outbound = []engine.OutboundRule{{ID: "1", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"1"}}, {ID: "2", TrunkIDs: []string{"1"}}}
	})
	anna := h.person("anna", h.dept, "user")
	m := h.instant(anna, Input{})
	for _, number := range []string{"116123", "+49116123", "0049116123", "9116123", "08001110111", "3919", "+333919", "15"} {
		if _, err := h.svc.DialOut(h.ctx, m, actor(anna), anna.AccountID, number); err != ErrDialOutRefused {
			t.Errorf("%s: %v", number, err)
		}
	}
	h.settle()
	if ps, _ := Participants(h.ctx, h.db, m); len(ps) != 0 || h.audit("meeting.dialled_out")+h.audit("meeting.dial_out_failed") != 0 {
		t.Errorf("%d participants, %d audit entries", len(ps), h.audit("meeting.dialled_out")+h.audit("meeting.dial_out_failed"))
	}
	if len(h.sfu.Dials())+len(h.trunk.Dials()) != 0 {
		t.Error("something was dialled")
	}
	if _, err := h.svc.DialOut(h.ctx, m, actor(anna), anna.AccountID, "+493023125990"); err != nil {
		t.Errorf("an ordinary number: %v", err)
	}
}
