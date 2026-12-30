package sites

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// A call is up while the server stops or is killed. Asterisk and the gateway go on with it,
// and nobody sends a message: its sound is back with the tunnel, in both directions. A call
// Asterisk names for another site, or with a port of another address, gets none here.
func TestACallKeepsItsSoundOverARestart(t *testing.T) {
	for _, how := range []string{"stopped", "killed", "stopped over the WebSocket"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			quic := how != "stopped over the WebSocket"
			var st *stack
			var o *office
			var w *wire
			if quic {
				st, o, w = wired(t)
			} else {
				st = newStack(t, false)
				o = st.office(t)
			}
			got := wanted(t, st.asterisk)
			ph := newPhone(t, o, o.mine)
			ast, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { ast.Close() })
			here := ast.LocalAddr().(*net.UDPAddr).AddrPort()
			ph.send(invite(ph.sip.LocalAddr().String(), ph.user, "112", "phone-up", 1, sdp("127.0.0.3", ph.rtp.LocalAddr().(*net.UDPAddr).Port)))
			call := <-got
			toPhone := sbc.MediaLines(call.m.Body)[0]
			st.asterisk.WriteToUDPAddrPort([]byte(reply(call.m, 200, "", sdp("127.0.0.1", int(here.Port())))), call.from)
			toAsterisk := sbc.MediaLines(ph.read().Body)[0]
			ph.exchange("before", ast, toPhone, toAsterisk)

			var asked atomic.Int32
			there := func(addr string, port int) LivePorts {
				return LivePorts{Here: here, There: netip.AddrPortFrom(netip.MustParseAddr(addr), uint16(port))}
			}
			st.calls = func(_ context.Context, of func(string) bool) ([]LiveCall, error) {
				if asked.Add(1) < 3 {
					return nil, errors.New("not connected yet")
				}
				foreign := fmt.Sprintf("dev-%d", o.foreign)
				if !of(ph.user) || of(foreign) {
					t.Errorf("the site asks for the calls of %s %v, of %s %v", ph.user, of(ph.user), foreign, of(foreign))
				}
				return []LiveCall{
					{Device: foreign, CallID: "foreign", Up: true, Audio: there("127.0.0.1", freePort(t, "127.0.0.1"))},
					{Device: ph.user, CallID: "elsewhere", Up: true, Audio: there("127.0.0.9", freePort(t, "127.0.0.9"))},
					{Device: ph.user, CallID: "phone-up", Up: true, Dialled: "112", Audio: there("127.0.0.1", toPhone.Port)},
				}, nil
			}
			if how == "killed" {
				w.set(func(w *wire) { w.cut = true })
				st.svc.Drop(o.site.ID)
			} else {
				st.svc.Stop()
			}
			st.down()
			st.https.CloseClientConnections()
			st.https.Close()
			if quic {
				w.set(func(w *wire) { w.cut = false })
				st.again(t, w)
			} else {
				st.start(t, st.https.Listener.Addr().String(), 0)
				st.svc.SetTunnelPort(freePort(t, "127.0.0.1"))
			}
			st.back(t, o, 15*time.Second)
			waitFor(t, "the call is back", func() bool { return st.svc.State(o.site.ID).MediaSessions > 0 })
			ph.exchange("after", ast, toPhone, toAsterisk)
			if n := st.svc.State(o.site.ID).MediaSessions; n != 1 {
				t.Errorf("%d calls have ports at the site, want its own one", n)
			}
		})
	}
}
