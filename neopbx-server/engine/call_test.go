package engine

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// alice (201) calls bob (202), who has two devices.
type twoUsers struct {
	*harness
	alice, bob Extension
	a1         *fake.Phone
	b1, b2     *fake.Phone
}

func newTwoUsers(t *testing.T, b1, b2 fake.Behaviour) *twoUsers {
	h := newHarness(t)
	s := &twoUsers{harness: h}
	s.alice = h.user("alice", "201", "Alice Example")
	s.bob = h.user("bob", "202", "Bob Example")
	s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = h.device(s.bob, "b1", b1)
	s.b2 = h.device(s.bob, "b2", b2)
	return s
}

func TestEveryDeviceRingsAndTheFirstAnswerWins(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: 3 * time.Second}, fake.Behaviour{AnswerAfter: 5 * time.Second})
	s.a1.Dial("202")
	s.settle()

	if !s.b1.Ringing() || !s.b2.Ringing() {
		t.Fatalf("b1 rings %v, b2 rings %v; want both", s.b1.Ringing(), s.b2.Ringing())
	}
	if got := s.a1.Hears(); got != "ringback" {
		t.Errorf("caller hears %q, want ringback", got)
	}
	if got := s.b1.ShownCaller(); got.Number != "201" || got.Name != "Alice Example" {
		t.Errorf("b1 shows %+v", got)
	}
	live := s.liveCalls()
	if len(live) != 1 || live[0].State != CallRinging || !slices.Equal(live[0].Ringing, []string{"b1", "b2"}) {
		t.Fatalf("live calls %+v", live)
	}

	s.advance(3 * time.Second)
	if !s.a1.TalksTo(s.b1) || !s.b1.TalksTo(s.a1) {
		t.Fatal("caller and b1 do not talk both ways")
	}
	if s.b2.Calls() != 0 {
		t.Fatal("b2 still has the call after b1 answered")
	}
	live = s.liveCalls()
	if len(live) != 1 || live[0].State != CallTalking || live[0].AnsweredBy.DeviceID != "b1" {
		t.Fatalf("live calls %+v", live)
	}
	if l := s.legResult(s.call("c1"), "b2"); l.Result != LegAnsweredElsewhere || l.Cause != asterisk.CauseAnsweredElsewhere {
		t.Errorf("b2 leg %+v", l)
	}

	// b2's timer to answer at 5 s must not bring the call back.
	s.advance(60 * time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("call broke while talking")
	}
	s.a1.HangUp()
	s.settle()
	if s.b1.Calls() != 0 {
		t.Fatal("b1 still has the call after the caller hung up")
	}
	rec := s.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCaller {
		t.Errorf("outcome %s ended by %s", rec.Outcome, rec.EndedBy)
	}
	if rec.RingDuration() != 3*time.Second || rec.TalkDuration() != 60*time.Second {
		t.Errorf("ring %v talk %v, want 3s and 1m0s", rec.RingDuration(), rec.TalkDuration())
	}
	s.assertClean()
}

func TestCalleeHangingUpEndsTheCall(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 10 * time.Second}, fake.Behaviour{})
	s.a1.Dial("202")
	s.advance(11 * time.Second)
	if s.a1.Calls() != 0 {
		t.Fatal("caller still has the call after the callee hung up")
	}
	rec := s.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCallee || rec.TalkDuration() != 10*time.Second {
		t.Errorf("record %+v", rec)
	}
	if !s.ast.Did("bridge-destroy c1") {
		t.Error("bridge was not destroyed")
	}
	s.assertClean()
}

func TestCallerGivesUpWhileRinging(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.a1.Dial("202")
	s.advance(4 * time.Second)
	s.a1.HangUp()
	s.settle()
	if s.b1.Ringing() || s.b2.Ringing() {
		t.Fatal("devices still ring after the caller gave up")
	}
	rec := s.call("c1")
	if rec.Outcome != OutcomeCancelled || rec.EndedBy != EndedByCaller || rec.RingDuration() != 4*time.Second {
		t.Errorf("record %+v", rec)
	}
	for _, d := range []string{"b1", "b2"} {
		if l := s.legResult(rec, d); l.Result != LegCancelled {
			t.Errorf("%s leg %s, want cancelled", d, l.Result)
		}
	}
	if rec.AnsweredBy != nil || !rec.AnsweredAt.IsZero() {
		t.Errorf("unanswered call has an answer: %+v", rec.AnsweredBy)
	}
	s.assertClean()
}

func TestNobodyAnswersWithinTheRingTime(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice", "201", "Alice")
	bob := Extension{ID: "bob", Number: "202", Name: "Bob", RingTimeout: 20 * time.Second}
	h.dir.AddExtension(bob)
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{})
	a1.Dial("202")
	h.advance(20*time.Second - time.Millisecond)
	if !b1.Ringing() {
		t.Fatal("b1 stopped ringing before the ring time was up")
	}
	h.advance(time.Millisecond)
	if b1.Ringing() || a1.Calls() != 0 {
		t.Fatal("call still up after the ring time")
	}
	if !h.ast.Did("hangup " + string(callerChannel(h, "c1")) + " no_answer") {
		t.Errorf("caller was not hung up with no_answer: %v", h.ast.Actions())
	}
	rec := h.call("c1")
	if rec.Outcome != OutcomeNoAnswer || rec.Cause != asterisk.CauseNoAnswer || rec.RingDuration() != 20*time.Second {
		t.Errorf("record %+v", rec)
	}
	if l := h.legResult(rec, "b1"); l.Result != LegNoAnswer {
		t.Errorf("b1 leg %s, want no_answer", l.Result)
	}
	h.assertClean()
}

func callerChannel(h *harness, callID string) asterisk.ChannelID {
	return h.call(callID).Legs[0].Channel
}

func TestBusyOnEveryDevice(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{Busy: true}, fake.Behaviour{Busy: true, RespondAfter: 500 * time.Millisecond})
	s.a1.Dial("202")
	s.settle()
	if s.a1.Calls() != 1 {
		t.Fatal("call ended before the second device answered busy")
	}
	s.advance(500 * time.Millisecond)
	if s.a1.Calls() != 0 {
		t.Fatal("caller still has the call")
	}
	if !s.ast.Did("hangup " + string(callerChannel(s.harness, "c1")) + " busy") {
		t.Errorf("caller was not hung up busy: %v", s.ast.Actions())
	}
	rec := s.call("c1")
	if rec.Outcome != OutcomeBusy || rec.Cause != asterisk.CauseBusy {
		t.Errorf("record %+v", rec)
	}
	s.assertClean()
}

func TestOneDeviceBusyTheOtherAnswers(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{Busy: true}, fake.Behaviour{AnswerAfter: 2 * time.Second})
	s.a1.Dial("202")
	s.settle()
	if !s.b2.Ringing() || s.a1.Hears() != "ringback" {
		t.Fatal("b2 should ring and the caller hear ringing while b1 is busy")
	}
	s.advance(2 * time.Second)
	if !s.a1.TalksTo(s.b2) {
		t.Fatal("caller does not talk to b2")
	}
	rec := s.call("c1")
	if l := s.legResult(rec, "b1"); l.Result != LegBusy {
		t.Errorf("b1 leg %s, want busy", l.Result)
	}
	if rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "b2" || rec.AnsweredBy.ExtensionID != "bob" {
		t.Errorf("answered by %+v", rec.AnsweredBy)
	}
	s.b2.HangUp()
	s.assertClean()
}

func TestOneDeviceBusyTheOtherNeverAnswers(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{Busy: true}, fake.Behaviour{})
	s.a1.Dial("202")
	s.advance(30 * time.Second)
	rec := s.call("c1")
	if rec.Outcome != OutcomeNoAnswer {
		t.Errorf("outcome %s, want no_answer", rec.Outcome)
	}
	s.assertClean()
}

func TestCalleeWithoutRegisteredDevice(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.b1.SetOnline(false)
	s.b2.SetOnline(false)
	s.a1.Dial("202")
	s.settle()
	rec := s.call("c1")
	if rec.Outcome != OutcomeUnavailable || rec.Cause != asterisk.CauseSubscriberAbsent {
		t.Errorf("record %+v", rec)
	}
	if len(rec.Legs) != 1 {
		t.Errorf("the record lists devices that were not registered: %+v", rec.Legs)
	}
	s.assertClean()
}

// Asterisk reports a device that just registered as offline until it
// answered the first OPTIONS, but dials it all the same: the engine rings
// it (#125).
func TestADeviceAsteriskReportsOfflineStillRings(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{Unqualified: true, AnswerAfter: time.Second}, fake.Behaviour{})
	s.b2.SetOnline(false)
	s.a1.Dial("202")
	s.settle()
	if !s.b1.Ringing() {
		t.Fatalf("b1 does not ring: %v", s.ast.Actions())
	}
	s.advance(time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("caller does not talk to b1")
	}
	s.a1.HangUp()
	s.settle()
	rec := s.call("c1")
	if rec.Outcome != OutcomeAnswered || len(rec.Legs) != 2 {
		t.Errorf("record %+v", rec)
	}
	s.assertClean()
}

// A device that is offline with no contact is not dialled at all:
// Asterisk would refuse it with two errors in its log, and the server
// would warn, on every call (#255). A device whose new registration
// Asterisk has not checked yet still rings (above).
func TestAnOfflineDeviceWithoutAContactIsNotDialled(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	s.b2.SetOnline(false)
	s.a1.Dial("202")
	s.settle()
	for _, a := range s.ast.Actions() {
		if strings.HasPrefix(a, "originate ") && strings.HasSuffix(a, s.b2.Endpoint()) {
			t.Fatalf("the offline device was dialled: %v", s.ast.Actions())
		}
	}
	if !s.b1.Ringing() {
		t.Fatal("the online device does not ring")
	}
	s.advance(time.Second)
	s.a1.HangUp()
	s.settle()
	if rec := s.call("c1"); len(rec.Legs) != 2 || rec.Outcome != OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	s.assertClean()
}

func TestCalleeWithNoDevicesAtAll(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice", "201", "Alice")
	h.user("bob", "202", "Bob")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	a1.Dial("202")
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeUnavailable {
		t.Errorf("outcome %s, want unavailable", rec.Outcome)
	}
	h.assertClean()
}

func TestUnreachableDevicesFailAsUnavailable(t *testing.T) {
	s := newTwoUsers(t,
		fake.Behaviour{Unreachable: true, UnreachableAfter: 5 * time.Second},
		fake.Behaviour{Unreachable: true, UnreachableAfter: 8 * time.Second})
	s.a1.Dial("202")
	s.advance(5 * time.Second)
	if s.a1.Calls() != 1 {
		t.Fatal("call ended while one device was still trying")
	}
	s.advance(3 * time.Second)
	rec := s.call("c1")
	if rec.Outcome != OutcomeUnavailable {
		t.Errorf("outcome %s, want unavailable", rec.Outcome)
	}
	if l := s.legResult(rec, "b1"); l.Result != LegUnavailable {
		t.Errorf("b1 leg %s", l.Result)
	}
	s.assertClean()
}

func TestUnknownNumber(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	ch := s.a1.Dial("299")
	s.settle()
	if !s.ast.Did("hangup " + string(ch) + " unallocated") {
		t.Errorf("caller not hung up as unallocated: %v", s.ast.Actions())
	}
	rec := s.call("c1")
	if rec.Outcome != OutcomeUnknownNumber || rec.To.Number != "299" || rec.From.ExtensionID != "alice" {
		t.Errorf("record %+v", rec)
	}
	s.assertClean()
}

func TestCallingYourself(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice", "201", "Alice")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	a2 := h.device(alice, "a2", fake.Behaviour{AnswerAfter: time.Second})
	ch := a1.Dial("201")
	h.advance(time.Second)
	if a2.Calls() != 0 || h.ast.Did("originate") {
		t.Fatal("calling yourself rang your own devices")
	}
	if !h.ast.Did("hangup " + string(ch) + " busy") {
		t.Errorf("caller not hung up busy: %v", h.ast.Actions())
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeSelfCall {
		t.Errorf("outcome %s, want self_call", rec.Outcome)
	}
	h.assertClean()
}

func TestCallFromAnUnknownDeviceIsRefused(t *testing.T) {
	h := newHarness(t)
	ph := h.ast.AddPhone("dev-ghost", asterisk.Party{Number: "299"}, fake.Behaviour{})
	ch := ph.Dial("201")
	h.settle()
	if !h.ast.Did("hangup " + string(ch) + " rejected") {
		t.Errorf("call not refused: %v", h.ast.Actions())
	}
	h.assertClean()
}

func TestCallsFromTrunksAreNotRoutedYet(t *testing.T) {
	h := newHarness(t)
	// A trunk call: the fake has no trunks, so play the channel in by
	// hand as an outgoing channel whose StasisStart says "trunk".
	h.ast.AddPhone("trk-x1", asterisk.Party{Number: "+493023125100"}, fake.Behaviour{AnswerAfter: time.Second})
	if _, err := h.ast.Originate(t.Context(), asterisk.OriginateRequest{ID: "in-1", Endpoint: "PJSIP/trk-x1", AppArgs: []string{"trunk"}}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.ast.Did("hangup in-1 no_route") {
		t.Errorf("trunk call not refused: %v", h.ast.Actions())
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeNoRoute {
		t.Errorf("outcome %s", rec.Outcome)
	}
	h.assertClean()
}

func TestJournalRecordOfAnAnsweredCall(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: 2500 * time.Millisecond}, fake.Behaviour{})
	s.a1.Dial("202")
	s.advance(2500 * time.Millisecond)
	s.advance(42 * time.Second)
	s.b1.HangUp()
	s.settle()
	b, err := json.Marshal(s.call("c1"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	json.Unmarshal(b, &got)
	want := map[string]any{
		"id":          "c1",
		"started_at":  "2026-12-05T09:00:00.000Z",
		"answered_at": "2026-12-05T09:00:02.500Z",
		"ended_at":    "2026-12-05T09:00:44.500Z",
		"ring_ms":     2500.0,
		"talk_ms":     42000.0,
		"outcome":     "answered",
		"ended_by":    "callee",
		"cause":       16.0,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	from := got["from"].(map[string]any)
	if from["extension_id"] != "alice" || from["device_id"] != "a1" || from["extension"] != "201" || from["number"] != "201" {
		t.Errorf("from %v", from)
	}
	to := got["to"].(map[string]any)
	if to["extension_id"] != "bob" || to["number"] != "202" {
		t.Errorf("to %v", to)
	}
	by := got["answered_by"].(map[string]any)
	if by["device_id"] != "b1" || by["extension_id"] != "bob" || by["extension"] != "202" {
		t.Errorf("answered_by %v", by)
	}
	legs := got["legs"].([]any)
	if len(legs) != 3 {
		t.Fatalf("%d legs, want 3 (caller, b1, b2)", len(legs))
	}
	results := []string{}
	for _, l := range legs {
		lm := l.(map[string]any)
		results = append(results, lm["role"].(string)+":"+lm["result"].(string))
	}
	if strings.Join(results, " ") != "caller:hung_up callee:answered callee:answered_elsewhere" {
		t.Errorf("leg results %v", results)
	}
	segs := got["segments"].([]any)
	kinds := []string{}
	for _, sg := range segs {
		m := sg.(map[string]any)
		kinds = append(kinds, m["kind"].(string)+":"+m["result"].(string)+"@"+m["started_at"].(string))
	}
	if strings.Join(kinds, " ") != "ring:answered@2026-12-05T09:00:00.000Z talk:answered@2026-12-05T09:00:02.500Z" {
		t.Errorf("segments %v", kinds)
	}
	s.assertClean()
}

func TestLiveEventsOfACall(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: time.Second}, fake.Behaviour{})
	s.a1.Dial("202")
	s.advance(2 * time.Second)
	got := s.sink.Types("c1")
	want := []LiveEventType{LiveCallStarted, LiveCallRinging, LiveCallAnswered, LiveCallEnded}
	got = slices.Compact(got)
	if !slices.Equal(got, want) {
		t.Errorf("live events %v, want %v", got, want)
	}
	s.assertClean()
}

func TestTwoCallsAtOnceDoNotDisturbEachOther(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice", "201", "Alice")
	bob := h.user("bob", "202", "Bob")
	carol := h.user("carol", "203", "Carol")
	dave := h.user("dave", "204", "Dave")
	a := h.device(alice, "a1", fake.Behaviour{})
	b := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	c := h.device(carol, "c1", fake.Behaviour{})
	d := h.device(dave, "d1", fake.Behaviour{AnswerAfter: 2 * time.Second})
	a.Dial("202")
	c.Dial("204")
	h.advance(2 * time.Second)
	if !a.TalksTo(b) || !c.TalksTo(d) {
		t.Fatal("both calls should talk")
	}
	if a.TalksTo(d) || c.TalksTo(b) {
		t.Fatal("calls are crossed")
	}
	if n := len(h.liveCalls()); n != 2 {
		t.Fatalf("%d live calls, want 2", n)
	}
	a.HangUp()
	h.settle()
	if !c.TalksTo(d) {
		t.Fatal("hanging up one call broke the other")
	}
	if n := len(h.liveCalls()); n != 1 {
		t.Fatalf("%d live calls, want 1", n)
	}
	h.advance(time.Minute)
	d.HangUp()
	h.settle()
	r1, r2 := h.call("c1"), h.call("c2")
	if r1.To.ExtensionID != "bob" || r2.To.ExtensionID != "dave" || r1.EndedBy != EndedByCaller {
		t.Errorf("records %+v %+v", r1.To, r2.To)
	}
	if r2.TalkDuration() != time.Minute {
		t.Errorf("second call talked %v, want 1m0s", r2.TalkDuration())
	}
	h.assertClean()
}

func TestManyCallsAtOnce(t *testing.T) {
	h := newHarness(t)
	var callers, callees []*fake.Phone
	for i := range 50 {
		from := h.user(idOf("u", i), extOf(100+i), "")
		to := h.user(idOf("v", i), extOf(300+i), "")
		callers = append(callers, h.device(from, idOf("f", i), fake.Behaviour{}))
		callees = append(callees, h.device(to, idOf("t", i), fake.Behaviour{AnswerAfter: time.Duration(i+1) * 100 * time.Millisecond, HangUpAfter: time.Duration(50-i) * time.Second}))
	}
	for i, ph := range callers {
		ph.Dial(extOf(300 + i))
	}
	h.advance(6 * time.Second)
	for i := range callers {
		if i < 45 && !callers[i].TalksTo(callees[i]) {
			t.Fatalf("call %d does not talk", i)
		}
	}
	h.advance(time.Minute)
	for _, r := range h.journal.All() {
		if r.Outcome != OutcomeAnswered || r.EndedBy != EndedByCallee {
			t.Errorf("call %s: %s by %s", r.ID, r.Outcome, r.EndedBy)
		}
	}
	h.assertClean()
}

func idOf(p string, i int) string { return p + strconv.Itoa(i) }

func extOf(i int) string { return strconv.Itoa(i) }

func TestTwoDevicesAnsweringAtOnceGiveOneWinner(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: 3 * time.Second}, fake.Behaviour{AnswerAfter: 3 * time.Second})
	s.a1.Dial("202")
	s.advance(3 * time.Second)
	if s.a1.TalksTo(s.b1) == s.a1.TalksTo(s.b2) {
		t.Fatalf("caller talks to b1 %v and b2 %v; want exactly one", s.a1.TalksTo(s.b1), s.a1.TalksTo(s.b2))
	}
	if n := s.ast.Count("bridge-add"); n != 2 {
		t.Errorf("%d channels added to bridges, want 2", n)
	}
	rec := s.call("c1")
	if l := s.legResult(rec, "b2"); l.Result != LegAnsweredElsewhere {
		t.Errorf("b2 leg %s, want answered_elsewhere", l.Result)
	}
	s.a1.HangUp()
	s.assertClean()
}

// The caller is answered only once the bridge exists and the callee is in
// it (#94).
func TestTheCallerIsAnsweredAfterTheCalleeIsInTheBridge(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	s.a1.Dial("202")
	s.advance(time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("call does not talk")
	}
	pos := map[string]int{}
	for i, a := range s.ast.Actions() {
		switch {
		case strings.HasPrefix(a, "bridge-create c1"):
			pos["create"] = i
		case a == "bridge-add c1 c1-1":
			pos["callee"] = i
		case strings.HasPrefix(a, "answer "):
			pos["answer"] = i
		case strings.HasPrefix(a, "bridge-add c1 "):
			pos["caller"] = i
		}
	}
	if len(pos) != 4 || !(pos["create"] < pos["callee"] && pos["callee"] < pos["answer"] && pos["answer"] < pos["caller"]) {
		t.Errorf("order %v in %v; want create, callee, answer, caller", pos, s.ast.Actions())
	}
	s.a1.HangUp()
	s.assertClean()
}

// When the bridge cannot be made, the caller is never answered (#94).
func TestACallerIsNotAnsweredWhenTheBridgeFails(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	s.cfg.CommandTimeout = 5 * time.Millisecond
	s.stopEngine()
	s.startEngine()
	s.ast.Stall("create bridge", 1000)
	s.a1.Dial("202")
	s.advance(connectFor + 2*time.Second)
	if s.ast.Did("answer ") {
		t.Errorf("the caller was answered although no bridge exists: %v", s.ast.Actions())
	}
	if rec := s.call("c1"); rec.Outcome != OutcomeFailed {
		t.Errorf("outcome %s, want failed", rec.Outcome)
	}
	s.advance(2 * lateBridgeFor)
	s.ast.Stall("create bridge", -1000)
	s.assertClean()
}

// A device that signals busy in-band sends a final Dial with BUSY and
// stays: the engine hangs it up, and the call ends as busy (#32).
func TestADeviceThatSignalsBusyInBandEndsTheCallAsBusy(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{BusyInBand: true, RespondAfter: time.Second}, fake.Behaviour{})
	s.b2.SetOnline(false)
	s.a1.Dial("202")
	s.advance(time.Second)
	rec := s.call("c1")
	if rec.Outcome != OutcomeBusy || rec.Cause != asterisk.CauseBusy {
		t.Fatalf("record %+v, want busy", rec)
	}
	if l := s.legResult(rec, "b1"); l.Result != LegBusy {
		t.Errorf("b1's leg %+v, want busy", l)
	}
	s.assertClean()
}

// A soft hang-up the engine did not send (Asterisk's dial limit, or the
// console) carries cause 32; the leg waits for ChannelDestroyed and its
// cause before it counts as gone (#30).
func TestASoftHangupFromOutsideKeepsTheRealCause(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.b2.SetOnline(false)
	s.a1.Dial("202")
	s.advance(2 * time.Second)
	if !s.b1.Ringing() {
		t.Fatal("b1 does not ring")
	}
	if !s.ast.RequestHangup("c1-1", asterisk.CauseNoAnswer) {
		t.Fatal("no channel c1-1")
	}
	s.settle()
	rec := s.call("c1")
	if rec.Outcome != OutcomeNoAnswer {
		t.Errorf("outcome %s, want no_answer", rec.Outcome)
	}
	if l := s.legResult(rec, "b1"); l.Result != LegNoAnswer || l.Cause != asterisk.CauseNoAnswer {
		t.Errorf("b1's leg %+v, want no_answer with cause 19", l)
	}
	s.assertClean()
}
