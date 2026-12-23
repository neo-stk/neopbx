package supervision

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The presence board shows a call as one's own to those on it now and to
// those it rings for, not to whoever handed it on (decision P144). The
// department's call.view still shows it to everyone who holds it.
func TestTheBoardShowsACallToThoseOnItAndThoseItRingsFor(t *testing.T) {
	alice := engine.Party{ExtensionID: "1"}
	bob := engine.Party{ExtensionID: "2"}
	kim := engine.Party{ExtensionID: "3"}
	talking := engine.CallSnapshot{ID: "c1", State: engine.CallTalking, DepartmentID: "7", From: alice, To: bob, AnsweredBy: &bob,
		Parties: []engine.Party{alice, bob}}
	// Bob hands Alice on to Kim: Kim's phone rings, Alice waits on the line
	ringing := talking
	ringing.State, ringing.Parties, ringing.OnCallIDs, ringing.RingingForIDs = engine.CallRinging, nil, []string{"1"}, []string{"3"}
	answered := talking
	answered.Parties = []engine.Party{alice, kim}
	plain := access.TestGrants(nil)
	for _, c := range []struct {
		what string
		call engine.CallSnapshot
		own  map[string]bool
	}{
		{"before the transfer", talking, map[string]bool{"1": true, "2": true, "3": false}},
		{"while Kim rings", ringing, map[string]bool{"1": true, "2": false, "3": true}},
		{"after Kim answers", answered, map[string]bool{"1": true, "2": false, "3": true}},
	} {
		for ext, want := range c.own {
			if got := callVisible(plain, engine.Person{{ExtensionID: ext}}, c.call); got != want {
				t.Errorf("%s: extension %s sees the call: %v, want %v", c.what, ext, got, want)
			}
		}
		if !callVisible(access.TestGrants(map[int64][]string{7: {"call.view"}}), nil, c.call) {
			t.Errorf("%s: call.view in the department does not show the call", c.what)
		}
	}
}
