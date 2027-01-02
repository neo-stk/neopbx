package ringgroups

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
	"github.com/neo-stk/neopbx/neopbx-server/events"
)

// Member 2's phone app sleeps; the push wakes it, and the member presses
// Answer 2 s before the group's 30 s end. Whatever the group does at no
// answer (its no-answer destination, giving up, the next member of a
// hunt) waits while the app connects: nothing else rings, the members'
// records stay open, and the live board never says no_answer. When the app
// answers, member 2's record says answered; when it does not, the group
// goes on once the app's own ring time is over (#1075).
func TestAWokenMemberThatPressedAnswerHoldsTheGroupsNoAnswer(t *testing.T) {
	cases := []struct {
		name     string
		strategy string
		noAnswer bool
	}{
		{"ring all with a no-answer destination", StrategyRingAll, true},
		{"ring all without one", StrategyRingAll, false},
		{"hunt", StrategyHunt, false},
	}
	for _, tc := range cases {
		for _, answers := range []bool{true, false} {
			name := tc.name + ", the app answers"
			if !answers {
				name = tc.name + ", the app does not answer"
			}
			t.Run(name, func(t *testing.T) {
				h := newHarness(t, func(o *options) {
					o.intn = func(int) int { return 0 }
					o.tune = func(c *engine.Config) { c.Wakeable = func(id string) bool { return id == "2-app" } }
				})
				caller, m2, m3, m4 := fourPeople(h)
				h.dir.AddDevice(engine.Device{ID: "2-app", ExtensionID: "2"})
				app := h.ast.AddPhone(engine.EndpointPrefix+"2-app", asterisk.Party{Name: "Person 202", Number: "202"}, fake.Behaviour{})
				app.SetOnline(false)
				g := RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: tc.strategy, RingSeconds: 30, Members: members(2, 3)}
				if tc.noAnswer {
					g.NoAnswer = &calling.Destination{Kind: calling.KindExtension, ID: "4"}
				}
				h.ringGroup(g)

				caller.Dial("600")
				h.settle()
				if !m2.Ringing() {
					t.Fatal("member 2 does not ring")
				}
				h.advance(28 * time.Second)
				app.SetOnline(true)
				if _, err := h.eng.AnswerPending(context.Background(), engine.AnswerPendingRequest{CallID: "c1", ExtensionID: "2", DeviceID: "2-app"}); err != nil {
					t.Fatalf("AnswerPending: %v", err)
				}
				h.settle()
				h.advance(5 * time.Second)
				if !app.Ringing() || m4.Ringing() || (tc.strategy == StrategyHunt && m3.Ringing()) {
					t.Fatalf("33 s: the app rings %v, member 3 %v, extension 4 %v", app.Ringing(), m3.Ringing(), m4.Ringing())
				}
				if live, _ := h.eng.Calls(context.Background()); len(live) != 1 || live[0].State != engine.CallRinging {
					t.Fatalf("33 s: live calls %+v", live)
				}
				if s := states(h.events(EventRingGroupCall)); slices.Contains(s, "no_answer") {
					t.Fatalf("33 s: the live board was told %v", s)
				}

				if answers {
					if !app.Answer() {
						t.Fatal("the app could not answer")
					}
					h.settle()
					if !caller.TalksTo(app) || m2.Ringing() || m3.Ringing() || m4.Ringing() {
						t.Fatalf("the caller talks to the app %v; m2 %v m3 %v m4 ring %v", caller.TalksTo(app), m2.Ringing(), m3.Ringing(), m4.Ringing())
					}
					caller.HangUp()
					h.settle()
					rec := h.call("c1")
					if got := memberSegments(rec); !slices.Contains(got, "2:answered") || slices.Contains(got, "2:no_answer") {
						t.Errorf("member segments %v", got)
					}
					if rec.Outcome != engine.OutcomeAnswered || rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "2" {
						t.Errorf("record %+v", rec)
					}
					s := states(h.events(EventRingGroupCall))
					if slices.Contains(s, "no_answer") || s[len(s)-1] != "answered" {
						t.Errorf("the live board was told %v", s)
					}
					h.assertClean()
					return
				}

				// The app's own 30 s end 58 s into the call.
				h.advance(24 * time.Second)
				if !app.Ringing() || m4.Ringing() {
					t.Fatalf("57 s: the app rings %v, extension 4 %v", app.Ringing(), m4.Ringing())
				}
				h.advance(time.Second)
				if app.Ringing() {
					t.Fatal("58 s: the app still rings")
				}
				switch {
				case tc.noAnswer:
					if !m4.Ringing() {
						t.Fatal("58 s: the no-answer destination does not ring")
					}
					caller.HangUp()
				case tc.strategy == StrategyHunt:
					if !m3.Ringing() {
						t.Fatal("58 s: the hunt's next member does not ring")
					}
					caller.HangUp()
				default:
					if caller.Calls() != 0 {
						t.Fatal("58 s: the call goes on")
					}
					if rec := h.call("c1"); rec.Outcome != engine.OutcomeNoAnswer {
						t.Errorf("outcome %q", rec.Outcome)
					}
				}
				h.settle()
				if got := memberSegments(h.call("c1")); !slices.Contains(got, "2:no_answer") || slices.Contains(got, "2:answered") {
					t.Errorf("member segments %v", got)
				}
				h.assertClean()
			})
		}
	}
}

func states(evs []events.Event) []string {
	var out []string
	for _, e := range evs {
		out = append(out, e.Data["state"])
	}
	return out
}

// Member 2 declines on the woken app's call screen while the group waits
// for it past the ring time. The wait ends with the decline: the group
// goes on at once, here to its no-answer destination, instead of ringing
// on with nothing left that could answer.
func TestADeclineOnTheWokenAppEndsTheGroupsWait(t *testing.T) {
	h := newHarness(t, func(o *options) {
		o.tune = func(c *engine.Config) { c.Wakeable = func(id string) bool { return id == "2-app" } }
	})
	caller, m2, _, m4 := fourPeople(h)
	h.dir.AddDevice(engine.Device{ID: "2-app", ExtensionID: "2"})
	app := h.ast.AddPhone(engine.EndpointPrefix+"2-app", asterisk.Party{Name: "Person 202", Number: "202"}, fake.Behaviour{})
	app.SetOnline(false)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, RingSeconds: 30, Members: members(2),
		NoAnswer: &calling.Destination{Kind: calling.KindExtension, ID: "4"}})

	caller.Dial("600")
	h.settle()
	if !m2.Ringing() {
		t.Fatal("member 2 does not ring")
	}
	h.advance(28 * time.Second)
	app.SetOnline(true)
	if _, err := h.eng.AnswerPending(context.Background(), engine.AnswerPendingRequest{CallID: "c1", ExtensionID: "2", DeviceID: "2-app"}); err != nil {
		t.Fatalf("AnswerPending: %v", err)
	}
	h.settle()
	h.advance(5 * time.Second)
	if !app.Ringing() || m4.Ringing() {
		t.Fatalf("33 s: the app rings %v, extension 4 %v", app.Ringing(), m4.Ringing())
	}
	if err := h.eng.DeclineWakeOn(context.Background(), "c1", "2-app"); err != nil {
		t.Fatalf("DeclineWakeOn: %v", err)
	}
	h.advance(time.Second)
	if app.Ringing() || !m4.Ringing() {
		t.Fatalf("after the decline: the app rings %v, extension 4 %v", app.Ringing(), m4.Ringing())
	}
	caller.HangUp()
	h.settle()
	h.assertClean()
}

// memberPC gives member 2 a computer that is not rung and not woken: the
// member takes the call there with "answer here" from that client, which
// AnswerPending allows while a device of the member rings.
func memberPC(h *harness) *fake.Phone {
	h.dir.AddDevice(engine.Device{ID: "2-pc", ExtensionID: "2"})
	pc := h.ast.AddPhone(engine.EndpointPrefix+"2-pc", asterisk.Party{Name: "Person 202", Number: "202"}, fake.Behaviour{})
	pc.SetOnline(false)
	return pc
}

// givesUpAt makes a desk phone stop ringing by itself with no answer (480
// after its own ring limit) at d.
func givesUpAt(d time.Duration) fake.Behaviour {
	return fake.Behaviour{FailCause: asterisk.CauseNoAnswer, RespondAfter: d}
}

func answerHere(t *testing.T, h *harness, pc *fake.Phone) {
	t.Helper()
	pc.SetOnline(true)
	if _, err := h.eng.AnswerPending(context.Background(), engine.AnswerPendingRequest{CallID: "c1", ExtensionID: "2", DeviceID: "2-pc"}); err != nil {
		t.Fatalf("AnswerPending: %v", err)
	}
	h.settle()
}

// Member 2 takes the call on a computer while the desk phone rings; the
// desk phone then gives up by itself before the group's 30 s. The member's
// record stays open while the computer connects, and says answered once
// it answers (#1161: the hold in memberDone).
func TestAMemberWhoseDevicesStoppedWaitsForTheAnswerElsewhere(t *testing.T) {
	h := newHarness(t)
	caller, m2, _, _ := fourPeople(h)
	m2.SetBehaviour(givesUpAt(29 * time.Second))
	pc := memberPC(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, RingSeconds: 30, Members: members(2)})

	caller.Dial("600")
	h.advance(27 * time.Second)
	answerHere(t, h, pc)
	h.advance(6 * time.Second)
	if !pc.Ringing() || caller.Calls() != 1 {
		t.Fatalf("33 s: the computer rings %v, the caller has %d calls", pc.Ringing(), caller.Calls())
	}
	if s := states(h.events(EventRingGroupCall)); slices.Contains(s, "no_answer") {
		t.Fatalf("33 s: the live board was told %v", s)
	}
	if !pc.Answer() {
		t.Fatal("the computer could not answer")
	}
	h.settle()
	if !caller.TalksTo(pc) {
		t.Fatal("the caller does not talk to the computer")
	}
	caller.HangUp()
	h.settle()
	if got := memberSegments(h.call("c1")); !slices.Equal(got, []string{"2:answered"}) {
		t.Errorf("member segments %v, want [2:answered]", got)
	}
	h.assertClean()
}

// Ring all with members 2 and 3. Member 2 takes the call on a computer;
// both desk phones give up by themselves before the group's 30 s, member
// 3's last. With no device of any member ringing, the group's no answer
// waits for the computer: the no-answer destination does not ring, member
// 2's record stays open, and the call is the computer's once it answers
// (#1161: the hold in noAnswer).
func TestTheGroupsNoAnswerWaitsWhenEveryDeskPhoneGaveUp(t *testing.T) {
	h := newHarness(t)
	caller, m2, m3, m4 := fourPeople(h)
	m2.SetBehaviour(givesUpAt(28 * time.Second))
	m3.SetBehaviour(givesUpAt(29 * time.Second))
	pc := memberPC(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, RingSeconds: 30, Members: members(2, 3),
		NoAnswer: &calling.Destination{Kind: calling.KindExtension, ID: "4"}})

	caller.Dial("600")
	h.advance(27 * time.Second)
	answerHere(t, h, pc)
	h.advance(6 * time.Second)
	if !pc.Ringing() || m4.Ringing() {
		t.Fatalf("33 s: the computer rings %v, extension 4 %v", pc.Ringing(), m4.Ringing())
	}
	if s := states(h.events(EventRingGroupCall)); slices.Contains(s, "no_answer") {
		t.Fatalf("33 s: the live board was told %v", s)
	}
	if !pc.Answer() {
		t.Fatal("the computer could not answer")
	}
	h.settle()
	if !caller.TalksTo(pc) || m4.Ringing() {
		t.Fatal("the caller does not talk to the computer")
	}
	caller.HangUp()
	h.settle()
	if got := memberSegments(h.call("c1")); !slices.Contains(got, "2:answered") || slices.Contains(got, "2:no_answer") || !slices.Contains(got, "3:no_answer") {
		t.Errorf("member segments %v", got)
	}
	h.assertClean()
}

// A hunt rings member 2, who takes the call on a computer; member 2's desk
// phone gives up by itself, then the member's 30 s end, and the computer
// never answers. Once its own ring time is over the hunt goes on to member
// 3, and the member timer that waited since 30 s, now stale, does not stop
// member 3 again (#1161: the hunt's step guard).
func TestAHeldHuntTimerDoesNotStopTheNextMember(t *testing.T) {
	h := newHarness(t, func(o *options) { o.intn = func(int) int { return 0 } })
	caller, m2, m3, _ := fourPeople(h)
	m2.SetBehaviour(givesUpAt(28 * time.Second))
	pc := memberPC(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyHunt, RingSeconds: 30, Members: members(2, 3)})

	caller.Dial("600")
	h.advance(27 * time.Second)
	answerHere(t, h, pc)
	h.advance(6 * time.Second)
	if !pc.Ringing() || m3.Ringing() {
		t.Fatalf("33 s: the computer rings %v, member 3 %v", pc.Ringing(), m3.Ringing())
	}
	// The computer's own 30 s end 57 s into the call: member 3's turn.
	h.advance(25 * time.Second)
	if pc.Ringing() || !m3.Ringing() {
		t.Fatalf("58 s: the computer rings %v, member 3 %v", pc.Ringing(), m3.Ringing())
	}
	h.advance(20 * time.Second)
	if !m3.Ringing() || caller.Calls() != 1 {
		t.Fatalf("78 s: member 3 rings %v, the caller has %d calls", m3.Ringing(), caller.Calls())
	}
	if !m3.Answer() {
		t.Fatal("member 3 could not answer")
	}
	h.settle()
	if !caller.TalksTo(m3) {
		t.Fatal("the caller does not talk to member 3")
	}
	caller.HangUp()
	h.settle()
	if got := memberSegments(h.call("c1")); !slices.Equal(got, []string{"2:no_answer", "3:answered"}) {
		t.Errorf("member segments %v", got)
	}
	h.assertClean()
}
