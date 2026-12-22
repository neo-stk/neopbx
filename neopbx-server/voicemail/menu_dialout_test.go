package voicemail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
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
	source  *routingSource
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
	o := &dialOutOffice{routing: r, source: &routingSource{r: r}}
	o.harness = newHarnessWith(t, func(c *engine.Config) { c.Routing, c.Directory = o.source, menuNumber{c.Directory} })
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

// TestNoHelpLineFromOutsideAfterAnOutsideLine: a rule that takes a prefix
// off the number does not open a help line, or an emergency number, to a
// caller from outside.
func TestNoHelpLineFromOutsideAfterAnOutsideLine(t *testing.T) {
	for _, number := range []string{"9116123", "0049116123", "9112"} {
		t.Run(number, func(t *testing.T) {
			o := newDialOutOffice(t, "482615")
			o.routing.Outbound = []engine.OutboundRule{{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"1"}}, {ID: "r1", TrunkIDs: []string{"1"}}}
			o.allow()
			o.fromOutside("482615")
			o.dtmf(o.carrier, keyDialOut+number+"#")
			o.advance(2 * time.Second)
			if d := o.dialled(); len(d) != 0 {
				t.Fatalf("the line was asked to call %v", d)
			}
			if !o.audited("voicemail.dial_out_refused") {
				t.Error("the refusal is not in the audit log")
			}
		})
	}
}

// TestTheAuditEntryNamesTheCallerFromOutside, and says so when they hide
// their number.
func TestTheAuditEntryNamesTheCallerFromOutside(t *testing.T) {
	o := newDialOutOffice(t, "482615")
	o.allow()
	o.fromOutside("482615")
	o.dtmf(o.carrier, keyDialOut+dialledOut+"#")
	if d := o.auditDetails("voicemail.dial_out"); d["caller_number"] != "+493023125017" {
		t.Errorf("the audit entry says %v", d)
	}
}

// TestAnEmergencyNumberInTheMenuAlwaysGoesOutFromAPhone: Alice's phone
// reached the menu by a transfer, where nothing else is dialled, and 112
// goes out as her phone's emergency call.
func TestAnEmergencyNumberInTheMenuAlwaysGoesOutFromAPhone(t *testing.T) {
	o := newDialOutOffice(t, "482615")
	o.routing.Emergency = engine.EmergencyRoute{TrunkID: "1"}
	o.allow()
	alice, a1 := o.extension("201", "Alice Example", "a1", fake.Behaviour{})
	o.b1.Dial("201")
	o.sync()
	if !a1.Answer() {
		t.Fatal("Alice's phone did not ring")
	}
	o.sync()
	calls, err := o.eng.Calls(t.Context())
	if err != nil || len(calls) != 1 {
		t.Fatalf("calls %v %v", calls, err)
	}
	if err := o.eng.Transfer(t.Context(), calls[0].ID, idText(o.bob.id), "880"); err != nil {
		t.Fatal(err)
	}
	o.sync()
	o.dtmf(a1, "202#482615#"+keyDialOut+"112#")
	o.advance(2 * time.Second)
	if d := o.dialled(); len(d) != 1 || d[0] != "112" {
		t.Fatalf("the line was asked to call %v: %v", d, o.ast.Actions())
	}
	if d := o.auditDetails("voicemail.dial_out"); d["as_extension_id"] != idText(alice.id) {
		t.Errorf("the call is not Alice's: %v", d)
	}
}

// TestAnEmergencyNumberInTheMenuWithoutRoutingData goes to the failsafe,
// as one dialled on the phone does.
func TestAnEmergencyNumberInTheMenuWithoutRoutingData(t *testing.T) {
	o := newDialOutOffice(t, "482615")
	o.allow()
	o.b1.Dial("*97")
	o.sync()
	o.dtmf(o.b1, keyDialOut)
	o.source.gone.Store(true)
	o.dtmf(o.b1, "112#")
	o.advance(time.Second)
	if n := o.ast.Count("continue"); n != 1 {
		t.Fatalf("the failsafe did not get the call: %v", o.ast.Actions())
	}
}

// withRouting gives the engine routing data without lines: a call back
// needs it to tell an emergency number.
func withRouting(c *engine.Config) {
	plan, err := numbering.Get("DE")
	if err != nil {
		panic(err)
	}
	c.Routing = &routingSource{r: &engine.Routing{Plan: plan}}
}

// routingSource gives the office's routing data until gone is set.
type routingSource struct {
	r    *engine.Routing
	gone atomic.Bool
}

func (s *routingSource) Routing(context.Context) (*engine.Routing, error) {
	if s.gone.Load() {
		return nil, errors.New("the database cannot be read")
	}
	return s.r, nil
}

// TestAnEmergencyCallFromTheMenuLooksLikeADirectOne: with the number of the
// place the phone is at, and over the same line.
func TestAnEmergencyCallFromTheMenuLooksLikeADirectOne(t *testing.T) {
	o := newDialOutOffice(t, "482615")
	o.routing.Emergency = engine.EmergencyRoute{TrunkID: "1"}
	o.routing.Trunks["1"] = func(t engine.Trunk) engine.Trunk {
		t.Numbers = append(t.Numbers, "+493023125040")
		return t
	}(o.routing.Trunks["1"])
	o.allow()
	o.dir.AddDevice(engine.Device{ID: "b1", ExtensionID: idText(o.bob.id), Name: "Bob Example", AtSite: true, SiteEmergencyCallerID: "+493023125040"})
	call := func(keys func()) {
		t.Helper()
		keys()
		o.advance(2 * time.Second)
		o.b1.HangUp()
		o.sync()
	}
	call(func() { o.b1.Dial("112"); o.sync() })
	call(func() { o.b1.Dial("*97"); o.sync(); o.dtmf(o.b1, keyDialOut+"112#") })
	recs := o.journal.All()
	if len(recs) != 2 {
		t.Fatalf("%d calls", len(recs))
	}
	for _, r := range recs {
		if !r.Emergency || r.TrunkID != "1" || r.CallerIDPresented != "+493023125040" || r.From.DeviceID != "b1" || r.To.Number != "112" {
			t.Errorf("the emergency call: %+v", r)
		}
	}
}
