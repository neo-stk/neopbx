//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
)

// Two NeoPBX servers, each with its own Asterisk and engine in the
// sandbox, joined by a bridge: Hamburg accepts the registration, Berlin
// registers with what Hamburg's pairing code carries. People dial the
// other side with the bridge's prefix and talk with audio both ways.

const bridgePassword = "test-only-bridge-password-0123"

func bridgeRouting(b bridges.Bridge, serverID string) func(p *calls.PBX) *engine.Routing {
	return func(p *calls.PBX) *engine.Routing {
		plan, err := numbering.Get("DE")
		if err != nil {
			panic(err)
		}
		t := bridges.EngineTrunk(b, serverID)
		return &engine.Routing{Plan: plan, AreaCode: "30", Trunks: map[string]engine.Trunk{t.ID: t}}
	}
}

// startBridged starts both servers and waits until Berlin registered at
// Hamburg.
func startBridged(t *testing.T) (hamburg, berlin *calls.PBX) {
	t.Helper()
	return startBridgedWith(t, nil)
}

// startBridgedWith is startBridged with more for Hamburg's setup.
func startBridgedWith(t *testing.T, more func(*calls.Setup)) (hamburg, berlin *calls.PBX) {
	t.Helper()
	return startBridgedAs(t, nil, more, nil)
}

// startBridgedAs is startBridgedWith with changes to Hamburg's bridge and
// more for Berlin's setup.
func startBridgedAs(t *testing.T, change func(*bridges.Bridge), more, moreBerlin func(*calls.Setup)) (hamburg, berlin *calls.PBX) {
	t.Helper()
	// Hamburg's bridge as its admin makes it: the other server registers
	// here, people in Hamburg dial 8 before a Berlin number.
	master := bridges.Bridge{ID: 1, Name: "Berlin office", Mode: bridges.ModeAccept, Prefix: "8", Transport: "udp",
		Codecs: []string{"alaw", "ulaw"}, Enabled: true, Inbound: true, Outbound: true}
	if change != nil {
		change(&master)
	}
	setup := calls.Setup{
		Extensions: []calls.Extension{{ID: "hanna", Number: "201", Name: "Hanna Hamburg", Devices: []calls.Device{{ID: "h1"}}}},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			cfg.Trunks = append(cfg.Trunks, bridges.TrunkConfig(master, bridgePassword))
			return nil
		},
		Routing: bridgeRouting(master, "hamburg"),
	}
	if more != nil {
		more(&setup)
	}
	hamburg = calls.Start(t, setup)
	// Berlin's bridge comes from Hamburg's pairing code.
	code := bridges.Code{Mode: bridges.ModeRegister, Name: master.Name, Host: hamburg.Asterisk.IP, Port: 5060, Transport: "udp",
		Username: astconf.TrunkEndpoint(master.TrunkID()), Password: bridgePassword, ServerID: "hamburg"}
	decoded, err := bridges.DecodeCode(code.Encode())
	must(t, err)
	slave, password, err := bridges.FromCode(decoded, "berlin")
	must(t, err)
	slave.ID, slave.Prefix, slave.Codecs, slave.Name = 1, "9", []string{"alaw", "ulaw"}, "Hamburg office"
	setup = calls.Setup{
		Extensions: []calls.Extension{{ID: "bernd", Number: "301", Name: "Bernd Berlin", Devices: []calls.Device{{ID: "b1"}}}},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			cfg.Trunks = append(cfg.Trunks, bridges.TrunkConfig(slave, password))
			return nil
		},
		Routing: bridgeRouting(slave, "berlin"),
		Peers:   []string{hamburg.Asterisk.IP},
	}
	if moreBerlin != nil {
		moreBerlin(&setup)
	}
	berlin = calls.Start(t, setup)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// Berlin registers one to ten seconds after its Asterisk started.
	must(t, hamburg.WaitEndpoint(ctx, astconf.TrunkEndpoint(master.TrunkID())))
	return hamburg, berlin
}

func TestBridgeCarriesCallsBothWaysBetweenTwoServers(t *testing.T) {
	t.Parallel()
	hamburg, berlin := startBridged(t)
	ctx := berlin.Context()

	// Berlin dials 9 and Hanna's extension.
	out, err := berlin.Phone("b1").Dial(ctx, "9201")
	must(t, err)
	in, err := hamburg.Phone("h1").WaitCall(ctx)
	must(t, err)
	// Hanna sees Bernd's number with Hamburg's prefix for Berlin, which
	// she can dial back.
	if got := in.Remote(); got.User != "8301" {
		t.Errorf("Hanna's phone shows %+v", got)
	}
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, hamburg.Phone("h1").Tone()))
	must(t, in.HearsOnly(ctx, berlin.Phone("b1").Tone()))
	must(t, out.Hangup(ctx))
	recB, err := berlin.WaitEnded(ctx, "c1")
	must(t, err)
	recH, err := hamburg.WaitEnded(ctx, "c1")
	must(t, err)
	if recB.TrunkID != "b1" || recB.Outcome != engine.OutcomeAnswered || recB.To.Number != "201" {
		t.Errorf("Berlin's record %+v", recB)
	}
	if recH.TrunkID != "b1" || recH.From.Number != "8301" || recH.From.Name != "Bernd Berlin" || recH.To.ExtensionID != "hanna" ||
		recH.Outcome != engine.OutcomeAnswered {
		t.Errorf("Hamburg's record %+v", recH)
	}

	// And back: Hanna dials 8 and Bernd's extension.
	ctx = hamburg.Context()
	back, err := hamburg.Phone("h1").Dial(ctx, "8301")
	must(t, err)
	ring, err := berlin.Phone("b1").WaitCall(ctx)
	must(t, err)
	if got := ring.Remote(); got.User != "9201" {
		t.Errorf("Bernd's phone shows %+v", got)
	}
	must(t, ring.Answer(ctx))
	must(t, back.WaitAnswered(ctx))
	must(t, back.HearsOnly(ctx, berlin.Phone("b1").Tone()))
	must(t, ring.HearsOnly(ctx, hamburg.Phone("h1").Tone()))
	must(t, ring.Hangup(ctx))
	_, err = hamburg.WaitEnded(ctx, "c2")
	must(t, err)
	_, err = berlin.WaitEnded(ctx, "c2")
	must(t, err)
	hamburg.AssertIdle(ctx)
	berlin.AssertIdle(ctx)
}

func TestBridgeRefusesANumberTheOtherSideDoesNotExpose(t *testing.T) {
	t.Parallel()
	hamburg, berlin := startBridged(t)
	ctx := berlin.Context()
	// Hamburg has no extension 299: the call fails and nothing rings.
	out, err := berlin.Phone("b1").Dial(ctx, "9299")
	must(t, err)
	code, err := out.WaitFailed(ctx)
	must(t, err)
	if code < 400 {
		t.Errorf("status %d", code)
	}
	rec, err := hamburg.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != engine.OutcomeUnknownNumber {
		t.Errorf("Hamburg's record %+v", rec)
	}
	hamburg.AssertIdle(ctx)
	berlin.AssertIdle(ctx)
}

// A bridge without exposed numbers reaches Hamburg's extensions, not its
// paging group: the page is refused and nobody's phone answers by itself;
// a call to Hanna still rings (#2229).
func TestBridgeWithoutExposedNumbersRefusesAPageAndRingsAnExtension(t *testing.T) {
	t.Parallel()
	hamburg, berlin := startBridgedWith(t, func(s *calls.Setup) {
		s.Extensions = append(s.Extensions, calls.Extension{ID: "2", Number: "202", Name: "Paul Lager", Devices: []calls.Device{{ID: "p1"}}})
		src := &ringgroups.MemorySource{Paging: map[string]ringgroups.PagingGroup{
			"5": {ID: 5, Number: "240", Name: "Warehouse", Senders: ringgroups.SendersEveryone, Members: members(2)},
		}}
		s.Extend = func(_ *calls.PBX, dests *engine.Destinations, dir engine.Directory) engine.Directory {
			rt := &ringgroups.Runtime{Source: src, PageAnswerTimeout: 10 * time.Second}
			rt.Register(dests)
			return rt.Directory(groupNumbers{Directory: dir, numbers: map[string]engine.Ref{"240": {Kind: ringgroups.KindPagingGroup, ID: "5"}}})
		}
	})
	ctx := berlin.Context()

	page, err := berlin.Phone("b1").Dial(ctx, "9240")
	must(t, err)
	code, err := page.WaitFailed(ctx)
	must(t, err)
	if code < 400 {
		t.Errorf("status %d", code)
	}
	rec, err := hamburg.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != engine.OutcomeBridgeRefused {
		t.Errorf("Hamburg's record of the page %+v", rec)
	}

	out, err := berlin.Phone("b1").Dial(ctx, "9201")
	must(t, err)
	in, err := hamburg.Phone("h1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, hamburg.Phone("h1").Tone()))
	must(t, out.Hangup(ctx))
	rec, err = hamburg.WaitEnded(ctx, "c2")
	must(t, err)
	if rec.Outcome != engine.OutcomeAnswered || rec.To.ExtensionID != "hanna" {
		t.Errorf("Hamburg's record of the call to Hanna %+v", rec)
	}
	// The page never reached Paul's phone, seconds after it was refused.
	quick, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if c, err := hamburg.Phone("p1").WaitCall(quick); err == nil {
		t.Errorf("Paul's phone got a call from %+v", c.Remote())
	}
	hamburg.AssertIdle(ctx)
	berlin.AssertIdle(ctx)
}
