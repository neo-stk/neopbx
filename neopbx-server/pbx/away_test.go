package pbx

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Asterisk starts again, with the server or without it: the phones that were
// registered are awaited until they are back, one that was off before is not, and a
// server that only connects again awaits nobody (#3149).
func TestThePhonesThatAreNotBackAfterARestartOfAsterisk(t *testing.T) {
	started := time.Now().Add(-time.Hour)
	comes := func(h *harness, r string) {
		h.t.Helper()
		h.link.out <- asterisk.EndpointStateChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: r, State: asterisk.EndpointOnline}}
		h.eventually(r, func() bool { return h.svc.OnlineDevices()[r] })
	}
	connect := func(h *harness, at time.Time) {
		h.t.Helper()
		h.connect(at)
		h.eventually("the contacts", func() bool { return h.svc.DevicesKnown() })
	}
	away := func(h *harness, want ...string) {
		h.t.Helper()
		h.eventually("the phones that are away", func() bool { got, _ := h.svc.DevicesAway(); return slices.Equal(got, want) })
	}
	for _, both := range []bool{false, true} {
		h := newHarness(t)
		h.control.reply = func(string) string { return "No objects found.\n" }
		h.start()
		connect(h, started)
		comes(h, "dev-1")
		comes(h, "dev-2")
		if both {
			h.svc.Stop()
			h = newHarnessIn(t, h.dir)
			h.control.reply = func(string) string { return "No objects found.\n" }
			h.start()
		} else {
			// Only the connection went: nobody is awaited
			h.link.out <- asterisk.ConnectionLost{}
			h.eventually("the loss", func() bool { return !h.svc.Connected() })
			connect(h, started)
			away(h)
			comes(h, "dev-1")
			comes(h, "dev-2")
			h.link.out <- asterisk.ConnectionLost{}
			h.eventually("the loss", func() bool { return !h.svc.Connected() })
		}
		connect(h, started.Add(30*time.Minute))
		away(h, "dev-1", "dev-2")
		comes(h, "dev-3")
		comes(h, "dev-1")
		away(h, "dev-2")
		// Off again later, it is a phone like any other
		h.link.out <- asterisk.EndpointStateChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: "dev-1", State: asterisk.EndpointOffline}}
		h.eventually("dev-1 off", func() bool { return !h.svc.OnlineDevices()["dev-1"] })
		away(h, "dev-2")
		// Awaited over one more restart, and given up after a day
		h.link.out <- asterisk.ConnectionLost{}
		h.eventually("the loss", func() bool { return !h.svc.Connected() })
		connect(h, started.Add(40*time.Minute))
		away(h, "dev-2", "dev-3")
		h.clk.Advance(awayFor + time.Minute)
		away(h)
	}
}
