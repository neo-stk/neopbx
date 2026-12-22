package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

const outsideNumber = "+493023125990"

// callInWorld is the routing harness (alice 201, bob 202, two carriers)
// with a room 800.
type callInWorld struct {
	*routingHarness
	guard *callInGuard
}

// callInGuard refuses what refuse says and notes who it was asked for.
type callInGuard struct {
	refuse string
	asked  []string
	max    time.Duration
}

func (g *callInGuard) CountryAllowed(Extension, string) bool { return true }
func (g *callInGuard) Admit(u Extension, e164 string, live []LiveOutside) string {
	g.asked = append(g.asked, u.ID+" "+e164)
	return g.refuse
}
func (g *callInGuard) OutsideEnded(string, string, LiveOutside)    {}
func (g *callInGuard) MaxDuration(Extension) time.Duration         { return g.max }
func (g *callInGuard) MaxInternalDuration(Extension) time.Duration { return 0 }

func newCallInWorld(t *testing.T, room ConferenceRoom) *callInWorld {
	t.Helper()
	w := &callInWorld{guard: &callInGuard{}}
	w.routingHarness = newRoutingHarnessWith(t, func(c *Config) {
		c.Conferences = &Conferences{Source: &roomSource{rooms: map[string]ConferenceRoom{room.ID: room}, pins: map[string][2]string{}},
			Speak: func(_ *Call, items ...Say) ([]string, error) { return []string{"sound:" + items[0].Key}, nil }}
		c.Directory = extraNumbers{Directory: c.Directory, resolve: func(n string) (Ref, bool) {
			return Ref{Kind: DestinationConferenceRoom, ID: room.ID}, n == room.Number
		}}
	}, func(r *Routing) { r.Guard = w.guard })
	return w
}

func (w *callInWorld) state() ConferenceState {
	w.t.Helper()
	s, err := w.eng.Conference(context.Background(), "r1")
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

func (w *callInWorld) callIn(number string) (string, error) {
	id, err := w.eng.ConferenceCallIn(context.Background(), "r1", ConferenceCall{Number: number, AsExtensionID: "alice"})
	w.settle()
	return id, err
}

// A number is called with alice's rules and caller ID and counts for her.
// Whoever answers joins with a key, so a mailbox never does.
func TestARoomCallsANumberForWhoeverAsked(t *testing.T) {
	w := newCallInWorld(t, openRoom())
	w.guard.max = time.Hour
	w.carrierA.SetNumber(outsideNumber, fake.Behaviour{AnswerAfter: 2 * time.Second})
	w.b1.Dial("800")
	w.settle()
	id, err := w.callIn("030 23125990")
	if err != nil {
		t.Fatal(err)
	}
	s := w.state()
	if len(s.Calling) != 1 || s.Calling[0].State != ConferenceRinging || s.Calling[0].Party.Number != outsideNumber || s.Calling[0].CallID != id {
		t.Fatalf("calling %+v", s.Calling)
	}
	dials := w.carrierA.Dials()
	if len(dials) != 1 || dials[0].Number != outsideNumber || dials[0].CallerID.Number != "+493023125001" {
		t.Fatalf("the carrier got %+v, want alice's caller ID", dials)
	}
	w.advance(3 * time.Second)
	if n := len(w.state().Members); n != 1 {
		t.Fatalf("%d people in the room before the key", n)
	}
	w.carrierA.SendDTMF("1")
	w.advance(5 * time.Second)
	s = w.state()
	if len(s.Members) != 2 || len(s.Calling) != 0 || s.Members[1].Party.Number != outsideNumber {
		t.Fatalf("after the key %+v", s)
	}
	if !w.b1.TalksTo(w.carrierA) || !w.carrierA.TalksTo(w.b1) {
		t.Error("bob and the person outside do not talk")
	}
	w.carrierA.HangUp()
	w.settle()
	if s = w.state(); len(s.Calling) != 1 || s.Calling[0].State != ConferenceLeft {
		t.Errorf("after they hung up %+v", s.Calling)
	}
	rec := w.call(id)
	if rec.From.ExtensionID != "alice" || rec.Direction != DirectionOutbound || rec.OutsideFor != "alice" || rec.OutsideNumber != outsideNumber ||
		rec.CallerIDPresented != "+493023125001" || rec.TrunkID != "1" {
		t.Errorf("record %+v", rec)
	}
	if rec.AnsweredBy == nil || rec.AnsweredBy.Number != outsideNumber || rec.To.Name != "" {
		t.Errorf("the record says %+v answered and names the called number %q", rec.AnsweredBy, rec.To.Name)
	}
	w.b1.HangUp()
	w.settle()
	if s = w.state(); len(s.Calling) != 0 {
		t.Errorf("still shown after the conference: %+v", s.Calling)
	}
	w.assertClean()
}

// Nobody presses the key: the call ends and nobody joined.
func TestAMailboxDoesNotJoinARoom(t *testing.T) {
	w := newCallInWorld(t, openRoom())
	w.carrierA.SetNumber(outsideNumber, fake.Behaviour{AnswerAfter: time.Second})
	w.b1.Dial("800")
	w.settle()
	if _, err := w.callIn(outsideNumber); err != nil {
		t.Fatal(err)
	}
	w.advance(time.Minute)
	if s := w.state(); len(s.Members) != 1 || len(s.Calling) != 1 || s.Calling[0].State != ConferenceNoAnswer || w.carrierA.Calls() != 0 {
		t.Errorf("after a mailbox answered %+v, %d calls", s, w.carrierA.Calls())
	}
	// Calling them again shows them once
	if _, err := w.callIn(outsideNumber); err != nil {
		t.Fatal(err)
	}
	if s := w.state(); len(s.Calling) != 1 || s.Calling[0].State != ConferenceRinging {
		t.Errorf("called again %+v", s.Calling)
	}
	if err := w.eng.ConferenceKick(context.Background(), "r1", w.state().Calling[0].CallID); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if s := w.state(); len(s.Calling) != 0 || w.carrierA.Calls() != 0 {
		t.Errorf("after the call was stopped %+v", s)
	}
}

// A person whose phone rings for the room is not called a second time, and
// ending the conference stops their call.
func TestEndingAConferenceStopsCallingPeopleIn(t *testing.T) {
	w := newCallInWorld(t, openRoom())
	w.carrierA.SetNumber(outsideNumber, fake.Behaviour{})
	w.b1.Dial("800")
	w.settle()
	first, err := w.callIn(outsideNumber)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := w.callIn(outsideNumber); err != nil || again != first || len(w.carrierA.Dials()) != 1 {
		t.Errorf("called again while it rang: %s, %v, %d calls", again, err, len(w.carrierA.Dials()))
	}
	if err := w.eng.ConferenceEnd(context.Background(), "r1"); err != nil {
		t.Fatal(err)
	}
	w.advance(5 * time.Second)
	if s := w.state(); w.carrierA.Calls() != 0 || len(s.Calling) != 0 || len(s.Members) != 0 {
		t.Errorf("after the end %+v, %d calls outside", s, w.carrierA.Calls())
	}
	w.assertClean()
}

func TestARoomSaysWhyANumberDidNotComeIn(t *testing.T) {
	w := newCallInWorld(t, openRoom())
	w.b1.Dial("800")
	w.carrierA.SetNumber("+493023125991", fake.Behaviour{Busy: true, RespondAfter: time.Second})
	w.settle()
	if _, err := w.callIn("+493023125991"); err != nil {
		t.Fatal(err)
	}
	w.advance(5 * time.Second)
	if s := w.state(); len(s.Calling) != 1 || s.Calling[0].State != ConferenceBusy {
		t.Errorf("a busy number %+v", s.Calling)
	}
	if n := len(w.carrierB.Dials()); n != 0 {
		t.Errorf("a busy number went to the next line %d times", n)
	}
}

// What the person may not call themselves is not called into a room, and
// an emergency number or a help line never is. Nothing is dialled.
func TestARoomCallsOnlyWhatThePersonMayCall(t *testing.T) {
	w := newCallInWorld(t, openRoom())
	for number, want := range map[string]error{"112": ErrConferenceNumber, "110": ErrConferenceNumber, "0112": ErrConferenceNumber,
		"116123": ErrConferenceNumber, "08001110111": ErrConferenceNumber, "800": ErrConferenceNumber, "299": ErrConferenceNoRoute} {
		if _, err := w.callIn(number); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", number, err, want)
		}
	}
	w.guard.refuse = GuardTooManyCalls
	if _, err := w.callIn(outsideNumber); !errors.Is(err, ErrConferenceLimited) {
		t.Errorf("over the call limit: %v", err)
	}
	if a := w.guard.asked; len(a) == 0 || a[0] != "alice "+outsideNumber {
		t.Errorf("the guard was asked for %v", a)
	}
	w.guard.refuse = ""
	w.r.Outbound = nil
	if _, err := w.callIn(outsideNumber); !errors.Is(err, ErrConferenceNoRoute) {
		t.Errorf("without an outbound rule: %v", err)
	}
	if n := len(w.carrierA.Dials()) + len(w.carrierB.Dials()); n != 0 {
		t.Errorf("%d numbers were dialled", n)
	}
	if s := w.state(); len(s.Calling) != 0 {
		t.Errorf("calling %+v", s.Calling)
	}
	w.assertClean()
}

// Refused ranges and the numbers always allowed in them hold for a number
// called into a room or a meeting as for one a person dials (#2695).
func TestCallingInKeepsToRefusedRangesAndTheirExceptions(t *testing.T) {
	w := newCallInWorld(t, openRoom())
	w.r.Refused, w.r.AlwaysAllowed = []string{"+4930231259"}, []string{outsideNumber}
	w.carrierA.SetNumber(outsideNumber, fake.Behaviour{AnswerAfter: time.Hour})
	for number, want := range map[string]DecisionKind{outsideNumber: DecideOutbound, "030 23125990": DecideOutbound,
		"030 23125991": DecideRefused, outsideNumber + "1": DecideRefused} {
		if d, err := w.eng.RouteCallIn(context.Background(), "alice", number); err != nil || d.Kind != want {
			t.Errorf("a meeting calls %s: %s, %v, want %s", number, d.Kind, err, want)
		}
	}
	if _, err := w.callIn("030 23125991"); !errors.Is(err, ErrConferenceNoRoute) {
		t.Errorf("a room calls into the range: %v", err)
	}
	if n := len(w.carrierA.Dials()) + len(w.carrierB.Dials()); n != 0 {
		t.Fatalf("%d numbers of the range were dialled", n)
	}
	id, err := w.callIn("030 23125990")
	if err != nil {
		t.Fatalf("a room calls the allowed number: %v", err)
	}
	if dials := w.carrierA.Dials(); len(dials) != 1 || dials[0].Number != outsideNumber {
		t.Errorf("the carrier got %+v", dials)
	}
	if err := w.eng.HangUp(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.assertClean()
}

// The people who ring count toward the room's size.
func TestARoomCallsNobodyPastItsSize(t *testing.T) {
	room := openRoom()
	room.MaxParticipants = 2
	w := newCallInWorld(t, room)
	w.carrierA.SetNumber(outsideNumber, fake.Behaviour{})
	w.b1.Dial("800")
	w.settle()
	if _, err := w.callIn(outsideNumber); err != nil {
		t.Fatal(err)
	}
	if _, err := w.callIn("+493023125991"); !errors.Is(err, ErrConferenceFull) {
		t.Errorf("a third person for a room of two: %v", err)
	}
}

// A line that fails gives way to the next one, and the longest duration of
// an outside call holds in a room.
func TestACallIntoARoomTriesTheNextLineAndEndsAtItsLimit(t *testing.T) {
	w := newCallInWorld(t, openRoom())
	w.guard.max = time.Minute
	w.carrierA.SetNumber(outsideNumber, fake.Behaviour{FailCause: asterisk.CauseCongestion})
	w.carrierB.SetNumber("03023125990", fake.Behaviour{AnswerAfter: time.Second})
	w.b1.Dial("800")
	w.settle()
	if _, err := w.callIn(outsideNumber); err != nil {
		t.Fatal(err)
	}
	w.advance(2 * time.Second)
	w.carrierB.SendDTMF("1")
	w.advance(2 * time.Second)
	if n := len(w.state().Members); n != 2 {
		t.Fatalf("%d people after the second line took the call", n)
	}
	w.advance(time.Minute)
	if n := len(w.state().Members); n != 1 {
		t.Errorf("%d people after the longest duration of the outside call", n)
	}
}

// Neither the emergency service nor a help line is put into a room, by
// anyone: the call stays as it is.
func TestAnEmergencyOrHelpLineCallNeverEntersARoom(t *testing.T) {
	w := newCallInWorld(t, openRoom())
	for _, c := range []struct{ number, id string }{{"112", "c1"}, {"116123", "c2"}} {
		w.carrierA.SetNumber(c.number, fake.Behaviour{AnswerAfter: time.Second})
		w.a1.Dial(c.number)
		w.advance(2 * time.Second)
		if err := w.eng.Transfer(context.Background(), c.id, "alice", "800"); !errors.Is(err, ErrNotPossibleForThisCall) {
			t.Errorf("%s transferred into the room: %v", c.number, err)
		}
		w.settle()
		if !w.a1.TalksTo(w.carrierA) || len(w.state().Members) != 0 {
			t.Errorf("%s: alice lost the call, or it is in the room", c.number)
		}
		w.a1.HangUp()
		w.settle()
	}
	w.assertClean()
}

// dialledForms are ways to dial a number of a country: as it is, with the
// country code, after an outside line and after a code that hides the
// caller's number.
func dialledForms(p *numbering.Plan, number string) []string {
	bare := strings.TrimPrefix(number, p.NationalPrefix)
	return []string{number, "+" + p.CountryCode + bare, p.InternationalPrefix + p.CountryCode + bare, "9" + number, "#31#" + number,
		"9#31#" + number}
}

// No emergency number and no help line of any country is called into a
// room or a meeting, however it is dialled: of the server's country and of
// a country only one of the person's phones stands in.
func TestNoCountrysEmergencyNumberOrHelpLineIsCalledIn(t *testing.T) {
	ctx := context.Background()
	for _, country := range numbering.Countries() {
		p, err := numbering.Get(country)
		if err != nil {
			t.Fatal(err)
		}
		numbers := slices.Clone(p.EmergencyPlan.Numbers)
		for _, h := range p.HelpLines {
			numbers = append(numbers, h.Number)
		}
		for where, change := range map[string]func(w *callInWorld){
			"the server's": func(w *callInWorld) { w.r.Plan = p },
			"a phone's": func(w *callInWorld) {
				w.dir.AddDevice(Device{ID: "abroad", ExtensionID: "alice", AtSite: true, Country: country})
			},
		} {
			w := newCallInWorld(t, openRoom())
			w.r.Outbound = []OutboundRule{{ID: "nine", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"1"}}, {ID: "r1", TrunkIDs: []string{"1"}}}
			change(w)
			for _, n := range numbers {
				for _, dialled := range dialledForms(p, n) {
					if d, err := w.eng.RouteCallIn(ctx, "alice", dialled); !errors.Is(err, ErrConferenceNumber) {
						t.Errorf("%s, %s country: %s is called in (%s, %v)", country, where, dialled, d.Kind, err)
					}
				}
			}
		}
	}
}

// A schedule that meets a help line calls nobody, and the room does not
// say that one was on its list.
func TestAScheduleShowsNoHelpLineInTheRoom(t *testing.T) {
	w := newCallInWorld(t, openRoom())
	w.r.Outbound = append([]OutboundRule{{ID: "nine", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"1"}}}, w.r.Outbound...)
	for _, n := range []string{"116123", "9116123", "112"} {
		_, err := w.eng.ConferenceCallIn(context.Background(), "r1", ConferenceCall{Number: n, AsExtensionID: "alice", Scheduled: true})
		if !errors.Is(err, ErrConferenceNumber) {
			t.Errorf("%s: %v", n, err)
		}
	}
	w.settle()
	if s := w.state(); len(s.Calling) != 0 || len(w.carrierA.Dials()) != 0 {
		t.Errorf("the room shows %+v, %d dials", s.Calling, len(w.carrierA.Dials()))
	}
}

// Nobody is called into a room that is not open: the call would cost
// something only to say so. A locked room takes who a moderator calls in.
func TestARoomCallsPeopleInOnlyWhileItIsOpen(t *testing.T) {
	room := openRoom()
	room.Closes = start.Add(time.Minute)
	w := newCallInWorld(t, room)
	w.carrierA.SetNumber(outsideNumber, fake.Behaviour{AnswerAfter: time.Second})
	w.b1.Dial("800")
	w.settle()
	if err := w.eng.ConferenceLock(context.Background(), "r1", true); err != nil {
		t.Fatal(err)
	}
	if _, err := w.callIn(outsideNumber); err != nil {
		t.Fatal(err)
	}
	w.advance(2 * time.Second)
	w.carrierA.SendDTMF("1")
	w.advance(time.Second)
	if n := len(w.state().Members); n != 2 {
		t.Errorf("%d people in the locked room, want bob and the one called in", n)
	}
	w.advance(time.Minute)
	if _, err := w.callIn("+493023125991"); !errors.Is(err, ErrConferenceNotOpen) || len(w.carrierA.Dials()) != 1 {
		t.Errorf("a call into a closed room: %v, %d dials", err, len(w.carrierA.Dials()))
	}
}

// Someone a room called moves to another device, which shows the room.
func TestAMovedPersonARoomCalledSeesTheRoom(t *testing.T) {
	w := newCallInWorld(t, openRoom())
	w.b1.Dial("800")
	w.settle()
	id, err := w.eng.ConferenceInvite(context.Background(), "r1", "alice", ConferenceParticipant)
	if err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.a1.Answer()
	w.settle()
	if _, err := w.eng.MoveCall(context.Background(), MoveRequest{CallID: id, ExtensionID: "alice", DeviceID: "a2"}); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if got := w.a2.ShownCaller(); got.Name != "Weekly call" || got.Number != "800" {
		t.Errorf("a2 shows %+v", got)
	}
}
