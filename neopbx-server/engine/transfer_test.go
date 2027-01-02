package engine

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// threeUsers is alice (201, a1), bob (202, b1) and carol (203, c1) on the
// fake, with the features given.
type threeUsers struct {
	*harness
	alice, bob, carol Extension
	a1, b1, c1        *fake.Phone
}

func newThreeUsers(t *testing.T, f Features, carol fake.Behaviour) *threeUsers {
	t.Helper()
	h := newHarness(t, func(c *Config) { c.Features = StaticFeatures{F: f} })
	s := &threeUsers{harness: h}
	s.alice = h.user("alice", "201", "Alice Example")
	s.bob = h.user("bob", "202", "Bob Example")
	s.carol = h.user("carol", "203", "Carol Example")
	s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = h.device(s.bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	s.c1 = h.device(s.carol, "c1", carol)
	return s
}

// talking places alice's call to bob (c1) and lets bob answer.
func (s *threeUsers) talking() {
	s.t.Helper()
	s.a1.Dial("202")
	s.advance(time.Second)
	if !s.a1.TalksTo(s.b1) {
		s.t.Fatal("alice and bob do not talk")
	}
}

func segmentKinds(rec CallRecord) []string {
	var out []string
	for _, s := range rec.Segments {
		out = append(out, s.Kind+":"+s.ExtensionID+":"+s.Result)
	}
	return out
}

func wantSegments(t *testing.T, rec CallRecord, want ...string) {
	t.Helper()
	if got := segmentKinds(rec); !reflect.DeepEqual(got, want) {
		t.Errorf("call %s segments\n got  %q\n want %q", rec.ID, got, want)
	}
}

func legOf(t *testing.T, rec CallRecord, channel asterisk.ChannelID) LegRecord {
	t.Helper()
	for _, l := range rec.Legs {
		if l.Channel == channel {
			return l
		}
	}
	t.Fatalf("call %s has no leg %s: %+v", rec.ID, channel, rec.Legs)
	return LegRecord{}
}

func noAnswer() fake.Behaviour { return fake.Behaviour{} }

func defaults() Features { return DefaultFeatures() }

func TestPhoneHoldIsJournalledAsSegments(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.talking()
	s.advance(5 * time.Second)
	s.b1.Hold()
	s.settle()
	live := s.liveCalls()
	if len(live) != 1 || !live[0].Held || live[0].HeldBy == nil || live[0].HeldBy.ExtensionID != "bob" {
		t.Fatalf("live call while bob holds: %+v", live)
	}
	if s.a1.Hears() != "moh" {
		t.Errorf("alice hears %s while bob holds, want music on hold", s.a1.Hears())
	}
	if err := s.eng.Resume(context.Background(), "c1", "bob"); !errors.Is(err, ErrHeldByPhone) {
		t.Errorf("resuming through the API what the phone holds: %v", err)
	}
	s.advance(7 * time.Second)
	s.b1.Resume()
	s.advance(3 * time.Second)
	if live := s.liveCalls(); live[0].Held {
		t.Errorf("still held after resume: %+v", live[0])
	}
	s.a1.HangUp()
	s.settle()
	rec := s.call("c1")
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:held", "hold:bob:resumed", "talk:bob:answered")
	if hold := rec.Segments[2]; hold.EndedAt.Sub(hold.StartedAt) != 7*time.Second || hold.DeviceID != "b1" {
		t.Errorf("hold segment %+v", hold)
	}
	if rec.Outcome != OutcomeAnswered || rec.TalkDuration() != 15*time.Second {
		t.Errorf("record %+v", rec)
	}
	if got := s.sink.Types("c1"); !contains(got, LiveCallHeld) || !contains(got, LiveCallResumed) {
		t.Errorf("live events %v", got)
	}
	s.assertClean()
}

func contains[T comparable](list []T, v T) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func TestHoldThroughTheAPI(t *testing.T) {
	s := newThreeUsers(t, Features{MusicClass: "office"}, noAnswer())
	ctx := context.Background()
	s.a1.Dial("202")
	s.settle()
	if err := s.eng.Hold(ctx, "c1", "alice"); !errors.Is(err, ErrNotAnswered) {
		t.Errorf("hold of a ringing call: %v", err)
	}
	s.advance(time.Second)
	if err := s.eng.Hold(ctx, "c1", "carol"); !errors.Is(err, ErrNotParty) {
		t.Errorf("hold by an extension that is not in the call: %v", err)
	}
	if err := s.eng.Hold(ctx, "nope", "alice"); !errors.Is(err, ErrCallNotFound) {
		t.Errorf("hold of an unknown call: %v", err)
	}
	if err := s.eng.Hold(ctx, "c1", "bob"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if s.a1.Hears() != "moh" || s.b1.Hears() != "silence" || s.a1.TalksTo(s.b1) {
		t.Errorf("held: alice hears %s, bob hears %s", s.a1.Hears(), s.b1.Hears())
	}
	if !s.ast.Did("bridge-moh c1 office") {
		t.Errorf("music on hold not in the features' class: %v", s.ast.Actions())
	}
	if err := s.eng.Resume(ctx, "c1", "alice"); !errors.Is(err, ErrHeldByOther) {
		t.Errorf("resume by the party that does not hold: %v", err)
	}
	if err := s.eng.Hold(ctx, "c1", "bob"); err != nil {
		t.Errorf("a second hold by the same party: %v", err)
	}
	s.advance(4 * time.Second)
	if err := s.eng.Resume(ctx, "c1", "bob"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if !s.a1.TalksTo(s.b1) {
		t.Error("alice and bob do not talk after resume")
	}
	s.b1.HangUp()
	s.settle()
	wantSegments(t, s.call("c1"), "ring:bob:answered", "talk:bob:held", "hold:bob:resumed", "talk:bob:answered")
	s.assertClean()
}

func TestHoldingPartyHangingUpEndsTheCall(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.talking()
	if err := s.eng.Hold(context.Background(), "c1", "alice"); err != nil {
		t.Fatal(err)
	}
	s.a1.HangUp()
	s.settle()
	if rec := s.call("c1"); rec.EndedBy != EndedByCaller || rec.Outcome != OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	s.assertClean()
}

// The callee's phone transfers the caller to carol: carol rings and shows
// alice, alice hears music, and once carol answers alice and carol talk
// and both phones are told who they talk to.
func TestBlindTransferByThePhone(t *testing.T) {
	s := newThreeUsers(t, defaults(), fake.Behaviour{AnswerAfter: 3 * time.Second})
	s.talking()
	s.advance(10 * time.Second)
	if !s.b1.Transfer("203") {
		t.Fatal("no call to transfer")
	}
	s.settle()
	if got := s.b1.TransferStates(); !reflect.DeepEqual(got, []asterisk.TransferState{asterisk.TransferAnswered}) {
		t.Errorf("bob's phone was told %v", got)
	}
	if s.b1.Calls() != 0 {
		t.Error("bob still has the call")
	}
	if !s.c1.Ringing() || s.a1.Hears() != "moh" {
		t.Fatalf("carol rings %v, alice hears %s", s.c1.Ringing(), s.a1.Hears())
	}
	if got := s.c1.ShownCaller(); got.Number != "201" || got.Name != "Alice Example" {
		t.Errorf("carol's phone shows %+v, want alice", got)
	}
	if live := s.liveCalls(); live[0].State != CallRinging || !reflect.DeepEqual(live[0].Ringing, []string{"c1"}) {
		t.Errorf("live call while carol rings %+v", live)
	}
	s.advance(3 * time.Second)
	if !s.a1.TalksTo(s.c1) {
		t.Fatal("alice and carol do not talk")
	}
	if s.a1.Hears() != "PJSIP/dev-c1" {
		t.Errorf("alice hears %s", s.a1.Hears())
	}
	if got := s.a1.ConnectedLine(); got != `"Carol Example" <203>` {
		t.Errorf("alice's phone shows %q", got)
	}
	if got := s.c1.ConnectedLine(); got != `"Alice Example" <201>` {
		t.Errorf("carol's phone shows %q", got)
	}
	live := s.liveCalls()
	if len(live) != 1 || len(live[0].Parties) != 2 || live[0].Parties[0].ExtensionID != "alice" || live[0].Parties[1].ExtensionID != "carol" {
		t.Fatalf("live call after the transfer %+v", live)
	}
	s.advance(20 * time.Second)
	s.c1.HangUp()
	s.settle()
	rec := s.call("c1")
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:transferred", "ring:carol:answered", "talk:carol:answered")
	if rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCallee || rec.AnsweredBy.ExtensionID != "bob" ||
		!rec.AnsweredAt.Equal(start.Add(time.Second)) || rec.TalkDuration() != 33*time.Second {
		t.Errorf("record %+v", rec)
	}
	if l := legOf(t, rec, "c1-1"); l.Result != LegTransferred {
		t.Errorf("bob's leg %+v", l)
	}
	if l := legOf(t, rec, "c1-2"); l.ExtensionID != "carol" || l.Result != LegAnswered {
		t.Errorf("carol's leg %+v", l)
	}
	if len(s.journal.All()) != 1 {
		t.Errorf("the transfer made more records: %d", len(s.journal.All()))
	}
	s.assertClean()
}

// The caller transfers the callee: bob waits and carol sees bob.
func TestBlindTransferByTheCaller(t *testing.T) {
	s := newThreeUsers(t, defaults(), fake.Behaviour{AnswerAfter: time.Second})
	s.talking()
	s.a1.Transfer("203")
	s.settle()
	if s.a1.Calls() != 0 || s.b1.Hears() != "moh" {
		t.Fatalf("alice has %d calls, bob hears %s", s.a1.Calls(), s.b1.Hears())
	}
	if got := s.c1.ShownCaller(); got.Number != "202" || got.Name != "Bob Example" {
		t.Errorf("carol's phone shows %+v, want bob", got)
	}
	s.advance(time.Second)
	if !s.b1.TalksTo(s.c1) {
		t.Fatal("bob and carol do not talk")
	}
	s.b1.HangUp()
	s.settle()
	rec := s.call("c1")
	if rec.EndedBy != EndedByCaller {
		t.Errorf("ended by %s; bob holds the caller's place now", rec.EndedBy)
	}
	if l := legOf(t, rec, callerChannel(s.harness, "c1")); l.Result != LegTransferred {
		t.Errorf("alice's leg %+v", l)
	}
	s.assertClean()
}

func TestBlindTransferThatCannotBeDoneKeepsTheCall(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.talking()
	for _, number := range []string{"999", "202"} {
		s.b1.Transfer(number)
		s.settle()
		if !s.a1.TalksTo(s.b1) {
			t.Fatalf("transfer to %s: alice and bob no longer talk", number)
		}
	}
	if got := s.b1.TransferStates(); !reflect.DeepEqual(got, []asterisk.TransferState{asterisk.TransferDeclined, asterisk.TransferDeclined}) {
		t.Errorf("bob's phone was told %v", got)
	}
	if err := s.eng.Transfer(context.Background(), "c1", "bob", "999"); !errors.Is(err, ErrTransferRefused) {
		t.Errorf("API transfer to an unknown number: %v", err)
	}
	s.a1.HangUp()
	s.settle()
	wantSegments(t, s.call("c1"), "ring:bob:answered", "talk:bob:answered")
	s.assertClean()
}

// A party may not hand on a call the other party holds through the API:
// that party is out of the bridge and would wait in silence.
func TestBlindTransferOfACallTheOtherPartyHoldsIsRefused(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.talking()
	ctx := context.Background()
	if err := s.eng.Hold(ctx, "c1", "alice"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if err := s.eng.Transfer(ctx, "c1", "bob", "203"); !errors.Is(err, ErrHeldByOther) {
		t.Errorf("API transfer while alice holds: %v", err)
	}
	s.b1.Transfer("203")
	s.settle()
	if got := s.b1.TransferStates(); !reflect.DeepEqual(got, []asterisk.TransferState{asterisk.TransferDeclined}) {
		t.Errorf("bob's phone was told %v", got)
	}
	if s.c1.Ringing() {
		t.Error("carol rings")
	}
	if err := s.eng.Resume(ctx, "c1", "alice"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("alice and bob do not talk after resume")
	}
	s.a1.HangUp()
	s.settle()
	wantSegments(t, s.call("c1"), "ring:bob:answered", "talk:bob:held", "hold:alice:resumed", "talk:bob:answered")
	s.assertClean()
}

// Joining a ringing consultation call with a call the other party holds
// through the API is refused before the consultation call ends.
func TestJoinWithARingingCallTheOtherPartyHoldsKeepsIt(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.talking()
	ctx := context.Background()
	if err := s.eng.Hold(ctx, "c1", "alice"); err != nil {
		t.Fatal(err)
	}
	s.b1.Dial("203")
	s.settle()
	if err := s.eng.JoinCalls(ctx, "c1", "c2", "bob"); !errors.Is(err, ErrHeldByOther) {
		t.Errorf("join while alice holds: %v", err)
	}
	s.settle()
	if !s.c1.Ringing() {
		t.Fatal("the consultation call ended")
	}
	s.b1.HangUp()
	s.settle()
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// When the target does not answer, the transferrer rings again and shows
// the waiting party; when it answers, the two talk again.
func TestBlindTransferRingsTheTransferrerBack(t *testing.T) {
	f := defaults()
	f.TransferRingTimeout = 10 * time.Second
	s := newThreeUsers(t, f, noAnswer())
	s.b1.SetBehaviour(fake.Behaviour{})
	s.a1.Dial("202")
	s.settle()
	s.b1.Answer()
	s.settle()
	if err := s.eng.Transfer(context.Background(), "c1", "bob", "203"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if s.b1.Calls() != 0 || !s.c1.Ringing() {
		t.Fatalf("bob has %d calls, carol rings %v", s.b1.Calls(), s.c1.Ringing())
	}
	// Alice stays on the call while it rings for carol, then for bob
	// again; bob is out of it until his phone rings (decision P144)
	audience := func(what string, onCall, ringsFor []string) {
		t.Helper()
		calls := s.liveCalls()
		if len(calls) != 1 {
			t.Fatalf("%s: %d live calls", what, len(calls))
		}
		c := calls[0]
		if !slices.Equal(c.OnCall(), onCall) || !slices.Equal(c.RingsFor(), ringsFor) ||
			!slices.Equal(c.Audience(), append(append([]string{}, onCall...), ringsFor...)) {
			t.Errorf("%s: on the call %v, rings for %v, audience %v; want %v and %v", what, c.OnCall(), c.RingsFor(), c.Audience(), onCall, ringsFor)
		}
	}
	audience("while carol rings", []string{"alice"}, []string{"carol"})
	s.advance(10 * time.Second)
	if s.c1.Ringing() || !s.b1.Ringing() {
		t.Fatalf("after the transfer ring time: carol rings %v, bob rings %v", s.c1.Ringing(), s.b1.Ringing())
	}
	audience("while bob rings again", []string{"alice"}, []string{"bob"})
	if got := s.b1.ShownCaller(); got.Number != "201" {
		t.Errorf("bob's phone shows %+v, want alice", got)
	}
	if s.a1.Hears() != "moh" {
		t.Errorf("alice hears %s while bob rings again", s.a1.Hears())
	}
	s.b1.Answer()
	s.settle()
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("alice and bob do not talk again")
	}
	s.a1.HangUp()
	s.settle()
	wantSegments(t, s.call("c1"), "ring:bob:answered", "talk:bob:transferred", "ring:carol:no_answer", "ring:bob:answered", "talk:bob:answered")
	s.assertClean()
}

func TestBlindTransferWithoutRingBackEndsTheCall(t *testing.T) {
	f := defaults()
	f.TransferRingTimeout, f.TransferRingBack = 10*time.Second, false
	s := newThreeUsers(t, f, noAnswer())
	s.talking()
	s.b1.Transfer("203")
	s.advance(10 * time.Second)
	if s.a1.Calls() != 0 || s.b1.Ringing() {
		t.Fatalf("alice has %d calls, bob rings %v", s.a1.Calls(), s.b1.Ringing())
	}
	rec := s.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedBySystem {
		t.Errorf("record %+v", rec)
	}
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:transferred", "ring:carol:no_answer")
	s.assertClean()
}

// A transfer target is a number the transferring extension dials: an
// extension barred from outside calls cannot hand a call to one.
func TestBlindTransferFollowsTheTransferrersRights(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("+493023125099", fake.Behaviour{AnswerAfter: time.Second})
	h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
	barred := h.bob
	barred.OutboundCalls = OutboundInternal
	h.dir.AddExtension(barred)
	h.a1.Dial("202")
	h.advance(time.Second)
	if err := h.eng.Transfer(context.Background(), "c1", "bob", "03023125099"); !errors.Is(err, ErrTransferRefused) {
		t.Fatalf("barred extension: %v", err)
	}
	h.dir.AddExtension(h.bob)
	if err := h.eng.Transfer(context.Background(), "c1", "bob", "03023125099"); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	dials := h.carrierA.Dials()
	if len(dials) != 1 || dials[0].Number != "+493023125099" {
		t.Fatalf("dials %+v", dials)
	}
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("alice does not talk to the outside number")
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

// bob talks to alice, puts her on hold, calls carol and joins the two.
func (s *threeUsers) consulting() {
	s.t.Helper()
	s.talking()
	s.b1.Hold()
	s.b1.Dial("203")
	s.settle()
	s.c1.Answer()
	s.settle()
	if !s.b1.TalksTo(s.c1) {
		s.t.Fatal("bob and carol do not talk")
	}
}

func TestAttendedTransferByThePhone(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.consulting()
	s.advance(5 * time.Second)
	if !s.b1.AttendedTransfer() {
		t.Fatal("no calls to transfer")
	}
	s.settle()
	if got := s.b1.TransferStates(); !reflect.DeepEqual(got, []asterisk.TransferState{asterisk.TransferAnswered}) {
		t.Errorf("bob's phone was told %v", got)
	}
	// The phone hears how the transfer went while the call it replaced
	// is still up; that call ends after replacedLegGrace (#1270)
	if s.b1.Calls() != 1 {
		t.Errorf("right after the transfer bob has %d calls, want the replaced one", s.b1.Calls())
	}
	s.advance(replacedLegGrace - time.Millisecond)
	if s.b1.Calls() != 1 {
		t.Errorf("bob's replaced call ended before the grace: %d calls", s.b1.Calls())
	}
	s.advance(time.Millisecond)
	if s.b1.Calls() != 0 {
		t.Errorf("bob still has %d calls", s.b1.Calls())
	}
	if !s.a1.TalksTo(s.c1) {
		t.Fatal("alice and carol do not talk")
	}
	if !s.ast.Did("unhold " + string(callerChannel(s.harness, "c1"))) {
		t.Errorf("alice's music for bob's hold was not stopped: %v", s.ast.Actions())
	}
	if s.a1.ConnectedLine() != `"Carol Example" <203>` || s.c1.ConnectedLine() != `"Alice Example" <201>` {
		t.Errorf("phones show %q and %q", s.a1.ConnectedLine(), s.c1.ConnectedLine())
	}
	consult := s.call("c2")
	if consult.Outcome != OutcomeAnswered || consult.EndedBy != EndedByCaller {
		t.Errorf("consultation call %+v", consult)
	}
	if l := legOf(t, consult, "c2-1"); l.Result != LegTransferred || l.EndedAt.IsZero() {
		t.Errorf("carol's leg in the consultation call %+v", l)
	}
	s.advance(10 * time.Second)
	s.a1.HangUp()
	s.settle()
	first := s.call("c1")
	wantSegments(t, first, "ring:bob:answered", "talk:bob:held", "hold:bob:transferred", "talk:carol:answered")
	if l := legOf(t, first, "c2-1"); l.Role != RoleTransfer || l.ExtensionID != "carol" || l.Result != LegHungUp {
		t.Errorf("carol's leg in the first call %+v", l)
	}
	if l := legOf(t, first, "c1-1"); l.Result != LegTransferred {
		t.Errorf("bob's leg in the first call %+v", l)
	}
	s.assertClean()
}

func TestJoinCallsThroughTheAPI(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.consulting()
	ctx := context.Background()
	if err := s.eng.JoinCalls(ctx, "c1", "c2", "alice"); !errors.Is(err, ErrNotParty) {
		t.Errorf("join by an extension that is in one call only: %v", err)
	}
	if err := s.eng.JoinCalls(ctx, "c1", "c1", "bob"); !errors.Is(err, ErrAlreadyConnected) {
		t.Errorf("join of a call with itself: %v", err)
	}
	if err := s.eng.JoinCalls(ctx, "c2", "c1", "bob"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if !s.a1.TalksTo(s.c1) || s.b1.Calls() != 0 {
		t.Fatalf("alice talks to carol %v, bob has %d calls", s.a1.TalksTo(s.c1), s.b1.Calls())
	}
	// The second call named survives here: carol's call takes alice.
	if live := s.liveCalls(); len(live) != 1 || live[0].ID != "c2" {
		t.Fatalf("live calls %+v", live)
	}
	s.c1.HangUp()
	s.settle()
	s.assertClean()
}

// A consultation call that still rings: the first call goes there blind.
func TestJoinWithARingingCallTransfersBlind(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.talking()
	s.b1.Hold()
	s.b1.Dial("203")
	s.settle()
	if !s.c1.Ringing() {
		t.Fatal("carol does not ring")
	}
	if err := s.eng.JoinCalls(context.Background(), "c1", "c2", "bob"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	if s.b1.Calls() != 0 {
		t.Errorf("bob still has %d calls", s.b1.Calls())
	}
	if !s.c1.Ringing() || s.c1.ShownCaller().Number != "201" || s.a1.Hears() != "moh" {
		t.Fatalf("carol rings %v showing %+v, alice hears %s", s.c1.Ringing(), s.c1.ShownCaller(), s.a1.Hears())
	}
	s.c1.Answer()
	s.settle()
	if !s.a1.TalksTo(s.c1) {
		t.Fatal("alice and carol do not talk")
	}
	if rec := s.call("c2"); rec.Outcome != OutcomeCancelled || rec.Legs[0].Result != LegTransferred {
		t.Errorf("the ringing call %+v", rec)
	}
	s.a1.HangUp()
	s.settle()
	wantSegments(t, s.call("c1"), "ring:bob:answered", "talk:bob:held", "hold:bob:transferred", "ring:carol:answered", "talk:carol:answered")
	s.assertClean()
}

func TestMergeMakesAConferenceOfThree(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.consulting()
	ctx := context.Background()
	if err := s.eng.Merge(ctx, "c1", "c2", "bob"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	s.b1.Resume()
	s.settle()
	if !s.a1.TalksTo(s.b1) || !s.a1.TalksTo(s.c1) || !s.b1.TalksTo(s.c1) {
		t.Fatalf("not all three talk: a-b %v a-c %v b-c %v", s.a1.TalksTo(s.b1), s.a1.TalksTo(s.c1), s.b1.TalksTo(s.c1))
	}
	if s.b1.Calls() != 1 {
		t.Errorf("bob has %d calls, want the one conference", s.b1.Calls())
	}
	live := s.liveCalls()
	if len(live) != 1 || len(live[0].Parties) != 3 {
		t.Fatalf("live calls %+v", live)
	}
	// Hold in a call of three: bob steps out, alice and carol go on
	// talking without music, and resume brings bob back (#283)
	if err := s.eng.Hold(ctx, "c1", "bob"); err != nil {
		t.Fatalf("hold in a conference: %v", err)
	}
	s.settle()
	if !s.a1.TalksTo(s.c1) || s.a1.TalksTo(s.b1) || s.c1.TalksTo(s.b1) || s.a1.Hears() == "moh" || s.c1.Hears() == "moh" {
		t.Fatalf("held by bob: a-c %v a-b %v c-b %v, alice hears %q", s.a1.TalksTo(s.c1), s.a1.TalksTo(s.b1), s.c1.TalksTo(s.b1), s.a1.Hears())
	}
	if err := s.eng.Resume(ctx, "c1", "bob"); err != nil {
		t.Fatalf("resume in a conference: %v", err)
	}
	s.settle()
	if !s.a1.TalksTo(s.b1) || !s.b1.TalksTo(s.c1) {
		t.Fatal("bob is not back after resume")
	}
	if err := s.eng.Transfer(ctx, "c1", "bob", "201"); !errors.Is(err, ErrNotTwoParties) {
		t.Errorf("transfer in a conference: %v", err)
	}
	// Alice leaves: bob and carol go on.
	s.advance(5 * time.Second)
	s.a1.HangUp()
	s.settle()
	if !s.b1.TalksTo(s.c1) {
		t.Fatal("bob and carol stopped talking when alice left")
	}
	s.advance(5 * time.Second)
	s.c1.HangUp()
	s.settle()
	rec := s.call("c1")
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:held", "hold:bob:merged", "conference::held", "hold:bob:resumed",
		"conference::left", "talk:carol:answered")
	if rec.Outcome != OutcomeAnswered || rec.TalkDuration() != 10*time.Second {
		t.Errorf("record %+v", rec)
	}
	if consult := s.call("c2"); legOf(t, consult, "c2-1").Result != LegMerged {
		t.Errorf("consultation call %+v", consult)
	}
	s.assertClean()
}

func TestTransferFromATrunkIsDeclined(t *testing.T) {
	h := newRoutingHarness(t)
	h.a1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
	h.a2.SetOnline(false)
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.advance(time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("no call")
	}
	h.carrierA.Transfer("202")
	h.settle()
	if got := h.carrierA.TransferStates(); !reflect.DeepEqual(got, []asterisk.TransferState{asterisk.TransferDeclined}) {
		t.Errorf("the provider was told %v", got)
	}
	if !h.a1.TalksTo(h.carrierA) {
		t.Error("the call broke")
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

// A caller who said no to recording (a call flow's answer) keeps the no in
// the call that takes them when two calls are joined, whichever survives.
func TestJoinedCallsKeepTheCallersNoToRecording(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.consulting()
	ctx := context.Background()
	if err := s.eng.WithCall(ctx, "c1", func(c *Call) error {
		c.SetValue(ValueRecording, "no")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.eng.JoinCalls(ctx, "c2", "c1", "bob"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	var got string
	if err := s.eng.WithCall(ctx, "c2", func(c *Call) error {
		got = c.StringValue(ValueRecording)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got != "no" {
		t.Errorf("the call alice is in now says %q about recording", got)
	}
	s.c1.HangUp()
	s.settle()
	s.assertClean()
}

// restart stops the engine and starts a fresh one that connects.
func (s *threeUsers) restart() {
	s.t.Helper()
	s.stopEngine()
	s.startEngine()
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.settle()
}

// A call bob put through blindly to carol, whose phone rings at a restart,
// rings on: alice hears the music, and carol's answer connects them
// (#2016).
func TestABlindTransferThatRingsAtARestartIsAnsweredAfterIt(t *testing.T) {
	s := newThreeUsers(t, defaults(), fake.Behaviour{})
	s.talking()
	if !s.b1.Transfer("203") {
		t.Fatal("bob could not transfer")
	}
	s.advance(time.Second)
	if !s.c1.Ringing() || s.a1.Hears() != "moh" {
		t.Fatalf("carol rings %v, alice hears %q", s.c1.Ringing(), s.a1.Hears())
	}
	s.restart()
	s.advance(3 * time.Second)
	if !s.c1.Ringing() || s.a1.Hears() != "moh" {
		t.Fatalf("after the restart carol rings %v, alice hears %q: %v", s.c1.Ringing(), s.a1.Hears(), s.ast.Leftovers())
	}
	s.c1.Answer()
	s.settle()
	if !s.a1.TalksTo(s.c1) || !s.c1.TalksTo(s.a1) {
		t.Fatalf("alice and carol do not talk: %v", s.ast.Leftovers())
	}
	s.a1.HangUp()
	s.settle()
	rec := s.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.AnsweredBy == nil {
		t.Errorf("record %+v", rec)
	}
	s.assertClean()
}

// A call bob holds through the API while he asks carol on another call (the
// console's attended transfer) stays on hold across a restart, and bob can
// join the two calls or take alice back after it (#2016).
func TestACallHeldThroughTheAPIGoesOnAcrossARestart(t *testing.T) {
	for _, then := range []string{"join", "resume"} {
		t.Run(then, func(t *testing.T) {
			s := newThreeUsers(t, defaults(), fake.Behaviour{AnswerAfter: time.Second})
			ctx := t.Context()
			s.talking()
			if err := s.eng.Hold(ctx, "c1", "bob"); err != nil {
				t.Fatal(err)
			}
			s.settle()
			s.b1.Dial("203")
			s.advance(2 * time.Second)
			if s.a1.Hears() != "moh" || !s.b1.TalksTo(s.c1) {
				t.Fatalf("alice hears %q, bob talks to carol %v", s.a1.Hears(), s.b1.TalksTo(s.c1))
			}
			s.restart()
			s.advance(3 * time.Second)
			if s.a1.Calls() != 1 || s.a1.Hears() != "moh" {
				t.Fatalf("after the restart alice has %d calls and hears %q: %v", s.a1.Calls(), s.a1.Hears(), s.ast.Leftovers())
			}
			if then == "join" {
				if err := s.eng.JoinCalls(ctx, "c1", "c2", "bob"); err != nil {
					t.Fatal(err)
				}
				s.settle()
				if !s.a1.TalksTo(s.c1) || !s.c1.TalksTo(s.a1) {
					t.Fatalf("alice and carol do not talk after the join: %v", s.ast.Leftovers())
				}
				s.a1.HangUp()
			} else {
				s.c1.HangUp()
				s.settle()
				if err := s.eng.Resume(ctx, "c1", "bob"); err != nil {
					t.Fatal(err)
				}
				s.settle()
				if !s.a1.TalksTo(s.b1) || s.a1.Hears() == "moh" {
					t.Fatalf("alice and bob do not talk after the resume: %v", s.ast.Leftovers())
				}
				s.a1.HangUp()
			}
			s.advance(time.Minute)
			s.assertClean()
		})
	}
}

// A blind transfer whose target does not answer rings the transferrer
// again also after a restart, once the ring time that began before the
// restart is up, and the transferrer sees the transferred party (#2016).
func TestABlindTransferNotAnsweredRingsTheTransferrerAgainAfterARestart(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.talking()
	s.b1.SetBehaviour(fake.Behaviour{})
	if !s.b1.Transfer("203") {
		t.Fatal("bob could not transfer")
	}
	s.settle()
	ringing := s.clk.Now()
	s.advance(time.Second)
	s.restart()
	s.advance(defaults().TransferRingTimeout - 2*time.Second - s.clk.Now().Sub(ringing))
	if s.b1.Ringing() {
		t.Fatal("bob is rung again before carol's ring time is up")
	}
	// The ring time counts from when carol's phone began to ring, not
	// from the restart
	s.advance(2*time.Second + 100*time.Millisecond)
	if !s.b1.Ringing() {
		t.Fatalf("bob is not rung again after carol did not answer: %v", s.ast.Leftovers())
	}
	if got := s.b1.ShownCaller(); got.Number != "201" {
		t.Errorf("bob sees %+v, want alice", got)
	}
	s.b1.Answer()
	s.settle()
	if !s.a1.TalksTo(s.b1) {
		t.Fatalf("alice and bob do not talk: %v", s.ast.Leftovers())
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// When the caller transferred and the target does not answer, the caller
// is rung again after a restart and sees the party it transferred, not
// itself (#2016).
func TestARingBackAfterARestartShowsTheTransferredParty(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.talking()
	s.a1.SetBehaviour(fake.Behaviour{})
	if !s.a1.Transfer("203") {
		t.Fatal("alice could not transfer")
	}
	s.settle()
	s.advance(time.Second)
	s.restart()
	s.advance(defaults().TransferRingTimeout)
	if !s.a1.Ringing() {
		t.Fatalf("alice is not rung again after carol did not answer: %v", s.ast.Leftovers())
	}
	if got := s.a1.ShownCaller(); got.Number != "202" || got.Name != "Bob Example" {
		t.Errorf("alice sees %+v, want bob", got)
	}
	s.a1.Answer()
	s.settle()
	if !s.b1.TalksTo(s.a1) {
		t.Fatalf("bob and alice do not talk: %v", s.ast.Leftovers())
	}
	s.b1.HangUp()
	s.settle()
	s.assertClean()
}

// routedRinger is what a test's Route gives for an extension: the
// destination's own ringer, which a parked call that comes back must not
// get after a restart.
type routedRinger struct{ *RingExtension }

func (routedRinger) Name() string { return "routed" }

// A parked call that comes back to its parker rings through the engine's
// own ringer after a restart, as before it: not through the extension's
// destination (its status rules) (#2016).
func TestAParkedCallComingBackKeepsItsRingerAcrossARestart(t *testing.T) {
	w := newParkWorld(t, twoSlots())
	w.cfg.Route = func(c *Call, d Destination) Application {
		if d.Kind == DestinationExtension {
			return routedRinger{NewRingExtension(d.Extension, 30*time.Second)}
		}
		id := d.ID
		if id == "" {
			id = d.Extension.ID
		}
		app, _ := c.e.dests.Application(c, Ref{Kind: d.Kind, ID: id})
		return app
	}
	w.restart()
	w.talking()
	if !w.a1.Transfer("701") {
		t.Fatal("alice could not transfer")
	}
	w.settle()
	w.advance(61 * time.Second)
	if !w.a1.Ringing() {
		t.Fatalf("the call does not come back to alice: %v", w.ast.Leftovers())
	}
	w.restart()
	var app string
	if err := w.eng.WithCall(t.Context(), "c1", func(c *Call) error { app = c.App().Name(); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, plain := map[string]bool{"ring_extension": true}[app]; !plain || !w.a1.Ringing() {
		t.Fatalf("after the restart the call rings through %q, alice rings %v", app, w.a1.Ringing())
	}
	w.a1.Answer()
	w.settle()
	if !w.a1.TalksTo(w.b1) {
		t.Fatalf("alice and bob do not talk: %v", w.ast.Leftovers())
	}
	w.b1.HangUp()
	w.settle()
	w.assertClean()
}

// A restart while the transferrer's phone rings again leaves it ringing
// through the engine's own ringer, not the extension's routing, and its
// answer connects the transferred party (#2016).
func TestARestartDuringTheRingBackKeepsItRinging(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.cfg.Route = func(c *Call, d Destination) Application {
		if d.Kind == DestinationExtension {
			return routedRinger{NewRingExtension(d.Extension, 30*time.Second)}
		}
		return nil
	}
	s.talking()
	s.b1.SetBehaviour(fake.Behaviour{})
	if !s.b1.Transfer("203") {
		t.Fatal("bob could not transfer")
	}
	s.settle()
	s.advance(defaults().TransferRingTimeout + time.Second)
	if !s.b1.Ringing() {
		t.Fatalf("bob is not rung again: %v", s.ast.Leftovers())
	}
	s.restart()
	var app string
	if err := s.eng.WithCall(t.Context(), "c1", func(c *Call) error { app = c.App().Name(); return nil }); err != nil {
		t.Fatal(err)
	}
	if app != "ring_extension" || !s.b1.Ringing() {
		t.Fatalf("after the restart the call rings through %q, bob rings %v", app, s.b1.Ringing())
	}
	s.b1.Answer()
	s.settle()
	if !s.a1.TalksTo(s.b1) {
		t.Fatalf("alice and bob do not talk: %v", s.ast.Leftovers())
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// After a restart only the party who held the call through the API can
// resume it or join it: another extension cannot (#2016).
func TestOnlyTheHolderControlsAHeldCallAfterARestart(t *testing.T) {
	s := newThreeUsers(t, defaults(), fake.Behaviour{AnswerAfter: time.Second})
	ctx := t.Context()
	s.talking()
	if err := s.eng.Hold(ctx, "c1", "bob"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	s.restart()
	s.advance(2 * time.Second)
	if err := s.eng.Resume(ctx, "c1", "carol"); err == nil {
		t.Error("carol resumed bob's held call")
	}
	if err := s.eng.Resume(ctx, "c1", "alice"); err == nil {
		t.Error("alice resumed bob's hold")
	}
	if err := s.eng.Resume(ctx, "c1", "bob"); err != nil {
		t.Fatalf("bob cannot resume: %v", err)
	}
	s.settle()
	if !s.a1.TalksTo(s.b1) {
		t.Fatalf("alice and bob do not talk: %v", s.ast.Leftovers())
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// prompter plays a prompt to the caller, as a voice menu does, or, when it
// keeps the music, rings the caller as a ring group or forwarding does.
type prompter struct{ keeps bool }

func (p *prompter) Name() string           { return "prompter" }
func (p *prompter) KeepsBridgeMusic() bool { return p.keeps }
func (p *prompter) Enter(c *Call) {
	if p.keeps {
		c.RingCaller()
		return
	}
	_, _ = c.Play(c.Caller(), "sound:welcome")
}
func (p *prompter) Event(*Call, *Leg, asterisk.Event) {}
func (p *prompter) Timer(*Call, string)               {}
func (p *prompter) Leave(*Call)                       {}

// A caller blind-transferred to an application that talks to them hears it
// without the transfer's music; one that keeps the music, as ringing does,
// leaves it on, and the caller hears it instead of the ringing (#1759).
func TestATransferToAMenuStopsTheTransfersMusic(t *testing.T) {
	for _, keeps := range []bool{false, true} {
		t.Run(map[bool]string{false: "talks", true: "keeps"}[keeps], func(t *testing.T) {
			dests := NewDestinations(30 * time.Second)
			dests.Register("menu", ResolverFunc(func(c *Call, ref Ref) (Application, error) { return &prompter{keeps: keeps}, nil }))
			h := newHarness(t, func(c *Config) {
				c.Features = StaticFeatures{F: defaults()}
				c.Destinations = dests
				c.Directory = extraNumbers{Directory: c.Directory, resolve: func(n string) (Ref, bool) {
					return Ref{Kind: "menu", ID: "1"}, n == "500"
				}}
			})
			s := &threeUsers{harness: h}
			s.alice = h.user("alice", "201", "Alice Example")
			s.bob = h.user("bob", "202", "Bob Example")
			s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
			s.b1 = h.device(s.bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
			s.talking()
			if !s.b1.Transfer("500") {
				t.Fatal("no call to transfer")
			}
			s.settle()
			if got := s.a1.Hears(); (got == "moh") != keeps {
				t.Errorf("alice hears %s at the menu", got)
			}
			s.a1.HangUp()
			s.settle()
		})
	}
}

// refuseParties is a companion that refuses every change of parties, as
// a recording without consent for the new set of parties does.
type refuseParties struct{}

func (refuseParties) Name() string                              { return "refuse" }
func (refuseParties) Changed(*Call)                             {}
func (refuseParties) Event(*Call, *Leg, asterisk.Event)         {}
func (refuseParties) End(*Call)                                 {}
func (refuseParties) BeforePartyChange(*Call, PartyChange) bool { return false }

// When the one who made the call of three leaves, the other two stay
// connected only as a transfer of theirs would leave them: a companion
// that refuses the change ends the call for both, with the reason in the
// record (#283). Without such a refusal they go on (TestMergeMakesAConferenceOfThree).
func TestTheBuilderLeavingACallOfThreeEndsItWhenATransferWouldBeRefused(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.consulting()
	ctx := context.Background()
	if err := s.eng.Merge(ctx, "c1", "c2", "bob"); err != nil {
		t.Fatal(err)
	}
	s.settle()
	s.b1.Resume()
	s.settle()
	if err := s.eng.WithCall(ctx, "c1", func(c *Call) error { c.Attach(refuseParties{}); return nil }); err != nil {
		t.Fatal(err)
	}
	s.b1.HangUp()
	s.settle()
	if s.a1.TalksTo(s.c1) || s.a1.Calls() != 0 || s.c1.Calls() != 0 {
		t.Fatalf("alice and carol stay connected: talk %v, calls %d and %d", s.a1.TalksTo(s.c1), s.a1.Calls(), s.c1.Calls())
	}
	refused := false
	for _, seg := range s.call("c1").Segments {
		refused = refused || seg.Result == "transfer_refused"
	}
	if !refused {
		t.Errorf("the record does not say why: %+v", s.call("c1").Segments)
	}
	s.assertClean()
}

// A phone that cannot be told how its transfer went holds nobody up: the
// target rings, an emergency call of someone else goes out at once, and the
// phone's own call ends when the transfer was taken and goes on when it was
// refused.
func TestNobodyWaitsForThePhoneThatAskedForATransfer(t *testing.T) {
	for _, tc := range []struct {
		number string
		taken  bool
	}{{"203", true}, {"999", false}} {
		t.Run(tc.number, func(t *testing.T) {
			h := newRoutingHarness(t)
			h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
			h.a2.SetOnline(false)
			c1 := h.device(h.user("carol", "203", "Carol Example"), "c1", noAnswer())
			d1 := h.device(h.user("dave", "204", "Dave Example"), "d1", fake.Behaviour{})
			h.a1.Dial("202")
			h.advance(time.Second)

			h.ast.Stall("transfer progress", 1)
			h.b1.Transfer(tc.number)
			d1.Dial("112")
			// Not with settle, which waits for the phone's answer too
			began := time.Now()
			for !h.carrierA.Ringing() || tc.taken && !c1.Ringing() {
				if time.Since(began) > transferTellTime/2 {
					t.Fatalf("the calls wait for the phone: 112 rings %v, the target %v", h.carrierA.Ringing(), c1.Ringing())
				}
				time.Sleep(time.Millisecond)
			}
			if err := h.eng.Exec(t.Context(), func() {
				for _, l := range h.eng.calls["c1"].legs {
					if l.Device.ID == "b1" && l.Gone != tc.taken {
						t.Errorf("before the phone is told its leg counts as gone: %v", l.Gone)
					}
				}
			}); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if took := time.Since(began); took > transferTellTime+time.Second {
				t.Errorf("the phone was given up after %s, want %s", took, transferTellTime)
			}
			if got := h.b1.TransferStates(); len(got) != 0 {
				t.Errorf("bob's phone was told %v", got)
			}
			if h.a1.TalksTo(h.b1) == tc.taken {
				t.Errorf("alice and bob talk: %v", !tc.taken)
			}
			h.advance(time.Second)
			if !d1.TalksTo(h.carrierA) {
				t.Error("the emergency call is not connected")
			}
			d1.HangUp()
			h.a1.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

// tellsSlowly is an Asterisk that takes what a phone is told about its
// transfer one at a time.
type tellsSlowly struct {
	asterisk.Port
	told chan asterisk.TransferState
}

func (p tellsSlowly) TransferProgress(ctx context.Context, _ asterisk.ChannelID, state asterisk.TransferState) error {
	select {
	case p.told <- state:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// A phone is told about its transfers one after the other: a refusal that
// waits does for the next one too, then the transfer that was taken, and
// nothing after it.
func TestAPhoneIsToldAboutItsTransfersInOrder(t *testing.T) {
	told := make(chan asterisk.TransferState)
	h := newHarness(t, func(c *Config) { c.Asterisk = tellsSlowly{c.Asterisk, told} })
	ended := false
	if err := h.eng.Exec(t.Context(), func() {
		for range 4 {
			h.eng.declineTransfer("p-1")
		}
		h.eng.tellTransfer("p-1", transferAnswer{state: asterisk.TransferAnswered, then: func() { ended = true }})
		h.eng.declineTransfer("p-1")
	}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []asterisk.TransferState{asterisk.TransferDeclined, asterisk.TransferDeclined, asterisk.TransferAnswered} {
		if got := <-told; got != want {
			t.Errorf("answer %d is %q, want %q", i+1, got, want)
		}
	}
	h.settle()
	if !ended || len(h.eng.transferAnswers) != 0 {
		t.Errorf("after the last answer: ended %v, still to tell %v", ended, h.eng.transferAnswers)
	}
}

// stallsAt is an Asterisk through which a phone cannot be told.
type stallsAt struct {
	asterisk.Port
	asked chan asterisk.TransferState
}

func (p stallsAt) TransferProgress(ctx context.Context, _ asterisk.ChannelID, state asterisk.TransferState) error {
	p.asked <- state
	<-ctx.Done()
	return &asterisk.Error{Op: "transfer progress", Kind: asterisk.ErrUnavailable, Err: ctx.Err()}
}

// A phone that could not be told is left alone for a while, and a transfer
// that is taken meanwhile ends its call at once. That lasts until the pause
// is over or the channel ends.
func TestAPhoneThatCouldNotBeToldIsLeftAloneForAWhile(t *testing.T) {
	for _, over := range []string{"pause", "channel"} {
		t.Run("until the "+over+" ends", func(t *testing.T) {
			asked := make(chan asterisk.TransferState, 100)
			h := newHarness(t, func(c *Config) {
				c.Asterisk = stallsAt{c.Asterisk, asked}
				c.CommandTimeout = 100 * time.Millisecond
			})
			exec := func(fn func()) {
				t.Helper()
				if err := h.eng.Exec(t.Context(), fn); err != nil {
					t.Fatal(err)
				}
			}
			refuse := func(n int) {
				exec(func() {
					for range n {
						h.eng.declineTransfer("p-1")
					}
				})
			}
			ended := 0
			accept := func() {
				h.eng.tellTransfer("p-1", transferAnswer{state: asterisk.TransferAnswered, then: func() { ended++ }})
			}

			refuse(10)
			exec(accept)
			h.settle()
			exec(func() {
				if ended != 1 {
					t.Error("the transfer that waited did not end its call")
				}
				if accept(); ended != 2 {
					t.Error("the transfer taken in the pause did not end its call at once")
				}
			})
			refuse(10)
			h.settle()
			if n := len(asked); n != 1 {
				t.Fatalf("the phone was to be told %d times, want once", n)
			}

			if over == "pause" {
				h.advance(transferTellPause)
			} else {
				exec(func() { h.eng.handle(asterisk.ChannelDestroyed{Channel: asterisk.Channel{ID: "p-1"}}) })
			}
			refuse(1)
			h.settle()
			if n := len(asked); n != 2 {
				t.Errorf("the phone was to be told %d times after the %s ended, want once more", n, over)
			}
		})
	}
}

// A transfer from an app has no phone to tell: the call leaves the phone at
// once.
func TestATransferFromAnAppTellsThePhoneNothing(t *testing.T) {
	for _, how := range []string{"blind", "joined"} {
		t.Run(how, func(t *testing.T) {
			s := newThreeUsers(t, defaults(), fake.Behaviour{AnswerAfter: time.Second})
			s.talking()
			s.ast.Stall("transfer progress", 1)
			var err error
			if how == "blind" {
				err = s.eng.Transfer(t.Context(), "c1", "bob", "203")
			} else {
				if err := s.eng.Hold(t.Context(), "c1", "bob"); err != nil {
					t.Fatal(err)
				}
				s.b1.Dial("203")
				s.advance(2 * time.Second)
				err = s.eng.JoinCalls(t.Context(), "c1", "c2", "bob")
			}
			if err != nil {
				t.Fatal(err)
			}
			s.settle()
			if n := s.b1.Calls(); n != 0 {
				t.Errorf("bob's phone still has %d calls", n)
			}
			if slices.Contains(s.ast.Actions(), "stalled transfer progress") {
				t.Error("a phone was to be told that did not ask")
			}
			s.advance(2 * time.Second)
			if !s.a1.TalksTo(s.c1) {
				t.Fatal("alice and carol do not talk")
			}
			s.a1.HangUp()
			s.settle()
			s.assertClean()
		})
	}
}

// The server is killed after a phone was told that its transfer worked and
// before its call is ended: the next one finds a channel more in the call's
// bridge than it knows. The call goes on and that channel is hung up, an
// emergency call as any other.
func TestATransferredPhoneIsLetGoAfterARestart(t *testing.T) {
	for _, number := range []string{"203", "112"} {
		for _, how := range []string{"blind", "attended"} {
			t.Run(number+" "+how, func(t *testing.T) {
				h := newRoutingHarness(t)
				h.a2.SetOnline(false)
				h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
				far := h.device(h.user("carol", "203", "Carol Example"), "c1", fake.Behaviour{AnswerAfter: 3 * time.Second})
				if number == "112" {
					far = h.carrierA
					far.SetBehaviour(fake.Behaviour{AnswerAfter: 3 * time.Second})
				}
				h.a1.Dial("202")
				h.advance(time.Second)
				if how == "attended" {
					h.b1.Dial(number)
					h.advance(4 * time.Second)
					h.ast.Stall("transfer progress", 1)
					h.b1.AttendedTransfer()
				} else {
					h.ast.Stall("transfer progress", 1)
					h.b1.Transfer(number)
				}
				began := time.Now()
				for !(far.Ringing() || h.a1.TalksTo(far)) {
					if time.Since(began) > transferTellTime/2 {
						t.Fatal("the transfer was not carried out")
					}
					time.Sleep(time.Millisecond)
				}
				time.Sleep(200 * time.Millisecond) // the call's snapshot is written
				h.stopEngine()
				if h.b1.Calls() == 0 {
					t.Fatal("bob's phone was let go before the restart")
				}
				h.startEngine()
				h.ast.Disconnect()
				h.ast.Reconnect()
				h.advance(5 * time.Second)
				if !h.a1.TalksTo(far) {
					t.Fatalf("alice does not talk to %s after the restart: %v", number, h.ast.Leftovers())
				}
				// An attended one leaves the phone's second call too, which
				// the orphan clean-up ends
				h.advance(time.Minute)
				if n := h.b1.Calls(); n != 0 || !h.a1.TalksTo(far) {
					t.Errorf("a minute later bob's phone has %d calls, alice talks to %s: %v", n, number, h.a1.TalksTo(far))
				}
				h.a1.HangUp()
				h.settle()
				h.assertClean()
			})
		}
	}
}
