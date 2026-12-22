//go:build calls

package calls_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
)

// A key on Bernd's phone in Berlin shows whether Hanna in Hamburg is free,
// ringing or on a call, through both servers' Asterisk (#445). Berlin
// shares nothing, so Hanna's key for Bernd stays not available, as does a
// key for a number Hamburg does not expose.
func TestAKeyShowsTheOtherServersExtension(t *testing.T) {
	t.Parallel()
	hamburgSide := bridges.Bridge{ID: 1, Mode: bridges.ModeAccept, Prefix: "8", Enabled: true, Inbound: true, Outbound: true,
		SharePresence: true, Exposed: "201"}
	berlinSide := bridges.Bridge{ID: 1, Mode: bridges.ModeRegister, Username: "trk-b1", Prefix: "9", Enabled: true, Inbound: true, Outbound: true}
	var toHamburg, toBerlin atomic.Pointer[bridges.Presence]
	// setup makes a server's phones subscribe and hands it the texts.
	setup := func(b bridges.Bridge, to *atomic.Pointer[bridges.Presence]) func(*calls.Setup) {
		return func(s *calls.Setup) {
			s.Presence = true
			for i := range s.Extensions {
				s.Extensions[i].DepartmentID = "d1"
			}
			configure := s.Configure
			s.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
				h, _ := bridges.Hint(b, false)
				cfg.BridgeHints = append(cfg.BridgeHints, h)
				return configure(p, cfg)
			}
			s.Observe = func(ev asterisk.Event) {
				if p := to.Load(); p != nil {
					p.Observe(ev)
				}
			}
		}
	}
	hamburg, berlin := startBridgedAs(t, nil, setup(hamburgSide, &toHamburg), setup(berlinSide, &toBerlin))
	ctx := berlin.Context()
	run := func(b bridges.Bridge, at *calls.PBX, to *atomic.Pointer[bridges.Presence]) *bridges.Presence {
		p := bridges.NewPresence(func(context.Context) ([]bridges.Bridge, bool, error) { return []bridges.Bridge{b}, false, nil },
			func() asterisk.Port { return at.ARI() })
		to.Store(p)
		go p.Run(ctx)
		return p
	}
	share := run(hamburgSide, hamburg, &toHamburg)
	run(berlinSide, berlin, &toBerlin).SetEntries([]presence.Entry{{Number: "301", Line: presence.LineInCall}})
	hanna := func(line string) {
		share.SetEntries([]presence.Entry{{Number: "201", Line: line, Status: presence.StatusAvailable},
			{Number: "202", Line: presence.LineInCall, Status: presence.StatusAvailable}})
	}
	hanna(presence.LineIdle)

	phone := berlin.Phone("b1")
	key, err := phone.SubscribeDialog(ctx, "9201")
	must(t, err)
	w := &watch{t: t, sub: key}
	shows := func(what, want string) {
		t.Helper()
		wctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		w.next(wctx, what, func(n phonefarm.Notification) bool { return n.DialogState() == want })
	}
	shows("Hanna is free", "terminated")

	out, err := phone.Dial(ctx, "9201")
	must(t, err)
	in, err := hamburg.Phone("h1").WaitCall(ctx)
	must(t, err)
	hanna(presence.LineRinging)
	shows("Hanna's phone rings", "early")
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	hanna(presence.LineInCall)
	shows("Hanna is on the call", "confirmed")
	must(t, out.Hangup(ctx))
	hanna(presence.LineIdle)
	shows("the call ended", "terminated")

	// What nobody shares never lights a key.
	states, err := berlin.ARI().DeviceStates(ctx)
	must(t, err)
	for _, s := range states {
		if s == astconf.BridgeStateName("b1", "202") {
			t.Error("Berlin knows 202, which Hamburg does not expose")
		}
	}
	states, err = hamburg.ARI().DeviceStates(ctx)
	must(t, err)
	for _, s := range states {
		if s == astconf.BridgeStateName("b1", "301") {
			t.Error("Hamburg knows 301, which Berlin does not share")
		}
	}
	hamburg.AssertIdle(ctx)
	berlin.AssertIdle(ctx)
}
