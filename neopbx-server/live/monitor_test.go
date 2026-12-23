package live

import (
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A supervisor's listen-in call goes only to call.listen in the department
// of the call listened to and to the supervisor's own extension, never to
// call.view or the parties of the call listened to (docs/supervisor.md).
func TestAListenInCallReachesOnlyThoseWhoMayListen(t *testing.T) {
	ht := newHubTest(t)
	s := snap(engine.CallTalking)
	s.ID, s.Direction, s.TrunkID = "c9", engine.DirectionInternal, ""
	s.To = engine.Party{}
	s.Monitor = &engine.Monitor{Mode: "listen", CallID: "c1", ExtensionID: "2", DepartmentID: "9"}
	ht.hub.Publish(engine.LiveEvent{Type: engine.LiveCallStarted, Call: s})
	ms := ht.messages()
	if len(ms) == 0 || ms[0].Type != TypeCallStarted {
		t.Fatalf("messages %v", types(ms))
	}
	a := ms[0].Audience
	if a.Permission != "call.listen" || a.Department != 9 || !slices.Equal(a.Accounts, []int64{1}) {
		t.Errorf("audience %+v", a)
	}
}
