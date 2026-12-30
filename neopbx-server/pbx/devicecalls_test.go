package pbx

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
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
	h.connect(time.Now())
	for _, dev := range []string{"dev-1", "dev-2"} {
		h.link.AddPhone(dev, asterisk.Party{Number: "201"}, fake.Behaviour{}).CallInWith("112", asterisk.Party{Number: "201"}, nil, map[string]string{
			"CHANNEL(pjsip,call-id)": "call of " + dev, "CHANNEL(rtp,src,audio)": "127.0.0.1:10020", "CHANNEL(rtp,dest,audio)": "127.77.0.1:40000"})
	}
	var got []DeviceCall
	h.eventually("the call", func() bool {
		got, _ = h.svc.DeviceCalls(context.Background(), func(d string) bool { return d == "dev-2" })
		return len(got) == 1
	})
	c := got[0]
	if c.Device != "dev-2" || c.CallID != "call of dev-2" || c.Dialled != "112" ||
		c.Audio != [2]netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:10020"), netip.MustParseAddrPort("127.77.0.1:40000")} || c.Video[0].IsValid() {
		t.Errorf("%+v", c)
	}
}
