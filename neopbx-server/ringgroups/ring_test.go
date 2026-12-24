package ringgroups

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// fourPeople adds a caller (1, 201) and three members (2 to 4, 202 to
// 204) with one device each that rings until answered.
func fourPeople(h *harness) (caller, m2, m3, m4 *fake.Phone) {
	caller = h.user("1", "201", fake.Behaviour{})[0]
	m2 = h.user("2", "202", fake.Behaviour{})[0]
	m3 = h.user("3", "203", fake.Behaviour{})[0]
	m4 = h.user("4", "204", fake.Behaviour{})[0]
	return
}

func TestRingAllRingsEveryMemberAndTheFirstAnswerWins(t *testing.T) {
	h := newHarness(t)
	caller, m2, m3, m4 := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support line", Strategy: StrategyRingAll, Members: members(2, 3, 4)})
	caller.Dial("600")
	h.advance(time.Second)
	if !m2.Ringing() || !m3.Ringing() || !m4.Ringing() {
		t.Fatalf("not every member rings: %v %v %v", m2.Ringing(), m3.Ringing(), m4.Ringing())
	}
	m3.Answer()
	h.advance(time.Second)
	if m2.Ringing() || m4.Ringing() {
		t.Fatal("the other members still ring after one answered")
	}
	if !caller.TalksTo(m3) {
		t.Fatalf("the caller does not talk to the member who answered; hears %s", caller.Hears())
	}
	caller.HangUp()
	h.advance(time.Second)
	rec := h.call("c1")
	if rec.Outcome != engine.OutcomeAnswered || rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "3" {
		t.Fatalf("outcome %s, answered by %+v", rec.Outcome, rec.AnsweredBy)
	}
	if rec.To.Name != "Support line" {
		t.Errorf("the record names the callee %q", rec.To.Name)
	}
	got := memberSegments(rec)
	want := []string{"3:answered", "2:answered_elsewhere", "4:answered_elsewhere"}
	if !slices.Equal(got, want) {
		t.Errorf("member segments %v, want %v", got, want)
	}
	if l := h.legOf(rec, "2a"); l.Result != engine.LegAnsweredElsewhere {
		t.Errorf("member 2's leg ended %s", l.Result)
	}
	h.assertClean()
}

// A caller who is up already when the group rings (a call the API made,
// or one a menu answered) hears the ringing tone inside the call. It stops
// when a member answers, or the caller hears it over the talk (#2491).
func TestTheRingingToneStopsWhenAMemberAnswersACallerWhoIsUp(t *testing.T) {
	h := newHarness(t)
	caller, m2, m3, _ := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support line", Strategy: StrategyRingAll, Members: members(2, 3)})
	if _, err := h.eng.MakeCall(context.Background(), engine.CallRequest{ExtensionID: "1", DeviceID: "1a", Number: "600"}); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	caller.Answer()
	h.advance(time.Second)
	if !m2.Ringing() || !m3.Ringing() || !h.ast.Did("ring c1-") {
		t.Fatalf("the group does not ring with the ringing tone to the caller: %v", h.ast.Actions())
	}
	m3.Answer()
	h.advance(time.Second)
	if !h.ast.Did("stop-ring c1-") || !caller.TalksTo(m3) {
		t.Fatalf("the ringing tone was not stopped at the answer (the caller hears %s)", caller.Hears())
	}
	caller.HangUp()
	h.advance(time.Second)
	h.assertClean()
}

func TestPrioritisedHuntRingsMembersInTheirOrder(t *testing.T) {
	h := newHarness(t)
	caller, m2, m3, m4 := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Hunt", Strategy: StrategyPrioritisedHunt, RingSeconds: 10, Members: members(3, 2, 4)})
	caller.Dial("600")
	h.advance(time.Second)
	if !m3.Ringing() || m2.Ringing() || m4.Ringing() {
		t.Fatalf("the first member of the list must ring alone: %v %v %v", m3.Ringing(), m2.Ringing(), m4.Ringing())
	}
	h.advance(10 * time.Second)
	if m3.Ringing() || !m2.Ringing() || m4.Ringing() {
		t.Fatalf("after the ring time the second member must ring alone: %v %v %v", m3.Ringing(), m2.Ringing(), m4.Ringing())
	}
	m2.Answer()
	h.advance(time.Second)
	if !caller.TalksTo(m2) {
		t.Fatal("the caller does not talk to the second member")
	}
	caller.HangUp()
	h.advance(time.Second)
	rec := h.call("c1")
	if got, want := memberSegments(rec), []string{"3:no_answer", "2:answered"}; !slices.Equal(got, want) {
		t.Errorf("member segments %v, want %v", got, want)
	}
	if h.ast.Phone("dev-4a").Calls() != 0 || len(h.ast.Phone("dev-4a").Dials()) != 0 {
		t.Error("the third member was rung")
	}
	h.assertClean()
}

func TestHuntStartsAtAMemberPickedAtRandomAndWrapsAround(t *testing.T) {
	h := newHarness(t, func(o *options) { o.intn = func(n int) int { return n - 1 } })
	caller, m2, m3, m4 := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Hunt", Strategy: StrategyHunt, RingSeconds: 5, Members: members(2, 3, 4)})
	caller.Dial("600")
	h.advance(time.Second)
	if !m4.Ringing() || m2.Ringing() || m3.Ringing() {
		t.Fatal("the hunt must start at the member the random pick named")
	}
	h.advance(5 * time.Second)
	if !m2.Ringing() {
		t.Fatal("after the last member the hunt must go on with the first")
	}
	h.advance(5 * time.Second)
	if !m3.Ringing() {
		t.Fatal("the hunt skipped a member")
	}
	h.advance(5 * time.Second)
	rec := h.call("c1")
	if rec.Outcome != engine.OutcomeNoAnswer {
		t.Fatalf("outcome %s", rec.Outcome)
	}
	if got, want := memberSegments(rec), []string{"4:no_answer", "2:no_answer", "3:no_answer"}; !slices.Equal(got, want) {
		t.Errorf("member segments %v, want %v", got, want)
	}
	h.assertClean()
}

func TestRingGroupLeavesOutMembersInACall(t *testing.T) {
	h := newHarness(t)
	caller, m2, m3, _ := fourPeople(h)
	other := h.user("5", "205", fake.Behaviour{})[0]
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, Members: members(2, 3)})
	other.Dial("202")
	h.advance(time.Second)
	m2.Answer()
	h.advance(time.Second)
	caller.Dial("600")
	h.advance(time.Second)
	if !m3.Ringing() {
		t.Fatal("the free member does not ring")
	}
	if m2.Calls() != 1 {
		t.Fatalf("the member in a call got a second call: %d calls", m2.Calls())
	}
	caller.HangUp()
	h.advance(time.Second)
	if got, want := memberSegments(h.call("c2")), []string{"2:in_call", "3:cancelled"}; !slices.Equal(got, want) {
		t.Errorf("member segments %v, want %v", got, want)
	}
	other.HangUp()
	h.assertClean()
}

type refusing map[string]bool

func (r refusing) TakesGroupCalls(id string) bool { return !r[id] }

func TestRingGroupLeavesOutMembersWhoseStatusRefusesGroupCalls(t *testing.T) {
	h := newHarness(t, func(o *options) { o.availability = refusing{"2": true} })
	caller, m2, m3, _ := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, Members: members(2, 3)})
	caller.Dial("600")
	h.advance(time.Second)
	if m2.Ringing() || !m3.Ringing() {
		t.Fatalf("member 2 refuses group calls and must not ring: %v %v", m2.Ringing(), m3.Ringing())
	}
	caller.HangUp()
	h.advance(time.Second)
	if got, want := memberSegments(h.call("c1")), []string{"2:status", "3:cancelled"}; !slices.Equal(got, want) {
		t.Errorf("member segments %v, want %v", got, want)
	}
	h.assertClean()
}

func TestUnansweredRingGroupCallGoesToTheNoAnswerDestination(t *testing.T) {
	h := newHarness(t)
	caller, m2, _, m4 := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, RingSeconds: 10, Members: members(2),
		NoAnswer: &calling.Destination{Kind: calling.KindExtension, ID: "4"}})
	caller.Dial("600")
	h.advance(5 * time.Second)
	if !m2.Ringing() || m4.Ringing() {
		t.Fatal("the member must ring first")
	}
	h.advance(5 * time.Second)
	if m2.Ringing() || !m4.Ringing() {
		t.Fatal("after the ring time the no-answer destination must ring, and only it")
	}
	m4.Answer()
	h.advance(time.Second)
	if !caller.TalksTo(m4) {
		t.Fatal("the caller does not talk to the no-answer destination")
	}
	caller.HangUp()
	h.advance(time.Second)
	rec := h.call("c1")
	if rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "4" {
		t.Fatalf("answered by %+v", rec.AnsweredBy)
	}
	var kinds []string
	for _, s := range rec.Segments {
		kinds = append(kinds, s.Kind+":"+s.Result)
	}
	if want := []string{"ring:no_answer", "ring_group_member:no_answer", "ring:answered", "talk:answered"}; !slices.Equal(kinds, want) {
		t.Errorf("segments %v, want %v", kinds, want)
	}
	h.assertClean()
}

func TestRingGroupWithoutAnyoneToRingGoesStraightToTheNoAnswerDestination(t *testing.T) {
	h := newHarness(t)
	caller, m2, _, m4 := fourPeople(h)
	m2.SetOnline(false)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyPrioritisedHunt, Members: members(2),
		NoAnswer: &calling.Destination{Kind: calling.KindExtension, ID: "4"}})
	caller.Dial("600")
	h.advance(time.Second)
	if !m4.Ringing() {
		t.Fatal("the no-answer destination does not ring")
	}
	if got, want := memberSegments(h.call("c1")), []string{"2:unavailable"}; !slices.Equal(got, want) {
		t.Errorf("member segments %v, want %v", got, want)
	}
	caller.HangUp()
	h.assertClean()
}

func TestRingGroupsThatSendCallsToEachOtherStop(t *testing.T) {
	h := newHarness(t)
	caller, _, _, _ := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "A", Strategy: StrategyRingAll, RingSeconds: 5, Members: members(2),
		NoAnswer: &calling.Destination{Kind: KindRingGroup, ID: "8"}})
	h.ringGroup(RingGroup{ID: 8, Number: "601", Name: "B", Strategy: StrategyRingAll, RingSeconds: 5, Members: members(3),
		NoAnswer: &calling.Destination{Kind: KindRingGroup, ID: "7"}})
	caller.Dial("600")
	h.advance(2 * time.Minute)
	rec := h.call("c1")
	if !rec.Ended() || rec.Outcome != engine.OutcomeNoAnswer {
		t.Fatalf("the call must end with no_answer, has %q ended %v", rec.Outcome, rec.Ended())
	}
	if n := len(memberSegments(rec)); n != maxDestinationHops {
		t.Errorf("%d members rang, want %d", n, maxDestinationHops)
	}
	h.assertClean()
}

func TestCallerHangingUpStopsTheRingGroup(t *testing.T) {
	h := newHarness(t)
	caller, m2, m3, _ := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, Members: members(2, 3)})
	caller.Dial("600")
	h.advance(time.Second)
	caller.HangUp()
	h.advance(time.Second)
	if m2.Ringing() || m3.Ringing() {
		t.Fatal("members still ring after the caller hung up")
	}
	if rec := h.call("c1"); rec.Outcome != engine.OutcomeCancelled {
		t.Fatalf("outcome %s", rec.Outcome)
	}
	h.assertClean()
}

func TestEveryMemberBusyEndsTheCallBusy(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "201", fake.Behaviour{})[0]
	h.user("2", "202", fake.Behaviour{Busy: true})
	h.user("3", "203", fake.Behaviour{Busy: true})
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, Members: members(2, 3)})
	caller.Dial("600")
	h.advance(time.Second)
	rec := h.call("c1")
	if rec.Outcome != engine.OutcomeBusy {
		t.Fatalf("outcome %s, want busy", rec.Outcome)
	}
	h.assertClean()
}

func TestRingGroupPublishesWhoRingsOnTheBus(t *testing.T) {
	h := newHarness(t)
	caller, _, m3, _ := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, Members: members(2, 3)})
	caller.Dial("600")
	h.advance(time.Second)
	m3.Answer()
	h.advance(time.Second)
	evs := h.events(EventRingGroupCall)
	var states []string
	ringing := ""
	for _, ev := range evs {
		if ev.Data["ring_group_id"] != "7" || ev.Data["call_id"] != "c1" {
			t.Fatalf("event %+v names another group or call", ev)
		}
		states = append(states, ev.Data["state"])
		if ev.Data["state"] == "ringing" && ev.Data["ringing"] != "" {
			ringing = ev.Data["ringing"]
		}
	}
	if !slices.Contains(states, "ringing") || states[len(states)-1] != "answered" {
		t.Fatalf("states %v", states)
	}
	if ringing != "2,3" {
		t.Errorf("ringing %q, want 2,3", ringing)
	}
	if evs[len(evs)-1].Data["answered_by"] != "3" {
		t.Errorf("answered_by %q", evs[len(evs)-1].Data["answered_by"])
	}
	caller.HangUp()
	h.assertClean()
}

func TestRingGroupThroughADID(t *testing.T) {
	h := newHarness(t, func(o *options) { o.routing = true })
	_, m2, _, _ := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, Members: members(2)})
	h.routing.DIDs["+493023125001"] = engine.DID{Number: "+493023125001", TrunkID: "1", DepartmentID: "d1",
		Destination: engine.Ref{Kind: KindRingGroup, ID: "7"}}
	h.ast.Phone("trk-1").CallIn("03023125001", asterisk.Party{Number: "03023125999"}, nil)
	h.advance(time.Second)
	if !m2.Ringing() {
		t.Fatal("a DID that points at the ring group must ring its member")
	}
	m2.Answer()
	h.advance(time.Second)
	if rec := h.call("c1"); rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "2" {
		t.Fatalf("answered by %+v", rec.AnsweredBy)
	}
	m2.HangUp()
	h.assertClean()
}

func TestTheOtherDevicesOfTheMemberWhoAnsweredStopRinging(t *testing.T) {
	for _, s := range []string{StrategyRingAll, StrategyPrioritisedHunt} {
		t.Run(s, func(t *testing.T) {
			h := newHarness(t)
			caller := h.user("1", "201", fake.Behaviour{})[0]
			devices := h.user("2", "202", fake.Behaviour{}, fake.Behaviour{})
			h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: s, Members: members(2)})
			caller.Dial("600")
			h.advance(time.Second)
			if !devices[0].Ringing() || !devices[1].Ringing() {
				t.Fatal("both devices of the member must ring")
			}
			devices[0].Answer()
			h.advance(time.Second)
			if devices[1].Ringing() {
				t.Fatal("the member's second device still rings after the first answered")
			}
			if !caller.TalksTo(devices[0]) {
				t.Fatal("the caller does not talk to the device that answered")
			}
			caller.HangUp()
			h.advance(time.Second)
			if l := h.legOf(h.call("c1"), "2b"); l.Result != engine.LegAnsweredElsewhere {
				t.Errorf("the second device's leg ended %s, want answered_elsewhere", l.Result)
			}
			h.assertClean()
		})
	}
}

func TestWokenMemberPicksUpRingGroupCallAndSettlesSegments(t *testing.T) {
	woken := map[string]bool{}
	h := newHarness(t, func(o *options) {
		o.tune = func(c *engine.Config) {
			c.Pickup.Code = "*20*"
			c.Wakeable = func(id string) bool {
				woken[id] = true
				return true
			}
		}
	})
	caller := h.user("1", "201", fake.Behaviour{})[0]
	m1 := h.user("2", "202", fake.Behaviour{})[0]
	m1.SetOnline(false)
	// An unconfigured device unknown to Asterisk must not be offered a wake.
	h.dir.AddDevice(engine.Device{ID: "2-unknown", ExtensionID: "2"})
	m2 := h.user("3", "203", fake.Behaviour{})[0]
	h.ringGroup(RingGroup{ID: 8, Number: "600", Name: "Support", Strategy: StrategyRingAll, Members: members(2, 3)})

	caller.Dial("600")
	h.settle()
	if woken["2-unknown"] {
		t.Fatal("offered a wake to a device Asterisk does not know")
	}
	if !m2.Ringing() {
		t.Fatal("online ring group member did not ring")
	}
	m1.SetOnline(true)
	m1.Dial("*20*202")
	h.settle()
	if !caller.TalksTo(m1) || m2.Ringing() {
		t.Fatal("woken member did not pick up the ring group call")
	}
	caller.HangUp()
	h.advance(time.Second)
	rec := h.call("c1")
	if l := h.legOf(rec, "3a"); l.Result != engine.LegAnsweredElsewhere {
		t.Fatalf("other member leg ended %s, want answered_elsewhere", l.Result)
	}
	foundAnswered := false
	for _, seg := range rec.Segments {
		if seg.Kind == segmentMember && seg.ExtensionID == "2" && seg.Result == resultAnswered {
			foundAnswered = true
		}
	}
	if !foundAnswered {
		t.Fatalf("picked-up member segment was not recorded as answered: %+v", rec.Segments)
	}
	h.assertClean()
}

func TestDecliningMemberClearsOnlyOwnWakeAndColleaguePickupPublishesAnswer(t *testing.T) {
	h := newHarness(t, func(o *options) {
		o.tune = func(c *engine.Config) {
			c.Pickup.Code = "*20*"
			c.Wakeable = func(id string) bool { return id == "2b" || id == "3b" }
		}
	})
	caller := h.user("1", "201", fake.Behaviour{})[0]
	m1 := h.user("2", "202", fake.Behaviour{}, fake.Behaviour{})
	m1[1].SetOnline(false)
	m2 := h.user("3", "203", fake.Behaviour{}, fake.Behaviour{})
	m2[1].SetOnline(false)
	colleague := h.user("4", "204", fake.Behaviour{})[0]
	h.ringGroup(RingGroup{ID: 9, Number: "601", Name: "Sales", Strategy: StrategyRingAll, Members: members(2, 3)})

	caller.Dial("601")
	h.settle()
	// Member 2 declines on their desk phone 2a: 2b's wake clears, while member 3's 3a and 3b keep ringing.
	m1[0].HangUp()
	h.settle()
	live, err := h.eng.Calls(context.Background())
	if err != nil || len(live) != 1 || len(live[0].WakeDevices) != 1 || live[0].WakeDevices[0] != "3b" ||
		len(live[0].DeclinedWake) != 1 || live[0].DeclinedWake[0] != "2b" || !m2[0].Ringing() {
		t.Fatalf("unexpected ring group wake state after member decline: %+v (%v)", live, err)
	}
	// Non-member colleague 204 picks up member 3's ringing call; the group publishes state=answered.
	colleague.Dial("*20*203")
	h.settle()
	if !caller.TalksTo(colleague) || m2[0].Ringing() {
		t.Fatal("colleague did not pick up the ring group call")
	}
	events := h.events(EventRingGroupCall)
	if len(events) == 0 || events[len(events)-1].Data["state"] != "answered" || events[len(events)-1].Data["answered_by"] != "4" {
		t.Fatalf("ring group did not publish answered event on colleague pickup: %+v", events)
	}
	caller.HangUp()
	h.advance(time.Second)
	h.assertClean()
}

// A member's registered phone app whose socket went silent may be frozen:
// it rings over SIP and is woken as well (#868).
func TestASilentMemberAppRingsAndIsWoken(t *testing.T) {
	silent := map[string]bool{"3a": true}
	h := newHarness(t, func(o *options) {
		o.tune = func(c *engine.Config) {
			c.Wakeable = func(id string) bool { return id == "2a" || id == "3a" }
			c.Silent = func(id string) bool { return silent[id] }
		}
	})
	caller := h.user("1", "201", fake.Behaviour{})[0]
	m1 := h.user("2", "202", fake.Behaviour{})[0]
	m2 := h.user("3", "203", fake.Behaviour{})[0]
	h.ringGroup(RingGroup{ID: 8, Number: "600", Name: "Support", Strategy: StrategyRingAll, Members: members(2, 3)})

	caller.Dial("600")
	h.settle()
	if !m1.Ringing() || !m2.Ringing() {
		t.Fatal("the members' phones do not ring")
	}
	live, err := h.eng.Calls(context.Background())
	if err != nil || len(live) != 1 || !slices.Equal(live[0].WakeDevices, []string{"3a"}) {
		t.Fatalf("only the silent app is woken: %+v (%v)", live, err)
	}
	caller.HangUp()
	h.settle()
}

// A member's forward key (a redirect, SIP 302) on a group call declines
// that member's part only: the others ring on, and the call is not sent
// to the number the phone named (#282).
func TestAMembersRedirectDeclinesOnlyTheirPart(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "201", fake.Behaviour{})[0]
	m2 := h.user("2", "202", fake.Behaviour{RespondAfter: time.Second, Redirect: "205"})[0]
	m3 := h.user("3", "203", fake.Behaviour{})[0]
	other := h.user("5", "205", fake.Behaviour{})[0]
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support line", Strategy: StrategyRingAll, Members: members(2, 3)})
	caller.Dial("600")
	h.advance(2 * time.Second)
	if m2.Ringing() || !m3.Ringing() || other.Ringing() {
		t.Fatalf("member 2 rings %v, member 3 %v, the redirect's target %v", m2.Ringing(), m3.Ringing(), other.Ringing())
	}
	m3.Answer()
	h.settle()
	if !caller.TalksTo(m3) {
		t.Fatal("the caller does not talk to member 3")
	}
	caller.HangUp()
	h.advance(time.Second)
	if l := h.legOf(h.call("c1"), "2a"); l.Result != engine.LegRejected {
		t.Errorf("member 2's leg ended %s, want rejected", l.Result)
	}
	h.assertClean()
}

// A member whose only device is a sleeping phone app and whose status has
// push off cannot be woken (#400): a hunt goes to the next member at once,
// and a group of nobody else to its no-answer destination.
func TestAMemberWhoseAppIsNotWokenIsPassedAtOnce(t *testing.T) {
	for _, strategy := range []string{StrategyHunt, StrategyRingAll} {
		t.Run(strategy, func(t *testing.T) {
			h := newHarness(t, func(o *options) {
				o.intn = func(int) int { return 0 }
				o.tune = func(c *engine.Config) {
					c.Wakeable = func(id string) bool { return id == "2a" }
					c.PushOff = func(id string) bool { return id == "2" }
				}
			})
			caller := h.user("1", "201", fake.Behaviour{})[0]
			h.user("2", "202", fake.Behaviour{})[0].SetOnline(false)
			next := h.user("3", "203", fake.Behaviour{})[0]
			h.ringGroup(RingGroup{ID: 8, Number: "600", Name: "Support", Strategy: strategy, RingSeconds: 20, Members: members(2, 3)})
			h.ringGroup(RingGroup{ID: 9, Number: "601", Name: "Alone", Strategy: strategy, RingSeconds: 20, Members: members(2),
				NoAnswer: &calling.Destination{Kind: calling.KindExtension, ID: "3"}})
			for _, number := range []string{"600", "601"} {
				caller.Dial(number)
				h.settle()
				if !next.Ringing() {
					t.Errorf("%s: the caller waits for a member nobody wakes", number)
				}
				caller.HangUp()
				h.settle()
			}
			h.assertClean()
		})
	}
}

// A member whose status refuses group calls rings for a call that may be
// the emergency service calling back, and for no other: not before the
// emergency call, not for a colleague within the hour, not an hour later.
func TestAnEmergencyCallBackRingsAMemberWhoseStatusRefusesGroupCalls(t *testing.T) {
	for _, strategy := range []string{StrategyRingAll, StrategyPrioritisedHunt} {
		t.Run(strategy, func(t *testing.T) {
			h := newHarness(t, func(o *options) { o.routing, o.availability = true, refusing{"2": true} })
			caller, m2, m3, m4 := fourPeople(h)
			h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: strategy, Members: members(2, 3)})
			h.routing.DIDs["+493023125001"] = engine.DID{Number: "+493023125001", TrunkID: "1", DepartmentID: "1",
				Destination: engine.Ref{Kind: KindRingGroup, ID: "7"}}
			carrier := h.ast.Phone("trk-1")
			callIn := func(want bool, when string) {
				t.Helper()
				carrier.CallIn("03023125001", asterisk.Party{Number: "03023125999"}, nil)
				h.settle()
				if m2.Ringing() != want {
					t.Errorf("%s: member 2 rings %v, want %v", when, m2.Ringing(), want)
				}
				carrier.HangUp()
				h.settle()
				if m2.Ringing() || m3.Ringing() {
					t.Fatalf("%s: a member rings after the caller hung up", when)
				}
			}
			callIn(false, "before any emergency call")
			m4.Dial("112")
			h.advance(5 * time.Second)
			m4.HangUp()
			h.advance(10 * time.Minute)
			callIn(true, "the call-back")
			caller.Dial("600")
			h.settle()
			if m2.Ringing() {
				t.Error("a colleague's call rings member 2")
			}
			caller.HangUp()
			h.advance(51 * time.Minute)
			callIn(false, "61 minutes later")
			h.assertClean()
		})
	}
}

// A possible call back to a group rings the person who made the emergency call
// as a member at the extension they have now too: once, though that one is a
// member as well, and also while the member of the old one is in a call (#2858).
func TestAnEmergencyCallBackToAGroupRingsAPersonWhoMoved(t *testing.T) {
	h := newHarness(t, func(o *options) {
		o.routing = true
		o.tune = func(c *engine.Config) {
			c.HasNow = func(id string, _ time.Time) []string { return map[string][]string{"2": {"4"}}[id] }
		}
	})
	caller, m2, m3, m4 := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, Members: members(2, 4)})
	h.ringGroup(RingGroup{ID: 8, Number: "601", Name: "Desk", Strategy: StrategyRingAll, Members: members(2)})
	for did, id := range map[string]string{"+493023125001": "7", "+493023125002": "8"} {
		h.routing.DIDs[did] = engine.DID{Number: did, TrunkID: "1", DepartmentID: "1", Destination: engine.Ref{Kind: KindRingGroup, ID: id}}
	}
	carrier := h.ast.Phone("trk-1")
	m2.Dial("112")
	h.advance(5 * time.Second)
	m2.HangUp()
	h.advance(time.Minute)
	carrier.CallIn("03023125001", asterisk.Party{Number: "03023125999"}, nil)
	h.settle()
	if !m2.Ringing() || !m4.Ringing() || m4.Calls() != 1 {
		t.Fatalf("old extension rings %v, new one %v with %d calls", m2.Ringing(), m4.Ringing(), m4.Calls())
	}
	carrier.HangUp()
	h.settle()
	caller.Dial("202")
	h.settle()
	m2.Answer()
	h.advance(time.Second)
	carrier.CallIn("03023125002", asterisk.Party{Number: "03023125999"}, nil)
	h.settle()
	if m2.Ringing() || !m4.Ringing() || m3.Ringing() {
		t.Errorf("while the old extension talks: it rings %v, the new one %v", m2.Ringing(), m4.Ringing())
	}
	carrier.HangUp()
	caller.HangUp()
	h.settle()
	h.assertClean()
}

// A member's phone whose registration Asterisk has not checked yet rings with
// the group (#3064).
func TestARingGroupRingsAPhoneAsteriskHasNotChecked(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "201", fake.Behaviour{})[0]
	member := h.user("2", "202", fake.Behaviour{Unqualified: true})[0]
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, Members: members(2)})
	caller.Dial("600")
	h.settle()
	if !member.Ringing() {
		t.Error("the member's phone does not ring")
	}
	caller.HangUp()
	h.assertClean()
}
