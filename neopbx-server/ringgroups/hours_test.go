package ringgroups

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// hoursOf answers the state of each schedule as a test sets it.
type hoursOf struct {
	mu sync.Mutex
	m  map[string]engine.HoursState
}

func (h *hoursOf) set(schedule string, st engine.HoursState) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.m[schedule] = st
}

func (h *hoursOf) HoursState(_ context.Context, schedule string, _ time.Time) (engine.HoursState, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.m[schedule], nil
}

// Outside its office hours a ring group sends its calls to the
// destination of the state without ringing a member: closed to the closed
// destination, a holiday without one of its own there too. While open it
// rings its members (#316).
func TestARingGroupOutsideItsOfficeHoursSendsItsCallsOn(t *testing.T) {
	h := newHarness(t, func(o *options) { o.routing = true })
	hours := &hoursOf{m: map[string]engine.HoursState{"5": engine.HoursClosed}}
	h.routing.Hours = hours
	caller, m2, _, m4 := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Support", Strategy: StrategyRingAll, RingSeconds: 10, Members: members(2),
		OfficeHours: calling.OfficeHours{ScheduleID: "5", ClosedDestination: &calling.Destination{Kind: calling.KindExtension, ID: "4"}}})
	for i, st := range []engine.HoursState{engine.HoursClosed, engine.HoursHoliday} {
		hours.set("5", st)
		caller.Dial("600")
		h.advance(time.Second)
		if m2.Ringing() || !m4.Ringing() {
			t.Fatalf("%s: the member rings %v, the closed destination %v; want only the destination", st, m2.Ringing(), m4.Ringing())
		}
		caller.HangUp()
		h.advance(time.Second)
		var kinds []string
		for _, s := range h.call("c" + string(rune('1'+i))).Segments {
			kinds = append(kinds, s.Kind+":"+s.Result)
		}
		if len(kinds) == 0 || kinds[0] != "hours:"+string(st) || slices.Contains(kinds, "ring_group_member:no_answer") {
			t.Fatalf("%s: segments %v", st, kinds)
		}
	}
	hours.set("5", engine.HoursOpen)
	caller.Dial("600")
	h.advance(time.Second)
	if !m2.Ringing() || m4.Ringing() {
		t.Fatalf("open: the member rings %v, the closed destination %v", m2.Ringing(), m4.Ringing())
	}
	caller.HangUp()
	h.advance(time.Second)
}
