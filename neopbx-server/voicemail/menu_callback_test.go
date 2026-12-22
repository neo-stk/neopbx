package voicemail

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// callBackFromOutside has a caller from outside open Bob's box and press
// the key that calls the message's sender back. It returns the reason of
// the refusal the audit log holds, "" for none.
func callBackFromOutside(t *testing.T, o *dialOutOffice, pin, sender string) string {
	t.Helper()
	o.setSettings(func(s *Settings) { s.Callback, s.CallbackOutside = true, true })
	o.putMessage(o.box(o.bob), sender, start.Add(-time.Hour), false)
	o.fromOutside(pin)
	o.dtmf(o.carrier, keyNew)
	o.dtmf(o.carrier, keyCallBack)
	o.advance(2 * time.Second)
	reason, _ := o.auditDetails("voicemail.call_back_refused")["reason"].(string)
	return reason
}

func TestACallBackFromOutsideGoesOutWithSixDigits(t *testing.T) {
	o := newDialOutOffice(t, "482615")
	if why := callBackFromOutside(t, o, "482615", "+493023125091"); why != "" {
		t.Fatalf("refused: %s", why)
	}
	if d := o.dialled(); len(d) != 1 || d[0] != dialledOut {
		t.Fatalf("the line was asked to call %v", d)
	}
	if !o.played("voicemail/callback_option") {
		t.Error("calling back is not offered")
	}
	d := o.auditDetails("voicemail.call_back")
	if d["from"] != "outside" || d["as_extension_id"] != idText(o.bob.id) || d["caller_number"] != "+493023125017" {
		t.Errorf("the audit entry says %v", d)
	}
}

// TestAShortPINDoesNotCallBackFromOutside, while it does on Bob's own phone.
func TestAShortPINDoesNotCallBackFromOutside(t *testing.T) {
	o := newDialOutOffice(t, "4826")
	if why := callBackFromOutside(t, o, "4826", "+493023125091"); why != "not_allowed" {
		t.Errorf("the reason is %q", why)
	}
	if o.played("voicemail/callback_option") {
		t.Error("calling back is offered after a PIN of four digits")
	}
	if d := o.dialled(); len(d) != 0 {
		t.Fatalf("the line was asked to call %v", d)
	}
	o.carrier.HangUp()
	o.sync()
	o.b1.Dial("*97")
	o.sync()
	o.dtmf(o.b1, keySaved)
	o.dtmf(o.b1, keyCallBack)
	o.advance(2 * time.Second)
	if d := o.dialled(); len(d) != 1 || d[0] != dialledOut {
		t.Fatalf("the line was asked to call %v", d)
	}
}

// TestACallBackFromOutsideReachesNoEmergencyNumberAndNoHelpLine: the sender
// of a message chose the number, in whatever form.
func TestACallBackFromOutsideReachesNoEmergencyNumberAndNoHelpLine(t *testing.T) {
	for sender, want := range map[string]string{
		"112": "emergency", "+49112": "emergency", "0049112": "emergency", "9112": "emergency",
		"116123": "not_allowed", "+49116123": "not_allowed", "0049116123": "not_allowed", "9116123": "not_allowed",
		"*97": "not_allowed", "#31#112": "not_allowed",
	} {
		t.Run(sender, func(t *testing.T) {
			o := newDialOutOffice(t, "482615")
			o.routing.Emergency = engine.EmergencyRoute{TrunkID: "1"}
			o.routing.Outbound = []engine.OutboundRule{{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"1"}}, {ID: "r1", TrunkIDs: []string{"1"}}}
			if why := callBackFromOutside(t, o, "482615", sender); why != want {
				t.Errorf("the reason is %q, want %q", why, want)
			}
			if d := o.dialled(); len(d) != 0 {
				t.Fatalf("the line was asked to call %v", d)
			}
		})
	}
}

// TestACallBackFromOutsideWithoutRoutingDataIsRefused: the failsafe would
// call an emergency number.
func TestACallBackFromOutsideWithoutRoutingDataIsRefused(t *testing.T) {
	o := newDialOutOffice(t, "482615")
	o.setSettings(func(s *Settings) { s.Callback, s.CallbackOutside = true, true })
	o.putMessage(o.box(o.bob), "+493023125091", start.Add(-time.Hour), false)
	o.fromOutside("482615")
	o.dtmf(o.carrier, keyNew)
	o.source.gone.Store(true)
	o.dtmf(o.carrier, keyCallBack)
	o.advance(time.Second)
	if n := o.ast.Count("continue"); n != 0 || len(o.dialled()) != 0 {
		t.Fatalf("the call left the menu: %v", o.ast.Actions())
	}
}

func TestACallBackFromOutsideKeepsToTheExtensionsBarring(t *testing.T) {
	o := newDialOutOffice(t, "482615")
	o.dir.AddExtension(engine.Extension{ID: idText(o.bob.id), Number: "202", Name: "Bob Example", DepartmentID: "1", OutboundCalls: engine.OutboundInternal})
	callBackFromOutside(t, o, "482615", "+493023125091")
	if d := o.dialled(); len(d) != 0 {
		t.Fatalf("a barred extension called %v back", d)
	}
}
