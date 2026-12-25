package forwarding_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

func callForward(st *forwarding.State, name string, t *forwarding.Target) {
	if st.Forwards == nil {
		st.Forwards = map[string]forwarding.CallForward{}
	}
	st.Forwards[name] = forwarding.CallForward{Enabled: true, Target: *t}
}

// The forward for all calls goes before the exceptions and the status, for
// colleagues and outside callers; the one it goes to still reaches the person,
// and switched off the status decides again.
func TestTheForwardForAllCallsGoesBeforeExceptionsAndStatus(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		st.Status = forwarding.DND
		st.Exceptions = []forwarding.Exception{{ID: 1, Destination: *to("extension", "dave")}}
		callForward(st, forwarding.CaseAll, to("extension", "bob"))
	})
	h.c1.Dial("201")
	h.settle()
	if h.a1.Ringing() || h.d1.Ringing() || !h.b1.Ringing() {
		t.Fatalf("a colleague's call: alice %v dave %v bob %v", h.a1.Ringing(), h.d1.Ringing(), h.b1.Ringing())
	}
	h.c1.HangUp()
	h.settle()
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if h.a1.Ringing() || !h.b1.Ringing() {
		t.Fatal("an outside call does not go to bob")
	}
	h.b1.HangUp()
	h.settle()

	h.state("alice", func(st *forwarding.State) { callForward(st, forwarding.CaseAll, to("extension", "bob")) })
	h.b1.Dial("201")
	h.settle()
	if !h.a1.Ringing() {
		t.Error("bob, who takes alice's calls, does not reach her")
	}
	h.b1.HangUp()
	h.settle()
	h.state("alice", func(st *forwarding.State) {
		st.Forwards = map[string]forwarding.CallForward{forwarding.CaseAll: {Target: *to("extension", "bob")}}
	})
	h.c1.Dial("201")
	h.settle()
	if !h.a1.Ringing() || h.b1.Ringing() {
		t.Error("the forward that is off still takes the call")
	}
	h.c1.HangUp()
	h.assertClean()
}

// Two people who forward to each other end the call instead of a loop.
func TestForwardsForAllCallsToEachOtherEnd(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) { callForward(st, forwarding.CaseAll, to("extension", "bob")) })
	h.state("bob", func(st *forwarding.State) { callForward(st, forwarding.CaseAll, to("extension", "alice")) })
	h.c1.Dial("201")
	h.advance(time.Minute)
	if h.c1.Calls() != 0 {
		t.Error("the call goes on")
	}
	h.assertClean()
}

// The forwards for unanswered and busy calls take the place of the status's
// rule for that, for every caller.
func TestForwardsForNoAnswerAndBusyReplaceTheStatusRule(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.NoAnswerSeconds = 10
			p.Forward.NoAnswer.Internal, p.Forward.Busy.Internal = to("extension", "dave"), to("extension", "dave")
		})
		callForward(st, forwarding.CaseNoAnswer, to("extension", "bob"))
	})
	h.c1.Dial("201")
	h.settle()
	if !h.a1.Ringing() {
		t.Fatal("alice does not ring first")
	}
	h.advance(11 * time.Second)
	if h.a1.Ringing() || h.d1.Ringing() || !h.b1.Ringing() {
		t.Errorf("unanswered: alice %v dave %v bob %v", h.a1.Ringing(), h.d1.Ringing(), h.b1.Ringing())
	}
	h.c1.HangUp()
	h.settle()
	h.a1.SetOnline(false)
	h.c1.Dial("201")
	h.settle()
	if !h.b1.Ringing() {
		t.Error("nobody online and no rule for it: the forward for unanswered calls does not take the call")
	}
	h.c1.HangUp()
	h.settle()
	h.a1.SetOnline(true)

	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) { p.Forward.Busy.Internal = to("extension", "dave") })
		callForward(st, forwarding.CaseBusy, to("extension", "bob"))
	})
	h.a1.SetBehaviour(fake.Behaviour{Busy: true})
	h.c1.Dial("201")
	h.settle()
	if h.d1.Ringing() || !h.b1.Ringing() {
		t.Errorf("busy: dave %v bob %v", h.d1.Ringing(), h.b1.Ringing())
	}
	h.c1.HangUp()
	h.assertClean()
}

// An emergency service that calls back rings the person whatever the forward
// for all calls says.
func TestAnEmergencyCallBackRingsDespiteTheForwardForAllCalls(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) { callForward(st, forwarding.CaseAll, to("extension", "bob")) })
	h.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.advance(5 * time.Second)
	h.a1.HangUp()
	h.advance(10 * time.Minute)
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if !h.a1.Ringing() || h.b1.Ringing() {
		t.Errorf("the call-back: alice rings %v, bob %v", h.a1.Ringing(), h.b1.Ringing())
	}
}

// codeHarness adds the forwards' dial codes, saved in the harness's source.
func codeHarness(t *testing.T) (*harness, func() []forwarding.ForwardChange) {
	h := newHarness(t)
	codes := engine.NewDialCodes(engine.StaticDialCodes{{Code: "*21*", Feature: forwarding.FeatureForwardAll}, {Code: "#21", Feature: forwarding.FeatureForwardAllOff}})
	var got []forwarding.ForwardChange
	forwarding.RegisterForwardCodes(codes, nil, func(_ context.Context, ch forwarding.ForwardChange) (forwarding.ForwardInfo, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		got = append(got, ch)
		if ch.On && ch.Target.Kind == "" {
			return forwarding.ForwardInfo{}, forwarding.ErrForwardNumber
		}
		return forwarding.ForwardInfo{Enabled: ch.On, Number: ch.Target.ID}, nil
	})
	h.stop()
	<-h.done
	h.cfg.DialCodes = codes
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	return h, func() []forwarding.ForwardChange {
		h.mu.Lock()
		defer h.mu.Unlock()
		out := got
		got = nil
		return slices.Clone(out)
	}
}

// *21* and a number switches the forward on for the person whose phone dials,
// #21 off, each with its own tone. An emergency number, a help line, the own
// number and one the extension may not call are refused. The number stays out
// of the call log.
func TestForwardDialCodes(t *testing.T) {
	h, saved := codeHarness(t)
	for i, c := range []struct {
		dial, record string
		want         *forwarding.ForwardChange
		tone         string
	}{
		{"*21*202", "*21*", &forwarding.ForwardChange{ExtensionID: "alice", Case: "all", On: true, Target: *to("extension", "bob"), Code: "*21*"}, "1400"},
		{"*21*04066969123", "*21*", &forwarding.ForwardChange{ExtensionID: "alice", Case: "all", On: true, Target: *to("external_number", "+494066969123"), Code: "*21*"}, "1400"},
		{"*21*04066969123#", "*21*", &forwarding.ForwardChange{ExtensionID: "alice", Case: "all", On: true, Target: *to("external_number", "+494066969123"), Code: "*21*"}, "1400"},
		{"*21*", "*21*", &forwarding.ForwardChange{ExtensionID: "alice", Case: "all", On: true, Code: "*21*"}, "400"},
		{"#21", "#21", &forwarding.ForwardChange{ExtensionID: "alice", Case: "all", Code: "#21"}, "900"},
		{"#21#", "#21", &forwarding.ForwardChange{ExtensionID: "alice", Case: "all", Code: "#21"}, "900"},
		{"*21*112", "*21*", nil, "400"},
		{"*21*08001110111", "*21*", nil, "400"},
		{"*21*201", "*21*", nil, "400"},
		{"*21*#31#04066969123", "*21*", nil, "400"},
		{"*21*999", "*21*", nil, "400"},
	} {
		before := len(h.ast.Actions())
		h.a1.Dial(c.dial)
		// The save runs beside the engine's loop
		heard := ""
		for end := time.Now().Add(10 * time.Second); !strings.Contains(heard, "tone:") && time.Now().Before(end); time.Sleep(time.Millisecond) {
			h.settle()
			heard = strings.Join(h.ast.Actions()[before:], " ")
		}
		got := saved()
		if c.want == nil && len(got) != 0 || c.want != nil && (len(got) != 1 || got[0] != *c.want) {
			t.Errorf("%s saved %+v", c.dial, got)
		}
		if !strings.Contains(heard, "tone:"+c.tone) {
			t.Errorf("%s plays %q, want the tone %s", c.dial, heard, c.tone)
		}
		h.advance(2 * time.Second)
		rec := h.call("c" + itoa(int64(i+1)))
		if h.a1.Calls() != 0 || rec.To.Number != c.record {
			t.Errorf("%s: record %+v, %d calls left", c.dial, rec.To, h.a1.Calls())
		}
	}
	h.assertClean()
}

// A forward keeps its number while it is off, and is on again without one. The
// person's phone sets it with an audit entry; an extension of nobody that a
// guard holds back changes nothing.
func TestCallForwardsAreSaved(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		sub := f.bus.Subscribe(forwarding.EventForwardChanged)
		defer f.bus.Unsubscribe(sub)
		set := func(name string, on bool, target forwarding.Target) (forwarding.ForwardInfo, error) {
			return f.s.SetForwardByCode(f.ctx, forwarding.ForwardChange{ExtensionID: itoa(f.alice), Case: name, On: on, Target: target, Code: "*21*"})
		}
		if _, err := set("all", true, forwarding.Target{}); !errors.Is(err, forwarding.ErrForwardNumber) {
			t.Errorf("on without a number: %v", err)
		}
		if got, err := set("all", true, *to("external_number", "+494066969123")); err != nil || !got.Enabled || got.Number != "+494066969123" {
			t.Fatalf("on: %+v %v", got, err)
		}
		if st, err := f.s.State(f.ctx, itoa(f.alice)); err != nil || !st.Forwards["all"].Enabled {
			t.Errorf("the next call reads %+v %v", st.Forwards, err)
		}
		if ev := <-sub.Ch; ev.Data["extension_id"] != itoa(f.alice) || ev.Data["department_id"] != itoa(f.main) {
			t.Errorf("event %+v", ev.Data)
		}
		if got, err := set("all", false, forwarding.Target{}); err != nil || got.Enabled || got.Number != "+494066969123" {
			t.Errorf("off: %+v %v", got, err)
		}
		if got, err := set("all", true, forwarding.Target{}); err != nil || !got.Enabled {
			t.Errorf("on again: %+v %v", got, err)
		}
		if got, err := set("busy", true, *to("extension", itoa(f.bob))); err != nil || got.Number != "202" {
			t.Errorf("busy to bob: %+v %v", got, err)
		}
		if _, err := set("busy", true, *to("external_number", "+49112")); err == nil {
			t.Error("an emergency number was saved")
		}
		var n int
		if err := db.QueryRow(f.ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'extension.call_forward_changed'`).Scan(&n); err != nil || n != 4 {
			t.Errorf("%d audit entries, %v", n, err)
		}
		refused := errors.New("opens a door")
		f.s.SetForwardGuard(func(context.Context, store.Querier, int64) error { return refused })
		if _, err := set("all", true, *to("external_number", "+494066969124")); !errors.Is(err, refused) {
			t.Errorf("the guard: %v", err)
		}
		if got, _ := forwarding.GetForwarding(f.ctx, db, f.alice); got.Forwards.All.Number != "+494066969123" || !got.Forwards.All.Enabled {
			t.Errorf("after the refusal %+v", got.Forwards)
		}
		if _, err := set("busy", true, *to("extension", itoa(f.bob))); err != nil {
			t.Errorf("the guard holds back a forward to a colleague: %v", err)
		}
	})
}
