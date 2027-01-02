package forwarding_test

import (
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

// guard is a call guard that limits calls at once, refuses numbers whose
// minutes are spent and names whom it was asked for.
type guard struct {
	mu       sync.Mutex
	maxCalls int
	spent    map[string]bool
	max      time.Duration
	asked    []string
}

func (g *guard) CountryAllowed(engine.Extension, string) bool { return true }

func (g *guard) Admit(u engine.Extension, e164 string, live []engine.LiveOutside) string {
	g.mu.Lock()
	g.asked = append(g.asked, u.ID)
	g.mu.Unlock()
	if g.maxCalls > 0 && len(live) >= g.maxCalls {
		return engine.GuardTooManyCalls
	}
	if g.spent[e164] {
		return engine.GuardDailyMinutes
	}
	return ""
}

func (g *guard) MaxDuration(engine.Extension) time.Duration { return g.max }

func (g *guard) OutsideEnded(string, string, engine.LiveOutside) {}

func (g *guard) MaxInternalDuration(engine.Extension) time.Duration { return 0 }

func (g *guard) who() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.asked...)
}

func forwardOutside(h *harness, target string) {
	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.RingDevices = false
			p.Forward.NoAnswer.Internal = to(forwarding.KindExternal, target)
			p.Forward.NoAnswer.External = to(forwarding.KindExternal, target)
		})
	})
}

// Calls forwarded to an outside number count as Alice's outside calls:
// the second one at once is refused, both are journalled for her, and an
// answered one ends at the longest duration (#461).
func TestAForwardToAnOutsideNumberMeetsTheCallLimits(t *testing.T) {
	g := &guard{maxCalls: 1, max: time.Minute}
	h := newHarness(t, func(r *engine.Routing) { r.Guard = g })
	forwardOutside(h, outsideNum)
	h.carrier.SetNumber(outsideNum, fake.Behaviour{AnswerAfter: time.Second})
	// From outside on Alice's DID, twice at once.
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969201"}, nil)
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969202"}, nil)
	h.settle()
	if d := h.carrier.Dials(); len(d) != 1 || d[0].Number != outsideNum {
		t.Fatalf("dials %+v, want one forward out", d)
	}
	if rec := h.call("c2"); rec.Outcome != engine.OutcomeLimited {
		t.Fatalf("the second forward at once: %+v", rec)
	}
	if rec := h.call("c1"); rec.OutsideFor != "alice" || rec.OutsideNumber != outsideNum {
		t.Fatalf("the forward is not Alice's outside call: %q %q", rec.OutsideFor, rec.OutsideNumber)
	}
	h.advance(time.Second)
	if rec := h.call("c1"); rec.AnsweredAt.IsZero() {
		t.Fatal("the forward was not answered")
	}
	h.advance(61 * time.Second)
	rec := h.call("c1")
	if rec.EndedAt.IsZero() || rec.Segments[len(rec.Segments)-1].Result != engine.SegmentMaxDuration {
		t.Fatalf("the forwarded call outlived its longest duration: %+v", rec.Segments)
	}
	h.assertClean()
}

// A number whose minutes are spent stays closed to a forward.
func TestAForwardMeetsTheDailyMinutes(t *testing.T) {
	g := &guard{spent: map[string]bool{outsideNum: true}}
	h := newHarness(t, func(r *engine.Routing) { r.Guard = g })
	forwardOutside(h, outsideNum)
	h.c1.Dial("201")
	h.settle()
	if d := h.carrier.Dials(); len(d) != 0 {
		t.Fatalf("a forward went out: %+v", d)
	}
	if rec := h.call("c1"); rec.Outcome != engine.OutcomeLimited {
		t.Fatalf("outcome %s", rec.Outcome)
	}
	h.assertClean()
}

// "My mobile" rings only within the limits; the desk phones ring anyway.
func TestTheMobileMeetsTheCallLimits(t *testing.T) {
	g := &guard{spent: map[string]bool{mobileAlice: true}}
	h := newHarness(t, func(r *engine.Routing) { r.Guard = g })
	h.state("alice", func(st *forwarding.State) {
		st.MobileNumber = mobileAlice
		profile(st, forwarding.Available, func(p *forwarding.Profile) { p.RingMobile = true })
	})
	h.c1.Dial("201")
	h.advance(time.Second)
	if !h.a1.Ringing() || len(h.carrier.Dials()) != 0 {
		t.Fatalf("a1 %v, dials %v", h.a1.Ringing(), h.carrier.Dials())
	}
	h.c1.HangUp()
	h.assertClean()
}

// When a desk phone answers while "my mobile" rang too, the call is no
// outside call: it does not count against the limits and does not end at
// the longest duration of an outside call.
func TestADeskPhoneAnswerIsNoOutsideCallWhenTheMobileRangToo(t *testing.T) {
	g := &guard{maxCalls: 1, max: time.Minute}
	h := newHarness(t, func(r *engine.Routing) { r.Guard = g })
	h.state("alice", func(st *forwarding.State) {
		st.MobileNumber = mobileAlice
		profile(st, forwarding.Available, func(p *forwarding.Profile) { p.RingMobile = true })
	})
	h.c1.Dial("201")
	h.advance(time.Second)
	if d := h.carrier.Dials(); len(d) != 1 || d[0].Number != mobileAlice {
		t.Fatalf("dials %+v, want the mobile", d)
	}
	h.a1.Answer()
	h.advance(2 * time.Minute)
	rec := h.call("c1")
	if !rec.EndedAt.IsZero() {
		t.Fatalf("the desk phone's call ended at the outside call's longest duration: %+v", rec.Segments)
	}
	if rec.OutsideFor != "" || rec.OutsideNumber != "" {
		t.Fatalf("the desk phone's call counts as an outside call: %q %q", rec.OutsideFor, rec.OutsideNumber)
	}
	h.c1.HangUp()
	h.assertClean()
}

// A DID that points straight at an outside number counts for its
// department.
func TestADIDToAnOutsideNumberCountsForItsDepartment(t *testing.T) {
	g := &guard{maxCalls: 1}
	h := newHarness(t, func(r *engine.Routing) {
		r.Guard = g
		d := r.DIDs["+493023125001"]
		d.Destination = engine.Ref{Kind: forwarding.KindExternal, ID: outsideNum}
		r.DIDs[d.Number] = d
	})
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969201"}, nil)
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969202"}, nil)
	h.settle()
	if d := h.carrier.Dials(); len(d) != 1 {
		t.Fatalf("dials %+v, want one", d)
	}
	if rec := h.call("c1"); rec.OutsideFor != engine.DepartmentPrefix+"d1" {
		t.Fatalf("counts for %q", rec.OutsideFor)
	}
	if rec := h.call("c2"); rec.Outcome != engine.OutcomeLimited {
		t.Fatalf("the second call at once: %+v", rec)
	}
	if who := g.who(); len(who) == 0 || who[0] != engine.DepartmentPrefix+"d1" {
		t.Fatalf("the guard was asked for %v", who)
	}
	h.carrier.HangUp()
	h.assertClean()
}

// Calls without a department that go on to an outside number, such as one from
// a line's default destination, count together: a second one at once is
// refused, and an answered one ends at the longest duration.
func TestCallsWithoutADepartmentMeetTheCallLimitsTogether(t *testing.T) {
	g := &guard{maxCalls: 1, max: time.Minute}
	h := newHarness(t, func(r *engine.Routing) {
		r.Guard = g
		d := r.DIDs["+493023125001"]
		d.DepartmentID, d.Destination = "", engine.Ref{Kind: forwarding.KindExternal, ID: outsideNum}
		r.DIDs[d.Number] = d
	})
	h.carrier.SetNumber(outsideNum, fake.Behaviour{AnswerAfter: time.Second})
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969201"}, nil)
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969202"}, nil)
	h.settle()
	if d := h.carrier.Dials(); len(d) != 1 {
		t.Fatalf("dials %+v, want one", d)
	}
	if rec := h.call("c1"); rec.OutsideFor != engine.OutsideNobody || rec.OutsideNumber != outsideNum {
		t.Fatalf("counts for %q %q", rec.OutsideFor, rec.OutsideNumber)
	}
	if rec := h.call("c2"); rec.Outcome != engine.OutcomeLimited {
		t.Fatalf("the second call at once: %+v", rec)
	}
	h.advance(62 * time.Second)
	if rec := h.call("c1"); rec.EndedAt.IsZero() || rec.Segments[len(rec.Segments)-1].Result != engine.SegmentMaxDuration {
		t.Fatalf("the call outlived its longest duration: %+v", rec.Segments)
	}
	h.assertClean()
}

// While the emergency service may be calling back, a call without a
// department that goes on to an outside number meets no limit: to a DID of no
// department, and to a number of the line that is no DID, which the emergency
// call showed as its department's own. A call that comes in after the window
// meets the limit.
func TestACallBackOfTheEmergencyServiceWithoutADepartmentMeetsNoLimit(t *testing.T) {
	out := engine.Ref{Kind: forwarding.KindExternal, ID: outsideNum}
	for name, tc := range map[string]struct {
		number string
		change func(r *engine.Routing)
	}{
		"a DID of no department": {"03023125001", func(r *engine.Routing) {
			d := r.DIDs["+493023125001"]
			d.DepartmentID, d.Destination = "", out
			r.DIDs[d.Number] = d
		}},
		"a number that is no DID": {"03023125002", func(r *engine.Routing) {
			tr := r.Trunks["1"]
			tr.Numbers, tr.Default = append(tr.Numbers, "+493023125002"), out
			r.Trunks["1"] = tr
			r.DepartmentEmergency = map[string]engine.EmergencyRoute{"d1": {TrunkID: "1", CallerID: "+493023125002"}}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			g := &guard{maxCalls: 1, max: 2 * time.Hour}
			h := newHarness(t, func(r *engine.Routing) { r.Guard = g; tc.change(r) })
			h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
			h.carrier.SetNumber(outsideNum, fake.Behaviour{AnswerAfter: time.Second})
			h.c1.Dial("112")
			h.advance(2 * time.Second)
			if rec := h.call("c1"); !rec.Emergency {
				t.Fatalf("112 is no emergency call: %+v", rec)
			}
			h.c1.HangUp()
			h.settle()
			h.carrier.CallIn(tc.number, asterisk.Party{Number: "04066969201"}, nil)
			h.carrier.CallIn(tc.number, asterisk.Party{Number: "03011200"}, nil)
			h.advance(3 * time.Hour)
			for _, id := range []string{"c2", "c3"} {
				if rec := h.call(id); rec.OutsideFor != "" || rec.AnsweredAt.IsZero() || !rec.EndedAt.IsZero() {
					t.Errorf("%s: for %q, outcome %s, ended %v", id, rec.OutsideFor, rec.Outcome, rec.EndedAt)
				}
			}
			h.carrier.CallIn(tc.number, asterisk.Party{Number: "04066969203"}, nil)
			h.advance(5 * time.Second)
			if rec := h.call("c4"); rec.OutsideFor != engine.OutsideNobody {
				t.Errorf("a call after the window counts for %q", rec.OutsideFor)
			}
			h.carrier.HangUp()
			h.settle()
		})
	}
}

// waits keeps a caller for two hours, as a queue may, then sends them on.
type waits struct{ to engine.Ref }

func (waits) Name() string                                    { return "waits" }
func (waits) Enter(c *engine.Call)                            { _ = c.AnswerAsService(); c.After("on", 2*time.Hour) }
func (waits) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (w waits) Timer(c *engine.Call, _ string)                { c.SendTo(w.to) }
func (waits) Leave(*engine.Call)                              {}

// When the call came in decides: one that came in within the window meets no
// limit when it goes outside after it.
func TestACallBackThatWaitsPastTheWindowMeetsNoLimit(t *testing.T) {
	g := &guard{maxCalls: 1, max: time.Minute}
	h := newHarness(t, func(r *engine.Routing) {
		r.Guard = g
		tr := r.Trunks["1"]
		tr.Numbers, tr.Default = append(tr.Numbers, "+493023125002"), engine.Ref{Kind: "waits"}
		r.Trunks["1"] = tr
		r.DepartmentEmergency = map[string]engine.EmergencyRoute{"d1": {TrunkID: "1", CallerID: "+493023125002"}}
	})
	h.cfg.Destinations.Register("waits", engine.ResolverFunc(func(*engine.Call, engine.Ref) (engine.Application, error) {
		return waits{engine.Ref{Kind: forwarding.KindExternal, ID: outsideNum}}, nil
	}))
	h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.carrier.SetNumber(outsideNum, fake.Behaviour{AnswerAfter: time.Second})
	h.c1.Dial("112")
	h.advance(2 * time.Second)
	h.c1.HangUp()
	h.settle()
	h.carrier.CallIn("03023125002", asterisk.Party{Number: "03011200"}, nil)
	h.advance(2*time.Hour + 5*time.Minute)
	if rec := h.call("c2"); len(h.carrier.Dials()) != 2 || rec.OutsideFor != "" || !rec.EndedAt.IsZero() {
		t.Errorf("dials %v, counts for %q, ended %v with %s", h.carrier.Dials(), rec.OutsideFor, rec.EndedAt, rec.Outcome)
	}
	h.carrier.HangUp()
	h.settle()
}
