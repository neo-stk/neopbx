package ringgroups

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// autoAnswering is a phone that answers by itself at once, as a phone
// that honours the auto-answer headers does.
var autoAnswering = fake.Behaviour{AnswerAfter: 100 * time.Millisecond}

func (h *harness) channelOf(callID, device string) asterisk.ChannelID {
	return h.legOf(h.call(callID), device).Channel
}

func (h *harness) variable(ch asterisk.ChannelID, name string) string {
	v, err := h.ast.Variable(context.Background(), ch, name)
	if err != nil {
		return ""
	}
	return v
}

func TestPagePutsEveryDeviceIntoOneBridgeListenOnly(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "201", fake.Behaviour{})[0]
	paged := append(h.user("2", "202", autoAnswering, autoAnswering), h.user("3", "203", autoAnswering)...)
	h.pagingGroup(PagingGroup{ID: 5, DepartmentID: 1, Number: "650", Name: "Warehouse", Members: members(2, 3)})
	caller.Dial("650")
	h.advance(time.Second)
	callerCh := h.call("c1").Legs[0].Channel
	bridge := h.ast.BridgeOf(callerCh)
	if bridge == "" {
		t.Fatal("the caller is in no bridge")
	}
	if st, _ := h.ast.ChannelState(callerCh); st != asterisk.StateUp {
		t.Fatalf("the caller is not answered: %s", st)
	}
	if h.ast.Muted(callerCh) != "" {
		t.Fatal("the caller is muted; the page must carry their voice")
	}
	for _, dev := range []string{"2a", "2b", "3a"} {
		ch := h.channelOf("c1", dev)
		if h.ast.BridgeOf(ch) != bridge {
			t.Errorf("device %s is not in the page's bridge", dev)
		}
		if h.ast.Muted(ch) != asterisk.DirectionIn {
			t.Errorf("device %s is not listen-only: muted %q", dev, h.ast.Muted(ch))
		}
	}
	rec := h.call("c1")
	if rec.AnsweredAt.IsZero() || rec.To.Name != "Warehouse" {
		t.Fatalf("answered at %v, callee %q", rec.AnsweredAt, rec.To.Name)
	}
	// What the caller presses stays out of the page: a paged door station
	// would open on its code (#1197)
	caller.SendDTMF("7391")
	h.advance(time.Second)
	for i, p := range paged {
		if got := p.ReceivedDTMF(); got != "" {
			t.Errorf("paged device %d heard the caller's keys %q", i, got)
		}
	}
	caller.HangUp()
	h.advance(time.Second)
	rec = h.call("c1")
	if rec.Outcome != engine.OutcomeAnswered || rec.EndedBy != engine.EndedByCaller {
		t.Fatalf("outcome %s ended by %s", rec.Outcome, rec.EndedBy)
	}
	// The journal names the paging group (#317)
	var page *engine.Segment
	for i := range rec.Segments {
		if rec.Segments[i].Kind == segmentPage {
			page = &rec.Segments[i]
		}
	}
	if page == nil || page.Target != (engine.Ref{Kind: KindPagingGroup, ID: "5"}) {
		t.Fatalf("the page's segment %+v does not name paging group 5", page)
	}
	h.assertClean()
}

// A caller who is up already when the page dials (a call the API made)
// hears the ringing tone inside the call. It stops when the page starts,
// or it plays over the page (#2588).
func TestTheRingingToneStopsWhenThePageStartsForACallerWhoIsUp(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "201", fake.Behaviour{})[0]
	h.user("2", "202", fake.Behaviour{AnswerAfter: 2 * time.Second})
	h.pagingGroup(PagingGroup{ID: 5, DepartmentID: 1, Number: "650", Name: "Warehouse", Members: members(2)})
	if _, err := h.eng.MakeCall(context.Background(), engine.CallRequest{ExtensionID: "1", DeviceID: "1a", Number: "650"}); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	caller.Answer()
	h.advance(500 * time.Millisecond)
	if !h.ast.Did("ring c1-") || h.ast.Did("stop-ring c1-") {
		t.Fatalf("the caller does not hear the ringing tone while the page dials: %v", h.ast.Actions())
	}
	h.advance(3 * time.Second)
	if h.call("c1").AnsweredAt.IsZero() {
		t.Fatal("the page did not start")
	}
	if !h.ast.Did("stop-ring c1-") {
		t.Fatalf("the ringing tone was not stopped when the page started: %v", h.ast.Actions())
	}
	caller.HangUp()
	h.advance(time.Second)
	h.assertClean()
}

// A page to one phone keeps that room away from the caller too: in a
// native bridge of two Asterisk would pass the paged phone's audio on, so
// the page's bridge sends its audio through Asterisk's core (#142).
func TestAPageToOnePhoneDoesNotCarryItsRoomBack(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "201", fake.Behaviour{})[0]
	paged := h.user("2", "202", autoAnswering)[0]
	h.pagingGroup(PagingGroup{ID: 5, DepartmentID: 1, Number: "650", Name: "Warehouse", Members: members(2)})
	caller.Dial("650")
	h.advance(time.Second)
	if ch := h.channelOf("c1", "2a"); h.ast.Muted(ch) != asterisk.DirectionIn {
		t.Errorf("the paged phone is not listen-only: muted %q", h.ast.Muted(ch))
	}
	if got := caller.Hears(); got != "silence" {
		t.Errorf("the caller hears %s, want silence", got)
	}
	if got := paged.Hears(); got == "silence" {
		t.Error("the paged phone does not hear the caller")
	}
	caller.HangUp()
	h.advance(time.Second)
	h.assertClean()
}

func TestPageSendsEachVendorsAutoAnswerHeaders(t *testing.T) {
	h := newHarness(t, func(o *options) {
		o.vendorOf = func(dev string) string {
			if dev == "2a" {
				return "snom"
			}
			return ""
		}
	})
	caller := h.user("1", "201", fake.Behaviour{})[0]
	h.user("2", "202", fake.Behaviour{})
	h.user("3", "203", fake.Behaviour{})
	h.pagingGroup(PagingGroup{ID: 5, DepartmentID: 1, Number: "650", Name: "Warehouse", Members: members(2, 3)})
	caller.Dial("650")
	h.advance(time.Second)
	snom := h.channelOf("c1", "2a")
	if got := h.variable(snom, "PJSIP_HEADER(add,Alert-Info)"); got != VendorFor("snom").Headers["Alert-Info"] {
		t.Errorf("the Snom phone got Alert-Info %q", got)
	}
	if got := h.variable(snom, "PJSIP_HEADER(add,Call-Info)"); got != "" {
		t.Errorf("the Snom phone got a Call-Info it does not document: %q", got)
	}
	other := h.channelOf("c1", "3a")
	if got := h.variable(other, "PJSIP_HEADER(add,Call-Info)"); got != VendorFor("generic").Headers["Call-Info"] || got == "" {
		t.Errorf("the other phone got Call-Info %q", got)
	}
	caller.HangUp()
	h.assertClean()
}

func TestPageLeavesOutDevicesInACallUnlessTheGroupIncludesThem(t *testing.T) {
	for _, include := range []bool{false, true} {
		t.Run(map[bool]string{false: "busy left out", true: "busy included"}[include], func(t *testing.T) {
			h := newHarness(t)
			caller := h.user("1", "201", fake.Behaviour{})[0]
			busy := h.user("2", "202", fake.Behaviour{})[0]
			h.user("3", "203", autoAnswering)
			other := h.user("4", "204", fake.Behaviour{})[0]
			h.pagingGroup(PagingGroup{ID: 5, DepartmentID: 1, Number: "650", Name: "Floor", Members: members(2, 3), IncludeBusy: include})
			other.Dial("202")
			h.advance(time.Second)
			busy.Answer()
			h.advance(time.Second)
			caller.Dial("650")
			h.advance(time.Second)
			if got, want := busy.Calls(), map[bool]int{false: 1, true: 2}[include]; got != want {
				t.Fatalf("the device in a call has %d calls, want %d", got, want)
			}
			caller.HangUp()
			other.HangUp()
			h.assertClean()
		})
	}
}

func TestPageNeverReachesAMemberInAnEmergencyCall(t *testing.T) {
	h := newHarness(t, func(o *options) { o.routing = true })
	caller := h.user("1", "201", fake.Behaviour{})[0]
	h.user("2", "202", fake.Behaviour{}, autoAnswering)
	h.user("3", "203", autoAnswering)
	h.pagingGroup(PagingGroup{ID: 5, DepartmentID: 1, Number: "650", Name: "Floor", Members: members(2, 3), IncludeBusy: true})
	h.ast.Phone("dev-2a").Dial("112")
	h.advance(2 * time.Second)
	if rec := h.call("c1"); !rec.Emergency || rec.AnsweredAt.IsZero() {
		t.Fatalf("the emergency call is not up: %+v", rec)
	}
	caller.Dial("650")
	h.advance(time.Second)
	for _, l := range h.call("c2").Legs {
		if l.ExtensionID == "2" {
			t.Fatalf("the page reached a device of the member in an emergency call: %+v", l)
		}
	}
	if h.ast.Phone("dev-2b").Calls() != 0 {
		t.Fatal("the member's other device was paged during the emergency call")
	}
	if h.ast.Phone("dev-3a").Calls() != 1 {
		t.Fatal("the other member was not paged")
	}
	caller.HangUp()
	h.ast.Phone("dev-2a").HangUp()
	h.assertClean()
}

func TestPageRefusesCallersWhoMayNotPage(t *testing.T) {
	cases := []struct {
		name    string
		senders string
		list    []Member
		dept    string
		allowed bool
	}{
		{"department, same department", SendersDepartment, nil, "9", true},
		{"department, other department", SendersDepartment, nil, "1", false},
		{"listed, caller listed", SendersListed, members(1), "1", true},
		{"listed, caller not listed", SendersListed, members(3), "1", false},
		{"everyone", SendersEveryone, nil, "1", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			caller := h.userIn(tc.dept, "1", "201", fake.Behaviour{})[0]
			member := h.user("2", "202", autoAnswering)[0]
			h.pagingGroup(PagingGroup{ID: 5, DepartmentID: 9, Number: "650", Name: "Floor", Members: members(2), Senders: tc.senders, SenderList: tc.list})
			caller.Dial("650")
			h.advance(time.Second)
			if got := member.Calls() == 1; got != tc.allowed {
				t.Fatalf("paged %v, want %v", got, tc.allowed)
			}
			if !tc.allowed {
				if rec := h.call("c1"); rec.Outcome != engine.OutcomeBarred {
					t.Fatalf("outcome %s, want barred", rec.Outcome)
				}
			}
			caller.HangUp()
			h.assertClean()
		})
	}
}

func TestPageEndsWhenEveryPagedDeviceHungUpOrAtItsLongestTime(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "201", fake.Behaviour{})[0]
	m2 := h.user("2", "202", autoAnswering)[0]
	h.pagingGroup(PagingGroup{ID: 5, DepartmentID: 1, Number: "650", Name: "Floor", Members: members(2), MaxSeconds: 60})
	caller.Dial("650")
	h.advance(time.Second)
	m2.HangUp()
	h.advance(time.Second)
	if rec := h.call("c1"); rec.Outcome != engine.OutcomeAnswered || rec.EndedBy != engine.EndedByCallee {
		t.Fatalf("outcome %s ended by %s", rec.Outcome, rec.EndedBy)
	}
	caller.Dial("650")
	h.advance(59 * time.Second)
	if h.call("c2").Ended() {
		t.Fatal("the page ended before its longest time")
	}
	h.advance(2 * time.Second)
	if rec := h.call("c2"); rec.Outcome != engine.OutcomeAnswered || rec.EndedBy != engine.EndedBySystem {
		t.Fatalf("outcome %s ended by %s", rec.Outcome, rec.EndedBy)
	}
	h.assertClean()
}

func TestPagedDevicesThatDoNotAnswerByThemselvesAreDropped(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "201", fake.Behaviour{})[0]
	h.user("2", "202", autoAnswering)
	ringing := h.user("3", "203", fake.Behaviour{})[0]
	h.pagingGroup(PagingGroup{ID: 5, DepartmentID: 1, Number: "650", Name: "Floor", Members: members(2, 3)})
	caller.Dial("650")
	h.advance(16 * time.Second)
	if ringing.Ringing() {
		t.Fatal("a phone that did not answer by itself still rings")
	}
	if h.call("c1").Ended() {
		t.Fatal("the page ended with a device still in it")
	}
	if l := h.legOf(h.call("c1"), "3a"); l.Result != engine.LegNoAnswer {
		t.Errorf("the ringing phone's leg ended %s", l.Result)
	}
	caller.HangUp()
	h.assertClean()
}

func TestIntercomCodeCallsTheExtensionWithAutoAnswerAndTalksBothWays(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "201", fake.Behaviour{})[0]
	target := h.user("2", "202", autoAnswering)[0]
	caller.Dial("*90202")
	h.advance(50 * time.Millisecond)
	if got := h.variable(h.channelOf("c1", "2a"), "PJSIP_HEADER(add,Call-Info)"); got == "" {
		t.Fatal("the intercom call carries no auto-answer header")
	}
	h.advance(time.Second)
	if !caller.TalksTo(target) {
		t.Fatal("intercom must talk both ways")
	}
	rec := h.call("c1")
	if rec.To.Name != "Person 202" || rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "2" {
		t.Fatalf("callee %q answered by %+v", rec.To.Name, rec.AnsweredBy)
	}
	caller.HangUp()
	h.assertClean()
}

func TestIntercomFollowsTheScope(t *testing.T) {
	cases := []struct {
		scope, dept string
		allowed     bool
	}{
		{IntercomDepartment, "1", true},
		{IntercomDepartment, "2", false},
		{IntercomEveryone, "2", true},
		{IntercomOff, "1", false},
	}
	for _, tc := range cases {
		t.Run(tc.scope+" "+tc.dept, func(t *testing.T) {
			h := newHarness(t)
			h.src.Settings = IntercomSettings{Code: "*7", Scope: tc.scope}
			caller := h.userIn(tc.dept, "1", "201", fake.Behaviour{})[0]
			target := h.user("2", "202", fake.Behaviour{})[0]
			caller.Dial("*7202")
			h.advance(time.Second)
			if target.Ringing() != tc.allowed {
				t.Fatalf("reached %v, want %v", target.Ringing(), tc.allowed)
			}
			caller.HangUp()
			h.assertClean()
		})
	}
}

func TestIntercomToAnExtensionInAnEmergencyCallIsBusy(t *testing.T) {
	h := newHarness(t, func(o *options) { o.routing = true })
	caller := h.user("1", "201", fake.Behaviour{})[0]
	h.user("2", "202", fake.Behaviour{}, autoAnswering)
	h.ast.Phone("dev-2a").Dial("112")
	h.advance(2 * time.Second)
	caller.Dial("*90202")
	h.advance(time.Second)
	if h.ast.Phone("dev-2b").Calls() != 0 {
		t.Fatal("intercom reached a person in an emergency call")
	}
	if rec := h.call("c2"); rec.Outcome != engine.OutcomeBusy {
		t.Fatalf("outcome %s, want busy", rec.Outcome)
	}
	h.ast.Phone("dev-2a").HangUp()
	h.assertClean()
}

func TestIntercomCodeAndAPagingGroupsNumberPages(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "201", fake.Behaviour{})[0]
	m2 := h.user("2", "202", autoAnswering)[0]
	h.pagingGroup(PagingGroup{ID: 5, DepartmentID: 1, Number: "650", Name: "Floor", Members: members(2)})
	caller.Dial("*90650")
	h.advance(time.Second)
	if m2.Calls() != 1 || h.ast.Muted(h.channelOf("c1", "2a")) != asterisk.DirectionIn {
		t.Fatal("the code and the paging group's number must page it")
	}
	caller.HangUp()
	h.assertClean()
}

func TestNumberAfterTheIntercomCodeThatIsNoExtensionIsLeftToTheDirectory(t *testing.T) {
	h := newHarness(t)
	caller := h.user("1", "201", fake.Behaviour{})[0]
	m2 := h.user("2", "202", fake.Behaviour{})[0]
	// Another part's code that starts with the intercom code's digits.
	h.ringGroup(RingGroup{ID: 7, Number: "*9055", Name: "Other code", Strategy: StrategyRingAll, Members: members(2)})
	caller.Dial("*9055")
	h.advance(time.Second)
	if !m2.Ringing() {
		t.Fatal("a number the intercom code does not resolve must reach what the directory says")
	}
	if got := h.variable(h.channelOf("c1", "2a"), "PJSIP_HEADER(add,Call-Info)"); got != "" {
		t.Fatalf("the call carries the auto-answer header %q", got)
	}
	caller.HangUp()
	h.assertClean()
}

// An installation from before #395 keeps intercom on *9 next to the
// voicemail menu's *97: the engine tells them apart as before, *9 and an
// extension's number call it over intercom and *97 opens the menu.
func TestTheOldIntercomCodeAndTheVoicemailMenuBothStillWork(t *testing.T) {
	var menu int
	codes := engine.NewDialCodes(engine.StaticDialCodes{{Code: "*97", Feature: "voicemail.menu"}})
	codes.Handle("voicemail.menu", false, func(c *engine.Call, fc engine.FeatureCall) engine.Application {
		menu++
		c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
		return nil
	})
	h := newHarness(t, func(o *options) { o.tune = func(c *engine.Config) { c.DialCodes = codes } })
	h.src.Settings.Code = "*9"
	caller := h.user("1", "201", fake.Behaviour{})[0]
	target := h.user("2", "202", autoAnswering)[0]
	caller.Dial("*9202")
	h.advance(time.Second)
	if !caller.TalksTo(target) || h.call("c1").AnsweredBy == nil {
		t.Fatalf("*9202 is no intercom call: %+v", h.call("c1"))
	}
	caller.HangUp()
	h.advance(time.Second)
	caller.Dial("*97")
	h.advance(time.Second)
	if menu != 1 {
		t.Fatalf("*97 opened the voicemail menu %d times", menu)
	}
	h.assertClean()
}
