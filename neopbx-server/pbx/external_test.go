package pbx

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

const externalName = "pbx.example.net"

// nameAnswer is what the resolver says of one name: its address, "" for no
// answer at all, "none" for no such name.
type nameAnswer struct{ v atomic.Value }

func (a *nameAnswer) lookup(_ context.Context, name string) ([]netip.Addr, error) {
	if name != externalName {
		return []netip.Addr{netip.MustParseAddr("198.51.100.7")}, nil
	}
	switch v, _ := a.v.Load().(string); v {
	case "":
		return nil, &net.DNSError{Err: "i/o timeout", Name: name, IsTimeout: true}
	case "none":
		return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
	default:
		return []netip.Addr{netip.MustParseAddr(v)}, nil
	}
}

func behindRouter(m *Model) {
	m.Asterisk.System.ExternalAddress = externalName
	m.Asterisk.Trunks = append(m.Asterisk.Trunks, astconf.Trunk{ID: "7", Mode: astconf.TrunkAddress, Host: "198.51.100.7",
		Transport: astconf.TransportUDP, Codecs: []string{"alaw"}})
}

func fromPrivate(netip.Addr) (netip.Addr, bool) { return netip.MustParseAddr("192.168.7.2"), true }

func (h *harness) tells(ip string) bool {
	return strings.Count(h.file(astconf.FilePJSIPTransport), "external_media_address = "+ip+"\n") > 1
}

// The server looks the external host name up and writes the address: a name
// without an answer changes nothing, also not after a restart of the server,
// and another address reaches Asterisk within a minute, by a reload alone
// (#2980).
func TestTheExternalAddressStaysWhileItsNameHasNoAnswer(t *testing.T) {
	var says nameAnswer
	says.v.Store("203.0.113.10")
	dir := t.TempDir()
	setup := func(o *Options) { o.Lookup, o.SendsFrom = says.lookup, fromPrivate }
	h := newHarnessIn(t, dir, setup)
	behindRouter(&h.src.model)
	h.start()
	if !h.tells("203.0.113.10") {
		t.Fatal("the transports do not name the address of the name")
	}
	for i, silent := range []string{"", "none"} {
		says.v.Store(silent)
		h.change(func(m *Model) { m.Asterisk.System.RTPPortEnd = 12002 + 2*i })
		if !h.tells("203.0.113.10") {
			t.Fatalf("an apply with the answer %q lost the address", silent)
		}
	}
	h.connect(testStart)
	h.svc.Stop()

	says.v.Store("")
	h = newHarnessIn(t, dir, setup)
	behindRouter(&h.src.model)
	h.start()
	if !h.tells("203.0.113.10") {
		t.Fatal("a restart of the server without an answer lost the address")
	}
	if ids := h.svc.withoutAddress.Load(); ids != nil && len(*ids) > 0 {
		t.Errorf("lines %v take emergency calls only although an address is known", *ids)
	}
	says.v.Store("203.0.113.11")
	h.eventually("the new address is written", func() bool {
		h.clk.Advance(5 * time.Second)
		return h.tells("203.0.113.11")
	})
	if files := h.status().Restart.Files; len(files) > 0 {
		t.Errorf("a new address waits for a restart of Asterisk: %v", files)
	}
}

// A name whose address changes at every look does not reload Asterisk and
// sign the lines in again each time.
func TestAnExternalAddressThatChangesAllTheTimeIsFollowedLessOften(t *testing.T) {
	var says nameAnswer
	says.v.Store("203.0.113.10")
	h := newHarness(t, func(o *Options) { o.Lookup, o.SendsFrom = says.lookup, fromPrivate })
	behindRouter(&h.src.model)
	h.start()
	turn := 10
	flip := func() {
		turn = 21 - turn
		says.v.Store("203.0.113." + strconv.Itoa(turn))
	}
	for range movesAnHour {
		flip()
		h.eventually("the new address is written", func() bool {
			// On a busy machine the clock must not run through the hour the
			// changes are counted in while the server is still writing one.
			time.Sleep(15 * time.Millisecond)
			h.clk.Advance(5 * time.Second)
			return h.tells("203.0.113." + strconv.Itoa(turn))
		})
	}
	flip()
	for range 40 {
		h.clk.Advance(15 * time.Second)
		time.Sleep(5 * time.Millisecond)
	}
	if h.tells("203.0.113." + strconv.Itoa(turn)) {
		t.Error("ten minutes after six changes in an hour the seventh is followed already")
	}
	h.eventually("the address is followed in the end", func() bool {
		h.clk.Advance(15 * time.Second)
		return h.tells("203.0.113." + strconv.Itoa(turn))
	})
}

// A name that leads to a private address, as a resolver inside may answer, is
// not written. Calls go out as before, and Admin Home says what is wrong.
func TestAPrivateAddressOfTheExternalNameIsNotWritten(t *testing.T) {
	var says nameAnswer
	says.v.Store("192.168.7.2")
	h := newHarness(t, func(o *Options) { o.Lookup, o.SendsFrom = says.lookup, fromPrivate })
	behindRouter(&h.src.model)
	h.start()
	if conf := h.file(astconf.FilePJSIPTransport); strings.Contains(conf, "external_media_address") {
		t.Errorf("the transports name a private address:\n%s", conf)
	}
	if ids := h.svc.withoutAddress.Load(); ids != nil && len(*ids) > 0 {
		t.Errorf("lines %v take emergency calls only", *ids)
	}
	if p := h.svc.NATProblems(context.Background()); len(p) != 1 || p[0].Kind != astconf.NATExternalPrivate {
		t.Errorf("Admin Home is told %+v", p)
	}
	if l := h.svc.CheckLineNAT(context.Background(), "7"); l.Kind != astconf.NATExternalPrivate {
		t.Errorf("the connection test says %q", l.Kind)
	}
}

// While Asterisk does not list its contacts, the phones it had stay the phones that
// Admin Home warns of.
func TestThePhonesOutsideStayWhileAsteriskDoesNotAnswer(t *testing.T) {
	c := &commandControl{answers: map[string]string{
		listContacts: strings.Replace(contactsOutput, "192.0.2.30", "192.168.8.20", 1)}}
	manual := clock.NewManual(testStart)
	s := &Service{clock: manual, o: Options{Control: c, SendsFrom: fromPrivate}}
	s.nat.applied(astconf.Config{System: astconf.System{ExternalAddress: "203.0.113.10"}})
	for _, mute := range []bool{false, true} {
		c.mute = mute
		if p := s.NATProblems(t.Context()); len(p) != 1 || p[0].Kind != astconf.NATPhonesNotLocal || p[0].Phones != 1 {
			t.Errorf("Asterisk is silent %v: %+v", mute, p)
		}
		manual.Advance(2 * natCheckEvery)
	}
}

// A line that registers signs in again after a new external address, so its
// calls in do not go to the old one until the next registration. While another
// sign-in is under way the new one waits for it.
func TestALineSignsInAgainWithANewExternalAddress(t *testing.T) {
	var says nameAnswer
	says.v.Store("203.0.113.10")
	ctrl := &commandControl{answers: map[string]string{
		"core show version":        patchedVersion,
		"pjsip show registrations": " trk-7/sip:198.51.100.7   trk-7   Unregistered   (exp. 5s)\n",
	}}
	h := newHarness(t, func(o *Options) { o.Lookup, o.SendsFrom, o.Control = says.lookup, fromPrivate, ctrl })
	behindRouter(&h.src.model)
	line := &h.src.model.Asterisk.Trunks[len(h.src.model.Asterisk.Trunks)-1]
	line.Mode, line.Username, line.Password, line.FromUser = astconf.TrunkRegister, "3023125", "test-only-trunk-password", "3023125"
	h.start()
	h.connect(testStart)
	sent := func() (n int) {
		for _, c := range ctrl.got() {
			if c == "pjsip send register trk-7" {
				n++
			}
		}
		return n
	}
	h.eventually("the sign-in with the first address", func() bool { return sent() == 1 })
	// Under way until Asterisk shows its answer
	h.svc.keepSignIn("trk-7", h.svc.now().Add(time.Hour), RegistrationLine{Known: true, Status: "Unregistered", Next: 5})
	says.v.Store("203.0.113.11")
	h.eventually("the new address is written", func() bool {
		h.clk.Advance(time.Second)
		return h.tells("203.0.113.11")
	})
	time.Sleep(200 * time.Millisecond)
	if sent() > 1 {
		t.Error("a sign-in went out while another one was under way")
	}
	ctrl.setAnswer("pjsip show registrations", " trk-7/sip:198.51.100.7   trk-7   Registered   (exp. 3500s)\n")
	h.eventually("the line signs in again", func() bool {
		h.clk.Advance(500 * time.Millisecond)
		return sent() == 2
	})
	// And once more when another server had signed in with its account
	h.svc.dropSignIn("trk-7")
	h.svc.SignInAgain()
	h.eventually("the line signs in after the other server", func() bool { return sent() == 3 })
	time.Sleep(100 * time.Millisecond)
	if n := sent(); n != 3 {
		t.Errorf("%d sign-ins after the other server's, want one", n-2)
	}
}

type outgoing struct{ r *engine.Routing }

func (o outgoing) Routing(context.Context) (*engine.Routing, error) { return o.r, nil }

// While no address is known, the transports name none, a line behind the
// router takes emergency calls only and Admin Home says so. The first answer
// ends it (#2980).
func TestALineTakesEmergencyCallsOnlyWhileNoExternalAddressIsKnown(t *testing.T) {
	var says nameAnswer
	routing := &engine.Routing{Trunks: map[string]engine.Trunk{"7": {ID: "7", Enabled: true, Inbound: true, Outbound: true}},
		Emergency: engine.EmergencyRoute{TrunkID: "7"}}
	h := newHarness(t, func(o *Options) {
		o.Lookup, o.SendsFrom, o.Routing = says.lookup, fromPrivate, outgoing{routing}
	})
	behindRouter(&h.src.model)
	h.start()
	line := func() engine.Trunk {
		r, err := h.svc.o.Routing.Routing(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if order := r.EmergencyOrder(""); len(order) != 1 || order[0] != "7" {
			t.Fatalf("emergency calls take the lines %v, want 7", order)
		}
		return r.Trunks["7"]
	}
	if conf := h.file(astconf.FilePJSIPTransport); strings.Contains(conf, "external_media_address") {
		t.Errorf("the transports name an address nobody knows:\n%s", conf)
	}
	if l := line(); l.Outbound || !l.Inbound {
		t.Errorf("the line takes calls out %v and in %v, want in only", l.Outbound, l.Inbound)
	}
	if p := h.svc.NATProblems(context.Background()); len(p) == 0 || p[0].Kind != astconf.NATExternalUnresolved || len(p[0].Trunks) != 1 {
		t.Errorf("Admin Home is told %+v", p)
	}
	says.v.Store("203.0.113.10")
	h.eventually("the line takes every call", func() bool {
		h.clk.Advance(time.Second)
		return h.tells("203.0.113.10") && line().Outbound
	})
	if p := h.svc.NATProblems(context.Background()); len(p) != 0 {
		t.Errorf("Admin Home is still told %+v", p)
	}
}

// A line that leaves its IP version to the server follows its provider's DNS
// records, and this server's routes, without a change of a setting; what
// lasts for one look only moves no line (#2972).
func TestALineFollowsItsProvidersIPVersion(t *testing.T) {
	v4, v6 := netip.MustParseAddr("198.51.100.7"), netip.MustParseAddr("2001:db8::7")
	var records atomic.Value
	records.Store([]netip.Addr{v6})
	var noIPv4 atomic.Bool
	var looks, gone atomic.Int64 // gone: for how many looks the IPv4 route is away
	h := newHarness(t, func(o *Options) {
		o.Lookup = func(context.Context, string) ([]netip.Addr, error) { return records.Load().([]netip.Addr), nil }
		o.HasRoute = func(ip netip.Addr) bool {
			if ip.Is6() {
				return true
			}
			defer looks.Add(1)
			return gone.Add(-1) < 0 && !noIPv4.Load()
		}
	})
	h.src.model.Asterisk.System.IPv6Address = "::"
	h.src.model.Asterisk.Trunks = append(h.src.model.Asterisk.Trunks, astconf.Trunk{ID: "7", Mode: astconf.TrunkAddress, Host: "sip.example.net", Port: 5060,
		Transport: astconf.TransportUDP, Codecs: []string{"alaw"}})
	h.start()
	over6 := func() bool { return strings.Contains(h.file(astconf.FilePJSIPTrunks), "transport = transport-udp6") }
	if !over6() {
		t.Fatal("a name with an IPv6 address only is not on IPv6")
	}
	becomes := func(why string, want bool) {
		t.Helper()
		h.eventually(why, func() bool {
			h.clk.Advance(5 * time.Second)
			return over6() == want
		})
	}
	records.Store([]netip.Addr{v4})
	becomes("the name has an IPv4 address only: the line moves to IPv4", false)
	records.Store([]netip.Addr{v4, v6})
	noIPv4.Store(true)
	becomes("the way to IPv4 is gone: the line moves to IPv6", true)
	noIPv4.Store(false)
	becomes("the way to IPv4 is there: the line moves back", false)

	// One look without the route, then it is back
	look := func() {
		t.Helper()
		before := looks.Load()
		h.eventually("a look", func() bool {
			h.clk.Advance(time.Second)
			return looks.Load() > before
		})
	}
	look()
	look()
	applies := h.svc.applies.Load()
	gone.Store(1)
	for range 4 {
		look()
	}
	if n := h.svc.applies.Load(); n != applies || over6() || gone.Load() > 0 {
		t.Errorf("a route gone for a moment made %d applies, the line on IPv6: %v", n-applies, over6())
	}
}

// Only a line that Asterisk holds for unreachable is asked again after its
// name leads elsewhere, until it answers; one that is reachable is left alone
// (#3024). An Asterisk that asks it again by itself is told once (#3224).
func TestOnlyAnUnreachableLineIsAskedAtItsNewAddress(t *testing.T) {
	for _, tc := range []struct {
		name, version string
		want          int
	}{
		{"an older Asterisk", strings.Replace(patchedVersion, "level 15", "level 14", 1), 2},
		{"an Asterisk that asks by itself", patchedVersion, 1},
		{"Asterisk has not said which build it is", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				contacts := func(one string) string {
					return "  Contact:  trk-1/sip:sip.example.net  0a1b2c3d4e " + one + "  nan\n" +
						"  Contact:  trk-2/sip:sip.example.com  0a1b2c3d4f Avail  1.5\n"
				}
				ctrl := &scriptControl{version: tc.version, failVersion: tc.version == ""}
				ctrl.setAnswer("pjsip show contacts", contacts("Avail"))
				s := &Service{o: Options{Control: ctrl}}
				go s.askUnreachable(t.Context(), []string{"trk-1", "trk-2"})
				asked := func(command string) (n int) {
					ctrl.mu.Lock()
					defer ctrl.mu.Unlock()
					for _, c := range ctrl.commands {
						if c == command {
							n++
						}
					}
					return n
				}
				time.Sleep(time.Second)
				if n := asked("pjsip qualify trk-1"); n != 0 {
					t.Errorf("a reachable line was asked %d times", n)
				}
				// Asterisk's own check comes back from the old address only now
				ctrl.setAnswer("pjsip show contacts", contacts("Unavail"))
				time.Sleep(2 * time.Second)
				if n := asked("pjsip qualify trk-1"); n != tc.want {
					t.Errorf("the unreachable line was asked %d times, want %d", n, tc.want)
				}
				ctrl.setAnswer("pjsip show contacts", contacts("Avail"))
				time.Sleep(time.Minute)
				if n := asked("pjsip qualify trk-1"); n != tc.want {
					t.Errorf("the line was asked %d times once it answered", n-tc.want)
				}
				if n := asked("pjsip qualify trk-2"); n != 0 {
					t.Errorf("the other line was asked %d times", n)
				}
			})
		})
	}
}

// Lines whose names lead to more addresses than Asterisk takes do not stop a
// change: it applies with some of them, and Admin Home names the lines (#3031).
func TestNamesWithVeryManyAddressesDoNotStopAnApply(t *testing.T) {
	h := newHarness(t, func(o *Options) {
		o.Lookup = func(_ context.Context, name string) ([]netip.Addr, error) {
			if !strings.HasPrefix(name, "many") {
				return []netip.Addr{netip.MustParseAddr("198.51.100.7")}, nil
			}
			var out []netip.Addr
			for i := range 64 {
				out = append(out, netip.AddrFrom4([4]byte{198, 51, 100, byte(1 + i)}))
			}
			return out, nil
		}
	})
	line := func(id, host string) astconf.Trunk {
		return astconf.Trunk{ID: id, Mode: astconf.TrunkAddress, Host: host, Transport: astconf.TransportUDP, Codecs: []string{"alaw"}}
	}
	for i := range 70 {
		h.src.model.Asterisk.Trunks = append(h.src.model.Asterisk.Trunks, line(strconv.Itoa(100+i), fmt.Sprintf("many%d.example.net", i)))
	}
	h.src.model.Asterisk.Trunks = append(h.src.model.Asterisk.Trunks, line("7", "one.example.net"))
	h.start()
	if !strings.Contains(h.file(astconf.FileNames), "one.example.net") {
		t.Fatal("the configuration was not applied")
	}
	if cut := h.svc.LinesCut(); len(cut) != 70 || slices.Contains(cut, "7") {
		t.Errorf("the lines cut are %v, want the 70 with many addresses", cut)
	}
}
