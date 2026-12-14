package callflows

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The queue check reads only a queue in the flow's reach, as publishing
// allows (#1390): in multi-company mode a queue of another company takes
// "error" and its numbers are not read, for a call to the published flow
// and for a draft called from one's own phone, which no publish checked.
// With departments of one company, a queue of another department is in
// reach, as at publishing.
func TestTheQueueCheckReadsOnlyQueuesInTheFlowsReach(t *testing.T) {
	for _, tc := range []struct {
		name       string
		companies  bool
		queueDept  string
		draft      bool
		wantAsked  bool
		wantPrefix string
	}{
		{"companies, the flow's own", true, "1", false, true, "start.next queue.available"},
		{"companies, another's", true, "2", false, false, "start.next queue.error"},
		{"companies, another's, from the draft", true, "2", true, false, "start.next queue.error"},
		{"departments, another's", false, "2", false, true, "start.next queue.available"},
		{"departments, another's, from the draft", false, "2", true, true, "start.next queue.available"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, queueFlow())
			if tc.companies {
				h.companies()
			} else {
				h.routing.Departments = map[engine.Ref]string{}
				h.routing.DepartmentKinds = map[engine.DestinationKind]bool{}
			}
			h.routing.Departments[engine.Ref{Kind: "queue", ID: "7"}] = tc.queueDept
			h.routing.DepartmentKinds["queue"] = true
			asked := false
			h.rt.QueueState = func(context.Context, string) (QueueState, error) {
				asked = true
				return QueueState{Free: 1, LoggedIn: 1}, nil
			}
			if tc.draft {
				h.rt.Drafts = func(context.Context, int64) (*Running, error) { return h.flows[1], nil }
				if _, err := h.eng.MakeCall(context.Background(), engine.CallRequest{ExtensionID: "alice", Then: h.rt.Draft(1)}); err != nil {
					t.Fatal(err)
				}
				h.settle()
				h.alice.Answer()
			} else {
				h.callIn()
			}
			h.settle()
			if asked != tc.wantAsked {
				t.Errorf("the queue's numbers were read: %v", asked)
			}
			if !strings.HasPrefix(h.ports(), tc.wantPrefix) {
				t.Errorf("ports %s, want %s", h.ports(), tc.wantPrefix)
			}
			if h.bob.Ringing() {
				h.bob.Answer()
				h.settle()
			}
			if tc.draft {
				h.alice.HangUp()
			} else if h.trunk.Calls() > 0 {
				h.trunk.HangUp()
			}
			h.advance(10 * time.Second)
			h.clean()
		})
	}
}
