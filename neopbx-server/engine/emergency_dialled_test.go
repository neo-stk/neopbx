package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// People on site hear of a call to 911, dialled or transferred there, and
// never of one to the crisis line 988 (#2696).
func TestACallTo911IsToldOnceAndOneTo988Never(t *testing.T) {
	us, err := numbering.Get("US")
	if err != nil {
		t.Fatal(err)
	}
	var told []EmergencyDial
	h := newHarness(t, func(c *Config) {
		c.Routing = StaticRouting{R: &Routing{Plan: us,
			Trunks:    map[string]Trunk{"1": {ID: "1", Name: "Carrier A", Enabled: true, Outbound: true}},
			Outbound:  []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
			Emergency: EmergencyRoute{TrunkID: "1", CallerID: "+12125550100"}}}
		c.EmergencyDialled = func(d EmergencyDial) { told = append(told, d) }
	})
	a1 := h.device(h.user("alice", "201", "Alice"), "a1", fake.Behaviour{})
	h.device(h.user("bob", "202", "Bob"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})

	a1.Dial("988")
	h.advance(2 * time.Second)
	if len(carrier.Dials()) != 1 || len(told) != 0 {
		t.Fatalf("988: %d calls out, told %+v", len(carrier.Dials()), told)
	}
	a1.HangUp()
	h.advance(time.Second)

	a1.Dial("9911")
	h.advance(2 * time.Second)
	if len(told) != 1 {
		t.Fatalf("911: told %+v", told)
	}
	want := EmergencyDial{CallID: "c2", Number: "911", ExtensionID: "alice", DeviceID: "a1", CallerID: "+12125550100", At: told[0].At}
	if told[0] != want || told[0].At.IsZero() {
		t.Fatalf("911: told %+v, want %+v", told, want)
	}
	a1.HangUp()
	h.advance(time.Second)

	a1.Dial("202")
	h.advance(2 * time.Second)
	if err := h.eng.Transfer(context.Background(), "c3", "alice", "911"); err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Second)
	if len(told) != 2 || told[1].CallID != "c3" || told[1].ExtensionID != "alice" {
		t.Fatalf("a transfer to 911: told %+v", told)
	}
}
