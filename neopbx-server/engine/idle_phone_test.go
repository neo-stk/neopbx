package engine

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// A shared phone nobody is logged in at (Device.Only) calls emergency
// numbers and the one kind of number it may: no colleague, no outside
// number, no pickup and no dial code of its home extension (#454).
func TestAnIdleSharedPhoneCallsEmergencyNumbersAlone(t *testing.T) {
	h := newRoutingHarnessWith(t, func(c *Config) { c.Pickup.Code = "*20*" })
	h.dir.AddDevice(Device{ID: "a1", ExtensionID: "alice", Only: "hotdesk"})
	for i, number := range []string{"202", "030 23125100", "*20*202", "*30", "116123"} {
		h.a1.Dial(number)
		h.settle()
		rec := h.call(fmt.Sprintf("c%d", i+1))
		if rec.Outcome != OutcomeBarred || !rec.AnsweredAt.IsZero() {
			t.Errorf("%s from an idle phone: %s", number, rec.Outcome)
		}
		if number == "116123" && rec.To.Number != "" {
			t.Errorf("the help line's number is in the journal: %q", rec.To.Number)
		}
	}
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("112 from an idle phone reached nobody")
	}
	// A call it took is not sent on either
	d, err := h.eng.Route(context.Background(), "alice", "a1", "202", false)
	if err != nil || d.Kind != DecideBarred {
		t.Errorf("a transfer to a colleague: %+v %v", d, err)
	}
}

// The phones of a disabled account call emergency numbers alone. They still ring,
// the emergency service's call back included, but send no call on.
func TestThePhonesOfADisabledAccountCallEmergencyNumbersAlone(t *testing.T) {
	h := newRoutingHarnessWith(t, func(c *Config) { c.Pickup.Code = "*20*" })
	alice, err := h.dir.Extension(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	alice.EmergencyOnly = true
	h.dir.AddExtension(alice)
	for i, number := range []string{"202", "030 23125100", "*20*202", "*30", "116123"} {
		h.a1.Dial(number)
		h.settle()
		if rec := h.call(fmt.Sprintf("c%d", i+1)); rec.Outcome != OutcomeBarred || !rec.AnsweredAt.IsZero() {
			t.Errorf("%s: %s", number, rec.Outcome)
		}
	}
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatal("112 reached nobody")
	}
	h.a1.HangUp()
	h.settle()
	dev, err := h.dir.DeviceByResource(context.Background(), "dev-a1")
	if err != nil {
		t.Fatal(err)
	}
	r, err := h.eng.routing(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for number, want := range map[string]DecisionKind{"202": DecideBarred, "112": DecideEmergency} {
		if d, err := DecideOwn(context.Background(), h.dir, r, alice, dev, number, false); err != nil || d.Kind != want {
			t.Errorf("a dry run of %s: %s %v", number, d.Kind, err)
		}
		if d, err := Decide(context.Background(), h.dir, r, alice, h.eng.asItIsNow(dev), number, false); err != nil || d.Kind != want {
			t.Errorf("a transfer to %s: %s %v", number, d.Kind, err)
		}
	}
	// A forward of the extension is the phone system's call, not the phone's
	if d, err := Decide(context.Background(), h.dir, r, alice, Device{ExtensionID: "alice"}, "202", false); err != nil || d.Kind != DecideInternal {
		t.Errorf("a forward: %s %v", d.Kind, err)
	}
	h.b1.Dial("201")
	h.settle()
	if !h.a1.Ringing() {
		t.Error("the phone does not ring")
	}
}

// A phone of a disabled account at a blocked address: both leave it emergency
// numbers alone, and the emergency service's call back still rings every phone of
// the extension, with its mark. A phone that takes it sends it on to nobody.
func TestADisabledAccountsPhoneAtABlockedAddressCallsForHelpAndIsCalledBack(t *testing.T) {
	const blocked = "192.0.2.66"
	var noted []BlockedCall
	h := callBackHarnessWith(t, func(c *Config) {
		c.FromBlocked = func(_ Device, source string) (string, bool) { return blocked, source == blocked+":5060" }
		c.BlockedCall = func(b BlockedCall) { noted = append(noted, b) }
	})
	h.r.DIDs["+493023125002"] = DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "alice"}}
	desk := h.device(h.alice, "a9", fake.Behaviour{})
	alice, err := h.dir.Extension(t.Context(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	alice.EmergencyOnly = true
	h.dir.AddExtension(alice)
	dial := func(number, from string) { h.a1.DialFrom("neopbx-devices", number, "device", from+":5060") }

	calls := 0
	for _, from := range []string{blocked, "192.0.2.10"} {
		for _, number := range []string{"202", "030 23125100"} {
			dial(number, from)
			h.settle()
			calls++
			if rec := h.call(fmt.Sprintf("c%d", calls)); rec.Outcome != OutcomeBarred || !rec.AnsweredAt.IsZero() {
				t.Errorf("%s from %s: %s", number, from, rec.Outcome)
			}
		}
	}
	dial("112", blocked)
	h.advance(time.Minute)
	if h.a1.Calls() != 1 || len(noted) != 1 || noted[0].Number != "112" {
		t.Fatalf("112 from the blocked address: %d calls, noted %v", h.a1.Calls(), noted)
	}
	h.a1.HangUp()
	h.settle()

	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	mark := "PJSIP_HEADER(add," + CallBackHeader + ")"
	if !h.a1.Ringing() || h.a1.Variables()[mark] != CallBackStays || !desk.Ringing() || desk.Variables()[mark] != CallBackRings {
		t.Fatalf("the call back: the phone that called rings %v, marked %q, the other %v, %q", h.a1.Ringing(), h.a1.Variables()[mark], desk.Ringing(), desk.Variables()[mark])
	}
	h.a1.Answer()
	h.settle()
	live, err := h.eng.Calls(t.Context())
	if err != nil || len(live) != 1 {
		t.Fatalf("live %+v, %v", live, err)
	}
	if err := h.eng.Transfer(t.Context(), live[0].ID, "alice", "202"); err == nil {
		t.Error("the phone sent the call back on to a colleague")
	}
	h.settle()
	if h.b1.Ringing() || h.a1.Calls() != 1 {
		t.Errorf("after the refused transfer: the colleague rings %v, the phone has %d calls", h.b1.Ringing(), h.a1.Calls())
	}
}
