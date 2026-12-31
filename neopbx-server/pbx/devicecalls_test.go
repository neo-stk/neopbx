package pbx

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// callsOfTwo is an Asterisk with a call of each of two devices, and no engine.
func callsOfTwo(t *testing.T) *fake.Fake {
	t.Helper()
	f := fake.New(clock.NewManual(testStart), fake.Options{})
	for _, dev := range []string{"dev-1", "dev-2"} {
		f.AddPhone(dev, asterisk.Party{Number: "201"}, fake.Behaviour{}).CallInWith("112", asterisk.Party{Number: "201"}, nil, map[string]string{
			channelFacts: "call-of-" + dev + " 127.0.0.1:10020 127.77.0.1:40000 (nothing)", channelInvite: "2 INVITE"})
	}
	return f
}

// The calls of a site's devices, for its relay: only those asked for, with the ports as
// Asterisk writes them, and an error while Asterisk is not there.
func TestTheCallsOfDevices(t *testing.T) {
	h := newHarness(t)
	h.start()
	if _, err := h.svc.DeviceCalls(t.Context(), func(string) bool { return true }); !errors.Is(err, ErrNotConnected) {
		t.Errorf("without a connection to Asterisk: %v", err)
	}
	h.connect(time.Now())
	if _, err := h.svc.DeviceCalls(t.Context(), func(string) bool { return true }); err != nil {
		t.Errorf("with one: %v", err)
	}
	got, _, err := deviceCalls(t.Context(), callsOfTwo(t), func(d string) bool { return d == "dev-2" })
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v, %v", got, err)
	}
	c := got[0]
	if c.Device != "dev-2" || c.CallID != "call-of-dev-2" || c.Dialled != "112" ||
		c.Audio != [2]netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:10020"), netip.MustParseAddrPort("127.77.0.1:40000")} || c.Video[0].IsValid() {
		t.Errorf("%+v", c)
	}
}

// A call the phone gave up ends, and no other one of the device or with its id, also not
// the phone's next call with the same Call-ID (#3215).
func TestHangingUpACallOfADevice(t *testing.T) {
	f := callsOfTwo(t)
	ctx := context.Background()
	up := func() [2]int { return [2]int{f.Phone("dev-1").Calls(), f.Phone("dev-2").Calls()} }
	for _, tc := range []struct {
		device, call string
		seq          uint64
		want         [2]int
	}{{"dev-1", "call-of-dev-2", 2, [2]int{1, 1}}, {"dev-2", "another", 2, [2]int{1, 1}}, {"dev-2", "call-of-dev-2", 1, [2]int{1, 1}},
		{"dev-2", "call-of-dev-2", 22, [2]int{1, 1}}, {"dev-2", "call-of-dev-2", 2, [2]int{1, 0}}, {"dev-2", "call-of-dev-2", 2, [2]int{1, 0}}} {
		if err := HangUpDeviceCall(ctx, f, tc.device, tc.call, tc.seq); err != nil || up() != tc.want {
			t.Errorf("%s of %s: %v, calls %v, want %v", tc.call, tc.device, err, up(), tc.want)
		}
	}
}

// unreadable is an Asterisk that does not tell one variable, with the answer it has for a
// channel that is gone too.
type unreadable struct {
	asterisk.Port
	name string
}

func (u unreadable) Variable(ctx context.Context, id asterisk.ChannelID, name string) (string, error) {
	if name == u.name {
		return "", &asterisk.Error{Op: "get channel variable", Kind: asterisk.ErrNotFound, Status: 404, Message: "Provided variable was not found"}
	}
	return u.Port.Variable(ctx, id, name)
}

// A call Asterisk does not tell apart is not ended, and whoever asks hears it and asks
// again: it is not the same as a call that is gone.
func TestACallThatCannotBeReadIsNotEnded(t *testing.T) {
	for _, name := range []string{channelFacts, channelInvite} {
		f := callsOfTwo(t)
		if err := HangUpDeviceCall(t.Context(), unreadable{f, name}, "dev-2", "call-of-dev-2", 2); !errors.Is(err, errUnread) || f.Phone("dev-2").Calls() != 1 {
			t.Errorf("without %s: %v, %d calls", name, err, f.Phone("dev-2").Calls())
		}
		if err := HangUpDeviceCall(t.Context(), f, "dev-2", "call-of-dev-2", 2); err != nil || f.Phone("dev-2").Calls() != 0 {
			t.Errorf("asked again: %v, %d calls", err, f.Phone("dev-2").Calls())
		}
	}
	// The list for the relay leaves such a call out, as before
	calls, _, err := deviceCalls(t.Context(), unreadable{callsOfTwo(t), channelFacts}, func(string) bool { return true })
	if err != nil || len(calls) != 0 {
		t.Errorf("%+v, %v", calls, err)
	}
}
