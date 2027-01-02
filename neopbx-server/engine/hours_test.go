package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
)

// fixedHours answers a state per schedule; an unknown schedule fails.
type fixedHours map[string]HoursState

func (f fixedHours) HoursState(_ context.Context, schedule string, _ time.Time) (HoursState, error) {
	s, ok := f[schedule]
	if !ok {
		return "", errors.New("no such schedule")
	}
	return s, nil
}

// hoursHarness has the DID +493023125001 for Alice, with office hours
// "s1" that send the call to Bob when closed.
func hoursHarness(t *testing.T, state HoursState, change ...func(*Routing)) *routingHarness {
	t.Helper()
	return newRoutingHarness(t, append([]func(*Routing){func(r *Routing) {
		r.Hours = fixedHours{"s1": state}
		d := r.DIDs["+493023125001"]
		d.Hours = Hours{Schedule: "s1", Closed: Ref{Kind: DestinationExtension, ID: "bob"}}
		r.DIDs["+493023125001"] = d
	}}, change...)...)
}

func (h *routingHarness) callDID() {
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
}

func TestOutsideOfficeHoursADIDSendsTheCallToItsClosedDestination(t *testing.T) {
	h := hoursHarness(t, HoursClosed)
	h.callDID()
	if h.a1.Ringing() || !h.b1.Ringing() {
		t.Fatalf("ringing: alice %v bob %v", h.a1.Ringing(), h.b1.Ringing())
	}
	h.b1.Answer()
	h.settle()
	h.b1.HangUp()
	h.settle()
	rec := h.call("c1")
	if len(rec.Segments) == 0 || rec.Segments[0].Kind != SegmentHours || rec.Segments[0].Result != "closed" ||
		rec.Segments[0].Target != (Ref{Kind: DestinationSchedule, ID: "s1"}) {
		t.Fatalf("segments %+v", rec.Segments)
	}
	h.assertClean()
}

func TestDuringOfficeHoursADIDRingsItsDestination(t *testing.T) {
	h := hoursHarness(t, HoursOpen)
	h.callDID()
	if !h.a1.Ringing() || h.b1.Ringing() {
		t.Fatalf("ringing: alice %v bob %v", h.a1.Ringing(), h.b1.Ringing())
	}
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.Segments[0].Result != "open" {
		t.Fatalf("segments %+v", rec.Segments)
	}
}

func TestABreakAndAHolidayTakeTheirOwnDestinationOrTheClosedOne(t *testing.T) {
	carol := Extension{ID: "carol", Number: "203", Name: "Carol", DepartmentID: "d1"}
	for _, tc := range []struct {
		state   HoursState
		holiday bool
		rings   string
	}{
		{HoursBreak, false, "bob"},
		{HoursHoliday, false, "bob"},
		{HoursHoliday, true, "carol"},
	} {
		t.Run(string(tc.state), func(t *testing.T) {
			h := hoursHarness(t, tc.state, func(r *Routing) {
				if tc.holiday {
					d := r.DIDs["+493023125001"]
					d.Hours.Holiday = Ref{Kind: DestinationExtension, ID: "carol"}
					r.DIDs["+493023125001"] = d
				}
			})
			h.dir.AddExtension(carol)
			c1 := h.device(carol, "c1", fake.Behaviour{})
			h.callDID()
			got := map[string]bool{"bob": h.b1.Ringing(), "carol": c1.Ringing(), "alice": h.a1.Ringing()}
			for who, ringing := range got {
				if ringing != (who == tc.rings) {
					t.Errorf("%s with holiday destination %v: %s ringing %v", tc.state, tc.holiday, who, ringing)
				}
			}
			h.carrierA.HangUp()
			h.settle()
		})
	}
}

func TestAnInboundRuleWithOfficeHoursAppliesOnlyWhileTheyAreOpenUnlessItHasAClosedDestination(t *testing.T) {
	carol := Extension{ID: "carol", Number: "203", Name: "Carol", DepartmentID: "d1"}
	for _, tc := range []struct {
		name   string
		state  HoursState
		closed Ref
		rings  string
	}{
		{"open", HoursOpen, Ref{}, "bob"},
		{"closed without a closed destination", HoursClosed, Ref{}, "alice"},
		{"closed with a closed destination", HoursClosed, Ref{Kind: DestinationExtension, ID: "carol"}, "carol"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRoutingHarness(t, func(r *Routing) {
				r.Hours = fixedHours{"s1": tc.state}
				r.Inbound = []InboundRule{{ID: "r1", DID: "+493023125001", Pattern: "*",
					Hours: Hours{Schedule: "s1", Closed: tc.closed}, Destination: Ref{Kind: DestinationExtension, ID: "bob"}}}
			})
			h.dir.AddExtension(carol)
			c1 := h.device(carol, "c1", fake.Behaviour{})
			h.callDID()
			got := map[string]bool{"bob": h.b1.Ringing(), "carol": c1.Ringing(), "alice": h.a1.Ringing()}
			for who, ringing := range got {
				if ringing != (who == tc.rings) {
					t.Errorf("%s ringing %v", who, ringing)
				}
			}
			h.carrierA.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

func TestOfficeHoursThatDoNotReadCountAsOpen(t *testing.T) {
	h := hoursHarness(t, HoursClosed, func(r *Routing) { r.Hours = fixedHours{} })
	h.callDID()
	if !h.a1.Ringing() || h.b1.Ringing() {
		t.Fatalf("ringing: alice %v bob %v", h.a1.Ringing(), h.b1.Ringing())
	}
	h.carrierA.HangUp()
	h.settle()
}
