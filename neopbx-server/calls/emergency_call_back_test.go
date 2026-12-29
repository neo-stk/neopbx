//go:build calls

package calls_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// takeAway removes a device from the phone system as the server does within
// the hour after its emergency call: its endpoint stays in Asterisk, without
// what it could see of others.
func takeAway(t *testing.T, p *calls.PBX, id string) {
	t.Helper()
	p.Directory.RemoveDevice(id)
	_, err := p.Reconfigure(p.Context(), func(c *astconf.Config) {
		for i := range c.Devices {
			if c.Devices[i].ID == id {
				d := &c.Devices[i]
				d.WatchesNobody, d.SubscribeScope, d.Mailbox = true, "", ""
			}
		}
		for i := range c.Hints {
			c.Hints[i].DeviceIDs = slices.DeleteFunc(slices.Clone(c.Hints[i].DeviceIDs), func(d string) bool { return d == id })
		}
		c.Hints = slices.DeleteFunc(c.Hints, func(h astconf.Hint) bool { return len(h.DeviceIDs) == 0 && h.State == "" && !h.CustomState })
	})
	must(t, err)
}

// calledForHelp is Alice after an emergency call from a1, whose number an
// outside phone can call. The operator is the simulator's emergency sink.
func calledForHelp(t *testing.T, setup func(*calls.Setup)) (p *calls.PBX, operator *phonefarm.Phone) {
	t.Helper()
	s := calls.Setup{
		Extensions: outsideUsers(),
		Carrier:    &carriersim.Options{Phones: []carriersim.Phone{{User: "operator"}}, EmergencyOperator: "operator"},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, map[string]string{carriersim.RegistrationDID(1): "alice"})
		},
	}
	if setup != nil {
		setup(&s)
	}
	p = calls.Start(t, s)
	ctx := p.WaitRegistered()
	operator, err := p.Carrier.RegisterPhone(ctx, p.Farm, "operator")
	must(t, err)
	out, err := p.Phone("a1").Dial(ctx, "112")
	must(t, err)
	in, err := operator.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, operator.Tone()))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	_, err = p.WaitEnded(ctx, "c1")
	must(t, err)
	return p, operator
}

func talksWith(t *testing.T, ctx context.Context, operator, phone *phonefarm.Phone, out *phonefarm.Call) {
	t.Helper()
	in, err := phone.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, phone.Tone()))
	must(t, in.HearsOnly(ctx, operator.Tone()))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
}

// The emergency service calls back a device that was removed, also when the
// server started again in between (#2854).
func TestTheCallBackReachesARemovedDeviceAfterARestart(t *testing.T) {
	t.Parallel()
	p, operator := calledForHelp(t, nil)
	ctx := p.Context()
	takeAway(t, p, "a1")
	p.StopEngine()
	p.StartEngine()
	out, err := operator.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	talksWith(t, ctx, operator, p.Phone("a1"), out)
	p.AssertIdle(ctx)
}

// The emergency service calls back the number the call came from: it rings the
// device the person called from and the one they have at their new extension,
// where they see which extension it came in for (#2881) and take the call
// (#2858).
func TestTheCallBackReachesAPersonWithANewExtension(t *testing.T) {
	t.Parallel()
	p, operator := calledForHelp(t, func(s *calls.Setup) {
		s.Extensions = append(s.Extensions, calls.Extension{ID: "alice2", Number: "203", Name: "Alice Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "n1"}}})
		s.Engine = func(_ *calls.PBX, cfg *engine.Config) {
			cfg.HasNow = func(id string, _ time.Time) []string {
				if id == "alice" {
					return []string{"alice2"}
				}
				return nil
			}
			cfg.CalledForText = func(number string) string { return "For " + number }
		}
	})
	ctx := p.Context()
	takeAway(t, p, "a1")
	out, err := operator.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	old, err := p.Phone("a1").WaitCall(ctx)
	must(t, err)
	in, err := p.Phone("n1").WaitCall(ctx)
	must(t, err)
	if got, was := in.Remote(), old.Remote(); !strings.HasPrefix(got.DisplayName, "For 201") || got.User != was.User || strings.Contains(was.DisplayName, "201") {
		t.Errorf("the phone at the new extension shows %+v, the one that called %+v", got, was)
	}
	// The INVITE says that it may be the call back, and whether this device called
	if got, was := in.Header(engine.CallBackHeader), old.Header(engine.CallBackHeader); got != engine.CallBackRings || was != engine.CallBackStays {
		t.Errorf("the INVITE to the new device says %q, to the one that called %q", got, was)
	}
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, p.Phone("n1").Tone()))
	must(t, in.HearsOnly(ctx, operator.Tone()))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	must(t, old.WaitEnded(ctx))
	p.AssertIdle(ctx)
}

// Nobody marks a call as the call back themselves: Asterisk hands the header of
// a colleague or of an outside caller on to no device. A device at a blocked
// address rings for that mark alone (#3205).
func TestNoCallerMarksTheirCallAsTheCallBack(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{
		Extensions: outsideUsers(),
		Carrier:    &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}, KeepsHeader: engine.CallBackHeader},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, map[string]string{carriersim.RegistrationDID(1): "alice"})
		},
	})
	ctx := p.WaitRegistered()
	outside, err := p.Carrier.RegisterPhone(ctx, p.Farm, "outside")
	must(t, err)
	// The carrier hands the caller's header on, so it reaches NeoPBX
	line := watchFarSide(t, ctx, p.Asterisk, p.Carrier.IP())
	for who, dial := range map[string]func() (*phonefarm.Call, error){
		"a colleague": func() (*phonefarm.Call, error) {
			return p.Phone("b1").DialWithHeader(ctx, "201", engine.CallBackHeader, engine.CallBackStays)
		},
		"an outside caller": func() (*phonefarm.Call, error) {
			return outside.DialWithHeader(ctx, carriersim.RegistrationDID(1), engine.CallBackHeader, engine.CallBackStays)
		},
	} {
		out, err := dial()
		must(t, err)
		in, err := p.Phone("a1").WaitCall(ctx)
		must(t, err)
		if got := in.Header(engine.CallBackHeader); got != "" {
			t.Errorf("the INVITE of %s says %q", who, got)
		}
		if in.Header(engine.CallHeader) == "" {
			t.Errorf("the INVITE of %s does not name the call", who)
		}
		if who == "an outside caller" && !slices.ContainsFunc(line.received(t, ctx), func(m sipMessage) bool {
			return m.request() && m.method() == "INVITE" && m.header(engine.CallBackHeader) == engine.CallBackStays
		}) {
			t.Errorf("the INVITE of %s reached NeoPBX without the header", who)
		}
		must(t, out.Hangup(ctx))
		must(t, in.WaitEnded(ctx))
	}
	p.AssertIdle(ctx)
}

// Asterisk writes a header in the URI of a phone's own Contact into the INVITEs
// it sends there, so the SIP socket of browsers and apps refuses such a Contact
// (console/sipws, checkFromBrowser). One behind an escaped question mark does not
// come back, and one in a transfer's Refer-To goes nowhere.
func TestAHeaderInAContactReachesThePhoneAndOneInATransferDoesNot(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{Extensions: append(outsideUsers(),
		calls.Extension{ID: "carol", Number: "203", Name: "Carol Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "c1"}}})})
	ctx := p.Context()
	header := func(dev string, in *phonefarm.Call) string {
		if in.Header(engine.CallHeader) == "" {
			t.Errorf("the INVITE to %s does not name the call", dev)
		}
		return in.Header(engine.CallBackHeader)
	}

	out, err := p.Phone("b1").Dial(ctx, "201")
	must(t, err)
	in, err := p.Phone("a1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.TransferWith(ctx, "<sip:203@"+p.Asterisk.IP+"?"+engine.CallBackHeader+"="+engine.CallBackStays+">"))
	moved, err := p.Phone("c1").WaitCall(ctx)
	must(t, err)
	if got := header("c1", moved); got != "" {
		t.Errorf("a transfer brings its header %q along", got)
	}
	must(t, in.Hangup(ctx))
	must(t, moved.WaitEnded(ctx))
	p.AssertIdle(ctx)

	own := p.Phone("a1").URI()
	user, at, _ := strings.Cut(own, "@")
	escaped := "%3f" + engine.CallBackHeader + "%3d" + engine.CallBackStays
	for _, tc := range []struct{ name, uri, want string }{
		{"behind a question mark", own + "?" + engine.CallBackHeader + "=" + engine.CallBackStays, engine.CallBackStays},
		{"escaped in the user part", user + escaped + "@" + at, ""},
		{"escaped in a URI parameter", own + ";x=" + escaped, ""},
		{"escaped in a URI with a host only", "sip:" + at + ";x=" + escaped, ""},
	} {
		ctx := p.Context()
		if err := p.Phone("a1").RegisterAs(ctx, tc.uri); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		out, err := p.Phone("b1").Dial(ctx, "201")
		must(t, err)
		in, err := p.Phone("a1").WaitCall(ctx)
		must(t, err)
		if got := header("a1", in); got != tc.want {
			t.Errorf("%s the header comes back as %q, want %q", tc.name, got, tc.want)
		}
		must(t, out.Hangup(ctx))
		must(t, in.WaitEnded(ctx))
		p.AssertIdle(ctx)
	}
}

// A phone that was taken away after its emergency call sees nobody's state
// from that moment on: Asterisk ends the subscriptions it has with a last
// NOTIFY that says nothing about anybody, refuses to renew them and refuses
// new ones. Everybody else's go on, and the phone still rings for the call
// back (#2859).
func TestAPhoneThatWasTakenAwaySeesNobodyAnyMore(t *testing.T) {
	t.Parallel()
	p, operator := calledForHelp(t, func(s *calls.Setup) {
		s.Extensions[0].Devices = append(s.Extensions[0].Devices, calls.Device{ID: "a2"})
	})
	ctx := p.Context()
	a1, a2 := p.Phone("a1"), p.Phone("a2")
	idle := dialogIs("terminated", "", false)
	gone := subscribe(t, func() (*phonefarm.Subscription, error) { return a1.SubscribeDialog(ctx, "202") })
	gonePresence := subscribe(t, func() (*phonefarm.Subscription, error) { return a1.SubscribePresence(ctx, "202") })
	stays := subscribe(t, func() (*phonefarm.Subscription, error) { return a2.SubscribeDialog(ctx, "202") })
	gone.dialog(ctx, "idle", idle)
	gonePresence.next(ctx, "idle presence", func(n phonefarm.Notification) bool { return len(n.Body) > 0 })
	stays.dialog(ctx, "idle", idle)

	takeAway(t, p, "a1")
	for _, w := range []*watch{gone, gonePresence} {
		n := w.next(ctx, "the end of the subscription", func(n phonefarm.Notification) bool { return strings.HasPrefix(n.State, "terminated") })
		if len(n.Body) > 0 || !strings.Contains(n.State, "reason=rejected") {
			t.Errorf("the last NOTIFY says %q with body %q", n.State, n.Body)
		}
		if err := w.sub.Refresh(ctx); err == nil {
			t.Error("a refresh was accepted")
		}
	}
	if _, err := a1.SubscribeDialog(ctx, "202"); err == nil {
		t.Error("a new subscription was accepted")
	}

	// Bob's lamp still follows him for the others
	seen := [2]int{len(gone.sub.Notifications()), len(gonePresence.sub.Notifications())}
	out, err := a2.Dial(ctx, "202")
	must(t, err)
	in, err := p.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	stays.dialog(ctx, "ringing", dialogIs("early", "recipient", false))
	must(t, stays.sub.Refresh(ctx))
	must(t, out.Hangup(ctx))
	stays.dialog(ctx, "idle again", idle)
	if now := [2]int{len(gone.sub.Notifications()), len(gonePresence.sub.Notifications())}; now != seen {
		t.Errorf("the phone still hears of bob: %v notifications, before %v", now, seen)
	}

	back, err := operator.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	other, err := a2.WaitCall(ctx)
	must(t, err)
	talksWith(t, ctx, operator, a1, back)
	must(t, other.WaitEnded(ctx))
	p.AssertIdle(ctx)
}

// When the hour is over the phone leaves Asterisk: what it had left there
// ends, it calls nobody any more and nobody calls it (#2854).
func TestAPhoneIsGoneFromAsteriskAfterTheHour(t *testing.T) {
	t.Parallel()
	p, operator := calledForHelp(t, func(s *calls.Setup) {
		s.Extensions[0].Devices = append(s.Extensions[0].Devices, calls.Device{ID: "a2"})
	})
	ctx := p.Context()
	a1, a2 := p.Phone("a1"), p.Phone("a2")
	gone := subscribe(t, func() (*phonefarm.Subscription, error) { return a1.SubscribeDialog(ctx, "202") })
	gone.dialog(ctx, "idle", dialogIs("terminated", "", false))
	stays := subscribe(t, func() (*phonefarm.Subscription, error) { return a2.SubscribeDialog(ctx, "202") })
	stays.dialog(ctx, "idle", dialogIs("terminated", "", false))

	p.Directory.RemoveDevice("a1")
	_, err := p.Reconfigure(ctx, func(c *astconf.Config) {
		c.Devices = slices.DeleteFunc(slices.Clone(c.Devices), func(d astconf.Device) bool { return d.ID == "a1" })
		for i := range c.Hints {
			c.Hints[i].DeviceIDs = slices.DeleteFunc(slices.Clone(c.Hints[i].DeviceIDs), func(d string) bool { return d == "a1" })
		}
	})
	must(t, err)
	gone.next(ctx, "the end of the subscription", func(n phonefarm.Notification) bool { return strings.HasPrefix(n.State, "terminated") })
	for _, number := range []string{"112", "202"} {
		if out, err := a1.Dial(ctx, number); err == nil {
			if err := out.WaitAnswered(ctx); err == nil {
				t.Errorf("its call to %s went through", number)
			}
		}
	}
	must(t, stays.sub.Refresh(ctx))
	back, err := operator.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	talksWith(t, ctx, operator, a2, back)
	p.AssertIdle(ctx)
}
