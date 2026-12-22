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

// TestTheOwnPhoneCallsNoEmergencyNumberAndNoHelpLineBack: a message "from
// 112" makes no emergency call of a key press. The menu says to dial the
// number directly, and dialled directly it still goes out.
func TestTheOwnPhoneCallsNoEmergencyNumberAndNoHelpLineBack(t *testing.T) {
	for sender, want := range map[string]struct{ reason, prompt, direct string }{
		"112":       {"emergency", "voicemail/dial_emergency", "112"},
		"+49112":    {"emergency", "voicemail/dial_emergency", "112"},
		"9112":      {"emergency", "voicemail/dial_emergency", "112"},
		"116123":    {"not_allowed", "voicemail/dial_directly", "116123"},
		"+49116123": {"not_allowed", "voicemail/dial_directly", "116123"},
		"9116123":   {"not_allowed", "voicemail/dial_directly", "116123"},
	} {
		t.Run(sender, func(t *testing.T) {
			o := newDialOutOffice(t, "4826")
			o.routing.Emergency = engine.EmergencyRoute{TrunkID: "1"}
			o.routing.Outbound = []engine.OutboundRule{{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"1"}}, {ID: "r1", TrunkIDs: []string{"1"}}}
			o.setSettings(func(s *Settings) { s.Callback = true })
			o.putMessage(o.box(o.bob), sender, start.Add(-time.Hour), false)
			o.b1.Dial("*97")
			o.sync()
			o.dtmf(o.b1, keyNew+keyCallBack)
			o.advance(2 * time.Second)
			if d := o.dialled(); len(d) != 0 {
				t.Fatalf("the line was asked to call %v", d)
			}
			if why := o.auditDetails("voicemail.call_back_refused")["reason"]; why != want.reason {
				t.Errorf("the reason is %v, want %s", why, want.reason)
			}
			if !o.played(want.prompt) {
				t.Errorf("the person does not hear to dial it directly: %v", o.ast.Actions())
			}
			o.b1.HangUp()
			o.sync()
			o.b1.Dial(want.direct)
			o.sync()
			o.advance(2 * time.Second)
			if d := o.dialled(); len(d) != 1 || d[0] != want.direct {
				t.Fatalf("dialled directly the line was asked to call %v", d)
			}
		})
	}
}

// TestTheOwnPhoneCallsNobodyBackWithoutRoutingData: the failsafe would call
// an emergency number.
func TestTheOwnPhoneCallsNobodyBackWithoutRoutingData(t *testing.T) {
	o := newDialOutOffice(t, "4826")
	o.setSettings(func(s *Settings) { s.Callback = true })
	o.putMessage(o.box(o.bob), "112", start.Add(-time.Hour), false)
	o.b1.Dial("*97")
	o.sync()
	o.dtmf(o.b1, keyNew)
	o.source.gone.Store(true)
	o.dtmf(o.b1, keyCallBack)
	o.advance(time.Second)
	if n := o.ast.Count("continue"); n != 0 || len(o.dialled()) != 0 {
		t.Fatalf("the call left the menu: %v", o.ast.Actions())
	}
}

// refusingGuard refuses every country, or every call by a limit.
type refusingGuard struct {
	engine.CallGuard
	country bool
}

func (g refusingGuard) CountryAllowed(engine.Extension, string) bool { return !g.country }
func (g refusingGuard) Admit(engine.Extension, string, []engine.LiveOutside) string {
	return "calls_at_once"
}
func (g refusingGuard) MaxDuration(engine.Extension) time.Duration         { return 0 }
func (g refusingGuard) MaxInternalDuration(engine.Extension) time.Duration { return 0 }

// TestACallBackKeepsToTheRefusedRangesCountriesAndLimits: the sender chose
// the number, a costly one too.
func TestACallBackKeepsToTheRefusedRangesCountriesAndLimits(t *testing.T) {
	for name, set := range map[string]func(r *engine.Routing){
		"range":   func(r *engine.Routing) { r.Refused = []string{"+4930231250"} },
		"blocked": func(r *engine.Routing) { r.Blocked = []engine.Block{{Pattern: "+493023125091", Direction: "outbound"}} },
		"country": func(r *engine.Routing) { r.Guard = refusingGuard{country: true} },
		"limit":   func(r *engine.Routing) { r.Guard = refusingGuard{} },
	} {
		t.Run(name, func(t *testing.T) {
			o := newDialOutOffice(t, "482615")
			set(o.routing)
			callBackFromOutside(t, o, "482615", "+493023125091")
			if d := o.dialled(); len(d) != 0 {
				t.Fatalf("the line was asked to call %v", d)
			}
			if !o.audited("voicemail.call_back") {
				t.Error("the call back never reached the calling rules")
			}
		})
	}
}
