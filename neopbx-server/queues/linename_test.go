package queues

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// An agent's ringing phone names the queue with the caller; the phone the
// queue sends the caller on to does not, and neither does the phone of an
// agent of another department (#2663).
func TestAnAgentsPhoneNamesTheQueue(t *testing.T) {
	for _, tc := range []struct {
		name, department, want string
	}{
		{"own department", "", "Queue q1: Ext 3001"},
		{"another department", "d9", "Ext 3001"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			ag := h.agents(2, fake.Behaviour{})
			k := h.callers(1)
			h.load(h.queue("q1", "801", Hunt, 1, func(q *Queue) {
				q.ShowName, q.DepartmentID = engine.ShowNameBefore, tc.department
				q.MaxWait, q.Timeout = 10*time.Second, engine.Ref{Kind: engine.DestinationExtension, ID: "a2"}
			}))
			k[0].Dial("801")
			h.settle()
			if got := ag[0].ShownCaller(); got.Name != tc.want || got.Number != "3001" {
				t.Errorf("the agent's phone shows %+v, want %q", got, tc.want)
			}
			h.advance(11 * time.Second)
			if !ag[1].Ringing() {
				t.Fatal("the timeout destination does not ring")
			}
			if got := ag[1].ShownCaller(); got.Name != "Ext 3001" {
				t.Errorf("after the queue: %+v", got)
			}
			k[0].HangUp()
			h.settle()
			h.assertClean()
		})
	}
}
