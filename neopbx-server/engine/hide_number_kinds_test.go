package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The setting for the number on outside calls covers the calls the person
// places themselves, and nothing the phone system places for them (P161
// (1)). Each case names whether it applies. Alice hides her number.
func TestTheNumberSettingCoversOnlyCallsThePersonPlaces(t *testing.T) {
	const outside = "04066969123"
	pres := func(t *testing.T, h *routingHarness) string {
		t.Helper()
		var all []string
		for _, d := range append(h.carrierA.Dials(), h.carrierB.Dials()...) {
			if d.Number == "+494066969123" || d.Number == "04066969123" {
				all = append(all, d.Variables["CALLERID(pres)"])
			}
		}
		if len(all) != 1 {
			t.Fatalf("want one call to the outside number, got presentations %v", all)
		}
		return all[0]
	}
	hiding := func(h *routingHarness) {
		alice := h.alice
		alice.HideNumber = true
		h.dir.AddExtension(alice)
	}
	for _, tc := range []struct {
		name    string
		applies bool
		place   func(t *testing.T, h *routingHarness)
	}{
		{"her phone dials", true, func(t *testing.T, h *routingHarness) {
			h.a1.Dial(outside)
			h.advance(time.Second)
		}},
		{"her own click to call", true, func(t *testing.T, h *routingHarness) {
			if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: outside, Own: true, Personal: true}); err != nil {
				t.Fatal(err)
			}
			h.advance(time.Second)
			h.a1.Answer()
			h.advance(time.Second)
		}},
		{"her click to call through a paired token", true, func(t *testing.T, h *routingHarness) {
			if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: outside, Personal: true}); err != nil {
				t.Fatal(err)
			}
			h.advance(time.Second)
			h.a1.Answer()
			h.advance(time.Second)
		}},
		{"a queue callback or a flow's call for her", false, func(t *testing.T, h *routingHarness) {
			if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: outside}); err != nil {
				t.Fatal(err)
			}
			h.advance(time.Second)
			h.a1.Answer()
			h.advance(time.Second)
		}},
		{"her blind transfer of a call", false, func(t *testing.T, h *routingHarness) {
			h.b1.Dial("201")
			h.advance(time.Second)
			h.a1.Answer()
			h.advance(time.Second)
			if err := h.eng.Transfer(context.Background(), "c1", "alice", outside); err != nil {
				t.Fatal(err)
			}
			h.advance(2 * time.Second)
		}},
		{"her Send elsewhere of a ringing call", false, func(t *testing.T, h *routingHarness) {
			h.b1.Dial("201")
			h.advance(time.Second)
			if err := h.eng.Divert(context.Background(), "c1", outside, "alice"); err != nil {
				t.Fatal(err)
			}
			h.advance(2 * time.Second)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRoutingHarness(t)
			hiding(h)
			h.carrierA.SetNumber("+494066969123", fake.Behaviour{AnswerAfter: 30 * time.Second})
			h.carrierB.SetNumber("04066969123", fake.Behaviour{AnswerAfter: 30 * time.Second})
			tc.place(t, h)
			want := "allowed"
			if tc.applies {
				want = "prohib"
			}
			if got := pres(t, h); got != want {
				t.Errorf("presentation %q, want %q", got, want)
			}
		})
	}
	// A fax she sends shows the number too.
	h := newRoutingHarness(t)
	hiding(h)
	alice, _ := h.dir.Extension(context.Background(), "alice")
	d, err := h.eng.faxDecision(context.Background(), alice, outside)
	if err != nil || d.Kind != DecideOutbound || d.Anonymous {
		t.Errorf("a fax: %+v %v", d, err)
	}
}

// The emergency rule is held where the call is dialled out, not only where
// it is decided (P161 (4)): every emergency form, from an extension that
// hides its number, reaches the line with the presentation allowed and a
// number.
func TestAHidingExtensionsEmergencyCallsCarryTheNumberOnTheLine(t *testing.T) {
	for _, tc := range []struct {
		name    string
		rule    *OutboundRule
		dialled []string
	}{
		{name: "plain", dialled: []string{"112", "110", "0112", "112#", "112,,5", "*31#112", "#31#112", "#31#110", "+49112", "0049112", "112p4", "112w4", "112 ext 5", "#31#*31#112", "*31##31#112", "#31##31#110"}},
		{name: "9", rule: &OutboundRule{Prefix: "9", StripDigits: 1}, dialled: []string{"9112", "90112", "9+49112", "9112#", "9112,,5", "#31#9112", "*31#9112"}},
		{name: "0", rule: &OutboundRule{Prefix: "0", StripDigits: 1}, dialled: []string{"0112", "00112"}},
		{name: "two digits", rule: &OutboundRule{StripDigits: 2}, dialled: []string{"12112", "#31#47112"}},
		{name: "9 to an area code", rule: &OutboundRule{Prefix: "9", StripDigits: 1, Prepend: "030"}, dialled: []string{"9112"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, dialled := range tc.dialled {
				s := newHelpLineHarness(t, "DE", func(r *Routing) {
					r.AreaCode = "30"
					if tc.rule != nil {
						x := *tc.rule
						x.ID, x.TrunkIDs = "rx", []string{"1"}
						r.Outbound = append([]OutboundRule{x}, r.Outbound...)
					}
				})
				u := s.alice
				u.HideNumber, u.DepartmentID = true, "d1"
				s.dir.AddExtension(u)
				s.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
				s.carrier.SetNumber("110", fake.Behaviour{AnswerAfter: time.Second})
				s.a1.Dial(dialled)
				s.advance(2 * time.Second)
				dials := s.carrier.Dials()
				s.a1.HangUp()
				s.settle()
				rec := s.call("c1")
				if len(dials) != 1 || !rec.Emergency {
					t.Errorf("dialled %q: dials %+v, emergency %v", dialled, dials, rec.Emergency)
					continue
				}
				if dials[0].Variables["CALLERID(pres)"] != "allowed" || dials[0].CallerID.Number == "" || dials[0].CallerID.Number == "anonymous" ||
					rec.Anonymous || rec.CallerIDPresented == "anonymous" {
					t.Errorf("dialled %q: pres %q caller %q, record anonymous %v presented %q", dialled,
						dials[0].Variables["CALLERID(pres)"], dials[0].CallerID.Number, rec.Anonymous, rec.CallerIDPresented)
				}
			}
		})
	}
}

// Click to call with the switch for one call, and a transfer to 112, from
// an extension that hides its number: both reach the line with the number.
func TestAHidingExtensionsClickToCallAndTransferTo112CarryTheNumber(t *testing.T) {
	h := newRoutingHarness(t)
	alice := h.alice
	alice.HideNumber = true
	h.dir.AddExtension(alice)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "112", Anonymous: true, Own: true, Personal: true}); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	h.a1.Answer()
	h.advance(2 * time.Second)
	dials := h.carrierA.Dials()
	if len(dials) != 1 || dials[0].Variables["CALLERID(pres)"] != "allowed" || dials[0].CallerID.Number == "" {
		t.Fatalf("click to call 112: %+v", dials)
	}
	h.a1.HangUp()
	h.settle()

	// An outside call, which Alice transfers to 112.
	h.a1.Dial("030 23125000")
	h.advance(time.Second)
	if err := h.eng.Transfer(context.Background(), "c2", "alice", "112"); err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Second)
	dials = h.carrierA.Dials()
	last := dials[len(dials)-1]
	if last.Number != "112" || last.Variables["CALLERID(pres)"] != "allowed" {
		t.Fatalf("transfer to 112: %+v", last)
	}
}

// A device at a site with its own country, from an extension that hides
// its number: no emergency decision is anonymous, and an outside number
// the person dials is hidden.
func TestAHidingExtensionsSiteEmergencyIsNeverAnonymous(t *testing.T) {
	de, _ := numbering.Get("DE")
	r := &Routing{
		Plan: de,
		Trunks: map[string]Trunk{
			"1": {ID: "1", Enabled: true, Outbound: true, MainNumber: "+493023125000", CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatNational},
			"2": {ID: "2", Enabled: true, Outbound: true, MainNumber: "+493023125900", CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatNational},
		},
		Outbound:            []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}, {ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"2"}}},
		Emergency:           EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
		DepartmentEmergency: map[string]EmergencyRoute{"d1": {TrunkID: "2"}},
	}
	vienna := Device{ID: "v1", ExtensionID: "x", Country: "AT", EmergencyDepartment: "d1"}
	u := Extension{ID: "x", Number: "201", DepartmentID: "d1", HideNumber: true}
	for _, dialled := range []string{"133", "9133", "#31#133", "*31#133", "133#", "+43133", "112"} {
		for _, anon := range []bool{false, true} {
			d, err := DecideOwn(context.Background(), NewMemoryDirectory(), r, u, vienna, dialled, anon)
			if err != nil || d.Kind != DecideEmergency || d.Anonymous {
				t.Errorf("%q switch=%v: %+v %v", dialled, anon, d, err)
			}
		}
	}
	d, _ := DecideOwn(context.Background(), NewMemoryDirectory(), r, u, vienna, "03023125123", false)
	if d.Kind != DecideOutbound || !d.Anonymous {
		t.Errorf("outside call from the site: %+v", d)
	}
}

var _ = asterisk.CauseNormal
