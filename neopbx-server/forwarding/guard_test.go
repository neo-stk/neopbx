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
