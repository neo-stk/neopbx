package callflows

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A caller who came in over a bridge limited to department 1 and types a
// number in a flow is sent on only to what the bridge reaches: an
// extension of department 2 does not ring, one of department 1 does. That
// holds also for a call taken over after a restart, whose bridge is then
// known by its caller's trunk. A caller who came in otherwise, and a
// number the admin wrote into the transfer, are not limited (#2559).
func TestABridgeCallerTransfersInAFlowOnlyToWhatTheBridgeReaches(t *testing.T) {
	typed := newFlow().variable("pin", "string", "").node("start", TypeStart, StartConfig{}).
		node("pin", TypeInput, InputConfig{Prompts: prompt("flow.enter_digits"), Variable: "pin", MinDigits: 3, MaxDigits: 3,
			TimeoutSeconds: 5, DigitTimeoutSeconds: 3}).
		node("go", TypeTransfer, TransferConfig{Target: "number", Number: "{{pin}}"}).
		node("none", TypeDisconnect, bye()).
		edge("start", "next", "pin").edge("pin", "valid", "go").edge("pin", "invalid", "none").edge("pin", "timeout", "none")
	fixed := newFlow().node("start", TypeStart, StartConfig{}).
		node("go", TypeTransfer, TransferConfig{Target: "number", Number: "203"}).edge("start", "next", "go")
	h := newHarness(t, typed.Document, fixed.Document)
	h.dir.AddExtension(engine.Extension{ID: "carol", Number: "203", Name: "Carol", DepartmentID: "2"})
	h.dir.AddDevice(engine.Device{ID: "k1", ExtensionID: "carol"})
	carol := h.ast.AddPhone("dev-k1", asterisk.Party{Name: "Carol", Number: "203"}, fake.Behaviour{})
	h.routing.Departments = map[engine.Ref]string{{Kind: Kind, ID: "1"}: "1", {Kind: Kind, ID: "2"}: "1"}
	h.routing.Trunks["b7"] = engine.Trunk{ID: "b7", Name: "Berlin office", Enabled: true, Inbound: true, Outbound: true,
		Departments: map[string]int{"1": 0}, Bridge: &engine.BridgeLink{Prefix: "8", LocalID: "srvhere"}}
	bridge := h.ast.AddPhone("trk-b7", asterisk.Party{}, fake.Behaviour{})

	// type calls the typing flow from a phone and types the number; with
	// restart the server restarts while the flow asks for it.
	type_ := func(from *fake.Phone, number string, restart bool) {
		t.Helper()
		if from == bridge {
			bridge.CallIn("700", asterisk.Party{Number: "301"}, nil)
		} else {
			from.Dial("700")
		}
		h.settle()
		h.advance(time.Second)
		if restart {
			h.restart()
			h.advance(time.Second)
		}
		from.SendDTMF(number)
		h.settle()
	}
	end := func(from *fake.Phone) {
		t.Helper()
		from.HangUp()
		h.advance(5 * time.Second)
		h.clean()
	}
	for _, restart := range []bool{false, true} {
		type_(bridge, "203", restart)
		if carol.Ringing() {
			t.Fatalf("restart %v: a caller over a bridge limited to department 1 reached 203 of department 2", restart)
		}
		end(bridge)
		type_(bridge, "201", restart)
		if !h.alice.Ringing() {
			t.Fatalf("restart %v: a caller over the bridge did not reach 201 of its department: %v", restart, h.ast.Leftovers())
		}
		end(bridge)
	}
	type_(h.bob, "203", false)
	if !carol.Ringing() {
		t.Fatal("an internal caller did not reach 203 through the flow")
	}
	end(h.bob)
	bridge.CallIn("701", asterisk.Party{Number: "301"}, nil)
	h.settle()
	if !carol.Ringing() {
		t.Fatal("the number the admin wrote into the transfer did not ring for a caller over the bridge")
	}
	end(bridge)
}
