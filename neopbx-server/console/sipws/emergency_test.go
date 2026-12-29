package sipws

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

func request(method, to string) string {
	return method + " sip:x@pbx.example SIP/2.0\r\nVia: SIP/2.0/WS a;branch=z9hG4bK1\r\nFrom: <sip:dev-web1@pbx.example>;tag=a\r\nTo: " + to + "\r\nCall-ID: k\r\nCSeq: 1 " + method + "\r\n\r\n"
}

// next reads one message the browser gets.
func next(t *testing.T, c *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// toBrowser has Asterisk send a message to the browser.
func toBrowser(t *testing.T, r *rig, msg string) {
	t.Helper()
	if err := r.ast.last().Write(context.Background(), websocket.MessageText, []byte(msg)); err != nil {
		t.Fatal(err)
	}
}

// staysOpen checks that the socket still carries an answer to Asterisk after
// several checks of the session and the device.
func staysOpen(t *testing.T, r *rig, c *websocket.Conn) {
	t.Helper()
	time.Sleep(200 * time.Millisecond)
	bye := request("BYE", "<sip:112@pbx.example>;tag=b")
	send(t, c, bye)
	r.waitArrived(bye)
}

// Whoever takes a person's device away while they are on an emergency call
// does not end their side of it (#2840).
func TestASocketStaysOpenForAnEmergencyCall(t *testing.T) {
	onCall := map[string]engine.EmergencyDevice{"web1": {OnCall: true, SIPCalls: []string{"k"}}}
	callBack := map[string]engine.EmergencyDevice{"web1": {}}
	for _, tc := range []struct {
		name string
		take func(r *rig)
		// after is the close once nothing holds the socket; window says the
		// hour of the call back holds it too, and invite that a new call
		// still reaches the engine
		after          websocket.StatusCode
		window, invite bool
		// others: the device's other calls end during the emergency call
		others bool
	}{
		{"the device was removed", func(r *rig) { r.devices.Remove(1); r.proxy.Drop("web1") }, CloseDeviceRemoved, true, true, false},
		{"the device was removed by its extension's change", func(r *rig) { r.devices.Remove(1); r.proxy.CheckNow() }, CloseDeviceRemoved, true, true, false},
		{"the device was switched off", func(r *rig) { r.devices.SetDisabled(1, true) }, CloseDeviceGone, true, true, false},
		{"the session ended", func(r *rig) { r.sessions.ended.Store(true) }, CloseSignedOut, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			calls := &hangUps{}
			calls.setEmergency(onCall)
			r.proxy.EndCallsThrough(calls)
			c, _ := r.dial("account-1", "web1")
			waitFor(t, func() bool { return r.proxy.Open() == 1 })
			tc.take(r)
			staysOpen(t, r, c)
			// With the session the device's other calls end at once (#2598),
			// and at each check, for one that was answered since
			if tc.others {
				waitFor(t, func() bool { return calls.otherEnds() >= 2 })
			} else if n := calls.otherEnds(); n != 0 {
				t.Fatalf("its other calls were ended %d times during the emergency call", n)
			}
			// What belongs to the emergency call goes on, no other call is
			// renewed and none is handed on
			for _, method := range []string{"INVITE", "UPDATE", "INFO"} {
				msg := request(method, "<sip:112@pbx.example>;tag=b")
				send(t, c, msg)
				r.waitArrived(msg)
			}
			for _, msg := range []string{request("REFER", "<sip:112@pbx.example>;tag=b"),
				strings.Replace(request("INVITE", "<sip:202@pbx.example>;tag=b"), "Call-ID: k", "Call-ID: other", 1)} {
				send(t, c, msg)
				if got := next(t, c); !strings.HasPrefix(got, "SIP/2.0 403 ") {
					t.Fatalf("%.40q was answered %q", msg, got)
				}
			}
			// It registers on, and starts nothing else
			send(t, c, register("dev-web1"))
			r.waitArrived(register("dev-web1"))
			send(t, c, request("SUBSCRIBE", "<sip:201@pbx.example>"))
			if got := next(t, c); !strings.HasPrefix(got, "SIP/2.0 403 ") || !strings.Contains(got, "CSeq: 1 SUBSCRIBE\r\n") {
				t.Fatalf("a new subscription was answered %q", got)
			}
			// Nor does one it had go on: it sees nobody's state any more
			send(t, c, request("SUBSCRIBE", "<sip:201@pbx.example>;tag=b"))
			if got := next(t, c); !strings.HasPrefix(got, "SIP/2.0 403 ") {
				t.Fatalf("a subscription it had was answered %q", got)
			}
			toBrowser(t, r, request("NOTIFY", "<sip:dev-web1@pbx.example>;tag=a"))
			invite := request("INVITE", "<sip:112@pbx.example>")
			send(t, c, invite)
			if tc.invite {
				r.waitArrived(invite)
				toBrowser(t, r, "SIP/2.0 486 Busy Here\r\nCall-ID: k\r\nCSeq: 1 INVITE\r\n\r\n")
				if got := next(t, c); !strings.HasPrefix(got, "SIP/2.0 486 ") {
					t.Fatalf("the browser got %q", got)
				}
			} else if got := next(t, c); !strings.HasPrefix(got, "SIP/2.0 403 ") {
				t.Fatalf("a new call was answered %q", got)
			}
			if tc.window {
				calls.setEmergency(callBack)
				waitFor(t, func() bool { return calls.otherEnds() >= 1 })
				staysOpen(t, r, c)
			}
			if n := calls.count(); n != 0 {
				t.Fatalf("the calls of a client that is still there were hung up %d times", n)
			}
			calls.setEmergency(nil)
			if code := closeCode(t, c); code != tc.after {
				t.Errorf("close %d, want %d", code, tc.after)
			}
		})
	}
}

// A kept device's client that loses its connection gets its socket back,
// another person's or another session's does not.
func TestAKeptDeviceReconnects(t *testing.T) {
	r := newRig(t)
	calls := &hangUps{}
	calls.setEmergency(map[string]engine.EmergencyDevice{"web1": {OnCall: true}})
	r.proxy.EndCallsThrough(calls)
	c, _ := r.dial("account-1", "web1")
	waitFor(t, func() bool { return r.proxy.Open() == 1 })
	r.devices.Remove(1)
	r.proxy.Drop("web1")
	_ = c.CloseNow()
	waitFor(t, func() bool { return r.proxy.Open() == 0 })
	if _, status := r.dial("account-2", "web1"); status != 404 {
		t.Errorf("another account: status %d", status)
	}
	c, status := r.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	// Kept from its first message on, not from the first check
	send(t, c, request("MESSAGE", "<sip:201@pbx.example>"))
	if got := next(t, c); !strings.HasPrefix(got, "SIP/2.0 403 ") {
		t.Fatalf("a message was answered %q", got)
	}
	staysOpen(t, r, c)
	_ = c.CloseNow()
	waitFor(t, func() bool { return r.proxy.Open() == 0 })
	calls.setEmergency(nil)
	if _, status := r.dial("account-1", "web1"); status != 404 {
		t.Errorf("after the call back's hour: status %d", status)
	}
}

// The person closes the tab of a kept socket: every call it answered ends,
// also a call back, as with any closed tab.
func TestAClosedTabOfAKeptSocketEndsItsCalls(t *testing.T) {
	r := newRig(t)
	r.proxy.leavingWait = time.Millisecond
	calls := &hangUps{}
	calls.setEmergency(map[string]engine.EmergencyDevice{"web1": {OnCall: true}})
	r.proxy.EndCallsThrough(calls)
	c, _ := r.dial("account-1", "web1")
	waitFor(t, func() bool { return r.proxy.Open() == 1 })
	r.sessions.ended.Store(true)
	waitFor(t, func() bool { return calls.otherEnds() > 0 })
	if n := calls.count(); n != 0 {
		t.Fatalf("hung up %d times while the tab was open", n)
	}
	_ = c.Close(CloseLeaving, "")
	waitFor(t, func() bool { return calls.count() == 1 })
}

// A call placed just before the device went away reaches the engine first.
func TestASocketWaitsForACallJustPlaced(t *testing.T) {
	r := newRig(t)
	calls := &hangUps{}
	r.proxy.EndCallsThrough(calls)
	c, _ := r.dial("account-1", "web1")
	invite := request("INVITE", "<sip:112@pbx.example>")
	send(t, c, invite)
	r.waitArrived(invite)
	r.devices.Remove(1)
	r.proxy.Drop("web1")
	time.Sleep(100 * time.Millisecond)
	calls.setEmergency(map[string]engine.EmergencyDevice{"web1": {OnCall: true}})
	time.Sleep(inviteReaches)
	staysOpen(t, r, c)
}

// After a restart of the server the client of a device that was removed gets
// its socket back within the hour, for its own sign-in alone (#2854).
func TestAKeptDeviceReconnectsAfterARestart(t *testing.T) {
	before := newRig(t)
	before.dial("account-1", "web1")
	waitFor(t, func() bool { return before.proxy.Open() == 1 })
	owner := before.proxy.Owner("web1")
	if owner == "" {
		t.Fatal("nobody owns the open socket")
	}

	r := newRig(t)
	calls := &hangUps{}
	calls.setEmergency(map[string]engine.EmergencyDevice{"web1": {Owner: owner}, "web2": {}})
	r.proxy.EndCallsThrough(calls)
	r.devices.Remove(1)
	if _, status := r.dial("account-2", "web1"); status != 404 {
		t.Errorf("another account: status %d", status)
	}
	if _, status := r.dial("account-1", "web2"); status != 404 {
		t.Errorf("a device nobody is known to own: status %d", status)
	}
	c, status := r.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	send(t, c, request("SUBSCRIBE", "<sip:201@pbx.example>"))
	if got := next(t, c); !strings.HasPrefix(got, "SIP/2.0 403 ") {
		t.Fatalf("a subscription was answered %q", got)
	}
	staysOpen(t, r, c)
	_ = c.CloseNow()
	waitFor(t, func() bool { return r.proxy.Open() == 0 })
	calls.setEmergency(nil)
	if _, status := r.dial("account-1", "web1"); status != 404 {
		t.Errorf("after the call back's hour: status %d", status)
	}
}

// A socket from a blocked address carries the registration and new calls, which
// the engine decides about, and nothing else that is new. Nobody's call rings
// there but the emergency service's that calls back. It is an ordinary one again
// once the block is gone.
func TestASocketFromABlockedAddressIsThereForAnEmergencyCall(t *testing.T) {
	r := newRig(t)
	calls := &hangUps{}
	r.proxy.EndCallsThrough(calls)
	var blocked atomic.Bool
	r.proxy.SetEmergencyOnly(func(address string) bool { return address == r.proxy.Address("web1") && blocked.Load() })
	c, _ := r.dial("account-1", "web1")
	waitFor(t, func() bool { return r.proxy.Open() == 1 })
	if a := r.proxy.Address("web1"); a == "" || r.proxy.Address("web2") != "" {
		t.Fatalf("the address of the socket is %q", a)
	}
	blocked.Store(true)
	invite := request("INVITE", "<sip:112@pbx.example>")
	for _, msg := range []string{register("dev-web1"), invite, request("BYE", "<sip:112@pbx.example>;tag=b")} {
		send(t, c, msg)
		r.waitArrived(msg)
	}
	for _, msg := range []string{request("SUBSCRIBE", "<sip:201@pbx.example>"), request("MESSAGE", "<sip:201@pbx.example>"),
		request("OPTIONS", "<sip:201@pbx.example>"), request("REFER", "<sip:112@pbx.example>;tag=b"),
		strings.Replace(invite, "Call-ID: k", "REPLACES : other;to-tag=1;from-tag=2\r\nCall-ID: k", 1)} {
		send(t, c, msg)
		if got := next(t, c); !strings.HasPrefix(got, "SIP/2.0 403 ") {
			t.Errorf("%q was answered %q", msg[:9], got)
		}
	}
	rings := strings.Replace(request("INVITE", "<sip:dev-web1@pbx.example>"), "Call-ID: k", "Call-ID: rings", 1)
	toBrowser(t, r, request("NOTIFY", "<sip:dev-web1@pbx.example>;tag=a"))
	toBrowser(t, r, rings)
	waitFor(t, func() bool {
		return slices.ContainsFunc(r.ast.received(), func(m string) bool {
			return strings.HasPrefix(m, "SIP/2.0 480 ") && strings.Contains(m, "Call-ID: rings\r\n")
		})
	})
	// The engine knows that a call may be the call back, also for a device that
	// placed no emergency call
	marked := strings.Replace(rings, "Call-ID: ", engine.CallBackHeader+": "+engine.CallBackRings+"\r\nCall-ID: ", 1)
	toBrowser(t, r, marked)
	if got := next(t, c); got != marked {
		t.Errorf("for a call back to another device of the person the browser got %q", got)
	}
	calls.setEmergency(map[string]engine.EmergencyDevice{"web1": {}})
	toBrowser(t, r, rings)
	if got := next(t, c); got != rings {
		t.Errorf("while the emergency service may call back the browser got %q", got)
	}
	calls.setEmergency(nil)
	blocked.Store(false)
	toBrowser(t, r, rings)
	if got := next(t, c); got != rings {
		t.Errorf("without the block the browser got %q", got)
	}
}

// A client that dials and leaves at once to come back on a new socket: the call
// engine asks where the call came from after the socket is gone, and is told.
func TestACallCameFromWhereItsClientSentIt(t *testing.T) {
	r := newRig(t)
	c, _ := r.dial("account-1", "web1")
	waitFor(t, func() bool { return r.proxy.Open() == 1 })
	from := r.proxy.Address("web1")
	invite := request("INVITE", "<sip:202@pbx.example>")
	send(t, c, invite)
	r.waitArrived(invite)
	_ = c.Close(CloseComingBack, "")
	waitFor(t, func() bool { return r.proxy.Open() == 0 })
	if a := r.proxy.Address("web1"); from == "" || a != from {
		t.Errorf("the call came from %q, want %q", a, from)
	}
}
