package engine

import (
	"testing"
	"time"
)

// A parked call of a caller who hid their number lists neither the word
// "anonymous" nor the name the carrier sent with it (#932 review); a
// caller who shows their number is listed as the phones show them.
func TestAParkedHiddenCallerShowsNoNumberAndNoName(t *testing.T) {
	park := func(anonymous bool) ParkedCall {
		c := &Call{shownNumber: "anonymous"}
		c.rec.Direction = DirectionInbound
		c.rec.From.Name = "Carrier Name"
		c.caller = &Leg{Trunk: "1", Role: RoleCaller, anonymous: anonymous, call: c}
		if !anonymous {
			c.shownNumber = "030 23125417"
		}
		a := &parkApp{call: c, slot: ParkSlot{ID: "1", Number: "701"}, parkedAt: time.Unix(0, 0)}
		return a.parked()
	}
	if p := park(true).Party; p.Name != "" || p.Number != "" {
		t.Errorf("a hidden caller is listed as %+v", p)
	}
	if p := park(false).Party; p.Name != "Carrier Name" || p.Number != "030 23125417" {
		t.Errorf("a caller with a number is listed as %+v", p)
	}
}
