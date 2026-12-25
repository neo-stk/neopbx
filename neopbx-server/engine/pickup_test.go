package engine

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// pickupOffice has alice (201), bob (202) and dave (204) in department
// d1, carol (203) in d1 who picks up, and erik (301) in d2.
type pickupOffice struct {
	*harness
	a1, b1, c1, d1, e1 *fake.Phone
}

func newPickupOffice(t *testing.T, change ...func(*Config)) *pickupOffice {
	h := newHarness(t, append([]func(*Config){func(c *Config) { c.Pickup.Code = "*20*" }}, change...)...)
	o := &pickupOffice{harness: h}
	add := func(id, ext, name, dept string) Extension {
		u := Extension{ID: id, Number: ext, Name: name, DepartmentID: dept}
		h.dir.AddExtension(u)
		return u
	}
	o.a1 = h.device(add("alice", "201", "Alice", "d1"), "a1", fake.Behaviour{})
	o.b1 = h.device(add("bob", "202", "Bob", "d1"), "b1", fake.Behaviour{})
	o.c1 = h.device(add("carol", "203", "Carol", "d1"), "c1", fake.Behaviour{})
	o.d1 = h.device(add("dave", "204", "Dave", "d1"), "d1", fake.Behaviour{})
	o.e1 = h.device(add("erik", "301", "Erik", "d2"), "e1", fake.Behaviour{})
	return o
}

func TestDirectedPickupTakesTheCallThatRingsAtTheExtension(t *testing.T) {
	o := newPickupOffice(t)
	o.a1.Dial("202")
	o.advance(2 * time.Second)
	if !o.b1.Ringing() {
		t.Fatal("bob does not ring")
	}
	o.c1.Dial("*20*202")
	o.settle()

	if o.b1.Calls() != 0 {
		t.Fatal("bob's phone still rings after the pickup")
	}
	if !o.a1.TalksTo(o.c1) || !o.c1.TalksTo(o.a1) {
		t.Fatal("the caller and the picking phone do not talk both ways")
	}
	live := o.liveCalls()
	if len(live) != 1 || live[0].ID != "c1" || live[0].State != CallTalking || live[0].AnsweredBy == nil || live[0].AnsweredBy.DeviceID != "c1" {
		t.Fatalf("live calls %+v", live)
	}
	rec := o.call("c1")
	if rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "carol" || rec.AnsweredBy.Extension != "203" {
		t.Errorf("answered by %+v", rec.AnsweredBy)
	}
	if l := o.legResult(rec, "b1"); l.Result != LegAnsweredElsewhere || l.Cause != asterisk.CauseAnsweredElsewhere {
		t.Errorf("bob's leg %+v", l)
	}
	var picked *LegRecord
	for i, l := range rec.Legs {
		if l.Role == RolePickup {
			picked = &rec.Legs[i]
		}
	}
	if picked == nil || picked.DeviceID != "c1" || picked.ExtensionID != "carol" || picked.AnsweredAt.IsZero() {
		t.Fatalf("no pickup leg for carol's phone: %+v", rec.Legs)
	}
	if len(rec.Segments) < 2 || rec.Segments[0].Kind != "ring" || rec.Segments[0].Result != "picked_up" || rec.Segments[1].Kind != "talk" || rec.Segments[1].ExtensionID != "carol" {
		t.Errorf("segments %+v", rec.Segments)
	}
	if _, ok := o.journal.Get("c2"); ok {
		t.Error("the pickup has a journal record of its own")
	}

	o.c1.HangUp()
	o.settle()
	if o.a1.Calls() != 0 {
		t.Fatal("the caller still has the call after the picking phone hung up")
	}
	if rec := o.call("c1"); rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCallee {
		t.Errorf("outcome %s ended by %s", rec.Outcome, rec.EndedBy)
	}
	o.assertClean()
}

func TestGroupPickupTakesTheCallThatRangLongest(t *testing.T) {
	o := newPickupOffice(t)
	o.e1.Dial("204") // erik calls dave first
	o.advance(time.Second)
	o.a1.Dial("202") // then alice calls bob
	o.advance(time.Second)
	o.c1.Dial("*20*")
	o.settle()

	if !o.e1.TalksTo(o.c1) {
		t.Fatal("the group pickup did not take the call that rang longest")
	}
	if o.d1.Calls() != 0 || !o.b1.Ringing() {
		t.Fatalf("dave has %d calls, bob rings %v", o.d1.Calls(), o.b1.Ringing())
	}
	o.c1.HangUp()
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}

func TestGroupPickupSkipsExtensionsThePickerMayNotPickUp(t *testing.T) {
	o := newPickupOffice(t)
	o.a1.Dial("202")
	o.advance(time.Second)
	o.e1.Dial("*20*") // erik is in another department
	o.settle()

	if !o.b1.Ringing() || o.a1.TalksTo(o.e1) {
		t.Fatal("a phone of another department picked up the call")
	}
	if rec := o.call("c2"); rec.Outcome != OutcomeNothingToPickUp || rec.From.ExtensionID != "erik" {
		t.Errorf("the pickup's record %+v", rec)
	}
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}

func TestDirectedPickupAcrossDepartmentsIsRefused(t *testing.T) {
	o := newPickupOffice(t)
	o.a1.Dial("202")
	o.advance(time.Second)
	o.e1.Dial("*20*202")
	o.settle()

	if !o.b1.Ringing() {
		t.Fatal("bob stopped ringing after a refused pickup")
	}
	if o.e1.Calls() != 0 {
		t.Error("the refused pickup was not hung up")
	}
	rec := o.call("c2")
	if rec.Outcome != OutcomePickupRefused || rec.To.ExtensionID != "bob" || rec.Cause != asterisk.CauseRejected {
		t.Errorf("the pickup's record %+v", rec)
	}
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}

func TestPickupRulesComeFromTheConfig(t *testing.T) {
	var asked [][2]string
	o := newPickupOffice(t, func(c *Config) {
		c.Pickup.Allowed = func(_ context.Context, picker, target Extension) bool {
			asked = append(asked, [2]string{picker.ID, target.ID})
			return picker.ID == "erik"
		}
	})
	o.a1.Dial("202")
	o.advance(time.Second)
	o.e1.Dial("*20*202")
	o.settle()
	if !o.a1.TalksTo(o.e1) {
		t.Fatal("the rule allowed erik, but he did not get the call")
	}
	if !slices.Contains(asked, [2]string{"erik", "bob"}) {
		t.Errorf("the rule was asked %v", asked)
	}
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}

func TestPickupWithNothingRingingEndsAtOnce(t *testing.T) {
	o := newPickupOffice(t)
	o.c1.Dial("*20*202")
	o.settle()
	if o.c1.Calls() != 0 {
		t.Fatal("the pickup was not hung up")
	}
	if rec := o.call("c1"); rec.Outcome != OutcomeNothingToPickUp || rec.Cause != asterisk.CauseUnallocated {
		t.Errorf("record %+v", rec)
	}
	o.assertClean()
}

func TestWithoutAPickupCodeTheNumberIsDialled(t *testing.T) {
	o := newPickupOffice(t, func(c *Config) { c.Pickup.Code = "" })
	o.a1.Dial("202")
	o.advance(time.Second)
	o.c1.Dial("*20*202")
	o.settle()
	if !o.b1.Ringing() {
		t.Fatal("bob stopped ringing")
	}
	if rec := o.call("c2"); rec.Outcome != OutcomeUnknownNumber {
		t.Errorf("outcome %s", rec.Outcome)
	}
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}

func TestHoldShowsInTheLiveCall(t *testing.T) {
	o := newPickupOffice(t)
	o.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
	o.a1.Dial("202")
	o.advance(2 * time.Second)
	o.b1.Hold()
	o.settle()
	live := o.liveCalls()
	if len(live) != 1 || !live[0].Held || live[0].HeldBy == nil || live[0].HeldBy.DeviceID != "b1" {
		t.Fatalf("live calls %+v", live)
	}
	o.b1.Resume()
	o.settle()
	if live := o.liveCalls(); live[0].Held || live[0].HeldBy != nil {
		t.Fatalf("still held: %+v", live)
	}
	types := o.sink.Types("c1")
	if !slices.Contains(types, LiveCallHeld) || !slices.Contains(types, LiveCallResumed) {
		t.Errorf("live events %v", types)
	}
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}

// With a dial code table the pickup code is the table's: an admin's own
// code picks up, the default one is just a number then, and a table
// without the pickup row turns pickup off.
func TestThePickupCodeComesFromTheDialCodeTable(t *testing.T) {
	codes := &changingCodes{codes: []FeatureCode{{Code: "*7*", Feature: FeaturePickup}}}
	o := newPickupOffice(t, func(c *Config) { c.DialCodes = NewDialCodes(codes) })
	o.a1.Dial("202")
	o.advance(2 * time.Second)
	o.c1.Dial("*20*202")
	o.settle()
	if !o.b1.Ringing() || o.a1.TalksTo(o.c1) {
		t.Fatal("the default code picked up although the table names another")
	}
	o.c1.HangUp()
	o.settle()
	o.c1.Dial("*7*202")
	o.settle()
	if o.b1.Calls() != 0 || !o.a1.TalksTo(o.c1) {
		t.Fatal("the table's code did not pick up")
	}
	o.a1.HangUp()
	o.settle()

	codes.set(nil)
	o.a1.Dial("202")
	o.advance(2 * time.Second)
	o.c1.Dial("*7*202")
	o.settle()
	if !o.b1.Ringing() || o.a1.TalksTo(o.c1) {
		t.Fatal("a table without the pickup row still picks up")
	}
	o.c1.HangUp()
	o.a1.HangUp()
	o.settle()
}

// changingCodes is a dial code table a test changes while the engine runs.
type changingCodes struct {
	mu    sync.Mutex
	codes []FeatureCode
}

func (c *changingCodes) FeatureCodes(context.Context) ([]FeatureCode, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.codes, nil
}

func (c *changingCodes) set(codes []FeatureCode) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.codes = codes
}

// Group pickup takes the call that has rung longest, not the one that
// started first: a call that took a while to reach a ringing phone comes
// after one that has rung longer (#352).
func TestGroupPickupGoesByRingingTimeNotStartTime(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Pickup.Code = "*20*" })
	add := func(id, ext, name, dept string, b fake.Behaviour, dev string) *fake.Phone {
		u := Extension{ID: id, Number: ext, Name: name, DepartmentID: dept}
		h.dir.AddExtension(u)
		return h.device(u, dev, b)
	}
	a1 := add("alice", "201", "Alice", "d1", fake.Behaviour{}, "a1")
	b1 := add("bob", "202", "Bob", "d1", fake.Behaviour{}, "b1")
	c1 := add("carol", "203", "Carol", "d1", fake.Behaviour{}, "c1")
	d1 := add("dave", "204", "Dave", "d1", fake.Behaviour{RespondAfter: 3 * time.Second}, "d1")
	e1 := add("erik", "301", "Erik", "d2", fake.Behaviour{}, "e1")

	e1.Dial("204") // starts first, but dave's phone rings only after 3 s
	h.advance(time.Second)
	a1.Dial("202") // bob rings at once
	h.advance(3 * time.Second)
	if !d1.Ringing() || !b1.Ringing() {
		t.Fatalf("dave rings %v, bob rings %v", d1.Ringing(), b1.Ringing())
	}
	c1.Dial("*20*")
	h.settle()
	if !a1.TalksTo(c1) {
		t.Fatal("the group pickup did not take bob's call, which rang longest")
	}
	if !d1.Ringing() {
		t.Error("dave stopped ringing")
	}
	c1.HangUp()
	e1.HangUp()
	h.settle()
	h.assertClean()
}

// A directed pickup of an extension the picker may not pick up is refused
// the same way whether or not a call rings there, so the refusal tells
// nothing about the other extension (#352).
func TestARefusedPickupLooksTheSameWhetherOrNotItRings(t *testing.T) {
	o := newPickupOffice(t)
	o.e1.Dial("*20*202") // nothing rings at bob
	o.settle()
	quiet := o.call("c1")
	o.a1.Dial("202")
	o.advance(time.Second)
	o.e1.Dial("*20*202") // now bob rings
	o.settle()
	ringing := o.call("c3")
	for _, rec := range []CallRecord{quiet, ringing} {
		if rec.Outcome != OutcomePickupRefused || rec.Cause != asterisk.CauseRejected || rec.To.ExtensionID != "bob" {
			t.Errorf("a refused pickup: %s %v to %+v", rec.Outcome, rec.Cause, rec.To)
		}
	}
	if !o.b1.Ringing() {
		t.Fatal("bob stopped ringing")
	}
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}

// In multi-company mode a pickup at an extension of another company ends
// like one at an unknown number, unless the rule lets the caller pick up
// there.
func TestAPickupAtAnotherCompanysExtensionEndsLikeAtAnUnknownNumber(t *testing.T) {
	allowed := false
	o := newPickupOffice(t, func(c *Config) {
		c.Routing = StaticRouting{R: &Routing{MultiCompany: true,
			Departments:     map[Ref]string{{Kind: DestinationExtension, ID: "bob"}: "d1", {Kind: DestinationExtension, ID: "erik"}: "d2"},
			DepartmentKinds: map[DestinationKind]bool{DestinationExtension: true}}}
		c.Pickup.Allowed = func(context.Context, Extension, Extension) bool { return allowed }
	})
	o.e1.Dial("*20*202")
	o.settle()
	o.e1.Dial("*20*999")
	o.settle()
	for i, dialled := range []string{"*20*202", "*20*999"} {
		rec := o.call([]string{"c1", "c2"}[i])
		if rec.Outcome != OutcomeNothingToPickUp || rec.Cause != asterisk.CauseUnallocated || rec.To != (Party{Number: dialled}) {
			t.Errorf("%s: %s %v to %+v", dialled, rec.Outcome, rec.Cause, rec.To)
		}
	}
	allowed = true
	o.e1.Dial("*20*202")
	o.settle()
	if rec := o.call("c3"); rec.Outcome != OutcomeNothingToPickUp || rec.To.Name != "Bob" || rec.To.Number != "*20*202" {
		t.Errorf("allowed there: %s to %+v", rec.Outcome, rec.To)
	}
	o.assertClean()
}

// A pickup code is matched by its start, but never takes an emergency
// number that starts like it: #31#112 is an emergency call also with the
// pickup code #3.
func TestAPickupCodeNeverTakesAnEmergencyNumber(t *testing.T) {
	r := &Routing{
		Plan:      germany(t),
		Trunks:    map[string]Trunk{"1": {ID: "1", Name: "Carrier A", Enabled: true, Outbound: true, MainNumber: "+493023125000"}},
		Emergency: EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
	}
	h := newHarness(t, func(c *Config) {
		c.Routing = StaticRouting{R: r}
		c.Pickup.Code = "#3"
	})
	a1 := h.device(h.user("alice", "201", "Alice"), "a1", fake.Behaviour{})
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("#31#112")
	h.advance(2 * time.Second)
	if rec := h.call("c1"); !rec.Emergency || !a1.TalksTo(carrier) || len(carrier.Dials()) != 1 {
		t.Fatalf("record %+v, carrier %v", rec, carrier.Dials())
	}
	a1.HangUp()
	h.settle()
	h.assertClean()
}

// The pickup rule may read the store: the engine asks it beside its loop,
// which goes on meanwhile, and the pickup goes on once it answered
// (#1053).
func TestThePickupRuleIsAskedBesideTheLoop(t *testing.T) {
	release := make(chan struct{})
	asked := make(chan struct{}, 1)
	o := newPickupOffice(t, func(c *Config) {
		c.Pickup.Allowed = func(context.Context, Extension, Extension) bool {
			select {
			case asked <- struct{}{}:
			default:
			}
			<-release
			return true
		}
	})
	o.a1.Dial("202")
	o.advance(2 * time.Second)
	o.c1.Dial("*20*202")
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("the rule was not asked")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	_, err := o.eng.Calls(ctx)
	cancel()
	close(release)
	if err != nil {
		t.Fatalf("the engine loop waits for the pickup rule: %v", err)
	}
	o.settle()
	if !o.a1.TalksTo(o.c1) {
		t.Fatal("the pickup did not go on after the rule answered")
	}
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}

// A group pickup asks the rule once, for every extension where a call
// rings (Pickup.AllowedAll), and takes the call that rang longest at one
// it may pick up.
func TestAGroupPickupAsksTheRuleOnceForEveryExtension(t *testing.T) {
	var mu sync.Mutex
	var asked [][]string
	o := newPickupOffice(t, func(c *Config) {
		c.Pickup.AllowedAll = func(_ context.Context, _ Extension, targets []Extension) map[string]bool {
			mu.Lock()
			defer mu.Unlock()
			var ids []string
			out := map[string]bool{}
			for _, x := range targets {
				ids = append(ids, x.ID)
				out[x.ID] = x.ID == "dave"
			}
			slices.Sort(ids)
			asked = append(asked, ids)
			return out
		}
	})
	o.a1.Dial("202")
	o.advance(2 * time.Second)
	o.e1.Dial("204")
	o.advance(2 * time.Second)
	o.c1.Dial("*20*")
	o.settle()
	mu.Lock()
	got := asked
	mu.Unlock()
	if len(got) != 1 || !slices.Equal(got[0], []string{"bob", "dave"}) {
		t.Fatalf("the rule was asked %v", got)
	}
	if !o.e1.TalksTo(o.c1) || !o.b1.Ringing() {
		t.Fatalf("carol did not take the call at dave, the one she may pick up: e1-c1 %v, bob rings %v", o.e1.TalksTo(o.c1), o.b1.Ringing())
	}
	o.a1.HangUp()
	o.e1.HangUp()
	o.settle()
	o.assertClean()
}

// heldRule is a pickup rule that answers allowed once released, and says
// when it is asked.
func heldRule() (rule func(context.Context, Extension, Extension) bool, asked chan struct{}, release chan struct{}) {
	asked, release = make(chan struct{}, 1), make(chan struct{})
	return func(context.Context, Extension, Extension) bool {
		select {
		case asked <- struct{}{}:
		default:
		}
		<-release
		return true
	}, asked, release
}

func waitAsked(t *testing.T, asked chan struct{}) {
	t.Helper()
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the rule was not asked")
	}
}

// A rule that never answers, whatever it does with its context, holds the
// picker for pickupRuleWait at most: the pickup then ends as one that
// finds nothing, and the call that rings goes on ringing.
func TestAPickupRuleThatDoesNotAnswerEndsThePickupInTime(t *testing.T) {
	rule, asked, release := heldRule()
	defer close(release)
	o := newPickupOffice(t, func(c *Config) { c.Pickup.Allowed = rule })
	o.a1.Dial("202")
	o.advance(2 * time.Second)
	o.c1.Dial("*20*202")
	waitAsked(t, asked)
	o.clk.Advance(pickupRuleWait + time.Second)
	deadline := time.Now().Add(3 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		calls, err := o.eng.Calls(ctx)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if len(calls) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the picker still waits for the rule: %d calls", len(calls))
		}
		time.Sleep(10 * time.Millisecond)
	}
	if rec := o.call("c2"); rec.Outcome != OutcomeNothingToPickUp {
		t.Errorf("the picker's call ended %s", rec.Outcome)
	}
	if !o.b1.Ringing() {
		t.Error("bob's phone stopped ringing")
	}
}

// A call answered while the rule is asked is no longer there to pick up:
// the picker does not get it and hears the usual notice. The rule answers
// only once the engine has seen the answer: an answer still on its way
// from Asterisk when the rule answers loses to the pickup, which is the
// race of two people answering at once (bob's leg then ends as answered
// elsewhere, alice talks to carol).
func TestACallAnsweredWhileTheRuleIsAskedIsNotPickedUp(t *testing.T) {
	rule, asked, release := heldRule()
	o := newPickupOffice(t, func(c *Config) { c.Pickup.Allowed = rule })
	o.a1.Dial("202")
	o.advance(2 * time.Second)
	o.c1.Dial("*20*202")
	waitAsked(t, asked)
	o.b1.Answer()
	for deadline := time.Now().Add(5 * time.Second); !slices.Contains(o.sink.Types("c1"), LiveCallAnswered); {
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("the engine did not see bob's answer")
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(release)
	o.settle()
	if !o.a1.TalksTo(o.b1) || o.c1.Calls() != 0 {
		t.Fatalf("alice talks to bob %v, carol has %d calls", o.a1.TalksTo(o.b1), o.c1.Calls())
	}
	if rec := o.call("c2"); rec.Outcome != OutcomeNothingToPickUp {
		t.Errorf("the picker's call ended %s", rec.Outcome)
	}
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}

// A picker who hangs up while the rule is asked takes nothing over: the
// call goes on ringing at bob.
func TestAPickerWhoHangsUpDuringTheWaitTakesNothingOver(t *testing.T) {
	rule, asked, release := heldRule()
	o := newPickupOffice(t, func(c *Config) { c.Pickup.Allowed = rule })
	o.a1.Dial("202")
	o.advance(2 * time.Second)
	picker := o.c1.Dial("*20*202")
	waitAsked(t, asked)
	o.c1.HangUp()
	// The hang-up ends the picker's call before the rule answers
	for deadline := time.Now().Add(5 * time.Second); !slices.Contains(o.sink.Types("c2"), LiveCallEnded); {
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("the picker's call did not end at its hang-up")
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(release)
	o.settle()
	// Nothing more happens to the picker's call: no answer to Asterisk
	// for its gone channel, no live event after its end
	if o.ast.Did("answer " + string(picker)) {
		t.Errorf("the engine answered the picker's gone channel: %v", o.ast.Actions())
	}
	types := o.sink.Types("c2")
	if n := len(types); n > 0 && types[n-1] != LiveCallEnded {
		t.Errorf("the picker's call has live events after its end: %v", types)
	}
	if !o.b1.Ringing() || o.a1.Hears() != "ringback" {
		t.Fatalf("after the picker hung up: bob rings %v, alice hears %s", o.b1.Ringing(), o.a1.Hears())
	}
	if rec := o.call("c1"); !rec.EndedAt.IsZero() {
		t.Fatalf("alice's call ended: %s", rec.Outcome)
	}
	o.b1.Answer()
	o.settle()
	if !o.a1.TalksTo(o.b1) {
		t.Fatal("bob's answer does not connect alice")
	}
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}
