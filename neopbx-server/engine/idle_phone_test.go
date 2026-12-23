package engine

import (
	"context"
	"fmt"
	"testing"
	"time"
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
