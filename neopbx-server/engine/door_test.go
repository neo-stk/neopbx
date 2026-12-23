package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// quiet is a companion that notes when the engine sends a secret.
type quiet struct {
	sending []bool
}

func (q *quiet) Name() string                               { return "quiet" }
func (q *quiet) Changed(c *Call)                            {}
func (q *quiet) Event(c *Call, leg *Leg, ev asterisk.Event) {}
func (q *quiet) End(c *Call)                                {}
func (q *quiet) SecretTones(c *Call, sending bool)          { q.sending = append(q.sending, sending) }

type doorWorld struct {
	*routingHarness
	door     Door
	station  *fake.Phone
	openings []DoorOpening
	quiet    *quiet
}

// newDoorWorld is the routing harness with a door station, extension 211
// with the code 7391 that Alice alone may open.
func newDoorWorld(t *testing.T) *doorWorld {
	w := &doorWorld{door: Door{ExtensionID: "door", Code: "7391", Key: "#", People: map[string]bool{"alice": true}}, quiet: &quiet{}}
	w.routingHarness = newRoutingHarnessWith(t, func(c *Config) {
		c.Doors = func(ext string) (Door, bool) { return w.door, ext == "door" }
		c.DoorOpened = func(o DoorOpening) { w.openings = append(w.openings, o) }
		c.Companions = func(*Call) []Companion { return []Companion{w.quiet} }
	})
	x := Extension{ID: "door", Number: "211", Name: "Front door", DepartmentID: "d1"}
	w.dir.AddExtension(x)
	w.station = w.device(x, "s1", fake.Behaviour{AnswerAfter: time.Second})
	return w
}

func (w *doorWorld) open(ext string) error {
	_, err := w.eng.OpenDoor(context.Background(), "c1", ext)
	w.settle()
	return err
}

func TestADoorOpensForAListedPersonInAnAnsweredCallOnly(t *testing.T) {
	w := newDoorWorld(t)
	w.station.Dial("201")
	w.settle()
	if err := w.open("alice"); !errors.Is(err, ErrNotAnswered) && !errors.Is(err, ErrNoDoor) && !errors.Is(err, ErrNotParty) {
		t.Errorf("while it rings: %v", err)
	}
	w.a1.SendDTMF("#")
	w.settle()
	if got := w.station.ReceivedDTMF(); got != "" {
		t.Fatalf("a ringing door got %q", got)
	}
	w.a1.Answer()
	w.advance(time.Second)
	if err := w.open("bob"); !errors.Is(err, ErrNotParty) {
		t.Errorf("somebody not on the call: %v", err)
	}
	// Nothing Alice presses reaches the station, the code itself included:
	// the engine sends it
	w.a1.SendDTMF("7391")
	w.settle()
	if got := w.station.ReceivedDTMF(); got != "" {
		t.Fatalf("Alice's own tones reached the station: %q", got)
	}
	w.a1.SendDTMF("#")
	w.settle()
	if got := w.station.ReceivedDTMF(); got != "7391" {
		t.Fatalf("the station got %q for the key", got)
	}
	if len(w.openings) != 1 || w.openings[0].Err != nil || w.openings[0].ExtensionID != "alice" || w.openings[0].DeviceID != "a1" || w.openings[0].DoorID != "door" || w.openings[0].CallID != "c1" {
		t.Errorf("openings %+v", w.openings)
	}
	if len(w.quiet.sending) != 1 || !w.quiet.sending[0] {
		t.Errorf("recordings were told %v before the tones ended", w.quiet.sending)
	}
	w.advance(2 * time.Second)
	if len(w.quiet.sending) != 2 || w.quiet.sending[1] {
		t.Errorf("recordings were told %v after them", w.quiet.sending)
	}
	if err := w.open("alice"); !errors.Is(err, ErrDoorTooFast) {
		t.Errorf("two seconds later: %v", err)
	}
	w.advance(2 * time.Second)
	if err := w.open("alice"); err != nil {
		t.Errorf("through the API: %v", err)
	}
	for range 6 {
		w.advance(4 * time.Second)
		_ = w.open("alice")
	}
	if got := strings.Count(w.station.ReceivedDTMF(), "7391"); got != doorPerPerson {
		t.Errorf("the code went out %d times in a minute, want %d", got, doorPerPerson)
	}
	// The digits of the call control API are no way round the list
	if err := w.eng.SendDTMF(context.Background(), "c1", "alice", "7391"); !errors.Is(err, ErrNotPossibleForThisCall) {
		t.Errorf("digits to a door through the API: %v", err)
	}
	if got := w.a1.ReceivedDTMF(); got != "" {
		t.Errorf("Alice's phone got %q", got)
	}
}

func TestADoorStaysShutForWhoIsNotListed(t *testing.T) {
	w := newDoorWorld(t)
	w.b1.Dial("211")
	w.advance(2 * time.Second)
	if !w.b1.TalksTo(w.station) {
		t.Fatal("Bob does not talk to the door")
	}
	if err := w.open("bob"); !errors.Is(err, ErrDoorNotAllowed) {
		t.Errorf("Bob: %v", err)
	}
	w.b1.SendDTMF("7391")
	w.b1.SendDTMF("#")
	w.settle()
	if got := w.station.ReceivedDTMF(); got != "" {
		t.Fatalf("Bob's tones reached the station: %q", got)
	}
	// Alice comes in, and only her key counts
	if err := w.eng.Transfer(context.Background(), "c1", "bob", "201"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.a1.Answer()
	w.advance(time.Second)
	w.station.SendDTMF("#")
	w.settle()
	if got := w.station.ReceivedDTMF(); got != "" {
		t.Fatalf("the station opened itself: %q", got)
	}
	w.door.Code = ""
	if err := w.open("alice"); !errors.Is(err, ErrDoorNoCode) {
		t.Errorf("a door without a code: %v", err)
	}
}

// A phone number never opens the door unless the administrator let it, and
// then only the one a listed person's call went on to.
func TestAnOutsidePhoneOpensTheDoorOnlyWhenAllowed(t *testing.T) {
	for _, tc := range []struct {
		name    string
		by      string // who sends the door on to the outside number
		outside bool
		want    string
	}{
		{"off by default", "alice", false, ""},
		{"a listed person's", "alice", true, "7391"},
		{"somebody else's", "bob", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newDoorWorld(t)
			w.door.Outside = tc.outside
			phone, number := w.a1, "201"
			if tc.by == "bob" {
				phone, number = w.b1, "202"
			}
			w.station.Dial(number)
			w.settle()
			phone.Answer()
			w.advance(time.Second)
			if err := w.eng.Transfer(context.Background(), "c1", tc.by, "030 23125100"); err != nil {
				t.Fatal(err)
			}
			w.advance(2 * time.Second)
			if !w.station.TalksTo(w.carrierA) {
				t.Fatal("the door does not talk to the outside number")
			}
			w.carrierA.SendDTMF("7391")
			w.carrierA.SendDTMF("#")
			w.settle()
			if got := w.station.ReceivedDTMF(); got != tc.want {
				t.Errorf("the station got %q, want %q", got, tc.want)
			}
			if tc.want != "" && (len(w.openings) != 1 || !w.openings[0].Outside || w.openings[0].ExtensionID != "alice") {
				t.Errorf("openings %+v", w.openings)
			}
		})
	}
	t.Run("a caller from outside", func(t *testing.T) {
		w := newDoorWorld(t)
		w.door.Outside = true
		w.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
		w.settle()
		w.a1.Answer()
		w.advance(time.Second)
		if err := w.eng.Transfer(context.Background(), "c1", "alice", "211"); err != nil {
			t.Fatal(err)
		}
		w.advance(2 * time.Second)
		if !w.station.TalksTo(w.carrierA) {
			t.Fatal("the caller does not talk to the door")
		}
		w.carrierA.SendDTMF("7391#")
		w.settle()
		if got := w.station.ReceivedDTMF(); got != "" {
			t.Errorf("an outside caller's tones reached the station: %q", got)
		}
	})
}

// Two people who talk on after the door left the call hear each other's
// tones again.
func TestTonesPassAgainOnceTheDoorIsGone(t *testing.T) {
	w := newDoorWorld(t)
	w.a1.Dial("211")
	w.advance(2 * time.Second)
	if err := w.eng.AddParty(context.Background(), "c1", "alice", "202"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.b1.Answer()
	w.advance(time.Second)
	w.a1.SendDTMF("5")
	w.settle()
	if got := w.station.ReceivedDTMF() + w.b1.ReceivedDTMF(); got != "" {
		t.Fatalf("with the door on the call a tone reached %q", got)
	}
	w.station.HangUp()
	w.advance(time.Second)
	w.a1.SendDTMF("6")
	w.settle()
	if got := w.b1.ReceivedDTMF(); got != "6" {
		t.Errorf("after the door left Bob got %q", got)
	}
}

// Which extension a phone number opens the door as: the one whose mobile it
// is or whose call went on to it, never a caller, another phone system or
// a number of a call that tried several.
func TestAPhoneNumberOpensTheDoorAsItsOwnExtensionAlone(t *testing.T) {
	const mobile, other = "+493023125100", "+493023125101"
	for name, tc := range map[string]struct {
		leg  Leg
		want string
	}{
		"the number the call went on to":      {Leg{Trunk: "t", Role: RoleCallee, e164: mobile}, "alice"},
		"a colleague's mobile that rang too":  {Leg{Trunk: "t", Role: RoleCallee, e164: other, mobileOf: Extension{ID: "bob"}}, "bob"},
		"another number the call tried":       {Leg{Trunk: "t", Role: RoleCallee, e164: other}, ""},
		"a number a colleague added":          {Leg{Trunk: "t", Role: RoleCallee, e164: other, outside: &legOutside{For: "bob", Number: other}}, "bob"},
		"a caller put through, by any number": {Leg{Trunk: "t", Role: RoleCaller, e164: mobile}, ""},
		"another phone system":                {Leg{Trunk: "t", Role: RoleCallee, Number: "201"}, ""},
	} {
		c := &Call{rec: CallRecord{OutsideFor: "alice", OutsideNumber: mobile}}
		if got, outside := c.doorPerson(&tc.leg); got != tc.want || !outside {
			t.Errorf("%s opens as %q (outside %v), want %q", name, got, outside, tc.want)
		}
	}
}

// A person who has the call with the door on hold opens nothing until they
// take it back.
func TestADoorOnHoldStaysShut(t *testing.T) {
	w := newDoorWorld(t)
	w.a1.Dial("211")
	w.advance(2 * time.Second)
	opens := func() bool {
		list, err := w.eng.OwnCalls(context.Background(), Person{{ExtensionID: "alice"}})
		if err != nil || len(list) != 1 {
			t.Fatalf("own calls %v %v", list, err)
		}
		return list[0].DoorOpens
	}
	if !opens() {
		t.Error("the call with the door does not offer to open it")
	}
	if err := w.eng.Hold(context.Background(), "c1", "alice"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if err := w.open("alice"); !errors.Is(err, ErrDoorOnHold) || opens() {
		t.Errorf("on hold: %v, offered %v", err, opens())
	}
	w.a1.SendDTMF("#")
	w.settle()
	if got := w.station.ReceivedDTMF(); got != "" {
		t.Fatalf("a door on hold got %q", got)
	}
	if err := w.eng.Resume(context.Background(), "c1", "alice"); err != nil {
		t.Fatal(err)
	}
	w.settle()
	if err := w.open("alice"); err != nil || w.station.ReceivedDTMF() != "7391" {
		t.Errorf("after it: %v, the station got %q", err, w.station.ReceivedDTMF())
	}
	// The extension goes to someone else (#2777): the door's list means
	// whoever has it, and the call is not theirs
	w.advance(10 * time.Second)
	alice, err := w.dir.Extension(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	before, next := w.handOver(alice)
	for who, p := range map[string]Person{"who had the extension": before, "who has it now": next} {
		if _, err := w.eng.OpenDoor(context.Background(), "c1", "alice", As(p)); err == nil {
			t.Errorf("%s opened the door", who)
		}
	}
	if opens() {
		t.Error("the door is offered to who had the extension")
	}
}

// Somebody who acts for a listed person sends the call with the door on, or
// brings a phone number into it: that number opens nothing, also where the
// listed person's own would (ForAnother).
func TestANumberSomebodyElseChoseOpensNoDoor(t *testing.T) {
	const number = "030 23125100"
	for name, send := range map[string]func(w *doorWorld, opts []ControlOption) error{
		"transferred": func(w *doorWorld, opts []ControlOption) error {
			w.a1.Answer()
			w.advance(time.Second)
			return w.eng.Transfer(context.Background(), "c1", "alice", number, opts...)
		},
		"added": func(w *doorWorld, opts []ControlOption) error {
			w.a1.Answer()
			w.advance(time.Second)
			return w.eng.AddParty(context.Background(), "c1", "alice", number, opts...)
		},
		"diverted while it rings": func(w *doorWorld, opts []ControlOption) error {
			return w.eng.Divert(context.Background(), "c1", number, "alice", opts...)
		},
	} {
		for who, opts := range map[string][]ControlOption{"herself": nil, "somebody else": {ForAnother()}} {
			t.Run(name+" by "+who, func(t *testing.T) {
				w := newDoorWorld(t)
				w.door.Outside = true
				w.station.Dial("201")
				w.settle()
				if err := send(w, opts); err != nil {
					t.Fatal(err)
				}
				w.advance(2 * time.Second)
				if !w.station.TalksTo(w.carrierA) {
					t.Fatal("the door does not talk to the number")
				}
				w.carrierA.SendDTMF("#")
				w.settle()
				want := "7391"
				if opts != nil {
					want = ""
				}
				if got := w.station.ReceivedDTMF(); got != want {
					t.Errorf("the station got %q, want %q", got, want)
				}
			})
		}
	}
}
