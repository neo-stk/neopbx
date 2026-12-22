package voicemail

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

const (
	menuDID    = "+493023125002"
	dialledOut = "03023125091"
)

// dialOutOffice is a server with one line, whose number menuDID leads to
// the dial-in menu, and Bob with a box and the PIN given.
type dialOutOffice struct {
	*harness
	bob     extension
	b1      *fake.Phone
	carrier *fake.Phone
	routing *engine.Routing
}

func newDialOutOffice(t *testing.T, pin string) *dialOutOffice {
	t.Helper()
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	r := &engine.Routing{Plan: plan, Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true, Outbound: true,
		MainNumber: "+493023125000", Numbers: []string{"+493023125000", menuDID}, InboundFormat: numbering.FormatNational, InboundSource: "request_uri",
		CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatNational}},
		Outbound: []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
		DIDs:     map[string]engine.DID{menuDID: {Number: menuDID, TrunkID: "1", DepartmentID: "1", Destination: engine.Ref{Kind: KindMenu, ID: "1"}}}}
	o := &dialOutOffice{routing: r}
	o.harness = newHarnessWith(t, func(c *engine.Config) { c.Routing = engine.StaticRouting{R: r} })
	o.bob, o.b1 = o.extension("202", "Bob Example", "b1", fake.Behaviour{})
	o.setPIN(o.box(o.bob), pin)
	o.carrier = o.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	for _, n := range []string{dialledOut, "112", "116123"} {
		o.carrier.SetNumber(n, fake.Behaviour{AnswerAfter: time.Second})
	}
	return o
}

func (o *dialOutOffice) allow() {
	on := true
	o.patch(o.box(o.bob), Patch{DialOut: &on})
}

// fromOutside calls the menu's number from outside and logs in.
func (o *dialOutOffice) fromOutside(pin string) {
	o.t.Helper()
	o.carrier.CallIn("03023125002", asterisk.Party{Number: "03023125017"}, nil)
	o.sync()
	o.dtmf(o.carrier, "202#"+pin+"#")
	if !o.played("voicemail/main_menu") {
		o.t.Fatalf("the box did not open: %v", o.ast.Actions())
	}
}

// dialled lists the numbers the line was asked to call.
func (o *dialOutOffice) dialled() []string {
	var out []string
	for _, d := range o.carrier.Dials() {
		out = append(out, d.Number)
	}
	return out
}

// TestTheMenuCallsANumberOnlyWhenTheBoxAllowsIt: off by default, neither
// offered nor done, not on the person's own phone either; switched on, the
// call goes out through the outbound rules as Bob's.
func TestTheMenuCallsANumberOnlyWhenTheBoxAllowsIt(t *testing.T) {
	o := newDialOutOffice(t, "482615")
	o.b1.Dial("*97")
	o.sync()
	if o.played("voicemail/dial_option") {
		t.Error("dialling out is offered while it is off")
	}
	o.dtmf(o.b1, keyDialOut)
	if !o.played("error/no_permission") || !o.audited("voicemail.dial_out_refused") {
		t.Errorf("the key was not refused: %v", o.ast.Actions())
	}
	o.dtmf(o.b1, dialledOut+"#")
	if d := o.dialled(); len(d) != 0 {
		t.Fatalf("a call went out: %v", d)
	}
	o.b1.HangUp()
	o.sync()

	o.allow()
	o.b1.Dial("*97")
	o.sync()
	o.dtmf(o.b1, keyDialOut)
	if !o.played("voicemail/dial_enter_number") {
		t.Fatalf("no number was asked for: %v", o.ast.Actions())
	}
	o.dtmf(o.b1, dialledOut+"#")
	o.advance(2 * time.Second)
	if d := o.dialled(); len(d) != 1 || d[0] != dialledOut {
		t.Fatalf("the line was asked to call %v", d)
	}
	if !o.b1.TalksTo(o.carrier) {
		t.Fatal("Bob does not talk to the number he entered")
	}
	d := o.auditDetails("voicemail.dial_out")
	if d["as_extension_id"] != idText(o.bob.id) || d["from"] != "own_extension" {
		t.Errorf("the audit entry says %v", d)
	}
	for k, v := range d {
		if strings.Contains(fmt.Sprint(v), "23125091") {
			t.Errorf("the audit entry holds the number in %s", k)
		}
	}
}

// TestACallerFromOutsideDialsOutWithBobsRights: with the switch on and a PIN
// of six digits the number goes out as Bob's call. What Bob may not call,
// the menu does not call either.
func TestACallerFromOutsideDialsOutWithBobsRights(t *testing.T) {
	o := newDialOutOffice(t, "482615")
	o.allow()
	o.fromOutside("482615")
	if !o.played("voicemail/dial_option") {
		t.Fatalf("dialling out is not offered: %v", o.ast.Actions())
	}
	o.dtmf(o.carrier, keyDialOut+dialledOut+"#")
	o.advance(2 * time.Second)
	if d := o.dialled(); len(d) != 1 || d[0] != dialledOut {
		t.Fatalf("the line was asked to call %v", d)
	}
	if d := o.auditDetails("voicemail.dial_out"); d["from"] != "outside" || d["as_extension_id"] != idText(o.bob.id) {
		t.Errorf("the audit entry says %v", d)
	}
}

func TestDiallingOutKeepsToTheExtensionsBarring(t *testing.T) {
	o := newDialOutOffice(t, "482615")
	o.allow()
	o.dir.AddExtension(engine.Extension{ID: idText(o.bob.id), Number: "202", Name: "Bob Example", DepartmentID: "1", OutboundCalls: engine.OutboundInternal})
	o.fromOutside("482615")
	o.dtmf(o.carrier, keyDialOut+dialledOut+"#")
	o.advance(2 * time.Second)
	if d := o.dialled(); len(d) != 0 {
		t.Fatalf("a barred extension called %v from the menu", d)
	}
}

// TestAShortPINDoesNotDialOutFromOutside: four digits can be found by
// trying in spite of the lockout. On Bob's own phone they are enough.
func TestAShortPINDoesNotDialOutFromOutside(t *testing.T) {
	o := newDialOutOffice(t, "4826")
	o.allow()
	o.fromOutside("4826")
	if o.played("voicemail/dial_option") {
		t.Error("dialling out is offered after a PIN of four digits")
	}
	o.dtmf(o.carrier, keyDialOut+dialledOut+"#")
	o.advance(2 * time.Second)
	if d := o.dialled(); len(d) != 0 {
		t.Fatalf("the line was asked to call %v", d)
	}
}

// TestNoEmergencyCallAndNoHelpLineFromOutside: in any form a number is
// written. The refusal names no number anywhere.
func TestNoEmergencyCallAndNoHelpLineFromOutside(t *testing.T) {
	for number, prompt := range map[string]string{"112": "voicemail/dial_emergency", "0049112": "voicemail/dial_emergency", "116123": "error/no_permission"} {
		t.Run(number, func(t *testing.T) {
			o := newDialOutOffice(t, "482615")
			o.allow()
			o.fromOutside("482615")
			o.dtmf(o.carrier, keyDialOut+number+"#")
			o.advance(2 * time.Second)
			if d := o.dialled(); len(d) != 0 {
				t.Fatalf("the line was asked to call %v", d)
			}
			if !o.played(prompt) {
				t.Errorf("the caller does not hear why: %v", o.ast.Actions())
			}
			if d := o.auditDetails("voicemail.dial_out_refused"); d == nil || strings.Contains(fmt.Sprint(d), number) {
				t.Errorf("the audit entry says %v", d)
			}
		})
	}
}

// TestAnEmergencyNumberInTheMenuOfTheOwnPhoneIsAnEmergencyCall: whoever
// enters 112 at a phone of the system reaches it, as if they had dialled it.
func TestAnEmergencyNumberInTheMenuOfTheOwnPhoneIsAnEmergencyCall(t *testing.T) {
	o := newDialOutOffice(t, "4826")
	o.routing.Emergency = engine.EmergencyRoute{TrunkID: "1"}
	o.allow()
	o.b1.Dial("*97")
	o.sync()
	o.dtmf(o.b1, keyDialOut+"112#")
	o.advance(2 * time.Second)
	if d := o.dialled(); len(d) != 1 || d[0] != "112" {
		t.Fatalf("the line was asked to call %v: %v", d, o.ast.Actions())
	}
	recs, err := o.eng.Calls(t.Context())
	if err != nil || len(recs) != 1 || recs[0].Direction != engine.DirectionEmergency {
		t.Fatalf("the call is no emergency call: %+v %v", recs, err)
	}
}
