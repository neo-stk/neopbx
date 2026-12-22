package recording

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Whether a message may be recorded follows the rules for the caller and
// the department it is left in (#546): the extension of someone others may
// not record keeps their messages unrecorded, a rule's notice and
// retention apply, and another department's rule does not.
func TestTheRulesPlanAMessage(t *testing.T) {
	protect := Rule{ID: "1", Name: "Alice", Enabled: true, AppliesTo: AppliesExtension, TargetID: "1", Direction: DirectionAll,
		Mode: ModeNever, Protect: true}
	sales := Rule{ID: "2", Name: "Sales", Enabled: true, AppliesTo: AppliesDepartment, DepartmentID: "7", Direction: DirectionAll,
		Mode: ModeOnDemand, Announcement: AnnounceNoticeKey, ObjectionKey: "5", RetentionDays: 3}
	h := newHarness(t, []Rule{protect, sales})
	a := h.phone(h.ext("1", "201", "1"), "a1", fake.Behaviour{})
	b := h.phone(h.ext("2", "202", "7"), "b1", fake.Behaviour{})
	h.phone(h.ext("3", "203", "1"), "c1", fake.Behaviour{})
	plan := func(id, department string) MessagePlan {
		t.Helper()
		var p MessagePlan
		if err := h.eng.WithCall(context.Background(), id, func(c *engine.Call) error { p = h.svc.PlanMessage(c, department); return nil }); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a.Dial("203")
	h.advance(time.Second)
	if p := plan("c1", "1"); p.Refused != MessageRefused {
		t.Errorf("a protected caller: %+v", p)
	}
	a.HangUp()
	h.settle()
	b.Dial("203")
	h.advance(time.Second)
	if p := plan("c2", "1"); p.Refused != "" || p.ObjectionKey != "5" || len(p.Notice) == 0 || p.RetentionDays != 3 {
		t.Errorf("a caller of Sales: %+v", p)
	}
	b.HangUp()
	h.settle()
}
