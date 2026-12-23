package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

func emergencyDevices(t *testing.T, h *routingHarness) map[string]EmergencyDevice {
	t.Helper()
	out, err := h.eng.EmergencyDevices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A device taken away during its emergency call stays for the call and for
// the hour the emergency service may call back in: the call back rings it,
// it can call an emergency number again, and nothing else (#2840).
func TestADeviceTakenAwayDuringItsEmergencyCallIsStillCalledBack(t *testing.T) {
	h := callBackHarness(t)
	h.r.DIDs["+493023125002"] = DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "alice"}}
	if got := emergencyDevices(t, h); len(got) != 0 {
		t.Fatalf("before any emergency call: %+v", got)
	}
	h.a1.Dial("112")
	h.advance(time.Minute)
	h.dir.RemoveDevice("a1")
	if got := emergencyDevices(t, h); !got["a1"].OnCall {
		t.Fatalf("during the call: %+v", got)
	}
	if h.a1.Calls() != 1 {
		t.Fatal("the emergency call ended with its device")
	}
	h.a1.HangUp()
	h.advance(10 * time.Minute)
	if got, ok := emergencyDevices(t, h)["a1"]; !ok || got.OnCall {
		t.Fatalf("after the call: %+v, %v", got, ok)
	}

	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if !h.a1.Ringing() {
		t.Fatal("the call back does not ring the phone that called")
	}
	h.a1.Answer()
	h.advance(55 * time.Minute)
	if got := emergencyDevices(t, h); !got["a1"].OnCall || h.a1.Calls() != 1 {
		t.Fatalf("on the call back, past the hour: %+v, %d calls", got, h.a1.Calls())
	}
	h.a1.HangUp()
	h.settle()
	if got := emergencyDevices(t, h); len(got) != 0 {
		t.Fatalf("an hour after the emergency call: %+v", got)
	}
}

func TestADeviceKeptForACallBackCallsNothingButEmergencyNumbers(t *testing.T) {
	h := callBackHarness(t)
	emergencyCall(t, h)
	h.dir.RemoveDevice("a1")
	h.a1.Dial("202")
	h.settle()
	if h.b1.Ringing() {
		t.Fatal("a device that was taken away calls a colleague")
	}
	h.a1.HangUp()
	h.advance(time.Minute)
	h.carrierB.SetNumber("112", fake.Behaviour{})
	h.a1.Dial("112")
	h.advance(5 * time.Second)
	if h.a1.Calls() != 1 {
		t.Fatal("it cannot call 112 again")
	}
	h.a1.HangUp()
	h.settle()
	// An ordinary outside call an hour later does not ring it any more
	h.advance(emergencyCallBackWindow + time.Second)
	h.a1.Dial("112")
	h.settle()
	if h.a1.Calls() != 0 {
		t.Error("it still calls after the hour")
	}
}

// Another person's phone is not rung for the call back only because the
// emergency call came from it: it is still in the directory (a hot desk).
func TestOnlyADeviceThatWasTakenAwayJoinsTheCallBack(t *testing.T) {
	h := callBackHarness(t)
	h.r.DIDs["+493023125002"] = DID{Number: "+493023125002", TrunkID: "1", DepartmentID: "d1", Destination: Ref{Kind: DestinationExtension, ID: "alice"}}
	emergencyCall(t, h)
	h.dir.AddDevice(Device{ID: "a1", ExtensionID: "bob"})
	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	if h.a1.Ringing() {
		t.Error("the call back rings a phone that is Bob's now")
	}
}
