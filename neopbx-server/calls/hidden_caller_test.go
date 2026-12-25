//go:build calls

package calls_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// recordTimes are the times in a call record printed with %+v.
var recordTimes = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d:\d\d\S*( [+-]\d{4} \w+)?( m=\S+)?`)

// A caller who withholds their number is anonymous on the phone, in the
// record and for the block of anonymous callers, whichever way the provider
// passes the call on and with the number still in it; the phones that ring
// while the server is down show nothing either (#2886).
func TestACallerWhoHidesTheirNumberIsSeenByNobody(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "1", Devices: []calls.Device{{ID: "b1"}}}},
		Carrier:    &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, map[string]string{carriersim.AddressDID(2): "bob", carriersim.AddressDID(3): "bob"})
			d := r.DIDs[carriersim.AddressDID(3)]
			d.DepartmentID = "2"
			r.DIDs[d.Number] = d
			r.Blocked = []engine.Block{{Pattern: "anonymous", Direction: "inbound", DepartmentID: "2"}}
			return r
		},
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			cfg.InboundFallback = astconf.InboundFallback{DeviceIDs: []string{"b1"}, RingSeconds: 20}
			return nil
		},
	})
	ctx := pbx.WaitRegistered()
	from := carriersim.PhoneNumber(3)
	digits := from[len(from)-6:]
	ways := []struct {
		what   string
		req    carriersim.CallRequest
		hidden bool
	}{
		{"P-Asserted-Identity with Privacy: id", carriersim.CallRequest{Anonymous: true, PAI: true}, true},
		{"P-Asserted-Identity with an anonymous From", carriersim.CallRequest{AnonymousFrom: true}, true},
		{"From with Privacy: id", carriersim.CallRequest{Privacy: "id"}, true},
		{"nothing hidden", carriersim.CallRequest{PAI: true}, false},
	}
	n := 0
	ring := func(t *testing.T, req carriersim.CallRequest, hidden bool) {
		t.Helper()
		_, err := pbx.Carrier.Call(ctx, req)
		must(t, err)
		in, err := pbx.Phone("b1").WaitCall(ctx)
		must(t, err)
		got := in.Remote()
		all := strings.ToLower(got.DisplayName + got.User + got.URI)
		t.Logf("the phone shows %+v", got)
		if strings.Contains(all, digits) == hidden || strings.Contains(all, "weber") == hidden || strings.Contains(all, "anonymous") != hidden {
			t.Errorf("the phone shows %+v, hidden %v", got, hidden)
		}
		must(t, in.Hangup(ctx))
	}
	for _, w := range ways {
		w.req.Trunk, w.req.From, w.req.Name, w.req.Tone, w.req.RingTime = carriersim.Address, from, "Max Weber", carriersim.EmergencyTone, 10*time.Second
		t.Run(w.what, func(t *testing.T) {
			w.req.To = carriersim.AddressDID(2)
			ring(t, w.req, w.hidden)
			n++
			rec, err := pbx.WaitEnded(ctx, fmt.Sprintf("c%d", n))
			must(t, err)
			// Without its times, whose digits may be those of the number
			if all := recordTimes.ReplaceAllString(fmt.Sprintf("%+v", rec), ""); strings.Contains(all, digits) == w.hidden || strings.Contains(all, "Weber") == w.hidden || rec.Anonymous != w.hidden {
				t.Errorf("the record is %s", all)
			}
			w.req.To = carriersim.AddressDID(3)
			if !w.hidden {
				ring(t, w.req, false)
			} else {
				_, err := pbx.Carrier.Call(ctx, w.req)
				must(t, err)
			}
			n++
			rec, err = pbx.WaitEnded(ctx, fmt.Sprintf("c%d", n))
			must(t, err)
			if (rec.Outcome == engine.OutcomeBlocked) != w.hidden {
				t.Errorf("with a block for anonymous callers the call ended %q", rec.Outcome)
			}
		})
	}
	pbx.AssertIdle(ctx)
	pbx.StopEngine()
	for _, w := range ways {
		w.req.Trunk, w.req.From, w.req.Name, w.req.Tone, w.req.RingTime = carriersim.Address, from, "Max Weber", carriersim.EmergencyTone, 10*time.Second
		t.Run("without the server, "+w.what, func(t *testing.T) {
			w.req.To = carriersim.AddressDID(2)
			ring(t, w.req, w.hidden)
		})
		time.Sleep(500 * time.Millisecond)
	}
	pbx.StartEngine()
	pbx.AssertIdle(ctx)
}

// A block of a number catches that person also when they hide it, with the
// server up and in the inbound failsafe alike, with the same answer a block
// for anonymous callers gives; the record holds nothing of the number (#2886).
func TestABlockedNumberIsRefusedWhenItsCallerHidesIt(t *testing.T) {
	t.Parallel()
	blocked, other := carriersim.PhoneNumber(4), carriersim.PhoneNumber(5)
	setup := blockedFallbackSetup("DE", []string{blocked})
	setup.NoEngine = false
	setup.Routing = func(p *calls.PBX) *engine.Routing {
		r := calls.SimRouting(p, map[string]string{carriersim.AddressDID(0): "alice"})
		r.Blocked = []engine.Block{{Pattern: blocked, Direction: "inbound"}}
		return r
	}
	pbx := calls.Start(t, setup)
	pbx.WaitRegistered()
	n := 0
	for _, up := range []bool{true, false} {
		if !up {
			pbx.StopEngine()
		}
		for _, way := range []carriersim.CallRequest{{Anonymous: true, PAI: true}, {AnonymousFrom: true}, {Privacy: "id"}} {
			for _, from := range []string{blocked, other} {
				way.From = from
				rang, _ := fallbackRings(t, pbx, way)
				if rang != (from == other) {
					t.Errorf("server up %v, %+v: rings %v", up, way, rang)
				}
				if !up {
					continue
				}
				n++
				rec, err := pbx.WaitEnded(pbx.Context(), fmt.Sprintf("c%d", n))
				must(t, err)
				if all := recordTimes.ReplaceAllString(fmt.Sprintf("%+v", rec), ""); !rec.Anonymous || strings.Contains(all, from[len(from)-6:]) || (rec.Outcome == engine.OutcomeBlocked) != (from == blocked) {
					t.Errorf("the record of %+v is %s", way, all)
				}
			}
		}
	}
	causes := map[int]int{}
	// fallbackRings waited for the end of each call
	for _, r := range waitRecords(t, pbx, placedCalls(0, "")) {
		if r.Source == "test" && r.CallerNumber == blocked {
			causes[r.Cause]++
		}
	}
	if len(causes) != 1 || causes[21] != 6 {
		t.Errorf("the blocked calls ended with the causes %v, want 21 six times", causes)
	}
	pbx.StartEngine()
	pbx.AssertIdle(pbx.Context())
}

// remembers is an Asterisk that does not let anybody hide a caller.
type remembers struct{ asterisk.Port }

func (r remembers) SetVariable(ctx context.Context, ch asterisk.ChannelID, name, value string) error {
	if name == "CALLERID(num)" && value == "anonymous" || name == "CALLERID(name)" && value == "" {
		return errors.New("not now")
	}
	return r.Port.SetVariable(ctx, ch, name, value)
}

// When Asterisk keeps the number of a caller who hides it, the phone rings
// without it and does not learn it when it answers either (#2886).
func TestACallerAsteriskKeepsIsNotShownOnThePhone(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "1",
			Devices: []calls.Device{{ID: "b1", Configure: func(c *phonefarm.Config) { c.Updates = true }}}}},
		Carrier: &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, map[string]string{carriersim.AddressDID(2): "bob"})
		},
		Engine: func(_ *calls.PBX, cfg *engine.Config) { cfg.Asterisk = remembers{cfg.Asterisk} },
	})
	ctx := pbx.WaitRegistered()
	from := carriersim.PhoneNumber(3)
	for _, way := range []carriersim.CallRequest{{AnonymousFrom: true}, {Anonymous: true, PAI: true}} {
		way.Trunk, way.To, way.From, way.Name, way.Tone = carriersim.Address, carriersim.AddressDID(2), from, "Max Weber", carriersim.EmergencyTone
		key, err := pbx.Carrier.Call(ctx, way)
		must(t, err)
		in, err := pbx.Phone("b1").WaitCall(ctx)
		must(t, err)
		shows := func(when string) {
			t.Helper()
			got := in.Identity()
			t.Logf("%s the phone shows %+v", when, got)
			if all := got.DisplayName + got.User + got.URI; strings.Contains(all, from[len(from)-6:]) || strings.Contains(all, "Weber") || got.User != "anonymous" {
				t.Errorf("%s the phone shows %+v", when, got)
			}
		}
		must(t, in.Ring(ctx))
		shows("ringing,")
		must(t, in.Answer(ctx))
		must(t, in.HearsOnly(ctx, carriersim.EmergencyTone))
		time.Sleep(time.Second)
		shows("answered,")
		must(t, pbx.Carrier.Hangup(ctx, key))
		must(t, in.WaitEnded(ctx))
	}
	pbx.AssertIdle(ctx)
}

// When a third person leaves a call with a caller Asterisk keeps, Asterisk tells
// the phone that is left who that is; the engine puts it right at once, so the
// phone goes on without the number (#2886).
func TestACallerAsteriskKeepsIsNotShownOnceAThirdPersonLeft(t *testing.T) {
	t.Parallel()
	xs := aliceBobCarol()
	for i := range xs {
		for j := range xs[i].Devices {
			xs[i].Devices[j].Configure = func(c *phonefarm.Config) { c.Updates = true }
		}
	}
	pbx := calls.Start(t, calls.Setup{
		Extensions: xs,
		Carrier:    &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, map[string]string{carriersim.AddressDID(2): "bob"})
		},
		Engine: func(_ *calls.PBX, cfg *engine.Config) { cfg.Asterisk = remembers{cfg.Asterisk} },
	})
	ctx := pbx.WaitRegistered()
	key, err := pbx.Carrier.Call(ctx, carriersim.CallRequest{Trunk: carriersim.Address, AnonymousFrom: true, To: carriersim.AddressDID(2),
		From: carriersim.PhoneNumber(3), Name: "Max Weber", Tone: carriersim.EmergencyTone})
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, in.HearsOnly(ctx, carriersim.EmergencyTone))
	must(t, pbx.Engine().AddParty(ctx, "c1", "bob", "203"))
	carol, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, carol.Answer(ctx))
	must(t, carol.Hears(ctx, carriersim.EmergencyTone))
	must(t, carol.Hangup(ctx))
	must(t, in.StopsHearing(ctx, pbx.Phone("c1").Tone()))
	time.Sleep(time.Second)
	if got := in.Identity(); got.User != "anonymous" || got.DisplayName != "" {
		t.Errorf("the phone that is left shows %+v", got)
	}
	must(t, pbx.Carrier.Hangup(ctx, key))
	must(t, in.WaitEnded(ctx))
	pbx.AssertIdle(ctx)
}
