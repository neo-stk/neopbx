//go:build calls

package calls_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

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
			if all := fmt.Sprintf("%+v", rec); strings.Contains(all, digits) == w.hidden || strings.Contains(all, "Weber") == w.hidden || rec.Anonymous != w.hidden {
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
