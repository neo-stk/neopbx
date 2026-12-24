//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// NeoPBX routes what a phone dials or transfers to by its number, the user
// part of the SIP URI, with the extension's rights; the host of the URI is
// not looked at (calling.md, "Numbers in SIP URIs"). A call or a blind
// transfer to sip:<number>@<another domain> therefore goes where the
// number goes on this server: an extension rings, an outside number goes
// out by the outbound rules, a barred number is refused (#1139).
func TestAURIOfAnotherDomainIsRoutedByItsNumber(t *testing.T) {
	t.Parallel()
	outside := carriersim.RingingNumber(9)
	t.Run("dialled", func(t *testing.T) {
		t.Parallel()
		pbx := calls.Start(t, calls.Setup{Extensions: aliceBobCarol()})
		ctx := pbx.Context()
		out, err := pbx.Phone("a1").Dial(ctx, "sip:202@pbx.other.example")
		must(t, err)
		in, err := pbx.Phone("b1").WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, out.WaitAnswered(ctx))
		must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
		must(t, out.Hangup(ctx))
		rec, err := pbx.WaitEnded(ctx, "c1")
		must(t, err)
		if rec.To.ExtensionID != "bob" {
			t.Errorf("the call went to %+v", rec.To)
		}
		pbx.AssertIdle(ctx)
	})
	t.Run("transferred to an extension", func(t *testing.T) {
		t.Parallel()
		pbx := calls.Start(t, calls.Setup{Extensions: aliceBobCarol()})
		ctx := pbx.Context()
		out, in := answered(t, pbx)
		must(t, in.Transfer(ctx, "sip:203@pbx.other.example"))
		if code, err := in.WaitTransferResult(ctx); err != nil || code != 200 {
			t.Fatalf("bob's transfer: %d %v", code, err)
		}
		target, err := pbx.Phone("c1").WaitCall(ctx)
		must(t, err)
		must(t, target.Answer(ctx))
		must(t, out.HearsOnly(ctx, pbx.Phone("c1").Tone()))
		must(t, target.HearsOnly(ctx, pbx.Phone("a1").Tone()))
		must(t, out.Hangup(ctx))
		must(t, target.WaitEnded(ctx))
		pbx.AssertIdle(ctx)
	})
	for _, barred := range []bool{false, true} {
		name := "transferred to an outside number"
		if barred {
			name += " the extension may not call"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			setup := outsideSetup(nil)
			if barred {
				setup.Extensions[1].OutboundCalls = engine.OutboundInternal
			}
			pbx := calls.Start(t, setup)
			ctx := pbx.Context()
			out, in := answered(t, pbx)
			err := in.Transfer(ctx, "sip:"+outside+"@carrier.other.example")
			if barred {
				if err == nil {
					if code, werr := in.WaitTransferResult(ctx); werr == nil && code < 300 {
						t.Fatalf("bob's transfer to a number he may not call: %d", code)
					}
				}
				must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
				short, cancel := context.WithTimeout(pbx.Context(), 2*time.Second)
				defer cancel()
				if _, err := pbx.Carrier.WaitRecord(short, func(carriersim.Record) bool { return true }); err == nil {
					t.Error("the carrier saw a call")
				}
				must(t, out.Hangup(ctx))
				must(t, in.WaitEnded(ctx))
				pbx.AssertIdle(ctx)
				return
			}
			must(t, err)
			rec, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Number == "0"+outside[3:] })
			must(t, err)
			if rec.Trunk == "" {
				t.Errorf("record %+v", rec)
			}
			must(t, out.Hangup(ctx))
			pbx.AssertIdle(ctx)
		})
	}
}
