package ringgroups

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// liveMessages returns the live messages published so far.
func (h *harness) liveMessages() []*live.Message {
	var out []*live.Message
	for _, ev := range h.events(live.BusType) {
		if m, ok := ev.Payload.(*live.Message); ok {
			out = append(out, m)
		}
	}
	return out
}

// A ring group call and a page reach the console's sockets as live
// messages (#319): people with ringgroup.view in the group's department
// get who rings, who answered, and the page's state.
func TestRingGroupCallsAndPagesReachTheConsole(t *testing.T) {
	t.Run("ring group", func(t *testing.T) {
		h := newHarness(t)
		caller, _, m3, _ := fourPeople(h)
		h.ringGroup(RingGroup{ID: 7, DepartmentID: 4, Number: "600", Name: "Support", Strategy: StrategyRingAll, Members: members(2, 3)})
		caller.Dial("600")
		h.advance(time.Second)
		m3.Answer()
		h.advance(time.Second)
		var states []string
		var ringing []string
		var last *live.RingGroupCall
		for _, m := range h.liveMessages() {
			c := m.RingGroupCall
			if c == nil {
				continue
			}
			if m.Type != live.TypeRingGroupCall || m.Key() != live.TypeRingGroupCall+":c1" ||
				m.Audience.Permission != "ringgroup.view" || m.Audience.Department != 4 {
				t.Fatalf("message %s, key %s, audience %+v", m.Type, m.Key(), m.Audience)
			}
			if c.RingGroupID != "7" || c.DepartmentID != "4" || c.CallID != "c1" {
				t.Fatalf("message %+v names another group or call", c)
			}
			states = append(states, c.State)
			if c.State == "ringing" && len(c.Ringing) > 0 {
				ringing = c.Ringing
			}
			last = c
		}
		if !slices.Contains(states, "ringing") || last == nil || last.State != "answered" || last.AnsweredBy != "3" {
			t.Fatalf("states %v, last %+v", states, last)
		}
		if !slices.Equal(ringing, []string{"2", "3"}) {
			t.Errorf("ringing %v, want 2 and 3", ringing)
		}
		caller.HangUp()
		h.advance(time.Second)
	})
	t.Run("page", func(t *testing.T) {
		h := newHarness(t)
		caller := h.user("1", "201", fake.Behaviour{})[0]
		h.user("2", "202", autoAnswering)
		h.pagingGroup(PagingGroup{ID: 5, DepartmentID: 4, Number: "650", Name: "Warehouse", Members: members(2)})
		caller.Dial("650")
		h.advance(time.Second)
		caller.HangUp()
		h.advance(time.Second)
		var states []string
		for _, m := range h.liveMessages() {
			c := m.PagingCall
			if c == nil {
				continue
			}
			if c.PagingGroupID != "5" || c.DepartmentID != "4" || m.Audience.Permission != "ringgroup.view" || m.Audience.Department != 4 {
				t.Fatalf("message %+v, audience %+v", c, m.Audience)
			}
			states = append(states, c.State)
		}
		if len(states) == 0 || states[0] != "dialling" || states[len(states)-1] == "dialling" {
			t.Fatalf("page states %v", states)
		}
	})
}
