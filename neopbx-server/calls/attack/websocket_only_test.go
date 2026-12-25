//go:build calls

package attack_test

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
)

// TestAWebCallerLoginWorksOnlyThroughTheServer takes the SIP user and
// password of a web caller's device, which the browser and the apps
// receive, to another address on the network and registers with them
// over plain UDP. Asterisk must refuse: the login of a web or app device
// works only on the server's own socket, which checks the session, so a
// login that leaked or outlived its session is of no use elsewhere.
func TestAWebCallerLoginWorksOnlyThroughTheServer(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "ada", Number: "201", Name: "Ada Lang", Devices: []calls.Device{{ID: "w1", WebRTC: true}, {ID: "a1"}}},
		},
	})
	sc := startScanner(t, p.Sandbox, p.Asterisk.IP+":5060")
	if c := sc.run("right", "dev-w1", p.DevicePassword("w1"), 1)[0]; c == 200 {
		t.Fatal("the web caller's login registered over UDP from another address")
	}
	// A desk phone's login still works from anywhere, as before.
	if c := sc.run("right", "dev-a1", p.DevicePassword("a1"), 1)[0]; c != 200 {
		t.Fatalf("the desk phone's login got %d from another address, want 200", c)
	}
}
