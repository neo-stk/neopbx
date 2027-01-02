package pbx

import (
	"net/netip"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// The calls of a site's devices, for its relay: only those asked for, with the ports as
// Asterisk writes them, and an error while Asterisk is not there.
func TestTheCallsOfDevices(t *testing.T) {
	h := newHarness(t)
	h.start()
	all := func(string) bool { return true }
	if _, err := h.svc.DeviceCalls(t.Context(), all); err == nil {
		t.Error("calls without a connection to Asterisk")
	}
	// An Asterisk without the server, which would end these calls at once
	ast := fake.New(clock.NewManual(time.Now()), fake.Options{})
	for _, dev := range []string{"dev-1", "dev-2"} {
		ast.AddPhone(dev, asterisk.Party{Number: "201"}, fake.Behaviour{}).CallInWith("112", asterisk.Party{Number: "201"}, nil, map[string]string{
			channelFacts: "call-of-" + dev + " 127.0.0.1:10020 127.77.0.1:40000 (nothing)"})
	}
	got, err := deviceCalls(t.Context(), ast, func(d string) bool { return d == "dev-2" })
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v, %v", got, err)
	}
	c := got[0]
	if c.Device != "dev-2" || c.CallID != "call-of-dev-2" || c.Dialled != "112" ||
		c.Audio != [2]netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:10020"), netip.MustParseAddrPort("127.77.0.1:40000")} || c.Video[0].IsValid() {
		t.Errorf("%+v", c)
	}
}
