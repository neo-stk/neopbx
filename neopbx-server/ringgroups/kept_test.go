package ringgroups

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// A group rings a member whose app is not back from the server's restart as soon
// as it is, and goes on hunting no earlier than the member's ring time (#3247).
func TestAGroupWaitsForAMembersAppAfterTheRestart(t *testing.T) {
	h := newHarness(t)
	caller, m2, m3, _ := fourPeople(h)
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "Hunt", Strategy: StrategyPrioritisedHunt, RingSeconds: 10, Members: members(2, 3)})
	m2.SetOnline(false)
	h.ast.Tell(asterisk.ContactStatusChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: "dev-2a"},
		Contact: asterisk.Contact{URI: "sip:dev-2a@203.0.113.10:5060", Status: asterisk.ContactUnreachable}})
	h.settle()
	if err := h.eng.KeepDevices(context.Background(), map[string]time.Duration{"2a": 20 * time.Second}); err != nil {
		t.Fatal(err)
	}
	caller.Dial("600")
	h.advance(2 * time.Second)
	if m3.Ringing() {
		t.Fatal("the group left out the member whose app is not back")
	}
	h.eng.DeviceBack("2a")
	h.eng.DeviceChecked("2a")
	m2.SetOnline(true)
	h.settle()
	if !m2.Ringing() {
		t.Fatalf("the member's app does not ring once it is back: %v", h.ast.Actions())
	}
	h.advance(8 * time.Second)
	if m2.Ringing() || !m3.Ringing() {
		t.Error("the next member does not ring after the first one's ring time")
	}
	caller.HangUp()
	h.advance(time.Second)
	h.assertClean()
}
