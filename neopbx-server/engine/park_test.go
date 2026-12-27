package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// extraNumbers is a directory that also knows the numbers of parking and
// conference rooms, as the server's directory does.
type extraNumbers struct {
	Directory
	resolve func(number string) (Ref, bool)
}

func (d extraNumbers) ResolveNumber(ctx context.Context, number string) (Destination, error) {
	if ref, ok := d.resolve(number); ok {
		return Destination{Kind: ref.Kind, ID: ref.ID, Number: number}, nil
	}
	return d.Directory.ResolveNumber(ctx, number)
}

// parkWorld is three users with two slots, 701 and 702.
type parkWorld struct {
	*threeUsers
	slots   []ParkSlot
	mu      sync.Mutex
	changes []string
}

func newParkWorld(t *testing.T, slots []ParkSlot, change ...func(*Parking)) *parkWorld {
	t.Helper()
	return newParkWorldWith(t, slots, func(*Config) {}, change...)
}

func newParkWorldWith(t *testing.T, slots []ParkSlot, engine func(*Config), change ...func(*Parking)) *parkWorld {
	t.Helper()
	w := &parkWorld{slots: slots}
	p := &Parking{Source: StaticParkSlots(slots), OnChange: func(s ParkSlot, calls []ParkedCall) {
		w.mu.Lock()
		defer w.mu.Unlock()
		var ids []string
		for _, c := range calls {
			ids = append(ids, c.CallID)
		}
		w.changes = append(w.changes, s.Number+"="+strings.Join(ids, ","))
	}}
	for _, fn := range change {
		fn(p)
	}
	h := newHarness(t, func(c *Config) {
		c.Features = StaticFeatures{F: DefaultFeatures()}
		c.Parking = p
		engine(c)
		inner := c.Directory
		c.Directory = extraNumbers{Directory: inner, resolve: func(n string) (Ref, bool) {
			return ResolveParkNumber(n, DefaultParkCodes, slots)
		}}
	})
	s := &threeUsers{harness: h}
	s.alice = h.user("alice", "201", "Alice Example")
	s.bob = h.user("bob", "202", "Bob Example")
	s.carol = h.user("carol", "203", "Carol Example")
	s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = h.device(s.bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	s.c1 = h.device(s.carol, "c1", fake.Behaviour{})
	w.threeUsers = s
	return w
}

func twoSlots() []ParkSlot {
	return []ParkSlot{
		{ID: "s1", Number: "701", Name: "Front desk", Timeout: time.Minute},
		{ID: "s2", Number: "702", Name: "Back office", Timeout: time.Minute},
	}
}

func (w *parkWorld) parked(slotID string) []ParkedCall {
	w.t.Helper()
	m, err := w.eng.Parked(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return m[slotID]
}

func TestABlindTransferToASlotParksTheCallAndDiallingTheSlotTakesIt(t *testing.T) {
	w := newParkWorld(t, twoSlots())
	w.talking()
	if !w.b1.Transfer("701") {
		t.Fatal("bob could not transfer")
	}
	w.settle()
	if w.b1.Calls() != 0 {
		t.Fatal("the parker still has the call")
	}
	if got := w.a1.Hears(); got != "moh" {
		t.Fatalf("the parked party hears %q, want music on hold", got)
	}
	if got := w.ast.DeviceState("ext-701"); got != asterisk.DeviceInUse {
		t.Errorf("slot lamp %q, want in use", got)
	}
	parked := w.parked("s1")
	if len(parked) != 1 || parked[0].CallID != "c1" || parked[0].Parker.ExtensionID != "bob" || parked[0].Party.Extension != "201" {
		t.Fatalf("parked %+v", parked)
	}
	if !parked[0].ReturnsAt.Equal(parked[0].ParkedAt.Add(time.Minute)) {
		t.Errorf("returns at %v, parked at %v", parked[0].ReturnsAt, parked[0].ParkedAt)
	}

	w.advance(5 * time.Second)
	w.c1.Dial("701")
	w.settle()
	if !w.c1.TalksTo(w.a1) || !w.a1.TalksTo(w.c1) {
		t.Fatalf("carol and alice do not talk: carol hears %q, alice hears %q", w.c1.Hears(), w.a1.Hears())
	}
	if got := w.ast.DeviceState("ext-701"); got != asterisk.DeviceNotInUse {
		t.Errorf("slot lamp %q after the retrieve, want not in use", got)
	}
	if len(w.parked("s1")) != 0 {
		t.Error("the call is still parked")
	}
	w.a1.HangUp()
	w.settle()
	rec := w.call("c1")
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:transferred", "park:bob:retrieved", "talk:carol:answered")
	retrieved := false
	for _, l := range rec.Legs {
		if l.Role == RoleRetrieve && l.DeviceID == "c1" {
			retrieved = true
		}
	}
	if !retrieved {
		t.Errorf("no retrieve leg in %+v", rec.Legs)
	}
	if rec.Outcome != OutcomeAnswered {
		t.Errorf("outcome %s", rec.Outcome)
	}
	w.mu.Lock()
	changes := strings.Join(w.changes, " ")
	w.mu.Unlock()
	if changes != "701=c1 701=" {
		t.Errorf("changes %q", changes)
	}
	w.assertClean()
}

func TestAParkedCallComesBackToTheParkerWhenItsTimeIsUp(t *testing.T) {
	w := newParkWorld(t, twoSlots())
	w.talking()
	w.b1.Transfer("701")
	w.settle()
	w.b1.SetBehaviour(fake.Behaviour{})
	w.advance(59 * time.Second)
	if w.b1.Ringing() {
		t.Fatal("the parker rings before the timeout")
	}
	w.advance(2 * time.Second)
	if !w.b1.Ringing() {
		t.Fatal("the parker does not ring after the timeout")
	}
	if got := w.b1.ShownCaller(); got.Number != "201" {
		t.Errorf("the parker sees %+v, want the parked party", got)
	}
	if got := w.a1.Hears(); got != "moh" {
		t.Errorf("the parked party hears %q while the parker rings", got)
	}
	if got := w.ast.DeviceState("ext-701"); got != asterisk.DeviceNotInUse {
		t.Errorf("slot lamp %q while the call comes back", got)
	}
	w.b1.Answer()
	w.settle()
	if !w.a1.TalksTo(w.b1) {
		t.Fatal("the parker and the parked party do not talk")
	}
	w.a1.HangUp()
	w.settle()
	wantSegments(t, w.call("c1"), "ring:bob:answered", "talk:bob:transferred", "park:bob:timeout", "ring:bob:answered", "talk:bob:answered")
	w.assertClean()
}

func TestAParkedCallThatNobodyTakesBackEnds(t *testing.T) {
	w := newParkWorld(t, twoSlots())
	w.talking()
	w.b1.Transfer("701")
	w.settle()
	w.b1.SetBehaviour(fake.Behaviour{})
	w.advance(61*time.Second + 31*time.Second)
	if w.a1.Calls() != 0 {
		t.Fatal("the parked party is still there")
	}
	rec := w.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedBySystem {
		t.Errorf("outcome %s ended by %s", rec.Outcome, rec.EndedBy)
	}
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:transferred", "park:bob:timeout", "ring:bob:no_answer")
	w.assertClean()
}

func TestAFullSlotRefusesTheTransferAndThePhoneKeepsItsCall(t *testing.T) {
	w := newParkWorld(t, twoSlots())
	w.talking()
	w.b1.Transfer("701")
	w.settle()
	// Carol calls bob and tries to park him on the same slot.
	w.c1.Dial("202")
	w.advance(time.Second)
	w.c1.Transfer("701")
	w.settle()
	if got := w.c1.TransferStates(); len(got) != 1 || got[0] != asterisk.TransferDeclined {
		t.Fatalf("carol's phone was told %v", got)
	}
	if !w.c1.TalksTo(w.b1) {
		t.Fatal("carol lost her call")
	}
	if n := len(w.parked("s1")); n != 1 {
		t.Errorf("%d calls on the slot", n)
	}
	// The park code without a slot takes the next free one.
	w.c1.Transfer("*00*")
	w.settle()
	if p := w.parked("s2"); len(p) != 1 || p[0].Parker.ExtensionID != "carol" {
		t.Fatalf("slot 702 holds %+v", p)
	}
}

func TestTheRetrieveCodeTakesTheCallOneExtensionParked(t *testing.T) {
	slots := []ParkSlot{{ID: "s1", Number: "701", Capacity: 2, Timeout: time.Minute}}
	w := newParkWorld(t, slots)
	w.talking() // c1: alice and bob
	w.b1.Transfer("701")
	w.settle()
	w.advance(time.Second)
	// c2: carol calls bob, bob answers, carol parks bob.
	w.c1.Dial("202")
	w.advance(time.Second)
	w.c1.Transfer("701")
	w.settle()
	if n := len(w.parked("s1")); n != 2 {
		t.Fatalf("%d calls on the slot, want 2", n)
	}
	// Carol takes back the call she parked (bob), not the older one bob
	// parked (alice).
	w.c1.Dial("*10*701*203")
	w.settle()
	parked := w.parked("s1")
	if len(parked) != 1 || parked[0].CallID != "c1" {
		t.Fatalf("still parked %+v, want only alice's call", parked)
	}
	if !w.c1.TalksTo(w.b1) {
		t.Fatalf("carol does not talk with bob: she hears %q", w.c1.Hears())
	}
	if w.a1.Hears() != "moh" {
		t.Errorf("alice hears %q, want still music", w.a1.Hears())
	}
}

func TestDiallingAnEmptySlotSaysSoAndEnds(t *testing.T) {
	spoken := ""
	w := newParkWorld(t, twoSlots(), func(p *Parking) {
		p.Speak = func(c *Call, items ...Say) ([]string, error) {
			spoken = items[0].Key
			return []string{"sound:park-empty"}, nil
		}
	})
	w.c1.Dial("702")
	w.settle()
	if spoken != "park.empty" {
		t.Errorf("spoke %q", spoken)
	}
	w.advance(10 * time.Second)
	if w.c1.Calls() != 0 {
		t.Fatal("the call goes on")
	}
	if rec := w.call("c1"); rec.Outcome != OutcomeNothingToPickUp {
		t.Errorf("outcome %s", rec.Outcome)
	}
	w.assertClean()
}

func TestAnotherDepartmentMayNotTakeAParkedCall(t *testing.T) {
	slots := []ParkSlot{{ID: "s1", Number: "701", DepartmentID: "sales", Timeout: time.Minute}}
	w := newParkWorld(t, slots)
	w.dir.AddExtension(Extension{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "sales"})
	w.dir.AddExtension(Extension{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "sales"})
	w.dir.AddExtension(Extension{ID: "carol", Number: "203", Name: "Carol Example", DepartmentID: "support"})
	// The slot refuses carol while it is empty too: the refusal says
	// nothing about whether a call waits there (#352).
	w.c1.Dial("701")
	w.settle()
	if rec := w.call("c1"); rec.Outcome != OutcomePickupRefused {
		t.Errorf("carol's call to the empty slot ended with %s", rec.Outcome)
	}
	w.talking()
	w.b1.Transfer("701")
	w.settle()
	w.c1.Dial("701")
	w.settle()
	if w.c1.TalksTo(w.a1) {
		t.Fatal("carol of another department took the call")
	}
	if rec := w.call("c3"); rec.Outcome != OutcomePickupRefused {
		t.Errorf("carol's call ended with %s", rec.Outcome)
	}
	if n := len(w.parked("s1")); n != 1 {
		t.Errorf("%d calls parked", n)
	}
}

func TestTheAPIParksOnTheFirstFreeSlotAndRingsWhoRetrieves(t *testing.T) {
	w := newParkWorld(t, twoSlots())
	w.talking()
	ctx := context.Background()
	got, err := w.eng.Park(ctx, "c1", "bob", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.SlotID != "s1" || got.Parker.ExtensionID != "bob" {
		t.Fatalf("parked %+v", got)
	}
	if _, err := w.eng.Park(ctx, "c1", "bob", ""); !errors.Is(err, ErrNotParty) && !errors.Is(err, ErrNotAnswered) {
		t.Errorf("a second park answered %v", err)
	}
	if err := w.eng.RetrieveParked(ctx, "carol", "c9"); !errors.Is(err, ErrNotParked) {
		t.Errorf("retrieving an unknown call answered %v", err)
	}
	if err := w.eng.RetrieveParked(ctx, "carol", "c1"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if !w.c1.Ringing() {
		t.Fatal("carol's phone does not ring")
	}
	w.c1.Answer()
	w.settle()
	if !w.c1.TalksTo(w.a1) {
		t.Fatal("carol and alice do not talk")
	}
	wantSegments(t, w.call("c1"), "ring:bob:answered", "talk:bob:transferred", "park:bob:retrieved", "ring:carol:answered", "talk:carol:")
}

// A click to call to the slot's number takes the parked call too, and the
// call the API placed for it ends in the journal and the live list.
func TestACallTheAPIPlacedToASlotTakesTheCallAndEnds(t *testing.T) {
	w := newParkWorld(t, twoSlots())
	w.talking()
	if !w.b1.Transfer("701") {
		t.Fatal("bob could not transfer")
	}
	w.settle()
	id, err := w.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "carol", Number: "701"})
	if err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.c1.Answer()
	w.settle()
	if !w.c1.TalksTo(w.a1) {
		t.Fatal("carol and alice do not talk")
	}
	if live := w.liveCalls(); len(live) != 1 || live[0].ID != "c1" {
		t.Errorf("live calls %+v", live)
	}
	if rec := w.call(id); rec.EndedAt.IsZero() || rec.Outcome != OutcomeFeature {
		t.Errorf("the placed call's record %+v", rec)
	}
	w.a1.HangUp()
	w.settle()
	w.assertClean()
}

func TestASlotWithItsOwnMusicPlaysIt(t *testing.T) {
	slots := []ParkSlot{{ID: "s1", Number: "701", MusicClass: "sales"}}
	w := newParkWorld(t, slots)
	w.talking()
	w.b1.Transfer("701")
	w.settle()
	if !w.ast.Did("bridge-moh c1 sales") {
		t.Errorf("no music of class sales in %v", w.ast.Actions())
	}
}

func TestTheLampsAreSetAgainAfterAReconnect(t *testing.T) {
	w := newParkWorld(t, twoSlots())
	w.talking()
	w.b1.Transfer("702")
	w.settle()
	before := w.ast.Count("device-state ext-702 INUSE")
	w.ast.Disconnect()
	w.settle()
	w.ast.Reconnect()
	w.settle()
	if w.ast.Count("device-state ext-702 INUSE") <= before || !w.ast.Did("device-state ext-701 NOT_INUSE") {
		t.Errorf("lamps not set again: %v", w.ast.Actions())
	}
}

func TestParkNumbersAndCodesResolve(t *testing.T) {
	slots := twoSlots()
	cases := map[string]Ref{
		"701":         {Kind: DestinationParkSlot, ID: "s1"},
		"*00*":        {Kind: DestinationParkCode},
		"*00*702":     {Kind: DestinationParkCode, ID: "s2"},
		"*10*":        {Kind: DestinationRetrieveCode},
		"*10*701":     {Kind: DestinationRetrieveCode, ID: "s1"},
		"*10*701*202": {Kind: DestinationRetrieveCode, ID: "s1/202"},
	}
	for n, want := range cases {
		got, ok := ResolveParkNumber(n, DefaultParkCodes, slots)
		if !ok || got != want {
			t.Errorf("%s resolves to %+v %v, want %+v", n, got, ok, want)
		}
	}
	for _, n := range []string{"703", "*00*703", "*10*799", "*0"} {
		if got, ok := ResolveParkNumber(n, DefaultParkCodes, slots); ok {
			t.Errorf("%s resolves to %+v", n, got)
		}
	}
}

func TestAnotherDepartmentMayNotParkOnASlot(t *testing.T) {
	slots := []ParkSlot{{ID: "s1", Number: "701", DepartmentID: "sales", Timeout: time.Minute}}
	w := newParkWorld(t, slots)
	w.dir.AddExtension(Extension{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "support"})
	w.dir.AddExtension(Extension{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "support"})
	w.talking()
	w.b1.Transfer("701")
	w.settle()
	if got := w.b1.TransferStates(); len(got) != 1 || got[0] != asterisk.TransferDeclined {
		t.Fatalf("bob's phone was told %v", got)
	}
	w.b1.Transfer("*00*")
	w.settle()
	if n := len(w.parked("s1")); n != 0 {
		t.Fatalf("%d calls of another department parked on the slot", n)
	}
	if !w.b1.TalksTo(w.a1) {
		t.Fatal("bob lost his call")
	}
}

// A park slot's return lies in the slot's company, also for a call
// without a company of its own (#1783): a return that moved to another
// company does not ring, and the parker's phone rings instead, as for a
// slot without a return.
func TestAParkedCallReturnsOnlyWithinTheSlotsCompany(t *testing.T) {
	slots := twoSlots()
	slots[0].DepartmentID = "d1"
	slots[0].Return = Ref{Kind: DestinationExtension, ID: "carol"}
	w := newParkWorld(t, slots)
	bob := w.bob
	bob.DepartmentID = "d1"
	w.dir.AddExtension(bob)
	w.stopEngine()
	w.cfg.Routing = StaticRouting{R: &Routing{MultiCompany: true,
		Departments:     map[Ref]string{{Kind: DestinationExtension, ID: "carol"}: "d2", {Kind: DestinationExtension, ID: "bob"}: "d1"},
		DepartmentKinds: map[DestinationKind]bool{DestinationExtension: true}}}
	w.startEngine()
	w.talking()
	w.b1.Transfer("701")
	w.settle()
	w.b1.SetBehaviour(fake.Behaviour{})
	w.advance(61 * time.Second)
	if w.c1.Ringing() || w.c1.Calls() != 0 {
		t.Fatal("the return of another company rings")
	}
	if !w.b1.Ringing() {
		t.Fatal("the parker does not ring instead")
	}
	w.a1.HangUp()
	w.settle()
	w.assertClean()
}

// parkThenRestart parks alice's call with bob on 701, lets it wait, then
// restarts the engine.
func parkThenRestart(t *testing.T, waited time.Duration) *parkWorld {
	t.Helper()
	w := newParkWorld(t, twoSlots())
	w.talking()
	if !w.b1.Transfer("701") {
		t.Fatal("bob could not transfer")
	}
	w.settle()
	w.advance(waited)
	if len(w.parked("s1")) != 1 {
		t.Fatalf("parked %+v", w.parked("s1"))
	}
	w.mu.Lock()
	w.changes = nil
	w.mu.Unlock()
	w.stopEngine()
	w.startEngine()
	w.ast.Disconnect()
	w.ast.Reconnect()
	w.settle()
	return w
}

// A call parked at a server restart stays on its slot with its music, its
// slot's lamp and the parked lists show it again, and dialling the slot
// takes it (#2016).
func TestAParkedCallStaysParkedAcrossARestart(t *testing.T) {
	w := parkThenRestart(t, 10*time.Second)
	w.advance(5 * time.Second)
	if w.a1.Calls() != 1 || w.a1.Hears() != "moh" {
		t.Fatalf("the parked party hears %q after the restart: %v", w.a1.Hears(), w.ast.Leftovers())
	}
	if got := w.ast.DeviceState("ext-701"); got != asterisk.DeviceInUse {
		t.Errorf("slot lamp %q after the restart, want in use", got)
	}
	parked := w.parked("s1")
	if len(parked) != 1 || parked[0].CallID != "c1" || parked[0].Parker.ExtensionID != "bob" ||
		!parked[0].ReturnsAt.Equal(parked[0].ParkedAt.Add(time.Minute)) || !parked[0].ParkedAt.Equal(start.Add(time.Second)) {
		t.Fatalf("parked after the restart %+v", parked)
	}
	w.mu.Lock()
	changes := strings.Join(w.changes, " ")
	w.mu.Unlock()
	if !strings.Contains(changes, "701=c1") {
		t.Errorf("the parked lists did not hear of the call again: %q", changes)
	}
	w.c1.Dial("701")
	w.settle()
	if !w.c1.TalksTo(w.a1) || !w.a1.TalksTo(w.c1) {
		t.Fatalf("carol and alice do not talk: carol hears %q, alice hears %q", w.c1.Hears(), w.a1.Hears())
	}
	if got := w.ast.DeviceState("ext-701"); got != asterisk.DeviceNotInUse {
		t.Errorf("slot lamp %q after the retrieve", got)
	}
	w.a1.HangUp()
	w.settle()
	wantSegments(t, w.call("c1"), "ring:bob:answered", "talk:bob:transferred", "park:bob:retrieved", "talk:carol:answered")
	w.assertClean()
}

// The park time runs on from when the call was parked, and when it is up
// the call rings the parker, as without the restart (#2016).
func TestAParkedCallComesBackToTheParkerOnTimeAfterARestart(t *testing.T) {
	w := parkThenRestart(t, 40*time.Second)
	w.advance(15 * time.Second)
	if w.b1.Ringing() || w.b1.Calls() != 0 {
		t.Fatal("the call came back before its time")
	}
	w.advance(5 * time.Second)
	if !w.b1.Ringing() && !w.b1.TalksTo(w.a1) {
		t.Fatalf("the call did not come back to bob a minute after it was parked: %v", w.ast.Leftovers())
	}
	w.advance(2 * time.Second)
	if !w.a1.TalksTo(w.b1) {
		t.Fatalf("alice does not talk to bob: %v", w.ast.Leftovers())
	}
	w.a1.HangUp()
	w.settle()
	w.assertClean()
}

// restart stops the engine and starts a fresh one that connects.
func (w *parkWorld) restart() {
	w.t.Helper()
	w.stopEngine()
	w.startEngine()
	w.ast.Disconnect()
	w.ast.Reconnect()
	w.settle()
}

// A call its own caller parked stays parked across a restart too: alice
// parks bob, whose leg is the call's callee (#2016).
func TestACallItsCallerParkedStaysParkedAcrossARestart(t *testing.T) {
	w := newParkWorld(t, twoSlots())
	w.talking()
	if !w.a1.Transfer("701") {
		t.Fatal("alice could not transfer")
	}
	w.settle()
	w.advance(5 * time.Second)
	w.restart()
	w.advance(3 * time.Second)
	if w.b1.Calls() != 1 || w.b1.Hears() != "moh" {
		t.Fatalf("bob hears %q after the restart: %v", w.b1.Hears(), w.ast.Leftovers())
	}
	if p := w.parked("s1"); len(p) != 1 || p[0].Parker.ExtensionID != "alice" {
		t.Fatalf("parked %+v", p)
	}
	w.c1.Dial("701")
	w.settle()
	if !w.c1.TalksTo(w.b1) {
		t.Fatalf("carol and bob do not talk: %v", w.ast.Leftovers())
	}
	w.c1.HangUp()
	w.settle()
	w.assertClean()
}

// A call that left its slot is not put back on it by a restart: here its
// time ran out and it rings alice, who parked it (#2016).
func TestARestartWhileAParkedCallComesBackDoesNotParkItAgain(t *testing.T) {
	w := newParkWorld(t, twoSlots())
	w.talking()
	if !w.a1.Transfer("701") {
		t.Fatal("alice could not transfer")
	}
	w.settle()
	w.advance(61 * time.Second)
	if !w.a1.Ringing() {
		t.Fatalf("the call does not come back to alice: %v", w.ast.Leftovers())
	}
	rings := w.ast.Count("originate")
	w.restart()
	if p := w.parked("s1"); len(p) != 0 {
		t.Fatalf("the call is parked again after the restart: %+v", p)
	}
	w.advance(3 * time.Second)
	if n := w.ast.Count("originate"); n != rings {
		t.Errorf("the call came back %d more times after the restart", n-rings)
	}
	w.advance(time.Minute)
	w.assertClean()
}

// A call taken off its slot before the restart stays with whoever took it
// and is not parked again (#2016).
func TestARestartAfterARetrieveDoesNotParkTheCallAgain(t *testing.T) {
	w := newParkWorld(t, twoSlots())
	w.talking()
	if !w.b1.Transfer("701") {
		t.Fatal("bob could not transfer")
	}
	w.settle()
	w.c1.Dial("701")
	w.settle()
	if !w.c1.TalksTo(w.a1) {
		t.Fatal("carol did not take the call")
	}
	w.restart()
	w.advance(3 * time.Second)
	if p := w.parked("s1"); len(p) != 0 {
		t.Fatalf("the call is parked again after the restart: %+v", p)
	}
	if !w.c1.TalksTo(w.a1) || !w.a1.TalksTo(w.c1) {
		t.Fatalf("carol and alice do not talk after the restart: %v", w.ast.Leftovers())
	}
	w.a1.HangUp()
	w.settle()
	w.assertClean()
}

// A call that came back from a slot and a call parked on the slot after
// it: after a restart the slot holds the later call alone (#2016).
func TestASlotHoldsOnlyTheCallParkedOnItAfterARestart(t *testing.T) {
	w := newParkWorld(t, twoSlots())
	dave := w.user("dave", "204", "Dave Example")
	d1 := w.device(dave, "d1", fake.Behaviour{})
	w.talking()
	if !w.a1.Transfer("701") {
		t.Fatal("alice could not transfer")
	}
	w.settle()
	w.advance(61 * time.Second)
	if !w.a1.Ringing() {
		t.Fatalf("the call does not come back to alice: %v", w.ast.Leftovers())
	}
	// Dave calls carol, carol parks him on the slot bob's call left
	d1.Dial("203")
	w.settle()
	w.c1.Answer()
	w.advance(time.Second)
	if !w.c1.Transfer("701") {
		t.Fatal("carol could not transfer")
	}
	w.settle()
	if p := w.parked("s1"); len(p) != 1 || p[0].Parker.ExtensionID != "carol" {
		t.Fatalf("parked before the restart %+v", p)
	}
	w.restart()
	if p := w.parked("s1"); len(p) != 1 || p[0].Parker.ExtensionID != "carol" {
		t.Fatalf("parked right after the restart %+v", p)
	}
	w.advance(3 * time.Second)
	if p := w.parked("s1"); len(p) != 1 || p[0].Parker.ExtensionID != "carol" {
		t.Fatalf("parked after the restart %+v", p)
	}
	if d1.Hears() != "moh" {
		t.Errorf("dave hears %q", d1.Hears())
	}
	d1.HangUp()
	w.advance(time.Minute)
	w.assertClean()
}

// flakySlots fails while failing is set, as a database that does not
// answer.
type flakySlots struct {
	StaticParkSlots
	mu      sync.Mutex
	failing bool
}

func (f *flakySlots) ParkSlots(ctx context.Context) ([]ParkSlot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failing {
		return nil, errors.New("the database does not answer")
	}
	return f.StaticParkSlots, nil
}

func (f *flakySlots) fail(on bool) {
	f.mu.Lock()
	f.failing = on
	f.mu.Unlock()
}

// Slots that cannot be read when the new engine connects make the
// takeover wait and try again, so the parked call stays (#2016).
func TestAParkedCallWaitsForSlotsThatCannotBeReadAtTheStart(t *testing.T) {
	src := &flakySlots{StaticParkSlots: StaticParkSlots(twoSlots())}
	w := newParkWorld(t, twoSlots(), func(p *Parking) { p.Source = src })
	w.talking()
	if !w.b1.Transfer("701") {
		t.Fatal("bob could not transfer")
	}
	w.settle()
	w.advance(5 * time.Second)
	src.fail(true)
	w.restart()
	w.advance(6 * time.Second)
	if w.a1.Calls() != 1 {
		t.Fatalf("alice was hung up while the slots could not be read: %v", w.ast.Leftovers())
	}
	src.fail(false)
	w.advance(3 * time.Second)
	if p := w.parked("s1"); len(p) != 1 || w.a1.Hears() != "moh" {
		t.Fatalf("parked %+v, alice hears %q", p, w.a1.Hears())
	}
	w.c1.Dial("701")
	w.settle()
	if !w.c1.TalksTo(w.a1) {
		t.Fatal("carol did not take the call")
	}
	w.a1.HangUp()
	w.settle()
	w.assertClean()
}

// A parked call whose time is up and whose parker has no phone that can be reached
// stays on its slot with the music, and comes back every minute until a phone is
// there (#3014).
func TestAParkedCallWaitsForAPhoneThatCanBeReached(t *testing.T) {
	slots := twoSlots()
	slots[0].MusicClass = "front-desk"
	w := newParkWorldWith(t, slots, movingClock)
	w.talking()
	w.b1.Transfer("701")
	w.settle()
	parkedAt := w.parked("s1")[0].ParkedAt
	w.b1.SetBehaviour(fake.Behaviour{})
	w.b1.SetOnline(false)
	music := w.ast.Count("bridge-moh")
	w.mu.Lock()
	w.changes = nil
	w.mu.Unlock()
	w.advance(3*time.Minute + 30*time.Second)
	calls := w.parked("s1")
	if len(calls) != 1 || !calls[0].ParkedAt.Equal(parkedAt) || calls[0].ReturnsAt.Round(time.Second) != parkedAt.Add(4*time.Minute).Round(time.Second) {
		t.Fatalf("on the slot: %+v", calls)
	}
	if live := w.liveCalls(); len(live) != 1 || live[0].State != CallRouting {
		t.Errorf("live calls %+v", live)
	}
	if got := w.a1.Hears(); got != "moh" || w.ast.Count("bridge-moh") != music {
		t.Errorf("the caller hears %q, and the music began %d times more", got, w.ast.Count("bridge-moh")-music)
	}
	w.mu.Lock()
	for _, c := range w.changes {
		if c != "701=c1" {
			t.Errorf("the slot changed to %q", c)
		}
	}
	w.mu.Unlock()
	if n := w.ast.Count("device-state ext-701 NOT_INUSE"); n != 0 {
		t.Errorf("the slot's lamp went out %d times", n)
	}
	w.b1.SetOnline(true)
	w.advance(40 * time.Second)
	if !w.b1.Ringing() || len(w.parked("s1")) != 1 {
		t.Fatalf("the phone that is back rings: %v, on the slot: %v", w.b1.Ringing(), w.parked("s1"))
	}
	w.b1.Answer()
	w.settle()
	if !w.a1.TalksTo(w.b1) || len(w.parked("s1")) != 0 || w.ast.DeviceState("ext-701") != asterisk.DeviceNotInUse {
		t.Fatalf("alice talks to bob: %v, on the slot: %v", w.a1.TalksTo(w.b1), w.parked("s1"))
	}
	w.a1.HangUp()
	w.settle()
	wantSegments(t, w.call("c1"), "ring:bob:answered", "talk:bob:transferred", "park:bob:timeout", "ring:bob:answered", "talk:bob:answered")
	w.assertClean()
}

// Ten minutes after the call first came back it ends as it did before, also when the
// server restarts meanwhile (#3014).
func TestAParkedCallNobodyCanTakeEndsAfterTenMinutes(t *testing.T) {
	for _, restart := range []bool{false, true} {
		w := newParkWorldWith(t, twoSlots(), movingClock)
		w.talking()
		w.b1.Transfer("701")
		w.settle()
		w.b1.SetOnline(false)
		w.advance(5*time.Minute + 30*time.Second)
		if restart {
			w.stopEngine()
			w.startEngine()
			w.ast.Disconnect()
			w.ast.Reconnect()
			w.settle()
		}
		// Asterisk ends the music for somebody added to the bridge they are in
		added, music := w.ast.Count("bridge-add"), w.ast.Count("bridge-moh")
		w.advance(5*time.Minute + 20*time.Second)
		if w.ast.Count("bridge-add") != added || w.ast.Count("bridge-moh") != music {
			t.Errorf("restart %v: the caller was moved or the music began again: %v", restart, w.ast.Actions())
		}
		if len(w.parked("s1")) != 1 || w.a1.Hears() != "moh" {
			t.Fatalf("restart %v: after 10:50 on the slot: %v, the caller hears %q", restart, w.parked("s1"), w.a1.Hears())
		}
		w.advance(15 * time.Second)
		if w.a1.Calls() != 0 {
			t.Fatalf("restart %v: the caller still waits: %v", restart, w.parked("s1"))
		}
		rec := w.call("c1")
		if rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedBySystem {
			t.Errorf("restart %v: outcome %s ended by %s", restart, rec.Outcome, rec.EndedBy)
		}
		if n := strings.Count(strings.Join(segmentKinds(rec), " "), "park"); !restart && n != 1 {
			t.Errorf("%d park segments, want one: %v", n, segmentKinds(rec))
		}
		w.advance(5 * time.Second)
		w.assertClean()
	}
}

// Voicemail still takes the call at once, and a person who takes it through the API
// without a phone leaves it where it was, with its time (#3014).
func TestAParkedCallThatVoicemailOrNobodyTakes(t *testing.T) {
	t.Run("voicemail", func(t *testing.T) {
		w := newParkWorldWith(t, twoSlots(), func(c *Config) {
			c.Next = func(*Call, Outcome) Application { return &announce{media: "sound:box"} }
		})
		w.talking()
		w.b1.Transfer("701")
		w.settle()
		w.b1.SetOnline(false)
		w.advance(61 * time.Second)
		if len(w.parked("s1")) != 0 || !w.ast.Did("play ") {
			t.Fatalf("on the slot: %v", w.parked("s1"))
		}
		w.advance(time.Minute)
		w.assertClean()
	})
	t.Run("voicemail set up while a dead phone is tried", func(t *testing.T) {
		voicemail := false
		w := newParkWorldWith(t, twoSlots(), func(c *Config) {
			c.Next = func(*Call, Outcome) Application {
				if !voicemail {
					return nil
				}
				return &announce{media: "sound:box"}
			}
		})
		w.talking()
		w.b1.Transfer("701")
		w.settle()
		w.b1.SetBehaviour(fake.Behaviour{Unreachable: true})
		w.advance(2*time.Minute + 5*time.Second)
		if len(w.parked("s1")) != 1 {
			t.Fatal("not on the slot during the second try")
		}
		voicemail = true
		w.advance(26 * time.Second)
		if len(w.parked("s1")) != 0 || w.ast.DeviceState("ext-701") != asterisk.DeviceNotInUse || !w.ast.Did("play ") {
			t.Errorf("on the slot: %v, its lamp %q", w.parked("s1"), w.ast.DeviceState("ext-701"))
		}
		w.advance(time.Minute)
		w.assertClean()
	})
	t.Run("back from a wait elsewhere", func(t *testing.T) {
		slots := twoSlots()
		slots[0].Return = Ref{Kind: "wait", ID: "1"}
		w := newParkWorldWith(t, slots, func(c *Config) {
			c.Destinations = NewDestinations(30 * time.Second)
			c.Destinations.Register("wait", ResolverFunc(func(*Call, Ref) (Application, error) { return waitThenNobody{}, nil }))
		})
		w.talking()
		w.b1.Transfer("701")
		w.settle()
		music := w.ast.Count("bridge-moh c1 ")
		w.advance(70 * time.Second)
		if len(w.parked("s1")) != 1 || w.a1.Hears() != "moh" || w.ast.BridgeOf(callerChannel(w.harness, "c1")) != "c1" || w.ast.Count("bridge-moh c1 ") != music+1 {
			t.Fatalf("on the slot: %v, the caller hears %q in bridge %q; %v", w.parked("s1"), w.a1.Hears(), w.ast.BridgeOf(callerChannel(w.harness, "c1")), w.ast.Actions())
		}
		w.a1.HangUp()
		w.settle()
		w.assertClean()
	})
	t.Run("taken without a phone", func(t *testing.T) {
		w := newParkWorldWith(t, twoSlots(), movingClock)
		w.talking()
		w.b1.Transfer("701")
		w.settle()
		before := w.parked("s1")[0]
		w.c1.SetOnline(false)
		w.advance(20 * time.Second)
		if err := w.eng.RetrieveParked(t.Context(), "carol", "c1"); err != nil {
			t.Fatal(err)
		}
		w.settle()
		if after := w.parked("s1"); len(after) != 1 || !after[0].ReturnsAt.Equal(before.ReturnsAt) || w.a1.Hears() != "moh" {
			t.Fatalf("on the slot: %+v, before %+v; the caller hears %q", after, before, w.a1.Hears())
		}
		w.a1.HangUp()
		w.settle()
		wantSegments(t, w.call("c1"), "ring:bob:answered", "talk:bob:transferred", "park:bob:hung_up")
		w.assertClean()
	})
}

// waitThenNobody has the caller wait as a queue does and then finds nobody.
type waitThenNobody struct{ waitThenAnnounce }

func (waitThenNobody) Timer(c *Call, _ string) {
	c.ReleaseHold()
	c.GiveUp(OutcomeUnavailable, asterisk.CauseSubscriberAbsent)
}

// movingClock has the engine read a later time each time, as a real clock does.
func movingClock(c *Config) { c.Clock = &laterClock{Clock: c.Clock} }

type laterClock struct {
	clock.Clock
	n atomic.Int64
}

func (l *laterClock) Now() time.Time { return l.Clock.Now().Add(time.Duration(l.n.Add(1))) }

// A phone that is registered and dead gives no sign of life for its whole ring time:
// the call goes back to its slot (#3014). From the second try on it keeps the slot
// while the phone is tried: the lamp stays on, nobody else parks there, and a colleague
// who dials the slot takes the call. A server restart changes nothing about it.
func TestAParkedCallKeepsItsSlotWhileADeadPhoneIsTried(t *testing.T) {
	for _, restart := range []bool{false, true} {
		w := newParkWorldWith(t, twoSlots(), movingClock)
		dave := w.user("dave", "204", "Dave Example")
		d1 := w.device(dave, "d1", fake.Behaviour{AnswerAfter: time.Second})
		w.talking()
		w.b1.Transfer("701")
		w.settle()
		w.b1.SetBehaviour(fake.Behaviour{Unreachable: true})
		w.advance(65 * time.Second)
		if restart {
			w.restart()
		}
		w.advance(30 * time.Second)
		if len(w.parked("s1")) != 1 || w.a1.Hears() != "moh" {
			t.Fatalf("restart %v: after the first try on the slot: %v, the caller hears %q", restart, w.parked("s1"), w.a1.Hears())
		}
		w.advance(30 * time.Second) // the second try
		if restart {
			w.restart()
		}
		if live := w.liveCalls(); len(live) != 1 || len(live[0].Ringing) != 1 {
			t.Fatalf("restart %v: the phone is not tried again: %+v", restart, live)
		}
		if len(w.parked("s1")) != 1 || w.ast.DeviceState("ext-701") != asterisk.DeviceInUse {
			t.Errorf("restart %v: during the try on the slot: %v, its lamp %q", restart, w.parked("s1"), w.ast.DeviceState("ext-701"))
		}
		d1.Dial("203")
		w.settle()
		w.c1.Answer()
		w.settle()
		w.c1.Transfer("701")
		w.settle()
		if got := w.c1.TransferStates(); len(got) != 1 || got[0] != asterisk.TransferDeclined || !w.c1.TalksTo(d1) {
			t.Errorf("restart %v: somebody else parks on the slot: %v", restart, got)
		}
		d1.HangUp()
		w.settle()
		w.c1.Dial("701")
		w.settle()
		if !w.c1.TalksTo(w.a1) || len(w.parked("s1")) != 0 || w.ast.DeviceState("ext-701") != asterisk.DeviceNotInUse {
			t.Fatalf("restart %v: carol talks to alice: %v, on the slot: %v", restart, w.c1.TalksTo(w.a1), w.parked("s1"))
		}
		if live := w.liveCalls(); len(live) != 1 || len(live[0].Ringing) != 0 {
			t.Errorf("restart %v: the phone is tried on: %+v", restart, live)
		}
		w.a1.HangUp()
		w.advance(40 * time.Second)
		if !slices.ContainsFunc(w.call("c1").Legs, func(l LegRecord) bool { return l.DeviceID == "b1" && l.Result == LegAnsweredElsewhere }) {
			t.Errorf("restart %v: the phone that was tried missed the call: %+v", restart, w.call("c1").Legs)
		}
		w.assertClean()
	}
}

// While a dead phone is tried, a person takes the call through the API, or the caller
// gives up: the phone is not tried on and the slot is free.
func TestAParkedCallIsTakenWhileADeadPhoneIsTried(t *testing.T) {
	for _, taken := range []bool{false, true} {
		w := newParkWorldWith(t, twoSlots(), movingClock)
		w.talking()
		w.b1.Transfer("701")
		w.settle()
		w.b1.SetBehaviour(fake.Behaviour{Unreachable: true})
		w.advance(2*time.Minute + 5*time.Second)
		if live := w.liveCalls(); len(live) != 1 || len(live[0].Ringing) != 1 || len(w.parked("s1")) != 1 {
			t.Fatalf("no second try: %+v", live)
		}
		if taken {
			if err := w.eng.RetrieveParked(t.Context(), "carol", "c1"); err != nil {
				t.Fatal(err)
			}
			w.advance(time.Second)
			w.c1.Answer()
			w.settle()
			if live := w.liveCalls(); !w.c1.TalksTo(w.a1) || len(live[0].Ringing) != 0 {
				t.Errorf("carol talks to alice: %v, %+v", w.c1.TalksTo(w.a1), live)
			}
		} else {
			w.a1.HangUp()
			w.settle()
		}
		if len(w.parked("s1")) != 0 || w.ast.DeviceState("ext-701") != asterisk.DeviceNotInUse {
			t.Errorf("taken %v: on the slot: %v, its lamp %q", taken, w.parked("s1"), w.ast.DeviceState("ext-701"))
		}
		w.a1.HangUp()
		w.advance(40 * time.Second)
		w.assertClean()
	}
}

// The tries of a dead phone end after ten minutes too, with the slot free again.
func TestADeadPhoneIsTriedForTenMinutes(t *testing.T) {
	w := newParkWorldWith(t, twoSlots(), movingClock)
	w.talking()
	w.b1.Transfer("701")
	w.settle()
	w.b1.SetBehaviour(fake.Behaviour{Unreachable: true})
	w.advance(11*time.Minute + 20*time.Second)
	if len(w.parked("s1")) != 1 {
		t.Fatalf("during the last try on the slot: %v", w.parked("s1"))
	}
	w.advance(20 * time.Second)
	if w.a1.Calls() != 0 || len(w.parked("s1")) != 0 || w.ast.DeviceState("ext-701") != asterisk.DeviceNotInUse {
		t.Errorf("the caller has %d calls, on the slot: %v, its lamp %q", w.a1.Calls(), w.parked("s1"), w.ast.DeviceState("ext-701"))
	}
	w.advance(40 * time.Second)
	w.assertClean()
}

// A phone app that sleeps and never comes is a phone that did not ring; one that came
// was asked (#3014).
func TestAParkedCallAndASleepingApp(t *testing.T) {
	for _, comes := range []bool{false, true} {
		w := newParkWorldWith(t, twoSlots(), func(c *Config) {
			movingClock(c)
			c.Wakeable = func(id string) bool { return id == "b1" }
		})
		w.talking()
		w.b1.Transfer("701")
		w.settle()
		w.b1.SetOnline(false)
		w.advance(70 * time.Second)
		if live := w.liveCalls(); len(live) != 1 || len(live[0].WakeDevices) != 1 {
			t.Fatalf("the app is not woken: %+v", live)
		}
		w.b1.SetOnline(comes)
		w.advance(25 * time.Second)
		if n := len(w.parked("s1")); (n == 1) == comes || (w.a1.Calls() == 1) == comes {
			t.Errorf("the app came %v: %d calls on the slot, the caller has %d", comes, n, w.a1.Calls())
		}
		w.a1.HangUp()
		w.advance(5 * time.Second)
		w.assertClean()
	}
}

// Asterisk does not say who is in the call's bridge: the caller is not hung up for it.
func TestAParkedCallStaysWhenAsteriskDoesNotSayWhoIsInItsBridge(t *testing.T) {
	w := newParkWorldWith(t, twoSlots(), quickCommands)
	w.talking()
	w.b1.Transfer("701")
	w.settle()
	w.b1.SetOnline(false)
	w.restart()
	w.ast.Stall("get bridge", 1)
	w.advance(70 * time.Second)
	if len(w.parked("s1")) != 1 || w.a1.Hears() != "moh" || !w.ast.Did("stalled get bridge") {
		t.Errorf("on the slot: %v, the caller hears %q", w.parked("s1"), w.a1.Hears())
	}
	w.a1.HangUp()
	w.settle()
	w.assertClean()
}

// A line may give the ringing of a number outside as sound alone: when nobody answers
// there, it counts as rung. One that was never reached does not.
func TestANumberOutsideThatNobodyAnswersCountsAsRung(t *testing.T) {
	c := &Call{legs: []*Leg{{Trunk: "1"}}}
	if a := (&parkApp{}); !a.rang(c, OutcomeNoAnswer) || a.rang(c, OutcomeUnavailable) {
		t.Error("a number outside that nobody answers does not count as rung, or one that was not reached does")
	}
}

// During the second try the call goes on to something else: a colleague sends it on, or
// the return destination enters an announcement or a queue, at once or after it rang.
// It gives its slot up, and nobody who dials the slot takes the caller away (#3014).
func TestAParkedCallThatGoesOnGivesItsSlotUp(t *testing.T) {
	bye := func() Application { return &announce{media: "sound:bye"} }
	for _, tc := range []struct {
		name string
		app  func() Application // the second try of the return destination
		at   time.Duration      // when to look, after that try began
	}{
		{"diverted to a number", nil, 2 * time.Second},
		{"an announcement", bye, 500 * time.Millisecond},
		{"an announcement after a ring", func() Application { return &ringThen{next: bye} }, 1500 * time.Millisecond},
		{"a queue", func() Application { return waitThenAnnounce{} }, 500 * time.Millisecond},
		{"a queue after a ring", func() Application { return &ringThen{next: func() Application { return waitThenAnnounce{} }} }, 1500 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			slots, tries := twoSlots(), 0
			if tc.app != nil {
				slots[0].Return = Ref{Kind: "back", ID: "1"}
			}
			w := newParkWorldWith(t, slots, func(c *Config) {
				c.Destinations = NewDestinations(30 * time.Second)
				c.Destinations.Register("back", ResolverFunc(func(*Call, Ref) (Application, error) {
					if tries++; tries == 1 {
						return waitThenNobody{}, nil
					}
					return tc.app(), nil
				}))
			})
			w.talking()
			w.b1.Transfer("701")
			w.settle()
			w.b1.SetBehaviour(fake.Behaviour{Unreachable: true})
			w.advance(2*time.Minute + tc.at)
			if tc.app == nil {
				if len(w.parked("s1")) != 1 {
					t.Fatal("not on its slot during the second try")
				}
				if err := w.eng.Divert(t.Context(), "c1", "203", "bob"); err != nil {
					t.Fatal(err)
				}
				w.advance(time.Second)
				if !w.c1.Ringing() {
					t.Fatal("carol's phone does not ring")
				}
			}
			if live := w.liveCalls(); len(live) != 1 || w.a1.Calls() != 1 {
				t.Fatalf("live calls %+v", live)
			}
			if len(w.parked("s1")) != 0 || w.ast.DeviceState("ext-701") != asterisk.DeviceNotInUse {
				t.Errorf("on the slot: %v, its lamp %q", w.parked("s1"), w.ast.DeviceState("ext-701"))
			}
			w.a1.HangUp()
			w.advance(40 * time.Second)
			w.assertClean()
		})
	}
}

// ringThen only rings, for a second and nobody, then goes on by itself, as a rule of the
// forwarding does.
type ringThen struct {
	waitThenAnnounce
	next func() Application
}

func (*ringThen) KeepsBridgeMusic() bool    { return true }
func (*ringThen) Enter(c *Call)             { c.After("go", time.Second) }
func (r *ringThen) Timer(c *Call, _ string) { c.Enter(r.next()) }

// A phone that sends a session progress and never says that it rings was asked.
func TestAPhoneThatOnlySendsProgressCountsAsRung(t *testing.T) {
	w := newParkWorld(t, twoSlots())
	w.talking()
	w.b1.Transfer("701")
	w.settle()
	w.b1.SetBehaviour(fake.Behaviour{Progress: true})
	w.advance(95 * time.Second)
	if len(w.parked("s1")) != 0 || w.a1.Calls() != 0 {
		t.Errorf("on the slot: %v, the caller has %d calls", w.parked("s1"), w.a1.Calls())
	}
	w.assertClean()
}

// Asterisk does not say whether the app that was woken came: the caller stays.
func TestAParkedCallStaysWhenAsteriskDoesNotSayWhetherTheAppCame(t *testing.T) {
	w := newParkWorldWith(t, twoSlots(), func(c *Config) {
		quickCommands(c)
		c.Wakeable = func(id string) bool { return id == "b1" }
	})
	w.talking()
	w.b1.Transfer("701")
	w.settle()
	w.b1.SetOnline(false)
	w.advance(70 * time.Second)
	w.ast.Stall("get endpoint", 100)
	w.advance(25 * time.Second)
	w.ast.Stall("get endpoint", -1000)
	if len(w.parked("s1")) != 1 || w.a1.Hears() != "moh" || !w.ast.Did("stalled get endpoint") {
		t.Errorf("on the slot: %v, the caller hears %q", w.parked("s1"), w.a1.Hears())
	}
	w.a1.HangUp()
	w.settle()
	w.assertClean()
}
