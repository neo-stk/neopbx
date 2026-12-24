//go:build calls

package calls_test

import (
	"context"
	"encoding/hex"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// These tests prove abilities of the farm's phones against Asterisk. Where
// the product's configuration does not use what a phone can do, a file in
// Asterisk's custom folder turns it on for the test only.

// Asterisk grants two phones a registration of four seconds and a
// subscription of the four they ask for. The one that renews both can still
// be called and hears of the other extension's call after they would have
// run out; the one that does not is gone (#8).
func TestRegistrationsAndSubscriptionsAreRenewed(t *testing.T) {
	t.Parallel()
	const lifetime = 4 * time.Second
	brief := func(refresh bool) func(*phonefarm.Config) {
		return func(c *phonefarm.Config) { c.SubscribeExpires, c.NoRefresh = lifetime, !refresh }
	}
	var short strings.Builder
	for _, id := range []string{"b1", "c1"} {
		short.WriteString("[" + astconf.DeviceEndpoint(id) + "](+type=aor)\nminimum_expiration = 1\nmaximum_expiration = 4\n")
	}
	pbx := calls.Start(t, calls.Setup{
		Presence:    true,
		RingTimeout: 3 * time.Second,
		CustomFiles: map[string]string{"pjsip_short.conf": short.String()},
		Extensions: []calls.Extension{
			{ID: "alice", DepartmentID: "sales", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "bob", DepartmentID: "sales", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1", Configure: brief(true)}}},
			{ID: "carol", DepartmentID: "sales", Number: "203", Name: "Carol", Devices: []calls.Device{{ID: "c1", Configure: brief(false)}}},
		},
	})
	ctx := pbx.Context()
	a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
	renewed, err := b1.SubscribeDialog(ctx, "201")
	must(t, err)
	lapsed, err := c1.SubscribeDialog(ctx, "201")
	must(t, err)
	_, err = lapsed.Wait(ctx, func(n phonefarm.Notification) bool { return strings.HasPrefix(n.State, "terminated") })
	must(t, err)
	time.Sleep(lifetime)

	ctx = pbx.Context()
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	_, err = renewed.Wait(ctx, func(n phonefarm.Notification) bool { return n.DialogState() == "confirmed" })
	must(t, err)
	must(t, out.Hangup(ctx))
	for _, n := range renewed.Notifications() {
		if strings.HasPrefix(n.State, "terminated") {
			t.Errorf("the renewed subscription ended: %s", n.State)
		}
	}

	out, err = a1.Dial(ctx, "203")
	must(t, err)
	brieflyCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if _, err := c1.WaitCall(brieflyCtx); err == nil {
		t.Error("a phone whose registration ran out was called")
	}
	must(t, out.Hangup(ctx))
	pbx.AssertIdle(ctx)
}

// endpointWith is a file for Asterisk's custom folder that adds options to
// devices' endpoints.
func endpointWith(options string, devices ...string) string {
	var b strings.Builder
	for _, id := range devices {
		b.WriteString("[" + astconf.DeviceEndpoint(id) + "](+type=endpoint)\n" + options + "\n")
	}
	return b.String()
}

// Early media through Asterisk's Dial, both ways before the answer, with
// every provisional response confirmed by PRACK on both legs (#9). The test
// dials past the engine, whose own calls start their media with the answer.
func TestEarlyMediaWithPRACK(t *testing.T) {
	t.Parallel()
	early := func(c *phonefarm.Config) { c.EarlyMedia, c.PRACK = true, true }
	pbx := calls.Start(t, calls.Setup{
		CustomFiles: map[string]string{
			"pjsip_early.conf":      endpointWith("context = farm-early", "a1"),
			"extensions_early.conf": "[farm-early]\nexten => 202,1,Dial(PJSIP/" + astconf.DeviceEndpoint("b1") + ",20)\n same => n,Hangup()\n",
		},
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1", Configure: early}}},
			{ID: "bob", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1", Configure: early}}},
		},
	})
	ctx := pbx.Context()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Progress(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	if out.State() != phonefarm.Calling || in.State() != phonefarm.Incoming {
		t.Fatalf("the call is %s and %s during early media", out.State(), in.State())
	}
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	// Asterisk takes a request after the PRACK: its CSeq is higher.
	must(t, out.Hold(ctx))
	must(t, out.Resume(ctx))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	if !strings.Contains(b1.Log(), "the caller confirmed the provisional response") {
		t.Error("Asterisk sent b1 no PRACK")
	}
	if log := a1.Log(); !strings.Contains(log, "PRACK sip:") || strings.Contains(log, "PRACK got") || strings.Contains(log, "PRACK failed") {
		t.Error("a1's PRACK did not reach Asterisk")
	}
	pbx.AssertIdle(ctx)
}

// Asterisk names an address in its SDP that leads nowhere, as a server
// behind NAT without its external address does. A phone with symmetric RTP
// sends to where Asterisk's audio comes from and is heard; one without it
// hears and is not heard (#9).
func TestSymmetricRTPReachesAServerWithAWrongAddress(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		CustomFiles: map[string]string{"pjsip_nat.conf": endpointWith("media_address = 192.0.2.1", "a1", "c1")},
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1", Configure: func(c *phonefarm.Config) { c.SymmetricRTP = true }}}},
			{ID: "bob", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
			{ID: "carol", Number: "203", Name: "Carol", Devices: []calls.Device{{ID: "c1"}}},
		},
	})
	ctx := pbx.Context()
	b1 := pbx.Phone("b1")
	for _, tc := range []struct {
		device string
		heard  bool
	}{{"a1", true}, {"c1", false}} {
		ph := pbx.Phone(tc.device)
		out, err := ph.Dial(ctx, "202")
		must(t, err)
		in, err := b1.WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, out.HearsOnly(ctx, b1.Tone()))
		if tc.heard {
			must(t, in.HearsOnly(ctx, ph.Tone()))
		} else {
			brieflyCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			if in.Hears(brieflyCtx, ph.Tone()) == nil {
				t.Error("a phone without symmetric RTP was heard, so the address in the SDP is not wrong")
			}
			cancel()
		}
		must(t, out.Hangup(ctx))
		must(t, in.WaitEnded(ctx))
	}
	pbx.AssertIdle(ctx)
}

// A phone sends and gets its keys as SIP INFO; Asterisk turns them into the
// other phone's RFC 4733 events and back (#9).
func TestSIPInfoDTMF(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		CustomFiles: map[string]string{"pjsip_info.conf": endpointWith("dtmf_mode = info", "a1")},
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1", Configure: func(c *phonefarm.Config) { c.DTMF = phonefarm.DTMFInfo }}}},
			{ID: "bob", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
		},
	})
	ctx := pbx.Context()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, out.SendDTMF(ctx, "15*#"))
	must(t, in.WaitDTMF(ctx, "15*#"))
	must(t, in.SendDTMF(ctx, "90"))
	must(t, out.WaitDTMF(ctx, "90"))
	if n := strings.Count(a1.Log(), "(SIP INFO)"); n != 2 {
		t.Errorf("a1 got %d keys as SIP INFO, want 2", n)
	}
	if strings.Contains(b1.Log(), "(SIP INFO)") {
		t.Error("b1 got a key as SIP INFO, so Asterisk did not translate")
	}
	must(t, in.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	pbx.AssertIdle(ctx)
}

// A phone that registers over IPv6 and one on IPv4 call each other with
// audio both ways (#9).
func TestAnIPv6PhoneAndAnIPv4PhoneCallEachOther(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		IPv6: true,
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1", Offline: true}}},
			{ID: "bob", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
		},
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error { cfg.System.IPv6Address = "::"; return nil },
	})
	ctx := pbx.Context()
	own, server := ipv6Ends(t, pbx)
	a1 := pbx.Farm.Phone(astconf.DeviceEndpoint("a1"), phonefarm.Password(pbx.DevicePassword("a1")),
		phonefarm.Configure(func(c *phonefarm.Config) { c.IP, c.Registrar = own, "["+server+"]:5060" }))
	must(t, a1.Register(ctx))
	must(t, pbx.WaitOnline(ctx, "a1"))
	b1 := pbx.Phone("b1")
	for _, leg := range []struct {
		from, to *phonefarm.Phone
		number   string
	}{{a1, b1, "202"}, {b1, a1, "201"}} {
		out, err := leg.from.Dial(ctx, leg.number)
		must(t, err)
		in, err := leg.to.WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, out.HearsOnly(ctx, leg.to.Tone()))
		must(t, in.HearsOnly(ctx, leg.from.Tone()))
		call := out
		if leg.to == a1 {
			call = in
		}
		if src := call.Stats().LastSource(); !strings.HasPrefix(src, "["+server+"]:") {
			t.Errorf("the IPv6 phone's audio came from %s, want %s", src, server)
		}
		must(t, out.Hangup(ctx))
		must(t, in.WaitEnded(ctx))
	}
	pbx.AssertIdle(ctx)
}

// A phone on IPv6 calls outside over a line on IPv4 with its own number and
// takes a call from outside, with audio both ways (#154).
func TestAnIPv6PhoneCallsOutsideOverAnIPv4Line(t *testing.T) {
	t.Parallel()
	setup := outsideSetup(nil)
	setup.IPv6 = true
	setup.Extensions[0].Devices[0].Offline = true
	setup.Configure = func(_ *calls.PBX, cfg *astconf.Config) error { cfg.System.IPv6Address = "::"; return nil }
	pbx := calls.Start(t, setup)
	ctx := pbx.WaitRegistered()
	own, server := ipv6Ends(t, pbx)
	a1 := pbx.Farm.Phone(astconf.DeviceEndpoint("a1"), phonefarm.Password(pbx.DevicePassword("a1")),
		phonefarm.Configure(func(c *phonefarm.Config) { c.IP, c.Registrar = own, "["+server+"]:5060" }))
	must(t, a1.Register(ctx))
	must(t, pbx.WaitOnline(ctx, "a1"))
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)

	out, err := a1.Dial(ctx, carriersim.National(pbx.Carrier.Phones()[0].Number))
	must(t, err)
	in, err := outside.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, outside.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
	must(t, err)
	if sim.CallerNumber != carriersim.AddressDID(1) {
		t.Errorf("the provider saw %s, want %s", sim.CallerNumber, carriersim.AddressDID(1))
	}
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))

	out, err = outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	in, err = a1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, a1.Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	pbx.AssertIdle(ctx)
}

// ipv6Ends returns the IPv6 addresses of the test process and of Asterisk
// on the network Setup.IPv6 makes.
func ipv6Ends(t *testing.T, pbx *calls.PBX) (own, server string) {
	t.Helper()
	out, code, err := pbx.Sandbox.Docker.Exec(pbx.Context(), pbx.Asterisk.ID, "cat", "/proc/net/if_inet6")
	must(t, err)
	if code != 0 {
		t.Fatalf("reading Asterisk's IPv6 addresses: exit status %d", code)
	}
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 3 && f[3] == "00" { // a global address
			raw, err := hex.DecodeString(f[0])
			must(t, err)
			server = net.IP(raw).String()
		}
	}
	addrs, err := net.InterfaceAddrs()
	must(t, err)
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.Contains(net.ParseIP(server)) {
			own = n.IP.String()
		}
	}
	if own == "" || server == "" {
		t.Fatalf("no IPv6 network in common: own %q, Asterisk %q", own, server)
	}
	return own, server
}

// Session timers with Asterisk on both legs of one call (#9): alice's phone
// refreshes its leg, Asterisk refreshes bob's. Asterisk takes no less than
// 90 seconds, so each side refreshes after 45, and a side that got none would
// hang up after 60: the call is up with audio after 65. That makes the test
// long; it runs in CI's part "slow".
func TestSessionTimersKeepACallUp(t *testing.T) {
	t.Parallel()
	timer := func(who phonefarm.Refresher) func(*phonefarm.Config) {
		return func(c *phonefarm.Config) { c.SessionExpires, c.SessionRefresher = 90*time.Second, who }
	}
	pbx := calls.Start(t, calls.Setup{
		CustomFiles: map[string]string{"pjsip_timer.conf": endpointWith("timers = always\ntimers_sess_expires = 90", "a1", "b1")},
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1", Configure: timer(phonefarm.RefresherUAC)}}},
			{ID: "bob", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1", Configure: timer(phonefarm.RefresherUAC)}}},
		},
	})
	ctx := pbx.Context()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	out, err := a1.Dial(ctx, "202")
	must(t, err)
	in, err := b1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))

	// Right after the answer Asterisk tells bob's phone who calls, with a
	// re-INVITE that counts as a refresh too.
	time.Sleep(5 * time.Second)
	_, before := in.SessionRefreshes()
	time.Sleep(60 * time.Second)
	ctx = pbx.Context()
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	if sent, _ := out.SessionRefreshes(); sent != 1 {
		t.Errorf("alice's phone sent %d refreshes in 65 seconds, want 1", sent)
	}
	if sent, received := in.SessionRefreshes(); sent != 0 || received != before+1 {
		t.Errorf("bob's phone sent %d refreshes and got %d in the last 60 seconds, want 0 and 1", sent, received-before)
	}
	must(t, out.Hangup(ctx))
	pbx.AssertIdle(ctx)
}
