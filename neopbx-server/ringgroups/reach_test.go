package ringgroups

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// multiCompany turns multi-company mode on with the departments of the
// extensions and groups the harness has, as the store's directory lists
// them.
func (h *harness) multiCompany() {
	h.t.Helper()
	r := h.routing
	r.MultiCompany = true
	r.Departments = map[engine.Ref]string{}
	r.DepartmentKinds = map[engine.DestinationKind]bool{engine.DestinationExtension: true, KindRingGroup: true, KindPagingGroup: true}
	for id, dept := range h.depts {
		r.Departments[engine.Ref{Kind: engine.DestinationExtension, ID: id}] = dept
	}
	for id, g := range h.src.Ring {
		r.Departments[engine.Ref{Kind: KindRingGroup, ID: id}] = idText(g.DepartmentID)
	}
	for id, g := range h.src.Paging {
		r.Departments[engine.Ref{Kind: KindPagingGroup, ID: id}] = idText(g.DepartmentID)
	}
}

// Intercom with the scope "everyone" stays inside the company (#365).
func TestIntercomForEveryoneStaysInsideTheCompany(t *testing.T) {
	for _, multi := range []bool{false, true} {
		h := newHarness(t, func(o *options) { o.routing = true })
		h.src.Settings = IntercomSettings{Code: "*7", Scope: IntercomEveryone}
		caller := h.userIn("2", "1", "301", fake.Behaviour{})[0]
		target := h.user("2", "202", fake.Behaviour{})[0]
		if multi {
			h.multiCompany()
		}
		caller.Dial("*7202")
		h.advance(time.Second)
		if target.Ringing() == multi {
			t.Fatalf("multi-company %v: another company's extension rings %v", multi, target.Ringing())
		}
		if multi {
			if rec := h.call("c1"); rec.Outcome != engine.OutcomeUnknownNumber {
				t.Fatalf("outcome %s", rec.Outcome)
			}
		}
		caller.HangUp()
		h.assertClean()
	}
}

// A paging group open to everyone is open to everyone of its company, and
// pages only members of its company (#365).
func TestPagingStaysInsideTheCompany(t *testing.T) {
	h := newHarness(t, func(o *options) { o.routing = true })
	inside := h.user("1", "201", fake.Behaviour{})[0]
	outsider := h.userIn("2", "2", "301", fake.Behaviour{})[0]
	h.user("3", "203", autoAnswering)
	moved := h.userIn("2", "4", "302", autoAnswering)[0]
	h.pagingGroup(PagingGroup{ID: 5, DepartmentID: 1, Number: "650", Name: "Warehouse", Senders: SendersEveryone, Members: members(3, 4)})
	h.multiCompany()

	outsider.Dial("650")
	h.advance(time.Second)
	if h.ast.Phone("dev-3a").Calls() != 0 {
		t.Fatal("a caller of another company paged the group")
	}
	if rec := h.call("c1"); rec.Outcome != engine.OutcomeUnknownNumber {
		t.Fatalf("outsider: outcome %s", rec.Outcome)
	}

	inside.Dial("650")
	h.advance(time.Second)
	if h.ast.Phone("dev-3a").Calls() != 1 {
		t.Fatal("the member of the company was not paged")
	}
	if moved.Calls() != 0 {
		t.Fatal("a member of another company was paged")
	}
	inside.HangUp()
	h.assertClean()
}

// A ring group does not ring a member that moved to another company.
func TestRingGroupSkipsAMemberOfAnotherCompany(t *testing.T) {
	h := newHarness(t, func(o *options) { o.routing = true })
	caller := h.user("1", "201", fake.Behaviour{})[0]
	h.user("2", "202", fake.Behaviour{})
	moved := h.userIn("2", "3", "301", fake.Behaviour{})[0]
	h.ringGroup(RingGroup{ID: 7, DepartmentID: 1, Number: "600", Name: "Support", Strategy: StrategyRingAll, Members: members(2, 3)})
	h.multiCompany()
	caller.Dial("600")
	h.advance(time.Second)
	if moved.Ringing() {
		t.Fatal("a member of another company rings")
	}
	if !h.ast.Phone("dev-2a").Ringing() {
		t.Fatal("the member of the company does not ring")
	}
	caller.HangUp()
	h.advance(time.Second)
	if segs := memberSegments(h.call("c1")); !slices.Contains(segs, "3:"+engine.ForwardRefused) {
		t.Fatalf("segments %v", segs)
	}
	h.assertClean()
}

// A ring group's no-answer destination lies in its company, also for a
// call without a company of its own (#1783): one that moved to another
// company does not ring, and the call ends unanswered.
func TestARingGroupsNoAnswerDestinationStaysInItsCompany(t *testing.T) {
	h := newHarness(t, func(o *options) { o.routing = true })
	caller := h.userIn("", "1", "201", fake.Behaviour{})[0]
	m2 := h.user("2", "202", fake.Behaviour{})[0]
	m4 := h.userIn("2", "4", "204", fake.Behaviour{})[0]
	h.ringGroup(RingGroup{ID: 7, DepartmentID: 1, Number: "600", Name: "Support", Strategy: StrategyRingAll, RingSeconds: 10, Members: members(2),
		NoAnswer: &calling.Destination{Kind: calling.KindExtension, ID: "4"}})
	h.multiCompany()
	caller.Dial("600")
	h.advance(5 * time.Second)
	if !m2.Ringing() {
		t.Fatal("the member does not ring")
	}
	h.advance(6 * time.Second)
	if m4.Ringing() || m4.Calls() != 0 {
		t.Fatal("the no-answer destination of another company rings")
	}
	if rec := h.call("c1"); rec.EndedAt.IsZero() || rec.Outcome != engine.OutcomeNoAnswer {
		t.Fatalf("the call: %s, ended %v", rec.Outcome, !rec.EndedAt.IsZero())
	}
	h.assertClean()
}
