package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// withBridge adds a bridge "b7" to the routing harness: people dial 8 and
// a number of the other server; calls from there may reach 200 to 209.
func withBridge(change ...func(*Trunk)) func(*Routing) {
	return func(r *Routing) {
		t := Trunk{ID: "b7", Name: "Berlin office", Enabled: true, Inbound: true, Outbound: true,
			Bridge: &BridgeLink{Prefix: "8", Exposed: "200-209", LocalID: "srvhere"}}
		for _, fn := range change {
			fn(&t)
		}
		r.Trunks[t.ID] = t
	}
}

func newBridgeHarness(t *testing.T, change ...func(*Trunk)) (*routingHarness, *fake.Phone) {
	h := newRoutingHarness(t, withBridge(change...))
	other := h.ast.AddPhone("trk-b7", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	return h, other
}

func TestBridgePrefixDialsTheOtherServer(t *testing.T) {
	h, other := newBridgeHarness(t)
	h.a1.Dial("8301")
	h.advance(time.Second)
	dials := other.Dials()
	// The prefix goes; the caller is the extension's own number with its
	// name, and the call carries this server's id.
	if len(dials) != 1 || dials[0].Number != "301" || dials[0].CallerID.Number != "201" || dials[0].CallerID.Name != "Alice" ||
		dials[0].Variables["PJSIP_HEADER(add,"+BridgePathHeader+")"] != "srvhere" {
		t.Fatalf("the other server got %+v", dials)
	}
	if len(h.carrierA.Dials())+len(h.carrierB.Dials()) != 0 {
		t.Fatal("a bridge number went to a provider")
	}
	if !h.a1.TalksTo(other) {
		t.Fatal("no audio across the bridge")
	}
	h.a1.HangUp()
	h.settle()
	rec := h.call("c1")
	if rec.TrunkID != "b7" || rec.Outcome != OutcomeAnswered || rec.CallerIDPresented != "201" {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func TestBridgeSendsTheNumberWithItsLeadDigits(t *testing.T) {
	h, other := newBridgeHarness(t, func(t *Trunk) { t.Bridge.SendPrepend = "0" })
	h.a1.Dial("8301")
	h.advance(time.Second)
	if d := other.Dials(); len(d) != 1 || d[0].Number != "0301" {
		t.Fatalf("the other server got %+v", d)
	}
	h.a1.HangUp()
	h.assertClean()
}

func TestBridgeTurnedOffDoesNotDial(t *testing.T) {
	h, other := newBridgeHarness(t, func(t *Trunk) { t.Outbound = false })
	h.a1.Dial("8301")
	h.advance(time.Second)
	if len(other.Dials()) != 0 {
		t.Fatal("a bridge without outbound calls was dialled")
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeNoRoute {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func TestDecideTakesTheLongestBridgePrefix(t *testing.T) {
	h := newRoutingHarness(t, withBridge(), func(r *Routing) {
		r.Trunks["b9"] = Trunk{ID: "b9", Enabled: true, Inbound: true, Outbound: true, Bridge: &BridgeLink{Prefix: "89", LocalID: "srvhere"}}
	})
	d, err := Decide(context.Background(), h.dir, h.r, h.alice, Device{ID: "a1"}, "89301", false)
	if err != nil || d.Kind != DecideOutbound || len(d.Trunks) != 1 || d.Trunks[0].TrunkID != "b9" || d.Number != "301" {
		t.Fatalf("decision %+v %v", d, err)
	}
	// An extension barred from outside calls may still call across: the
	// other side is part of the same phone system.
	barred := h.alice
	barred.OutboundCalls = OutboundInternal
	if d, _ := Decide(context.Background(), h.dir, h.r, barred, Device{ID: "a1"}, "8301", false); d.Kind != DecideOutbound || d.Trunks[0].TrunkID != "b7" {
		t.Fatalf("barred decision %+v", d)
	}
	// An internal number of this server comes first, and an emergency
	// number is never a bridge's.
	if d, _ := Decide(context.Background(), h.dir, h.r, h.alice, Device{ID: "a1"}, "202", false); d.Kind != DecideInternal {
		t.Fatalf("internal decision %+v", d)
	}
	if d, _ := Decide(context.Background(), h.dir, h.r, h.alice, Device{ID: "a1"}, "112", false); d.Kind != DecideEmergency {
		t.Fatalf("emergency decision %+v", d)
	} else {
		for _, c := range d.Trunks {
			if c.TrunkID == "b7" || c.TrunkID == "b9" {
				t.Fatalf("an emergency call would try the bridge %s", c.TrunkID)
			}
		}
	}
	h.assertClean()
}

func TestCallFromABridgeReachesAnExposedExtension(t *testing.T) {
	h, other := newBridgeHarness(t)
	other.CallIn("202", asterisk.Party{Number: "301", Name: "Carla"}, map[string]string{BridgePathHeader: "srvthere"})
	h.settle()
	if !h.b1.Ringing() {
		t.Fatal("Bob's phone does not ring")
	}
	// The caller's number has the prefix, so Bob can call back.
	if got := h.b1.ShownCaller(); got.Number != "8301" {
		t.Errorf("b1 shows %+v", got)
	}
	h.b1.Answer()
	h.settle()
	if !h.b1.TalksTo(other) {
		t.Fatal("no audio")
	}
	other.HangUp()
	h.settle()
	rec := h.call("c1")
	if rec.Direction != DirectionInbound || rec.TrunkID != "b7" || rec.From.Number != "8301" || rec.From.Name != "Carla" ||
		rec.To.ExtensionID != "bob" || rec.Outcome != OutcomeAnswered || rec.DepartmentID != "d1" {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func TestCallFromABridgeToAHiddenNumberIsRefused(t *testing.T) {
	h, other := newBridgeHarness(t, func(t *Trunk) { t.Bridge.Exposed = "202" })
	other.CallIn("201", asterisk.Party{Number: "301"}, nil)
	h.settle()
	if h.a1.Ringing() || h.a2.Ringing() {
		t.Fatal("a number the bridge does not expose rang")
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeUnknownNumber || rec.Cause != asterisk.CauseUnallocated {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

func TestCallFromABridgeOfAnotherDepartmentIsRefused(t *testing.T) {
	h, other := newBridgeHarness(t, func(t *Trunk) { t.Departments = map[string]int{"d2": 0} })
	other.CallIn("202", asterisk.Party{Number: "301"}, nil)
	h.settle()
	if h.b1.Ringing() {
		t.Fatal("a bridge limited to another department reached Bob")
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeUnknownNumber || rec.Cause != asterisk.CauseUnallocated {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()

	h, other = newBridgeHarness(t, func(t *Trunk) { t.Departments = map[string]int{"d1": 0} })
	other.CallIn("202", asterisk.Party{Number: "301"}, nil)
	h.settle()
	if !h.b1.Ringing() {
		t.Fatal("a bridge limited to Bob's department did not reach him")
	}
	other.HangUp()
	h.settle()
	h.assertClean()
}

func TestBridgeRefusesACallThatCameBack(t *testing.T) {
	h, other := newBridgeHarness(t)
	// The call left this server and returns through another one.
	other.CallIn("202", asterisk.Party{Number: "301"}, map[string]string{BridgePathHeader: "srvhere,srvthere"})
	h.settle()
	if h.b1.Ringing() {
		t.Fatal("a call that went in a circle rang")
	}
	if rec := h.call("c1"); rec.Outcome != OutcomeNoRoute || rec.Cause != causeRoutingError {
		t.Fatalf("record %+v", rec)
	}
	// Four servers already passed: too many.
	other.CallIn("202", asterisk.Party{Number: "301"}, map[string]string{BridgePathHeader: "s1,s2,s3,s4"})
	h.settle()
	if h.b1.Ringing() {
		t.Fatal("a call past too many servers rang")
	}
	h.assertClean()
}

// A call from the other server that is forwarded across the bridge again
// carries both servers' ids, so the far end can refuse it.
func TestCallPassedOnAcrossABridgeCarriesThePath(t *testing.T) {
	h := newRoutingHarness(t, withBridge(), func(r *Routing) {
		r.Trunks["b9"] = Trunk{ID: "b9", Enabled: true, Inbound: true, Outbound: true, Bridge: &BridgeLink{Prefix: "9", LocalID: "srvhere"}}
	})
	other := h.ast.AddPhone("trk-b7", asterisk.Party{}, fake.Behaviour{})
	third := h.ast.AddPhone("trk-b9", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	other.CallIn("202", asterisk.Party{Number: "301"}, map[string]string{BridgePathHeader: "srvthere"})
	h.settle()
	h.b1.Answer()
	h.settle()
	if err := h.eng.Transfer(context.Background(), "c1", "bob", "9401"); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	d := third.Dials()
	if len(d) != 1 || d[0].Variables["PJSIP_HEADER(add,"+BridgePathHeader+")"] != "srvthere,srvhere" {
		t.Fatalf("the third server got %+v", d)
	}
	other.HangUp()
	h.settle()
	h.assertClean()
}

func TestBridgeCallLimitRefusesAsBusy(t *testing.T) {
	h, other := newBridgeHarness(t, func(t *Trunk) { t.CallLimit = 1 })
	other.CallIn("202", asterisk.Party{Number: "301"}, nil)
	h.settle()
	other.CallIn("201", asterisk.Party{Number: "302"}, nil)
	h.settle()
	if h.a1.Ringing() {
		t.Fatal("a second call over a bridge with a limit of one rang")
	}
	if rec := h.call("c2"); rec.Outcome != OutcomeBusy {
		t.Fatalf("record %+v", rec)
	}
	other.HangUp()
	h.settle()
	h.assertClean()
}

// A bridge limited to a department reaches every number of that
// department, its ring groups, queues and menus too, not only its
// extensions; a number of another department stays refused (#472).
func TestABridgeOfADepartmentReachesItsOtherNumbers(t *testing.T) {
	h, other := newBridgeHarness(t, func(t *Trunk) { t.Departments = map[string]int{"d1": 0} })
	const group = DestinationKind("ring_group")
	h.r.Departments = map[Ref]string{{Kind: group, ID: "5"}: "d1", {Kind: group, ID: "6"}: "d2"}
	h.stopEngine()
	h.cfg.Directory = extraNumbers{Directory: h.cfg.Directory, resolve: func(number string) (Ref, bool) {
		switch number {
		case "205":
			return Ref{Kind: group, ID: "5"}, true
		case "206":
			return Ref{Kind: group, ID: "6"}, true
		}
		return Ref{}, false
	}}
	dests := NewDestinations(30 * time.Second)
	dests.Register(group, ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		return NewRingExtension(h.bob, 30*time.Second), nil
	}))
	h.cfg.Destinations = dests
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()

	other.CallIn("206", asterisk.Party{Number: "301"}, nil)
	h.settle()
	if h.b1.Ringing() {
		t.Fatal("a bridge limited to d1 reached a ring group of d2")
	}
	other.HangUp()
	h.settle()
	other.CallIn("205", asterisk.Party{Number: "301"}, nil)
	h.settle()
	if !h.b1.Ringing() {
		t.Fatalf("a bridge limited to d1 did not reach d1's ring group: %v", h.ast.Leftovers())
	}
	other.HangUp()
	h.settle()
	h.assertClean()
}
