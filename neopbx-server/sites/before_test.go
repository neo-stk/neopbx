package sites

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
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
			c := st.upCall(t, o)
			ph, ast, toPhone, toAsterisk := c.ph, c.ast, c.toPhone, c.toAsterisk
			here := c.live().Audio.Here

			var asked atomic.Int32
			there := func(addr string, port int) LivePorts {
				return LivePorts{Here: here, There: netip.AddrPortFrom(netip.MustParseAddr(addr), uint16(port))}
			}
			st.calls = func(_ context.Context, of func(string) bool) ([]LiveCall, error) {
				if asked.Add(1) < 3 {
					return nil, ErrNotYet
				}
				foreign := fmt.Sprintf("dev-%d", o.foreign)
				if !of(ph.user) || of(foreign) {
					t.Errorf("the site asks for the calls of %s %v, of %s %v", ph.user, of(ph.user), foreign, of(foreign))
				}
				return []LiveCall{
					{Device: foreign, CallID: "foreign", Up: true, Audio: there("127.0.0.1", freePort(t, "127.0.0.1"))},
					{Device: ph.user, CallID: "elsewhere", Up: true, Audio: there("127.0.0.9", freePort(t, "127.0.0.9"))},
					c.live(),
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

// upCall is a call to 112 that is up at a site, with the ports each side sends its sound to.
type upCall struct {
	ph                  *phone
	ast                 *net.UDPConn
	toPhone, toAsterisk sbc.MediaLine
}

func (st *stack) upCall(t *testing.T, o *office) upCall {
	t.Helper()
	got := wanted(t, st.asterisk)
	c := upCall{ph: newPhone(t, o, o.mine)}
	var err error
	if c.ast, err = net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.ast.Close() })
	c.ph.send(invite(c.ph.sip.LocalAddr().String(), c.ph.user, "112", "phone-up", 1, sdp("127.0.0.3", c.ph.rtp.LocalAddr().(*net.UDPAddr).Port)))
	call := <-got
	c.toPhone = sbc.MediaLines(call.m.Body)[0]
	st.asterisk.WriteToUDPAddrPort([]byte(reply(call.m, 200, "", sdp("127.0.0.1", c.ast.LocalAddr().(*net.UDPAddr).Port))), call.from)
	c.toAsterisk = sbc.MediaLines(c.ph.read().Body)[0]
	c.ph.exchange("before", c.ast, c.toPhone, c.toAsterisk)
	return c
}

func (c upCall) live() LiveCall {
	lo := netip.MustParseAddr("127.0.0.1")
	return LiveCall{Device: c.ph.user, CallID: "phone-up", Up: true, Dialled: "112",
		Audio: LivePorts{Here: c.ast.LocalAddr().(*net.UDPAddr).AddrPort(), There: netip.AddrPortFrom(lo, uint16(c.toPhone.Port))}}
}

// The first look does not find the call. Its sound without a call has the server look again.
func TestSoundWithoutACallHasTheServerLookAgain(t *testing.T) {
	st, o, w := wired(t)
	c := st.upCall(t, o)
	var asked atomic.Int32
	st.calls = func(context.Context, func(string) bool) ([]LiveCall, error) {
		if asked.Add(1) == 1 {
			return nil, nil
		}
		return []LiveCall{c.live()}, nil
	}
	st.svc.Stop()
	st.down()
	st.https.CloseClientConnections()
	st.https.Close()
	st.again(t, w)
	st.back(t, o, 15*time.Second)
	time.Sleep(takesAgain + 500*time.Millisecond)
	if n := asked.Load(); n != 1 {
		t.Fatalf("%d looks while nobody talks, want 1", n)
	}
	waitFor(t, "the call is back", func() bool {
		c.ph.rtp.WriteToUDPAddrPort([]byte("talks"), netip.AddrPortFrom(c.toAsterisk.Addr, uint16(c.toAsterisk.Port)))
		return st.svc.State(o.site.ID).MediaSessions == 1
	})
}

// Many sites come back at once: they share the looks, one that fails is not repeated at
// once, and no site is asked for once its time is over.
func TestSitesThatComeBackShareTheirLooks(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var at []time.Time
	fail := true
	s := New(Options{Bind: func(int64) netip.Addr { return netip.MustParseAddr("127.0.0.1") }, Calls: func(context.Context, func(string) bool) ([]LiveCall, error) {
		mu.Lock()
		defer mu.Unlock()
		at = append(at, time.Now())
		time.Sleep(20 * time.Millisecond)
		if fail {
			return nil, errors.New("Asterisk says nothing")
		}
		return nil, nil
	}})
	s.assignAt = s.o.Now()
	var all []*siteConn
	for i := range 20 {
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		all = append(all, &siteConn{s: s, id: int64(i + 1), media: &sbc.Media{}, ctx: ctx, began: time.Now()})
	}
	for _, sc := range all {
		for range 3 {
			go sc.missed()
		}
	}
	time.Sleep(2500 * time.Millisecond)
	mu.Lock()
	n := len(at)
	fail = false
	mu.Unlock()
	// after 0, 0.25, 0.75 and 1.75 seconds
	if n < 3 || n > 4 {
		t.Errorf("%d looks in 2.5 seconds that all failed, want 4", n)
	}
	waitFor(t, "every site had its look", func() bool {
		return !slices.ContainsFunc(all, func(sc *siteConn) bool { return sc.nextLook.Load() == notNow })
	})
	mu.Lock()
	if len(at) > n+2 {
		t.Errorf("%d looks for 20 sites once Asterisk answers", len(at)-n)
	}
	n = len(at)
	mu.Unlock()
	old := all[0]
	old.nextLook.Store(0)
	old.began = time.Now().Add(-takesFor - time.Second)
	old.missed()
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(at) != n {
		t.Error("a look for a site whose time is over")
	}
}
