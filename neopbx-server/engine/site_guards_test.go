package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// siteRouting is a German server with one line, for a phone at a site in
// Austria (P156a).
func siteRouting(t *testing.T) *Routing {
	return &Routing{
		Plan:      germany(t),
		Trunks:    map[string]Trunk{"1": {ID: "1", Name: "Carrier A", Enabled: true, Outbound: true, MainNumber: "+493023125000"}},
		Outbound:  []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
		Emergency: EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
	}
}

// Neither a pick-up code nor a dial code takes an emergency number of the
// phone's site: with outside lines *7 and *8, a dial code *7 that takes
// digits and the pick-up code *8, *7133 and *8144 from a phone at a site
// in Austria are emergency calls (P156a).
func TestNoCodeTakesAnEmergencyNumberOfThePhonesSite(t *testing.T) {
	ran := 0
	features := NewDialCodes(StaticDialCodes{{Code: "*7", Feature: "test.with_arg"}, {Code: "*8", Feature: FeaturePickup}})
	features.Handle("test.with_arg", true, func(c *Call, fc FeatureCall) Application { return endNow{&ran} })
	r := siteRouting(t)
	r.Outbound = append([]OutboundRule{{ID: "r7", Prefix: "*7", StripDigits: 2, TrunkIDs: []string{"1"}},
		{ID: "r8", Prefix: "*8", StripDigits: 2, TrunkIDs: []string{"1"}}}, r.Outbound...)
	h := newHarness(t, func(c *Config) {
		c.Routing = StaticRouting{R: r}
		c.DialCodes = features
	})
	alice := h.user("alice", "201", "Alice")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	h.dir.AddDevice(Device{ID: "a1", ExtensionID: "alice", Name: "a1", Country: "AT", EmergencyDepartment: "d1"})
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	for i, c := range []struct{ dialled, want string }{{"*7133", "133"}, {"*8144", "144"}} {
		a1.Dial(c.dialled)
		h.advance(2 * time.Second)
		if rec := h.call([]string{"c1", "c2"}[i]); !rec.Emergency || ran != 0 || len(carrier.Dials()) != i+1 || carrier.Dials()[i].Number != c.want {
			t.Fatalf("%s: record %+v, the code ran %d times, carrier %v", c.dialled, rec, ran, carrier.Dials())
		}
		a1.HangUp()
		h.settle()
	}
	h.assertClean()
}

// A live call is never moved to an emergency number of the phone's site:
// +43 133 from a phone at a site in Austria is refused as one.
func TestACallIsNeverMovedToAnEmergencyNumberOfThePhonesSite(t *testing.T) {
	h := newRoutingHarness(t)
	h.dir.AddDevice(Device{ID: "a1", ExtensionID: "alice", Name: "a1", Country: "AT", EmergencyDepartment: "d1"})
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	h.a1.Answer()
	h.settle()
	for _, n := range []string{"+43133", "+43144"} {
		_, err := h.eng.MoveCall(context.Background(), MoveRequest{CallID: "c1", ExtensionID: "alice", Number: n})
		var refused *MoveRefused
		if !errors.As(err, &refused) || refused.Reason != "emergency" {
			t.Fatalf("move to %s: %v", n, err)
		}
	}
	h.carrierA.HangUp()
	h.settle()
	h.assertClean()
}
