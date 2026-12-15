package queues

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// In multi-company mode a queue offers its calls only to agents of its
// own company: an agent who moved to another company is not rung.
func TestAQueueOffersNoCallToAnAgentOfAnotherCompany(t *testing.T) {
	r := &engine.Routing{MultiCompany: true,
		Departments: map[engine.Ref]string{
			{Kind: Kind, ID: "q1"}:                        "d1",
			{Kind: engine.DestinationExtension, ID: "a1"}: "d1",
			{Kind: engine.DestinationExtension, ID: "a2"}: "d2",
			{Kind: engine.DestinationExtension, ID: "k1"}: "d1",
		},
		DepartmentKinds: map[engine.DestinationKind]bool{Kind: true, engine.DestinationExtension: true}}
	h := newHarness(t, func(c *engine.Config) { c.Routing = engine.StaticRouting{R: r} })
	h.agents(2, fake.Behaviour{})
	k := h.callers(1)
	h.dir.AddExtension(engine.Extension{ID: "k1", Number: "3001", Name: "Ext 3001", DepartmentID: "d1"})
	h.load(h.queue("q1", "801", RingAll, 2))
	k[0].Dial("801")
	h.advance(time.Second)
	if got := h.ringing(); !slices.Equal(got, []string{"a1"}) {
		t.Fatalf("ringing %v, want only a1", got)
	}
	k[0].HangUp()
	h.assertClean()
}

// A queue sends a caller on only within its own company, also a call
// without a company of its own (one a call flow handed over, or one from
// an extension of no department): after the maximum wait, or with no
// agent logged in, a destination in another company is not reached and
// the call ends.
func TestAQueueSendsACallOnOnlyWithinItsCompany(t *testing.T) {
	for _, why := range []string{"timeout", "no agents"} {
		for _, where := range []string{"own company", "another company"} {
			t.Run(why+"/"+where, func(t *testing.T) {
				dept := "d1"
				if where == "another company" {
					dept = "d2"
				}
				r := &engine.Routing{MultiCompany: true,
					Departments: map[engine.Ref]string{
						{Kind: Kind, ID: "q1"}:                        "d1",
						{Kind: engine.DestinationExtension, ID: "a1"}: "d1",
						{Kind: engine.DestinationExtension, ID: "op"}: dept,
					},
					DepartmentKinds: map[engine.DestinationKind]bool{Kind: true, engine.DestinationExtension: true}}
				h := newHarness(t, func(c *engine.Config) { c.Routing = engine.StaticRouting{R: r} })
				h.agents(1, fake.Behaviour{})
				op := h.ext("op", "290", fake.Behaviour{})
				k := h.callers(1)
				op1 := engine.Ref{Kind: engine.DestinationExtension, ID: "op"}
				h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
					q.DepartmentID = "d1"
					if why == "timeout" {
						q.MaxWait, q.Timeout = 10*time.Second, op1
					} else {
						q.Agents[0].LoggedIn, q.NoAgents = false, op1
					}
				}))
				k[0].Dial("801")
				h.advance(11 * time.Second)
				if op.Ringing() != (where == "own company") {
					t.Fatalf("the destination in the %s rings: %v", where, op.Ringing())
				}
				if where == "another company" {
					h.advance(30 * time.Second)
					if k[0].Calls() != 0 {
						t.Fatal("the caller still has the call")
					}
				}
				k[0].HangUp()
				h.advance(time.Second)
				h.assertClean()
			})
		}
	}
}
